package plugins

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercises the real ffmpeg thumbnail extraction used by video senders.
func TestVideoThumbnailWithFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "in.mp4")
	gen := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=duration=3:size=640x480:rate=30",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", in)
	if output, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg generate failed: %v: %s", err, output)
	}
	data, err := os.ReadFile(in)
	if err != nil {
		t.Fatal(err)
	}

	thumb := videoThumbnail(data)
	if thumb == nil {
		t.Fatal("videoThumbnail returned nil")
	}
	if len(thumb) < 100 {
		t.Fatalf("thumbnail suspiciously small: %d bytes", len(thumb))
	}
	if !strings.Contains(http.DetectContentType(thumb), "image/jpeg") {
		t.Fatalf("thumbnail is not jpeg: % x", thumb[:2])
	}
}
