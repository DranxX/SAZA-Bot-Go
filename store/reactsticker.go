package store

// The owner's react stickers: serialized StickerMessage protos that .rstc
// re-sends as sticker-annotation reactions. Up to MaxReactStickers can be
// stored, because WhatsApp renders several annotations on one message — that is
// how the "many stickers on one message" look is produced.
//
// Only descriptors are stored (URL, direct path, media key, hashes, audio
// pointer) — never the sticker bytes.

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// MaxReactStickers caps the set. The owner asked for 20 slots; sends are
// explicit (.rstc picks one, a number, or all), so the cap only bounds storage.
const MaxReactStickers = 20

var (
	reactStickerMu sync.Mutex
	reactStickerDB *sql.DB
)

// InitReactSticker opens (or creates) the react-sticker database and migrates
// the old single-sticker row into the list table.
func InitReactSticker(path string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fmt.Println("[REACTSTICKER] mkdir failed:", err)
		return
	}
	db, err := sql.Open("sqlite", path+"?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000")
	if err != nil {
		fmt.Println("[REACTSTICKER] open failed:", err)
		return
	}
	reactStickerDB = db
	_, _ = db.Exec(`
		CREATE TABLE IF NOT EXISTS react_stickers (
			position INTEGER PRIMARY KEY,
			descriptor BLOB NOT NULL,
			saved_at INTEGER NOT NULL
		);
	`)
	migrateSingleReactSticker()
}

// migrateSingleReactSticker moves the legacy single row into the new table once.
func migrateSingleReactSticker() {
	var descriptor []byte
	err := reactStickerDB.QueryRow(`SELECT descriptor FROM react_sticker WHERE id = 1`).Scan(&descriptor)
	if err != nil || len(descriptor) == 0 {
		return
	}
	var count int
	if err := reactStickerDB.QueryRow(`SELECT COUNT(*) FROM react_stickers`).Scan(&count); err != nil || count > 0 {
		return
	}
	_, _ = reactStickerDB.Exec(
		`INSERT INTO react_stickers (position, descriptor, saved_at) VALUES (0, ?, ?)`,
		descriptor, time.Now().Unix(),
	)
}

// SaveReactStickers replaces the whole set.
func SaveReactStickers(descriptors [][]byte) {
	if reactStickerDB == nil {
		return
	}
	reactStickerMu.Lock()
	defer reactStickerMu.Unlock()
	tx, err := reactStickerDB.Begin()
	if err != nil {
		return
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`DELETE FROM react_stickers`); err != nil {
		return
	}
	now := time.Now().Unix()
	for i, d := range descriptors {
		if i >= MaxReactStickers {
			break
		}
		if len(d) == 0 {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO react_stickers (position, descriptor, saved_at) VALUES (?, ?, ?)`, i, d, now); err != nil {
			return
		}
	}
	_ = tx.Commit()
}

// AddReactSticker appends one sticker and returns the new count. When the set is
// full the oldest entry is dropped, so adding never silently does nothing.
func AddReactSticker(descriptor []byte) int {
	if reactStickerDB == nil || len(descriptor) == 0 {
		return ReactStickerCount()
	}
	reactStickerMu.Lock()
	defer reactStickerMu.Unlock()

	var count int
	if err := reactStickerDB.QueryRow(`SELECT COUNT(*) FROM react_stickers`).Scan(&count); err != nil {
		return 0
	}
	if count >= MaxReactStickers {
		_, _ = reactStickerDB.Exec(`DELETE FROM react_stickers WHERE position = (
			SELECT MIN(position) FROM react_stickers)`)
		count--
	}
	// Positions are not renumbered after a delete, so the next slot is max+1 —
	// using count would overwrite an existing row.
	var maxPos sql.NullInt64
	_ = reactStickerDB.QueryRow(`SELECT MAX(position) FROM react_stickers`).Scan(&maxPos)
	next := 0
	if maxPos.Valid {
		next = int(maxPos.Int64) + 1
	}
	_, _ = reactStickerDB.Exec(
		`INSERT OR REPLACE INTO react_stickers (position, descriptor, saved_at) VALUES (?, ?, ?)`,
		next, descriptor, time.Now().Unix(),
	)
	return count + 1
}

// LoadReactStickers returns every stored descriptor, oldest first.
func LoadReactStickers() [][]byte {
	if reactStickerDB == nil {
		return nil
	}
	reactStickerMu.Lock()
	defer reactStickerMu.Unlock()
	rows, err := reactStickerDB.Query(`SELECT descriptor FROM react_stickers ORDER BY position`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out [][]byte
	for rows.Next() {
		var d []byte
		if err := rows.Scan(&d); err == nil && len(d) > 0 {
			out = append(out, d)
		}
	}
	return out
}

// ReactStickerCount reports how many stickers are stored.
func ReactStickerCount() int {
	if reactStickerDB == nil {
		return 0
	}
	reactStickerMu.Lock()
	defer reactStickerMu.Unlock()
	var n int
	_ = reactStickerDB.QueryRow(`SELECT COUNT(*) FROM react_stickers`).Scan(&n)
	return n
}

// ClearReactStickers removes the whole set.
func ClearReactStickers() {
	if reactStickerDB == nil {
		return
	}
	reactStickerMu.Lock()
	defer reactStickerMu.Unlock()
	_, _ = reactStickerDB.Exec(`DELETE FROM react_stickers`)
}

// SaveReactSticker replaces the set with a single sticker (compatibility).
func SaveReactSticker(descriptor []byte) { SaveReactStickers([][]byte{descriptor}) }

// LoadReactSticker returns the first stored descriptor (compatibility).
func LoadReactSticker() ([]byte, bool) {
	all := LoadReactStickers()
	if len(all) == 0 {
		return nil, false
	}
	return all[0], true
}
