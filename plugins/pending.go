package plugins

// Shared per-sender pending action.
//
// Several commands need a second message to finish their job: pick the sticker
// that replaces the react sticker, confirm a destructive owner action, answer a
// prompt. Instead of every plugin inventing its own map, they arm a slot here
// and consume it on the next message. One slot per sender keeps the state
// unambiguous — the newest intent wins.

import (
	"sync"
	"time"
)

// Pending is one armed action waiting for its follow-up message.
type Pending struct {
	Action string
	Data   string
	Until  time.Time
}

var (
	pendingMu    sync.Mutex
	pendingSlots = map[string]Pending{}
)

// ArmPending stores an action for this sender, replacing any previous one.
func ArmPending(sender, action, data string, ttl time.Duration) {
	if sender == "" || action == "" {
		return
	}
	pendingMu.Lock()
	defer pendingMu.Unlock()
	pendingSlots[sender] = Pending{Action: action, Data: data, Until: time.Now().Add(ttl)}
}

// TakePending consumes the slot when it matches the action and has not expired.
// A mismatched or expired slot is left alone so a different flow can still use
// its own arm.
func TakePending(sender, action string) (Pending, bool) {
	if sender == "" {
		return Pending{}, false
	}
	pendingMu.Lock()
	defer pendingMu.Unlock()
	p, ok := pendingSlots[sender]
	if !ok {
		return Pending{}, false
	}
	if time.Now().After(p.Until) {
		delete(pendingSlots, sender)
		return Pending{}, false
	}
	if p.Action != action {
		return Pending{}, false
	}
	delete(pendingSlots, sender)
	return p, true
}

// PeekPending reports the armed action without consuming it.
func PeekPending(sender string) (Pending, bool) {
	if sender == "" {
		return Pending{}, false
	}
	pendingMu.Lock()
	defer pendingMu.Unlock()
	p, ok := pendingSlots[sender]
	if !ok || time.Now().After(p.Until) {
		return Pending{}, false
	}
	return p, true
}

// ClearPending drops any armed action for this sender.
func ClearPending(sender string) {
	if sender == "" {
		return
	}
	pendingMu.Lock()
	defer pendingMu.Unlock()
	delete(pendingSlots, sender)
}

// PendingCount reports armed slots (tests/diagnostics).
func PendingCount() int {
	pendingMu.Lock()
	defer pendingMu.Unlock()
	return len(pendingSlots)
}
