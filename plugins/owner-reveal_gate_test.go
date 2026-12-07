package plugins

import (
	"testing"

	"template-go/lib"
)

// The feature gate is compiled into the binary: the .rvo command stays in the
// registry (aliases must still resolve to the notice) but is hidden from the
// menu and refused by the handler on a web-class session.
func TestRevealPluginHiddenOnWebSession(t *testing.T) {
	plugin := Get("rvo")
	if plugin == nil {
		t.Fatal("rvo alias is not registered")
	}
	if plugin.Hidden == nil {
		t.Fatal("rvo plugin has no feature gate")
	}
	if plugin.HiddenReply != "" {
		t.Fatalf("rvo must stay silent while hidden, got %q", plugin.HiddenReply)
	}

	lib.SetClientMode("web")
	if !plugin.Hidden() {
		t.Fatal("rvo must be hidden on a web-class session")
	}
	lib.SetClientMode("android")
	if plugin.Hidden() {
		t.Fatal("rvo must be visible on an android-class session")
	}
	lib.SetClientMode("smb_android")
	if plugin.Hidden() {
		t.Fatal("rvo must be visible on an smb_android-class session")
	}
	lib.SetClientMode("web")
}
