package plugins

import (
	"testing"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func TestBuildReactStickerMessage(t *testing.T) {
	sticker := &waE2E.StickerMessage{
		URL:         proto.String("https://mmg.whatsapp.net/sticker"),
		DirectPath:  proto.String("/v/sticker"),
		MediaKey:    []byte{1, 2, 3},
		Mimetype:    proto.String("image/webp"),
		Width:       proto.Uint32(512),
		Height:      proto.Uint32(512),
		ContextInfo: &waE2E.ContextInfo{StanzaID: proto.String("old-context")},
	}
	chat, err := types.ParseJID("120363178124991525@g.us")
	if err != nil {
		t.Fatal(err)
	}
	quoted := &QuotedInfo{ID: "QUOTED123", FromMe: false, Participant: "136301424709652@lid"}

	msg := buildReactStickerMessage(sticker, chat, quoted)

	// Sticker must ride inside associatedChildMessage, not at the top level —
	// that is the shape real sticker annotations use on the wire.
	if msg.GetStickerMessage() != nil {
		t.Fatal("sticker must not sit at the message top level")
	}
	inner := msg.GetAssociatedChildMessage().GetMessage()
	if inner == nil || inner.GetStickerMessage() == nil {
		t.Fatal("sticker missing from associatedChildMessage")
	}
	// Media fields ride along untouched.
	if inner.GetStickerMessage().GetURL() != "https://mmg.whatsapp.net/sticker" {
		t.Fatalf("sticker URL lost: %q", inner.GetStickerMessage().GetURL())
	}
	// Original reply context must be cleared — the annotation replaces it.
	if inner.GetStickerMessage().GetContextInfo() != nil {
		t.Fatal("original ContextInfo not cleared")
	}
	assoc := msg.GetMessageContextInfo().GetMessageAssociation()
	if assoc.GetAssociationType() != waE2E.MessageAssociation_STICKER_ANNOTATION {
		t.Fatalf("association type = %v", assoc.GetAssociationType())
	}
	key := assoc.GetParentMessageKey()
	if key.GetID() != "QUOTED123" || key.GetRemoteJID() != chat.String() || key.GetParticipant() != "136301424709652@lid" {
		t.Fatalf("parent key = %+v", key)
	}
	if key.GetFromMe() {
		t.Fatal("FromMe should be false for an incoming message")
	}
}

func TestBuildReactStickerMessageFromMe(t *testing.T) {
	chat, _ := types.ParseJID("136301424709652@s.whatsapp.net")
	quoted := &QuotedInfo{ID: "OWNMSG", FromMe: true}
	msg := buildReactStickerMessage(&waE2E.StickerMessage{}, chat, quoted)
	key := msg.GetMessageContextInfo().GetMessageAssociation().GetParentMessageKey()
	if !key.GetFromMe() {
		t.Fatal("FromMe should be true for the owner's own message")
	}
	if key.GetParticipant() != "" {
		t.Fatalf("private chat should have no participant, got %q", key.GetParticipant())
	}
}
