package plugins

// The view-once gate must obey the config override, not only the session class:
// a config/session mismatch (or an unwanted feature) has to be fixable without
// re-pairing.

import (
	"testing"

	"template-go/lib"
)

func boolPtr(v bool) *bool { return &v }

func TestRVOPluginGate(t *testing.T) {
	lib.SetClientMode("web")
	t.Cleanup(func() {
		lib.SetRVOEnabled(nil)
		lib.SetClientMode("web")
	})

	p := Get("reveal")
	if p == nil || p.Hidden == nil {
		t.Fatal("reveal plugin missing or ungated")
	}
	if !p.Hidden() {
		t.Fatal("web-class session must hide .rvo")
	}

	lib.SetClientMode("smb_android")
	lib.SetRVOEnabled(boolPtr(false))
	if !p.Hidden() {
		t.Fatal("rvoEnabled=false must hide .rvo on any session")
	}

	lib.SetClientMode("web")
	lib.SetRVOEnabled(boolPtr(true))
	if p.Hidden() {
		t.Fatal("rvoEnabled=true must offer .rvo")
	}

	lib.SetRVOEnabled(nil)
	if !p.Hidden() {
		t.Fatal("nil override must follow the session class again")
	}
}
