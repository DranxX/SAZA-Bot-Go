package plugins

// .runraw — reply to a .rawmsg dump (or any message holding JSON payloads) and
// re-send the captured payload(s). Owner-only: this executes arbitrary
// WhatsApp message protos.
//
// One logical message can span several wire messages (live photo = image +
// associated video, HD upload = SD parent + HD child, album = container +
// items). With no argument .runraw replays the whole bundle in order and
// rewrites every parentMessageKey to the ID the parent was just sent with.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"go.mau.fi/whatsmeow"
	waBinary "go.mau.fi/whatsmeow/binary"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"template-go/lib"
)

func init() {
	Register(&Plugin{
		Command:     []string{"runraw"},
		Aliases:     []string{"rerun"},
		Description: "Owner: reply output .rawmsg → jalankan ulang payload (termasuk pasangan album/live photo)",
		Usage:       "{p}runraw [nomor] — nomor payload; kosong = kirim semua termasuk pasangan",
		Category:    "owner",
		Parallel:    true,
		Handler:     runRawHandler,
	})
}

func runRawHandler(_ context.Context, c *Ctx) error {
	if !c.IsOwner {
		return c.Reply("Command ini khusus owner.")
	}
	if c.Quoted == nil || c.Quoted.ID == "" {
		return c.Replyf("Reply output %srawmsg (atau pesan berisi JSON payload), lalu ketik %srunraw [nomor].",
			c.Prefix, c.Prefix)
	}

	payloads := LookupRawDump(c.Quoted.ID)
	if len(payloads) == 0 {
		payloads = parsePayloads(c.Quoted.Text)
	}
	if len(payloads) == 0 {
		return c.Reply("Payload JSON nggak ketemu di pesan yang di-reply.")
	}

	// An explicit number keeps the old behavior: send exactly that payload.
	if strings.TrimSpace(c.Q) != "" {
		index, err := pickPayload(len(payloads), c.Q)
		if err != nil {
			return c.Reply(err.Error())
		}
		msg := payloads[index-1]
		if err := validateRunnable(msg.Msg); err != nil {
			return c.Reply(err.Error())
		}
		resp, err := c.Client.SendMessage(context.Background(), c.Chat, msg.Msg, sendExtraFor(msg.Msg))
		if err != nil {
			return c.Reply("Gagal jalankan payload: " + err.Error())
		}
		lib.LogTag("RUNRAW", "replayed %d/%d id=%s chat=%s", index, len(payloads), resp.ID, c.Chat)
		return nil
	}

	return replayBundle(c, enrichBundle(payloads))
}

// replayBundle sends every payload in order. IDs are assigned up front so a
// child's association can point at the parent sent moments earlier, even when
// the bundle is replayed into a different chat than it arrived in.
// rawSender is the slice of the WhatsApp client the bundle replay needs. It
// exists so the whole replay — IDs, order, association rewrites, extra nodes —
// can be exercised per message type without a live connection.
type rawSender interface {
	SendMessage(ctx context.Context, to types.JID, message *waE2E.Message, extra ...whatsmeow.SendRequestExtra) (whatsmeow.SendResponse, error)
	GenerateMessageID() types.MessageID
}

func replayBundle(c *Ctx, payloads []RawPayload) error {
	sent, err := replayBundleWith(c.Client, c.Chat, payloads)
	if err != nil {
		return c.Reply(err.Error())
	}
	lib.LogTag("RUNRAW", "replayed bundle of %d payload(s) chat=%s", sent, c.Chat)
	return nil
}

// replayBundleWith sends every payload in order. IDs are assigned up front so a
// child's association can point at the parent sent moments earlier, even when
// the bundle is replayed into a different chat than it arrived in.
func replayBundleWith(sender rawSender, chat types.JID, payloads []RawPayload) (int, error) {
	if len(payloads) > rawBundleMaxPayloads {
		payloads = payloads[:rawBundleMaxPayloads]
	}
	// Validate everything first: a refused payload must not leave a half-sent
	// bundle in the chat.
	for i, p := range payloads {
		if err := validateRunnable(p.Msg); err != nil {
			return 0, fmt.Errorf("Payload %d/%d ditolak: %v", i+1, len(payloads), err)
		}
	}

	newIDs := make(map[string]types.MessageID, len(payloads))
	for _, p := range payloads {
		if p.ID != "" {
			newIDs[p.ID] = sender.GenerateMessageID()
		}
	}

	for i, p := range payloads {
		msg := proto.Clone(p.Msg).(*waE2E.Message)
		rewriteAssociation(msg, newIDs, chat.String())
		extra := sendExtraFor(msg)
		if id, ok := newIDs[p.ID]; ok {
			extra.ID = id
		}
		if _, err := sender.SendMessage(context.Background(), chat, msg, extra); err != nil {
			return i, fmt.Errorf("Payload %d/%d gagal: %v", i+1, len(payloads), err)
		}
	}
	return len(payloads), nil
}

// rewriteAssociation points a child payload at the replayed copy of its parent
// and at the chat it is being sent to. Payloads without an association, or
// whose parent is not part of the bundle, are left untouched: a pasted single
// child still references the original message, which is the honest result.
func rewriteAssociation(msg *waE2E.Message, newIDs map[string]types.MessageID, chat string) {
	holder := messageHoldingAssociation(msg)
	if holder == nil {
		return
	}
	assoc := holder.GetMessageContextInfo().GetMessageAssociation()
	if assoc == nil {
		return
	}
	key := assoc.GetParentMessageKey()
	if key == nil {
		return
	}
	id, ok := newIDs[key.GetID()]
	if !ok {
		return
	}
	key.ID = proto.String(string(id))
	key.RemoteJID = proto.String(chat)
	key.FromMe = proto.Bool(true)
}

// messageHoldingAssociation returns the wrapper level that carries the
// message association, or nil when the payload has none.
func messageHoldingAssociation(msg *waE2E.Message) *waE2E.Message {
	for i := 0; i < 6 && msg != nil; i++ {
		if msg.GetMessageContextInfo().GetMessageAssociation() != nil {
			return msg
		}
		switch {
		case msg.GetEphemeralMessage().GetMessage() != nil:
			msg = msg.GetEphemeralMessage().GetMessage()
		case msg.GetViewOnceMessage().GetMessage() != nil:
			msg = msg.GetViewOnceMessage().GetMessage()
		case msg.GetViewOnceMessageV2().GetMessage() != nil:
			msg = msg.GetViewOnceMessageV2().GetMessage()
		case msg.GetViewOnceMessageV2Extension().GetMessage() != nil:
			msg = msg.GetViewOnceMessageV2Extension().GetMessage()
		case msg.GetDocumentWithCaptionMessage().GetMessage() != nil:
			msg = msg.GetDocumentWithCaptionMessage().GetMessage()
		// Children of a live photo, HD upload or album can arrive inside this
		// wrapper; without it their association stayed on the original parent ID.
		case msg.GetAssociatedChildMessage().GetMessage() != nil:
			msg = msg.GetAssociatedChildMessage().GetMessage()
		default:
			return nil
		}
	}
	return nil
}

// sendExtraFor adds the nodes WhatsApp requires beyond the encrypted payload:
// the biz/native_flow addon for interactive messages, and the association
// classifier that tells receivers a child belongs to a live photo, HD upload
// or photo poll.
func sendExtraFor(msg *waE2E.Message) whatsmeow.SendRequestExtra {
	var nodes []waBinary.Node
	if msg.GetInteractiveMessage() != nil {
		nodes = append(nodes, waBinary.Node{
			Tag: "biz",
			Content: []waBinary.Node{{
				Tag:   "interactive",
				Attrs: waBinary.Attrs{"type": "native_flow", "v": "1"},
				Content: []waBinary.Node{{
					Tag:   "native_flow",
					Attrs: waBinary.Attrs{"name": "mixed", "v": "9"},
				}},
			}},
		})
	}
	if name := associationMetaName(msg); name != "" {
		nodes = append(nodes, waBinary.Node{
			Tag:   "meta",
			Attrs: waBinary.Attrs{"message_association_type": name},
		})
	}
	if len(nodes) == 0 {
		return whatsmeow.SendRequestExtra{}
	}
	return whatsmeow.SendRequestExtra{AdditionalNodes: &nodes}
}

// associationMetaName maps the association to the stanza classifier value the
// WhatsApp Web parser accepts. Only photo-poll children actually carry this
// node on a regular message: WhatsApp Web emits it from its status/poll mixins,
// and working Baileys forks send live photos and HD copies with the proto
// association alone. Adding it to a motion-photo child makes receivers treat
// the payload as an unknown classified message, so those stay unset.
func associationMetaName(msg *waE2E.Message) string {
	assoc := associationOf(msg)
	if assoc == nil {
		return ""
	}
	switch assoc.GetAssociationType() {
	case waE2E.MessageAssociation_MEDIA_POLL:
		return "media_poll"
	case waE2E.MessageAssociation_POLL_ADD_OPTION:
		return "poll_add_option"
	default:
		return ""
	}
}

// parsePayloads extracts every top-level JSON object from text and decodes each
// as a message payload; undecodable blocks are skipped.
func parsePayloads(text string) []RawPayload {
	var out []RawPayload
	for _, raw := range extractJSONObjects(text) {
		var msg waE2E.Message
		if err := protojson.Unmarshal([]byte(raw), &msg); err != nil {
			continue
		}
		out = append(out, RawPayload{Msg: &msg})
	}
	return out
}

// extractJSONObjects returns every top-level JSON object in s, so one message
// holding several code blocks yields several payloads.
func extractJSONObjects(s string) []string {
	var out []string
	depth, start := 0, -1
	inString, escaped := false, false
	for i, r := range s {
		if inString {
			if escaped {
				escaped = false
			} else if r == '\\' {
				escaped = true
			} else if r == '"' {
				inString = false
			}
			continue
		}
		switch r {
		case '"':
			inString = true
		case '{':
			if depth == 0 {
				start = i
			}
			depth++
		case '}':
			if depth == 0 {
				continue
			}
			depth--
			if depth == 0 && start >= 0 {
				out = append(out, s[start:i+1])
				start = -1
			}
		}
	}
	return out
}

// pickPayload resolves the 1-based payload number; empty selects the first.
func pickPayload(count int, arg string) (int, error) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		if count < 1 {
			return 0, errors.New("Tidak ada payload untuk dijalankan.")
		}
		return 1, nil
	}
	n, err := strconv.Atoi(arg)
	if err != nil || n < 1 || n > count {
		return 0, fmt.Errorf("Pilih payload 1-%d.", count)
	}
	return n, nil
}

// validateRunnable refuses protocol messages: replaying one can revoke or edit
// a real message instead of re-sending content.
func validateRunnable(msg *waE2E.Message) error {
	if msg.GetProtocolMessage() != nil {
		return errors.New("Payload protocolMessage ditolak — bisa revoke/edit pesan.")
	}
	return nil
}
