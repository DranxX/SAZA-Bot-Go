# Inspecting and replaying raw messages

`SAZA-Bot-Go` can show you the exact WhatsApp payload behind a message and send
it again later. This is a debugging tool for protocol work: live photos, HD
uploads, albums and photo polls are **not** single messages on the wire, and
`.rawmsg` / `.runraw` are the only way to see and reproduce them faithfully.

Both commands are owner-only. They execute or reveal arbitrary message protos,
so they are never exposed to regular users.

## One message, several wire messages

WhatsApp groups related messages with `messageContextInfo.messageAssociation`.
The child message names its parent by key, so a client has to keep an index to
reassemble the logical message.

| Feature | Wire shape | Association |
|---|---|---|
| Live photo (motion photo) | `imageMessage` parent + separate `associatedChildMessage{videoMessage}` | `MOTION_PHOTO` (12) |
| HD photo / video | SD parent + `associatedChildMessage` HD child | `HD_IMAGE_DUAL_UPLOAD` (10) / `HD_VIDEO_DUAL_UPLOAD` (5) |
| Album | `albumMessage` container + one plain message per item | `MEDIA_ALBUM` (1) |
| Photo poll | poll message + `pollCreationOptionImageMessage` children | `MEDIA_POLL` (7) |
| Sticker reaction | `associatedChildMessage{stickerMessage}` | `STICKER_ANNOTATION` (11) |

The bot indexes every child it receives under its parent ID
(`plugins/assoccache.go`) and persists the index in
`db/media/descriptors.db`, so a live photo that arrived before a restart still
replays afterwards. At startup the index is rebuilt from the stored descriptors
and the log prints how many pairs were restored.

## `.rawmsg`

Reply to a message:

```
.rawmsg
```

The bot dumps the arrival payload — not the normalized quoted copy, which loses
media URLs, sound-sticker audio and text structure — plus every associated child
it indexed. Sticker annotations stacked on the message are listed too. At most
10 JSON blocks are rendered (a 20-item album would be rejected by WhatsApp), and
the full bundle stays cached for `.runraw`.

## `.runraw`

Reply to the `.rawmsg` output:

```
.runraw
```

That re-sends the whole bundle in order. Message IDs are allocated up front and
every child's `parentMessageKey` is rewritten to the ID its parent was just sent
with, so a live photo still renders as a live photo even when replayed into a
different chat.

`runraw 2` sends the second payload only — useful when debugging a single child.

### What it refuses

- `protocolMessage` payloads are rejected. Replaying one can revoke or edit a
  real message instead of re-sending content.
- A bundle larger than 32 payloads is truncated.

### Shapes that replay unchanged

Single-message payloads are relayed as captured — no association to rewrite, no
extra stanza nodes needed. Each one is covered by a test that asserts the wire
payload comes out identical:

| Shape | Field |
|---|---|
| Photo | `imageMessage` |
| Video | `videoMessage` |
| Video note (round bubble) | `ptvMessage` |
| Voice note / audio | `audioMessage` |
| Sticker (incl. sound sticker) | `stickerMessage` (audio in field 26) |
| Document, contact, location | `documentMessage`, `contactMessage`, `locationMessage` |
| Live location | `liveLocationMessage` |
| Poll creation | `pollCreationMessage` |
| Link preview / text | `extendedTextMessage`, `conversation` |

Bundles — live photo, HD upload, album — are replayed in order with every
child retargeted to the parent that was just sent, including a child delivered
inside `associatedChildMessage`.

### Known limits

- Media payloads reuse the original `URL`, `directPath` and `mediaKey`. Those are
  pre-signed with an expiry (`oe=`); a very old capture can fail to render on the
  receiver even though the payload is valid.
- `messageSecret` is replayed verbatim, which is what receivers expect for a
  pairing token.
- Whether the server accepts a replayed association in an ordinary chat is not
  guaranteed by any public documentation; it works for the association types
  above because the payload matches what an official client produces.

## `.rstc` — react with a saved sticker

```
.rstc              # react with one random saved sticker
.rstc 3            # react with sticker #3
.rstc all          # stack every saved sticker (max 20)
.rstc --plain      # send as a normal sticker reply, not an annotation
.rstc add          # owner: reply a sticker (or .rawmsg output) to append it
.rstc --set        # owner: reply a sticker to rebuild the set
.rstc --reset      # owner: clear the set
```

Annotations are sent as `associatedChildMessage` + `MOTION`-style association
with a fresh 32-byte `messageSecret`, which is what makes WhatsApp stack them.
Lottie (animated vector) stickers keep their `contextInfo.mediaDomainInfo`, so a
Lottie sticker reacts exactly like a normal one.

Nothing is saved implicitly: a casual sticker in a group can never replace the
react sticker, because only an armed `--set` / `add` captures a sticker.

## `.tema` — group chat theme (beta)

```
.tema list
.tema pink
.tema #FF69B4
.tema bubble royal-blue-tonal
.tema pink | royal-blue-tonal
.tema reset
reply a picture + .tema
.tema https://example.com/wallpaper.jpg
```

Sends a `CHAT_THEME_SETTING` protocol message. Solid colours and bubble schemes
are instant; a custom wallpaper image is centre-cropped to 1080×2340, encrypted
with the WhatsApp media envelope (HKDF-SHA256 with info
`WhatsApp Chat Wallpaper Keys` → AES-256-CBC + 10-byte HMAC tail), uploaded to
`mms/chat-wallpaper-image`, then referenced in the payload.

Group admin only. Only the official clients are proven renderers, which is why
the command is marked beta.

## Storage

| What | Where | Retention |
|---|---|---|
| Arrival payload per message | memory (`.rawmsg` source) | 2 hours, 1000 entries |
| Media descriptors | `db/media/descriptors.db` | 7 days |
| Associated children | `db/media/descriptors.db` (`associated_message`) | 24 hours |
| `.rawmsg` dumps | memory, keyed by the dump message ID | 24 hours, 200 dumps |
| React stickers | `db/sticker/react-sticker.db` | permanent |

Nothing in this feature stores media bytes — only descriptors and protos.
