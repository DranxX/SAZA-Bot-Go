module template-go

// The bot needs StickerMessage.audio (field 26), Client.UploadSticker and the
// mobile-login payloads that the whatsmeow release on the module proxy does not
// carry yet, so we build against a pinned fork commit.
//
// This is a *versioned* replace on purpose: `go build` fetches the fork from
// GitHub into the module cache by itself, on any machine — no sibling
// checkout, no $HOME-specific path. If you want to hack on whatsmeow locally,
// run scripts/fetch-whatsmeow.sh instead: it clones the same commit into
// .deps/whatsmeow and writes a git-ignored go.work, leaving this file untouched.
replace go.mau.fi/whatsmeow => github.com/DranxX/whatsmeow v0.0.0-20261206075032-4875ab9ce846

go 1.26.0

require (
	github.com/fatih/color v1.19.0
	github.com/mdp/qrterminal/v3 v3.2.1
	go.mau.fi/util v0.11.1
	go.mau.fi/whatsmeow v0.0.0-20261116172437-19d61352436f
	golang.org/x/image v0.48.0
	golang.org/x/text v0.44.0
	google.golang.org/protobuf v1.36.12
	modernc.org/sqlite v1.53.0
)

require (
	filippo.io/edwards25519 v1.2.0 // indirect
	github.com/beeper/argo-go v1.1.2 // indirect
	github.com/coder/websocket v1.8.15 // indirect
	github.com/dustin/go-humanize v1.0.1 // indirect
	github.com/elliotchance/orderedmap/v3 v3.1.1 // indirect
	github.com/google/pprof v0.0.0-20260709232956-b9395ee17fa0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-colorable v0.1.15 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.0.0 // indirect
	github.com/petermattis/goid v0.0.0-20261109124353-7cfa343ad0ab // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/rs/zerolog v1.35.1 // indirect
	github.com/vektah/gqlparser/v2 v2.5.36 // indirect
	go.mau.fi/libsignal v0.2.3 // indirect
	golang.org/x/crypto v0.59.0 // indirect
	golang.org/x/exp v0.0.0-20261113113407-e3970619a1a4 // indirect
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/term v0.48.0 // indirect
	modernc.org/cc/v4 v4.29.1 // indirect
	modernc.org/gc/v3 v3.1.5 // indirect
	modernc.org/libc v1.74.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.11.0 // indirect
	rsc.io/qr v0.2.0 // indirect
)
