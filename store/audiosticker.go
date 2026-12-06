package store

// Sound-sticker audio descriptors. WhatsApp strips the embedded audio when a
// sticker is quoted, so the attachment pointer must outlive the process. Only
// the serialized AudioMessage proto is stored (URL, direct path, media key,
// hashes, length, seconds) — never the audio bytes themselves.

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

var (
	audioStickerMu sync.Mutex
	audioStickerDB *sql.DB
)

// InitAudioSticker opens (or creates) the sound-sticker descriptor database.
func InitAudioSticker(path string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fmt.Println("[AUDIOSTICKER] mkdir failed:", err)
		return
	}
	db, err := sql.Open("sqlite", path+"?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000")
	if err != nil {
		fmt.Println("[AUDIOSTICKER] open failed:", err)
		return
	}
	audioStickerDB = db
	_, _ = audioStickerDB.Exec(`
		CREATE TABLE IF NOT EXISTS audio_sticker (
			message_id TEXT PRIMARY KEY,
			descriptor BLOB NOT NULL,
			expires_at INTEGER NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_audio_sticker_expires ON audio_sticker(expires_at);
	`)
}

// SaveAudioSticker stores an audio descriptor for the given message ID and
// prunes expired rows so the table stays bounded.
func SaveAudioSticker(messageID string, descriptor []byte, ttl time.Duration) {
	if audioStickerDB == nil || messageID == "" || len(descriptor) == 0 {
		return
	}
	now := time.Now()
	audioStickerMu.Lock()
	defer audioStickerMu.Unlock()
	_, _ = audioStickerDB.Exec(`DELETE FROM audio_sticker WHERE expires_at < ?`, now.Unix())
	_, _ = audioStickerDB.Exec(
		`INSERT INTO audio_sticker (message_id, descriptor, expires_at) VALUES (?, ?, ?)
		 ON CONFLICT(message_id) DO UPDATE SET descriptor=excluded.descriptor, expires_at=excluded.expires_at`,
		messageID, descriptor, now.Add(ttl).Unix(),
	)
}

// LoadAudioSticker returns the stored descriptor when it has not expired.
func LoadAudioSticker(messageID string) ([]byte, bool) {
	if audioStickerDB == nil || messageID == "" {
		return nil, false
	}
	audioStickerMu.Lock()
	defer audioStickerMu.Unlock()
	var descriptor []byte
	err := audioStickerDB.QueryRow(
		`SELECT descriptor FROM audio_sticker WHERE message_id = ? AND expires_at >= ?`,
		messageID, time.Now().Unix(),
	).Scan(&descriptor)
	if err != nil || len(descriptor) == 0 {
		return nil, false
	}
	return descriptor, true
}
