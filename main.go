package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"plugin"
	"strings"
	"sync"
	"syscall"
	"template-go/config"
	"template-go/handler"
	"template-go/lib"
	"template-go/pairing"
	"template-go/plugins"
	"template-go/store"
	"time"

	"github.com/mdp/qrterminal/v3"
	"go.mau.fi/whatsmeow"
	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	waStore "go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
	sqlite "modernc.org/sqlite"
)

const (
	sessionDB    = "db/session/template-session.db"
	sessionWAL   = "db/session/template-session.db-wal"
	sessionSHM   = "db/session/template-session.db-shm"
	maxQRRetries = 5
)

var (
	client            *whatsmeow.Client
	reconnectMu       sync.Mutex
	reconnectAttempt  int
	isConnecting      bool
	startTime         = time.Now()
	sqlContainer      *sqlstore.Container
	reconnectTimer    *time.Timer
	lastReconnectTime time.Time

	// Passkey ceremonies are single-flight: a new request replaces the old one.
	closeCeremonyMu sync.Mutex
	activeCeremony  *pairing.Server
)

func init() {
	sqlite.RegisterConnectionHook(func(conn sqlite.ExecQuerierContext, dsn string) error {
		queries := []string{
			"PRAGMA foreign_keys = ON;",
			"PRAGMA journal_mode = WAL;",
			"PRAGMA busy_timeout = 5000;",
			"PRAGMA synchronous = NORMAL;",
		}
		for _, q := range queries {
			if _, err := conn.ExecContext(context.Background(), q, nil); err != nil {
				return err
			}
		}
		return nil
	})
}

func main() {
	if err := config.Load("config.json"); err != nil {
		fmt.Println("[CONFIG]", err)
		os.Exit(1)
	}
	cfg := config.Get()
	pairing.ExtraHosts = cfg.PasskeyHosts

	for _, arg := range os.Args {
		if arg == "--debug" {
			lib.DebugEnabled = true
		}
	}

	isGoRun := func() bool {
		execPath, err := os.Executable()
		if err != nil {
			return false
		}
		return strings.Contains(execPath, "go-build") || strings.HasPrefix(execPath, os.TempDir())
	}

	if isGoRun() {
		go func() {
			getModuleName := func() (string, error) {
				data, err := os.ReadFile("go.mod")
				if err != nil {
					return "", err
				}
				lines := strings.Split(string(data), "\n")
				for _, line := range lines {
					line = strings.TrimSpace(line)
					if strings.HasPrefix(line, "module ") {
						return strings.TrimSpace(strings.TrimPrefix(line, "module")), nil
					}
				}
				return "", fmt.Errorf("module name not found in go.mod")
			}

			modName, err := getModuleName()
			if err != nil {
				return
			}

			isSkippable := func(name string) bool {
				return strings.HasPrefix(name, ".") || strings.HasSuffix(name, "_test.go")
			}

			modTimes := make(map[string]time.Time)
			files, err := os.ReadDir("plugins")
			if err != nil {
				return
			}
			for _, entry := range files {
				if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || isSkippable(entry.Name()) {
					continue
				}
				path := filepath.Join("plugins", entry.Name())
				if info, err := entry.Info(); err == nil {
					modTimes[path] = info.ModTime()
				}
			}

			// Hot-reload hardening: every plugin build recompiles the whole
			// module — concurrent or bulk builds peg small VMs. One batch at a
			// time, sequential inside, bulk changes advise a restart.
			building := false
			var buildMu sync.Mutex

			ticker := time.NewTicker(500 * time.Millisecond)
			defer ticker.Stop()

			for range ticker.C {
				files, err := os.ReadDir("plugins")
				if err != nil {
					continue
				}

				var changed []string
				for _, entry := range files {
					if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || isSkippable(entry.Name()) {
						continue
					}
					path := filepath.Join("plugins", entry.Name())
					info, err := entry.Info()
					if err != nil {
						continue
					}
					lastMod, exists := modTimes[path]
					if !exists || info.ModTime().After(lastMod) {
						modTimes[path] = info.ModTime()
						if exists {
							changed = append(changed, path)
						}
					}
				}

				if len(changed) == 0 {
					continue
				}

				buildMu.Lock()
				if building {
					buildMu.Unlock()
					continue
				}
				if len(changed) > 5 {
					// Bulk change (deploy/sync/git pull) — skip hot-reload.
					buildMu.Unlock()
					lib.LogTag("SYSTEM", "%d plugins changed at once — hot-reload skipped, restart the bot to apply", len(changed))
					continue
				}
				building = true
				buildMu.Unlock()

				go func(paths []string) {
					defer func() {
						buildMu.Lock()
						building = false
						buildMu.Unlock()
					}()
					for i, cPath := range paths {
						cName := filepath.Base(cPath)
						lib.LogTag("SYSTEM", "Reloading plugin: %s...", cName)
						data, err := os.ReadFile(cPath)
						if err != nil {
							continue
						}
						content := strings.Replace(string(data), "package plugins", fmt.Sprintf("package main\nimport . \"%s/plugins\"", modName), 1)
						content += "\nfunc main() {}\n"
						tempSrc := filepath.Join(os.TempDir(), fmt.Sprintf("reload_%d_%d.go", time.Now().UnixNano(), i))
						if err := os.WriteFile(tempSrc, []byte(content), 0644); err != nil {
							continue
						}
						tempSo := strings.TrimSuffix(tempSrc, ".go") + ".so"
						cmd := exec.Command("go", "build", "-buildmode=plugin", "-o", tempSo, tempSrc)
						var errOut strings.Builder
						cmd.Stderr = &errOut
						if err := cmd.Run(); err != nil {
							lib.LogTag("SYSTEM", "Gagal mengkompilasi %s: %v\nDetail:\n%s", cName, err, errOut.String())
							os.Remove(tempSrc)
							os.Remove(tempSo)
							continue
						}
						os.Remove(tempSrc)
						if _, err := plugin.Open(tempSo); err != nil {
							lib.LogTag("SYSTEM", "Gagal memuat %s: %v", cName, err)
							os.Remove(tempSo)
							continue
						}
						os.Remove(tempSo)
						lib.LogTag("SYSTEM", "✓ Reloaded plugin: %s", cName)
					}
				}(changed)
			}
		}()
	}

	_ = os.MkdirAll("db/session", 0755)
	_ = os.MkdirAll("db/banned", 0755)
	_ = os.MkdirAll("db/premium", 0755)
	store.InitBanned(filepath.Join("db", "banned", "banned.db"))
	store.InitPremium(filepath.Join("db", "premium", "premium.db"))
	store.InitAudioSticker(filepath.Join("db", "sticker", "audio-descriptors.db"))
	store.InitMediaDescriptor(filepath.Join("db", "media", "descriptors.db"))
	store.InitSelfGroup(filepath.Join("db", "self", "self-groups.db"))
	store.InitReactSticker(filepath.Join("db", "sticker", "react-sticker.db"))

	// Rebuild the associated-message index (live photos, HD pairs, albums) so a
	// message captured before this process started can still be replayed.
	if restored := plugins.BackfillAssociated(10000); restored > 0 {
		lib.LogTag("ASSOC", "%d pasangan pesan (live photo/album/HD) di-index ulang dari store", restored)
	}

	fmt.Println()
	fmt.Println("╭──────────────────────────────╮")
	fmt.Printf("│  %-28s│\n", cfg.Name)
	fmt.Printf("│  %-28s│\n", "DranxX Creative")
	fmt.Println("├──────────────────────────────┤")
	fmt.Printf("│  • Status   : %-15s│\n", cfg.Status)
	fmt.Printf("│  • Prefix   : %-15s│\n", cfg.Prefix)
	fmt.Printf("│  • Owner    : %-15s│\n", cfg.Owner)
	fmt.Printf("│  • Login    : %-15s│\n",
		map[bool]string{true: "Pairing Code", false: "QR Code"}[cfg.LoginMethod == "pairs"])
	fmt.Println("╰──────────────────────────────╯")
	if lib.DebugEnabled {
		lib.LogTag("SYSTEM", "debug mode enabled — verbose logs on")
	}
	fmt.Println()

	connectToWhatsApp()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	lib.LogTag("SYSTEM", "\nShutting down...")
	if client != nil {
		client.Disconnect()
	}
	if sqlContainer != nil {
		sqlContainer.Close()
	}
}

// handlePasskeyRequest starts a local bridge so the browser on web.whatsapp.com
// can produce the WebAuthn assertion the server demands. Without this the QR
// channel simply stalls and the user sees no next step.
func handlePasskeyRequest(cli *whatsmeow.Client, req *events.PairPasskeyRequest) {
	if req == nil || req.PublicKey == nil {
		fmt.Println("[PASSKEY] Server requested a passkey but sent no challenge")
		return
	}
	closeCeremonyMu.Lock()
	if activeCeremony != nil {
		activeCeremony.Close()
		activeCeremony = nil
	}
	closeCeremonyMu.Unlock()

	srv, err := pairing.NewServer()
	if err != nil {
		fmt.Println("[PASSKEY] Failed to start ceremony server:", err)
		return
	}
	ctx := context.Background()
	token, err := srv.Begin(req.PublicKey, func(resp *types.WebAuthnResponse) error {
		return cli.SendPasskeyResponse(ctx, resp)
	}, func() error {
		return cli.SendPasskeyConfirmation(ctx)
	})
	if err != nil {
		srv.Close()
		fmt.Println("[PASSKEY] Failed to register ceremony:", err)
		return
	}

	fmt.Println()
	fmt.Println("╭──────────────────────────────────────────────────────────────────╮")
	fmt.Println("│  PASSKEY REQUIRED — this account cannot link with a QR code only  │")
	fmt.Println("╰──────────────────────────────────────────────────────────────────╯")
	fmt.Println("1. Check the bridge is reachable from the browser:")
	for _, base := range srv.Bases() {
		fmt.Printf("     %s/passkey-health\n", base)
	}
	fmt.Println("   A green 'reachable' page means that address works.")
	fmt.Println("   If the bot runs on a VM, use the VM address above — localhost on")
	fmt.Println("   this PC points to the PC itself, not to the VM.")
	fmt.Println()
	fmt.Println("2. Then open this pairing link:")
	linkPayload, _ := json.Marshal(map[string]any{
		"bases": srv.Bases(),
		"token": token,
	})
	fmt.Printf("     https://web.whatsapp.com/?drx-passkey=%s\n",
		base64.RawURLEncoding.EncodeToString(linkPayload))
	fmt.Println()
	fmt.Println("   Requires the helper extension: chrome://extensions → Developer mode")
	fmt.Println("   → Load unpacked → Development/session-helper/ (shared by all bots).")
	fmt.Println("Waiting for the browser...")

	closeCeremonyMu.Lock()
	activeCeremony = srv
	closeCeremonyMu.Unlock()

	pairing.Debugf = lib.Debugf
	go watchCeremony(srv, token)
}

func watchCeremony(srv *pairing.Server, token string) {
	defer func() {
		closeCeremonyMu.Lock()
		if activeCeremony == srv {
			activeCeremony = nil
		}
		closeCeremonyMu.Unlock()
	}()
	lastStage := pairing.StageChallenge
	for {
		time.Sleep(time.Second)
		st := srv.State(token)
		if st.Stage == pairing.StageError {
			fmt.Println("[PASSKEY] Failed:", st.Error)
			fmt.Println("[PASSKEY] The QR channel will request a new passkey shortly")
			srv.Close()
			return
		}
		if st.Stage == lastStage {
			continue
		}
		lastStage = st.Stage
		switch st.Stage {
		case pairing.StageConfirm:
			fmt.Printf("[PASSKEY] Code from WhatsApp: %s\n", st.Code)
			fmt.Println("[PASSKEY] Confirm it in the browser panel")
		case pairing.StageConfirmed:
			lib.LogTag("PASSKEY", "✓ Confirmed — finishing pairing")
			srv.Close()
			return
		}
	}
}

func connectToWhatsApp() {
	reconnectMu.Lock()
	if isConnecting {
		reconnectMu.Unlock()
		return
	}
	isConnecting = true
	reconnectMu.Unlock()
	defer func() {
		reconnectMu.Lock()
		isConnecting = false
		reconnectMu.Unlock()
	}()

	cfg := config.Get()
	lib.SetClientMode(cfg.PairClient)
	lib.SetRVOEnabled(cfg.RvoEnabled)
	if cfg.RvoEnabled != nil {
		fmt.Printf("[CONFIG] rvoEnabled override: %v (session class %s)\n", *cfg.RvoEnabled, lib.CurrentClientMode())
	}
	switch cfg.PairClient {
	case "android":
		waStore.UseAndroidClient()
	case "smb_android":
		waStore.UseSMBAndroidClient()
	default:
		waStore.UseWebCompanion()
	}
	fmt.Printf("[SESSION] client identity: %s\n", cfg.PairClient)
	if cfg.PairClient != "web" && cfg.LoginMethod == "qr" {
		fmt.Println("[SESSION] WARNING: a phone-class identity on the web transport is")
		fmt.Println("[SESSION] rejected with 401 before a QR is issued. Set pairClient=web")
		fmt.Println("[SESSION] unless you are deliberately testing view-once support.")
	}

	if sqlContainer != nil {
		sqlContainer.Close()
		sqlContainer = nil
	}

	container, err := sqlstore.New(context.Background(), "sqlite", "file:"+sessionDB+"?_foreign_keys=on", waLog.Noop)
	if err != nil {
		fmt.Println("[SESSION] Failed to open session DB:", err)
		scheduleReconnect(5*time.Second, false)
		return
	}
	sqlContainer = container
	deviceStore, err := container.GetFirstDevice(context.Background())
	if err != nil {
		fmt.Println("[SESSION] Failed to get device:", err)
		scheduleReconnect(5*time.Second, false)
		return
	}

	client = whatsmeow.NewClient(deviceStore, waLog.Noop)
	client.AddEventHandler(eventHandler)

	if client.Store.ID == nil {
		if cfg.LoginMethod == "pairs" {
			if err = client.Connect(); err != nil {
				fmt.Println("[SESSION] Connect error:", err)
				scheduleReconnect(reconnectDelay(), false)
				return
			}
			phone := cleanPhone(firstNonEmpty(cfg.Bot, cfg.Owner))
			if phone == "" {
				phone = cleanPhone(askInput("[PAIRING] Enter phone number (e.g. 6281234567890): "))
			}
			fmt.Printf("[PAIRING] Requesting code for +%s...\n", phone)
			candidates := []pairing.Platform{pairing.WebControl}
			if cfg.PairClient != "web" {
				candidates = pairing.ResolvePlatforms(cfg.PairPlatform)
			}
			fmt.Printf("[PAIRING] client=%s, probing %d platform candidate(s)\n", cfg.PairClient, len(candidates))
			var code string
			var pErr error
			for i, cand := range candidates {
				code, pErr = client.PairPhone(context.Background(), phone, true, cand.Client, cand.Display)
				if pErr == nil {
					fmt.Printf("[PAIRING] platform id=%s display=%q accepted\n", cand.Client, cand.Display)
					break
				}
				var iqErr *whatsmeow.IQError
				if errors.As(pErr, &iqErr) && iqErr.RawNode != nil {
					fmt.Printf("[PAIRING] platform id=%s display=%q rejected: %s\n", cand.Client, cand.Display, iqErr.RawNode)
				} else {
					fmt.Printf("[PAIRING] platform id=%s display=%q failed: %v\n", cand.Client, cand.Display, pErr)
				}
				// Rate limiting is per number, so another candidate would only
				// extend the cooldown.
				if errors.Is(pErr, whatsmeow.ErrIQRateOverLimit) || i == len(candidates)-1 {
					break
				}
				fmt.Println("[PAIRING] Trying next platform id...")
			}
			if pErr != nil {
				if errors.Is(pErr, whatsmeow.ErrIQRateOverLimit) {
					fmt.Println("[PAIRING] Nomor ini kena rate limit WhatsApp (429).")
					fmt.Println("[PAIRING] Tunggu 30-60 menit, lalu jalankan bot lagi.")
				} else {
					fmt.Println("[PAIRING] Failed:", pErr)
				}
				return
			}
			fmt.Println()
			fmt.Println("╭─────────────────────────────────────╮")
			fmt.Printf("│  Pairing Code: %-21s│\n", code)
			fmt.Println("╰─────────────────────────────────────╯")
			fmt.Println("[PAIRING] Enter this in WhatsApp → Linked Devices → Link a Device")
		} else {
			qrChan, _ := client.GetQRChannel(context.Background())
			if err = client.Connect(); err != nil {
				fmt.Println("[SESSION] Connect error:", err)
				scheduleReconnect(reconnectDelay(), false)
				return
			}
			fmt.Println("[SESSION] Scan the QR code below:")
			qrCount := 0
			// Once the server switches to passkey pairing, QR rotation must stop
			// or the fresh QR cancels the live ceremony.
			passkeyPending := false
			for evt := range qrChan {
				if passkeyPending && evt.Event == "code" {
					lib.Debugf("ignoring QR rotation while a passkey ceremony is pending")
					continue
				}
				if evt.Event == "code" {
					qrCount++
					if qrCount > maxQRRetries {
						fmt.Printf("[SESSION] QR expired after %d retries. Restarting...\n", maxQRRetries)
						client.Disconnect()
						clearSession()
						scheduleReconnect(3*time.Second, true)
						return
					}
					fmt.Printf("\n[QR] %d/%d\n", qrCount, maxQRRetries)
					qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, os.Stdout)
				} else if evt.Event == whatsmeow.QRChannelEventPasskeyRequest {
					passkeyPending = true
					handlePasskeyRequest(client, evt.PasskeyRequest)
				} else if evt.Event == whatsmeow.QRChannelEventPasskeyResponse {
					fmt.Printf("[PASSKEY] Server returned code %s — confirm it matches your phone\n",
						evt.PasskeyConfirmation.Code)
				} else {
					fmt.Println("[QR] Result:", evt.Event)
				}
			}
		}
	} else {
		reconnectMu.Lock()
		attempt := reconnectAttempt
		reconnectMu.Unlock()
		lib.LogTag("SESSION", "Connecting... (attempt %d)", attempt+1)
		if err = client.Connect(); err != nil {
			fmt.Println("[SESSION] Connect error:", err)
			reconnectMu.Lock()
			reconnectAttempt++
			reconnectMu.Unlock()
			scheduleReconnect(reconnectDelay(), false)
		}
	}
}

func eventHandler(rawEvt interface{}) {
	switch evt := rawEvt.(type) {

	// Passkey pairing arrives as a notification, not through the QR channel, so
	// code-pairing ("pairs" login method) must handle it here or the ceremony
	// dies silently and the phone shows "Gagal menautkan perangkat".
	case *events.PairPasskeyRequest:
		handlePasskeyRequest(client, evt)

	case *events.PairPasskeyConfirmation:
		// SkipHandoffUX only means the code need not be shown; the confirmation
		// still has to be sent or the pairing never completes.
		if !evt.SkipHandoffUX {
			fmt.Printf("[PASSKEY] Server code %s — it should match your phone\n", evt.Code)
		}
		if err := client.SendPasskeyConfirmation(context.Background()); err != nil {
			fmt.Println("[PASSKEY] SendPasskeyConfirmation failed:", err)
		} else {
			fmt.Println("[PASSKEY] Confirmed — waiting for the phone to finish pairing...")
		}

	case *events.PairPasskeyError:
		fmt.Println("[PASSKEY] Pairing passkey failed:", evt.Error)

	case *events.Connected:
		reconnectMu.Lock()
		reconnectAttempt = 0
		reconnectMu.Unlock()
		user := ""
		if client.Store.ID != nil {
			user = client.Store.ID.User
		}
		lib.LogTag("SESSION", "✓ Connected as +%s", user)
		cfg := config.Get()
		if cfg.Owner != "" {
			go resolveOwnerLid(cfg.Owner)
		}
		go populateInitialCaches(client)

	case *events.Disconnected:
		lib.LogTag("SESSION", "Disconnected")
		reconnectMu.Lock()
		reconnectAttempt++
		reconnectMu.Unlock()
		scheduleReconnect(reconnectDelay(), false)

	case *events.StreamReplaced:
		fmt.Println("[SESSION] Stream replaced — disconnecting old, reconnecting in 10s...")
		if client != nil {
			client.Disconnect()
		}
		scheduleReconnect(10*time.Second, false)

	case *events.LoggedOut:
		lib.LogTag("SESSION", "Logged out!")
		clearSession()
		scheduleReconnect(3*time.Second, true)

	case *events.Message:
		if time.Since(evt.Info.Timestamp) > 60*time.Second || evt.Info.Timestamp.Before(startTime) {
			lib.Debugf("dropped stale message %s (%s old)", evt.Info.ID, time.Since(evt.Info.Timestamp).Round(time.Second))
			return
		}
		if plugins.GetMessageType(evt.Message) == "protocolMessage" {
			return
		}
		go func() {
			// A panic here would die silently and the message would look ignored.
			defer func() {
				if r := recover(); r != nil {
					lib.LogTag("SYSTEM", "panic in message handler: %v", r)
				}
			}()
			handler.Handle(client, evt)
		}()

	case *events.GroupInfo:
		handler.ClearGroupCache(evt.JID)
		lib.LogTag("CACHE", "Group info updated, invalidated cache for %s", evt.JID)

	case *events.MediaRetry:
		// The sender's phone re-uploaded a media descriptor we asked for; hand it
		// to whoever is waiting (.rvo on a view-once message).
		lib.DispatchMediaRetry(evt)

	case *events.CallOffer:
		if evt.GroupJID.IsEmpty() && client != nil {
			_ = client.RejectCall(context.Background(), evt.From, evt.CallID)
			go func() {
				_, _ = client.SendMessage(
					context.Background(),
					evt.From,
					&waProto.Message{
						Conversation: proto.String("Cannot receive calls. Please send a message instead."),
					},
				)
			}()
		}
	}
}

func scheduleReconnect(delay time.Duration, resetAttempt bool) {
	reconnectMu.Lock()
	if resetAttempt {
		reconnectAttempt = 0
	}
	if reconnectTimer != nil {
		reconnectTimer.Stop()
	}
	if !lastReconnectTime.IsZero() && time.Since(lastReconnectTime) < 2*time.Second {
		delay = 5 * time.Second
	}
	lastReconnectTime = time.Now().Add(delay)
	reconnectTimer = time.AfterFunc(delay, connectToWhatsApp)
	reconnectMu.Unlock()
}

func reconnectDelay() time.Duration {
	reconnectMu.Lock()
	a := reconnectAttempt
	reconnectMu.Unlock()
	d := 3 * time.Second
	for i := 0; i < a; i++ {
		d = time.Duration(float64(d) * 1.5)
		if d > 60*time.Second {
			d = 60 * time.Second
			break
		}
	}
	return d
}

func clearSession() {
	_ = os.MkdirAll("db/session", 0755)
	for _, f := range []string{sessionDB, sessionWAL, sessionSHM} {
		_ = os.Remove(f)
	}
}

func cleanPhone(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func askInput(prompt string) string {
	fmt.Print(prompt)
	s := bufio.NewScanner(os.Stdin)
	if s.Scan() {
		return strings.TrimSpace(s.Text())
	}
	return ""
}

func resolveOwnerLid(ownerPhone string) {
	if client == nil {
		return
	}
	results, err := client.IsOnWhatsApp(context.Background(), []string{ownerPhone + "@s.whatsapp.net"})
	if err != nil || len(results) == 0 {
		return
	}
	if results[0].IsIn {
		store.SetOwnerLid(results[0].JID.String())
		lib.LogTag("OWNER", "LID resolved: %s", results[0].JID)
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func populateInitialCaches(cli *whatsmeow.Client) {
	_, _ = handler.FetchBlocklist(cli)
	groups, err := cli.GetJoinedGroups(context.Background())
	if err == nil {
		for _, g := range groups {
			go func(jid types.JID) {
				_, _ = handler.FetchGroupMetadata(context.Background(), cli, jid)
			}(g.JID)
		}
	}
}
