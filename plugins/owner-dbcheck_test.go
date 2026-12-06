package plugins

// .dbcheck report tests: a temp tree with real SQLite files, one of them
// corrupted, so the summary lines are exercised instead of assumed.

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makeTestDB(t *testing.T, path string, rows int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS sample (id INTEGER PRIMARY KEY, name TEXT)`); err != nil {
		t.Fatalf("create: %v", err)
	}
	for i := 0; i < rows; i++ {
		if _, err := db.Exec(`INSERT INTO sample (name) VALUES ('x')`); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}
}

func TestDBCheckReportsDatabases(t *testing.T) {
	root := t.TempDir()
	makeTestDB(t, filepath.Join(root, "session", "session.db"), 3)
	makeTestDB(t, filepath.Join(root, "media", "descriptors.db"), 5)

	report := buildDbCheckReport(root, time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC))

	for _, want := range []string{
		"DBCheck",
		"session/session.db",
		"media/descriptors.db",
		"2 file",
		"Integritas: ok (2 file)",
		"Runtime",
		"Go ",
	} {
		if !strings.Contains(report, want) {
			t.Fatalf("report missing %q:\n%s", want, report)
		}
	}
	// Rows are summed across both databases: 3 + 5.
	if !strings.Contains(report, "8 baris") {
		t.Fatalf("row total wrong:\n%s", report)
	}
	if !strings.Contains(report, "journal") && !strings.Contains(report, "wal") && !strings.Contains(report, "delete") {
		t.Fatalf("journal mode missing:\n%s", report)
	}
}

func TestDBCheckHandlesEmptyTree(t *testing.T) {
	report := buildDbCheckReport(filepath.Join(t.TempDir(), "missing"), time.Now())
	if !strings.Contains(report, "Belum ada file database") {
		t.Fatalf("empty tree should be explained, got:\n%s", report)
	}
	if !strings.Contains(report, "Runtime") {
		t.Fatalf("runtime section must still render:\n%s", report)
	}
}

func TestDBCheckFlagsCorruptFile(t *testing.T) {
	root := t.TempDir()
	makeTestDB(t, filepath.Join(root, "ok", "ok.db"), 1)
	// A file that starts like SQLite but has no valid pages.
	broken := filepath.Join(root, "broken", "broken.db")
	if err := os.MkdirAll(filepath.Dir(broken), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(broken, []byte("SQLite format 3\x00garbage"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}

	report := buildDbCheckReport(root, time.Now())
	if !strings.Contains(report, "broken/broken.db") {
		t.Fatalf("corrupt file must be listed:\n%s", report)
	}
	if !strings.Contains(report, "⚠️") {
		t.Fatalf("corrupt file must be flagged:\n%s", report)
	}
}

func TestQuoteIdentifierEscapesQuotes(t *testing.T) {
	if got := quoteIdentifier(`weird"name`); got != `"weird""name"` {
		t.Fatalf("got %s", got)
	}
}

func TestHumanBytesAndCount(t *testing.T) {
	if got := humanBytes(900); got != "900 B" {
		t.Fatalf("bytes: %s", got)
	}
	if got := humanBytes(1536); got != "1.5 KB" {
		t.Fatalf("kilobytes: %s", got)
	}
	if got := humanCount(12345); got != "12.345" {
		t.Fatalf("count: %s", got)
	}
	if got := humanCount(999); got != "999" {
		t.Fatalf("count small: %s", got)
	}
}
