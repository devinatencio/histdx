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
	Agent      bool // recorded by an AI coding agent, not the user
	Approx     bool // timestamp estimated (no timestamp in the source history)
	// ApproxOcc is the 1-based occurrence of this command among estimated
	// commands in the same source file. It gives flat imports a stable identity
	// even when the estimated timestamp shifts with the file's mtime.
	ApproxOcc int
}

// Time returns the event time in local time.
func (e Event) Time() time.Time { return time.Unix(e.TS, 0).In(time.Local) }

// DB wraps the sqlite handle.
type DB struct {
	sql  *sql.DB
	Path string
}

// DefaultDataDir returns the platform directory, ignoring HISTDX_DATA_DIR.
func DefaultDataDir() string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home(), "Library", "Application Support", "histdx")
	default:
		if x := os.Getenv("XDG_DATA_HOME"); x != "" {
			return filepath.Join(x, "histdx")
		}
		return filepath.Join(home(), ".local", "share", "histdx")
	}
}

// DataDir returns the directory histdx uses, honouring HISTDX_DATA_DIR. The
// pre-rename HIST_DATA_DIR is still accepted so existing scripts keep working.
func DataDir() string {
	if v := os.Getenv("HISTDX_DATA_DIR"); v != "" {
		return v
	}
	if v := os.Getenv("HIST_DATA_DIR"); v != "" {
		return v
	}
	return DefaultDataDir()
}

// legacyDataDir is where hist (pre-rename) stored its database.
func legacyDataDir() string {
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

// MigrateLegacy moves a pre-rename hist data directory into histdx's location.
// It is a no-op when a data directory override is set or there is nothing to
// migrate. The returned path is the directory that was migrated into, for
// callers that want to mention it; errors are reported so startup can decide
// whether to continue.
func MigrateLegacy() (string, error) {
	if os.Getenv("HISTDX_DATA_DIR") != "" || os.Getenv("HIST_DATA_DIR") != "" {
		return "", nil
	}
	old, cur := legacyDataDir(), DefaultDataDir()
	if old == cur {
		return "", nil
	}
	if _, err := os.Stat(old); err != nil {
		return "", nil
	}

	if _, err := os.Stat(cur); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(cur), 0o700); err != nil {
			return "", err
		}
		if err := os.Rename(old, cur); err != nil {
			return "", err
		}
	} else {
		if err := os.MkdirAll(cur, 0o700); err != nil {
			return "", err
		}
		for _, suffix := range []string{"", "-wal", "-shm"} {
			from := filepath.Join(old, "hist.db"+suffix)
			to := filepath.Join(cur, "histdx.db"+suffix)
			if !fileExists(from) || fileExists(to) {
				continue
			}
			if err := os.Rename(from, to); err != nil {
				return "", err
			}
		}
		// The spool is append-only, so merging it is safe.
		if b, err := os.ReadFile(filepath.Join(old, "capture.log")); err == nil && len(b) > 0 {
			f, err := os.OpenFile(filepath.Join(cur, "capture.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			if err != nil {
				return "", err
			}
			if _, err := f.Write(b); err != nil {
				f.Close()
				return "", err
			}
			if err := f.Close(); err != nil {
				return "", err
			}
			_ = os.Remove(filepath.Join(old, "capture.log"))
		}
		_ = os.Remove(old) // only succeeds when the directory is empty
	}

	// Inside the directory the database is still named hist.db.
	for _, suffix := range []string{"", "-wal", "-shm"} {
		from := filepath.Join(cur, "hist.db"+suffix)
		to := filepath.Join(cur, "histdx.db"+suffix)
		if !fileExists(from) || fileExists(to) {
			continue
		}
		if err := os.Rename(from, to); err != nil {
			return "", err
		}
	}
	return cur, nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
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
	if err := ensureColumn(h, "events", "agent", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		h.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if err := ensureColumn(h, "events", "approx", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		h.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if err := ensureColumn(h, "events", "approx_occ", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		h.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if path != ":memory:" {
		_ = os.Chmod(path, 0o600)
	}
	return &DB{sql: h, Path: path}, nil
}

const schema = `CREATE TABLE IF NOT EXISTS events (
  id          INTEGER PRIMARY KEY,
  ts          INTEGER NOT NULL,
  cmd         TEXT    NOT NULL,
  cwd         TEXT    NOT NULL DEFAULT '',
  exit        INTEGER NOT NULL DEFAULT -1,
  duration_ms INTEGER NOT NULL DEFAULT -1,
  host        TEXT    NOT NULL DEFAULT '',
  source      TEXT    NOT NULL DEFAULT '',
  redacted    INTEGER NOT NULL DEFAULT 0,
  agent       INTEGER NOT NULL DEFAULT 0,
  approx      INTEGER NOT NULL DEFAULT 0,
  approx_occ  INTEGER NOT NULL DEFAULT 0,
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

CREATE TABLE IF NOT EXISTS guides (
  id         INTEGER PRIMARY KEY,
  name       TEXT    NOT NULL,
  note       TEXT    NOT NULL DEFAULT '',
  source     TEXT    NOT NULL DEFAULT '',
  start_ts   INTEGER NOT NULL DEFAULT 0,
  end_ts     INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_guides_name ON guides(name COLLATE NOCASE);

CREATE TABLE IF NOT EXISTS guide_steps (
  id       INTEGER PRIMARY KEY,
  guide_id INTEGER NOT NULL REFERENCES guides(id) ON DELETE CASCADE,
  pos      INTEGER NOT NULL,
  cmd      TEXT    NOT NULL,
  cwd      TEXT    NOT NULL DEFAULT '',
  exit     INTEGER NOT NULL DEFAULT -1,
  ts       INTEGER NOT NULL DEFAULT 0,
  note     TEXT    NOT NULL DEFAULT '',
  optional INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_guide_steps ON guide_steps(guide_id, pos);

CREATE TABLE IF NOT EXISTS guide_drafts (
  id         INTEGER PRIMARY KEY CHECK (id = 1),
  name       TEXT    NOT NULL,
  note       TEXT    NOT NULL DEFAULT '',
  start_ts   INTEGER NOT NULL,
  end_ts     INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS guide_draft_steps (
  draft_id INTEGER NOT NULL DEFAULT 1 REFERENCES guide_drafts(id) ON DELETE CASCADE,
  pos      INTEGER NOT NULL,
  cmd      TEXT    NOT NULL,
  cwd      TEXT    NOT NULL DEFAULT '',
  exit     INTEGER NOT NULL DEFAULT -1,
  ts       INTEGER NOT NULL DEFAULT 0,
  note     TEXT    NOT NULL DEFAULT '',
  optional INTEGER NOT NULL DEFAULT 0,
  included INTEGER NOT NULL DEFAULT 1,
  PRIMARY KEY (draft_id, pos)
);

CREATE TABLE IF NOT EXISTS meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
`

// ensureColumn adds a column to an existing table. New databases already have
// it from schema; this upgrades databases created by older versions.
func ensureColumn(db *sql.DB, table, column, decl string) error {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + decl)
	return err
}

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

// Meta reads a small key/value setting, returning "" when absent.
func (d *DB) Meta(key string) (string, error) {
	var v string
	err := d.sql.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

// SetMeta writes a key/value setting.
func (d *DB) SetMeta(key, value string) error {
	_, err := d.sql.Exec(`INSERT INTO meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

// IngestHook stores events from the shell capture hook. Flat-file copies of the
// same command within two seconds are removed first: the hook's copy is the one
// with exit code, duration and working directory.
func (d *DB) IngestHook(events []Event) (int, error) {
	if len(events) == 0 {
		return 0, nil
	}
	tx, err := d.sql.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	del, err := tx.Prepare(`DELETE FROM events
		WHERE source IN ('zsh','bash','fish','mcfly') AND cmd = ? AND ts BETWEEN ? AND ?`)
	if err != nil {
		return 0, err
	}
	defer del.Close()

	ins, err := tx.Prepare(`INSERT OR IGNORE INTO events
		(ts, cmd, cwd, exit, duration_ms, host, source, redacted, dedupe)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer ins.Close()

	n := 0
	for _, e := range events {
		// If Atuin already recorded this command, it is canonical; do not add a
		// second copy from the hook during the transition.
		var one int
		err := tx.QueryRow(`SELECT 1 FROM events
			WHERE source = 'atuin' AND cmd = ? AND ts BETWEEN ? AND ? LIMIT 1`,
			e.Cmd, e.TS-2, e.TS+2).Scan(&one)
		if err == nil {
			continue
		}
		if err != sql.ErrNoRows {
			return n, err
		}
		if _, err := del.Exec(e.Cmd, e.TS-2, e.TS+2); err != nil {
			return n, err
		}
		res, err := ins.Exec(e.TS, e.Cmd, e.CWD, e.Exit, e.DurationMS, e.Host, e.Source, boolInt(e.Redacted), dedupeKey(e))
		if err != nil {
			return n, err
		}
		if r, _ := res.RowsAffected(); r > 0 {
			n++
		}
	}
	return n, tx.Commit()
}

// Checkpoint flushes the write-ahead log into the main database file.
func (d *DB) Checkpoint() error {
	_, err := d.sql.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

// SourceTimesInRange returns command timestamps for one source in a time range.
func (d *DB) SourceTimesInRange(source string, minTS, maxTS int64) (map[string][]int64, error) {
	rows, err := d.sql.Query(`SELECT cmd, ts FROM events
		WHERE source = ? AND ts BETWEEN ? AND ?`, source, minTS, maxTS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]int64{}
	for rows.Next() {
		var cmd string
		var ts int64
		if err := rows.Scan(&cmd, &ts); err != nil {
			return nil, err
		}
		out[cmd] = append(out[cmd], ts)
	}
	return out, rows.Err()
}

const flatDupWhere = `source IN ('zsh','bash','fish','mcfly')
	AND EXISTS (SELECT 1 FROM events r
		WHERE r.source IN ('hook','atuin')
		AND r.cmd = events.cmd
		AND r.ts BETWEEN events.ts - 2 AND events.ts + 2)`

const hookDupWhere = `source = 'hook'
	AND EXISTS (SELECT 1 FROM events a
		WHERE a.source = 'atuin'
		AND a.cmd = events.cmd
		AND a.ts BETWEEN events.ts - 2 AND events.ts + 2)`

// CountHookDuplicates counts hook events duplicated by an Atuin copy.
func (d *DB) CountHookDuplicates() (int, error) {
	var n int
	err := d.sql.QueryRow(`SELECT COUNT(*) FROM events WHERE ` + hookDupWhere).Scan(&n)
	return n, err
}

// DeleteHookDuplicates removes hook events that Atuin already recorded.
func (d *DB) DeleteHookDuplicates() (int, error) {
	res, err := d.sql.Exec(`DELETE FROM events WHERE ` + hookDupWhere)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// CountFlatDuplicates counts flat-file events that have a richer copy within
// two seconds (the hook or Atuin recorded the same command).
func (d *DB) CountFlatDuplicates() (int, error) {
	var n int
	err := d.sql.QueryRow(`SELECT COUNT(*) FROM events WHERE ` + flatDupWhere).Scan(&n)
	return n, err
}

// DeleteFlatDuplicates removes those flat copies, keeping the richer event.
func (d *DB) DeleteFlatDuplicates() (int, error) {
	res, err := d.sql.Exec(`DELETE FROM events WHERE ` + flatDupWhere)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// SourceCount returns how many events came from a source.
func (d *DB) SourceCount(source string) (int, error) {
	var n int
	err := d.sql.QueryRow(`SELECT COUNT(*) FROM events WHERE source = ?`, source).Scan(&n)
	return n, err
}

// LatestTS returns the timestamp of the newest event, or 0.
func (d *DB) LatestTS() (int64, error) {
	var ts sql.NullInt64
	err := d.sql.QueryRow(`SELECT MAX(ts) FROM events`).Scan(&ts)
	return ts.Int64, err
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
		(ts, cmd, cwd, exit, duration_ms, host, source, redacted, agent, approx, approx_occ, dedupe)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	n := 0
	for _, e := range events {
		key := dedupeKey(e)
		res, err := stmt.Exec(e.TS, e.Cmd, e.CWD, e.Exit, e.DurationMS, e.Host, e.Source, boolInt(e.Redacted), boolInt(e.Agent), boolInt(e.Approx), e.ApproxOcc, key)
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
	if e.Approx && e.ApproxOcc > 0 {
		h := sha1.Sum([]byte(fmt.Sprintf("approx|%s|%d|%s|%s|%s", e.Source, e.ApproxOcc, e.Cmd, e.CWD, e.Host)))
		return hex.EncodeToString(h[:])
	}
	h := sha1.Sum([]byte(fmt.Sprintf("%s|%d|%s|%s|%s", e.Source, e.TS, e.Cmd, e.CWD, e.Host)))
	return hex.EncodeToString(h[:])
}

// Load returns every event ordered by time.
func (d *DB) Load() ([]Event, error) { return d.load(true) }

// LoadUser returns the user's own events, excluding commands recorded by AI
// coding agents. Agent commands stay in the database so they can be shown on
// demand, but they are not part of the user's timeline.
func (d *DB) LoadUser() ([]Event, error) { return d.load(false) }

func (d *DB) load(includeAgents bool) ([]Event, error) {
	q := `SELECT id, ts, cmd, cwd, exit, duration_ms, host, source, redacted, agent, approx, approx_occ
		FROM events`
	if !includeAgents {
		q += ` WHERE agent = 0`
	}
	q += ` ORDER BY ts, id`
	rows, err := d.sql.Query(q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var red, agent, approx int
		if err := rows.Scan(&e.ID, &e.TS, &e.Cmd, &e.CWD, &e.Exit, &e.DurationMS, &e.Host, &e.Source, &red, &agent, &approx, &e.ApproxOcc); err != nil {
			return nil, err
		}
		e.Redacted = red == 1
		e.Agent = agent == 1
		e.Approx = approx == 1
		out = append(out, e)
	}
	return out, rows.Err()
}

// ApproxCount returns how many events have estimated timestamps.
func (d *DB) ApproxCount() (int, error) {
	var n int
	err := d.sql.QueryRow(`SELECT COUNT(*) FROM events WHERE approx = 1`).Scan(&n)
	return n, err
}

// AgentCount returns how many stored events were recorded by AI agents.
func (d *DB) AgentCount() (int, error) {
	var n int
	err := d.sql.QueryRow(`SELECT COUNT(*) FROM events WHERE agent = 1`).Scan(&n)
	return n, err
}

// DeleteApprox removes every event whose timestamp was estimated. It is used
// by `histdx import --reset-approx` to rebuild a flat import with stable
// identities after older versions duplicated shifting estimates.
func (d *DB) DeleteApprox() (int, error) {
	res, err := d.sql.Exec(`DELETE FROM events WHERE approx = 1`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// DeleteSource removes every event from one source and returns the count.
// Atuin is reimported after a schema upgrade to mark agent commands.
func (d *DB) DeleteSource(source string) (int, error) {
	res, err := d.sql.Exec(`DELETE FROM events WHERE source = ?`, source)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return int(n), nil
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
