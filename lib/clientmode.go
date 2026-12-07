package lib

// ClientMode is the platform identity this bot presents to WhatsApp. It is
// fixed when the session is linked, so changing it later requires re-pairing.
type ClientMode string

const (
	ClientWeb        ClientMode = "web"
	ClientAndroid    ClientMode = "android"
	ClientSMBAndroid ClientMode = "smb_android"
)

// RVOHiddenReply is shown when a command that needs a phone-class session is
// invoked on a web-class session. It stays short because it may be sent in a
// group; the full explanation lives in the help text, not in the reply.
const RVOHiddenReply = "Fitur ini cuma aktif kalau session terdaftar sebagai Android. Session sekarang web-class — hapus session dan pair ulang dengan pairClient=android."

var currentClientMode = ClientWeb

// rvoOverride is the config `rvoEnabled` tri-state: nil follows the session
// class, false hides the command everywhere, true offers it regardless.
var rvoOverride *bool

// SetRVOEnabled applies the config override. nil restores session-class
// behaviour.
func SetRVOEnabled(enabled *bool) {
	rvoOverride = enabled
}

// SetClientMode normalizes a config value. Unknown values fall back to web,
// which is the only mode available on WhatsApp Business accounts.
func SetClientMode(value string) {
	switch ClientMode(value) {
	case ClientAndroid:
		currentClientMode = ClientAndroid
	case ClientSMBAndroid:
		currentClientMode = ClientSMBAndroid
	default:
		currentClientMode = ClientWeb
	}
}

func CurrentClientMode() ClientMode {
	return currentClientMode
}

// RVOAvailable reports whether WhatsApp sends view-once media to this session.
// Only phone-class companions receive the media descriptor; config `rvoEnabled`
// can override that either way.
func RVOAvailable() bool {
	if rvoOverride != nil {
		return *rvoOverride
	}
	return currentClientMode != ClientWeb
}
