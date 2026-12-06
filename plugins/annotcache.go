package plugins

// Annotation cache: sticker annotations are separate messages that reference a
// parent message key, so the parent payload itself never contains them. Keeping
// them indexed by parent ID lets .rawmsg show what is actually stacked on the
// message the owner replied to.

import (
	"sync"
	"time"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

const (
	annotationTTL     = 24 * time.Hour
	annotationMaxSize = 500
)

type annotationEntry struct {
	proto []byte
	at    time.Time
}

var (
	annotationMu sync.Mutex
	annotations  = map[string][]annotationEntry{}
)

// RememberAnnotation stores an incoming sticker annotation under its parent
// message ID. Called from the handler for every annotated message.
func RememberAnnotation(msg *waE2E.Message) {
	if msg == nil {
		return
	}
	assoc := msg.GetMessageContextInfo().GetMessageAssociation()
	if assoc == nil || assoc.GetAssociationType() != waE2E.MessageAssociation_STICKER_ANNOTATION {
		return
	}
	parentID := assoc.GetParentMessageKey().GetID()
	if parentID == "" {
		return
	}
	raw, err := proto.Marshal(msg)
	if err != nil || len(raw) == 0 {
		return
	}
	annotationMu.Lock()
	defer annotationMu.Unlock()
	if len(annotations) >= annotationMaxSize {
		pruneAnnotationsLocked()
	}
	annotations[parentID] = append(annotations[parentID], annotationEntry{proto: raw, at: time.Now()})
}

// LookupAnnotations returns every annotation captured for a parent message ID.
func LookupAnnotations(parentID string) []*waE2E.Message {
	if parentID == "" {
		return nil
	}
	annotationMu.Lock()
	entries := annotations[parentID]
	kept := entries[:0]
	now := time.Now()
	for _, e := range entries {
		if now.Sub(e.at) <= annotationTTL {
			kept = append(kept, e)
		}
	}
	if len(kept) == 0 {
		delete(annotations, parentID)
	} else {
		annotations[parentID] = kept
	}
	annotationMu.Unlock()

	var out []*waE2E.Message
	for _, e := range kept {
		var msg waE2E.Message
		if err := proto.Unmarshal(e.proto, &msg); err == nil {
			out = append(out, &msg)
		}
	}
	return out
}

// pruneAnnotationsLocked drops expired entries and the oldest parent when full.
// Caller holds annotationMu.
func pruneAnnotationsLocked() {
	now := time.Now()
	for id, entries := range annotations {
		kept := entries[:0]
		for _, e := range entries {
			if now.Sub(e.at) <= annotationTTL {
				kept = append(kept, e)
			}
		}
		if len(kept) == 0 {
			delete(annotations, id)
		} else {
			annotations[id] = kept
		}
	}
	if len(annotations) < annotationMaxSize {
		return
	}
	var oldestID string
	var oldestAt time.Time
	for id, entries := range annotations {
		if len(entries) == 0 {
			continue
		}
		if oldestID == "" || entries[0].at.Before(oldestAt) {
			oldestID, oldestAt = id, entries[0].at
		}
	}
	if oldestID != "" {
		delete(annotations, oldestID)
	}
}
