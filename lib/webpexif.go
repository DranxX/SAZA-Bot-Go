package lib

// WhatsApp sound stickers carry the audio hash inside the sticker itself.
//
// The wire format is not "audio inside a WebP". It is two encrypted attachments
// linked by a protobuf envelope (field 134 `audioStickerMessage`), and the only
// thing that tells the client the two belong together is a `0x5741` ("WA") EXIF
// entry in the WebP holding JSON with `sound-sha256` — the base64 SHA-256 of the
// unencrypted Ogg/Opus file. Without that entry the receiver shows the sticker
// and refuses the audio ("tidak dapat memutar audio"), even when the audio
// descriptor in the payload is perfect.
//
// This file builds that entry: a big-endian TIFF block (the EXIF payload) and
// the RIFF surgery to attach it to an existing WebP, including the VP8X EXIF
// flag so readers know the chunk exists.

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
)

// waExifTag is WhatsApp's private TIFF tag ("WA" as big-endian 0x5741).
const waExifTag = 0x5741

// SoundStickerMetadata is the JSON payload the client reads from the 0x5741
// entry. Only sound-sha256 is required; the rest is copied from what official
// stickers carry so the entry looks familiar to any reader.
type SoundStickerMetadata struct {
	SoundSHA256 string `json:"sound-sha256"`
}

// SoundHash returns the base64 SHA-256 of the plaintext audio.
func SoundHash(audio []byte) string {
	sum := sha256.Sum256(audio)
	return base64.StdEncoding.EncodeToString(sum[:])
}

// BuildWASoundExif renders the TIFF/EXIF payload carrying the sound hash.
//
// Layout (big-endian):
//
//	"MM" 0x2a, offset 8 (IFD0)
//	IFD0: 1 entry
//	  tag 0x5741, type UNDEFINED(7), count N, value offset 26
//	next IFD offset 0
//	JSON bytes
func BuildWASoundExif(audio []byte) ([]byte, error) {
	payload, err := json.Marshal(SoundStickerMetadata{SoundSHA256: SoundHash(audio)})
	if err != nil {
		return nil, err
	}
	// 8 bytes header + 2 count + 12 entry + 4 next-offset.
	const valueOffset = 26
	buf := make([]byte, valueOffset+len(payload))
	copy(buf[0:2], "MM")
	binary.BigEndian.PutUint16(buf[2:4], 0x002a)
	binary.BigEndian.PutUint32(buf[4:8], 8)
	binary.BigEndian.PutUint16(buf[8:10], 1)
	binary.BigEndian.PutUint16(buf[10:12], waExifTag)
	binary.BigEndian.PutUint16(buf[12:14], 7) // UNDEFINED
	binary.BigEndian.PutUint32(buf[14:18], uint32(len(payload)))
	binary.BigEndian.PutUint32(buf[18:22], valueOffset)
	binary.BigEndian.PutUint32(buf[22:26], 0)
	copy(buf[valueOffset:], payload)
	return buf, nil
}

// ParseWASoundExif reads the sound metadata back out of an EXIF payload. Used by
// tests and by the inspector, so a broken entry is never shipped silently.
func ParseWASoundExif(exif []byte) (SoundStickerMetadata, error) {
	var out SoundStickerMetadata
	if len(exif) < 8 || string(exif[:2]) != "MM" {
		return out, fmt.Errorf("not a big-endian TIFF block")
	}
	first := int(binary.BigEndian.Uint32(exif[4:8]))
	if first+2 > len(exif) {
		return out, fmt.Errorf("truncated IFD")
	}
	count := int(binary.BigEndian.Uint16(exif[first : first+2]))
	entry := first + 2
	for i := 0; i < count; i++ {
		start := entry + i*12
		if start+12 > len(exif) {
			return out, fmt.Errorf("truncated IFD entry")
		}
		tag := binary.BigEndian.Uint16(exif[start : start+2])
		if tag != waExifTag {
			continue
		}
		size := int(binary.BigEndian.Uint32(exif[start+4 : start+8]))
		offset := int(binary.BigEndian.Uint32(exif[start+8 : start+12]))
		if offset+size > len(exif) {
			return out, fmt.Errorf("0x5741 value out of range")
		}
		if err := json.Unmarshal(exif[offset:offset+size], &out); err != nil {
			return out, err
		}
		return out, nil
	}
	return out, fmt.Errorf("0x5741 entry missing")
}

// AttachSoundMetadata adds (or replaces) the WA EXIF chunk on a WebP sticker so
// the client knows which audio belongs to it.
func AttachSoundMetadata(webpData, audio []byte) ([]byte, error) {
	if len(webpData) < 12 || string(webpData[:4]) != "RIFF" || string(webpData[8:12]) != "WEBP" {
		return nil, fmt.Errorf("not a WebP file")
	}
	if len(audio) == 0 {
		return nil, fmt.Errorf("no audio to describe")
	}
	exif, err := BuildWASoundExif(audio)
	if err != nil {
		return nil, err
	}

	chunk := make([]byte, 8+len(exif)+len(exif)%2)
	copy(chunk[0:4], "EXIF")
	binary.LittleEndian.PutUint32(chunk[4:8], uint32(len(exif)))
	copy(chunk[8:], exif) // padding byte stays zero when the payload is odd

	// Drop any EXIF chunk the encoder already wrote, so there is exactly one.
	body := stripChunk(webpData[12:], "EXIF")
	// The VP8X flags byte (bit 3 = EXIF) lives at offset 8 of the first chunk,
	// which is byte 20 of the file. Set it when a VP8X header exists.
	body = setVP8XFlag(body, 0x08)

	out := make([]byte, 0, 12+len(body)+len(chunk))
	out = append(out, webpData[:4]...)
	out = append(out, make([]byte, 4)...) // RIFF size placeholder
	out = append(out, webpData[8:12]...)
	out = append(out, body...)
	out = append(out, chunk...)
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(out)-8))
	return out, nil
}

// stripChunk removes every RIFF chunk with the given fourcc from body.
func stripChunk(body []byte, fourcc string) []byte {
	out := make([]byte, 0, len(body))
	for offset := 0; offset+8 <= len(body); {
		id := string(body[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(body[offset+4 : offset+8]))
		end := offset + 8 + size
		if size < 0 || end > len(body) {
			break
		}
		padded := end
		if size%2 == 1 && padded < len(body) {
			padded++
		}
		if id != fourcc {
			out = append(out, body[offset:padded]...)
		}
		offset = padded
	}
	return out
}

// setVP8XFlag ORs flag bits into the VP8X chunk's flags byte when present.
func setVP8XFlag(body []byte, flag byte) []byte {
	if len(body) < 18 || string(body[0:4]) != "VP8X" {
		return body
	}
	out := make([]byte, len(body))
	copy(out, body)
	out[8] |= flag
	return out
}
