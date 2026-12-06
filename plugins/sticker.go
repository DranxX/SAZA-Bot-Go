package plugins

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"template-go/lib"
	"time"

	waProto "go.mau.fi/whatsmeow/proto/waE2E"
)

func init() {
	Register(&Plugin{Command: []string{"s"}, Description: "Convert image/video/GIF to sticker", Usage: "Reply foto/video + {p}s — atau kirim media dengan caption {p}s", Category: "sticker", Parallel: true, Handler: stickerHandler})
	Register(&Plugin{Command: []string{"toimg"}, Description: "Convert sticker or video to image", Category: "sticker", Parallel: true, Handler: toImageHandler})
	Register(&Plugin{Command: []string{"togif"}, Description: "Convert sticker or video to GIF", Category: "sticker", Parallel: true, Handler: toGIFHandler})
	Register(&Plugin{Command: []string{"tovid"}, Description: "Convert sticker or video to MP4", Category: "sticker", Parallel: true, Handler: toVideoHandler})
}

func stickerHandler(_ context.Context, c *Ctx) error {
	msg := c.Event.Message
	if c.Quoted != nil && c.Quoted.Message != nil {
		msg = c.Quoted.Message
	}
	msg = unwrapStickerInput(msg)
	if err := validateStickerInput(msg); err != nil {
		return c.Reply(err.Error())
	}
	data, mime, err := downloadFromMsg(c.Client, msg)
	if err != nil {
		return c.Replyf("Media download failed: %v", err)
	}
	if len(data) == 0 {
		return c.Reply("Media download returned empty data; .s supports image, video, and GIF only.")
	}
	if msg.GetImageMessage() != nil && !strings.HasPrefix(mime, "image/") {
		return c.Replyf("Unsupported image MIME type %q.", mime)
	}
	if msg.GetVideoMessage() != nil && !strings.HasPrefix(mime, "video/") {
		return c.Replyf("Unsupported video MIME type %q.", mime)
	}
	noAudio := hasArg(c.Args, "--no-audio")
	if strings.HasPrefix(mime, "video/") && !noAudio && hasAudioTrack(data) {
		duration := videoDuration(data)
		if duration <= 0 {
			return c.Reply("Can't make a sound sticker: video duration could not be read.")
		}
		if duration > 6 {
			duration = 6
		}
		sticker, audio, seconds, width, height, err := convertSoundSticker(data, uint32(duration))
		if err != nil {
			return c.Replyf("Sound sticker conversion failed: %v", err)
		}
		return c.SendAudioSticker(sticker, audio, true, "audio/ogg; codecs=opus", seconds, width, height)
	}

	animated := mime == "image/gif" || (strings.HasPrefix(mime, "video/") && (noAudio || !hasAudioTrack(data)))
	sticker, _, err := convertSticker(data, mime, animated)
	if err != nil {
		return c.Replyf("Sticker conversion failed: %v", err)
	}
	return c.SendSticker(sticker, animated)
}

func mediaCommand(c *Ctx, kind string) error {
	msg := c.Event.Message
	if c.Quoted != nil && c.Quoted.Message != nil {
		msg = c.Quoted.Message
	} else if c.Event != nil && c.Event.RawMessage != nil {
		msg = c.Event.RawMessage
	}
	msg = unwrapStickerInput(msg)
	if msg == nil {
		return c.Reply("Reply to media or send media with command as caption.")
	}
	stickerMsg := stickerContent(msg)
	audioMsg := (*waProto.AudioMessage)(nil)
	if stickerMsg != nil {
		audioMsg = stickerMsg.GetAudioMessage()
	}
	if audioMsg == nil && c.Quoted != nil {
		// Quoted replies strip the embedded audio; recover the descriptor that
		// was indexed when the sticker originally arrived.
		audioMsg = LookupAudioSticker(c.Quoted.ID)
	}
	isSound := audioMsg != nil
	var data, audio []byte
	var mime string
	var err error
	if stickerMsg != nil {
		data, err = c.Client.Download(context.Background(), stickerMsg)
		mime = stickerMsg.GetMimetype()
		if isSound {
			audio, err = c.Client.Download(context.Background(), audioMsg)
			if err != nil {
				if kind == "tovid" {
					return c.Replyf("Sticker audio download failed: %v", err)
				}
				audio, err = nil, nil // .togif is silent by design
			}
		}
	} else {
		data, mime, err = downloadFromMsg(c.Client, msg)
	}
	if err != nil {
		return c.Replyf("Media download failed: %v", err)
	}
	if len(data) == 0 {
		return c.Reply("Media download returned empty data.")
	}
	stickerAnimated := stickerMsg != nil && isAnimatedWebP(data)
	lib.Debugf("%s source=%s mime=%q isSound=%t stickerAnimated=%t bytes=%d", kind, messageMediaKind(msg), mime, isSound, stickerAnimated, len(data))

	switch kind {
	case "toimg":
		if stickerMsg != nil && !isWebP(data) {
			return c.Reply("Downloaded sticker data is not a valid WebP image.")
		}
		image, err := convertToPNG(data)
		if err != nil {
			return c.Replyf("Image conversion failed: %v", err)
		}
		return c.SendImage(image, "image/png", "")

	case "togif", "tovid":
		if stickerMsg != nil {
			if !isWebP(data) {
				return c.Reply("Downloaded sticker data is not a valid WebP image.")
			}
			if !isAnimatedWebP(data) {
				return c.Reply("Static sticker has no motion; use .toimg.")
			}
			if kind == "togif" {
				audio = nil
			}
			video, err := animatedStickerToMP4(data, audio)
			if err != nil {
				return c.Replyf("Sticker conversion failed: %v", err)
			}
			if kind == "togif" {
				return c.SendMP4GIF(video)
			}
			return c.SendVideoPlayback(video, false)
		}
		if !strings.HasPrefix(mime, "video/") {
			return c.Reply("This media has no motion; use .toimg.")
		}
		video, err := convertToMP4(data, nil, nil, kind == "tovid")
		if err != nil {
			return c.Replyf("Video conversion failed: %v", err)
		}
		if kind == "togif" {
			return c.SendMP4GIF(video)
		}
		return c.SendVideoPlayback(video, false)
	}
	return nil
}

func validateStickerInput(msg *waProto.Message) error {
	if msg == nil || msg.GetStickerMessage() != nil || msg.GetAudioStickerMessage() != nil || msg.GetAudioMessage() != nil || msg.GetDocumentMessage() != nil || msg.GetConversation() != "" || msg.GetExtendedTextMessage() != nil || msg.GetContactMessage() != nil || msg.GetLocationMessage() != nil || (msg.GetImageMessage() == nil && msg.GetVideoMessage() == nil) {
		return fmt.Errorf(".s supports image, video, and GIF only; stickers, audio, text, and other messages are not valid input")
	}
	return nil
}

func hasAudioTrack(data []byte) bool {
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		return false
	}
	cmd := exec.Command(ffprobe, "-v", "error", "-select_streams", "a:0", "-show_entries", "stream=codec_type", "-of", "default=noprint_wrappers=1:nokey=1", "pipe:0")
	cmd.Stdin = strings.NewReader(string(data))
	out, err := cmd.Output()
	return err == nil && strings.TrimSpace(string(out)) == "audio"
}

func videoDuration(data []byte) float64 {
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		return 0
	}
	cmd := exec.Command(ffprobe, "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", "pipe:0")
	cmd.Stdin = strings.NewReader(string(data))
	out, err := cmd.Output()
	if err != nil {
		return 0
	}
	duration, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || duration <= 0 {
		return 0
	}
	return duration
}

func unwrapStickerInput(msg *waProto.Message) *waProto.Message {
	for msg != nil {
		switch {
		case msg.GetEphemeralMessage() != nil:
			msg = msg.GetEphemeralMessage().GetMessage()
		case msg.GetViewOnceMessageV2() != nil:
			msg = msg.GetViewOnceMessageV2().GetMessage()
		case msg.GetDocumentWithCaptionMessage() != nil:
			msg = msg.GetDocumentWithCaptionMessage().GetMessage()
		default:
			return msg
		}
	}
	return nil
}

func isWebP(data []byte) bool {
	return len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
}

func isAnimatedWebP(data []byte) bool {
	return isWebP(data) && len(data) >= 21 && string(data[12:16]) == "VP8X" && data[20]&0x02 != 0
}

func animatedWebPToMP4(sticker []byte) ([]byte, error) {
	return animatedStickerToMP4(sticker, nil)
}

// decodeWebPFrames returns every frame of a (possibly animated) WebP sticker
// plus its per-frame delay in milliseconds. The container parsing and the frame
// decoding are both pure Go (webp_anim.go), so building the bot never needs
// cgo, libwebp or a system WebP library — see that file for the details.
func decodeWebPFrames(data []byte) ([]image.Image, []int, error) {
	return decodeAnimatedWebP(data)
}

func webPFrameRate(delays []int) int {
	total := 0
	for _, delay := range delays {
		if delay > 0 {
			total += delay
		}
	}
	if total <= 0 || len(delays) == 0 {
		return 10
	}
	fps := (len(delays)*1000 + total/2) / total
	if fps < 1 {
		return 1
	}
	if fps > 50 {
		return 50
	}
	return fps
}

func webPFramesToMP4(sticker, audio []byte) ([]byte, error) {
	images, delays, err := decodeWebPFrames(sticker)
	if err != nil {
		return nil, fmt.Errorf("decode WebP: %w", err)
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, fmt.Errorf("ffmpeg is required")
	}
	dir, err := os.MkdirTemp("", "drx-webp-video-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	for i, frame := range images {
		file, err := os.Create(filepath.Join(dir, fmt.Sprintf("frame_%04d.png", i)))
		if err != nil {
			return nil, err
		}
		err = png.Encode(file, frame)
		_ = file.Close()
		if err != nil {
			return nil, err
		}
	}
	out := filepath.Join(dir, "out.mp4")
	args := []string{"-y", "-hide_banner", "-loglevel", "error", "-framerate", strconv.Itoa(webPFrameRate(delays)), "-i", filepath.Join(dir, "frame_%04d.png")}
	if len(audio) != 0 {
		audioPath := filepath.Join(dir, "audio.ogg")
		if err := os.WriteFile(audioPath, audio, 0600); err != nil {
			return nil, err
		}
		args = append(args, "-i", audioPath, "-map", "0:v:0", "-map", "1:a:0", "-shortest", "-c:a", "aac")
	} else {
		args = append(args, "-an")
	}
	args = append(args, "-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart", out)
	if output, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, output)
	}
	return os.ReadFile(out)
}

func messageMediaKind(msg *waProto.Message) string {
	switch {
	case msg == nil:
		return "nil"
	case msg.GetStickerMessage() != nil:
		return "sticker"
	case msg.GetAudioStickerMessage() != nil:
		return "audioSticker"
	case msg.GetVideoMessage() != nil:
		return "video"
	case msg.GetImageMessage() != nil:
		return "image"
	case msg.GetDocumentMessage() != nil:
		return "document"
	default:
		return "other"
	}
}

func stickerContent(msg *waProto.Message) *waProto.StickerMessage {
	if msg == nil {
		return nil
	}
	if sticker := msg.GetStickerMessage(); sticker != nil {
		return sticker
	}
	if wrapper := msg.GetAudioStickerMessage(); wrapper != nil && wrapper.GetMessage() != nil {
		return wrapper.GetMessage().GetStickerMessage()
	}
	if wrapper := msg.GetLottieStickerMessage(); wrapper != nil && wrapper.GetMessage() != nil {
		return wrapper.GetMessage().GetStickerMessage()
	}
	return nil
}

func audioStickerContent(msg *waProto.Message) *waProto.StickerMessage {
	if sticker := stickerContent(msg); sticker != nil && sticker.GetAudioMessage() != nil {
		return sticker
	}
	return nil
}

func conversionSource(c *Ctx) (*waProto.Message, []byte, string, error) {
	msg := c.Event.Message
	if c.Quoted != nil && c.Quoted.Message != nil {
		msg = c.Quoted.Message
	}
	data, mime, err := downloadFromMsg(c.Client, msg)
	return msg, data, mime, err
}

func hasArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func convertToPNG(data []byte) ([]byte, error) {
	if isWebP(data) {
		images, _, err := decodeWebPFrames(data)
		if err != nil {
			return nil, fmt.Errorf("decode WebP: %w", err)
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, images[0]); err != nil {
			return nil, err
		}
		return buf.Bytes(), nil
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, fmt.Errorf("ffmpeg is required")
	}
	dir, err := os.MkdirTemp("", "drx-image-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "input"), filepath.Join(dir, "output.png")
	if err := os.WriteFile(in, data, 0600); err != nil {
		return nil, err
	}
	if output, err := exec.Command(ffmpeg, "-y", "-hide_banner", "-loglevel", "error", "-i", in, "-frames:v", "1", out).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, output)
	}
	return os.ReadFile(out)
}

func animatedStickerToMP4(sticker, audio []byte) ([]byte, error) {
	if !isWebP(sticker) {
		return nil, fmt.Errorf("input is not a WebP sticker")
	}
	return webPFramesToMP4(sticker, audio)
}

func convertToMP4(video, sticker, audio []byte, keepAudio bool) ([]byte, error) {
	if len(sticker) != 0 {
		if !keepAudio {
			audio = nil
		}
		return webPFramesToMP4(sticker, audio)
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, fmt.Errorf("ffmpeg is required")
	}
	dir, err := os.MkdirTemp("", "drx-video-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "output.mp4")
	args := []string{"-y", "-hide_banner", "-loglevel", "error"}
	in := filepath.Join(dir, "input")
	if err := os.WriteFile(in, video, 0600); err != nil {
		return nil, err
	}
	args = append(args, "-i", in, "-map", "0:v:0")
	if keepAudio {
		args = append(args, "-map", "0:a:0?")
	} else {
		args = append(args, "-an")
	}
	args = append(args, "-t", "6", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart", out)
	if output, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("ffmpeg: %w: %s", err, output)
	}
	return os.ReadFile(out)
}

func toImageHandler(_ context.Context, c *Ctx) error { return mediaCommand(c, "toimg") }
func toGIFHandler(_ context.Context, c *Ctx) error   { return mediaCommand(c, "togif") }
func toVideoHandler(_ context.Context, c *Ctx) error { return mediaCommand(c, "tovid") }

func convertSoundSticker(data []byte, duration uint32) (sticker, audio []byte, seconds, width, height uint32, err error) {
	if duration == 0 {
		duration = 1
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, nil, 0, 0, 0, fmt.Errorf("ffmpeg is required")
	}
	_ = ffmpeg // availability probe only; the command below uses the literal name
	dir, err := os.MkdirTemp("", "drx-sound-sticker-*")
	if err != nil {
		return nil, nil, 0, 0, 0, err
	}
	defer os.RemoveAll(dir)
	in, audioPath := filepath.Join(dir, "input.mp4"), filepath.Join(dir, "audio.ogg")
	if err := os.WriteFile(in, data, 0600); err != nil {
		return nil, nil, 0, 0, 0, err
	}
	sticker, err = encodeAnimatedSticker(in, fmt.Sprint(duration))
	if err != nil {
		return nil, nil, 0, 0, 0, err
	}
	// Sound-sticker audio must be mono 48 kHz opus: stereo tracks make WhatsApp
	// refuse playback with "Tidak bisa memutar suara stiker".
	cmd := exec.Command("ffmpeg", "-y", "-hide_banner", "-loglevel", "error", "-i", in,
		"-map", "0:a:0", "-vn", "-t", fmt.Sprint(duration),
		"-map_metadata", "-1", "-c:a", "libopus", "-b:a", "64k",
		"-ar", "48000", "-ac", "1", "-f", "ogg", audioPath)
	if output, runErr := cmd.CombinedOutput(); runErr != nil {
		return nil, nil, 0, 0, 0, fmt.Errorf("audio track: %w: %s", runErr, output)
	}
	audio, err = os.ReadFile(audioPath)
	if err != nil {
		return nil, nil, 0, 0, 0, err
	}
	// The client links audio to a sticker through the 0x5741 EXIF entry inside
	// the WebP (sound-sha256). Without it the receiver shows the sticker and
	// refuses the audio however correct the payload is.
	sticker, err = lib.AttachSoundMetadata(sticker, audio)
	if err != nil {
		return nil, nil, 0, 0, 0, fmt.Errorf("sound metadata: %w", err)
	}
	return sticker, audio, duration, 512, 512, nil
}

// maxStickerBytes is WhatsApp's animated sticker limit. Larger files are
// re-encoded leaner instead of being sent half-broken.
const maxStickerBytes = 1024 * 1024

type stickerProfile struct{ quality, fps int }

// encodeAnimatedTry tries a direct encode, a colour-normalised encode, then a
// two-pass pipeline. The last path decodes to PNG and re-encodes from those
// PNGs with a fresh filter graph: ordinary RGB frames carry no broken colour
// metadata, which is what libwebp needs when the source video's colour space
// is invalid. Verified with ffmpeg 7.1.5 on the deployment VM.
func encodeAnimatedTry(ffmpeg, input, out string, profile stickerProfile, duration, dir string) error {
	base := []string{"-y", "-hide_banner", "-loglevel", "error", "-i", input, "-map", "0:v:0", "-an", "-vf"}
	webTail := []string{"-loop", "0", "-c:v", "libwebp", "-lossless", "0", "-q:v", strconv.Itoa(profile.quality), "-f", "webp", "-t", duration, out}

	var lastErr error
	for _, vf := range []string{
		fmt.Sprintf("fps=%d,%s", profile.fps, stickerScaleFilter),
		fmt.Sprintf("fps=%d,%s", profile.fps, stickerSafeScaleFilter),
	} {
		args := append(append(append([]string(nil), base...), vf), webTail...)
		if output, err := exec.Command(ffmpeg, args...).CombinedOutput(); err == nil {
			return nil
		} else {
			lastErr = fmt.Errorf("ffmpeg: %w: %s", err, output)
		}
	}

	frames := filepath.Join(dir, fmt.Sprintf("frames_%d_%d", profile.fps, profile.quality))
	if err := os.MkdirAll(frames, 0700); err != nil {
		return err
	}
	decodeVF := fmt.Sprintf("fps=%d,%s", profile.fps, stickerSafeScaleFilter)
	decodeArgs := []string{"-y", "-hide_banner", "-loglevel", "error", "-i", input, "-map", "0:v:0", "-an",
		"-vf", decodeVF, "-f", "image2", filepath.Join(frames, "frame_%04d.png")}
	if output, err := exec.Command(ffmpeg, decodeArgs...).CombinedOutput(); err != nil {
		return fmt.Errorf("%v; decode to PNG: %w: %s", lastErr, err, output)
	}
	encodeArgs := []string{"-y", "-hide_banner", "-loglevel", "error", "-framerate", strconv.Itoa(profile.fps),
		"-i", filepath.Join(frames, "frame_%04d.png"), "-loop", "0", "-c:v", "libwebp", "-lossless", "0",
		"-q:v", strconv.Itoa(profile.quality), "-f", "webp", "-t", duration, out}
	if output, err := exec.Command(ffmpeg, encodeArgs...).CombinedOutput(); err != nil {
		return fmt.Errorf("%v; encode PNG to WebP: %w: %s", lastErr, err, output)
	}
	return nil
}

// colourProbe is the subset of a video stream's colour description that
// ffmpeg's filter graph refuses to negotiate.
type colourProbe struct {
	codec string
	bad   bool
}

// probeColour reads the codec name plus the three VUI colour tags. H.264 and
// H.265 permit the literal value 3 ("reserved") in the colour description, but
// libavfilter only accepts real enumerants, so the graph aborts with
// "Invalid color space" before any filter runs.
func probeColour(ffprobe, input string) colourProbe {
	var p colourProbe
	out, err := exec.Command(ffprobe, "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=codec_name,color_primaries,color_transfer,colorspace",
		"-of", "default=nw=1", input).Output()
	if err != nil {
		return p
	}
	for _, line := range strings.Split(string(out), "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch key {
		case "codec_name":
			p.codec = value
		case "color_primaries", "color_transfer", "colorspace":
			if value == "reserved" || value == "unknown" {
				p.bad = true
			}
		}
	}
	return p
}

// repairColourTags clears reserved colour tags by rewriting them to BT.709 in a
// stream-copy remux. This has to be a separate pass: the tags live in the codec
// extradata (avcC/hvcC), and a bitstream filter only rewrites that while
// muxing. Adding -bsf:v to a decode command has no effect, because the decoder
// reads its parameter sets from the container, not from the packets.
func repairColourTags(ffmpeg, ffprobe, input, dir string) string {
	if ffprobe == "" {
		return input
	}
	p := probeColour(ffprobe, input)
	if !p.bad {
		return input
	}
	var bsf string
	switch p.codec {
	case "h264":
		bsf = "h264_metadata=colour_primaries=1:transfer_characteristics=1:matrix_coefficients=1"
	case "hevc":
		bsf = "hevc_metadata=colour_primaries=1:transfer_characteristics=1:matrix_coefficients=1"
	default:
		// Nothing to rewrite in the bitstream; let the caller's fallbacks run.
		return input
	}
	out := filepath.Join(dir, "colour-fixed.mkv")
	args := []string{"-y", "-hide_banner", "-loglevel", "error", "-i", input,
		"-map", "0:v:0", "-an", "-c", "copy", "-bsf:v", bsf, out}
	if output, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
		lib.LogTag("STICKER", "colour repair (%s) failed: %v: %s", p.codec, err, output)
		return input
	}
	if still := probeColour(ffprobe, out); still.bad {
		lib.LogTag("STICKER", "colour repair (%s) left reserved tags in place", p.codec)
		return input
	}
	lib.LogTag("STICKER", "repaired %s colour tags (reserved -> bt709)", p.codec)
	return out
}

func encodeAnimatedSticker(input, duration string) ([]byte, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, fmt.Errorf("ffmpeg is required")
	}
	dir, err := os.MkdirTemp("", "drx-anim-sticker-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	source := input
	ffprobe, _ := exec.LookPath("ffprobe")
	input = repairColourTags(ffmpeg, ffprobe, input, dir)
	profiles := []stickerProfile{{60, 12}, {45, 10}, {35, 8}}
	var lastErr error
	for i, profile := range profiles {
		out := filepath.Join(dir, fmt.Sprintf("out_%d.webp", i))
		if err := encodeAnimatedTry(ffmpeg, input, out, profile, duration, dir); err != nil {
			lastErr = err
			continue
		}
		sticker, readErr := os.ReadFile(out)
		if readErr != nil {
			lastErr = readErr
			continue
		}
		frames, _, decodeErr := decodeWebPFrames(sticker)
		if decodeErr != nil || len(frames) < 2 {
			lastErr = fmt.Errorf("animated sticker has %d frame(s)", len(frames))
			continue
		}
		if len(sticker) <= maxStickerBytes || i == len(profiles)-1 {
			return sticker, nil
		}
		lastErr = fmt.Errorf("sticker is %d bytes", len(sticker))
	}
	if lastErr == nil {
		return nil, fmt.Errorf("animated sticker encoding produced no frames")
	}
	return nil, fmt.Errorf("%w%s", lastErr, diagnoseStickerInput(source))
}

// diagnoseStickerInput records the exact stream metadata of a failing input and
// keeps a copy on disk. Guessing filter combinations is not viable when the
// source video carries a colour space declaration ffmpeg rejects at graph init.
func diagnoseStickerInput(input string) string {
	var detail strings.Builder
	if ffprobe, err := exec.LookPath("ffprobe"); err == nil {
		out, _ := exec.Command(ffprobe, "-v", "error", "-select_streams", "v:0",
			"-show_entries", "stream=codec_name,pix_fmt,colorspace,color_range,width,height,r_frame_rate",
			"-of", "default=nw=1", input).CombinedOutput()
		if len(out) > 0 {
			detail.WriteString(" | ffprobe: ")
			detail.WriteString(strings.ReplaceAll(strings.TrimSpace(string(out)), "\n", ";"))
		}
	}
	dir := filepath.Join("db", "tmp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return detail.String()
	}
	data, err := os.ReadFile(input)
	if err != nil || len(data) == 0 {
		return detail.String()
	}
	path := filepath.Join(dir, fmt.Sprintf("sticker-fail-%d.bin", time.Now().UnixMilli()))
	if err := os.WriteFile(path, data, 0o600); err == nil {
		lib.LogTag("STICKER", "saved failing input to %s (%d bytes)", path, len(data))
		detail.WriteString(" | saved input: ")
		detail.WriteString(path)
	}
	return detail.String()
}

// pad must run before format=yuva420p: converting first makes the padded
// area opaque, and libwebp then fills the transparent border with black.
const stickerScaleFilter = "scale=512:512:flags=lanczos:force_original_aspect_ratio=decrease,pad=512:512:(ow-iw)/2:(oh-ih)/2:color=0x00000000,format=yuva420p,setsar=1"

// stickerSafeScaleFilter is the fallback for inputs with an invalid color
// space declaration. setparams overrides the broken metadata before the scale,
// and RGBA avoids a second YUV conversion inside the libwebp encoder.
const stickerSafeScaleFilter = "setparams=colorspace=bt709:color_primaries=bt709:color_trc=bt709," +
	"scale=512:512:flags=lanczos:force_original_aspect_ratio=decrease," +
	"pad=512:512:(ow-iw)/2:(oh-ih)/2:color=0x00000000,format=rgba,setsar=1"

func convertSticker(data []byte, mime string, animated bool) ([]byte, bool, error) {
	if !strings.HasPrefix(mime, "image/") && !strings.HasPrefix(mime, "video/") {
		return nil, false, fmt.Errorf("unsupported media type %q", mime)
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, false, fmt.Errorf("ffmpeg is required")
	}
	dir, err := os.MkdirTemp("", "drx-sticker-*")
	if err != nil {
		return nil, false, err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "input"), filepath.Join(dir, "output.webp")
	if err := os.WriteFile(in, data, 0600); err != nil {
		return nil, false, err
	}
	if animated {
		result, err := encodeAnimatedSticker(in, "6")
		return result, true, err
	}
	args := []string{"-y", "-hide_banner", "-loglevel", "error", "-i", in, "-vf", stickerScaleFilter,
		"-frames:v", "1", "-c:v", "libwebp", "-lossless", "0", "-q:v", "80", out}
	if output, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
		return nil, false, fmt.Errorf("ffmpeg: %w: %s", err, output)
	}
	result, err := os.ReadFile(out)
	return result, false, err
}
