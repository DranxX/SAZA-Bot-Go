package plugins

// Tests for the .rawmsg dump cache: payloads round-trip by dump message ID.

import (
	"testing"

	waCommon "go.mau.fi/whatsmeow/proto/waCommon"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func TestRawDumpRoundTrip(t *testing.T) {
	payloads := []RawPayload{
		{ID: "root-1", Msg: &waE2E.Message{Conversation: proto.String("halo")}},
		{ID: "child-1", Msg: &waE2E.Message{MessageContextInfo: &waE2E.MessageContextInfo{
			MessageAssociation: &waE2E.MessageAssociation{
				AssociationType:  waE2E.MessageAssociation_STICKER_ANNOTATION.Enum(),
				ParentMessageKey: &waCommon.MessageKey{ID: proto.String("parent-1")},
			},
		}}},
	}
	RememberRawDump("dump-1", payloads)

	got := LookupRawDump("dump-1")
	if len(got) != 2 {
		t.Fatalf("harus 2 payload, dapat %d", len(got))
	}
	if got[0].Msg.GetConversation() != "halo" {
		t.Fatal("payload pertama berubah")
	}
	if got[0].ID != "root-1" {
		t.Fatalf("ID payload pertama hilang: %q", got[0].ID)
	}
	if got[1].Msg.GetMessageContextInfo().GetMessageAssociation().GetParentMessageKey().GetID() != "parent-1" {
		t.Fatal("association payload kedua hilang")
	}
}

func TestRawDumpUnknownAndEmpty(t *testing.T) {
	if got := LookupRawDump("nope"); got != nil {
		t.Fatalf("ID unknown harus nil, dapat %d", len(got))
	}
	RememberRawDump("", nil)
	RememberRawDump("dump-empty", []RawPayload{{Msg: nil}})
	if got := LookupRawDump("dump-empty"); got != nil {
		t.Fatalf("dump tanpa payload valid harus nil, dapat %d", len(got))
	}
}
