package lib

// Group chat theme (beta). Lets a group admin change the chat wallpaper
// (solid color or custom image) and the bubble colour scheme by sending a
// CHAT_THEME_SETTING protocol message — the same payload official clients use.
//
// Custom wallpapers are encrypted with the WhatsApp media envelope
// (HKDF "WhatsApp Chat Wallpaper Keys" → AES-256-CBC + HMAC-SHA256 tail —
// the envelope is fixed by WhatsApp's media spec, not a design choice) and
// uploaded to the mms/chat-wallpaper-image endpoint before being referenced
// in the message payload.

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"regexp"
	"strings"
	"time"

	_ "image/gif"
	_ "image/png"

	"go.mau.fi/whatsmeow"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
)

// ThemePresets maps Indonesian colour names to hex values.
var ThemePresets = map[string]string{
	"pink": "ff69b4", "biru": "1e90ff", "biru_muda": "87ceeb",
	"ungu": "9b59b6", "hitam": "121212", "hijau": "2ecc71",
	"merah": "e74c3c", "kuning": "f1c40f", "oren": "e67e22",
	"putih": "f5f6fa", "abu": "808080", "coklat": "8b5a2b",
	"tosca": "40e0d0",
}

// ThemeSchemes maps lowercase keys to official colour scheme IDs.
var ThemeSchemes = map[string]string{
	"default": "Default", "whatsapp-green": "WhatsApp-Green",
	"pearl-indigo": "Pearl-Indigo", "tyrian-purple": "Tyrian-Purple",
	"sunset-orange": "Sunset-Orange", "merino-teal": "Merino-Teal",
	"royal-blue": "Royal-Blue", "dark-cerulean": "Dark-Cerulean",
	"charcoal-green": "Charcoal-Green", "persian-plum": "Persian-Plum",
	"dune-mono": "Dune-Mono", "default-blue": "Default-Blue",
	"default-mono": "Default-Mono", "sky-blue": "Sky-Blue",
	"brown": "Brown", "cream": "Cream", "emerald": "Emerald",
	"lemon": "Lemon", "lime": "Lime", "pink": "Pink", "red": "Red",
	"sunrise-orange": "Sunrise-Orange", "warm-yellow": "Warm-Yellow",
	"whatsapp-green-tonal": "WhatsApp-Green@Tonal",
	"pearl-indigo-tonal":   "Pearl-Indigo@Tonal",
	"pearl-indigo-minimal": "Pearl-Indigo@Minimal",
	"tyrian-purple-tonal":  "Tyrian-Purple@Tonal",
	"sunset-orange-tonal":  "Sunset-Orange@Tonal",
	"merino-teal-tonal":    "Merino-Teal@Tonal",
	"royal-blue-tonal":     "Royal-Blue@Tonal",
	"dark-cerulean-tonal":  "Dark-Cerulean@Tonal",
	"charcoal-green-tonal": "Charcoal-Green@Tonal",
	"persian-plum-tonal":   "Persian-Plum@Tonal",
	"dune-mono-tonal":      "Dune-Mono@Tonal",
	"default-blue-tonal":   "Default-Blue@Tonal",
	"default-blue-minimal": "Default-Blue@Minimal",
	"default-mono-tonal":   "Default-Mono@Tonal",
	"default-mono-minimal": "Default-Mono@Minimal",
	"sky-blue-tonal":       "Sky-Blue@Tonal", "sky-blue-minimal": "Sky-Blue@Minimal",
	"brown-tonal": "Brown@Tonal", "cream-tonal": "Cream@Tonal",
	"emerald-tonal": "Emerald@Tonal", "lemon-tonal": "Lemon@Tonal",
	"lime-tonal": "Lime@Tonal", "pink-tonal": "Pink@Tonal",
	"red-tonal": "Red@Tonal", "sunrise-orange-tonal": "Sunrise-Orange@Tonal",
	"warm-yellow-tonal": "Warm-Yellow@Tonal",
}

// ThemePayload is the parsed user intent.
type ThemePayload struct {
	ClearTheme bool
	Hex        string
	Bubble     string
	Image      bool // wallpaper comes from an URL argument
}

var themeURLRe = regexp.MustCompile(`^https?://\S+$`)

// ParseThemeInput turns the raw command argument into a payload. Returns nil
// when nothing recognisable was given.
func ParseThemeInput(text string) *ThemePayload {
	q := strings.TrimSpace(text)
	if q == "" {
		return nil
	}
	switch strings.ToLower(q) {
	case "reset", "hapus", "clear", "default", "bawaan":
		return &ThemePayload{ClearTheme: true}
	}
	// `bubble <scheme>` prefix form.
	if rest, ok := strings.CutPrefix(strings.ToLower(q), "bubble "); ok {
		scheme := NormalizeBubbleScheme(rest)
		if scheme == "" {
			return nil
		}
		return &ThemePayload{Bubble: scheme}
	}
	bg, bubblePart, hasBubble := strings.Cut(q, "|")
	bg = strings.TrimSpace(bg)
	bubblePart = strings.TrimSpace(bubblePart)

	payload := &ThemePayload{}
	isURL := themeURLRe.MatchString(bg)
	hex := ""
	if !isURL {
		lower := strings.ToLower(bg)
		if p, ok := ThemePresets[lower]; ok {
			hex = p
		} else if trimmed := strings.TrimPrefix(lower, "#"); len(trimmed) == 6 && isHex6(trimmed) {
			hex = trimmed
		}
	}
	if hex != "" {
		payload.Hex = hex
	} else if !isURL && bg != "" && strings.ToLower(bg) != "bubble" && !hasBubble {
		payload.Bubble = NormalizeBubbleScheme(bg)
	}
	if hasBubble && bubblePart != "" {
		payload.Bubble = NormalizeBubbleScheme(bubblePart)
	}
	if isURL {
		payload.Image = true
	}
	if payload.Hex == "" && payload.Bubble == "" && !payload.Image {
		return nil
	}
	return payload
}

// NormalizeBubbleScheme maps user input to the official scheme ID casing.
// Unknown input returns "", so a typo or stray flag can never be sent as a
// fake scheme.
func NormalizeBubbleScheme(value string) string {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "@") {
		// Already an ID such as "Royal-Blue@Tonal" — accept only known IDs.
		for _, id := range ThemeSchemes {
			if strings.EqualFold(id, raw) {
				return id
			}
		}
		return ""
	}
	return ThemeSchemes[strings.ReplaceAll(strings.ToLower(raw), " ", "-")]
}

// isKnownSchemeID reports whether id is one of the official scheme IDs.
func isKnownSchemeID(id string) bool {
	for _, known := range ThemeSchemes {
		if known == id {
			return true
		}
	}
	return false
}

// isHex6 reports whether s consists of exactly six hex characters.
func isHex6(s string) bool {
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

func themeStr(s string) *string   { return &s }
func themeI64(v int64) *int64     { return &v }
func themeBool(b bool) *bool      { return &b }
func themeF32(v float32) *float32 { return &v }

// BuildThemeSettingProto converts a payload into the protobuf payload. The
// image argument carries an already-uploaded wallpaper reference (nil = none).
func BuildThemeSettingProto(p *ThemePayload, image *waE2E.ChatCustomImageWallpaper) (*waE2E.ChatThemeSetting, error) {
	if p == nil {
		return nil, fmt.Errorf("tema tidak dikenali")
	}
	setting := &waE2E.ChatThemeSetting{SettingTimestampMS: themeI64(time.Now().UnixMilli())}
	switch {
	case p.ClearTheme:
		setting.ClearTheme = themeBool(true)
	case image != nil:
		setting.Wallpaper = &waE2E.ChatThemeSetting_CustomImage{CustomImage: image}
	case p.Bubble != "" || p.Hex != "":
		if p.Bubble != "" && !isKnownSchemeID(p.Bubble) {
			return nil, fmt.Errorf("skema bubble tidak dikenali")
		}
		if p.Bubble != "" {
			setting.ColorSchemeID = themeStr(p.Bubble)
		}
		if p.Hex != "" {
			argb := uint32(0xff000000) | hexToUint32(p.Hex)
			setting.Wallpaper = &waE2E.ChatThemeSetting_SolidColor{
				SolidColor: &waE2E.ChatSolidColorWallpaper{
					BackgroundLightArgb: &argb,
					BackgroundDarkArgb:  &argb,
					IsDoodleEnabled:     themeBool(true),
				},
			}
		}
	default:
		return nil, fmt.Errorf("tema tidak dikenali")
	}
	return setting, nil
}

// hexToUint32 parses a six-digit hex string; invalid input yields 0.
func hexToUint32(hex string) uint32 {
	var n uint32
	for _, r := range hex {
		var d uint32
		switch {
		case r >= '0' && r <= '9':
			d = uint32(r - '0')
		case r >= 'a' && r <= 'f':
			d = uint32(r-'a') + 10
		case r >= 'A' && r <= 'F':
			d = uint32(r-'A') + 10
		default:
			return 0
		}
		n = n*16 + d
	}
	return n
}

// ── Wallpaper media path ─────────────────────────────────────────────────────

// ThemeWallpaper is the encrypted upload result referenced by the message.
// encFile is unexported: only the uploader consumes the ciphertext.
type ThemeWallpaper struct {
	DirectPath    string
	MediaKey      []byte
	FileEncSha256 []byte
	FileSha256    []byte

	encFile []byte
}

// EncryptWallpaper applies the WhatsApp media envelope to a wallpaper image:
// HKDF-SHA256 → AES-256-CBC, then encrypt-then-MAC with a 10-byte HMAC tail.
// The envelope is fixed by WhatsApp's media spec.
func EncryptWallpaper(data []byte) (*ThemeWallpaper, error) {
	mediaKey := make([]byte, 32)
	if _, err := rand.Read(mediaKey); err != nil {
		return nil, err
	}
	expanded := hkdfSHA256(mediaKey, make([]byte, 32), []byte("WhatsApp Chat Wallpaper Keys"), 112)
	iv, cipherKey, macKey := expanded[:16], expanded[16:48], expanded[48:80]

	block, err := aes.NewCipher(cipherKey)
	if err != nil {
		return nil, err
	}
	padded := pkcs7Pad(data, aes.BlockSize)
	enc := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(enc, padded)

	mac := hmac.New(sha256.New, macKey)
	mac.Write(iv)
	mac.Write(enc)
	encFile := append(enc, mac.Sum(nil)[:10]...)

	fileSha := sha256.Sum256(data)
	fileEncSha := sha256.Sum256(encFile)

	return &ThemeWallpaper{
		MediaKey:      mediaKey,
		FileEncSha256: fileEncSha[:],
		FileSha256:    fileSha[:],
		encFile:       encFile,
	}, nil
}

// hkdfSHA256 is a minimal HKDF (RFC 5869) implementation.
func hkdfSHA256(secret, salt, info []byte, length int) []byte {
	if len(salt) == 0 {
		salt = make([]byte, sha256.Size)
	}
	extract := hmac.New(sha256.New, salt)
	extract.Write(secret)
	prk := extract.Sum(nil)

	var out, t []byte
	for i := byte(1); len(out) < length; i++ {
		h := hmac.New(sha256.New, prk)
		h.Write(t)
		h.Write(info)
		h.Write([]byte{i})
		t = h.Sum(nil)
		out = append(out, t...)
	}
	return out[:length]
}

// pkcs7Pad pads data to the block size.
func pkcs7Pad(data []byte, blockSize int) []byte {
	pad := blockSize - len(data)%blockSize
	return append(data, bytes.Repeat([]byte{byte(pad)}, pad)...)
}

// PrepareWallpaperImage centre-crops an image to the wallpaper aspect ratio
// and re-encodes it as JPEG, mirroring the official client's preprocessing.
func PrepareWallpaperImage(data []byte) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("gambar tidak bisa dibaca: %w", err)
	}
	const targetW, targetH = 1080, 2340
	b := img.Bounds()
	dstAspect := float64(targetW) / float64(targetH)
	srcAspect := float64(b.Dx()) / float64(b.Dy())
	cropW, cropH := b.Dx(), b.Dy()
	if srcAspect > dstAspect {
		cropW = int(float64(b.Dy()) * dstAspect)
	} else {
		cropH = int(float64(b.Dx()) / dstAspect)
	}
	cropX := b.Min.X + (b.Dx()-cropW)/2
	cropY := b.Min.Y + (b.Dy()-cropH)/2

	out := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	scaleX := float64(cropW) / targetW
	scaleY := float64(cropH) / targetH
	for y := 0; y < targetH; y++ {
		for x := 0; x < targetW; x++ {
			sx := cropX + int(float64(x)*scaleX)
			sy := cropY + int(float64(y)*scaleY)
			out.Set(x, y, img.At(sx, sy))
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, out, &jpeg.Options{Quality: 92}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// UploadWallpaper encrypts, uploads, and returns the reference for the message.
// The WhatsApp client is used for its cached media-connection auth token.
func UploadWallpaper(ctx context.Context, client *whatsmeow.Client, data []byte) (*waE2E.ChatCustomImageWallpaper, error) {
	prepared, err := PrepareWallpaperImage(data)
	if err != nil {
		return nil, err
	}
	wp, err := EncryptWallpaper(prepared)
	if err != nil {
		return nil, err
	}
	token := base64URL(wp.FileEncSha256)

	var lastErr error
	for _, force := range []bool{false, true} {
		mediaConn, err := client.DangerousInternals().RefreshMediaConn(ctx, force)
		if err != nil {
			lastErr = err
			continue
		}
		for _, host := range mediaConn.Hosts {
			url := fmt.Sprintf("https://%s/mms/chat-wallpaper-image/%s?auth=%s&token=%s",
				host.Hostname, token, mediaConn.Auth, token)
			directPath, err := postWallpaper(ctx, url, wp.encFile)
			if err != nil {
				lastErr = err
				continue
			}
			if directPath != "" {
				return &waE2E.ChatCustomImageWallpaper{
					DirectPath:    themeStr(directPath),
					MediaKey:      wp.MediaKey,
					FileEncSHA256: wp.FileEncSha256,
					FileSHA256:    wp.FileSha256,
				}, nil
			}
		}
	}
	if lastErr != nil {
		return nil, fmt.Errorf("gagal upload wallpaper: %w", lastErr)
	}
	return nil, fmt.Errorf("gagal upload wallpaper ke server WhatsApp")
}

// postWallpaper uploads the encrypted blob and returns direct_path on success.
// A failed host is not an error — the caller rotates to the next one.
func postWallpaper(ctx context.Context, url string, body []byte) (string, error) {
	if _, err := ValidateExternalURL(url); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Origin", "https://web.whatsapp.com")

	resp, err := SafeHTTPClient(30 * time.Second).Do(req)
	if err != nil {
		return "", nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", nil
	}
	var out struct {
		DirectPath string `json:"direct_path"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.DirectPath == "" {
		return "", nil
	}
	return out.DirectPath, nil
}

// base64URL is the URL-safe unpadded encoding WhatsApp uses for media tokens.
func base64URL(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

// SendGroupTheme sends the theme protocol message to a group chat.
func SendGroupTheme(ctx context.Context, client *whatsmeow.Client, chat types.JID, setting *waE2E.ChatThemeSetting) error {
	_, err := client.SendMessage(ctx, chat, &waE2E.Message{
		ProtocolMessage: &waE2E.ProtocolMessage{
			Type:             waE2E.ProtocolMessage_CHAT_THEME_SETTING.Enum(),
			ChatThemeSetting: setting,
		},
	})
	return err
}
