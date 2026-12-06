package plugins

// Cache of payloads dumped by .rawmsg, keyed by the ID of the message that
// carries the dump. .runraw replays them by replying to that message, so the
// quoted copy (which WhatsApp normalizes and truncates) is never the source.
// Each payload keeps its original message ID: replayed children need it to
// point their association at the replayed parent.

import (
	"sync"
	"time"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

const (
	rawDumpTTL = 24 * time.Hour
	rawDumpMax = 200
)

type rawDumpProto struct {
	id    string
	proto []byte
}

type rawDumpEntry struct {
	payloads []rawDumpProto
	at       time.Time
}

var (
	rawDumpMu sync.Mutex
	rawDumps  = map[string]rawDumpEntry{}
)

// RememberRawDump stores the payloads shown in one .rawmsg reply.
func RememberRawDump(id string, payloads []RawPayload) {
	if id == "" || len(payloads) == 0 {
		return
	}
	entry := rawDumpEntry{at: time.Now()}
	for _, p := range payloads {
		if p.Msg == nil {
			continue
		}
		raw, err := proto.Marshal(p.Msg)
		if err != nil {
			continue
		}
		entry.payloads = append(entry.payloads, rawDumpProto{id: p.ID, proto: raw})
	}
	if len(entry.payloads) == 0 {
		return
	}
	rawDumpMu.Lock()
	defer rawDumpMu.Unlock()
	if len(rawDumps) >= rawDumpMax {
		pruneRawDumpsLocked()
	}
	rawDumps[id] = entry
}

// LookupRawDump returns the payloads stored for a dump message ID.
func LookupRawDump(id string) []RawPayload {
	if id == "" {
		return nil
	}
	rawDumpMu.Lock()
	entry, ok := rawDumps[id]
	if ok && time.Since(entry.at) > rawDumpTTL {
		delete(rawDumps, id)
		ok = false
	}
	rawDumpMu.Unlock()
	if !ok {
		return nil
	}
	var out []RawPayload
	for _, p := range entry.payloads {
		var msg waE2E.Message
		if err := proto.Unmarshal(p.proto, &msg); err == nil {
			out = append(out, RawPayload{ID: p.id, Msg: &msg})
		}
	}
	return out
}

// pruneRawDumpsLocked drops expired entries and the oldest dump when full.
func pruneRawDumpsLocked() {
	now := time.Now()
	for id, entry := range rawDumps {
		if now.Sub(entry.at) > rawDumpTTL {
			delete(rawDumps, id)
		}
	}
	if len(rawDumps) < rawDumpMax {
		return
	}
	var oldestID string
	var oldestAt time.Time
	for id, entry := range rawDumps {
		if oldestID == "" || entry.at.Before(oldestAt) {
			oldestID, oldestAt = id, entry.at
		}
	}
	if oldestID != "" {
		delete(rawDumps, oldestID)
	}
}
