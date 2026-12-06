package plugins

// .rstc — react to a message with the owner's saved sticker (sticker
// annotation).
//
// Setting the sticker is explicit now: `.rstc --set` arms a one-shot capture,
// the bot asks for a sticker reply, and the next sticker the owner sends in that
// chat becomes the react sticker. Audio stickers work too — stickerContent
// unwraps AudioStickerMessage and the descriptor keeps the nested AudioMessage.
//
// A sticker sent in a private chat still saves without --set (the old
// convenience path), but groups only save through --set so a casual sticker in
// a group never silently replaces it.

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"time"

	"template-go/lib"
	"template-go/store"

	"go.mau.fi/util/random"
	waCommon "go.mau.fi/whatsmeow/proto/waCommon"
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

// rstcPendingTTL bounds how long a --set request waits for the sticker reply.
const rstcPendingTTL = 5 * time.Minute

// rstcAction is the pending slot name used by the generic pending store.
const rstcAction = "rstc-set"

// markRSTCPending arms the capture for this sender. Data "new" means the next
// sticker replaces the whole set.
func markRSTCPending(sender string) {
	ArmPending(sender, rstcAction, "new", rstcPendingTTL)
}

// takeRSTCPending consumes an armed capture, reporting whether it was active.
func takeRSTCPending(sender string) bool {
	_, ok := TakePending(sender, rstcAction)
	return ok
}

func init() {
	Register(&Plugin{
		Command:     []string{"rstc"},
		Description: "Reply pesan → react sticker (acak · nomor · all) · --set/--reset (owner)",
		Usage: "{p}rstc — reply pesan → react dengan satu sticker acak\n" +
			"{p}rstc 3 — react pakai sticker nomor 3 saja\n" +
			"{p}rstc all — react pakai semua sticker tersimpan (maks 20)\n" +
			"{p}rstc --plain […] — kirim sebagai sticker reply biasa, bukan annotation\n" +
			"{p}rstc add — owner: reply sticker/output rawmsg → tambahkan ke set\n" +
			"{p}rstc --set — owner: reply sticker untuk menyusun set (maks 20)\n" +
			"{p}rstc --reset — owner: hapus semua sticker tersimpan",
		Category: "utility",
		Parallel: true,
		Handler:  rstcHandler,
	})
}

// MaxReactStickers exposes the stored-set cap for user-facing messages.
func MaxReactStickers() int { return store.MaxReactStickers }

// rstcSetAllowed gates only the replace path. Anyone may react with the saved
// sticker; replacing it is the owner's call because there is a single sticker
// shared by every chat, so one user could otherwise deface it for everyone.
func rstcSetAllowed(c *Ctx) bool {
	return c != nil && c.IsOwner
}

// saveReactStickerDescriptor serializes one sticker message into the descriptor
// that gets stored.
func saveReactStickerDescriptor(msg *waE2E.Message) (descriptor []byte, hasAudio, ok bool) {
	sticker := stickerContent(msg)
	if sticker == nil {
		return nil, false, false
	}
	descriptor, err := proto.Marshal(sticker)
	if err != nil || len(descriptor) == 0 {
		return nil, false, false
	}
	return descriptor, sticker.GetAudioMessage() != nil, true
}

// HandleOwnerSticker is called for every owner sticker. It only saves when a
// .rstc --set flow is armed — a casual sticker must never replace the set,
// which is the bug where the saved sticker "changed by itself".
//
// The first sticker of a flow replaces the set; the following ones are appended
// (up to store.MaxReactStickers), so the owner can build a multi-sticker
// reaction by sending several in a row. The window rolls after each sticker.
func HandleOwnerSticker(msg *waE2E.Message, senderPhone string, isGroup bool) (explicit, hasAudio bool, count int) {
	pending, armed := TakePending(senderPhone, rstcAction)
	if !armed {
		return false, false, 0
	}
	descriptor, audio, ok := saveReactStickerDescriptor(msg)
	if !ok {
		// Keep the flow armed: the owner probably sent the wrong kind of media.
		ArmPending(senderPhone, rstcAction, pending.Data, rstcPendingTTL)
		return false, false, 0
	}

	if pending.Data == "append" {
		count = store.AddReactSticker(descriptor)
	} else {
		store.SaveReactStickers([][]byte{descriptor})
		count = 1
	}
	ArmPending(senderPhone, rstcAction, "append", rstcPendingTTL)
	return true, audio, count
}

// rstcStickerSource finds the sticker the owner replied to. The .rawmsg dump
// wins because it holds the untouched arrival payload; the original arrival
// cache is next, then the quoted copy, then JSON pasted in the quoted text.
func rstcStickerSource(c *Ctx) *waE2E.Message {
	if dump := LookupRawDump(c.Quoted.ID); len(dump) > 0 {
		for _, payload := range dump {
			if stickerContent(payload.Msg) != nil {
				return payload.Msg
			}
		}
	}
	if msg := LookupMedia(c.Quoted.ID); msg != nil && stickerContent(msg) != nil {
		return msg
	}
	if stickerContent(c.Quoted.Message) != nil {
		return c.Quoted.Message
	}
	for _, payload := range parsePayloads(c.Quoted.Text) {
		if stickerContent(payload.Msg) != nil {
			return payload.Msg
		}
	}
	return c.Quoted.Message
}

func rstcHandler(_ context.Context, c *Ctx) error {
	args := strings.Fields(strings.TrimSpace(c.Q))

	// --set / --reset are whole-command modes, not sticker selectors.
	if len(args) == 1 {
		switch strings.ToLower(args[0]) {
		case "--set":
			if !rstcSetAllowed(c) {
				return c.Replyf("Ganti sticker react khusus owner. Kamu tetap bisa pakai %srstc "+
					"dengan reply ke pesan yang mau di-react.", c.Prefix)
			}
			markRSTCPending(c.SenderPhone)
			return c.Replyf("Reply ke pesan ini pakai sticker yang mau dipakai — boleh sticker audio. "+
				"Kirim beberapa sticker sekaligus (maks %d) untuk react bertumpuk. Berlaku 5 menit.",
				store.MaxReactStickers)
		case "--reset":
			if !rstcSetAllowed(c) {
				return c.Reply("Hapus sticker react khusus owner.")
			}
			store.ClearReactStickers()
			return c.Replyf("Sticker react dihapus. Susun ulang dengan %srstc --set (maks %d).",
				c.Prefix, store.MaxReactStickers)
		case "add":
			if !rstcSetAllowed(c) {
				return c.Reply("Tambah sticker react khusus owner.")
			}
			if c.Quoted == nil || c.Quoted.ID == "" {
				return c.Replyf("Reply sticker (atau output %srawmsg berisi sticker) lalu ketik %srstc add.",
					c.Prefix, c.Prefix)
			}
			msg := rstcStickerSource(c)
			descriptor, hasAudio, ok := saveReactStickerDescriptor(msg)
			if !ok {
				return c.Reply("Pesan yang di-reply bukan sticker, atau payload sticker-nya nggak ketemu.")
			}
			count := store.AddReactSticker(descriptor)
			kind := "Sticker"
			if stickerContent(msg).GetIsLottie() {
				kind = "Sticker Lottie"
			} else if hasAudio {
				kind = "Sticker audio"
			}
			lib.LogTag("RSTC", "add %s count=%d by=%s", kind, count, c.SenderPhone)
			return c.Replyf("✅ %s ditambahkan ke set react (%d/%d).", kind, count, store.MaxReactStickers)
		}
	}

	if c.Quoted == nil || c.Quoted.ID == "" {
		return c.Replyf("Reply pesan yang mau di-react dulu, lalu ketik %srstc. "+
			"Untuk ganti sticker: %srstc --set", c.Prefix, c.Prefix)
	}

	descriptors := store.LoadReactStickers()
	if len(descriptors) == 0 {
		if rstcSetAllowed(c) {
			return c.Replyf("Belum ada sticker react. Ketik %srstc --set lalu reply pakai sticker.", c.Prefix)
		}
		return c.Reply("Owner belum memasang sticker react.")
	}

	plain := false
	selector := ""
	for _, a := range args {
		if strings.EqualFold(a, "--plain") {
			plain = true
			continue
		}
		selector = a
	}
	indices, selErr := rstcPick(len(descriptors), selector)
	if selErr != "" {
		return c.Reply(selErr)
	}

	sent, failed := 0, 0
	for n, idx := range indices {
		var sticker waE2E.StickerMessage
		if err := proto.Unmarshal(descriptors[idx], &sticker); err != nil {
			failed++
			continue
		}
		var msg *waE2E.Message
		if plain {
			msg = buildQuotedStickerMessage(&sticker, c)
		} else {
			msg = buildReactStickerMessage(&sticker, c.Chat, c.Quoted)
		}
		resp, err := c.Client.SendMessage(context.Background(), c.Chat, msg)
		if err != nil {
			failed++
			lib.LogTag("RSTC", "send %d/%d (sticker %d) failed: %v", n+1, len(indices), idx+1, err)
			if sent == 0 {
				return c.Reply("Gagal kirim react sticker: " + err.Error())
			}
			break
		}
		sent++
		lib.LogTag("RSTC", "sent %d/%d id=%s plain=%v parent=%s sticker=%d",
			n+1, len(indices), resp.ID, plain, c.Quoted.ID, idx+1)
		// Spacing keeps the annotations from arriving out of order, which makes
		// WhatsApp render them in a different stack than the one stored.
		if n < len(indices)-1 {
			time.Sleep(400 * time.Millisecond)
		}
	}
	lib.LogTag("RSTC", "done %d/%d stickers chat=%s parent=%s selector=%q failed=%d plain=%v",
		sent, len(indices), c.Chat, c.Quoted.ID, selector, failed, plain)
	if sent == 0 {
		return c.Replyf("Sticker tersimpan rusak — ketik %srstc --set lalu kirim ulang sticker.", c.Prefix)
	}
	return nil
}

// rstcPick resolves a selector into 0-based sticker indices: empty picks one at
// random, "all" picks everything, N picks the N-th sticker. A non-empty second
// return is a user-facing error.
func rstcPick(total int, selector string) ([]int, string) {
	if total <= 0 {
		return nil, "Belum ada sticker react."
	}
	selector = strings.TrimSpace(selector)
	switch strings.ToLower(selector) {
	case "", "random":
		return []int{randomStickerIndex(total)}, ""
	case "all":
		indices := make([]int, total)
		for i := range indices {
			indices[i] = i
		}
		return indices, ""
	}
	n, err := strconv.Atoi(selector)
	if err != nil || n < 1 {
		return nil, fmt.Sprintf("Pilih nomor 1-%d, ketik all untuk semua, atau kosongkan untuk acak.", total)
	}
	if n > total {
		return nil, fmt.Sprintf("Sticker %d tidak ada — tersimpan %d sticker (1-%d).", n, total, total)
	}
	return []int{n - 1}, ""
}

// randomStickerIndex picks a sticker slot from the OS CSPRNG; even 64-bit
// modulo bias over at most 20 slots is negligible.
func randomStickerIndex(total int) int {
	if total <= 1 {
		return 0
	}
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 0
	}
	return int(binary.LittleEndian.Uint64(b[:]) % uint64(total))
}

// buildQuotedStickerMessage sends the sticker as a normal sticker reply to the
// quoted message. Not an overlay like an annotation, but it always renders —
// the fallback when an annotation is dropped by the server.
func buildQuotedStickerMessage(sticker *waE2E.StickerMessage, c *Ctx) *waE2E.Message {
	out := proto.Clone(sticker).(*waE2E.StickerMessage)
	ctxInfo := &waE2E.ContextInfo{StanzaID: proto.String(c.Quoted.ID)}
	if c.Quoted.Participant != "" {
		ctxInfo.Participant = proto.String(c.Quoted.Participant)
	}
	if c.Quoted.Message != nil {
		ctxInfo.QuotedMessage = c.Quoted.Message
	}
	out.ContextInfo = ctxInfo
	return &waE2E.Message{StickerMessage: out}
}

// buildReactStickerMessage wraps a saved sticker into a sticker-annotation
// reaction aimed at the quoted message. Real annotations put the association in
// the outer messageContextInfo and carry the sticker inside
// associatedChildMessage (field 91) — verified against live wire dumps.
//
// Incoming annotations from real clients also carry a per-message 32-byte
// messageSecret inside messageContextInfo (decoded from a captured payload).
// Without it the server acks the send but WhatsApp clients do not stack the
// annotation, so one is generated per annotation here.
func buildReactStickerMessage(sticker *waE2E.StickerMessage, chat types.JID, quoted *QuotedInfo) *waE2E.Message {
	if sticker.ContextInfo != nil {
		if sticker.ContextInfo.GetMediaDomainInfo() == nil {
			sticker.ContextInfo = nil
		} else {
			// Lottie/E2EE stickers carry media-domain info here; keep it and drop
			// only the quote fields, which are what get audio stripped.
			sticker.ContextInfo.StanzaID = nil
			sticker.ContextInfo.Participant = nil
			sticker.ContextInfo.QuotedMessage = nil
			sticker.ContextInfo.MentionedJID = nil
		}
	}
	parent := &waCommon.MessageKey{
		RemoteJID: proto.String(chat.String()),
		FromMe:    proto.Bool(quoted.FromMe),
		ID:        proto.String(quoted.ID),
	}
	if quoted.Participant != "" {
		parent.Participant = proto.String(quoted.Participant)
	}
	return &waE2E.Message{
		MessageContextInfo: &waE2E.MessageContextInfo{
			MessageSecret: random.Bytes(32),
			MessageAssociation: &waE2E.MessageAssociation{
				AssociationType:  waE2E.MessageAssociation_STICKER_ANNOTATION.Enum(),
				ParentMessageKey: parent,
			},
		},
		AssociatedChildMessage: &waE2E.FutureProofMessage{
			Message: &waE2E.Message{StickerMessage: sticker},
		},
	}
}
