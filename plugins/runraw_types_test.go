package plugins

// Per-type replay coverage for `.runraw`: every shape a real capture can hold
// is replayed through the same code path the handler uses, with a recording
// sender standing in for the WhatsApp client. This is what keeps photo, live
// photo, HD copy, album, live location, poll and video-note replays honest.

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

type sentRecord struct {
	chat  types.JID
	msg   *waE2E.Message
	extra whatsmeow.SendRequestExtra
}

type fakeSender struct {
	sent   []sentRecord
	seq    int
	failAt int
}

func (f *fakeSender) GenerateMessageID() types.MessageID {
	f.seq++
	return types.MessageID(fmt.Sprintf("3EB0TEST%06d", f.seq))
}

func (f *fakeSender) SendMessage(_ context.Context, to types.JID, msg *waE2E.Message, extra ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error) {
	if f.failAt > 0 && len(f.sent)+1 == f.failAt {
		return whatsmeow.SendResponse{}, fmt.Errorf("boom")
	}
	rec := sentRecord{chat: to, msg: msg}
	if len(extra) > 0 {
		rec.extra = extra[0]
	}
	f.sent = append(f.sent, rec)
	return whatsmeow.SendResponse{ID: string(rec.extra.ID)}, nil
}

const testChat = "6281234567890@s.whatsapp.net"

func testJID() types.JID {
	jid, _ := types.ParseJID(testChat)
	return jid
}

// imagePayload builds a still-image payload like `.rawmsg` captures it.
func imagePayload(id string) RawPayload {
	return RawPayload{ID: id, Msg: &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
		URL:           proto.String("https://mmg.whatsapp.net/x"),
		Mimetype:      proto.String("image/jpeg"),
		MediaKey:      []byte("key"),
		DirectPath:    proto.String("/v/t62/x"),
		FileSHA256:    []byte("sha"),
		FileEncSHA256: []byte("enc"),
	}}}
}

// motionPhotoChild is the accompanying video of a live photo: a video payload
// carrying a MOTION_PHOTO association to its parent image.
func motionPhotoChild(parentID string) RawPayload {
	msg := &waE2E.Message{VideoMessage: &waE2E.VideoMessage{
		URL:        proto.String("https://mmg.whatsapp.net/v"),
		Mimetype:   proto.String("video/mp4"),
		MediaKey:   []byte("key"),
		DirectPath: proto.String("/v/t62/v"),
	}}
	attachAssociation(msg, waE2E.MessageAssociation_MOTION_PHOTO, parentID)
	return RawPayload{ID: "child-live", Msg: msg}
}

// hdChild models the HD copy of a photo: an image payload associated to the SD
// parent as a media_album/HD child.
func hdChild(parentID string) RawPayload {
	msg := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
		URL:        proto.String("https://mmg.whatsapp.net/hd"),
		Mimetype:   proto.String("image/jpeg"),
		DirectPath: proto.String("/v/t62/hd"),
	}}
	attachAssociation(msg, waE2E.MessageAssociation_MEDIA_ALBUM, parentID)
	return RawPayload{ID: "child-hd", Msg: msg}
}

func attachAssociation(msg *waE2E.Message, kind waE2E.MessageAssociation_AssociationType, parentID string) {
	msg.MessageContextInfo = &waE2E.MessageContextInfo{
		MessageAssociation: &waE2E.MessageAssociation{
			AssociationType:  kind.Enum(),
			ParentMessageKey: &waCommon.MessageKey{ID: proto.String(parentID), RemoteJID: proto.String(testChat)},
		},
	}
}

func albumContainer(id string) RawPayload {
	return RawPayload{ID: id, Msg: &waE2E.Message{AlbumMessage: &waE2E.AlbumMessage{
		ExpectedImageCount: proto.Uint32(2),
		ExpectedVideoCount: proto.Uint32(0),
	}}}
}

func albumItem(parentID, id string) RawPayload {
	msg := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
		URL:        proto.String("https://mmg.whatsapp.net/item"),
		Mimetype:   proto.String("image/jpeg"),
		DirectPath: proto.String("/v/t62/item"),
	}}
	attachAssociation(msg, waE2E.MessageAssociation_MEDIA_ALBUM, parentID)
	return RawPayload{ID: id, Msg: msg}
}

func associationOfSent(t *testing.T, msg *waE2E.Message) *waE2E.MessageAssociation {
	t.Helper()
	holder := messageHoldingAssociation(msg)
	if holder == nil {
		t.Fatalf("sent payload carries no association")
	}
	return holder.GetMessageContextInfo().GetMessageAssociation()
}

// A plain photo must replay unchanged, with a fresh ID and no extra nodes.
func TestRunRawReplaysPhoto(t *testing.T) {
	sender := &fakeSender{}
	payload := imagePayload("photo-1")
	n, err := replayBundleWith(sender, testJID(), []RawPayload{payload})
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if n != 1 || len(sender.sent) != 1 {
		t.Fatalf("want 1 send, got %d (n=%d)", len(sender.sent), n)
	}
	got := sender.sent[0]
	if got.msg.GetImageMessage().GetMimetype() != "image/jpeg" {
		t.Fatalf("image payload was altered: %v", got.msg)
	}
	if got.extra.ID == "" || got.extra.ID == "photo-1" {
		t.Fatalf("want a fresh message ID, got %q", got.extra.ID)
	}
	if got.extra.AdditionalNodes != nil {
		t.Fatalf("plain photo should need no extra nodes, got %v", got.extra.AdditionalNodes)
	}
	if got.chat.String() != testChat {
		t.Fatalf("sent to %s", got.chat)
	}
}

// A live photo is image + associated video: the child must point at the replayed
// parent, and both must go out in order.
func TestRunRawReplaysLivePhotoPair(t *testing.T) {
	sender := &fakeSender{}
	payloads := []RawPayload{imagePayload("photo-1"), motionPhotoChild("photo-1")}
	n, err := replayBundleWith(sender, testJID(), payloads)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if n != 2 || len(sender.sent) != 2 {
		t.Fatalf("want 2 sends, got %d", len(sender.sent))
	}
	if sender.sent[0].msg.GetImageMessage() == nil {
		t.Fatalf("parent first: %v", sender.sent[0].msg)
	}
	child := sender.sent[1].msg
	if child.GetVideoMessage() == nil {
		t.Fatalf("child must stay a video payload: %v", child)
	}
	assoc := associationOfSent(t, child)
	parentID := string(sender.sent[0].extra.ID)
	if assoc.GetParentMessageKey().GetID() != parentID {
		t.Fatalf("child points at %q, want %q", assoc.GetParentMessageKey().GetID(), parentID)
	}
	if assoc.GetParentMessageKey().GetRemoteJID() != testChat || !assoc.GetParentMessageKey().GetFromMe() {
		t.Fatalf("child key not retargeted: %v", assoc.GetParentMessageKey())
	}
	if assoc.GetAssociationType() != waE2E.MessageAssociation_MOTION_PHOTO {
		t.Fatalf("association type lost: %v", assoc.GetAssociationType())
	}
}

// The HD copy of a photo travels as an associated child; the original payload
// must keep working after the rewrite (clones, no mutation of the capture).
func TestRunRawReplaysHDPairWithoutMutatingCapture(t *testing.T) {
	sender := &fakeSender{}
	parent := imagePayload("photo-1")
	child := hdChild("photo-1")
	if _, err := replayBundleWith(sender, testJID(), []RawPayload{parent, child}); err != nil {
		t.Fatalf("replay: %v", err)
	}
	assoc := associationOfSent(t, sender.sent[1].msg)
	if assoc.GetParentMessageKey().GetID() != string(sender.sent[0].extra.ID) {
		t.Fatalf("HD child not retargeted")
	}
	// The stored payload must still reference its original parent.
	original := child.Msg.GetMessageContextInfo().GetMessageAssociation().GetParentMessageKey().GetID()
	if original != "photo-1" {
		t.Fatalf("replay mutated the captured payload: %q", original)
	}
}

// An album is a container plus items; every item must be retargeted to the
// replayed container, in the order they were captured.
func TestRunRawReplaysAlbumBundle(t *testing.T) {
	sender := &fakeSender{}
	payloads := []RawPayload{
		albumContainer("album-1"),
		albumItem("album-1", "item-1"),
		albumItem("album-1", "item-2"),
	}
	n, err := replayBundleWith(sender, testJID(), payloads)
	if err != nil || n != 3 {
		t.Fatalf("replay: n=%d err=%v", n, err)
	}
	if sender.sent[0].msg.GetAlbumMessage() == nil {
		t.Fatalf("container first: %v", sender.sent[0].msg)
	}
	containerID := string(sender.sent[0].extra.ID)
	for i := 1; i < 3; i++ {
		assoc := associationOfSent(t, sender.sent[i].msg)
		if assoc.GetParentMessageKey().GetID() != containerID {
			t.Fatalf("item %d points at %q, want %q", i, assoc.GetParentMessageKey().GetID(), containerID)
		}
	}
}

// Some clients deliver an associated child inside `associatedChildMessage`;
// the retarget must reach inside that wrapper too.
func TestRunRawReplaysWrappedChild(t *testing.T) {
	sender := &fakeSender{}
	inner := motionPhotoChild("photo-1").Msg
	wrapped := &waE2E.Message{AssociatedChildMessage: &waE2E.FutureProofMessage{Message: inner}}
	if _, err := replayBundleWith(sender, testJID(), []RawPayload{imagePayload("photo-1"), {ID: "child", Msg: wrapped}}); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if len(sender.sent) != 2 {
		t.Fatalf("want 2 sends, got %d", len(sender.sent))
	}
	parentID := string(sender.sent[0].extra.ID)
	assoc := sender.sent[1].msg.GetAssociatedChildMessage().GetMessage().GetMessageContextInfo().GetMessageAssociation()
	if assoc.GetParentMessageKey().GetID() != parentID {
		t.Fatalf("wrapped child points at %q, want %q", assoc.GetParentMessageKey().GetID(), parentID)
	}
}

// Single-message types must survive replay untouched: live location, poll
// creation and video notes carry no association and need no extra nodes.
func TestRunRawReplaysSingleTypesUnchanged(t *testing.T) {
	cases := []struct {
		name string
		msg  *waE2E.Message
		get  func(*waE2E.Message) bool
	}{
		{
			name: "live location",
			msg: &waE2E.Message{LiveLocationMessage: &waE2E.LiveLocationMessage{
				DegreesLatitude:  proto.Float64(-6.2),
				DegreesLongitude: proto.Float64(106.8),
				AccuracyInMeters: proto.Uint32(15),
				SequenceNumber:   proto.Int64(7),
			}},
			get: func(m *waE2E.Message) bool { return m.GetLiveLocationMessage().GetSequenceNumber() == 7 },
		},
		{
			name: "poll creation",
			msg: &waE2E.Message{PollCreationMessage: &waE2E.PollCreationMessage{
				Name: proto.String("makan apa"),
				Options: []*waE2E.PollCreationMessage_Option{
					{OptionName: proto.String("nasi")},
					{OptionName: proto.String("mie")},
				},
				SelectableOptionsCount: proto.Uint32(1),
			}},
			get: func(m *waE2E.Message) bool { return len(m.GetPollCreationMessage().GetOptions()) == 2 },
		},
		{
			name: "video note",
			msg: &waE2E.Message{PtvMessage: &waE2E.VideoMessage{
				URL:      proto.String("https://mmg.whatsapp.net/ptv"),
				Mimetype: proto.String("video/mp4"),
			}},
			get: func(m *waE2E.Message) bool { return m.GetPtvMessage().GetMimetype() == "video/mp4" },
		},
		{
			name: "voice note",
			msg: &waE2E.Message{AudioMessage: &waE2E.AudioMessage{
				URL:      proto.String("https://mmg.whatsapp.net/audio"),
				Mimetype: proto.String("audio/ogg; codecs=opus"),
				PTT:      proto.Bool(true),
			}},
			get: func(m *waE2E.Message) bool { return m.GetAudioMessage().GetPTT() },
		},
		{
			name: "sticker",
			msg: &waE2E.Message{StickerMessage: &waE2E.StickerMessage{
				URL:      proto.String("https://mmg.whatsapp.net/sticker"),
				Mimetype: proto.String("image/webp"),
			}},
			get: func(m *waE2E.Message) bool { return m.GetStickerMessage().GetMimetype() == "image/webp" },
		},
		{
			name: "document",
			msg: &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{
				URL:      proto.String("https://mmg.whatsapp.net/doc"),
				FileName: proto.String("laporan.pdf"),
			}},
			get: func(m *waE2E.Message) bool { return m.GetDocumentMessage().GetFileName() == "laporan.pdf" },
		},
		{
			name: "contact",
			msg: &waE2E.Message{ContactMessage: &waE2E.ContactMessage{
				DisplayName: proto.String("Budi"),
				Vcard:       proto.String("BEGIN:VCARD"),
			}},
			get: func(m *waE2E.Message) bool { return m.GetContactMessage().GetDisplayName() == "Budi" },
		},
		{
			name: "location",
			msg: &waE2E.Message{LocationMessage: &waE2E.LocationMessage{
				DegreesLatitude:  proto.Float64(-6.2),
				DegreesLongitude: proto.Float64(106.8),
			}},
			get: func(m *waE2E.Message) bool { return m.GetLocationMessage().GetDegreesLatitude() == -6.2 },
		},
		{
			name: "text with link preview",
			msg: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
				Text: proto.String("cek https://example.com"),
			}},
			get: func(m *waE2E.Message) bool { return m.GetExtendedTextMessage().GetText() != "" },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sender := &fakeSender{}
			if _, err := replayBundleWith(sender, testJID(), []RawPayload{{ID: tc.name, Msg: tc.msg}}); err != nil {
				t.Fatalf("replay: %v", err)
			}
			if len(sender.sent) != 1 {
				t.Fatalf("want 1 send, got %d", len(sender.sent))
			}
			if !tc.get(sender.sent[0].msg) {
				t.Fatalf("payload altered: %v", sender.sent[0].msg)
			}
			if sender.sent[0].extra.AdditionalNodes != nil {
				t.Fatalf("%s should need no extra nodes", tc.name)
			}
		})
	}
}

// A refused payload must stop the whole bundle before anything is sent.
func TestRunRawRefusesProtocolBeforeSendingAnything(t *testing.T) {
	sender := &fakeSender{}
	payloads := []RawPayload{
		imagePayload("photo-1"),
		{ID: "revoke", Msg: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{}}},
	}
	_, err := replayBundleWith(sender, testJID(), payloads)
	if err == nil {
		t.Fatal("want a refusal")
	}
	if !strings.Contains(err.Error(), "ditolak") {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sender.sent) != 0 {
		t.Fatalf("refusal must not send anything, sent %d", len(sender.sent))
	}
}

// A failed send reports which payload failed and stops the rest.
func TestRunRawStopsAtFailingPayload(t *testing.T) {
	sender := &fakeSender{failAt: 2}
	payloads := []RawPayload{imagePayload("a"), imagePayload("b"), imagePayload("c")}
	_, err := replayBundleWith(sender, testJID(), payloads)
	if err == nil || !strings.Contains(err.Error(), "Payload 2/3 gagal") {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(sender.sent) != 1 {
		t.Fatalf("want 1 send before the failure, got %d", len(sender.sent))
	}
}

// The bundle cap must hold: one dump cannot blast hundreds of messages.
func TestRunRawCapBundle(t *testing.T) {
	sender := &fakeSender{}
	payloads := make([]RawPayload, rawBundleMaxPayloads+5)
	for i := range payloads {
		payloads[i] = imagePayload(fmt.Sprintf("p%d", i))
	}
	n, err := replayBundleWith(sender, testJID(), payloads)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if n != rawBundleMaxPayloads || len(sender.sent) != rawBundleMaxPayloads {
		t.Fatalf("cap not applied: n=%d sent=%d want %d", n, len(sender.sent), rawBundleMaxPayloads)
	}
}
