package plugins

import (
	"time"

	"template-go/store"

	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

// WhatsApp strips the audio attachment from quoted sound stickers, so the
// original attachment location is kept by message ID. Only the media
// descriptor is stored; no audio bytes ever touch disk or memory.
const audioStickerTTL = 30 * time.Minute

func RememberAudioSticker(id string, sticker *waProto.StickerMessage) {
	if id == "" || sticker == nil || sticker.GetAudioMessage() == nil {
		return
	}
	descriptor, err := proto.Marshal(sticker.GetAudioMessage())
	if err != nil || len(descriptor) == 0 {
		return
	}
	store.SaveAudioSticker(id, descriptor, audioStickerTTL)
}

func RememberAudioStickerFromMessage(id string, msg *waProto.Message) {
	RememberAudioSticker(id, stickerContent(msg))
}

func LookupAudioSticker(id string) *waProto.AudioMessage {
	descriptor, ok := store.LoadAudioSticker(id)
	if !ok {
		return nil
	}
	var audio waProto.AudioMessage
	if err := proto.Unmarshal(descriptor, &audio); err != nil {
		return nil
	}
	return &audio
}
