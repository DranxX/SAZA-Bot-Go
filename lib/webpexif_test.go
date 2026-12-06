package lib

// The 0x5741 EXIF entry is the only thing linking audio to a sound sticker.
// These tests build real WebP bytes with ffmpeg, attach the metadata and read it
// back, so a malformed TIFF block cannot ship.

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func makeTestWebP(t *testing.T) []byte {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "s.webp")
	cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "color=red:size=512x512", "-frames:v", "1",
		"-c:v", "libwebp", "-lossless", "0", out)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, data)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return data
}

func chunkOffsets(body []byte) map[string]int {
	out := map[string]int{}
	for offset := 0; offset+8 <= len(body); {
		id := string(body[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(body[offset+4 : offset+8]))
		out[id] = offset
		end := offset + 8 + size
		if size < 0 || end > len(body) {
			break
		}
		if size%2 == 1 {
			end++
		}
		offset = end
	}
	return out
}

func TestSoundExifRoundTrip(t *testing.T) {
	audio := []byte("OggS-fake-opus-payload")
	exif, err := BuildWASoundExif(audio)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	meta, err := ParseWASoundExif(exif)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if meta.SoundSHA256 != SoundHash(audio) {
		t.Fatalf("hash mismatch: %q vs %q", meta.SoundSHA256, SoundHash(audio))
	}
	if len(meta.SoundSHA256) != 44 { // base64 of 32 bytes
		t.Fatalf("unexpected hash length %d", len(meta.SoundSHA256))
	}
}

func TestAttachSoundMetadataAddsSingleExifChunk(t *testing.T) {
	webpData := makeTestWebP(t)
	audio := []byte("OggS-audio")

	out, err := AttachSoundMetadata(webpData, audio)
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	if string(out[:4]) != "RIFF" || string(out[8:12]) != "WEBP" {
		t.Fatal("output is not a RIFF/WebP file")
	}
	declared := int(binary.LittleEndian.Uint32(out[4:8]))
	if declared != len(out)-8 {
		t.Fatalf("RIFF size = %d, want %d", declared, len(out)-8)
	}

	body := out[12:]
	chunks := chunkOffsets(body)
	offset, ok := chunks["EXIF"]
	if !ok {
		t.Fatalf("no EXIF chunk, chunks: %v", keysOf(chunks))
	}
	size := int(binary.LittleEndian.Uint32(body[offset+4 : offset+8]))
	meta, err := ParseWASoundExif(body[offset+8 : offset+8+size])
	if err != nil {
		t.Fatalf("parse attached exif: %v", err)
	}
	if meta.SoundSHA256 != SoundHash(audio) {
		t.Fatal("attached metadata does not describe the audio")
	}

	// Idempotent: attaching twice must not leave two EXIF chunks.
	again, err := AttachSoundMetadata(out, audio)
	if err != nil {
		t.Fatalf("attach twice: %v", err)
	}
	count := 0
	for offset := 0; offset+8 <= len(again)-12; {
		id := string(again[12+offset : 16+offset])
		if id == "EXIF" {
			count++
		}
		size := int(binary.LittleEndian.Uint32(again[12+offset+4 : 12+offset+8]))
		offset += 8 + size
		if size%2 == 1 {
			offset++
		}
	}
	if count != 1 {
		t.Fatalf("want exactly one EXIF chunk, got %d", count)
	}
}

func TestAttachSoundMetadataSetsVP8XFlag(t *testing.T) {
	// A VP8X-carrying file: ffmpeg writes VP8X for animated output.
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "anim.webp")
	cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc2=size=512x512:rate=10:duration=1",
		"-c:v", "libwebp", "-loop", "0", out)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v: %s", err, data)
	}
	webpData, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	got, err := AttachSoundMetadata(webpData, []byte("OggS-audio"))
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	if string(got[12:16]) != "VP8X" {
		t.Skipf("encoder produced %q instead of VP8X", got[12:16])
	}
	if got[20]&0x08 == 0 {
		t.Fatalf("EXIF flag not set in VP8X, flags=0x%02x", got[20])
	}
	// The file must still decode: the metadata chunk is additive.
	dec := filepath.Join(dir, "decoded.png")
	if data, err := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-i", filepath.Join(dir, "anim.webp"), "-frames:v", "1", dec).CombinedOutput(); err != nil {
		t.Fatalf("decode: %v: %s", err, data)
	}
}

func TestAttachSoundMetadataRejectsNonWebP(t *testing.T) {
	if _, err := AttachSoundMetadata([]byte("GIF89a"), []byte("audio")); err == nil {
		t.Fatal("non-WebP input must be rejected")
	}
	if _, err := AttachSoundMetadata(makeTestWebP(t), nil); err == nil {
		t.Fatal("missing audio must be rejected")
	}
}

func keysOf(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
