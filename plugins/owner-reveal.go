package plugins

// .rvo / .reveal / .resend — re-send quoted media as a normal message.
// View-once media arrives from the server stripped of its descriptor (WhatsApp
// does not forward view-once media to linked devices), so the handler falls
// back to the copy captured at arrival, then to a media retry receipt asking
// the sender's phone to re-upload. When nothing recoverable exists it replies
// the linked-device policy notice instead of a raw download error.

import (
	"context"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/proto/waMmsRetry"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
	"template-go/lib"
)

func init() {
	Register(&Plugin{
		Command:     []string{"reveal"},
		Aliases:     []string{"rvo", "resend"},
		Description: "Reveal / resend quoted (view-once) media",
		Category:    "owner",
		Handler:     ownerRevealHandler,
		Hidden:      func() bool { return !lib.RVOAvailable() },
		// Silent on purpose: hidden means no reply at all (see registry.HiddenReply).
	})
}

// mediaRetryWait bounds how long we wait for the sender's phone to re-upload.
const mediaRetryWait = 15 * time.Second

// viewOnceNotice is the honest answer when no descriptor survives anywhere:
// WhatsApp simply does not deliver view-once media to linked devices.
var viewOnceNotice = "⚠️ Media sekali lihat ini memang nggak dikirim WhatsApp ke perangkat tertaut (bot) — cuma penanda kosong yang sampai, jadi nggak ada yang bisa di-download. Bisa dibukanya tetap di HP penerima."

// ownerRevealHandler re-sends quoted media as a normal message, unwrapping
// view-once and ephemeral layers that hide it from regular forwarding.
func ownerRevealHandler(_ context.Context, c *Ctx) error {
	if !c.IsOwner {
		return c.Reply("Command ini khusus owner.")
	}
	if c.Quoted == nil || c.Quoted.ID == "" {
		return c.Reply("Reply pesan media (view once atau biasa) dulu, lalu ketik .rvo")
	}

	// Candidates, best first: the quoted copy (often a stripped placeholder),
	// then the copy captured when the message first arrived.
	var candidates []*waE2E.Message
	if c.Quoted.Message != nil {
		candidates = append(candidates, c.Quoted.Message)
	}
	if cached := LookupMedia(c.Quoted.ID); cached != nil {
		candidates = append(candidates, cached)
	}

	for _, candidate := range candidates {
		data, mime, ok := revealCandidate(c, candidate)
		if !ok {
			lib.Debugf("rvo candidate %s: unrecoverable (%s)", c.Quoted.ID, mediaFieldSummary(candidate))
			continue
		}
		switch {
		case strings.HasPrefix(mime, "image/"):
			return c.SendImage(data, mime, "")
		case strings.HasPrefix(mime, "video/"):
			return c.SendVideoThumb(data, mime, "", videoThumbnail(data))
		case strings.HasPrefix(mime, "audio/"):
			return c.SendAudio(data, mime, false)
		default:
			return c.SendDocument(data, mime, "media")
		}
	}
	return c.Reply(viewOnceNotice)
}

// revealCandidate tries every recovery strategy on one candidate message:
// sound-sticker audio, a direct download, then the re-upload retry path.
func revealCandidate(c *Ctx, candidate *waE2E.Message) ([]byte, string, bool) {
	msg := unwrapForDownload(candidate)
	if msg == nil {
		return nil, "", false
	}
	if audio := soundStickerAudio(msg); audio != nil {
		if data, mime, ok := recoverAudioDescriptor(c, audio); ok {
			return data, mime, true
		}
	}
	if data, mime, err := downloadFromMsg(c.Client, msg); err == nil && len(data) > 0 {
		return data, mime, true
	}
	if key := mediaKeyOf(msg); len(key) > 0 {
		return retryUpload(c, msg, key)
	}
	return nil, "", false
}

// recoverAudioDescriptor downloads a sound sticker's audio, asking the
// sender's phone to re-upload when the URL was stripped on arrival.
func recoverAudioDescriptor(c *Ctx, audio *waE2E.AudioMessage) ([]byte, string, bool) {
	if data, err := c.Client.Download(context.Background(), audio); err == nil && len(data) > 0 {
		return data, audio.GetMimetype(), true
	}
	if key := audio.GetMediaKey(); len(key) > 0 {
		if path, ok := requestMediaRetry(c, key); ok {
			audio.DirectPath = proto.String(path)
			if data, err := c.Client.Download(context.Background(), audio); err == nil && len(data) > 0 {
				return data, audio.GetMimetype(), true
			}
		}
	}
	return nil, "", false
}

// retryUpload patches a fresh direct path onto msg and downloads it.
func retryUpload(c *Ctx, msg *waE2E.Message, mediaKey []byte) ([]byte, string, bool) {
	if path, ok := requestMediaRetry(c, mediaKey); ok {
		patchDirectPath(msg, path)
		if data, mime, err := downloadFromMsg(c.Client, msg); err == nil && len(data) > 0 {
			return data, mime, true
		}
	}
	return nil, "", false
}

// requestMediaRetry sends a retry receipt for mediaKey and returns the fresh
// direct path from the sender's phone, or false when refused or timed out.
func requestMediaRetry(c *Ctx, mediaKey []byte) (string, bool) {
	if c.Client == nil || len(mediaKey) == 0 {
		return "", false
	}
	// The receipt must reach the phone that SENT the quoted media, which in a
	// group is the quoted participant — not whoever typed the command.
	sender := c.SenderJID
	if c.Quoted.Participant != "" {
		if jid, err := types.ParseJID(c.Quoted.Participant); err == nil && !jid.IsEmpty() {
			sender = jid
		}
	}
	info := &types.MessageInfo{
		MessageSource: types.MessageSource{
			Chat:     c.Chat,
			Sender:   sender,
			IsFromMe: c.Quoted.FromMe,
			IsGroup:  c.IsGroup,
		},
		ID: types.MessageID(c.Quoted.ID),
	}
	if err := c.Client.SendMediaRetryReceipt(context.Background(), info, mediaKey); err != nil {
		lib.Debugf("rvo retry receipt failed for %s: %v", c.Quoted.ID, err)
		return "", false
	}
	ch, cancel := lib.AwaitMediaRetry(c.Quoted.ID)
	defer cancel()
	select {
	case evt := <-ch:
		notif, err := whatsmeow.DecryptMediaRetryNotification(evt, mediaKey)
		if err != nil || notif.GetResult() != waMmsRetry.MediaRetryNotification_SUCCESS {
			lib.Debugf("rvo retry refused for %s: %v result=%v", c.Quoted.ID, err, notif.GetResult())
			return "", false
		}
		path := notif.GetDirectPath()
		return path, path != ""
	case <-time.After(mediaRetryWait):
		lib.Debugf("rvo retry timed out for %s", c.Quoted.ID)
		return "", false
	}
}

// mediaKeyOf returns the first media key present in msg.
func mediaKeyOf(msg *waE2E.Message) []byte {
	if msg == nil {
		return nil
	}
	for _, m := range []interface{ GetMediaKey() []byte }{
		msg.GetImageMessage(), msg.GetVideoMessage(), msg.GetAudioMessage(),
		msg.GetStickerMessage(), msg.GetDocumentMessage(), msg.GetPtvMessage(),
	} {
		if key := m.GetMediaKey(); len(key) > 0 {
			return key
		}
	}
	return nil
}

// patchDirectPath writes the refreshed direct path onto whichever media field
// the retry notification answered for.
func patchDirectPath(msg *waE2E.Message, path string) {
	switch {
	case msg.GetImageMessage() != nil:
		msg.ImageMessage.DirectPath = proto.String(path)
	case msg.GetVideoMessage() != nil:
		msg.VideoMessage.DirectPath = proto.String(path)
	case msg.GetAudioMessage() != nil:
		msg.AudioMessage.DirectPath = proto.String(path)
	case msg.GetStickerMessage() != nil:
		msg.StickerMessage.DirectPath = proto.String(path)
	case msg.GetDocumentMessage() != nil:
		msg.DocumentMessage.DirectPath = proto.String(path)
	case msg.GetPtvMessage() != nil:
		msg.PtvMessage.DirectPath = proto.String(path)
	}
}

// unwrapForDownload strips wrapper layers that hide the real media payload.
func unwrapForDownload(msg *waE2E.Message) *waE2E.Message {
	for i := 0; i < 6 && msg != nil; i++ {
		switch {
		case msg.ImageMessage != nil, msg.VideoMessage != nil, msg.AudioMessage != nil,
			msg.StickerMessage != nil, msg.DocumentMessage != nil, msg.PtvMessage != nil:
			return msg
		case msg.ViewOnceMessage != nil && msg.ViewOnceMessage.GetMessage() != nil:
			msg = msg.ViewOnceMessage.GetMessage()
		case msg.ViewOnceMessageV2 != nil && msg.ViewOnceMessageV2.GetMessage() != nil:
			msg = msg.ViewOnceMessageV2.GetMessage()
		case msg.EphemeralMessage != nil && msg.EphemeralMessage.GetMessage() != nil:
			msg = msg.EphemeralMessage.GetMessage()
		case msg.DocumentWithCaptionMessage != nil && msg.DocumentWithCaptionMessage.GetMessage() != nil:
			msg = msg.DocumentWithCaptionMessage.GetMessage()
		case msg.LottieStickerMessage != nil && msg.LottieStickerMessage.GetMessage() != nil:
			msg = msg.LottieStickerMessage.GetMessage()
		case msg.AudioStickerMessage != nil && msg.AudioStickerMessage.GetMessage() != nil:
			return msg // downloadFromMsg handles this wrapper itself
		default:
			return msg
		}
	}
	return msg
}

// soundStickerAudio returns the audio descriptor embedded in a sound sticker,
// whether it arrived bare or inside the audioStickerMessage wrapper.
func soundStickerAudio(msg *waE2E.Message) *waE2E.AudioMessage {
	if sticker := stickerContent(msg); sticker != nil {
		return sticker.GetAudioMessage()
	}
	return nil
}
