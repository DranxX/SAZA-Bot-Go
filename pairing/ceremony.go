// Package pairing bridges WhatsApp's WebAuthn passkey ceremony to a browser
// running on the whatsapp.com origin, which is the only place an assertion can
// be produced for the challenge the server hands us.
package pairing

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow/types"
)

// Stage is the lifecycle position of a single ceremony.
type Stage string

const (
	StageChallenge  Stage = "challenge"
	StageAwaiting   Stage = "awaiting_confirmation"
	StageConfirm    Stage = "confirmation"
	StageConfirmed  Stage = "confirmed"
	StageError      Stage = "error"
	ceremonyTimeout       = 5 * time.Minute
)

var (
	ErrNoCeremony = errors.New("ceremony not found or expired")
	ErrWrongStage = errors.New("request does not match the current ceremony stage")
)

// State is the browser-facing snapshot; it never carries the challenge after
// it has been consumed, so a leaked URL cannot be replayed for a signature.
type State struct {
	Stage         Stage                    `json:"stage"`
	PublicKey     *types.WebAuthnPublicKey `json:"publicKey,omitempty"`
	SkipHandoffUX bool                     `json:"skipHandoffUX"`
	Code          string                   `json:"code,omitempty"`
	Error         string                   `json:"error,omitempty"`
}

type ceremony struct {
	token     string
	createdAt time.Time

	stage       Stage
	publicKey   *types.WebAuthnPublicKey
	response    *types.WebAuthnResponse
	code        string
	skipHandoff bool
	errMsg      string

	onResponse     func(*types.WebAuthnResponse) error
	onConfirmation func() error
}

// Server exposes the ceremony over HTTP for the browser extension.
type Server struct {
	mu        sync.Mutex
	byToken   map[string]*ceremony
	addr      string
	listener  net.Listener
	http      *http.Server
	baseURL   string
	listenErr error
	closeOnce sync.Once
}

// DefaultPasskeyPort is stable across restarts so a pairing link copied into
// the browser stays usable when the bot is restarted. Override with
// DRX_PASSKEY_PORT if another process owns it.
const DefaultPasskeyPort = 46405

// ExtraHosts holds operator-supplied bridge addresses (config.passkeyHosts),
// probed before auto-detected ones. This covers NAT deployments where the
// public IP is not visible to the process.
var ExtraHosts []string

// NewServer binds a stable port; the extension must be able to reach it, so it
// listens on all interfaces and reports every address the browser may use.
func NewServer() (*Server, error) {
	address := "0.0.0.0:" + itoa(DefaultPasskeyPort)
	if override := os.Getenv("DRX_PASSKEY_PORT"); override != "" {
		address = "0.0.0.0:" + override
	}
	ln, err := net.Listen("tcp", address)
	if err != nil {
		// A stale helper link is less confusing than a bot that refuses to
		// start, so fall back to an ephemeral port and report it in the log.
		ln, err = net.Listen("tcp", "0.0.0.0:0")
		if err != nil {
			return nil, err
		}
	}
	s := &Server{
		byToken:  make(map[string]*ceremony),
		listener: ln,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/passkey-ceremony/", s.handle)
	mux.HandleFunc("/passkey-health", s.health)
	s.http = &http.Server{Handler: withCORS(mux), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		// Close suppresses the expected ErrServerClosed on shutdown.
		if err := s.http.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.markListenerError(err)
		}
	}()
	s.baseURL = s.resolveBaseURL()
	return s, nil
}

func (s *Server) markListenerError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listenErr = err
}

func (s *Server) resolveBaseURL() string {
	port := s.listener.Addr().(*net.TCPAddr).Port
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return "http://127.0.0.1:" + itoa(port)
	}
	host := conn.LocalAddr().(*net.UDPAddr).IP.String()
	_ = conn.Close()
	return "http://" + host + ":" + itoa(port)
}

// Bases returns every address the browser may reach, most likely first.
// The bot commonly runs on a VM, so localhost points at the operator's own
// machine. Detecting the routable address here removes the need to set an
// environment variable or guess an IP.
func (s *Server) Bases() []string {
	port := s.listener.Addr().(*net.TCPAddr).Port
	explicit := append([]string(nil), ExtraHosts...)
	explicit = append(explicit, strings.Split(os.Getenv("DRX_PASSKEY_HOSTS"), ",")...)
	return buildBases(port, explicit, localHosts())
}

// buildBases is pure so the ordering can be unit tested without a listener.
func buildBases(port int, explicit, detected []string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(host string) {
		host = strings.TrimSpace(host)
		if host == "" || seen[host] {
			return
		}
		seen[host] = true
		out = append(out, "http://"+host+":"+itoa(port))
	}
	for _, host := range explicit {
		add(host)
	}
	for _, host := range detected {
		add(host)
	}
	add("localhost")
	add("127.0.0.1")
	return out
}

// localHosts lists this machine's routable IPv4 addresses, outbound route
// first. IPv6 link-local addresses are omitted because browsers resolve them
// inconsistently and they add dead probes to the extension's candidate list.
func localHosts() []string {
	seen := map[string]bool{}
	var out []string
	add := func(ip net.IP) {
		v4 := ip.To4()
		if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() || seen[v4.String()] {
			return
		}
		seen[v4.String()] = true
		out = append(out, v4.String())
	}

	// A UDP dial selects the outbound interface without sending any packet.
	if conn, err := net.Dial("udp", "8.8.8.8:80"); err == nil {
		if host, _, err := net.SplitHostPort(conn.LocalAddr().String()); err == nil {
			add(net.ParseIP(host))
		}
		_ = conn.Close()
	}
	ifaces, err := net.Interfaces()
	if err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, addr := range addrs {
				switch v := addr.(type) {
				case *net.IPNet:
					add(v.IP)
				case *net.IPAddr:
					add(v.IP)
				}
			}
		}
	}
	if len(out) > 4 {
		out = out[:4]
	}
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

// Begin registers a new challenge and returns the token the extension needs.
func (s *Server) Begin(pk *types.WebAuthnPublicKey, onResp func(*types.WebAuthnResponse) error, onConfirm func() error) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked()
	s.byToken[token] = &ceremony{
		token:          token,
		createdAt:      time.Now(),
		stage:          StageChallenge,
		publicKey:      pk,
		onResponse:     onResp,
		onConfirmation: onConfirm,
	}
	return token, nil
}

// URL is the operator-facing link for a ceremony.
func (s *Server) URL(token string) string { return s.baseURL + "/passkey-ceremony/" + token }

// BaseURL is the listener address the browser extension must reach.
func (s *Server) BaseURL() string { return s.baseURL }

// State returns a snapshot for the caller's progress watcher.
func (s *Server) State(token string) State {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.lookupLocked(token)
	if !ok {
		return State{Stage: StageError, Error: ErrNoCeremony.Error()}
	}
	return State{Stage: c.stage, SkipHandoffUX: c.skipHandoff, Code: c.code, Error: c.errMsg}
}

// MarkResponseSent records that the assertion was handed to whatsmeow.
func (s *Server) MarkResponseSent(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.byToken[token]; ok {
		c.stage = StageAwaiting
	}
}

// SetConfirmationCode is called when the server returns the short code.
func (s *Server) SetConfirmationCode(token, code string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.byToken[token]
	if !ok {
		return
	}
	c.code = code
	if c.skipHandoff {
		c.stage = StageConfirmed
		return
	}
	c.stage = StageConfirm
}

// SetSkipHandoff records whether whatsmeow asked to bypass the code comparison.
func (s *Server) SetSkipHandoff(token string, skip bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.byToken[token]; ok {
		c.skipHandoff = skip
	}
}

// MarkConfirmed closes the ceremony after whatsmeow accepts the confirmation.
func (s *Server) MarkConfirmed(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.byToken[token]; ok {
		c.stage = StageConfirmed
	}
}

// MarkError reports a failure to the browser instead of leaving it polling.
func (s *Server) MarkError(token string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.byToken[token]; ok {
		c.stage = StageError
		c.errMsg = err.Error()
	}
}

func (s *Server) pruneLocked() {
	now := time.Now()
	for token, c := range s.byToken {
		if now.Sub(c.createdAt) > ceremonyTimeout {
			delete(s.byToken, token)
		}
	}
}

// Close stops the HTTP listener.
func (s *Server) Close() {
	s.closeOnce.Do(func() {
		_ = s.http.Close()
	})
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "https://web.whatsapp.com")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// health answers the browser's connectivity probe so the operator gets a clear
// message instead of a blank page when the port is unreachable or CORS-blocked.
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8">
<body style="font:16px system-ui;padding:40px;background:#111b21;color:#e9edef">
<h2 style="color:#00a884">Drx-Bot passkey bridge is reachable</h2>
<p>This port answers. If the WhatsApp Web panel still shows nothing, the helper
extension is not loaded — open <code>chrome://extensions</code>, enable Developer
mode, and Load unpacked the <code>Development/session-helper/</code> folder.</p>
</body>`))
}

func (s *Server) handle(w http.ResponseWriter, r *http.Request) {
	rest := r.URL.Path[len("/passkey-ceremony/"):]
	token, action := rest, ""
	for i := 0; i < len(rest); i++ {
		if rest[i] == '/' {
			token, action = rest[:i], rest[i+1:]
			break
		}
	}
	if token == "" {
		http.Error(w, "missing token", http.StatusBadRequest)
		return
	}
	switch {
	case r.Method == http.MethodGet && action == "":
		s.get(w, token)
	case r.Method == http.MethodPost && action == "response":
		s.postResponse(w, r, token)
	case r.Method == http.MethodPost && action == "confirm":
		s.postConfirm(w, token)
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

func (s *Server) get(w http.ResponseWriter, token string) {
	s.mu.Lock()
	c, ok := s.lookupLocked(token)
	if !ok {
		s.mu.Unlock()
		http.Error(w, ErrNoCeremony.Error(), http.StatusNotFound)
		return
	}
	st := State{Stage: c.stage, SkipHandoffUX: c.skipHandoff, Code: c.code, Error: c.errMsg}
	if c.stage == StageChallenge {
		st.PublicKey = c.publicKey
	}
	s.mu.Unlock()
	writeJSON(w, st)
}

func (s *Server) postResponse(w http.ResponseWriter, r *http.Request, token string) {
	var resp types.WebAuthnResponse
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&resp); err != nil {
		http.Error(w, "invalid WebAuthn response", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	c, ok := s.lookupLocked(token)
	if !ok {
		s.mu.Unlock()
		http.Error(w, ErrNoCeremony.Error(), http.StatusNotFound)
		return
	}
	if c.stage != StageChallenge {
		s.mu.Unlock()
		http.Error(w, ErrWrongStage.Error(), http.StatusConflict)
		return
	}
	if len(resp.RawID) == 0 || len(resp.Response.Signature) == 0 || len(resp.Response.ClientDataJSON) == 0 {
		s.mu.Unlock()
		http.Error(w, "incomplete WebAuthn response", http.StatusBadRequest)
		return
	}
	onResp := c.onResponse
	c.stage = StageAwaiting
	s.mu.Unlock()
	s.emit("response", token, resp.RawID)

	if err := onResp(&resp); err != nil {
		s.MarkError(token, err)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) postConfirm(w http.ResponseWriter, token string) {
	s.mu.Lock()
	c, ok := s.lookupLocked(token)
	if !ok {
		s.mu.Unlock()
		http.Error(w, ErrNoCeremony.Error(), http.StatusNotFound)
		return
	}
	if c.stage != StageConfirm && c.stage != StageAwaiting {
		s.mu.Unlock()
		http.Error(w, ErrWrongStage.Error(), http.StatusConflict)
		return
	}
	onConfirm := c.onConfirmation
	s.mu.Unlock()

	if err := onConfirm(); err != nil {
		s.MarkError(token, err)
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	s.MarkConfirmed(token)
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) lookupLocked(token string) (*ceremony, bool) {
	// Constant-time compare keeps the token check independent of map timing.
	for known, c := range s.byToken {
		if subtle.ConstantTimeCompare([]byte(known), []byte(token)) == 1 {
			if time.Since(c.createdAt) > ceremonyTimeout {
				delete(s.byToken, known)
				return nil, false
			}
			return c, true
		}
	}
	return nil, false
}

// Debugf is set by the caller to route ceremony diagnostics to the bot's logger.
var Debugf = func(string, ...any) {}

func (s *Server) emit(stage, token string, detail []byte) {
	Debugf("ceremony %s token=%s… detail=%d bytes", stage, token[:8], len(detail))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
