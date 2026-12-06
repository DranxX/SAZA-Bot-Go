package plugins

// .rawmsg / .debugmsg — owner-only payload inspector. Reply to any message and
// it dumps the quoted message's logical message: the root payload plus every
// associated child captured on arrival (live photo video, HD copy, album
// items), one JSON code block each.

import (
	"context"
	"fmt"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/encoding/protojson"
	"template-go/lib"
)

func init() {
	Register(&Plugin{
		Command:     []string{"rawmsg"},
		Aliases:     []string{"dbgmsg", "debugmsg", "rawsmg"},
		Description: "Owner: dump payload JSON mentah pesan yang di-reply + pasangannya (album/live photo)",
		Category:    "owner",
		Parallel:    true,
		Handler:     debugMsgHandler,
	})
}

func debugMsgHandler(ctx context.Context, c *Ctx) error {
	if !c.IsOwner {
		return c.Reply("Command ini khusus owner.")
	}
	if c.Quoted == nil || c.Quoted.ID == "" {
		return c.Reply("Tidak ada pesan yang di-reply — reply pesan inceran dulu.")
	}

	// The quoted copy is normalized by WhatsApp: text collapses to plain
	// conversation, media descriptors and sound-sticker audio are stripped.
	// The original arrival payload is the real raw message, so prefer it.
	rootID, bundle := buildRawBundle(c.Quoted.ID)
	if len(bundle) == 0 {
		msg := c.Quoted.Message
		if msg == nil {
			return c.Reply("Pesan itu tidak punya payload yang bisa di-dump.")
		}
		rootID = c.Quoted.ID
		bundle = []RawPayload{{ID: rootID, Msg: msg}}
	}

	// Annotations are separate messages that only reference the parent, so the
	// parent payload legitimately has none — list what was stacked on it.
	for _, annotation := range LookupAnnotations(rootID) {
		bundle = append(bundle, RawPayload{Msg: annotation})
	}

	// Render at most a handful of JSON blocks: an album can hold 20+ items and
	// a rich message that large is rejected or truncated. The cache below keeps
	// every payload regardless, so .runraw still replays the whole bundle.
	const maxDumpedBlocks = 10
	shown := bundle
	if len(shown) > maxDumpedBlocks {
		shown = shown[:maxDumpedBlocks]
	}

	ai := lib.NewComposer(c.Client)
	for _, payload := range shown {
		ai.AppendCode("json", jsonPayload(payload.Msg))
	}
	if hidden := len(bundle) - len(shown); hidden > 0 {
		ai.AppendText(fmt.Sprintf("_%d payload lagi (pasangan/album) ikut tersimpan — %srunraw mengirim semuanya._",
			hidden, c.Prefix))
	}
	resp, _, err := ai.DispatchMessageResponse(ctx, c.Chat, c.Event)
	if err == nil {
		// Keep the exact protos and their IDs so .runraw replays the bundle
		// instead of parsing WhatsApp's normalized quoted copy.
		RememberRawDump(resp.ID, bundle)
	}
	return err
}

// jsonPayload renders msg as indented protojson, or a short note when broken.
func jsonPayload(msg *waE2E.Message) string {
	if msg == nil {
		return "null"
	}
	raw, err := protojson.MarshalOptions{Multiline: true, Indent: "  "}.Marshal(msg)
	if err != nil {
		return fmt.Sprintf("(marshal gagal: %v)", err)
	}
	return string(raw)
}

// mediaFieldSummary reports the descriptor fields of the media carried by msg
// (after unwrapping) — the exact signals .rvo branches on.
func mediaFieldSummary(msg *waE2E.Message) string {
	inner := unwrapForDownload(msg)
	if inner == nil {
		return ""
	}
	if audio := soundStickerAudio(inner); audio != nil {
		return fmt.Sprintf("soundSticker audio mime=%q url=%t directPath=%t mediaKey=%t bytes=%d",
			audio.GetMimetype(), audio.GetURL() != "", audio.GetDirectPath() != "", len(audio.GetMediaKey()) > 0, audio.GetFileLength())
	}
	type withURL interface {
		GetURL() string
		GetDirectPath() string
		GetMediaKey() []byte
		GetFileLength() uint64
	}
	var kind string
	var m withURL
	switch {
	case inner.GetImageMessage() != nil:
		kind, m = "image", inner.GetImageMessage()
	case inner.GetVideoMessage() != nil:
		kind, m = "video", inner.GetVideoMessage()
	case inner.GetAudioMessage() != nil:
		kind, m = "audio", inner.GetAudioMessage()
	case inner.GetStickerMessage() != nil:
		kind, m = "sticker", inner.GetStickerMessage()
	case inner.GetDocumentMessage() != nil:
		kind, m = "document", inner.GetDocumentMessage()
	case inner.GetPtvMessage() != nil:
		kind, m = "ptv", inner.GetPtvMessage()
	default:
		return ""
	}
	return fmt.Sprintf("%s url=%t directPath=%t mediaKey=%t bytes=%d",
		kind, m.GetURL() != "", m.GetDirectPath() != "", len(m.GetMediaKey()) > 0, m.GetFileLength())
}

// quotedKind labels the payload shape of a quoted message for debug output.
func quotedKind(msg *waE2E.Message) string {
	if msg == nil {
		return "nil"
	}
	cur := msg
	for depth := 0; depth < 6 && cur != nil; depth++ {
		switch {
		case cur.Conversation != nil:
			return "conversation (teks biasa)"
		case cur.ExtendedTextMessage != nil:
			return "extendedTextMessage (teks biasa)"
		case cur.ImageMessage != nil:
			return "imageMessage"
		case cur.VideoMessage != nil:
			return "videoMessage"
		case cur.AudioMessage != nil:
			return "audioMessage"
		case cur.StickerMessage != nil:
			return "stickerMessage"
		case cur.DocumentMessage != nil:
			return "documentMessage"
		case cur.PtvMessage != nil:
			return "ptvMessage"
		}
		switch {
		case cur.ViewOnceMessage != nil && cur.ViewOnceMessage.GetMessage() != nil:
			cur = cur.ViewOnceMessage.GetMessage()
		case cur.ViewOnceMessageV2 != nil && cur.ViewOnceMessageV2.GetMessage() != nil:
			cur = cur.ViewOnceMessageV2.GetMessage()
		case cur.ViewOnceMessageV2Extension != nil && cur.ViewOnceMessageV2Extension.GetMessage() != nil:
			cur = cur.ViewOnceMessageV2Extension.GetMessage()
		case cur.EphemeralMessage != nil && cur.EphemeralMessage.GetMessage() != nil:
			cur = cur.EphemeralMessage.GetMessage()
		case cur.DocumentWithCaptionMessage != nil && cur.DocumentWithCaptionMessage.GetMessage() != nil:
			cur = cur.DocumentWithCaptionMessage.GetMessage()
		case cur.LottieStickerMessage != nil && cur.LottieStickerMessage.GetMessage() != nil:
			cur = cur.LottieStickerMessage.GetMessage()
		case cur.AudioStickerMessage != nil:
			return "audioStickerMessage"
		default:
			return "unknown"
		}
	}
	return "unknown"
}
