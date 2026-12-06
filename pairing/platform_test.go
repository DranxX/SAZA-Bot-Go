package pairing

import (
	"strings"
	"testing"

	"go.mau.fi/whatsmeow"
)

func TestResolvePlatformsPinsKnownKey(t *testing.T) {
	for _, want := range Platforms {
		got := ResolvePlatforms(want.Key)
		if len(got) != 1 {
			t.Fatalf("ResolvePlatforms(%q) returned %d candidates, want 1", want.Key, len(got))
		}
		// A key can have several staged candidates (e.g. "e" with two
		// displays); pinning must select the first one for that key.
		if got[0].Key != want.Key || got[0].Client != want.Client {
			t.Fatalf("ResolvePlatforms(%q) = %+v, want key=%s client=%s", want.Key, got[0], want.Key, want.Client)
		}
	}
}

func TestResolvePlatformsAutoReturnsProbeList(t *testing.T) {
	for _, key := range []string{"auto", "", "nonsense"} {
		got := ResolvePlatforms(key)
		if len(got) != len(Platforms) {
			t.Fatalf("ResolvePlatforms(%q) returned %d candidates, want %d", key, len(got), len(Platforms))
		}
		if got[0] != Platforms[0] {
			t.Fatalf("ResolvePlatforms(%q) first candidate = %+v, want %+v", key, got[0], Platforms[0])
		}
	}
}

// The probe order has to start with the Android companion type, otherwise a
// working pairing gets rejected first and the run spends an extra round trip
// (and, on the accepted attempt, the phone sees the wrong device label).
func TestPlatformsProbeAndroidFirst(t *testing.T) {
	if Platforms[0].Client != whatsmeow.PairClientAndroid {
		t.Fatalf("first candidate = %q, want %q", Platforms[0].Client, whatsmeow.PairClientAndroid)
	}
	// Every candidate must carry a display name in `Browser (OS)` order.
	// "Android (Chrome)" is rejected with 400 because it reverses the two.
	for _, p := range Platforms {
		if p.Display == "" {
			t.Fatalf("candidate %q has an empty display name", p.Key)
		}
		if strings.HasPrefix(p.Display, "Android (") {
			t.Fatalf("candidate %q display %q uses OS (Browser) order", p.Key, p.Display)
		}
	}
}

func TestWebControlIsStockWebStanza(t *testing.T) {
	if WebControl.Client != whatsmeow.PairClientChrome {
		t.Fatalf("WebControl client = %q, want %q", WebControl.Client, whatsmeow.PairClientChrome)
	}
	if WebControl.Display != "Chrome (Linux)" {
		t.Fatalf("WebControl display = %q, want %q", WebControl.Display, "Chrome (Linux)")
	}
}
