package plugins

// Pure-Go animated WebP decoding.
//
// Why this file exists: the bot needs to read the frames of an animated WebP
// sticker (to convert one to an MP4/GIF). The obvious library for that,
// gen2brain/webp, reaches libwebp through ebitengine/purego, which needs cgo on
// Android and dlopens libwebp.so at runtime. That makes a plain `go build`
// fail on Termux and on every CGO-less or cross build.
//
// A still WebP is just VP8/VP8L inside a RIFF container, and golang.org/x/image/webp
// already decodes those in pure Go. An animated WebP only adds a container
// layer (VP8X + ANMF), so this file parses that layer and hands each frame to
// x/image/webp as if it were a standalone image. No cgo, no system library.

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"io"

	xwebp "golang.org/x/image/webp"
)

// webpFrame is one ANMF frame: its image, offset in the canvas, and duration.
type webpFrame struct {
	Image   image.Image
	DelayMS int
}

// decodeAnimatedWebP decodes every frame of a (possibly still) WebP file.
// A still file yields exactly one frame with delay 0.
func decodeAnimatedWebP(data []byte) ([]image.Image, []int, error) {
	frames, canvas, err := parseAnimatedWebP(data)
	if err != nil {
		return nil, nil, err
	}
	if len(frames) == 0 {
		return nil, nil, fmt.Errorf("WebP contains no frames")
	}

	images := make([]image.Image, 0, len(frames))
	delays := make([]int, 0, len(frames))
	for _, f := range frames {
		img := f.Image
		if !canvas.Empty() && (img.Bounds().Dx() != canvas.Dx() || img.Bounds().Dy() != canvas.Dy()) {
			// Frames may be sub-rectangles of the canvas; composite them so the
			// caller always gets full-size frames.
			out := image.NewRGBA(image.Rect(0, 0, canvas.Dx(), canvas.Dy()))
			draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Over)
			img = out
		}
		images = append(images, img)
		delays = append(delays, f.DelayMS)
	}
	return images, delays, nil
}

// parseAnimatedWebP walks the RIFF chunks and returns the frames plus the
// canvas size (nil when the file carries a single still frame).
func parseAnimatedWebP(data []byte) ([]webpFrame, image.Rectangle, error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return nil, image.Rectangle{}, fmt.Errorf("not a WebP file")
	}

	var (
		frames   []webpFrame
		canvas   image.Rectangle
		isAnim   bool
		stillRaw []byte // VP8/VP8L + ALPH of a still image
	)

	for offset := 12; offset+8 <= len(data); {
		fourcc := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		start := offset + 8
		end := start + size
		if size < 0 || end > len(data) {
			return nil, image.Rectangle{}, fmt.Errorf("truncated %q chunk", fourcc)
		}
		payload := data[start:end]
		// RIFF chunks are padded to an even length.
		next := end
		if size%2 == 1 {
			next++
		}

		switch fourcc {
		case "VP8X":
			if len(payload) < 10 {
				return nil, image.Rectangle{}, fmt.Errorf("short VP8X chunk")
			}
			flags := payload[0]
			isAnim = flags&0x02 != 0
			w := int(readUint24(payload[4:7])) + 1
			h := int(readUint24(payload[7:10])) + 1
			canvas = image.Rect(0, 0, w, h)
		case "ANMF":
			frame, err := parseANMFFrame(payload)
			if err != nil {
				return nil, image.Rectangle{}, err
			}
			frames = append(frames, frame)
		case "VP8 ", "VP8L", "ALPH":
			// Re-assemble a still image from its parts.
			stillRaw = appendChunk(stillRaw, fourcc, payload)
		}

		offset = next
	}

	if len(frames) > 0 {
		return frames, canvas, nil
	}
	if !isAnim && len(stillRaw) > 0 {
		img, err := decodeStillWebP(stillRaw, canvas)
		if err != nil {
			return nil, image.Rectangle{}, err
		}
		return []webpFrame{{Image: img}}, image.Rectangle{}, nil
	}
	// Some encoders write a plain still file with no VP8X at all.
	img, err := xwebp.Decode(bytesReader(data))
	if err != nil {
		return nil, image.Rectangle{}, fmt.Errorf("decode WebP: %w", err)
	}
	return []webpFrame{{Image: img}}, image.Rectangle{}, nil
}

// parseANMFFrame reads one ANMF chunk: 16-byte frame header followed by the
// frame's own sub-chunks (ALPH/VP8/VP8L).
func parseANMFFrame(payload []byte) (webpFrame, error) {
	if len(payload) < 16 {
		return webpFrame{}, fmt.Errorf("short ANMF chunk")
	}
	x := int(readUint24(payload[0:3])) * 2
	y := int(readUint24(payload[3:6])) * 2
	w := int(readUint24(payload[6:9])) + 1
	h := int(readUint24(payload[9:12])) + 1
	delay := int(readUint24(payload[12:15]))

	sub := payload[16:]
	raw, err := frameChunks(sub)
	if err != nil {
		return webpFrame{}, err
	}
	img, err := decodeStillWebP(raw, image.Rect(0, 0, w, h))
	if err != nil {
		return webpFrame{}, err
	}
	if x != 0 || y != 0 {
		// Keep the offset in the image bounds so the caller can composite it.
		b := img.Bounds()
		moved := image.NewRGBA(image.Rect(x, y, x+b.Dx(), y+b.Dy()))
		draw.Draw(moved, moved.Bounds(), img, b.Min, draw.Src)
		img = moved
	}
	return webpFrame{Image: img, DelayMS: delay}, nil
}

// frameChunks re-packs the sub-chunks of an ANMF frame into a standalone file.
func frameChunks(sub []byte) ([]byte, error) {
	var raw []byte
	for offset := 0; offset+8 <= len(sub); {
		fourcc := string(sub[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(sub[offset+4 : offset+8]))
		start := offset + 8
		end := start + size
		if size < 0 || end > len(sub) {
			// Some encoders omit the padding/size of the last chunk.
			break
		}
		switch fourcc {
		case "ALPH", "VP8 ", "VP8L":
			raw = appendChunk(raw, fourcc, sub[start:end])
		}
		offset = end
		if size%2 == 1 {
			offset++
		}
	}
	if raw == nil {
		return nil, fmt.Errorf("ANMF frame holds no image chunk")
	}
	return raw, nil
}

// decodeStillWebP wraps raw VP8/VP8L(+ALPH) chunks in a RIFF container and
// decodes them with the pure-Go x/image/webp decoder.
func decodeStillWebP(raw []byte, size image.Rectangle) (image.Image, error) {
	body := []byte("WEBP")
	if containsChunk(raw, "ALPH") || containsChunk(raw, "VP8L") {
		// VP8X advertises alpha/lossless to the decoder.
		vp8x := make([]byte, 10)
		if size.Dx() > 0 && size.Dy() > 0 {
			vp8x[0] = 0x10 // alpha flag
			putUint24(vp8x[4:7], uint32(size.Dx()-1))
			putUint24(vp8x[7:10], uint32(size.Dy()-1))
		}
		body = appendChunk(body, "VP8X", vp8x)
	}
	body = append(body, raw...)

	file := make([]byte, 0, len(body)+8)
	file = append(file, "RIFF"...)
	sizeBuf := make([]byte, 4)
	binary.LittleEndian.PutUint32(sizeBuf, uint32(len(body)))
	file = append(file, sizeBuf...)
	file = append(file, body...)

	img, err := xwebp.Decode(bytesReader(file))
	if err != nil {
		return nil, fmt.Errorf("decode WebP frame: %w", err)
	}
	return img, nil
}

// appendChunk appends a RIFF sub-chunk (fourcc + LE32 size + payload + pad).
func appendChunk(dst []byte, fourcc string, payload []byte) []byte {
	dst = append(dst, fourcc...)
	size := make([]byte, 4)
	binary.LittleEndian.PutUint32(size, uint32(len(payload)))
	dst = append(dst, size...)
	dst = append(dst, payload...)
	if len(payload)%2 == 1 {
		dst = append(dst, 0)
	}
	return dst
}

func containsChunk(raw []byte, fourcc string) bool {
	for offset := 0; offset+8 <= len(raw); {
		if string(raw[offset:offset+4]) == fourcc {
			return true
		}
		size := int(binary.LittleEndian.Uint32(raw[offset+4 : offset+8]))
		offset += 8 + size
		if size%2 == 1 {
			offset++
		}
	}
	return false
}

func readUint24(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16
}

func putUint24(b []byte, v uint32) {
	b[0] = byte(v)
	b[1] = byte(v >> 8)
	b[2] = byte(v >> 16)
}

type sliceReader struct {
	data []byte
	pos  int
}

func bytesReader(data []byte) io.Reader { return &sliceReader{data: data} }

func (r *sliceReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}
