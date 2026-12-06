package plugins

import (
	"testing"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func audioStickerMessage(audioKey, audioPath string) *waE2E.Message {
	return &waE2E.Message{StickerMessage: &waE2E.StickerMessage{
		Mimetype:   proto.String("image/webp"),
		MediaKey:   []byte{9, 9, 9},
		DirectPath: proto.String("/v/sticker"),
		Audio: &waE2E.StickerMessage_AudioMessage{AudioMessage: &waE2E.AudioMessage{
			Mimetype:   proto.String("audio/ogg; codecs=opus"),
			MediaKey:   []byte(audioKey),
			DirectPath: proto.String(audioPath),
			Seconds:    proto.Uint32(6),
		}},
	}}
}

func TestSoundStickerAudioBareSticker(t *testing.T) {
	audio := soundStickerAudio(audioStickerMessage("key", "/v/audio"))
	if audio == nil {
		t.Fatal("bare sound sticker audio not found")
	}
	if audio.GetSeconds() != 6 {
		t.Fatalf("seconds lost: %d", audio.GetSeconds())
	}
}

func TestSoundStickerAudioWrappedSticker(t *testing.T) {
	inner := audioStickerMessage("key", "/v/audio")
	wrapped := &waE2E.Message{AudioStickerMessage: &waE2E.FutureProofMessage{Message: inner}}
	audio := soundStickerAudio(wrapped)
	if audio == nil {
		t.Fatal("wrapped sound sticker audio not found")
	}
	if got := soundStickerAudio(&waE2E.Message{StickerMessage: &waE2E.StickerMessage{}}); got != nil {
		t.Fatal("plain sticker must not report audio")
	}
}

func TestMediaKeyOfPrefersFirstPresentField(t *testing.T) {
	if key := mediaKeyOf(nil); key != nil {
		t.Fatal("nil message must have no key")
	}
	if key := mediaKeyOf(&waE2E.Message{ImageMessage: &waE2E.ImageMessage{}}); key != nil {
		t.Fatal("empty image must have no key")
	}
	key := mediaKeyOf(&waE2E.Message{ImageMessage: &waE2E.ImageMessage{MediaKey: []byte{1, 2}}})
	if len(key) != 2 {
		t.Fatalf("image key lost: %v", key)
	}
	// View-once wrapper around a video: the unwrapped inner key is what counts.
	msg := &waE2E.Message{ViewOnceMessageV2: &waE2E.FutureProofMessage{
		Message: &waE2E.Message{VideoMessage: &waE2E.VideoMessage{MediaKey: []byte{3}}},
	}}
	if key := mediaKeyOf(unwrapForDownload(msg)); len(key) != 1 {
		t.Fatalf("unwrapped video key lost: %v", key)
	}
}

func TestPatchDirectPathTargetsTheCarryingField(t *testing.T) {
	img := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{}}
	patchDirectPath(img, "/v/fresh-image")
	if img.GetImageMessage().GetDirectPath() != "/v/fresh-image" {
		t.Fatal("image direct path not patched")
	}
	if img.GetVideoMessage() != nil {
		t.Fatal("unrelated field was set")
	}
	vid := &waE2E.Message{VideoMessage: &waE2E.VideoMessage{}}
	patchDirectPath(vid, "/v/fresh-video")
	if vid.GetVideoMessage().GetDirectPath() != "/v/fresh-video" {
		t.Fatal("video direct path not patched")
	}
	// A wrapper without any media field must be a no-op, not a panic.
	patchDirectPath(&waE2E.Message{}, "/v/none")
}

func TestUnwrapForDownloadReachesAudioStickerWrapper(t *testing.T) {
	wrapped := &waE2E.Message{AudioStickerMessage: &waE2E.FutureProofMessage{
		Message: &waE2E.Message{StickerMessage: &waE2E.StickerMessage{MediaKey: []byte{7}}},
	}}
	got := unwrapForDownload(wrapped)
	if got.GetAudioStickerMessage() == nil {
		t.Fatal("audio sticker wrapper was unwrapped away (downloadFromMsg needs it)")
	}
	if len(mediaKeyOf(got)) != 0 {
		t.Fatal("wrapper itself carries no media key by design")
	}
}
