package plugins

// Headless end-to-end checks for the sound-sticker pipeline. They exercise the
// real ffmpeg encode, the waveform builder and the proto round-trip that
// carries StickerMessage.audioMessage (field 26) — the parts that cannot be
// verified by a plain build. No WhatsApp session is involved.

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"template-go/lib"

	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

// testVideo renders a 2s 320x240 clip with a 440 Hz tone so the audio path is
// genuinely exercised (a silent clip would skip the sound-sticker branch).
func testVideo(t *testing.T) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	out := filepath.Join(t.TempDir(), "in.mp4")
	cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=size=320x240:rate=15",
		"-f", "lavfi", "-i", "sine=frequency=440",
		"-t", "2", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", out)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("render test video: %v: %s", err, output)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read test video: %v", err)
	}
	return data
}

func TestSoundStickerPipeline(t *testing.T) {
	video := testVideo(t)

	if !hasAudioTrack(video) {
		t.Fatal("generated clip reports no audio track — test fixture is wrong")
	}
	if d := videoDuration(video); d < 1.5 || d > 2.5 {
		t.Fatalf("duration = %v, want ~2s", d)
	}

	sticker, audio, seconds, width, height, err := convertSoundSticker(video, 2)
	if err != nil {
		t.Fatalf("convertSoundSticker: %v", err)
	}

	if !isWebP(sticker) {
		t.Fatalf("sticker is not WebP (first bytes: %q)", sticker[:min(12, len(sticker))])
	}
	if !isAnimatedWebP(sticker) {
		t.Error("sticker is not flagged animated; WhatsApp will render it static")
	}
	if len(sticker) > maxStickerBytes {
		t.Errorf("sticker is %d bytes, over the %d limit", len(sticker), maxStickerBytes)
	}
	if !bytes.HasPrefix(audio, []byte("OggS")) {
		t.Errorf("audio is not Ogg (first bytes: %q)", audio[:min(4, len(audio))])
	}
	if seconds != 2 || width != 512 || height != 512 {
		t.Errorf("metadata = %d/%d/%d, want 2/512/512", seconds, width, height)
	}

	// The waveform is what makes clients offer playback at all.
	wave, err := lib.AudioWaveform(audio)
	if err != nil {
		t.Fatalf("AudioWaveform: %v", err)
	}
	if len(wave) != 64 {
		t.Errorf("waveform has %d buckets, want 64", len(wave))
	}
	var peak byte
	for _, b := range wave {
		if b > peak {
			peak = b
		}
	}
	if peak == 0 {
		t.Error("waveform is silent — the tone did not survive encoding")
	}
}

// TestStickerAudioProto proves the audio attachment survives the wire format.
// This is the check that would have caught the pinned-whatsmeow mismatch.
func TestStickerAudioProto(t *testing.T) {
	msg := &waProto.Message{StickerMessage: &waProto.StickerMessage{
		URL:        proto.String("https://mmg.whatsapp.net/sticker"),
		Mimetype:   proto.String("image/webp"),
		Width:      proto.Uint32(512),
		Height:     proto.Uint32(512),
		IsAnimated: proto.Bool(true),
		Audio: &waProto.StickerMessage_AudioMessage{AudioMessage: &waProto.AudioMessage{
			URL:      proto.String("https://mmg.whatsapp.net/audio"),
			Mimetype: proto.String("audio/ogg; codecs=opus"),
			PTT:      proto.Bool(true),
			Seconds:  proto.Uint32(2),
		}},
	}}

	raw, err := proto.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var back waProto.Message
	if err := proto.Unmarshal(raw, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	audio := back.GetStickerMessage().GetAudioMessage()
	if audio == nil {
		t.Fatal("audioMessage did not survive the round-trip — sound stickers would arrive silent")
	}
	if got := audio.GetURL(); got != "https://mmg.whatsapp.net/audio" {
		t.Errorf("audio URL = %q", got)
	}
	if !audio.GetPTT() || audio.GetSeconds() != 2 {
		t.Errorf("audio flags = ptt:%v seconds:%d", audio.GetPTT(), audio.GetSeconds())
	}
}

// TestStickerReencodeCovers the WebP decode side (.toimg/.tovid). It depends on
// a system libwebp; when that is missing the conversion legitimately cannot run,
// so the test reports a skip instead of a failure.
func TestStickerReencode(t *testing.T) {
	video := testVideo(t)
	sticker, audio, _, _, _, err := convertSoundSticker(video, 1)
	if err != nil {
		t.Fatalf("convertSoundSticker: %v", err)
	}

	png, err := convertToPNG(sticker)
	if err != nil {
		if isMissingLibwebp(err) {
			t.Skipf("libwebp unavailable, .toimg cannot run here: %v", err)
		}
		t.Fatalf("convertToPNG: %v", err)
	}
	if !bytes.HasPrefix(png, []byte{0x89, 'P', 'N', 'G'}) {
		t.Errorf("output is not PNG (first bytes: %q)", png[:min(8, len(png))])
	}

	mp4, err := animatedStickerToMP4(sticker, audio)
	if err != nil {
		if isMissingLibwebp(err) {
			t.Skipf("libwebp unavailable, .tovid cannot run here: %v", err)
		}
		t.Fatalf("animatedStickerToMP4: %v", err)
	}
	if len(mp4) < 1000 || !bytes.Contains(mp4[:64], []byte("ftyp")) {
		t.Errorf("output is not MP4 (%d bytes)", len(mp4))
	}
}

func isMissingLibwebp(err error) bool {
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "libwebp") || strings.Contains(msg, "cannot open shared object")
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
