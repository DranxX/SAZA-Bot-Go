package lib

// Tests for the group-theme helpers: argument parsing, the proto built from it,
// and the wallpaper media envelope. The envelope check re-derives the keys with
// the documented recipe instead of reusing the implementation, so a change in
// the HKDF info string or the MAC tail length fails here.

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"

	"testing"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
)

func TestParseThemeInputForms(t *testing.T) {
	cases := []struct {
		in      string
		hex     string
		bubble  string
		clear   bool
		wantNil bool
	}{
		{"pink", "ff69b4", "", false, false},
		{"#FF69B4", "ff69b4", "", false, false},
		{"reset", "", "", true, false},
		{"bubble royal-blue-tonal", "", "Royal-Blue@Tonal", false, false},
		{"pink | royal-blue-tonal", "ff69b4", "Royal-Blue@Tonal", false, false},
		{"https://example.test/w.jpg", "", "", false, false},
		{"ngawur", "", "", false, true},
	}
	for _, tc := range cases {
		got := ParseThemeInput(tc.in)
		if tc.wantNil {
			if got != nil {
				t.Fatalf("%q: mau nil, dapat %+v", tc.in, got)
			}
			continue
		}
		if got == nil {
			t.Fatalf("%q: dapat nil", tc.in)
		}
		if got.Hex != tc.hex || got.Bubble != tc.bubble || got.ClearTheme != tc.clear {
			t.Fatalf("%q: dapat hex=%q bubble=%q clear=%v", tc.in, got.Hex, got.Bubble, got.ClearTheme)
		}
	}
}

func TestNormalizeBubbleSchemeRejectsUnknown(t *testing.T) {
	if got := NormalizeBubbleScheme("royal-blue-tonal"); got != "Royal-Blue@Tonal" {
		t.Fatalf("skema tidak ternormalisasi: %q", got)
	}
	if got := NormalizeBubbleScheme("tidak-ada"); got != "" {
		t.Fatalf("skema tak dikenal harus kosong, dapat %q", got)
	}
}

func TestBuildThemeSettingProto(t *testing.T) {
	setting, err := BuildThemeSettingProto(&ThemePayload{Hex: "ff69b4", Bubble: "Royal-Blue@Tonal"}, nil)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if setting.GetColorSchemeID() != "Royal-Blue@Tonal" {
		t.Fatalf("color scheme: %q", setting.GetColorSchemeID())
	}
	solid := setting.GetSolidColor()
	if solid == nil {
		t.Fatal("solid color hilang")
	}
	if got := solid.GetBackgroundLightArgb(); got != 0xffff69b4 {
		t.Fatalf("argb: %#x", got)
	}
	if !solid.GetIsDoodleEnabled() {
		t.Fatal("doodle harus aktif")
	}
	if setting.GetSettingTimestampMS() == 0 {
		t.Fatal("timestamp harus diisi")
	}

	clear, err := BuildThemeSettingProto(&ThemePayload{ClearTheme: true}, nil)
	if err != nil || !clear.GetClearTheme() {
		t.Fatalf("reset gagal: %v %v", err, clear)
	}

	bad := &ThemePayload{Bubble: "Tidak-Ada"}
	if _, err := BuildThemeSettingProto(bad, nil); err == nil {
		t.Fatal("skema bubble tak dikenal harus ditolak")
	}
}

func TestBuildThemeSettingProtoWithWallpaper(t *testing.T) {
	ref := &waE2E.ChatCustomImageWallpaper{
		DirectPath:    themeStr("/v/t62/wallpaper"),
		MediaKey:      []byte("0123456789abcdef0123456789abcdef"),
		FileEncSHA256: bytes.Repeat([]byte{1}, 32),
		FileSHA256:    bytes.Repeat([]byte{2}, 32),
	}
	setting, err := BuildThemeSettingProto(&ThemePayload{Image: true}, ref)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if setting.GetCustomImage().GetDirectPath() != "/v/t62/wallpaper" {
		t.Fatalf("custom image tidak terpasang: %+v", setting.GetCustomImage())
	}
}

// TestEncryptWallpaperEnvelope re-derives the media keys from the raw recipe and
// verifies the ciphertext decrypts and the 10-byte MAC tail matches.
func TestEncryptWallpaperEnvelope(t *testing.T) {
	data := []byte("wallpaper-bytes")
	wp, err := EncryptWallpaper(data)
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	if len(wp.MediaKey) != 32 {
		t.Fatalf("media key %d byte", len(wp.MediaKey))
	}
	wantLen := (len(data)/aes.BlockSize+1)*aes.BlockSize + 10
	if len(wp.encFile) != wantLen {
		t.Fatalf("panjang ciphertext %d, mau %d", len(wp.encFile), wantLen)
	}

	expanded := hkdfSHA256(wp.MediaKey, make([]byte, 32), []byte("WhatsApp Chat Wallpaper Keys"), 112)
	iv, cipherKey, macKey := expanded[:16], expanded[16:48], expanded[48:80]
	body := wp.encFile[:len(wp.encFile)-10]

	mac := hmac.New(sha256.New, macKey)
	mac.Write(iv)
	mac.Write(body)
	if !hmac.Equal(mac.Sum(nil)[:10], wp.encFile[len(wp.encFile)-10:]) {
		t.Fatal("MAC tail tidak cocok")
	}

	block, err := aes.NewCipher(cipherKey)
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	plain := make([]byte, len(body))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, body)
	pad := int(plain[len(plain)-1])
	if pad <= 0 || pad > aes.BlockSize {
		t.Fatalf("padding tidak valid: %d", pad)
	}
	if got := string(plain[:len(plain)-pad]); got != string(data) {
		t.Fatalf("plaintext %q", got)
	}
	if !bytes.Equal(wp.FileSha256, sha256Sum(data)) {
		t.Fatal("fileSha256 tidak cocok")
	}
}

func sha256Sum(b []byte) []byte {
	sum := sha256.Sum256(b)
	return sum[:]
}
