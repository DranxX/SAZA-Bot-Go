package plugins

// Tests for the .rstc --set capture flow: the sticker is armed by the command,
// then saved by the next sticker the owner sends in that chat.

import (
	"path/filepath"
	"testing"
	"time"

	"template-go/store"

	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func initTestStickerStore(t *testing.T) {
	t.Helper()
	store.InitReactSticker(filepath.Join(t.TempDir(), "react.db"))
}

// stickerMsg builds the minimum a StickerMessage needs to be saved. withAudio
// adds the nested AudioMessage that makes it an audio sticker.
func stickerMsg(withAudio bool) *waE2E.Message {
	s := &waE2E.StickerMessage{
		URL:      proto.String("https://mmg.whatsapp.net/sticker.enc"),
		Mimetype: proto.String("image/webp"),
	}
	if withAudio {
		// Audio rides in a oneof, not a plain field.
		s.Audio = &waE2E.StickerMessage_AudioMessage{
			AudioMessage: &waE2E.AudioMessage{URL: proto.String("https://mmg.whatsapp.net/audio.enc")},
		}
	}
	return &waE2E.Message{StickerMessage: s}
}

// Policy guard: react bebas untuk semua, ganti sticker hanya owner.
func TestRSTCSetIsOwnerOnly(t *testing.T) {
	if rstcSetAllowed(&Ctx{IsOwner: false}) {
		t.Fatal("non-owner tidak boleh boleh ganti sticker")
	}
	if !rstcSetAllowed(&Ctx{IsOwner: true}) {
		t.Fatal("owner harus bisa ganti sticker")
	}
	if rstcSetAllowed(nil) {
		t.Fatal("nil ctx tidak boleh lolos")
	}
}

func TestRSTCPendingIsOneShot(t *testing.T) {
	markRSTCPending("628111")
	if !takeRSTCPending("628111") {
		t.Fatal("pending pertama harus true")
	}
	if takeRSTCPending("628111") {
		t.Fatal("pending harus habis setelah dipakai sekali")
	}
}

func TestRSTCPendingExpires(t *testing.T) {
	// TTL negatif = langsung kedaluwarsa.
	ArmPending("628222", rstcAction, "", -time.Second)
	if takeRSTCPending("628222") {
		t.Fatal("pending kedaluwarsa tidak boleh dianggap aktif")
	}
}

// Sticker di grup tanpa --set tidak boleh menyentuh sticker tersimpan.
func TestGroupStickerWithoutSetIsIgnored(t *testing.T) {
	initTestStickerStore(t)
	if explicit, _, _ := HandleOwnerSticker(stickerMsg(false), "628333", true); explicit {
		t.Fatal("sticker grup tanpa --set tidak boleh dilaporkan sebagai --set")
	}
	if _, ok := store.LoadReactSticker(); ok {
		t.Fatal("sticker grup tanpa --set tidak boleh tersimpan")
	}
}

// --set harus bekerja di grup dan menyimpan descriptor.
func TestSetFlowSavesStickerInGroup(t *testing.T) {
	initTestStickerStore(t)
	markRSTCPending("628444")
	explicit, hasAudio, _ := HandleOwnerSticker(stickerMsg(false), "628444", true)
	if !explicit {
		t.Fatal("--set harus melaporkan explicit=true supaya user dapat konfirmasi")
	}
	if hasAudio {
		t.Fatal("sticker biasa tidak boleh dilaporkan sebagai audio")
	}
	descriptor, ok := store.LoadReactSticker()
	if !ok || len(descriptor) == 0 {
		t.Fatal("descriptor tidak tersimpan")
	}
}

// Sticker audio harus dikenali dan audio-nya ikut tersimpan di descriptor.
func TestAudioStickerKeepsAudioPointer(t *testing.T) {
	initTestStickerStore(t)
	markRSTCPending("628555")
	_, hasAudio, _ := HandleOwnerSticker(stickerMsg(true), "628555", true)
	if !hasAudio {
		t.Fatal("sticker dengan AudioMessage harus dikenali sebagai audio")
	}
	descriptor, ok := store.LoadReactSticker()
	if !ok {
		t.Fatal("descriptor tidak tersimpan")
	}
	var saved waE2E.StickerMessage
	if err := proto.Unmarshal(descriptor, &saved); err != nil {
		t.Fatalf("descriptor tidak bisa dibaca: %v", err)
	}
	if saved.GetAudioMessage() == nil {
		t.Fatal("pointer audio hilang dari descriptor")
	}
}

// Tanpa --set, sticker di private chat TIDAK boleh menyentuh set tersimpan.
// Ini bug yang dilaporkan: sticker react berubah sendiri setelah owner
// mengirim sticker biasa.
func TestPrivateStickerWithoutSetDoesNotSave(t *testing.T) {
	initTestStickerStore(t)
	store.SaveReactStickers([][]byte{[]byte("sticker-lama")})

	explicit, _, _ := HandleOwnerSticker(stickerMsg(false), "628666", false)
	if explicit {
		t.Fatal("private chat tanpa --set tidak boleh dianggap flow --set")
	}
	descriptors := store.LoadReactStickers()
	if len(descriptors) != 1 || string(descriptors[0]) != "sticker-lama" {
		t.Fatal("set tersimpan berubah padahal tidak ada --set")
	}
}

// Alur --set kedua harus mengganti set, bukan menumpuk.
func TestSetFlowReplacesSet(t *testing.T) {
	initTestStickerStore(t)
	store.SaveReactStickers([][]byte{[]byte("a"), []byte("b"), []byte("c")})

	markRSTCPending("628777")
	if _, _, count := HandleOwnerSticker(stickerMsg(false), "628777", true); count != 1 {
		t.Fatalf("set pertama harus menyisakan 1 sticker, dapat %d", count)
	}
	if got := store.ReactStickerCount(); got != 1 {
		t.Fatalf("set lama harus tergantikan, dapat %d", got)
	}
}

// Sticker berikutnya dalam window yang sama harus menambah, sampai batas.
func TestSetFlowAppendsUntilCap(t *testing.T) {
	initTestStickerStore(t)
	markRSTCPending("628888")

	for i := 1; i <= store.MaxReactStickers+2; i++ {
		if _, _, count := HandleOwnerSticker(stickerMsg(false), "628888", true); count != i && i <= store.MaxReactStickers {
			t.Fatalf("penambahan ke-%d: dapat count %d", i, count)
		}
	}
	if got := store.ReactStickerCount(); got != store.MaxReactStickers {
		t.Fatalf("harus berhenti di batas %d, dapat %d", store.MaxReactStickers, got)
	}
}
