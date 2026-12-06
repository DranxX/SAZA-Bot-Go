package plugins

// Tests for .rstc add: the sticker source resolution (raw dump → arrival
// cache → quoted copy → JSON text) and media-domain preservation for Lottie.

import (
	"testing"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func lottieStickerMsg() *waE2E.Message {
	return &waE2E.Message{StickerMessage: &waE2E.StickerMessage{
		Mimetype: proto.String("application/was"),
		IsLottie: proto.Bool(true),
		URL:      proto.String("https://mmg.whatsapp.net/sticker.enc"),
	}}
}

func TestRstcStickerSourcePrefersRawDump(t *testing.T) {
	RememberRawDump("rstc-dump-1", []RawPayload{
		{Msg: &waE2E.Message{Conversation: proto.String("bukan sticker")}},
		{Msg: lottieStickerMsg()},
	})
	got := rstcStickerSource(&Ctx{Quoted: &QuotedInfo{ID: "rstc-dump-1"}})
	if sticker := stickerContent(got); sticker == nil || !sticker.GetIsLottie() {
		t.Fatal("sticker dari rawdump harus dipilih")
	}
}

func TestRstcStickerSourceFromQuotedMessage(t *testing.T) {
	got := rstcStickerSource(&Ctx{Quoted: &QuotedInfo{ID: "rstc-unknown-1", Message: lottieStickerMsg()}})
	if sticker := stickerContent(got); sticker == nil || !sticker.GetIsLottie() {
		t.Fatal("sticker dari quoted message harus dipilih")
	}
}

func TestRstcStickerSourceFromQuotedText(t *testing.T) {
	raw, err := protojson.Marshal(lottieStickerMsg())
	if err != nil {
		t.Fatal(err)
	}
	got := rstcStickerSource(&Ctx{Quoted: &QuotedInfo{
		ID:   "rstc-unknown-2",
		Text: "```json\n" + string(raw) + "\n```",
	}})
	if sticker := stickerContent(got); sticker == nil || !sticker.GetIsLottie() {
		t.Fatal("sticker dari JSON di quoted text harus dipilih")
	}
}

func TestBuildReactStickerKeepsMediaDomainInfo(t *testing.T) {
	sticker := &waE2E.StickerMessage{
		URL: proto.String("https://mmg.whatsapp.net/sticker.enc"),
		ContextInfo: &waE2E.ContextInfo{
			StanzaID:        proto.String("quote-1"),
			QuotedMessage:   &waE2E.Message{Conversation: proto.String("x")},
			MediaDomainInfo: &waE2E.MediaDomainInfo{MediaKeyDomain: waE2E.MediaKeyDomain_MEDIA_KEY_DOMAIN_E2EE.Enum()},
		},
	}
	msg := buildReactStickerMessage(sticker, types.JID{}, &QuotedInfo{ID: "parent"})
	ci := msg.GetAssociatedChildMessage().GetMessage().GetStickerMessage().GetContextInfo()
	if ci == nil || ci.GetMediaDomainInfo() == nil {
		t.Fatal("mediaDomainInfo harus dipertahankan")
	}
	if ci.GetStanzaID() != "" || ci.GetQuotedMessage() != nil {
		t.Fatal("field quote harus dibuang")
	}
}

func TestBuildReactStickerDropsPlainContextInfo(t *testing.T) {
	sticker := &waE2E.StickerMessage{URL: proto.String("x"), ContextInfo: &waE2E.ContextInfo{StanzaID: proto.String("q")}}
	msg := buildReactStickerMessage(sticker, types.JID{}, &QuotedInfo{ID: "parent"})
	if msg.GetAssociatedChildMessage().GetMessage().GetStickerMessage().GetContextInfo() != nil {
		t.Fatal("contextInfo tanpa mediaDomainInfo harus dibuang (perilaku lama)")
	}
}
