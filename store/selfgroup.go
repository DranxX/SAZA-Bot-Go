package store

// Per-group self mode: groups recorded here only accept commands from the
// owner (or the bot itself). Rows key on the full group JID string; other
// groups stay unaffected.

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
	selfGroupMu sync.Mutex
	selfGroupDB *sql.DB
)

// InitSelfGroup opens (or creates) the per-group self-mode database.
func InitSelfGroup(path string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fmt.Println("[SELFGROUP] mkdir failed:", err)
		return
	}
	db, err := sql.Open("sqlite", path+"?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000")
	if err != nil {
		fmt.Println("[SELFGROUP] open failed:", err)
		return
	}
	selfGroupDB = db
	_, _ = selfGroupDB.Exec(`
		CREATE TABLE IF NOT EXISTS self_groups (
			chat TEXT PRIMARY KEY,
			enabled_at INTEGER NOT NULL
		);
	`)
}

// SetSelfGroup records or clears self mode for one group chat (full JID).
func SetSelfGroup(chat string, on bool) {
	if selfGroupDB == nil || chat == "" {
		return
	}
	selfGroupMu.Lock()
	defer selfGroupMu.Unlock()
	if on {
		_, _ = selfGroupDB.Exec(
			`INSERT INTO self_groups (chat, enabled_at) VALUES (?, ?)
			 ON CONFLICT(chat) DO UPDATE SET enabled_at=excluded.enabled_at`,
			chat, time.Now().Unix(),
		)
		return
	}
	_, _ = selfGroupDB.Exec(`DELETE FROM self_groups WHERE chat = ?`, chat)
}

// IsSelfGroup reports whether the given chat (full JID) is in self mode.
func IsSelfGroup(chat string) bool {
	if selfGroupDB == nil || chat == "" {
		return false
	}
	selfGroupMu.Lock()
	defer selfGroupMu.Unlock()
	var enabledAt int64
	err := selfGroupDB.QueryRow(`SELECT enabled_at FROM self_groups WHERE chat = ?`, chat).Scan(&enabledAt)
	return err == nil
}

// SelfGroupChats returns every group currently in self mode.
func SelfGroupChats() []string {
	if selfGroupDB == nil {
		return nil
	}
	selfGroupMu.Lock()
	defer selfGroupMu.Unlock()
	rows, err := selfGroupDB.Query(`SELECT chat FROM self_groups`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var chat string
		if err := rows.Scan(&chat); err == nil {
			out = append(out, chat)
		}
	}
	return out
}
