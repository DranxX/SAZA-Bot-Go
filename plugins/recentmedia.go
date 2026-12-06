package plugins

// Recent-media cache: quoted (view-once) messages arrive from the server with
// their media descriptor stripped, so .rvo falls back to the copy captured
// when the message first arrived. Descriptors only — no audio/image bytes.
// The descriptor is also persisted (store) so it survives restarts.

import (
	"sync"
	"time"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
	"template-go/store"
)

const (
	recentMediaTTL     = 2 * time.Hour
	recentMediaMaxSize = 1000
	mediaDescriptorTTL = 7 * 24 * time.Hour
)

type recentMediaEntry struct {
	proto []byte
	at    time.Time
}

var (
	recentMediaMu sync.Mutex
	recentMedia   = map[string]recentMediaEntry{}
)

// RememberMedia snapshots a received message's proto. Every message type is
// kept: media for .rvo/.toaudio recovery, and the original payload for .rawmsg
// (WhatsApp normalizes quoted text to plain conversation and strips quoted
// sound-sticker audio, so the quoted copy alone is never enough to inspect).
func RememberMedia(id string, msg *waE2E.Message) {
	if id == "" || msg == nil {
		return
	}
	raw, err := proto.Marshal(msg)
	if err != nil || len(raw) == 0 {
		return
	}
	store.SaveMediaDescriptor(id, raw, mediaDescriptorTTL)
	recentMediaMu.Lock()
	defer recentMediaMu.Unlock()
	if len(recentMedia) >= recentMediaMaxSize {
		pruneRecentMediaLocked()
	}
	recentMedia[id] = recentMediaEntry{proto: raw, at: time.Now()}
}

// LookupMedia returns the cached proto for a message ID, when present —
// memory first, then the persisted descriptor store.
func LookupMedia(id string) *waE2E.Message {
	if id == "" {
		return nil
	}
	recentMediaMu.Lock()
	entry, ok := recentMedia[id]
	if ok && time.Since(entry.at) > recentMediaTTL {
		delete(recentMedia, id)
		ok = false
	}
	recentMediaMu.Unlock()
	if ok {
		var msg waE2E.Message
		if err := proto.Unmarshal(entry.proto, &msg); err == nil {
			return &msg
		}
	}
	if raw, found := store.LoadMediaDescriptor(id); found {
		var msg waE2E.Message
		if err := proto.Unmarshal(raw, &msg); err == nil {
			return &msg
		}
	}
	return nil
}

// messageHasMedia reports whether msg carries any downloadable media at the
// top level or one wrapper level.
func messageHasMedia(msg *waE2E.Message) bool {
	if msg == nil {
		return false
	}
	switch {
	case msg.ImageMessage != nil, msg.VideoMessage != nil, msg.AudioMessage != nil,
		msg.StickerMessage != nil, msg.DocumentMessage != nil, msg.PtvMessage != nil,
		msg.LottieStickerMessage != nil, msg.AudioStickerMessage != nil:
		return true
	}
	for _, inner := range []*waE2E.Message{
		msg.GetEphemeralMessage().GetMessage(),
		msg.GetViewOnceMessage().GetMessage(),
		msg.GetViewOnceMessageV2().GetMessage(),
		msg.GetDocumentWithCaptionMessage().GetMessage(),
		msg.GetLottieStickerMessage().GetMessage(),
		msg.GetAudioStickerMessage().GetMessage(),
	} {
		if inner != nil && messageHasMedia(inner) {
			return true
		}
	}
	return false
}

// pruneRecentMediaLocked drops expired entries (and the oldest when still full).
// Caller holds recentMediaMu.
func pruneRecentMediaLocked() {
	now := time.Now()
	for id, entry := range recentMedia {
		if now.Sub(entry.at) > recentMediaTTL {
			delete(recentMedia, id)
		}
	}
	if len(recentMedia) < recentMediaMaxSize {
		return
	}
	var oldestID string
	var oldestAt time.Time
	for id, entry := range recentMedia {
		if oldestID == "" || entry.at.Before(oldestAt) {
			oldestID, oldestAt = id, entry.at
		}
	}
	if oldestID != "" {
		delete(recentMedia, oldestID)
	}
}
