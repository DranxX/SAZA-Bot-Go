package plugins

// Tests for .runraw helpers: JSON block extraction, payload selection, and the
// protocol-message guard.

import (
	"strings"
	"testing"

	waBinary "go.mau.fi/whatsmeow/binary"
	waCommon "go.mau.fi/whatsmeow/proto/waCommon"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func TestExtractJSONObjects(t *testing.T) {
	got := extractJSONObjects(`pre {"a":{"b":1}} mid {"c":"}"} end`)
	if len(got) != 2 || got[0] != `{"a":{"b":1}}` || got[1] != `{"c":"}"}` {
		t.Fatalf("hasil salah: %q", got)
	}
	if got := extractJSONObjects("tanpa json"); got != nil {
		t.Fatalf("tanpa object harus nil, dapat %q", got)
	}
	if got := extractJSONObjects(`{"a":`); got != nil {
		t.Fatalf("object belum tertutup harus diabaikan, dapat %q", got)
	}
}

func TestParsePayloadsSkipsBrokenBlocks(t *testing.T) {
	sticker := &waE2E.Message{StickerMessage: &waE2E.StickerMessage{Mimetype: proto.String("image/webp")}}
	valid, err := protojson.Marshal(sticker)
	if err != nil {
		t.Fatal(err)
	}
	text := "```json\n" + string(valid) + "\n```\n```json\n{\"bukan\":\n```"
	payloads := parsePayloads(text)
	if len(payloads) != 1 || payloads[0].Msg.GetStickerMessage() == nil {
		t.Fatalf("payload valid harus terparse, block rusak dilewati: %d", len(payloads))
	}
}

func TestPickPayload(t *testing.T) {
	if n, err := pickPayload(3, ""); err != nil || n != 1 {
		t.Fatalf("default harus 1, dapat %d (%v)", n, err)
	}
	if n, err := pickPayload(3, " 2 "); err != nil || n != 2 {
		t.Fatalf("arg 2 harus 2, dapat %d (%v)", n, err)
	}
	for _, bad := range []string{"0", "4", "abc"} {
		if _, err := pickPayload(3, bad); err == nil {
			t.Fatalf("arg %q harus ditolak", bad)
		}
	}
	if _, err := pickPayload(0, ""); err == nil {
		t.Fatal("tanpa payload harus error")
	}
}

func TestValidateRunnable(t *testing.T) {
	if err := validateRunnable(&waE2E.Message{Conversation: proto.String("halo")}); err != nil {
		t.Fatalf("pesan biasa harus boleh: %v", err)
	}
	err := validateRunnable(&waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{}})
	if err == nil || !strings.Contains(err.Error(), "protocolMessage") {
		t.Fatalf("protocolMessage harus ditolak, dapat %v", err)
	}
}

func TestSendExtraForInteractive(t *testing.T) {
	extra := sendExtraFor(&waE2E.Message{InteractiveMessage: &waE2E.InteractiveMessage{}})
	if extra.AdditionalNodes == nil || len(*extra.AdditionalNodes) != 1 {
		t.Fatal("interactive message harus membawa biz addon node")
	}
	biz := (*extra.AdditionalNodes)[0]
	if biz.Tag != "biz" {
		t.Fatalf("root node harus biz, dapat %q", biz.Tag)
	}
	interactive, ok := biz.Content.([]waBinary.Node)
	if !ok || len(interactive) != 1 || interactive[0].Tag != "interactive" {
		t.Fatal("biz harus berisi satu node interactive")
	}
	if interactive[0].Attrs["type"] != "native_flow" || interactive[0].Attrs["v"] != "1" {
		t.Fatalf("attrs interactive salah: %v", interactive[0].Attrs)
	}
	flow, ok := interactive[0].Content.([]waBinary.Node)
	if !ok || len(flow) != 1 || flow[0].Tag != "native_flow" {
		t.Fatal("interactive harus berisi satu native_flow")
	}
	if flow[0].Attrs["name"] != "mixed" || flow[0].Attrs["v"] != "9" {
		t.Fatalf("attrs native_flow salah: %v", flow[0].Attrs)
	}

	if sendExtraFor(&waE2E.Message{Conversation: proto.String("x")}).AdditionalNodes != nil {
		t.Fatal("pesan biasa tidak boleh membawa addon node")
	}
}

// Only photo-poll children carry the association meta node on a regular
// message. Live photos and HD copies rely on the proto association alone —
// emitting the classifier for them makes receivers render an unknown message.
func TestAssociationMetaName(t *testing.T) {
	cases := map[waE2E.MessageAssociation_AssociationType]string{
		waE2E.MessageAssociation_MOTION_PHOTO:           "",
		waE2E.MessageAssociation_HD_IMAGE_DUAL_UPLOAD:   "",
		waE2E.MessageAssociation_HD_VIDEO_DUAL_UPLOAD:   "",
		waE2E.MessageAssociation_HEVC_VIDEO_DUAL_UPLOAD: "",
		waE2E.MessageAssociation_AV1_VIDEO_DUAL_UPLOAD:  "",
		waE2E.MessageAssociation_MEDIA_POLL:             "media_poll",
		waE2E.MessageAssociation_POLL_ADD_OPTION:        "poll_add_option",
		waE2E.MessageAssociation_MEDIA_ALBUM:            "",
		// whatsmeow already emits the sticker_annotation classifier itself.
		waE2E.MessageAssociation_STICKER_ANNOTATION: "",
	}
	for assocType, want := range cases {
		msg := associatedChild(assocType, "parent-1")
		if got := associationMetaName(msg); got != want {
			t.Errorf("%v: dapat %q, want %q", assocType, got, want)
		}
	}
	if got := associationMetaName(&waE2E.Message{Conversation: proto.String("x")}); got != "" {
		t.Fatalf("pesan tanpa association harus kosong, dapat %q", got)
	}

	extra := sendExtraFor(associatedChild(waE2E.MessageAssociation_MOTION_PHOTO, "p"))
	if extra.AdditionalNodes != nil {
		t.Fatalf("live photo child tidak boleh bawa meta node, dapat %+v", extra.AdditionalNodes)
	}
	extra = sendExtraFor(associatedChild(waE2E.MessageAssociation_MEDIA_POLL, "p"))
	if extra.AdditionalNodes == nil || len(*extra.AdditionalNodes) != 1 {
		t.Fatal("photo-poll child harus membawa satu meta node")
	}
	meta := (*extra.AdditionalNodes)[0]
	if meta.Tag != "meta" || meta.Attrs["message_association_type"] != "media_poll" {
		t.Fatalf("meta node salah: %+v", meta)
	}
}

// Replaying must repoint the child at the parent's new ID and at the chat the
// bundle is being sent to.
func TestRewriteAssociation(t *testing.T) {
	msg := associatedChild(waE2E.MessageAssociation_MOTION_PHOTO, "old-parent")
	rewriteAssociation(msg, map[string]types.MessageID{"old-parent": "new-parent"}, "120363000000000001@g.us")

	key := msg.GetMessageContextInfo().GetMessageAssociation().GetParentMessageKey()
	if key.GetID() != "new-parent" {
		t.Fatalf("parent ID tidak di-rewrite: %q", key.GetID())
	}
	if key.GetRemoteJID() != "120363000000000001@g.us" || !key.GetFromMe() {
		t.Fatalf("remote/fromMe salah: %q %v", key.GetRemoteJID(), key.GetFromMe())
	}

	// Parent not in the bundle: the original ID must stay untouched, because a
	// pasted single child still refers to the real message it belongs to.
	msg = associatedChild(waE2E.MessageAssociation_MEDIA_ALBUM, "outside-parent")
	rewriteAssociation(msg, map[string]types.MessageID{}, "chat@g.us")
	key = msg.GetMessageContextInfo().GetMessageAssociation().GetParentMessageKey()
	if key.GetID() != "outside-parent" || key.GetRemoteJID() != "" {
		t.Fatalf("payload di luar bundle tidak boleh diubah: %q %q", key.GetID(), key.GetRemoteJID())
	}

	plain := &waE2E.Message{Conversation: proto.String("x")}
	rewriteAssociation(plain, nil, "chat@g.us")
	if plain.GetMessageContextInfo() != nil {
		t.Fatal("pesan biasa tidak boleh diberi association")
	}
}

// The association may live inside an ephemeral wrapper; rewriting must find it
// without disturbing the wrapper.
func TestRewriteAssociationInsideWrapper(t *testing.T) {
	inner := associatedChild(waE2E.MessageAssociation_HD_IMAGE_DUAL_UPLOAD, "old-parent")
	msg := &waE2E.Message{EphemeralMessage: &waE2E.FutureProofMessage{Message: inner}}

	rewriteAssociation(msg, map[string]types.MessageID{"old-parent": "new-parent"}, "chat@g.us")
	key := inner.GetMessageContextInfo().GetMessageAssociation().GetParentMessageKey()
	if key.GetID() != "new-parent" {
		t.Fatalf("association di dalam wrapper tidak di-rewrite: %q", key.GetID())
	}
}

func associatedChild(assocType waE2E.MessageAssociation_AssociationType, parentID string) *waE2E.Message {
	return &waE2E.Message{
		MessageContextInfo: &waE2E.MessageContextInfo{
			MessageAssociation: &waE2E.MessageAssociation{
				AssociationType:  assocType.Enum(),
				ParentMessageKey: &waCommon.MessageKey{ID: proto.String(parentID)},
			},
		},
		AssociatedChildMessage: &waE2E.FutureProofMessage{Message: &waE2E.Message{
			VideoMessage: &waE2E.VideoMessage{Mimetype: proto.String("video/mp4")},
		}},
	}
}
