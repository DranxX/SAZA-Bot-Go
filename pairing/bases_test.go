package pairing

import (
	"net/http"
	"strings"
	"testing"
)

func TestBasesAlwaysIncludeLoopback(t *testing.T) {
	s := newTestServer(t)
	bases := s.Bases()
	if len(bases) < 2 {
		t.Fatalf("Bases() = %v, want at least localhost and 127.0.0.1", bases)
	}
	joined := strings.Join(bases, " ")
	if !strings.Contains(joined, "http://localhost:") {
		t.Fatalf("Bases() = %v, missing localhost", bases)
	}
	if !strings.Contains(joined, "http://127.0.0.1:") {
		t.Fatalf("Bases() = %v, missing loopback IP", bases)
	}
}

func TestBasesHonoursOverride(t *testing.T) {
	t.Setenv("DRX_PASSKEY_HOSTS", "10.0.0.5")
	s := newTestServer(t)
	bases := s.Bases()
	if !strings.Contains(strings.Join(bases, " "), "http://10.0.0.5:") {
		t.Fatalf("Bases() = %v, missing configured host", bases)
	}
	if strings.HasPrefix(bases[0], "http://localhost:") {
		t.Fatalf("configured host must come first, got %v", bases)
	}
}

func TestHealthEndpointAnswers(t *testing.T) {
	s := newTestServer(t)
	resp, err := http.Get(s.BaseURL() + "/passkey-health")
	if err != nil {
		t.Fatalf("GET health: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}
