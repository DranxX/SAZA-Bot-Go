package plugins

// WebP timing + frame decoding for the sticker pipeline.
//
// Two jobs, two tools, chosen after measuring them against ffmpeg's own output:
//
//   - Pixels come from ffmpeg. Our first attempt decoded the ANMF frames in
//     pure Go on top of golang.org/x/image/webp; it built and returned the right
//     frame count and 512x512 boxes, but every frame was wrong (mean channel
//     difference ~14.8 levels vs ffmpeg, where the reference decoder scores
//     ~2.3). Wrong pixels in a sticker converter are worse than a build
//     dependency, so ffmpeg does the pixels.
//
//   - Timing comes from the container itself: the ANMF header carries the
//     per-frame delay, which ffmpeg's PNG dump would otherwise lose.
//
// ffmpeg is already a hard requirement for every other sticker command, and this
// keeps the bot free of cgo/libwebp, which is what made `CGO_ENABLED=0
// GOOS=android` builds work on Termux.

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// webpTiming is what the container tells us: frame count, delays in ms, canvas.
type webpTiming struct {
	Frames   int
	Delays   []int
	Canvas   image.Rectangle
	Animated bool
}

// parseWebpTiming walks the RIFF chunks for VP8X (canvas/animation flag) and
// ANMF (per-frame delay). It never decodes pixels.
func parseWebpTiming(data []byte) (webpTiming, error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return webpTiming{}, fmt.Errorf("not a WebP file")
	}
	var t webpTiming
	for offset := 12; offset+8 <= len(data); {
		fourcc := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		start := offset + 8
		end := start + size
		if size < 0 || end > len(data) {
			return webpTiming{}, fmt.Errorf("truncated %q chunk", fourcc)
		}
		payload := data[start:end]
		switch fourcc {
		case "VP8X":
			if len(payload) >= 10 {
				t.Animated = payload[0]&0x02 != 0
				w := int(readUint24(payload[4:7])) + 1
				h := int(readUint24(payload[7:10])) + 1
				t.Canvas = image.Rect(0, 0, w, h)
			}
		case "ANMF":
			if len(payload) >= 16 {
				t.Delays = append(t.Delays, int(readUint24(payload[12:15])))
			}
		}
		offset = end
		if size%2 == 1 {
			offset++
		}
	}
	t.Frames = len(t.Delays)
	return t, nil
}

// decodeAnimatedWebP returns the frames of a (possibly still) WebP plus their
// delays in milliseconds.
func decodeAnimatedWebP(data []byte) ([]image.Image, []int, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, nil, fmt.Errorf("ffmpeg is required to convert WebP stickers")
	}
	timing, _ := parseWebpTiming(data)

	dir, err := os.MkdirTemp("", "drx-webp-frames-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(dir)

	in := filepath.Join(dir, "in.webp")
	if err := os.WriteFile(in, data, 0600); err != nil {
		return nil, nil, err
	}

	pattern := filepath.Join(dir, "f_%05d.png")
	if out, err := exec.Command(ffmpeg, "-y", "-hide_banner", "-loglevel", "error",
		"-i", in, "-fps_mode", "passthrough", pattern).CombinedOutput(); err != nil {
		// Older ffmpeg lacks -fps_mode; retry without it before giving up.
		if out2, err2 := exec.Command(ffmpeg, "-y", "-hide_banner", "-loglevel", "error",
			"-i", in, pattern).CombinedOutput(); err2 != nil {
			return nil, nil, fmt.Errorf("ffmpeg WebP decode: %w: %s", err, strings.TrimSpace(string(out)+string(out2)))
		}
	}

	paths, err := filepath.Glob(filepath.Join(dir, "f_*.png"))
	if err != nil {
		return nil, nil, err
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		return nil, nil, fmt.Errorf("WebP contains no frames")
	}

	images := make([]image.Image, 0, len(paths))
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			return nil, nil, err
		}
		img, err := png.Decode(f)
		_ = f.Close()
		if err != nil {
			return nil, nil, fmt.Errorf("decode frame %s: %w", filepath.Base(p), err)
		}
		images = append(images, img)
	}

	delays := timing.Delays
	if len(delays) != len(images) {
		// Container timing missing or partial (some encoders): fall back to a
		// uniform frame rate so the video keeps a sensible speed.
		delays = make([]int, len(images))
		fps := ceilFPS(ffprobeFPS(ffmpeg, in))
		for i := range delays {
			delays[i] = 1000 / fps
		}
	}
	return images, delays, nil
}

// ffprobeFPS reads the average frame rate of a WebP file, defaulting to 10.
func ffprobeFPS(ffmpeg, path string) int {
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		return 10
	}
	_ = ffmpeg
	out, err := exec.Command(ffprobe, "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=avg_frame_rate",
		"-of", "default=noprint_wrappers=1:nokey=1", path).Output()
	if err != nil {
		return 10
	}
	parts := strings.SplitN(strings.TrimSpace(string(out)), "/", 2)
	if len(parts) == 2 {
		var num, den int
		if _, errN := fmt.Sscanf(parts[0], "%d", &num); errN == nil {
			if _, errD := fmt.Sscanf(parts[1], "%d", &den); errD == nil && den > 0 && num > 0 {
				fps := (num + den/2) / den
				if fps >= 1 && fps <= 50 {
					return fps
				}
			}
		}
	}
	return 10
}

func ceilFPS(fps int) int {
	if fps < 1 {
		return 1
	}
	return fps
}

func readUint24(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16
}
