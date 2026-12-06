package lib

// Media-retry plumbing: when a media descriptor arrives without a directPath
// (view-once on linked devices), we send a retry receipt and wait here for the
// sender's phone to re-upload — the notification arrives as *events.MediaRetry
// and is fanned out to waiters keyed by message ID.

import (
	"sync"

	"go.mau.fi/whatsmeow/types/events"
)

var (
	mediaRetryMu    sync.Mutex
	mediaRetryWaits = map[string][]chan *events.MediaRetry{}
)

// DispatchMediaRetry delivers a retry notification to every waiter of that
// message ID. Called from the main event handler.
func DispatchMediaRetry(evt *events.MediaRetry) {
	if evt == nil {
		return
	}
	mediaRetryMu.Lock()
	waiters := mediaRetryWaits[string(evt.MessageID)]
	delete(mediaRetryWaits, string(evt.MessageID))
	mediaRetryMu.Unlock()
	for _, ch := range waiters {
		select {
		case ch <- evt:
		default: // waiter already gone; notification is single-shot
		}
	}
}

// AwaitMediaRetry registers a one-shot channel for the next retry notification
// of id. The returned cancel unregisters it; always defer it.
func AwaitMediaRetry(id string) (<-chan *events.MediaRetry, func()) {
	ch := make(chan *events.MediaRetry, 1)
	mediaRetryMu.Lock()
	mediaRetryWaits[id] = append(mediaRetryWaits[id], ch)
	mediaRetryMu.Unlock()
	return ch, func() {
		mediaRetryMu.Lock()
		defer mediaRetryMu.Unlock()
		waiters := mediaRetryWaits[id]
		for i, w := range waiters {
			if w == ch {
				mediaRetryWaits[id] = append(waiters[:i], waiters[i+1:]...)
				break
			}
		}
		if len(mediaRetryWaits[id]) == 0 {
			delete(mediaRetryWaits, id)
		}
	}
}
