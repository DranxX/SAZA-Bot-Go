package plugins

// .tema (beta) — change a group's chat wallpaper and bubble colour scheme by
// sending a CHAT_THEME_SETTING protocol message. Solid colours and bubble
// schemes send instantly; custom wallpapers are encrypted with the WhatsApp
// media envelope and uploaded to the mms/chat-wallpaper-image endpoint first.
//
// Beta: only the official clients are proven renderers. Group-admin-only, and
// archive it if it proves unreliable in practice.

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"template-go/lib"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
)

func init() {
	Register(&Plugin{
		Command:     []string{"tema"},
		Aliases:     []string{"settema", "theme", "temagc"},
		Description: "BETA — ubah wallpaper & skema bubble grup",
		Category:    "group",
		Parallel:    true,
		Handler:     temaHandler,
	})
}

// temaWork carries the resolved intent plus, for the image path, the source
// image bytes and the uploaded wallpaper reference.
type temaWork struct {
	payload   *lib.ThemePayload
	image     []byte
	wallpaper *waE2E.ChatCustomImageWallpaper
	label     string
}

func temaHandler(_ context.Context, c *Ctx) error {
	if !c.IsGroup {
		return c.Reply("Perintah ini khusus grup.")
	}
	if !c.IsGroupAdmin && !c.IsOwner {
		return c.Reply("Perintah ini khusus admin grup.")
	}

	raw := strings.TrimSpace(c.Q)
	switch strings.ToLower(raw) {
	case "list", "warna", "daftar", "help", "-h", "-help", "--help", "?":
		return c.Reply(temaUsage())
	}

	work, err := resolveTemaWork(c, raw)
	if err != nil {
		return c.Replyf("%v\n\n%s", err, temaUsageShort())
	}

	_ = c.React("⏳")
	msgID, err := c.ReplyID("⏳ Menerapkan tema…")
	if err != nil {
		return err
	}

	// Image wallpaper: encrypt → upload → reference in the payload.
	if work.wallpaper == nil && work.image != nil {
		if len(work.image) > maxUploadBytes {
			_ = c.React("❌")
			return c.Edit(msgID, fmt.Sprintf("Gambar terlalu besar: %s. Batas %d MB.",
				humanSize(int64(len(work.image))), maxUploadBytes>>20))
		}
		if err := c.Edit(msgID, "⏳ Mengunggah wallpaper…"); err != nil {
			return err
		}
		wallpaper, err := lib.UploadWallpaper(context.Background(), c.Client, work.image)
		if err != nil {
			_ = c.React("❌")
			return c.Edit(msgID, err.Error())
		}
		work.wallpaper = wallpaper
		if work.payload == nil {
			work.payload = &lib.ThemePayload{}
		}
	}

	setting, err := lib.BuildThemeSettingProto(work.payload, work.wallpaper)
	if err != nil {
		_ = c.React("❌")
		return c.Edit(msgID, err.Error())
	}
	if err := lib.SendGroupTheme(context.Background(), c.Client, c.Chat, setting); err != nil {
		_ = c.React("❌")
		return c.Edit(msgID, "Gagal menerapkan tema: "+err.Error())
	}

	_ = c.React("✅")
	return c.Edit(msgID, "✅ Tema grup diubah: "+temaSummary(work))
}

// resolveTemaWork classifies the raw argument: list, reset, bubble, colour,
// URL wallpaper, or replied image. Errors carry user guidance.
func resolveTemaWork(c *Ctx, raw string) (temaWork, error) {
	work := temaWork{}

	// `bubble <scheme>` prefix form takes precedence.
	if rest, ok := strings.CutPrefix(strings.ToLower(raw), "bubble "); ok {
		scheme := lib.NormalizeBubbleScheme(rest)
		if scheme == "" {
			return work, fmt.Errorf("skema bubble tidak dikenali")
		}
		return temaWork{
			payload: &lib.ThemePayload{Bubble: scheme},
			label:   scheme,
		}, nil
	}

	payload := lib.ParseThemeInput(raw)
	if payload != nil && payload.Image {
		data, err := fetchThemeImage(c, raw)
		if err != nil {
			return work, err
		}
		work.image = data
		work.payload = &lib.ThemePayload{} // wallpaper reference attached after upload
		work.label = "wallpaper gambar"
		return work, nil
	}

	// Replied/attached image without any recognised keyword.
	if data, mime, err := mediaFromContext(c); err == nil && len(data) > 0 {
		if !strings.HasPrefix(mime, "image/") {
			return work, fmt.Errorf("hanya gambar yang bisa jadi wallpaper")
		}
		work.image = data
		work.payload = &lib.ThemePayload{}
		work.label = "wallpaper gambar"
		return work, nil
	}

	if payload == nil {
		return work, fmt.Errorf("input tema tidak dikenali")
	}
	work.payload = payload
	work.label = temaSummary(work)
	return work, nil
}

// fetchThemeImage downloads the wallpaper from a URL argument, or falls back
// to the replied/attached media.
func fetchThemeImage(c *Ctx, raw string) ([]byte, error) {
	urlMatch := temaURLRe.FindString(raw)
	if urlMatch == "" {
		data, _, err := mediaFromContext(c)
		if err != nil || len(data) == 0 {
			return nil, fmt.Errorf("reply gambar dulu, atau sertakan URL gambar")
		}
		return data, nil
	}
	if _, err := lib.ValidateExternalURL(urlMatch); err != nil {
		return nil, err
	}
	resp, err := lib.SafeHTTPClient(30 * time.Second).Get(urlMatch)
	if err != nil {
		return nil, fmt.Errorf("gagal mengambil gambar dari URL: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d saat mengambil gambar", resp.StatusCode)
	}
	buf := make([]byte, 0, 64<<10)
	chunk := make([]byte, 64<<10)
	for {
		n, err := resp.Body.Read(chunk)
		buf = append(buf, chunk[:n]...)
		if err != nil {
			break
		}
		if len(buf) > maxUploadBytes {
			return nil, fmt.Errorf("gambar terlalu besar (batas %d MB)", maxUploadBytes>>20)
		}
	}
	return buf, nil
}

func temaSummary(work temaWork) string {
	var parts []string
	switch {
	case work.payload.ClearTheme:
		parts = append(parts, "tema bawaan")
	case work.wallpaper != nil:
		parts = append(parts, "wallpaper gambar")
	default:
		if work.payload.Hex != "" {
			parts = append(parts, "#"+strings.ToUpper(work.payload.Hex))
		}
	}
	if work.payload.Bubble != "" {
		parts = append(parts, "bubble "+work.payload.Bubble)
	}
	if len(parts) == 0 {
		return "ok"
	}
	return strings.Join(parts, " + ")
}

func temaUsage() string {
	var b strings.Builder
	b.WriteString("*Tema Grup* (beta)\n\n")

	colors := make([]string, 0, len(lib.ThemePresets))
	for name := range lib.ThemePresets {
		colors = append(colors, name)
	}
	sort.Strings(colors)
	b.WriteString("*Warna wallpaper*\n")
	for _, name := range colors {
		fmt.Fprintf(&b, "%s: #%s\n", name, strings.ToUpper(lib.ThemePresets[name]))
	}

	schemes := make([]string, 0, len(lib.ThemeSchemes))
	for name := range lib.ThemeSchemes {
		schemes = append(schemes, name)
	}
	sort.Strings(schemes)
	b.WriteString("\n*Skema bubble*\n")
	for i := 0; i < len(schemes); i += 5 {
		end := i + 5
		if end > len(schemes) {
			end = len(schemes)
		}
		b.WriteString(strings.Join(schemes[i:end], ", ") + "\n")
	}

	b.WriteString("\n*Contoh*\n")
	b.WriteString(".tema pink\n.tema #FF69B4\n.tema bubble royal-blue-tonal\n" +
		".tema pink | royal-blue-tonal\n.tema reset\nreply gambar + .tema\n" +
		".tema https://link-gambar.jpg\n")
	return b.String()
}

func temaUsageShort() string {
	return "*Cara pakai*\n.tema <warna|#hex>\n.tema bubble <skema>\n.tema <warna> | <skema>\n" +
		".tema reset\nreply gambar + .tema\n.tema https://url-gambar\n.tema list"
}

// temaURLRe is the wallpaper URL detector shared by the parse and fetch paths.
var temaURLRe = regexp.MustCompile(`^https?://\S+$`)
