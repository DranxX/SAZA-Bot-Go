package plugins

import (
	"bytes"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	waProto "go.mau.fi/whatsmeow/proto/waE2E"
)

func TestAudioStickerContentShapes(t *testing.T) {
	sticker := &waProto.StickerMessage{Audio: &waProto.StickerMessage_AudioMessage{AudioMessage: &waProto.AudioMessage{}}}
	if audioStickerContent(&waProto.Message{StickerMessage: sticker}) != sticker {
		t.Fatal("direct sticker audio payload not recognized")
	}
	wrapped := &waProto.Message{AudioStickerMessage: &waProto.FutureProofMessage{Message: &waProto.Message{StickerMessage: sticker}}}
	if audioStickerContent(wrapped) != sticker {
		t.Fatal("wrapped sticker audio payload not recognized")
	}
}

func TestStickerInputValidation(t *testing.T) {
	for name, msg := range map[string]*waProto.Message{
		"sticker":       {StickerMessage: &waProto.StickerMessage{}},
		"audio sticker": {AudioStickerMessage: &waProto.FutureProofMessage{Message: &waProto.Message{StickerMessage: &waProto.StickerMessage{}}}},
		"audio":         {AudioMessage: &waProto.AudioMessage{}},
		"text":          {Conversation: new("text")},
		"document":      {DocumentMessage: &waProto.DocumentMessage{}},
	} {
		if err := validateStickerInput(msg); err == nil {
			t.Errorf("%s input accepted", name)
		}
	}
	for name, msg := range map[string]*waProto.Message{
		"image": {ImageMessage: &waProto.ImageMessage{}},
		"video": {VideoMessage: &waProto.VideoMessage{}},
	} {
		if err := validateStickerInput(msg); err != nil {
			t.Errorf("%s input rejected: %v", name, err)
		}
	}
}

func TestStickerMediaConversions(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	imagePath, videoPath := filepath.Join(dir, "input.png"), filepath.Join(dir, "input.mp4")
	gen := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=red:size=320x240", "-frames:v", "1", imagePath)
	if output, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("generate image: %v: %s", err, output)
	}
	gen = exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=duration=2:size=160x120:rate=8", "-f", "lavfi", "-i", "sine=frequency=440:duration=2", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", videoPath)
	if output, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("generate video: %v: %s", err, output)
	}
	image, err := os.ReadFile(imagePath)
	if err != nil {
		t.Fatal(err)
	}
	still, animated, err := convertSticker(image, "image/png", false)
	if err != nil || animated || !isWebP(still) {
		t.Fatalf("static conversion: animated=%t bytes=%d err=%v", animated, len(still), err)
	}
	video, err := os.ReadFile(videoPath)
	if err != nil {
		t.Fatal(err)
	}
	if duration := videoDuration(video); duration < 1 || duration > 2 {
		t.Fatalf("videoDuration = %.3f, want close to 2 seconds", duration)
	}
	soundImage, sound, seconds, width, height, err := convertSoundSticker(video, 2)
	if err != nil || !isAnimatedWebP(soundImage) || len(sound) == 0 || seconds != 2 || width != 512 || height != 512 {
		t.Fatalf("sound sticker: image=%d audio=%d err=%v", len(soundImage), len(sound), err)
	}
	frames, _, err := decodeWebPFrames(soundImage)
	if err != nil || len(frames) < 2 {
		t.Fatalf("sound sticker must contain multiple frames: frames=%d err=%v", len(frames), err)
	}
	for i, frame := range frames {
		if b := frame.Bounds(); b.Dx() != 512 || b.Dy() != 512 {
			t.Fatalf("sound sticker frame %d is %dx%d, want full 512x512", i, b.Dx(), b.Dy())
		}
		if _, _, _, alpha := frame.At(0, 0).RGBA(); alpha != 0 {
			t.Fatalf("sound sticker frame %d corner is opaque (alpha=%d), want transparent", i, alpha)
		}
	}
	motion, animated, err := convertSticker(video, "video/mp4", true)
	if err != nil || !animated || !isAnimatedWebP(motion) {
		t.Fatalf("animated conversion: animated=%t bytes=%d err=%v", animated, len(motion), err)
	}
	pngData, err := convertToPNG(motion)
	if err != nil || len(pngData) < 8 || string(pngData[:min(8, len(pngData))]) != "\x89PNG\r\n\x1a\n" {
		t.Fatalf("toimg conversion: bytes=%d err=%v", len(pngData), err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(pngData))
	if err != nil || cfg.Width != 512 || cfg.Height != 512 {
		t.Fatalf("toimg frame is %dx%d, want composited 512x512: %v", cfg.Width, cfg.Height, err)
	}
	gif, err := convertToMP4(nil, motion, nil, false)
	if err != nil || len(gif) < 8 || string(gif[4:8]) != "ftyp" {
		t.Fatalf("togif conversion: bytes=%d err=%v", len(gif), err)
	}
	withAudio, err := animatedStickerToMP4(soundImage, sound)
	if err != nil || len(withAudio) < 8 || string(withAudio[4:8]) != "ftyp" {
		t.Fatalf("tovid conversion: bytes=%d err=%v", len(withAudio), err)
	}
	outPath := filepath.Join(dir, "with-audio.mp4")
	if err := os.WriteFile(outPath, withAudio, 0600); err != nil {
		t.Fatal(err)
	}
	probe, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "a:0", "-show_entries", "stream=codec_name", "-of", "default=noprint_wrappers=1:nokey=1", outPath).Output()
	if err != nil || len(probe) == 0 {
		t.Fatalf("tovid output lacks audio: %s err=%v", probe, err)
	}
}
