package lib

// Envelope unwrapping. WhatsApp nests the same content in several wrappers
// (ephemeral, view-once, document-with-caption, edit, lottie sticker, audio
// sticker) and can nest them more than one deep. Features that walk a message —
// command dispatch, sticker input, association lookup, bundle replay — must peel
// the same list, so it lives here instead of being re-implemented per plugin.

import (
	waE2E "go.mau.fi/whatsmeow/proto/waE2E"
)

// UnwrapDepth bounds the peeling so a malformed message cannot loop.
const UnwrapDepth = 6

// UnwrapOne peels exactly one envelope layer and returns msg unchanged when there
// is nothing to peel.
func UnwrapOne(msg *waE2E.Message) *waE2E.Message {
	if msg == nil {
		return nil
	}
	switch {
	case msg.GetEphemeralMessage().GetMessage() != nil:
		return msg.GetEphemeralMessage().GetMessage()
	case msg.GetViewOnceMessage().GetMessage() != nil:
		return msg.GetViewOnceMessage().GetMessage()
	case msg.GetViewOnceMessageV2().GetMessage() != nil:
		return msg.GetViewOnceMessageV2().GetMessage()
	case msg.GetViewOnceMessageV2Extension().GetMessage() != nil:
		return msg.GetViewOnceMessageV2Extension().GetMessage()
	case msg.GetDocumentWithCaptionMessage().GetMessage() != nil:
		return msg.GetDocumentWithCaptionMessage().GetMessage()
	case msg.GetEditedMessage().GetMessage() != nil:
		return msg.GetEditedMessage().GetMessage()
	case msg.GetLottieStickerMessage().GetMessage() != nil:
		return msg.GetLottieStickerMessage().GetMessage()
	case msg.GetAudioStickerMessage().GetMessage() != nil:
		return msg.GetAudioStickerMessage().GetMessage()
	// Live photo, HD upload and album children arrive inside this wrapper.
	case msg.GetAssociatedChildMessage().GetMessage() != nil:
		return msg.GetAssociatedChildMessage().GetMessage()
	}
	return msg
}

// UnwrapMessage returns the innermost message, unwrapping up to UnwrapDepth
// envelopes.
func UnwrapMessage(msg *waE2E.Message) *waE2E.Message {
	for depth := 0; depth < UnwrapDepth && msg != nil; depth++ {
		next := UnwrapOne(msg)
		if next == nil || next == msg {
			return msg
		}
		msg = next
	}
	return msg
}

// WalkEnvelopes visits msg and each wrapper inside it, outermost first, stopping
// at stop==nil. It exists for lookups that answer at a specific depth, such as
// "which wrapper carries the message association".
func WalkEnvelopes(msg *waE2E.Message, visit func(*waE2E.Message) bool) {
	for depth := 0; depth < UnwrapDepth && msg != nil; depth++ {
		if !visit(msg) {
			return
		}
		next := UnwrapOne(msg)
		if next == nil || next == msg {
			return
		}
		msg = next
	}
}
