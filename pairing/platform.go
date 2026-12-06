package pairing

import "go.mau.fi/whatsmeow"

// Platform is one candidate value pair for the `companion_hello` stanza of the
// pairing-code handshake. The server validates `companion_platform_id` and
// `companion_platform_display` together and answers `400 bad-request` when it
// dislikes the combination, so they have to be chosen as a pair.
type Platform struct {
	// Key is the short name used in config (`pairPlatform`) and in logs.
	Key string
	// Client is the `companion_platform_id` value.
	Client whatsmeow.PairClientType
	// Display is the `companion_platform_display` value.
	Display string
}

// Platforms is the candidate list for the pairing-code handshake, kept for
// experiments. Normal linking uses WebControl instead: the Android client
// identity belongs in the ClientPayload of an existing session, not in the
// link stanza.
//
// The server validates `companion_platform_display` as `Browser (OS)`, with a
// recognized browser in the first slot. Observed on a live account:
//
//	e + "Android (Chrome)" -> 400
//	9 + "Android (Chrome)" -> 400
//	e + "Chrome (Linux)"   -> accepted, but no pair-success
//	e + "Chrome (Android)" -> accepted, but no pair-success
//	1 + "Chrome (Linux)"   -> accepted, but passkey ceremony required
//
// Baileys' android preset produces "Android (Chrome)" because its browser
// tuple is [browser, 'Android', ”] and socket.ts renders browser[1] first —
// the OS (Browser) order. Testers on Baileys PR #2201 independently reported
// that pairing code does not work with that preset, which matches all of the
// above. The Android identity is applied to the login payload after linking.
//
// A rejected `companion_hello` is answered before the phone is involved, so
// it sends no push notification and does not extend the pairing rate limit.
var Platforms = []Platform{
	{"e", whatsmeow.PairClientAndroid, "Chrome (Android)"},
	{"9", whatsmeow.PairClientOtherWebClient, "Chrome (Android)"},
	{"e", whatsmeow.PairClientAndroid, "Chrome (Linux)"},
	{"1", whatsmeow.PairClientChrome, "Chrome (Linux)"},
}

// WebControl is the stock web-companion stanza. This is what normal linking
// uses, because the link flow cannot create an Android companion regardless
// of what the ClientPayload claims.
var WebControl = Platform{"1", whatsmeow.PairClientChrome, "Chrome (Linux)"}

// ResolvePlatforms returns the candidates for a configured key. "auto" — and
// any unrecognised value — returns the full probe list. A recognised key pins
// that single entry, so once a value is confirmed the operator can stop probing.
func ResolvePlatforms(key string) []Platform {
	for _, p := range Platforms {
		if p.Key == key {
			return []Platform{p}
		}
	}
	return Platforms
}
