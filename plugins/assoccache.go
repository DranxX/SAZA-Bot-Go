package plugins

// Associated-message cache: live photos, HD dual uploads, albums and poll
// option images arrive as separate messages that only reference their parent
// through messageContextInfo.messageAssociation. Keeping them indexed by parent
// ID lets .rawmsg dump the whole logical message and .runraw replay it.

import (
	"sort"
	"sync"
	"time"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
	"template-go/store"
)

const (
	associatedTTL     = 24 * time.Hour
	associatedMaxSize = 500
)

type associatedEntry struct {
	id    string
	proto []byte
	index int32 // messageIndex when the sender set one, else -1
	at    time.Time
}

var (
	associatedMu sync.Mutex
	associated   = map[string][]associatedEntry{}
)

// RememberAssociated stores a child message under the parent ID named by its
// message association. Sticker annotations stay in the annotation cache.
func RememberAssociated(id string, msg *waE2E.Message) {
	if id == "" || msg == nil {
		return
	}
	assoc := associationOf(msg)
	if assoc == nil {
		return
	}
	switch assoc.GetAssociationType() {
	case waE2E.MessageAssociation_STICKER_ANNOTATION:
		return
	}
	parentID := assoc.GetParentMessageKey().GetID()
	if parentID == "" || parentID == id {
		return
	}
	raw, err := proto.Marshal(msg)
	if err != nil || len(raw) == 0 {
		return
	}
	index := int32(-1)
	if assoc.MessageIndex != nil {
		index = assoc.GetMessageIndex()
	}
	// Persist first: the in-memory index dies on restart, and a live photo
	// captured before a deploy must still replay afterwards.
	store.SaveAssociated(parentID, id, index, raw, associatedTTL)

	associatedMu.Lock()
	defer associatedMu.Unlock()
	if len(associated) >= associatedMaxSize {
		pruneAssociatedLocked()
	}
	for _, e := range associated[parentID] {
		if e.id == id {
			return // redelivery of the same message must not stack up
		}
	}
	if len(associated[parentID]) >= rawBundleMaxChildren {
		return // one parent cannot grow without bound
	}
	associated[parentID] = append(associated[parentID], associatedEntry{
		id: id, proto: raw, index: index, at: time.Now(),
	})
}

// LookupAssociated returns every child captured for a parent message ID, in
// the sender's messageIndex order when it provided one. The in-memory index is
// consulted first; persisted rows fill the gap for messages that arrived
// before the current process started.
func LookupAssociated(parentID string) []RawPayload {
	if parentID == "" {
		return nil
	}
	associatedMu.Lock()
	entries := associated[parentID]
	kept := entries[:0]
	now := time.Now()
	for _, e := range entries {
		if now.Sub(e.at) <= associatedTTL {
			kept = append(kept, e)
		}
	}
	if len(kept) == 0 {
		delete(associated, parentID)
	} else {
		associated[parentID] = kept
	}
	snapshot := append([]associatedEntry(nil), kept...)
	associatedMu.Unlock()

	seen := make(map[string]bool, len(snapshot))
	var out []RawPayload
	for _, e := range snapshot {
		var msg waE2E.Message
		if err := proto.Unmarshal(e.proto, &msg); err == nil {
			seen[e.id] = true
			out = append(out, RawPayload{ID: e.id, Msg: &msg, index: e.index})
		}
	}
	for _, row := range store.LoadAssociated(parentID) {
		if seen[row.ChildID] {
			continue
		}
		var msg waE2E.Message
		if err := proto.Unmarshal(row.Descriptor, &msg); err == nil {
			out = append(out, RawPayload{ID: row.ChildID, Msg: &msg, index: row.MessageIndex})
		}
	}
	sortBundlePayloads(out)
	return out
}

// BackfillAssociated rebuilds the association index from persisted descriptors
// so a live photo that arrived before a restart (or before association indexing
// existed) can still be replayed. Runs once at startup; bounded so a large
// store does not stall boot.
func BackfillAssociated(limit int) int {
	if limit <= 0 {
		limit = 10000
	}
	restored := 0
	for _, row := range store.RecentDescriptors(limit) {
		var msg waE2E.Message
		if err := proto.Unmarshal(row.Descriptor, &msg); err != nil {
			continue
		}
		assoc := associationOf(&msg)
		if assoc == nil || assoc.GetAssociationType() == waE2E.MessageAssociation_STICKER_ANNOTATION {
			continue
		}
		parentID := assoc.GetParentMessageKey().GetID()
		if parentID == "" || parentID == row.ChildID {
			continue
		}
		index := int32(-1)
		if assoc.MessageIndex != nil {
			index = assoc.GetMessageIndex()
		}
		// Persist too: the in-memory index alone would be lost on the next restart.
		store.SaveAssociated(parentID, row.ChildID, index, row.Descriptor, associatedTTL)

		associatedMu.Lock()
		if len(associated) >= associatedMaxSize {
			pruneAssociatedLocked()
		}
		duplicate := false
		for _, e := range associated[parentID] {
			if e.id == row.ChildID {
				duplicate = true
				break
			}
		}
		if !duplicate && len(associated[parentID]) < rawBundleMaxChildren {
			associated[parentID] = append(associated[parentID], associatedEntry{
				id: row.ChildID, proto: row.Descriptor, index: index, at: time.Now(),
			})
			restored++
		}
		associatedMu.Unlock()
	}
	return restored
}

// sortBundlePayloads orders payloads by the sender's messageIndex, falling back
// to insertion order when any index is missing.
func sortBundlePayloads(payloads []RawPayload) {
	allIndexed := len(payloads) > 1
	for _, p := range payloads {
		if p.index < 0 {
			allIndexed = false
			break
		}
	}
	if allIndexed {
		sort.SliceStable(payloads, func(i, j int) bool { return payloads[i].index < payloads[j].index })
	}
}

// associationOf finds the message association on msg or one wrapper level
// inside it (disappearing chats wrap the payload in ephemeralMessage).
func associationOf(msg *waE2E.Message) *waE2E.MessageAssociation {
	for i := 0; i < 6 && msg != nil; i++ {
		if assoc := msg.GetMessageContextInfo().GetMessageAssociation(); assoc != nil {
			return assoc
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
		default:
			return nil
		}
	}
	return nil
}

// pruneAssociatedLocked drops expired entries and the oldest parent when full.
// Caller holds associatedMu.
func pruneAssociatedLocked() {
	now := time.Now()
	for id, entries := range associated {
		kept := entries[:0]
		for _, e := range entries {
			if now.Sub(e.at) <= associatedTTL {
				kept = append(kept, e)
			}
		}
		if len(kept) == 0 {
			delete(associated, id)
		} else {
			associated[id] = kept
		}
	}
	if len(associated) < associatedMaxSize {
		return
	}
	var oldestID string
	var oldestAt time.Time
	for id, entries := range associated {
		if len(entries) == 0 {
			continue
		}
		if oldestID == "" || entries[0].at.Before(oldestAt) {
			oldestID, oldestAt = id, entries[0].at
		}
	}
	if oldestID != "" {
		delete(associated, oldestID)
	}
}
