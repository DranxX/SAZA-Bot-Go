# Inspeksi dan replay pesan mentah

`SAZA-Bot-Go` bisa menunjukkan payload WhatsApp asli di balik sebuah pesan dan
mengirimnya ulang kapan saja. Ini alat debugging protokol: live photo, upload HD,
album, dan photo poll **bukan** satu pesan di wire, dan `.rawmsg` / `.runraw`
adalah satu-satunya cara melihat serta mereproduksinya dengan utuh.

Kedua command ini khusus owner. Isinya menjalankan atau membuka proto pesan
sembarang, jadi tidak pernah dibuka untuk user biasa.

## Satu pesan, beberapa pesan wire

WhatsApp mengelompokkan pesan terkait lewat
`messageContextInfo.messageAssociation`. Pesan anak menyebut parent-nya lewat key,
jadi client harus menyimpan index untuk menyatukan pesan logisnya.

| Fitur | Bentuk di wire | Association |
|---|---|---|
| Live photo (motion photo) | parent `imageMessage` + `associatedChildMessage{videoMessage}` terpisah | `MOTION_PHOTO` (12) |
| Foto/video HD | parent SD + anak HD di `associatedChildMessage` | `HD_IMAGE_DUAL_UPLOAD` (10) / `HD_VIDEO_DUAL_UPLOAD` (5) |
| Album | container `albumMessage` + satu pesan per item | `MEDIA_ALBUM` (1) |
| Photo poll | pesan poll + anak `pollCreationOptionImageMessage` | `MEDIA_POLL` (7) |
| Sticker reaction | `associatedChildMessage{stickerMessage}` | `STICKER_ANNOTATION` (11) |

Bot meng-index setiap anak yang masuk berdasarkan ID parent
(`plugins/assoccache.go`) dan menyimpannya di `db/media/descriptors.db`, jadi live
photo yang masuk sebelum restart tetap bisa di-replay setelahnya. Saat startup
index dibangun ulang dari descriptor tersimpan dan log menampilkan jumlah
pasangan yang dipulihkan.

## `.rawmsg`

Reply ke sebuah pesan:

```
.rawmsg
```

Bot men-dump payload saat pesan tiba — bukan quoted copy yang sudah dinormalisasi
(URL media, audio sound sticker, dan struktur teks hilang di sana) — plus semua
anak berasosiasi yang ter-index. Sticker annotation yang menumpuk di pesan itu
ikut didaftar. Maksimal 10 blok JSON ditampilkan (album 20 item akan ditolak
WhatsApp), sedangkan seluruh bundle tetap tersimpan untuk `.runraw`.

## `.runraw`

Reply ke output `.rawmsg`:

```
.runraw
```

Perintah ini mengirim ulang seluruh bundle secara berurutan. ID pesan disiapkan
di awal dan `parentMessageKey` setiap anak ditulis ulang ke ID parent yang baru
saja dikirim, jadi live photo tetap tampil sebagai live photo walau di-replay ke
chat lain.

`runraw 2` hanya mengirim payload kedua — berguna saat mendebug satu anak saja.

### Yang ditolak

- Payload `protocolMessage` ditolak. Replay payload itu bisa me-revoke atau
  mengedit pesan asli, bukan mengirim ulang konten.
- Bundle lebih dari 32 payload dipotong.

### Tipe yang di-replay apa adanya

Payload satu pesan dikirim apa adanya — tidak ada association yang perlu
ditulis ulang dan tidak butuh node tambahan. Semuanya ada test-nya: payload yang
keluar harus identik dengan yang di-capture.

| Tipe | Field |
|---|---|
| Foto | `imageMessage` |
| Video | `videoMessage` |
| Video note (bulat) | `ptvMessage` |
| Voice note / audio | `audioMessage` |
| Sticker (termasuk sound sticker) | `stickerMessage` (audio di field 26) |
| Dokumen, kontak, lokasi | `documentMessage`, `contactMessage`, `locationMessage` |
| Live location | `liveLocationMessage` |
| Buat poll | `pollCreationMessage` |
| Preview link / teks | `extendedTextMessage`, `conversation` |

Bundle — live photo, HD upload, album — dikirim berurutan dengan setiap child
diarahkan ke parent yang baru saja terkirim, termasuk child yang datang di dalam
`associatedChildMessage`.

### Batasan yang diketahui

- Payload media memakai `URL`, `directPath`, dan `mediaKey` asli. Ketiganya
  ditandatangani dengan masa berlaku (`oe=`); capture yang sangat lama bisa gagal
  tampil di penerima walau payload-nya valid.
- `messageSecret` di-replay apa adanya, dan itu yang diharapkan penerima untuk
  token pairing.
- Belum ada dokumentasi publik yang menjamin server menerima association hasil
  replay di chat biasa; untuk tipe di atas hasilnya sesuai karena payload-nya
  identik dengan yang dibuat client resmi.

## `.rstc` — react pakai sticker tersimpan

```
.rstc              # react dengan satu sticker acak
.rstc 3            # react dengan sticker nomor 3
.rstc all          # tumpuk semua sticker tersimpan (maks 20)
.rstc --plain      # kirim sebagai sticker reply biasa, bukan annotation
.rstc add          # owner: reply sticker (atau output .rawmsg) untuk menambah
.rstc --set        # owner: reply sticker untuk menyusun ulang set
.rstc --reset      # owner: hapus set
```

Annotation dikirim sebagai `associatedChildMessage` dengan `messageSecret` 32 byte
baru — itu yang membuat WhatsApp menumpuknya. Sticker Lottie (animated vector)
mempertahankan `contextInfo.mediaDomainInfo`, jadi bereaksi sama seperti sticker
biasa.

Tidak ada penyimpanan implisit: sticker biasa di grup tidak akan pernah mengganti
sticker react, karena hanya `--set` / `add` yang menangkap sticker.

## `.tema` — tema chat grup (beta)

```
.tema list
.tema pink
.tema #FF69B4
.tema bubble royal-blue-tonal
.tema pink | royal-blue-tonal
.tema reset
reply gambar + .tema
.tema https://example.com/wallpaper.jpg
```

Mengirim protocol message `CHAT_THEME_SETTING`. Warna solid dan skema bubble
langsung jalan; wallpaper gambar di-crop ke 1080×2340, dienkripsi dengan envelope
media WhatsApp (HKDF-SHA256 info `WhatsApp Chat Wallpaper Keys` → AES-256-CBC +
HMAC 10 byte), di-upload ke `mms/chat-wallpaper-image`, lalu dirujuk di payload.

Khusus admin grup. Hanya client resmi yang terbukti bisa merender, karena itu
command ini ditandai beta.

## Penyimpanan

| Data | Lokasi | Retensi |
|---|---|---|
| Payload saat pesan tiba | memori (sumber `.rawmsg`) | 2 jam, 1000 entri |
| Media descriptor | `db/media/descriptors.db` | 7 hari |
| Anak berasosiasi | `db/media/descriptors.db` (`associated_message`) | 24 jam |
| Dump `.rawmsg` | memori, key = ID pesan dump | 24 jam, 200 dump |
| Sticker react | `db/sticker/react-sticker.db` | permanen |

Tidak ada byte media yang disimpan di fitur ini — hanya descriptor dan proto.
