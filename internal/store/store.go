// Package store owns the on-disk event database.
package store

import (
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	_ "modernc.org/sqlite"
)

// Event is one shell command invocation.
type Event struct {
	ID         int64
	TS         int64 // unix seconds
	Cmd        string
	CWD        string
	Exit       int // -1 when unknown
	DurationMS int64
	Host       string
	Source     string
	Redacted   bool
}

// Time returns the event time in local time.
func (e Event) Time() time.Time { return time.Unix(e.TS, 0).In(time.Local) }

// DB wraps the sqlite handle.
type DB struct {
	sql  *sql.DB
	Path string
}

// DataDir returns the platform-appropriate directory for hist data.
func DataDir() string {
	if v := os.Getenv("HIST_DATA_DIR"); v != "" {
		return v
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home(), "Library", "Application Support", "hist")
	default:
		if x := os.Getenv("XDG_DATA_HOME"); x != "" {
			return filepath.Join(x, "hist")
		}
		return filepath.Join(home(), ".local", "share", "hist")
	}
}

func home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return "/"
	}
	return h
}

// Open opens (and creates) the database at path. Pass ":memory:" for tests.
func Open(path string) (*DB, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
	}
	dsn := path
	if path != ":memory:" {
		dsn = "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
	}
	h, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	h.SetMaxOpenConns(1)
	if _, err := h.Exec(schema); err != nil {
		h.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if path != ":memory:" {
		_ = os.Chmod(path, 0o600)
	}
	return &DB{sql: h, Path: path}, nil
}

const schema = `
CREATE TABLE IF NOT EXISTS events (
  id          INTEGER PRIMARY KEY,
  ts          INTEGER NOT NULL,
  cmd         TEXT    NOT NULL,
  cwd         TEXT    NOT NULL DEFAULT '',
  exit        INTEGER NOT NULL DEFAULT -1,
  duration_ms INTEGER NOT NULL DEFAULT -1,
  host        TEXT    NOT NULL DEFAULT '',
  source      TEXT    NOT NULL DEFAULT '',
  redacted    INTEGER NOT NULL DEFAULT 0,
  dedupe      TEXT    NOT NULL UNIQUE
);
CREATE INDEX IF NOT EXISTS idx_events_ts ON events(ts);
CREATE INDEX IF NOT EXISTS idx_events_cmd ON events(cmd);

CREATE TABLE IF NOT EXISTS labels (
  id         INTEGER PRIMARY KEY,
  name       TEXT    NOT NULL,
  signature  TEXT    NOT NULL UNIQUE,
  template   TEXT    NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_labels_name ON labels(name);
`

// Label is a user-curated name for a command family.
type Label struct {
	ID        int64
	Name      string
	Signature string
	Template  string
	CreatedAt int64
}

// Labels returns every label, newest first.
func (d *DB) Labels() ([]Label, error) {
	rows, err := d.sql.Query(`SELECT id, name, signature, template, created_at
		FROM labels ORDER BY created_at DESC, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Label
	for rows.Next() {
		var l Label
		if err := rows.Scan(&l.ID, &l.Name, &l.Signature, &l.Template, &l.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// SaveLabel inserts a label for a family, or updates the existing one in place.
func (d *DB) SaveLabel(l Label) error {
	now := time.Now().Unix()
	if l.CreatedAt > 0 {
		now = l.CreatedAt
	}
	_, err := d.sql.Exec(`INSERT INTO labels (name, signature, template, created_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(signature) DO UPDATE SET name = excluded.name, template = excluded.template`,
		l.Name, l.Signature, l.Template, now)
	return err
}

// DeleteLabel removes the label attached to a family.
func (d *DB) DeleteLabel(signature string) error {
	_, err := d.sql.Exec(`DELETE FROM labels WHERE signature = ?`, signature)
	return err
}

// Insert adds events idempotently and returns how many were new.
func (d *DB) Insert(events []Event) (int, error) {
	if len(events) == 0 {
		return 0, nil
	}
	tx, err := d.sql.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`INSERT OR IGNORE INTO events
		(ts, cmd, cwd, exit, duration_ms, host, source, redacted, dedupe)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	n := 0
	for _, e := range events {
		key := dedupeKey(e)
		res, err := stmt.Exec(e.TS, e.Cmd, e.CWD, e.Exit, e.DurationMS, e.Host, e.Source, boolInt(e.Redacted), key)
		if err != nil {
			return n, err
		}
		if r, _ := res.RowsAffected(); r > 0 {
			n++
		}
	}
	return n, tx.Commit()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func dedupeKey(e Event) string {
	h := sha1.Sum([]byte(fmt.Sprintf("%s|%d|%s|%s|%s", e.Source, e.TS, e.Cmd, e.CWD, e.Host)))
	return hex.EncodeToString(h[:])
}

// Load returns every event ordered by time.
func (d *DB) Load() ([]Event, error) {
	rows, err := d.sql.Query(`SELECT id, ts, cmd, cwd, exit, duration_ms, host, source, redacted
		FROM events ORDER BY ts, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var red int
		if err := rows.Scan(&e.ID, &e.TS, &e.Cmd, &e.CWD, &e.Exit, &e.DurationMS, &e.Host, &e.Source, &red); err != nil {
			return nil, err
		}
		e.Redacted = red == 1
		out = append(out, e)
	}
	return out, rows.Err()
}

// Count returns the number of stored events.
func (d *DB) Count() (int, error) {
	var n int
	err := d.sql.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&n)
	return n, err
}

// Sources returns event counts per import source.
func (d *DB) Sources() (map[string]int, error) {
	rows, err := d.sql.Query(`SELECT source, COUNT(*) FROM events GROUP BY source ORDER BY 2 DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			return nil, err
		}
		out[s] = n
	}
	return out, rows.Err()
}

func (d *DB) Close() error { return d.sql.Close() }
