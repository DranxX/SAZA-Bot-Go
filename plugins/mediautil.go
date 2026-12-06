package plugins

// Small media helpers shared by the send path.

import (
	"os"
	"os/exec"
	"path/filepath"
)

// videoThumbnail extracts a JPEG preview frame from video bytes via ffmpeg.
// Returns nil when ffmpeg is unavailable or extraction fails — the video then
// simply goes out without a thumbnail.
func videoThumbnail(data []byte) []byte {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil
	}
	dir, err := os.MkdirTemp("", "saza-thumb-*")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)

	in := filepath.Join(dir, "in.bin")
	if err := os.WriteFile(in, data, 0644); err != nil {
		return nil
	}
	out := filepath.Join(dir, "thumb.jpg")

	// Prefer a frame 1s in (avoids black openers); fall back to frame 0 for
	// clips shorter than that.
	base := []string{"-y", "-hide_banner", "-loglevel", "error", "-frames:v", "1", "-vf", "scale=320:-2"}
	cmd := exec.Command("ffmpeg", append([]string{"-ss", "1", "-i", in}, append(base, out)...)...)
	if err := cmd.Run(); err != nil {
		cmd = exec.Command("ffmpeg", append([]string{"-i", in}, append(base, out)...)...)
		if err := cmd.Run(); err != nil {
			return nil
		}
	}

	thumb, err := os.ReadFile(out)
	if err != nil || len(thumb) < 100 {
		return nil
	}
	return thumb
}
