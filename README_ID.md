<p align="center">
  <img src="https://files.catbox.moe/l09mf0.png" width="120" alt="SazaBot" />
</p>
<h1 align="center">Saza-Bot</h1>
<p align="center">
  Template bot WhatsApp Super fast berbasis <strong>Go + whatsmeow</strong> dengan sistem plugin, SQLite, rich response, dan reconnect otomatis.
  <br/>Tambah file <code>.go</code> ke <code>plugins/</code>, daftarkan lewat <code>init()</code>, lalu build ulang.
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.25+-00ADD8" alt="Go 1.25+" />
  <img src="https://img.shields.io/badge/WhatsApp-whatsmeow-25D366" alt="whatsmeow" />
  <img src="https://img.shields.io/badge/session-SQLite-green" alt="SQLite session" />
  <img src="https://img.shields.io/badge/plugins-compile--time-blue" alt="Compile-time plugins" />
  <img src="https://img.shields.io/badge/license-MIT-lightgrey" alt="MIT" />
</p>

---

[`English README`](README.md)

## Apa itu Saza-Bot?

**SAZA (Smart Assistant with Zero-delay Answer)** adalah bot WhatsApp lightweight dan super fast sebagai **starter/template**, bukan bot produksi siap pakai. Project ini menyediakan fondasi untuk membuat bot WhatsApp sendiri dengan:

- koneksi multi-device melalui [whatsmeow](https://github.com/tulir/whatsmeow)
- login QR atau pairing code
- plugin Go yang mendaftar sendiri melalui `init()`
- helper reply, edit, mention, reaction, delete, media, dan presence
- AI Rich Response, native-flow button, selection list, dan carousel
- session, banned user, dan premium user berbasis SQLite
- resolusi identitas LID ↔ nomor telepon
- cache metadata grup dan blocklist
- proteksi spam multi-alias
- reconnect otomatis dengan exponential backoff.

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
- Tidak membutuhkan `gcc` untuk konfigurasi bawaan karena memakai SQLite pure-Go (`modernc.org/sqlite`)

## Instalasi

**Kebutuhan:** Go **1.26+**, `git`, dan `ffmpeg` di `PATH`.

```bash
git clone <repo-url> template-go
cd template-go
cp config.json.example config.json
nano config.json   # isi nomor telepon
make setup         # cek versi Go + unduh semua module
make run
```

Segitu aja setup-nya: **nggak ada folder lain yang harus di-clone di sebelah
repo ini**. Library WhatsApp di-pin di `go.mod` sebagai referensi fork
ber-*versi* (`go.mau.fi/whatsmeow => github.com/DranxX/whatsmeow v0.0.0-…`), jadi
`go build` maupun `go run main.go` mengunduhnya sendiri dari GitHub ke module
cache di mesin mana pun.

### Termux / Android

```bash
pkg install golang git ffmpeg
cd ~ && git clone <repo-url> template-go && cd template-go
cp config.json.example config.json
make setup && make run
```

Build `android/arm64` dengan `CGO_ENABLED=0` sudah bersih — tanpa cgo, tanpa
NDK, tanpa library sistem. SQLite (modernc), WebP (parser ANMF pure Go) dan
semua urusan gambar pakai Go murni, jadi satu-satunya binary eksternal yang
dibutuhkan bot adalah `ffmpeg`. (Satu-satunya target yang masih butuh cgo:
`android/arm` 32-bit, dan Termux sudah arm64/x86_64 sejak lama.)

### Binary siap pakai

```bash
make dist   # dist/template-go-{android-arm64,linux-arm64,linux-amd64,darwin-arm64,darwin-amd64}
```

Command Makefile:

| Command | Fungsi |
|---|---|
| `make setup` | Cek versi Go lalu unduh semua module (jalankan pertama kali) |
| `make doctor` | Hanya cek versi/environment |
| `make run` | Menjalankan langsung dengan `go run .` |
| `make build` | `go mod tidy`, lalu build ke binary `template-go` |
| `make dist` | Build lintas platform ke `dist/` (daftar platform di atas) |
| `make dev-whatsmeow` | Clone fork whatsmeow ke `.deps/` untuk ngoprek lokal (bikin `go.work` yang di-gitignore) |
| `make reset-session` | Menghapus database session agar login ulang |
| `make clean` | Menghapus binary hasil build |

> **Mau ngoprek whatsmeow-nya sendiri?** `make dev-whatsmeow` clone fork di commit yang di-pin ke `.deps/whatsmeow` lalu menulis `go.work` yang mengarah ke sana. `.deps/` dan `go.work` dua-duanya di-gitignore, jadi repo nggak pernah nyimpen path khusus mesin tertentu. Batalkan dengan `sh scripts/fetch-whatsmeow.sh --clean`.

> `go run .` mengaktifkan watcher plugin eksperimental. Perubahan file plugin dikompilasi sebagai Go plugin pada platform yang mendukung `-buildmode=plugin`. Untuk hasil paling konsisten, restart `make run` atau build ulang setelah mengubah plugin.


## Dokumentasi

| Docs | Keterangan |
|---|---|
| [`docs/id/creating-plugins.md`](docs/id/creating-plugins.md) | Panduan plugin Go, referensi `Ctx`, helper pesan, target, premium, dan Before hook |
| [`docs/id/rich-messages.md`](docs/id/rich-messages.md) | AIRich, button/native flow, selection list, media header, dan carousel |
| [`docs/eng/creating-plugins.md`](docs/eng/creating-plugins.md) | English plugin development guide |
| [`docs/eng/rich-messages.md`](docs/eng/rich-messages.md) | English rich-message builder reference |

## Konfigurasi — `config.json`

Salin `config.json.example` menjadi `config.json`, lalu isi nomor dengan digit saja tanpa `+`, spasi, atau tanda baca.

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

| Field | Tipe | Wajib | Keterangan |
|---|---|---:|---|
| `name` | string | Tidak | Nama bot. Default `Template Go`. |
| `owner` | string | Ya | Nomor owner untuk akses command owner. |
| `bot` | string | Disarankan | Nomor bot, terutama untuk pairing dan deteksi identitas. |
| `prefix` | string | Tidak | Prefix command. Default `.`. |
| `status` | string | Tidak | `public`, `ponly`, `gonly`, atau `self`. |
| `autoread` | string | Tidak | `enable` atau `disable`. |
| `loginMethod` | string | Tidak | `qr` atau `pairs`. |
| `pairClient` | string | Tidak | `web` (default), `android`, atau `smb_android`. Kelas device saat linking. |
| `pairPlatform` | string | Tidak | `auto` (default), `e`, `9`, atau `1`. Platform id untuk pairing code. |
| `passkeyHosts` | array | Tidak | Alamat tambahan untuk bridge passkey, mis. `["203.0.113.10"]`. |
| `markdown` | boolean | Tidak | Hint untuk plugin WhatsApp mendukung markdown dasar secara native. |

Nilai config dinormalisasi ketika dimuat. Prefix kosong menjadi `.`, status tidak valid menjadi `public`, dan metode login tidak valid menjadi `qr`. Command `.set` dan `.setp` memperbarui sekaligus menyimpan `config.json`.

## Metode Login

### QR code

Atur `"loginMethod": "qr"`, jalankan bot, lalu buka:

**WhatsApp → Perangkat Tertaut → Tautkan Perangkat → scan QR terminal**

QR diperbarui sampai lima kali. Jika terus kedaluwarsa, session dibersihkan dan proses koneksi dimulai ulang.

### Pairing code

Atur `"loginMethod": "pairs"` dan isi `bot` atau `owner`. Bot meminta kode pairing untuk nomor tersebut. Jika keduanya kosong, nomor akan diminta melalui terminal.

Masukkan kode di **WhatsApp → Perangkat Tertaut → Tautkan Perangkat → Tautkan dengan nomor telepon**.

Session tersimpan di `db/session/template-session.db`. Untuk memaksa login ulang:

```bash
make reset-session
```

### Custom session identity

`pairClient` menentukan kelas device yang didaftarkan saat linking:

| Nilai | Kelas | Kegunaan |
|---|---|---|
| `web` | companion browser | Default. Satu-satunya nilai yang langsung berhasil di akun baru. |
| `android` | phone | Akun personal yang butuh media view-once. |
| `smb_android` | phone (Business) | Akun Business yang butuh media view-once. |

Kelas device dikunci saat linking. Mengubah `pairClient` pada session yang sudah ada tidak berpengaruh — hapus auth state lalu pair ulang.

### Akun passkey

Sebagian nomor mewajibkan passkey WebAuthn, bukan QR. Bot menyalakan bridge lokal, mencetak link `https://web.whatsapp.com/?drx-passkey=…`, lalu menunggu. Buka link itu di browser yang sudah memasang extension [Session-Helper](https://github.com/DranxX/Session-Helper). Berlaku untuk `qr` maupun `pairs`.

Kalau bot jalan di VM di belakang NAT, isi `passkeyHosts` dengan alamat publik supaya link memuat alamat yang bisa dijangkau browser. Port `46405` harus terbuka.

### View-once (RVO)

WhatsApp hanya mengirim media view-once ke companion berkelas phone. Session `web` hanya menerima envelope kosong tanpa `mediaKey`. Untuk mengaktifkan RVO, set `pairClient` ke `android` (personal) atau `smb_android` (Business), lalu pair ulang — kelas session tidak bisa dikonversi setelah terdaftar.

Akun WhatsApp Business menolak identitas `android` dengan pesan *"Anda hanya bisa menautkan ke aplikasi WhatsApp Business yang lain"*. Itu batas kebijakan akun, bukan bug bot. `smb_android` adalah kelas phone yang kompatibel dengan Business.

### Berbagi session

`db/session/template-session.db` adalah database SQLite whatsmeow. File ini bisa dicopy antara **SAZA-Bot-Go** dan **Drx-Bot** tanpa perubahan. Baileys (`db/session/session.db`) dan Zapo (`.auth/state.sqlite`) memakai skema berbeda dan tidak bisa membacanya — bot tersebut perlu login sendiri.

## Command Bawaan

| Command | Kategori | Keterangan |
|---|---|---|
| `.menu` / `.help` | info | Menampilkan command berdasarkan kategori |
| `.profile` | info | Menampilkan status premium dan kredit |
| `.msgbuild` / `.airich` | info | Demo rich response dan interactive message |
| `.hello` / `.hi` | info | Contoh plugin Go |
| `.ping` / `.stats` / `.status` | utility | Latency, CPU, RAM, platform, dan uptime |
| `$ <command>` | owner | Menjalankan shell command dengan timeout 30 detik |
| `.set <mode>` | owner | Mengubah `public`, `ponly`, `gonly`, atau `self` |
| `.setp <prefix>` / `.setprefix` | owner | Mengubah prefix dan menyimpan config |
| `.ban <target> [durasi]` | owner | Ban permanen atau sementara |
| `.unban <target>` | owner | Menghapus ban |
| `.listban` / `.banlist` | owner | Daftar banned user |
| `.addprem <target> [durasi]` | owner | Menambah atau memperbarui premium |
| `.delprem <target>` | owner | Menghapus premium |
| `.listprem` | owner | Daftar premium dan kredit |
| `.rstc [nomor\|all]` | utility | React pesan pakai sticker tersimpan (sticker annotation) |
| `.rstc --set` / `add` / `--reset` | utility | Owner: menyusun, menambah, atau menghapus set sticker |
| `.rvo` / `.reveal` / `.resend` | owner | Kirim ulang media yang di-reply, termasuk view-once (butuh session kelas phone) |
| `.tema <warna\|#hex>` / `bubble` / `reset` | group | Beta: ubah wallpaper dan skema bubble grup (admin grup) |
| `.rawmsg` | owner | Dump payload mentah pesan yang di-reply beserta pasangannya |
| `.runraw [nomor]` | owner | Kirim ulang hasil `.rawmsg`, termasuk bundle (live photo, HD, album) |
| `.dbcheck` / `.dbstatus` | owner | Kesehatan database: ukuran, tabel, baris, journal mode, integrity check |

Setiap command juga punya halaman detail: `<prefix>help <command>` menampilkan
kategori, alias, dan cara pakainya.

### Inspeksi dan replay pesan

Live photo, upload HD, album, dan photo poll itu beberapa pesan wire yang
dihubungkan `messageContextInfo.messageAssociation`, jadi dump biasa kehilangan
separuh gambaran. Reply pesan dengan `.rawmsg` untuk melihat payload saat pesan
tiba plus semua anak yang ter-index, lalu reply output itu dengan `.runraw` untuk
mengirim semuanya lagi:

```
.rawmsg          → dump JSON (root + anak + annotation)
.runraw          → kirim ulang seluruh bundle, ID parent ditulis ulang
.runraw 2        → kirim payload kedua saja
```

Detail tabel association, layout penyimpanan, dan batasannya ada di
[docs/id/message-inspection.md](docs/id/message-inspection.md), versi Inggrisnya
di [docs/eng/message-inspection.md](docs/eng/message-inspection.md).

Durasi mendukung gabungan `s`, `m`, `h`, dan `d`, misalnya `30m`, `12h`, atau `1d12h`. Tanpa durasi berarti permanen.

Target user dapat diberikan melalui:

1. reply pesan target
2. mention `@user`
3. nomor langsung, misalnya `.ban 6281234567890 1h`
4. pada chat pribadi, target default adalah lawan chat jika tidak ada target eksplisit.

## Membuat Plugin Singkat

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

Simpan file, lalu restart `make run` atau build ulang. Plugin berada dalam package `plugins`, jadi dapat langsung memakai `Plugin`, `Ctx`, `Register`, dan helper package tersebut.

Kategori umum: `ai`, `info`, `utility`, `downloader`, `owner`, dan `hidden`. Plugin `hidden` tidak muncul di menu dan biasanya memakai `Before` hook.

## Rich Message Singkat

```go
import "template-go/lib"

return lib.NewComposer(c.Client).
    WithHeader("Hasil Pencarian").
    AppendText("Berikut hasil untuk *Saza-Bot*.").
    AppendCode("go", "fmt.Println(\"hello\")").
    AppendTable([][]string{
        {"File", "Fungsi"},
        {"main.go", "Entry point"},
    }).
    AppendSuggestedPills([]string{"Menu", "Profile"}).
    DispatchMessage(ctx, c.Chat, c.Event)
```

Builder lain yang tersedia:

- `lib.NewActionComposer(...)` — quick reply, URL, copy, dan single-select
- `lib.NewSimpleFlow(...)` — kartu tombol ringkas
- `lib.NewCarouselComposer(...)` — carousel dari beberapa interactive card.

## Format Log

| Tag | Isi |
|---|---|
| `[msg]` | Pesan teks |
| `[img]` / `[vid]` / `[doc]` | Media dengan caption |
| `[audio]` | Audio/voice note tanpa teks tidak menjadi command |
| `[self]` | Pesan dari device bot |
| `[command]` | Command yang ditemukan dan dieksekusi |
| `[PLUGIN ERROR]` | Handler mengembalikan error |
| `[SESSION]` | Login, koneksi, disconnect, dan reconnect |
| `[CACHE]` | Invalidasi metadata grup |

Reaction, sticker, dan protocol message dilewati sebelum dispatch command.

## Penyimpanan

```text
db/
├── session/template-session.db
├── banned/banned.db
└── premium/premium.db
```

Semua database menggunakan SQLite dengan WAL, `synchronous=NORMAL`, dan `busy_timeout=5000`. File runtime di bawah `db/` diabaikan Git.

### Ban

Ban dicocokkan menggunakan nomor telepon dan LID. Entri kedaluwarsa dibersihkan secara lazy ketika store diakses. Proteksi spam memakai identitas nomor, LID, dan JID yang menunjuk state penghitung sama agar tidak mudah dilewati.

Aturan spam command:

- yang dihitung hanya command berprefix; chat biasa tidak dihitung dan hanya masuk log
- pesan duplikat hasil redelivery reconnect dideduplikasi per ID sehingga tidak dihitung dobel
- maksimal 4 command dalam 1 detik — command ke-4 mendapat peringatan
- command ke-5 dalam 1 detik menghasilkan temporary ban 1 menit
- pesan lebih tua dari 60 detik diabaikan (anti-replay)
- penghitung di-reset setelah jeda dan state lama dibersihkan berkala.

### Premium

Premium memiliki **10 kredit per bulan**. Kredit di-reset secara lazy saat profil pertama kali dibaca pada periode kalender baru. Store juga menyediakan fungsi untuk consume, set, tambah, dan kurangi kredit.

## Arsitektur

### Startup dan koneksi

```text
main()
  ├── config.Load("config.json")
  ├── init SQLite session, banned, premium
  ├── connectToWhatsApp()
  │     ├── buka sqlstore whatsmeow
  │     ├── login QR/pairing jika device belum terdaftar
  │     └── client.Connect() jika session sudah ada
  └── eventHandler
        ├── Connected      → reset backoff, resolve owner, warm cache
        ├── Disconnected   → jadwalkan reconnect
        ├── StreamReplaced → disconnect koneksi lama, reconnect 10 detik
        ├── LoggedOut      → hapus session, login ulang
        ├── Message        → handler.Handle()
        ├── GroupInfo      → invalidasi cache grup
        └── CallOffer      → tolak panggilan dan kirim pemberitahuan
```

### Pipeline pesan

```text
Message event
  ├── abaikan pesan lama (>60 detik), broadcast, protocol
  ├── unwrap ephemeral / view-once / document-with-caption
  ├── ekstrak text, type, quote, mention, sender
  ├── resolve LID → phone
  ├── cek blocklist untuk pesan grup
  ├── ambil metadata grup (cache 5 menit, stale-while-refresh)
  ├── hitung owner dan status admin grup
  ├── filter mode public / ponly / gonly / self
  ├── jalankan semua Before hook
  ├── parse prefix atau "$ "
  ├── normalisasi command Unicode NFD
  ├── lookup plugin → ban → spam → autoread
  └── plugin.Handler(context.Background(), c)
```

## Struktur Direktori

```text
template-go/
├── main.go                    # Startup, session, event loop, reconnect
├── Makefile
├── go.mod
├── config.json.example
├── config/
│   └── config.go              # Config thread-safe + persistence
├── handler/
│   └── handler.go             # Pipeline pesan, cache, spam protection
├── plugins/
│   ├── registry.go            # Registry plugin thread-safe
│   ├── ctx.go                 # Context, parser, dan helper pesan/media
│   ├── demo-hello.go
│   ├── info-*.go
│   ├── utility-*.go
│   ├── owner-*.go
│   └── hidden-*.go
├── lib/
│   ├── airich.go              # AIRich, native flow, carousel builders
│   └── airich_test.go
├── store/
│   ├── banned.go              # SQLite banned store
│   ├── premium.go             # SQLite premium + credit store
│   └── owner.go               # Cache identitas LID ↔ phone
├── docs/
│   ├── id/
│   └── eng/
└── db/                        # Dibuat otomatis tidak masuk Git
```

## Catatan Kompatibilitas

- Project bergantung pada versi pseudo `whatsmeow` yang tercantum di `go.mod`.
- Interactive/rich message memakai protobuf dan node internal WhatsApp. Dukungan dapat berubah mengikuti versi WhatsApp/whatsmeow.
- Watcher plugin runtime memakai Go `plugin`, yang umumnya tersedia di Linux/macOS dan tidak didukung native di Windows. Build/restart biasa tetap portabel selama dependency mendukung platform tersebut.
- Statistik server `.ping` membaca `/proc`, sehingga nilai CPU/RAM server paling lengkap di Linux.

<img src='https://i.imgur.com/LyHic3i.gif' width="100%"/>

## Lisensi dan Kredit

MIT — bebas digunakan untuk kebutuhan pribadi dan komersial. Base dibuat oleh **[@DranxX](https://github.com/DranXX)**.

Didukung oleh [whatsmeow](https://github.com/tulir/whatsmeow) dan SQLite pure-Go melalui [`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite).
