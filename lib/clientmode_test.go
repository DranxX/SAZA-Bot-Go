package lib

import "testing"

func TestClientModeNormalization(t *testing.T) {
	cases := map[string]ClientMode{
		"web":         ClientWeb,
		"android":     ClientAndroid,
		"smb_android": ClientSMBAndroid,
		"":            ClientWeb,
		"nonsense":    ClientWeb,
	}
	for input, want := range cases {
		SetClientMode(input)
		if got := CurrentClientMode(); got != want {
			t.Fatalf("SetClientMode(%q): got %q, want %q", input, got, want)
		}
	}
}

func TestRVOAvailabilityFollowsSessionClass(t *testing.T) {
	SetClientMode("web")
	if RVOAvailable() {
		t.Fatal("web-class session must not offer RVO")
	}
	SetClientMode("android")
	if !RVOAvailable() {
		t.Fatal("android-class session must offer RVO")
	}
	SetClientMode("smb_android")
	if !RVOAvailable() {
		t.Fatal("SMB android-class session must offer RVO")
	}
	SetClientMode("web")
}
