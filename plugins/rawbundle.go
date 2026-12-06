package plugins

// One logical WhatsApp message can span several wire messages: a live photo is
// an image plus an associatedChildMessage video, an HD upload is an SD parent
// plus an HD child, and an album is an albumMessage container plus one message
// per item. .rawmsg dumps the whole set and .runraw replays it in order.

import (
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
)

const (
	rawBundleMaxDepth    = 4
	rawBundleMaxPayloads = 32
	rawBundleMaxChildren = 50
)

// RawPayload is one wire message plus the ID it arrived with ("" when the
// payload came from pasted JSON and the ID is unknown).
type RawPayload struct {
	ID    string
	Msg   *waE2E.Message
	index int32 // messageIndex when the sender set one, else -1
}

// buildRawBundle resolves the logical message behind a quoted ID: it walks up
// to the root (album item -> album container) and collects every associated
// child breadth-first, so a nested HD pair inside an album is included too.
func buildRawBundle(id string) (rootID string, payloads []RawPayload) {
	rootID, root := id, LookupMedia(id)
	if root == nil {
		return id, nil
	}
	for depth := 0; depth < rawBundleMaxDepth; depth++ {
		assoc := associationOf(root)
		if assoc == nil {
			break
		}
		parentID := assoc.GetParentMessageKey().GetID()
		if parentID == "" || parentID == rootID {
			break
		}
		parent := LookupMedia(parentID)
		if parent == nil {
			break
		}
		rootID, root = parentID, parent
	}

	payloads = append(payloads, RawPayload{ID: rootID, Msg: root})
	seen := map[string]bool{rootID: true}
	queue := []string{rootID}
	for len(queue) > 0 && len(payloads) < rawBundleMaxPayloads {
		parentID := queue[0]
		queue = queue[1:]
		for _, child := range LookupAssociated(parentID) {
			if child.ID == "" || seen[child.ID] {
				continue
			}
			seen[child.ID] = true
			payloads = append(payloads, child)
			queue = append(queue, child.ID)
			if len(payloads) >= rawBundleMaxPayloads {
				break
			}
		}
	}
	return rootID, payloads
}

// enrichBundle completes a stored dump with every child the caches still know
// about. Dumps captured before association indexing existed hold only the
// root; this is what makes those old dumps replay as a live photo instead of a
// static photo.
func enrichBundle(payloads []RawPayload) []RawPayload {
	if len(payloads) == 0 {
		return payloads
	}
	seen := make(map[string]bool, len(payloads))
	for _, p := range payloads {
		if p.ID != "" {
			seen[p.ID] = true
		}
	}
	out := append([]RawPayload(nil), payloads...)
	queue := make([]string, 0, len(payloads))
	for _, p := range payloads {
		if p.ID != "" {
			queue = append(queue, p.ID)
		}
	}
	for len(queue) > 0 && len(out) < rawBundleMaxPayloads {
		parentID := queue[0]
		queue = queue[1:]
		for _, child := range LookupAssociated(parentID) {
			if child.ID == "" || seen[child.ID] {
				continue
			}
			seen[child.ID] = true
			out = append(out, child)
			queue = append(queue, child.ID)
			if len(out) >= rawBundleMaxPayloads {
				break
			}
		}
	}
	return out
}
