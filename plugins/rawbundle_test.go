package plugins

// Regression: an old .rawmsg dump holding only the live-photo parent must
// still replay as a live photo after a restart, because the child is recovered
// from the association index/cache at replay time.

import (
	"testing"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func TestEnrichBundleRecoversMissingChild(t *testing.T) {
	const parentID = "ENRICH-LIVE-PARENT"
	const childID = "ENRICH-LIVE-CHILD"

	parent := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
		Mimetype: proto.String("image/jpeg"),
		ContextInfo: &waE2E.ContextInfo{
			PairedMediaType: waE2E.ContextInfo_MOTION_PHOTO_PARENT.Enum(),
		},
	}}
	child := assocChild(childID, waE2E.MessageAssociation_MOTION_PHOTO, parentID, nil)
	child.AssociatedChildMessage.GetMessage().VideoMessage.MotionPhotoPresentationOffsetMS = proto.Uint64(2565)

	// Simulate a dump captured before association indexing existed: only the
	// parent was stored. The child is in the association cache.
	RememberMedia(parentID, parent)
	RememberAssociated(childID, child)

	stored := []RawPayload{{ID: parentID, Msg: parent}}
	RememberRawDump("enrich-dump", stored)

	got := LookupRawDump("enrich-dump")
	if len(got) != 1 {
		t.Fatalf("dump lama harus 1 payload, dapat %d", len(got))
	}

	full := enrichBundle(got)
	if len(full) != 2 {
		t.Fatalf("enrich harus mengembalikan parent + child, dapat %d", len(full))
	}
	if full[1].ID != childID || full[1].Msg.GetAssociatedChildMessage() == nil {
		t.Fatalf("child tidak ditemukan: %+v", full[1])
	}

	// Replay shape: association points at the new parent and the classifier is
	// present on the wire.
	newIDs := map[string]types.MessageID{parentID: "3EB0ENRICHPARENT1"}
	msg := proto.Clone(full[1].Msg).(*waE2E.Message)
	rewriteAssociation(msg, newIDs, "chat@g.us")
	if msg.GetMessageContextInfo().GetMessageAssociation().GetParentMessageKey().GetID() != "3EB0ENRICHPARENT1" {
		t.Fatal("parent ID tidak di-rewrite saat enrich replay")
	}
	if associationMetaName(msg) != "" {
		t.Fatalf("live photo child tidak boleh bawa meta association, dapat %q", associationMetaName(msg))
	}
}

func TestEnrichBundleIsIdempotent(t *testing.T) {
	const parentID = "ENRICH-IDEMP-PARENT"
	const childID = "ENRICH-IDEMP-CHILD"
	RememberMedia(parentID, &waE2E.Message{Conversation: proto.String("parent")})
	RememberAssociated(childID, assocChild(childID, waE2E.MessageAssociation_MEDIA_ALBUM, parentID, nil))

	payloads := []RawPayload{
		{ID: parentID, Msg: &waE2E.Message{Conversation: proto.String("parent")}},
		{ID: childID, Msg: assocChild(childID, waE2E.MessageAssociation_MEDIA_ALBUM, parentID, nil)},
	}
	got := enrichBundle(payloads)
	if len(got) != 2 {
		t.Fatalf("enrich pada bundle lengkap harus tetap 2, dapat %d", len(got))
	}
	if got[0].ID != parentID || got[1].ID != childID {
		t.Fatalf("urutan bundle berubah: %+v", got)
	}
}
