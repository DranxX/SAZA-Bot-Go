package plugins

import (
	"strings"
	"testing"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func TestJsonPayloadKeepsFullExtendedText(t *testing.T) {
	msg := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
		Text: proto.String("Halo @136301424709652, mungkin maksud kamu perintah ini"),
		ContextInfo: &waE2E.ContextInfo{
			MentionedJID:    []string{"136301424709652@lid"},
			ForwardingScore: proto.Uint32(9999),
			IsForwarded:     proto.Bool(true),
			ForwardOrigin:   waE2E.ContextInfo_UNKNOWN.Enum(),
		},
		InviteLinkGroupTypeV2: waE2E.ExtendedTextMessage_DEFAULT.Enum(),
	}}
	out := jsonPayload(msg)
	// whatsmeow's proto spells this field "mentionedJID" (Baileys: "mentionedJid").
	for _, want := range []string{"extendedTextMessage", "mentionedJID", "forwardingScore", "9999", "forwardOrigin", "inviteLinkGroupTypeV2"} {
		if !strings.Contains(out, want) {
			t.Errorf("payload missing %q:\n%s", want, out)
		}
	}
}

func TestJsonPayloadStickerKeepsMediaKey(t *testing.T) {
	msg := &waE2E.Message{StickerMessage: &waE2E.StickerMessage{
		URL:        proto.String("https://mmg.whatsapp.net/x.enc"),
		DirectPath: proto.String("/v/x.enc"),
		MediaKey:   []byte{1, 2, 3},
		Mimetype:   proto.String("image/webp"),
	}}
	out := jsonPayload(msg)
	for _, want := range []string{"stickerMessage", "directPath", "mediaKey"} {
		if !strings.Contains(out, want) {
			t.Errorf("sticker payload missing %q:\n%s", want, out)
		}
	}
}

func TestJsonPayloadNilIsNull(t *testing.T) {
	if got := jsonPayload(nil); got != "null" {
		t.Fatalf("nil payload = %q, want null", got)
	}
}
