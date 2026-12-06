package plugins

// Tests for the associated-message cache and bundle assembly: live photos, HD
// dual uploads, albums and poll option images arrive as separate messages.

import (
	"testing"

	waCommon "go.mau.fi/whatsmeow/proto/waCommon"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func assocChild(id string, assocType waE2E.MessageAssociation_AssociationType, parentID string, index *int32) *waE2E.Message {
	msg := associatedChild(assocType, parentID)
	if index != nil {
		msg.GetMessageContextInfo().MessageAssociation.MessageIndex = index
	}
	return msg
}

func TestRememberAssociatedIndexesByParent(t *testing.T) {
	parent := "parent-live"
	RememberAssociated("child-live", assocChild("child-live", waE2E.MessageAssociation_MOTION_PHOTO, parent, nil))
	// Redelivery of the same message must not stack up.
	RememberAssociated("child-live", assocChild("child-live", waE2E.MessageAssociation_MOTION_PHOTO, parent, nil))

	got := LookupAssociated(parent)
	if len(got) != 1 {
		t.Fatalf("harus 1 child, dapat %d", len(got))
	}
	if got[0].ID != "child-live" || got[0].Msg.GetAssociatedChildMessage() == nil {
		t.Fatalf("child salah: %+v", got[0])
	}
	if got := LookupAssociated("parent-none"); got != nil {
		t.Fatalf("parent unknown harus nil, dapat %d", len(got))
	}
}

func TestRememberAssociatedIgnoresParentlessAndAnnotations(t *testing.T) {
	RememberAssociated("", assocChild("x", waE2E.MessageAssociation_MOTION_PHOTO, "p", nil))
	RememberAssociated("plain", &waE2E.Message{Conversation: proto.String("hi")})
	RememberAssociated("self", assocChild("self", waE2E.MessageAssociation_MOTION_PHOTO, "self", nil))
	RememberAssociated("annot", assocChild("annot", waE2E.MessageAssociation_STICKER_ANNOTATION, "p-annot", nil))

	if got := LookupAssociated("p"); got != nil {
		t.Fatalf("tanpa parent ID harus diabaikan, dapat %d", len(got))
	}
	if got := LookupAssociated("p-annot"); got != nil {
		t.Fatal("sticker annotation tidak boleh masuk cache pasangan")
	}
}

func TestLookupAssociatedSortsByMessageIndex(t *testing.T) {
	parent := "parent-album"
	i0, i1, i2 := int32(0), int32(1), int32(2)
	RememberAssociated("album-2", assocChild("album-2", waE2E.MessageAssociation_MEDIA_ALBUM, parent, &i2))
	RememberAssociated("album-0", assocChild("album-0", waE2E.MessageAssociation_MEDIA_ALBUM, parent, &i0))
	RememberAssociated("album-1", assocChild("album-1", waE2E.MessageAssociation_MEDIA_ALBUM, parent, &i1))

	got := LookupAssociated(parent)
	if len(got) != 3 {
		t.Fatalf("harus 3 item, dapat %d", len(got))
	}
	for i, want := range []string{"album-0", "album-1", "album-2"} {
		if got[i].ID != want {
			t.Fatalf("urutan item salah di %d: %q, want %q", i, got[i].ID, want)
		}
	}
}

// messageIndex is optional; without it insertion order is kept.
func TestLookupAssociatedKeepsInsertionOrderWithoutIndex(t *testing.T) {
	parent := "parent-noidx"
	RememberAssociated("a", assocChild("a", waE2E.MessageAssociation_MEDIA_ALBUM, parent, nil))
	RememberAssociated("b", assocChild("b", waE2E.MessageAssociation_MEDIA_ALBUM, parent, nil))

	got := LookupAssociated(parent)
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "b" {
		t.Fatalf("urutan masuk harus dipertahankan: %+v", got)
	}
}

// buildRawBundle walks up from an album item to the container and back down
// through every child.
func TestBuildRawBundleWalksToRoot(t *testing.T) {
	containerID := "container-1"
	RememberMedia(containerID, &waE2E.Message{
		AlbumMessage: &waE2E.AlbumMessage{ExpectedImageCount: proto.Uint32(2)},
	})
	RememberAssociated("item-1", assocChild("item-1", waE2E.MessageAssociation_MEDIA_ALBUM, containerID, nil))
	RememberAssociated("item-2", assocChild("item-2", waE2E.MessageAssociation_MEDIA_ALBUM, containerID, nil))
	RememberMedia("item-1", assocChild("item-1", waE2E.MessageAssociation_MEDIA_ALBUM, containerID, nil))

	rootID, bundle := buildRawBundle("item-1")
	if rootID != containerID {
		t.Fatalf("root harus container, dapat %q", rootID)
	}
	if len(bundle) != 3 {
		t.Fatalf("bundle harus container + 2 item, dapat %d", len(bundle))
	}
	if bundle[0].ID != containerID || bundle[0].Msg.GetAlbumMessage() == nil {
		t.Fatalf("payload pertama harus container: %+v", bundle[0].ID)
	}

	// Replying to the container directly yields the same bundle.
	rootID, bundle = buildRawBundle(containerID)
	if rootID != containerID || len(bundle) != 3 {
		t.Fatalf("bundle dari container salah: %q %d", rootID, len(bundle))
	}
}

// A live photo is an image parent plus an associated video child; a nested HD
// pair on the video must be included too.
func TestBuildRawBundleIncludesNestedChildren(t *testing.T) {
	parentID := "live-parent"
	childID := "live-child"
	RememberMedia(parentID, &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
		Mimetype: proto.String("image/jpeg"),
		ContextInfo: &waE2E.ContextInfo{
			PairedMediaType: waE2E.ContextInfo_MOTION_PHOTO_PARENT.Enum(),
		},
	}})
	RememberAssociated(childID, assocChild(childID, waE2E.MessageAssociation_MOTION_PHOTO, parentID, nil))
	RememberAssociated("hd-child", assocChild("hd-child", waE2E.MessageAssociation_HD_VIDEO_DUAL_UPLOAD, childID, nil))

	rootID, bundle := buildRawBundle(parentID)
	if rootID != parentID || len(bundle) != 3 {
		t.Fatalf("bundle harus parent + video + HD copy, dapat %q %d", rootID, len(bundle))
	}
	if bundle[1].ID != childID || bundle[2].ID != "hd-child" {
		t.Fatalf("urutan bundle salah: %+v", bundle)
	}
}

// Unknown IDs and association-less payloads must not fabricate a bundle.
func TestBuildRawBundleUnknownID(t *testing.T) {
	rootID, bundle := buildRawBundle("does-not-exist")
	if rootID != "does-not-exist" || bundle != nil {
		t.Fatalf("ID unknown harus nil, dapat %q %d", rootID, len(bundle))
	}
}

func TestAssociationOfUnwrapsEphemeral(t *testing.T) {
	inner := associatedChild(waE2E.MessageAssociation_HD_IMAGE_DUAL_UPLOAD, "p")
	wrapped := &waE2E.Message{EphemeralMessage: &waE2E.FutureProofMessage{Message: inner}}
	assoc := associationOf(wrapped)
	if assoc == nil || assoc.GetAssociationType() != waE2E.MessageAssociation_HD_IMAGE_DUAL_UPLOAD {
		t.Fatalf("association di dalam ephemeral tidak ketemu: %+v", assoc)
	}
	if assoc.GetParentMessageKey().GetID() != "p" {
		t.Fatalf("parent ID salah: %q", assoc.GetParentMessageKey().GetID())
	}
	if associationOf(&waE2E.Message{Conversation: proto.String("x")}) != nil {
		t.Fatal("pesan tanpa association harus nil")
	}
}

// The user's live photo payload: the parent alone must not be mistaken for a
// standalone photo once the child has been captured.
func TestLivePhotoBundleFromUserPayload(t *testing.T) {
	parentID := "UNIT-LIVE-PARENT"
	childID := "UNIT-LIVE-CHILD"
	parent := &waE2E.Message{
		ImageMessage: &waE2E.ImageMessage{
			Mimetype:   proto.String("image/jpeg"),
			FileLength: proto.Uint64(799119),
			ContextInfo: &waE2E.ContextInfo{
				PairedMediaType:  waE2E.ContextInfo_MOTION_PHOTO_PARENT.Enum(),
				StatusSourceType: waE2E.ContextInfo_IMAGE.Enum(),
			},
		},
	}
	child := &waE2E.Message{
		AssociatedChildMessage: &waE2E.FutureProofMessage{Message: &waE2E.Message{
			VideoMessage: &waE2E.VideoMessage{
				Mimetype:                        proto.String("video/mp4"),
				Seconds:                         proto.Uint32(2),
				MotionPhotoPresentationOffsetMS: proto.Uint64(2224),
				ContextInfo: &waE2E.ContextInfo{
					PairedMediaType: waE2E.ContextInfo_MOTION_PHOTO_CHILD.Enum(),
				},
			},
		}},
		MessageContextInfo: &waE2E.MessageContextInfo{
			MessageAssociation: &waE2E.MessageAssociation{
				AssociationType:  waE2E.MessageAssociation_MOTION_PHOTO.Enum(),
				ParentMessageKey: &waCommon.MessageKey{ID: proto.String(parentID)},
			},
		},
	}
	RememberMedia(parentID, parent)
	RememberAssociated(childID, child)

	rootID, bundle := buildRawBundle(parentID)
	if rootID != parentID || len(bundle) != 2 {
		t.Fatalf("live photo harus 2 payload, dapat %d", len(bundle))
	}
	if bundle[0].Msg.GetImageMessage().GetContextInfo().GetPairedMediaType() != waE2E.ContextInfo_MOTION_PHOTO_PARENT {
		t.Fatal("parent kehilangan penanda MOTION_PHOTO_PARENT")
	}
	if bundle[1].Msg.GetAssociatedChildMessage().GetMessage().GetVideoMessage().GetMotionPhotoPresentationOffsetMS() != 2224 {
		t.Fatal("child kehilangan offset presentasi motion photo")
	}

	// Replaying the bundle repoints the child at the parent's new ID.
	rewriteAssociation(bundle[1].Msg, map[string]types.MessageID{parentID: "new-parent"}, "chat@g.us")
	key := bundle[1].Msg.GetMessageContextInfo().GetMessageAssociation().GetParentMessageKey()
	if key.GetID() != "new-parent" {
		t.Fatalf("parent ID child tidak di-rewrite: %q", key.GetID())
	}
}
