package plugins

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"go.mau.fi/whatsmeow"
	"google.golang.org/protobuf/proto"
)

// Hash golden yang sama dengan test di Drx-Bot: port yang "stiker audionya gak
// work" sementara Drx jalan punya perbedaan byte di payload, dan test ini
// membuatnya kelihatan, bukan ditebak.
func TestSoundStickerMessageMatchesDrx(t *testing.T) {
	stickerUpload := whatsmeow.UploadResponse{
		URL:           "https://mmg.whatsapp.net/sticker",
		DirectPath:    "/v/t62/sticker",
		MediaKey:      []byte("0123456789abcdef0123456789abcdef"),
		FileEncSHA256: []byte("enc-sha"),
		FileSHA256:    []byte("plain-sha"),
	}
	audioUpload := whatsmeow.UploadResponse{
		URL:           "https://mmg.whatsapp.net/audio",
		DirectPath:    "/v/t62/audio",
		MediaKey:      []byte("fedcba9876543210fedcba9876543210"),
		FileEncSHA256: []byte("aenc-sha"),
		FileSHA256:    []byte("aplain-sha"),
	}
	wave := make([]byte, 64)
	for i := range wave {
		wave[i] = byte(i * 3)
	}
	const epoch = int64(1_800_000_000)
	msg := SoundStickerMessage(stickerUpload, 12345, audioUpload, 6789,
		"audio/ogg; codecs=opus", 7, 512, 512, false, wave, epoch*1000, epoch)
	raw, err := proto.Marshal(msg)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	sum := sha256.Sum256(raw)
	got := hex.EncodeToString(sum[:])
	t.Logf("sha256=%s bytes=%d", got, len(raw))
	const want = "e0c217b3b6f232591ee0b6bc953b4bfa4ec53e16a7b81dc35b09c9db0aef1510"
	if got != want {
		t.Fatalf("payload berbeda dari Drx: %s (want %s)", got, want)
	}
}
