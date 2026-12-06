<p align="center">
  <img src="https://files.catbox.moe/l09mf0.png" width="120" alt="SazaBot" />
</p>
<h1 align="center">Saza-Bot</h1>
<p align="center">
  A Super fast and lightweight <strong>Go + whatsmeow</strong> WhatsApp bot starter with plugins, SQLite stores, rich responses, and automatic reconnection.
  <br/>Add a <code>.go</code> file to <code>plugins/</code>, register it in <code>init()</code>, then rebuild.
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.25+-00ADD8" alt="Go 1.25+" />
  <img src="https://img.shields.io/badge/WhatsApp-whatsmeow-25D366" alt="whatsmeow" />
  <img src="https://img.shields.io/badge/session-SQLite-green" alt="SQLite session" />
  <img src="https://img.shields.io/badge/plugins-compile--time-blue" alt="Compile-time plugins" />
  <img src="https://img.shields.io/badge/license-MIT-lightgrey" alt="MIT" />
</p>

---

[`Versi Bahasa Indonesia`](README_ID.md)

## What is Saza-Bot?

**SAZA (Smart Assistant with Zero-delay Answer)** is a lightweight WhatsApp bot with super fast response for **starter/template**, not a finished production bot. It provides:

- multi-device WhatsApp connectivity through [whatsmeow](https://github.com/tulir/whatsmeow)
- QR and phone pairing login
- self-registering Go plugins using `init()`
- reply, edit, mention, reaction, deletion, media, and presence helpers
- AI Rich Response, native-flow buttons, selection lists, and carousels
- SQLite-backed session, ban, and premium data
- LID ↔ phone identity resolution
- group metadata and blocklist caches
- multi-alias spam protection
- automatic reconnection with exponential backoff.

<table align="center">
  <tr>
    <td align="center">
      <img src="assets/stats.jpeg" width="200" alt="SazaBot ping — response speed">
      <br>
      <sub><b>⚡Super Fast Answer⚡</b></sub>
    </td>
    <td align="center">
      <img src="assets/markdown.jpeg" height="200" alt="SazaBot AI Rich">
      <br>
      <sub><b>Meta AI Style</b></sub>
    </td>
  </tr>
</table>

<img src='https://i.imgur.com/LyHic3i.gif' width="100%"/>

## Requirements

- **Go 1.25+**
- **git**
- No `gcc` is required by default because the project uses pure-Go SQLite (`modernc.org/sqlite`)

## Install

**Requirements:** Go **1.26+**, `git`, and `ffmpeg` on `PATH`.

```bash
git clone <repo-url> template-go
cd template-go
cp config.json.example config.json
nano config.json   # edit phone number
make setup         # checks your Go version, downloads every module
make run
```

That is the whole setup: there is **nothing to clone next to this repo**. The
WhatsApp library is pinned in `go.mod` as a *versioned* fork reference
(`go.mau.fi/whatsmeow => github.com/DranxX/whatsmeow v0.0.0-…`), so `go build`
and `go run main.go` fetch it from GitHub into the module cache by themselves on
any machine.

### Termux / Android

```bash
pkg install golang git ffmpeg
cd ~ && git clone <repo-url> template-go && cd template-go
cp config.json.example config.json
make setup && make run
```

Builds clean for `android/arm64` with `CGO_ENABLED=0` — no cgo, no NDK, no
system library. All the SQLite (modernc), WebP (pure-Go ANMF parser) and image
work is pure Go, so the only external binary the bot needs is `ffmpeg`.
(32-bit `android/arm` is the one target that still requires cgo; Termux has
been arm64/x86_64-only for years.)

### Prebuilt binaries

```bash
make dist   # dist/template-go-{android-arm64,linux-arm64,linux-amd64,darwin-arm64,darwin-amd64}
```

| Command | Purpose |
|---|---|
| `make setup` | Check the Go version and download modules (run this first) |
| `make doctor` | Only the version/environment check |
| `make run` | Run with `go run .` |
| `make build` | Tidy modules and build `template-go` |
| `make dist` | Cross-build the binaries listed above into `dist/` |
| `make tidy` | Download and tidy Go dependencies |
| `make dev-whatsmeow` | Clone the pinned whatsmeow fork into `.deps/` for local hacking (writes a git-ignored `go.work`) |
| `make reset-session` | Delete the session database and force a new login |
| `make clean` | Remove the built binary |

> **Hacking on whatsmeow itself?** `make dev-whatsmeow` clones the fork at the
> pinned commit into `.deps/whatsmeow` and writes a `go.work` that points the
> module there. Both `.deps/` and `go.work` are git-ignored, so the repo never
> carries a machine-specific path. Undo with `sh scripts/fetch-whatsmeow.sh --clean`.

> `go run .` enables an experimental plugin watcher. Changed plugin files are compiled as Go plugins where `-buildmode=plugin` is supported. Restarting `make run` or rebuilding remains the most reliable workflow.


## Documentation

| Document | Description |
|---|---|
| [`docs/eng/creating-plugins.md`](docs/eng/creating-plugins.md) | Go plugin guide, `Ctx` reference, messaging, target resolution, premium, and hooks |
| [`docs/eng/rich-messages.md`](docs/eng/rich-messages.md) | AIRich, native-flow buttons, selection lists, media headers, and carousels |
| [`docs/id/creating-plugins.md`](docs/id/creating-plugins.md) | Indonesian plugin guide |
| [`docs/id/rich-messages.md`](docs/id/rich-messages.md) | Indonesian rich-message reference |

## Configuration

Copy `config.json.example` to `config.json`. Phone numbers must contain digits only, without `+`, spaces, or punctuation.

```json
{
  "name": "Saza-Bot",
  "owner": "6289876543210",
  "bot": "6281234567890",
  "prefix": ".",
  "status": "public",
  "autoread": "enable",
  "loginMethod": "qr",
  "markdown": true
}
```

| Field | Type | Required | Description |
|---|---|---:|---|
| `name` | string | No | Display name defaults to `Template Go`. |
| `owner` | string | Yes | Owner number with access to owner commands. |
| `bot` | string | Recommended | Bot number, used for pairing and identity checks. |
| `prefix` | string | No | Command prefix defaults to `.`. |
| `status` | string | No | `public`, `ponly`, `gonly`, or `self`. |
| `autoread` | string | No | `enable` or `disable`. |
| `loginMethod` | string | No | `qr` or `pairs`. |
| `pairClient` | string | No | `web` (default), `android`, or `smb_android`. Device class advertised at link time. |
| `pairPlatform` | string | No | `auto` (default), `e`, `9`, or `1`. Companion platform id used by pairing-code probes. |
| `passkeyHosts` | array | No | Extra bridge addresses for passkey pairing, e.g. `["203.0.113.10"]`. |
| `markdown` | boolean | No | A hint for plugins WhatsApp renders basic markdown natively. |

Invalid values are normalized. `.set` and `.setp` update and persist `config.json` at runtime.

## Login

For QR login, set `"loginMethod": "qr"`, start the bot, and scan the terminal QR from **WhatsApp → Linked Devices → Link a Device**.

For phone pairing, set `"loginMethod": "pairs"` and configure `bot` or `owner`. If neither is set, the terminal asks for a number.

Session data is stored in `db/session/template-session.db`. Run `make reset-session` to force a new login.

### Custom session identity

`pairClient` selects the device class advertised during linking:

| Value | Device class | Use |
|---|---|---|
| `web` | companion browser | Default. The only value that links cleanly on a fresh account. |
| `android` | phone | Personal accounts that need view-once media. |
| `smb_android` | phone (Business) | Business accounts that need view-once media. |

The class is fixed when the device is linked. Changing `pairClient` on an existing session does nothing — delete the auth state and pair again.

### Passkey accounts

Some numbers force a WebAuthn passkey instead of a QR. The bot starts a local bridge, prints a `https://web.whatsapp.com/?drx-passkey=…` link, and waits. Open that link in a browser with the [shared Session-Helper extension](https://github.com/DranxX/Session-Helper) loaded. This works for both `qr` and `pairs`.

If the bot runs on a VM behind NAT, list the public address in `passkeyHosts` so the link carries an address the browser can reach. Port `46405` must be open.

### View-once (RVO)

WhatsApp only fans view-once media out to phone-class companions. A `web` session receives an empty envelope with no `mediaKey`. To enable RVO, set `pairClient` to `android` (personal) or `smb_android` (Business) and re-pair; the session class cannot be converted afterwards.

WhatsApp Business accounts reject the `android` identity with *"You can only link to another WhatsApp Business app"*. That is an account policy limit, not a bot bug. `smb_android` is the Business-compatible phone class.

### Sharing a session

`db/session/template-session.db` is a whatsmeow SQLite database. It can be copied between **SAZA-Bot-Go** and **Drx-Bot** without changes. Baileys (`db/session/session.db`) and Zapo (`.auth/state.sqlite`) use different schemas and cannot read it — those bots need their own login.


## Built-in Commands

| Command | Category | Description |
|---|---|---|
| `.menu` / `.help` | info | Show commands by category |
| `.profile` | info | Show premium status and credits |
| `.msgbuild` / `.airich` | info | Demonstrate rich and interactive messages |
| `.hello` / `.hi` | info | Example Go plugin |
| `.ping` / `.stats` / `.status` | utility | Latency, CPU, RAM, platform, and uptime |
| `$ <command>` | owner | Run a shell command with a 30-second timeout |
| `.set <mode>` | owner | Set `public`, `ponly`, `gonly`, or `self` mode |
| `.setp <prefix>` / `.setprefix` | owner | Change and persist the prefix |
| `.ban <target> [duration]` | owner | Add a permanent or temporary ban |
| `.unban <target>` | owner | Remove a ban |
| `.listban` / `.banlist` | owner | List banned users |
| `.addprem <target> [duration]` | owner | Add or update premium access |
| `.delprem <target>` | owner | Remove premium access |
| `.listprem` | owner | List premium users and credits |
| `.rstc [nomor\|all]` | utility | React to a message with a saved sticker (sticker annotation) |
| `.rstc --set` / `add` / `--reset` | utility | Owner: build, extend or clear the sticker set |
| `.rvo` / `.reveal` / `.resend` | owner | Re-send quoted media, including view-once (needs a phone-class session) |
| `.tema <warna\|#hex>` / `bubble` / `reset` | group | Beta: change a group's wallpaper and bubble scheme (group admin) |
| `.rawmsg` | owner | Dump the raw payload of a replied message plus its associated children |
| `.runraw [nomor]` | owner | Re-send a `.rawmsg` dump, bundle included (live photo, HD, album) |
| `.dbcheck` / `.dbstatus` | owner | Database health: size, tables, rows, journal mode, integrity check |

Every command also has a detail page: `<prefix>help <command>` prints its
category, aliases and usage.

### Message inspection and replay

Live photos, HD uploads, albums and photo polls are several wire messages
linked by `messageContextInfo.messageAssociation`, so a normal dump loses half
the picture. Reply to a message with `.rawmsg` to see the arrival payload plus
every indexed child, then reply to that output with `.runraw` to send it all
again:

```
.rawmsg          → JSON dump (root + children + annotations)
.runraw          → replay the whole bundle, rewriting parent IDs
.runraw 2        → replay only the second payload
```

See [docs/eng/message-inspection.md](docs/eng/message-inspection.md) for the
association table, the storage layout and the known limits, and
[docs/id/message-inspection.md](docs/id/message-inspection.md) for the
Indonesian version.

Durations support `s`, `m`, `h`, and `d`, including combinations such as `1d12h`. An omitted duration means permanent. Targets can be supplied by reply, mention, direct number, or—inside a private chat—the other participant by default.

## Minimal Plugin

```go
// plugins/info-hello.go
package plugins

import "context"

func init() {
    Register(&Plugin{
        Command:     []string{"hello", "hi"},
        Description: "Send a greeting",
        Category:    "info",
        Handler: func(_ context.Context, c *Ctx) error {
            return c.Replyf("Hello %s!", c.PushName)
        },
    })
}
```

Save the file, then restart `make run` or rebuild. Common categories are `ai`, `info`, `utility`, `downloader`, `owner`, and `hidden`.

## Rich Message Example

```go
import "template-go/lib"

return lib.NewComposer(c.Client).
    WithHeader("Search Results").
    AppendText("Results for *Saza-Bot*.").
    AppendCode("go", "fmt.Println(\"hello\")").
    AppendTable([][]string{
        {"File", "Purpose"},
        {"main.go", "Entry point"},
    }).
    AppendSuggestedPills([]string{"Menu", "Profile"}).
    DispatchMessage(ctx, c.Chat, c.Event)
```

Additional builders are `NewActionComposer`, `NewSimpleFlow`, and `NewCarouselComposer`.

## Persistence and Protection

```text
db/
├── session/template-session.db
├── banned/banned.db
└── premium/premium.db
```

The databases use SQLite WAL, `synchronous=NORMAL`, and a 5-second busy timeout. Bans match phone and LID aliases. Premium users receive 10 credits per calendar month, lazily reset when accessed in a new period.

Command spam protection counts only prefixed commands (plain chats are just logged), deduplicates redelivered messages by ID, warns on the fourth command within one second, and applies a one-minute temporary ban on the fifth. Phone, LID, and JID aliases share one counter.

## Architecture

```text
Startup
  → load config and initialize SQLite stores
  → connect or start QR/pairing login
  → whatsmeow event handler
      ├── connection events → reconnect/session recovery
      ├── group updates → cache invalidation
      ├── call offers → reject
      └── messages → handler.Handle()

Message pipeline
  → reject stale/broadcast/protocol messages
  → unwrap ephemeral/view-once/document wrappers
  → extract text, type, quote, mentions, and sender
  → resolve LID, blocklist, and cached group metadata
  → apply status mode
  → run every Before hook
  → parse prefix or "$ " and normalize Unicode command text
  → plugin lookup → ban → spam → autoread
  → execute plugin handler
```

## Directory Structure

```text
template-go/
├── main.go
├── config/                  # Thread-safe config and persistence
├── handler/                 # Message pipeline, caches, spam protection
├── plugins/                 # Registry, Ctx helpers, built-in plugins
├── lib/                     # Rich response and interactive builders
├── store/                   # Ban, premium, and identity stores
├── docs/                    # Indonesian and English documentation
└── db/                      # Runtime databases, generated automatically
```

## Compatibility Notes

- Rich and interactive messages rely on internal WhatsApp protobufs and may change with WhatsApp/whatsmeow versions.
- Runtime plugin watching uses Go `plugin` it is generally available on Linux/macOS and unavailable natively on Windows. Normal rebuilding remains portable.
- `.ping` reads `/proc` for host CPU/RAM details, so full host metrics are Linux-specific.

<img src='https://i.imgur.com/LyHic3i.gif' width="100%"/>

## License and Credits

MIT — free for personal and commercial use. Base created by **[@DranxX](https://github.com/DranXX)**.

Powered by [whatsmeow](https://github.com/tulir/whatsmeow) and pure-Go SQLite through [`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite).
