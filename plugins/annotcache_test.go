package plugins

import (
	"testing"

	waCommon "go.mau.fi/whatsmeow/proto/waCommon"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func annotationFor(parentID string) *waE2E.Message {
	return &waE2E.Message{
		MessageContextInfo: &waE2E.MessageContextInfo{
			MessageSecret: []byte("01234567890123456789012345678901"),
			MessageAssociation: &waE2E.MessageAssociation{
				AssociationType: waE2E.MessageAssociation_STICKER_ANNOTATION.Enum(),
				ParentMessageKey: &waCommon.MessageKey{
					ID:        proto.String(parentID),
					RemoteJID: proto.String("120363000000000000@g.us"),
				},
			},
		},
		AssociatedChildMessage: &waE2E.FutureProofMessage{
			Message: &waE2E.Message{StickerMessage: &waE2E.StickerMessage{
				Mimetype: proto.String("image/webp"),
			}},
		},
	}
}

func TestRememberAnnotationIndexesByParent(t *testing.T) {
	RememberAnnotation(annotationFor("parent-a"))
	RememberAnnotation(annotationFor("parent-a"))

	got := LookupAnnotations("parent-a")
	if len(got) != 2 {
		t.Fatalf("expected 2 annotations for parent-a, got %d", len(got))
	}
	for _, msg := range got {
		assoc := msg.GetMessageContextInfo().GetMessageAssociation()
		if assoc.GetAssociationType() != waE2E.MessageAssociation_STICKER_ANNOTATION {
			t.Fatal("stored annotation lost its association type")
		}
		if len(msg.GetMessageContextInfo().GetMessageSecret()) != 32 {
			t.Fatal("stored annotation lost its message secret")
		}
	}
	if got := LookupAnnotations("parent-none"); got != nil {
		t.Fatalf("unknown parent must return nil, got %d", len(got))
	}
}

func TestRememberAnnotationIgnoresNonAnnotations(t *testing.T) {
	plain := &waE2E.Message{Conversation: proto.String("hi")}
	RememberAnnotation(plain)
	RememberAnnotation(nil)
	if got := LookupAnnotations(""); got != nil {
		t.Fatal("empty parent must return nil")
	}
	plainAssoc := &waE2E.Message{MessageContextInfo: &waE2E.MessageContextInfo{
		MessageAssociation: &waE2E.MessageAssociation{
			AssociationType:  waE2E.MessageAssociation_MEDIA_ALBUM.Enum(),
			ParentMessageKey: &waCommon.MessageKey{ID: proto.String("parent-b")},
		},
	}}
	RememberAnnotation(plainAssoc)
	if got := LookupAnnotations("parent-b"); got != nil {
		t.Fatal("non-sticker association must not be indexed")
	}
}
