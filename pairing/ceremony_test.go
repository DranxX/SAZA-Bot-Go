package pairing

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"

	"go.mau.fi/util/jsonbytes"
	"go.mau.fi/whatsmeow/types"
)

func newTestServer(t *testing.T) *Server {
	t.Helper()
	s, err := NewServer()
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

func sampleResponse() *types.WebAuthnResponse {
	return &types.WebAuthnResponse{
		ID:    "cred",
		RawID: jsonbytes.UnpaddedURLBytes{1, 2, 3},
		Type:  "public-key",
		Response: types.WebAuthnResponseData{
			ClientDataJSON:    jsonbytes.UnpaddedURLBytes{4, 5},
			AuthenticatorData: jsonbytes.UnpaddedURLBytes{6, 7},
			Signature:         jsonbytes.UnpaddedURLBytes{8, 9},
		},
	}
}

func decodeState(t *testing.T, s *Server, token string) State {
	t.Helper()
	resp, err := http.Get(s.URL(token))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET status = %d, want 200", resp.StatusCode)
	}
	var st State
	if err := json.NewDecoder(resp.Body).Decode(&st); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return st
}

func TestCeremonyHappyPath(t *testing.T) {
	s := newTestServer(t)
	confirmed := false
	var got *types.WebAuthnResponse

	token, err := s.Begin(&types.WebAuthnPublicKey{RelyingPartID: "whatsapp.com"},
		func(r *types.WebAuthnResponse) error { got = r; return nil },
		func() error { confirmed = true; return nil })
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}

	if st := decodeState(t, s, token); st.Stage != StageChallenge || st.PublicKey == nil {
		t.Fatalf("initial state = %+v, want challenge with public key", st)
	}

	resp, err := http.Post(s.URL(token)+"/response", "application/json", jsonBody(sampleResponse()))
	if err != nil {
		t.Fatalf("POST response: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST response status = %d, want 200", resp.StatusCode)
	}
	if got == nil || len(got.Response.Signature) == 0 {
		t.Fatal("onResponse did not receive the assertion")
	}

	s.SetSkipHandoff(token, false)
	s.SetConfirmationCode(token, "1234-5678")
	if st := decodeState(t, s, token); st.Stage != StageConfirm || st.Code != "1234-5678" {
		t.Fatalf("state after code = %+v, want confirmation with code", st)
	}
	if st := decodeState(t, s, token); st.PublicKey != nil {
		t.Fatal("challenge must not be served once consumed")
	}

	resp, err = http.Post(s.URL(token)+"/confirm", "application/json", nil)
	if err != nil {
		t.Fatalf("POST confirm: %v", err)
	}
	if resp.StatusCode != http.StatusOK || !confirmed {
		t.Fatalf("confirm status = %d confirmed = %v", resp.StatusCode, confirmed)
	}
	if st := decodeState(t, s, token); st.Stage != StageConfirmed {
		t.Fatalf("final stage = %s, want confirmed", st.Stage)
	}
}

func TestCeremonySkipHandoffAutoConfirms(t *testing.T) {
	s := newTestServer(t)
	token, err := s.Begin(&types.WebAuthnPublicKey{},
		func(*types.WebAuthnResponse) error { return nil },
		func() error { return nil })
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	s.SetSkipHandoff(token, true)
	s.SetConfirmationCode(token, "0000-0000")
	if st := decodeState(t, s, token); st.Stage != StageConfirmed {
		t.Fatalf("stage = %s, want confirmed when handoff UX is skipped", st.Stage)
	}
}

func TestCeremonyRejectsSecondResponse(t *testing.T) {
	s := newTestServer(t)
	token, err := s.Begin(&types.WebAuthnPublicKey{},
		func(*types.WebAuthnResponse) error { return nil },
		func() error { return nil })
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	first, _ := http.Post(s.URL(token)+"/response", "application/json", jsonBody(sampleResponse()))
	if first.StatusCode != http.StatusOK {
		t.Fatalf("first response status = %d", first.StatusCode)
	}
	second, _ := http.Post(s.URL(token)+"/response", "application/json", jsonBody(sampleResponse()))
	if second.StatusCode != http.StatusConflict {
		t.Fatalf("replayed response status = %d, want 409", second.StatusCode)
	}
}

func TestCeremonyRejectsIncompleteAssertion(t *testing.T) {
	s := newTestServer(t)
	token, err := s.Begin(&types.WebAuthnPublicKey{},
		func(*types.WebAuthnResponse) error { return nil },
		func() error { return nil })
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	empty := &types.WebAuthnResponse{Type: "public-key"}
	resp, _ := http.Post(s.URL(token)+"/response", "application/json", jsonBody(empty))
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for an empty assertion", resp.StatusCode)
	}
	if st := decodeState(t, s, token); st.Stage != StageChallenge {
		t.Fatalf("stage = %s, invalid input must not advance the ceremony", st.Stage)
	}
}

func TestCeremonyUnknownToken(t *testing.T) {
	s := newTestServer(t)
	resp, err := http.Get(s.URL("deadbeef"))
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestCeremonyConfirmationFailureSurfacesError(t *testing.T) {
	s := newTestServer(t)
	wantErr := errors.New("server rejected")
	token, err := s.Begin(&types.WebAuthnPublicKey{},
		func(*types.WebAuthnResponse) error { return nil },
		func() error { return wantErr })
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	s.SetConfirmationCode(token, "1111-2222")
	resp, _ := http.Post(s.URL(token)+"/confirm", "application/json", nil)
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", resp.StatusCode)
	}
	if st := decodeState(t, s, token); st.Stage != StageError || st.Error == "" {
		t.Fatalf("state = %+v, want error stage with message", st)
	}
}

func TestCORSAllowsWhatsAppWeb(t *testing.T) {
	s := newTestServer(t)
	token, err := s.Begin(&types.WebAuthnPublicKey{}, func(*types.WebAuthnResponse) error { return nil }, func() error { return nil })
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	req, _ := http.NewRequest(http.MethodOptions, s.URL(token), nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("OPTIONS: %v", err)
	}
	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "https://web.whatsapp.com" {
		t.Fatalf("allow-origin = %q", got)
	}
}

func jsonBody(v any) io.Reader {
	b, _ := json.Marshal(v)
	return bytes.NewReader(b)
}
