package plugins

// .dbcheck — owner-only health report for the databases this bot keeps.
//
// Everything is discovered from disk (db/**/*.db), so the report stays correct
// when a feature adds or drops a store, and the queries are fixed PRAGMA/SELECT
// statements: no table name from the outside ever reaches the SQL text without
// being quoted as an identifier.

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// dbCheckMaxFiles caps how many databases the report lists, largest first.
const dbCheckMaxFiles = 12

type dbFileReport struct {
	Path      string
	Size      int64
	Tables    int
	Rows      int64
	Journal   string
	Integrity string
	Err       string
}

func init() {
	Register(&Plugin{
		Command:     []string{"dbcheck"},
		Aliases:     []string{"dbstatus", "dbsize"},
		Description: "Owner: status database (ukuran, tabel, baris, integritas)",
		Usage:       "{p}dbcheck",
		Category:    "owner",
		Parallel:    true,
		Handler:     dbCheckHandler,
	})
}

func dbCheckHandler(_ context.Context, c *Ctx) error {
	if !c.IsOwner {
		return c.Reply("Command ini khusus owner.")
	}
	return c.Reply(buildDbCheckReport("db", time.Now()))
}

// buildDbCheckReport walks root for SQLite files and renders the report. Missing
// directories are not an error: a fresh bot has no stores yet.
func buildDbCheckReport(root string, now time.Time) string {
	reports := inspectDatabases(root)
	var totalSize int64
	var totalRows int64
	var broken []string
	var unreadable []string

	for _, r := range reports {
		totalSize += r.Size
		totalRows += r.Rows
		switch {
		case r.Err != "":
			unreadable = append(unreadable, r.Path)
		case r.Integrity != "ok":
			broken = append(broken, r.Path)
		}
	}

	var b strings.Builder
	b.WriteString("📦 *DBCheck*\n\n")
	if len(reports) == 0 {
		b.WriteString("Belum ada file database di `db/` — normal untuk bot yang baru jalan.\n")
	} else {
		b.WriteString("🗄️ *Database*\n")
		shown := reports
		if len(shown) > dbCheckMaxFiles {
			shown = shown[:dbCheckMaxFiles]
		}
		for _, r := range shown {
			if r.Err != "" {
				fmt.Fprintf(&b, "• `%s` — %s · %s\n", r.Path, humanBytes(r.Size), r.Err)
				continue
			}
			fmt.Fprintf(&b, "• `%s` — %s · %d tabel · %s baris · %s\n",
				r.Path, humanBytes(r.Size), r.Tables, humanCount(r.Rows), r.Journal)
		}
		if len(reports) > len(shown) {
			fmt.Fprintf(&b, "…dan %d file lain\n", len(reports)-len(shown))
		}
		fmt.Fprintf(&b, "\nTotal: %d file · %s · %s baris\n", len(reports), humanBytes(totalSize), humanCount(totalRows))
		fmt.Fprintf(&b, "Integritas: %s\n", integrityLine(len(reports), broken, unreadable))
	}

	b.WriteString("\n🖥️ *Runtime*\n")
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	fmt.Fprintf(&b, "• Go %s · goroutine %d\n", strings.TrimPrefix(runtime.Version(), "go"), runtime.NumGoroutine())
	fmt.Fprintf(&b, "• heap: %s · total alokasi: %s\n", humanBytes(int64(mem.HeapAlloc)), humanBytes(int64(mem.TotalAlloc)))
	fmt.Fprintf(&b, "• waktu server: %s WIB\n", now.UTC().Add(7*time.Hour).Format("2006-01-02 15:04:05"))
	return b.String()
}

// integrityLine summarises the per-file PRAGMA quick_check results.
func integrityLine(total int, broken, unreadable []string) string {
	switch {
	case len(broken) == 0 && len(unreadable) == 0:
		return fmt.Sprintf("ok (%d file)", total)
	case len(broken) > 0:
		return fmt.Sprintf("⚠️ %d file rusak: %s", len(broken), strings.Join(broken, ", "))
	default:
		return fmt.Sprintf("⚠️ %d file tak terbaca: %s", len(unreadable), strings.Join(unreadable, ", "))
	}
}

// inspectDatabases finds every .db under root and reads its stats. The biggest
// files come first so a truncated list still shows what matters.
func inspectDatabases(root string) []dbFileReport {
	var paths []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() || !strings.HasSuffix(strings.ToLower(d.Name()), ".db") {
			return nil
		}
		paths = append(paths, path)
		return nil
	})

	reports := make([]dbFileReport, 0, len(paths))
	for _, path := range paths {
		report := inspectDatabase(path)
		report.Path = filepath.ToSlash(path)
		reports = append(reports, report)
	}
	sort.Slice(reports, func(i, j int) bool {
		if reports[i].Size != reports[j].Size {
			return reports[i].Size > reports[j].Size
		}
		return reports[i].Path < reports[j].Path
	})
	return reports
}

// inspectDatabase opens one file read-only and collects size, tables, rows,
// journal mode and a quick integrity check.
func inspectDatabase(path string) dbFileReport {
	var r dbFileReport
	if info, err := os.Stat(path); err == nil {
		r.Size = info.Size()
	}
	dsn := "file:" + path + "?mode=ro&_busy_timeout=2000"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		r.Err = "gagal dibuka"
		return r
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var journal string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journal); err == nil {
		r.Journal = strings.ToLower(journal)
	} else {
		r.Err = "gagal dibuka (terkunci?)"
		return r
	}

	var check string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&check); err == nil {
		r.Integrity = strings.ToLower(strings.TrimSpace(check))
	} else {
		r.Integrity = "tidak diketahui"
	}

	tables, err := tableNames(ctx, db)
	if err != nil {
		r.Err = "gagal baca tabel"
		return r
	}
	r.Tables = len(tables)
	for _, name := range tables {
		var count int64
		query := fmt.Sprintf("SELECT COUNT(*) FROM %s", quoteIdentifier(name))
		if err := db.QueryRowContext(ctx, query).Scan(&count); err == nil {
			r.Rows += count
		}
	}
	return r
}

// tableNames lists user tables, skipping SQLite's internal bookkeeping.
func tableNames(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		if strings.HasPrefix(name, "sqlite_") {
			continue
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// quoteIdentifier wraps a table name in double quotes, doubling any quote it
// already contains, so a stored name can never break out of the statement.
func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func humanCount(n int64) string {
	if n < 1000 {
		return fmt.Sprintf("%d", n)
	}
	// Thousands separator with a dot, matching the Indonesian convention.
	s := fmt.Sprintf("%d", n)
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	return strings.Join(parts, ".")
}
