package store

// Media descriptors of received messages, kept across restarts: quoted
// view-once media arrives from the server with its URL stripped, so .rvo needs
// the descriptor captured at arrival (same role as baileys' msgstore). Only the
// serialized Message proto is stored — never the media bytes themselves.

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
	mediaDescriptorMu sync.Mutex
	mediaDescriptorDB *sql.DB
)

// InitMediaDescriptor opens (or creates) the media-descriptor database.
func InitMediaDescriptor(path string) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fmt.Println("[MEDIADESCRIPTOR] mkdir failed:", err)
		return
	}
	db, err := sql.Open("sqlite", path+"?_journal_mode=WAL&_synchronous=NORMAL&_busy_timeout=5000")
	if err != nil {
		fmt.Println("[MEDIADESCRIPTOR] open failed:", err)
		return
	}
	mediaDescriptorDB = db
	_, _ = mediaDescriptorDB.Exec(`
		CREATE TABLE IF NOT EXISTS media_descriptor (
			message_id TEXT PRIMARY KEY,
			descriptor BLOB NOT NULL,
			expires_at INTEGER NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_media_descriptor_expires ON media_descriptor(expires_at);
		CREATE TABLE IF NOT EXISTS associated_message (
			parent_id TEXT NOT NULL,
			child_id TEXT NOT NULL,
			message_index INTEGER NOT NULL DEFAULT -1,
			descriptor BLOB NOT NULL,
			expires_at INTEGER NOT NULL,
			PRIMARY KEY (parent_id, child_id)
		);
		CREATE INDEX IF NOT EXISTS idx_associated_expires ON associated_message(expires_at);
	`)
}

// SaveMediaDescriptor stores a descriptor for the given message ID and prunes
// expired rows so the table stays bounded.
func SaveMediaDescriptor(messageID string, descriptor []byte, ttl time.Duration) {
	if mediaDescriptorDB == nil || messageID == "" || len(descriptor) == 0 {
		return
	}
	now := time.Now()
	mediaDescriptorMu.Lock()
	defer mediaDescriptorMu.Unlock()
	_, _ = mediaDescriptorDB.Exec(`DELETE FROM media_descriptor WHERE expires_at < ?`, now.Unix())
	_, _ = mediaDescriptorDB.Exec(
		`INSERT INTO media_descriptor (message_id, descriptor, expires_at) VALUES (?, ?, ?)
		 ON CONFLICT(message_id) DO UPDATE SET descriptor=excluded.descriptor, expires_at=excluded.expires_at`,
		messageID, descriptor, now.Add(ttl).Unix(),
	)
}

// LoadMediaDescriptor returns the stored descriptor when it has not expired.
func LoadMediaDescriptor(messageID string) ([]byte, bool) {
	if mediaDescriptorDB == nil || messageID == "" {
		return nil, false
	}
	mediaDescriptorMu.Lock()
	defer mediaDescriptorMu.Unlock()
	var descriptor []byte
	err := mediaDescriptorDB.QueryRow(
		`SELECT descriptor FROM media_descriptor WHERE message_id = ? AND expires_at >= ?`,
		messageID, time.Now().Unix(),
	).Scan(&descriptor)
	if err != nil || len(descriptor) == 0 {
		return nil, false
	}
	return descriptor, true
}

// AssociatedRow is one persisted child message linked to its parent.
type AssociatedRow struct {
	ParentID     string
	ChildID      string
	MessageIndex int32
	Descriptor   []byte
}

// SaveAssociated stores a child message under the parent named by its message
// association, so live photos, HD copies and albums survive a restart.
func SaveAssociated(parentID, childID string, messageIndex int32, descriptor []byte, ttl time.Duration) {
	if mediaDescriptorDB == nil || parentID == "" || childID == "" || len(descriptor) == 0 {
		return
	}
	now := time.Now()
	mediaDescriptorMu.Lock()
	defer mediaDescriptorMu.Unlock()
	_, _ = mediaDescriptorDB.Exec(`DELETE FROM associated_message WHERE expires_at < ?`, now.Unix())
	_, _ = mediaDescriptorDB.Exec(
		`INSERT INTO associated_message (parent_id, child_id, message_index, descriptor, expires_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(parent_id, child_id) DO UPDATE SET
		   message_index=excluded.message_index, descriptor=excluded.descriptor, expires_at=excluded.expires_at`,
		parentID, childID, messageIndex, descriptor, now.Add(ttl).Unix(),
	)
}

// LoadAssociated returns every unexpired child stored for a parent, ordered by
// message index when the sender provided one.
func LoadAssociated(parentID string) []AssociatedRow {
	if mediaDescriptorDB == nil || parentID == "" {
		return nil
	}
	mediaDescriptorMu.Lock()
	defer mediaDescriptorMu.Unlock()
	rows, err := mediaDescriptorDB.Query(
		`SELECT parent_id, child_id, message_index, descriptor FROM associated_message
		 WHERE parent_id = ? AND expires_at >= ?
		 ORDER BY message_index >= 0 DESC, message_index ASC, child_id ASC`,
		parentID, time.Now().Unix(),
	)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []AssociatedRow
	for rows.Next() {
		var row AssociatedRow
		if err := rows.Scan(&row.ParentID, &row.ChildID, &row.MessageIndex, &row.Descriptor); err != nil {
			continue
		}
		out = append(out, row)
	}
	return out
}

// RecentDescriptors returns up to limit unexpired message descriptors, newest
// first. Startup backfill uses it to rebuild the in-memory association index
// from messages that arrived before the process started.
func RecentDescriptors(limit int) []AssociatedRow {
	if mediaDescriptorDB == nil || limit <= 0 {
		return nil
	}
	mediaDescriptorMu.Lock()
	defer mediaDescriptorMu.Unlock()
	rows, err := mediaDescriptorDB.Query(
		`SELECT message_id, descriptor FROM media_descriptor
		 WHERE expires_at >= ? ORDER BY expires_at DESC LIMIT ?`,
		time.Now().Unix(), limit,
	)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []AssociatedRow
	for rows.Next() {
		var row AssociatedRow
		if err := rows.Scan(&row.ChildID, &row.Descriptor); err != nil {
			continue
		}
		out = append(out, row)
	}
	return out
}
