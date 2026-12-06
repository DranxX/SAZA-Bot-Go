package plugins

import (
	"os"
	"os/exec"
	"testing"
)

// TestEncodeAnimatedStickerRepairsReservedColourTags guards the H.264 case where
// the VUI colour description carries the literal value 3 ("reserved"). ffmpeg
// accepts that value in the bitstream but libavfilter rejects it during format
// negotiation, so the whole filter graph dies with "Invalid color space" before
// any filter runs. repairColourTags clears it with a stream-copy remux.
//
// Set STICKER_FIXTURE to a real failing capture to exercise it:
//
//	STICKER_FIXTURE=db/tmp/sticker-fail-*.bin go test ./plugins/ -run ColourTags -v
func TestEncodeAnimatedStickerRepairsReservedColourTags(t *testing.T) {
	fixture := os.Getenv("STICKER_FIXTURE")
	if fixture == "" {
		t.Skip("set STICKER_FIXTURE to a video with reserved colour tags")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	if _, err := os.Stat(fixture); err != nil {
		t.Fatalf("fixture: %v", err)
	}

	if p := probeColour("ffprobe", fixture); !p.bad {
		t.Skipf("fixture %s has no reserved colour tags (codec %s)", fixture, p.codec)
	}

	sticker, err := encodeAnimatedSticker(fixture, "6")
	if err != nil {
		t.Fatalf("encodeAnimatedSticker: %v", err)
	}
	frames, _, err := decodeWebPFrames(sticker)
	if err != nil {
		t.Fatalf("decode result: %v", err)
	}
	if len(frames) < 2 {
		t.Fatalf("got %d frame(s), want an animated sticker", len(frames))
	}
	if len(sticker) > maxStickerBytes {
		t.Fatalf("sticker is %d bytes, over the %d limit", len(sticker), maxStickerBytes)
	}
	t.Logf("encoded %d bytes across %d frames", len(sticker), len(frames))
}
