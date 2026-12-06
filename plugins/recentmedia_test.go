package plugins

import (
	"testing"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func TestRememberAndLookupMedia(t *testing.T) {
	msg := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
		URL:        proto.String("https://mmg.whatsapp.net/img"),
		Mimetype:   proto.String("image/jpeg"),
		MediaKey:   []byte{1, 2, 3},
		DirectPath: proto.String("/v/img"),
	}}
	RememberMedia("msg-1", msg)

	got := LookupMedia("msg-1")
	if got == nil || got.GetImageMessage() == nil {
		t.Fatal("cached image media not found")
	}
	if got.GetImageMessage().GetURL() != "https://mmg.whatsapp.net/img" {
		t.Fatalf("url lost: %q", got.GetImageMessage().GetURL())
	}
	if LookupMedia("missing") != nil {
		t.Fatal("missing id should return nil")
	}
}

func TestRememberMediaCachesEveryMessageType(t *testing.T) {
	// Text must be cached too: .rawmsg dumps the arrival payload because
	// WhatsApp normalizes quoted text to plain conversation.
	RememberMedia("msg-text", &waE2E.Message{Conversation: proto.String("hi")})
	if got := LookupMedia("msg-text"); got == nil || got.GetConversation() != "hi" {
		t.Fatal("text message must be cached for .rawmsg")
	}
	RememberMedia("msg-nil", nil)
	if LookupMedia("msg-nil") != nil {
		t.Fatal("nil message must not be cached")
	}
}

func TestMessageHasMediaWrappers(t *testing.T) {
	cases := []struct {
		name string
		msg  *waE2E.Message
		want bool
	}{
		{"nil", nil, false},
		{"text", &waE2E.Message{Conversation: proto.String("hi")}, false},
		{"image", &waE2E.Message{ImageMessage: &waE2E.ImageMessage{}}, true},
		{"viewonce image", &waE2E.Message{ViewOnceMessageV2: &waE2E.FutureProofMessage{
			Message: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{}},
		}}, true},
		{"ephemeral video", &waE2E.Message{EphemeralMessage: &waE2E.FutureProofMessage{
			Message: &waE2E.Message{VideoMessage: &waE2E.VideoMessage{}},
		}}, true},
		{"lottie sticker", &waE2E.Message{LottieStickerMessage: &waE2E.FutureProofMessage{
			Message: &waE2E.Message{StickerMessage: &waE2E.StickerMessage{}},
		}}, true},
	}
	for _, tc := range cases {
		if got := messageHasMedia(tc.msg); got != tc.want {
			t.Errorf("%s: messageHasMedia = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestUnwrapForDownload(t *testing.T) {
	// View-once wrapper around an image must resolve to the image payload.
	msg := &waE2E.Message{ViewOnceMessageV2: &waE2E.FutureProofMessage{
		Message: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
			URL: proto.String("https://mmg.whatsapp.net/vo"),
		}},
	}}
	got := unwrapForDownload(msg)
	if got == nil || got.GetImageMessage() == nil {
		t.Fatal("unwrap did not reach the image payload")
	}
	if got.GetImageMessage().GetURL() != "https://mmg.whatsapp.net/vo" {
		t.Fatalf("url lost: %q", got.GetImageMessage().GetURL())
	}
	// Double wrapper: ephemeral > view-once > video.
	double := &waE2E.Message{EphemeralMessage: &waE2E.FutureProofMessage{
		Message: msg,
	}}
	got = unwrapForDownload(double)
	if got == nil || got.GetImageMessage() == nil {
		t.Fatal("double unwrap failed")
	}
}
