// Package sources finds and parses shell history from the machine.
package sources

import (
	"bufio"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"hist/internal/redact"
	"hist/internal/store"

	_ "modernc.org/sqlite"
)

// Result reports what one source contributed.
type Result struct {
	Name  string
	Path  string
	Read  int
	Kept  int
	Err   error
	Notes string
}

var minTS = time.Date(2000, 1, 1, 0, 0, 0, 0, time.Local).Unix()

func validTS(ts int64) bool {
	return ts >= minTS && ts <= time.Now().Add(24*time.Hour).Unix()
}

// FingerprintKey stores the last state of the flat history sources.
const FingerprintKey = "flat_fingerprint"

// Fingerprint identifies the state of the flat files hist imports. It is
// cheap: a stat per source. Used to re-import only when something changed.
func Fingerprint() string {
	var parts []string
	add := func(p string) {
		if p == "" {
			return
		}
		fi, err := os.Stat(p)
		if err != nil {
			return
		}
		parts = append(parts, fmt.Sprintf("%s:%d:%d", p, fi.Size(), fi.ModTime().UnixNano()))
	}
	add(histPath("HISTFILE", ".zsh_history"))
	add(histPath("BASH_HISTORY", ".bash_history"))
	add(fishPath())
	add(firstExisting(atuinPaths()))
	add(firstExisting(mcflyPaths()))
	return strings.Join(parts, "|")
}

func firstExisting(paths []string) string {
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// Options controls an import run.
type Options struct {
	// SkipFlat ignores zsh/bash/fish files because a richer source (atuin or
	// the hist capture hook) is already recording those commands.
	SkipFlat bool
}

// ImportAll reads every source it can find, dedupes across sources and stores
// the events. Rich sources (atuin, the capture hook) win over flat files.
func ImportAll(db *store.DB, opts Options) ([]Result, int, error) {
	// Snapshot the sources before reading: a change during the read must cause
	// another import next time, never a silently skipped tail.
	fingerprint := Fingerprint()
	var results []Result
	var all []store.Event

	atuin := atuinPaths()
	cursor := int64(0)
	if v, err := db.Meta(AtuinCursorKey); err == nil && v != "" {
		cursor, _ = strconv.ParseInt(v, 10, 64)
	}
	var atuinEvents []store.Event
	var atuinMax int64
	foundAtuin := false
	for _, p := range atuin {
		ev, n, maxID, err := parseAtuin(p, cursor)
		if err != nil {
			if !os.IsNotExist(err) {
				results = append(results, Result{Name: "atuin", Path: p, Err: err})
			}
			continue
		}
		foundAtuin = true
		if maxID < cursor {
			// The local atuin database was replaced or reset; re-read it.
			ev, n, maxID, err = parseAtuin(p, 0)
			if err != nil {
				results = append(results, Result{Name: "atuin", Path: p, Err: err})
				continue
			}
			cursor = 0
		}
		atuinEvents = ev
		atuinMax = maxID
		results = append(results, Result{Name: "atuin", Path: p, Read: n, Kept: len(ev)})
		break
	}
	all = append(all, atuinEvents...)

	// Flat files. Skipped per-shell when atuin already covers that shell,
	// otherwise we would double-import the same commands with different clocks.
	skipFiles := foundAtuin || opts.SkipFlat
	if p := histPath("HISTFILE", ".zsh_history"); p != "" && !skipFiles {
		ev, n, err := parseZsh(p)
		r := Result{Name: "zsh", Path: p, Read: n, Kept: len(ev), Err: err}
		if err == nil && len(ev) == 0 {
			r.Notes = "no timestamps — enable EXTENDED_HISTORY"
		}
		results = append(results, r)
		all = append(all, ev...)
	}
	if p := histPath("BASH_HISTORY", ".bash_history"); p != "" && !skipFiles {
		ev, n, err := parseBash(p)
		r := Result{Name: "bash", Path: p, Read: n, Kept: len(ev), Err: err}
		if err == nil && len(ev) == 0 && n > 0 {
			r.Notes = "no timestamps — add HISTTIMEFORMAT='%s' (new commands only)"
		}
		results = append(results, r)
		all = append(all, ev...)
	}
	if p := fishPath(); p != "" && !skipFiles {
		ev, n, err := parseFish(p)
		results = append(results, Result{Name: "fish", Path: p, Read: n, Kept: len(ev), Err: err})
		all = append(all, ev...)
	}
	for _, p := range mcflyPaths() {
		ev, n, err := parseMcFly(p)
		if err != nil {
			if !os.IsNotExist(err) {
				results = append(results, Result{Name: "mcfly", Path: p, Err: err})
			}
			continue
		}
		results = append(results, Result{Name: "mcfly", Path: p, Read: n, Kept: len(ev)})
		all = append(all, ev...)
		break
	}

	all = scrub(all)
	all = dedupe(all)
	sort.SliceStable(all, func(i, j int) bool { return all[i].TS < all[j].TS })

	added, err := db.Insert(all)
	if err != nil {
		return results, 0, err
	}
	_ = db.SetMeta(FingerprintKey, fingerprint)
	if foundAtuin && atuinMax > cursor {
		_ = db.SetMeta(AtuinCursorKey, strconv.FormatInt(atuinMax, 10))
	}
	return results, added, nil
}

func scrub(evs []store.Event) []store.Event {
	for i := range evs {
		clean, changed := redact.Scrub(evs[i].Cmd)
		evs[i].Cmd = clean
		evs[i].Redacted = evs[i].Redacted || changed
	}
	return evs
}

// dedupe removes events that describe the same command at the same wall-clock
// minute from *different* sources. Repeats within one source are real user
// behaviour and must be preserved (people run `ls` three times in a row).
func dedupe(evs []store.Event) []store.Event {
	seen := make(map[string]map[string]bool, len(evs))
	out := evs[:0]
	for _, e := range evs {
		key := fmt.Sprintf("%s|%d", e.Cmd, e.TS/60)
		srcs := seen[key]
		if srcs == nil {
			srcs = map[string]bool{}
			seen[key] = srcs
		}
		if len(srcs) > 0 && !srcs[e.Source] {
			continue
		}
		srcs[e.Source] = true
		out = append(out, e)
	}
	return out
}

func histPath(env, name string) string {
	if v := os.Getenv(env); v != "" {
		if fi, err := os.Stat(v); err == nil && fi.Size() > 0 {
			return v
		}
	}
	p := filepath.Join(home(), name)
	if fi, err := os.Stat(p); err == nil && fi.Size() > 0 {
		return p
	}
	return ""
}

func fishPath() string {
	cands := []string{
		filepath.Join(home(), ".local", "share", "fish", "fish_history"),
		filepath.Join(home(), ".config", "fish", "fish_history"),
	}
	for _, p := range cands {
		if fi, err := os.Stat(p); err == nil && fi.Size() > 0 {
			return p
		}
	}
	return ""
}

func atuinPaths() []string {
	if v := os.Getenv("ATUIN_DB"); v != "" {
		return []string{v}
	}
	return []string{
		filepath.Join(home(), "Library", "Application Support", "atuin", "history.db"),
		filepath.Join(home(), ".local", "share", "atuin", "history.db"),
	}
}

func mcflyPaths() []string {
	if v := os.Getenv("MCFLY_HISTORY_DB"); v != "" {
		return []string{v}
	}
	return []string{
		filepath.Join(home(), "Library", "Application Support", "mcfly", "history.db"),
		filepath.Join(home(), ".local", "share", "mcfly", "history.db"),
	}
}

func home() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return "/"
	}
	return h
}

func mkEvent(ts int64, cmd, cwd string, exit int, dur int64, src, host string) (store.Event, bool) {
	cmd = strings.TrimSpace(strings.ReplaceAll(cmd, "\x00", ""))
	if cmd == "" || !validTS(ts) {
		return store.Event{}, false
	}
	return store.Event{TS: ts, Cmd: cmd, CWD: cwd, Exit: exit, DurationMS: dur, Source: src, Host: host}, true
}

var zshHeader = regexp.MustCompile(`^: (\d+):(\d+);(.*)$`)

// parseZsh handles extended history (": ts:dur;cmd") including multi-line
// entries, which zsh stores with a trailing backslash and a literal newline.
func parseZsh(path string) ([]store.Event, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()

	var out []store.Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	read := 0
	var cur *store.Event
	var buf strings.Builder

	flush := func() {
		if cur == nil {
			return
		}
		cur.Cmd = buf.String()
		buf.Reset()
		// zsh stores multi-line entries as "\\\n"; nothing else is escaped.
		cmd := strings.ReplaceAll(cur.Cmd, "\\\n", "\n")
		if e, ok := mkEvent(cur.TS, cmd, "", -1, cur.DurationMS, "zsh", ""); ok {
			out = append(out, e)
		}
		cur = nil
	}

	for sc.Scan() {
		line := sc.Text()
		if m := zshHeader.FindStringSubmatch(line); m != nil {
			flush()
			read++
			ts, _ := strconv.ParseInt(m[1], 10, 64)
			dur, _ := strconv.ParseInt(m[2], 10, 64)
			var dm int64 = -1
			if dur > 0 {
				dm = dur * 1000
			}
			cur = &store.Event{TS: ts, DurationMS: dm}
			buf.WriteString(m[3])
			continue
		}
		if cur == nil {
			continue // pre-timestamp history; useless for a timeline
		}
		buf.WriteString("\n")
		buf.WriteString(line)
	}
	flush()
	return out, read, sc.Err()
}

var bashHeader = regexp.MustCompile(`^#(\d{9,})$`)

func parseBash(path string) ([]store.Event, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	var out []store.Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	read := 0
	var ts int64
	for sc.Scan() {
		line := sc.Text()
		if m := bashHeader.FindStringSubmatch(line); m != nil {
			ts, _ = strconv.ParseInt(m[1], 10, 64)
			continue
		}
		if line == "" {
			continue
		}
		read++
		if ts == 0 {
			continue
		}
		if e, ok := mkEvent(ts, line, "", -1, -1, "bash", ""); ok {
			out = append(out, e)
		}
	}
	return out, read, sc.Err()
}

// parseFish reads fish's YAML-ish history: "- cmd: <escaped>\n  when: <unix>".
func parseFish(path string) ([]store.Event, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	var out []store.Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	read := 0
	var cmd string
	var ts int64
	flush := func() {
		if cmd == "" {
			return
		}
		if e, ok := mkEvent(ts, unescapeFish(cmd), "", -1, -1, "fish", ""); ok {
			out = append(out, e)
		}
		cmd, ts = "", 0
	}
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "- cmd: "):
			flush()
			read++
			cmd = strings.TrimPrefix(line, "- cmd: ")
		case strings.HasPrefix(line, "  when: "):
			ts, _ = strconv.ParseInt(strings.TrimSpace(strings.TrimPrefix(line, "  when: ")), 10, 64)
		case strings.HasPrefix(line, "  paths:"):
			// ignore
		}
	}
	flush()
	return out, read, sc.Err()
}

func unescapeFish(s string) string {
	// fish escapes newlines and backslashes for the history file.
	s = strings.ReplaceAll(s, "\\n", "\n")
	s = strings.ReplaceAll(s, "\\\\", "\\")
	return s
}

func openRO(path string) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	return sql.Open("sqlite", "file:"+path+"?mode=ro")
}

func tableColumns(db *sql.DB, table string) map[string]bool {
	cols := map[string]bool{}
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return cols
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err == nil {
			cols[name] = true
		}
	}
	return cols
}

// AtuinCursorKey is the last atuin row id imported.
const AtuinCursorKey = "atuin_cursor"

func parseAtuin(path string, sinceID int64) ([]store.Event, int, int64, error) {
	db, err := openRO(path)
	if err != nil {
		return nil, 0, 0, err
	}
	defer db.Close()
	cols := tableColumns(db, "history")
	if len(cols) == 0 {
		return nil, 0, 0, fmt.Errorf("no history table")
	}
	get := func(names ...string) string {
		for _, n := range names {
			if cols[n] {
				return n
			}
		}
		return "NULL"
	}
	hasID := cols["id"]
	if !hasID {
		sinceID = 0
	}
	var maxID int64
	if hasID {
		_ = db.QueryRow(`SELECT COALESCE(MAX(id), 0) FROM history`).Scan(&maxID)
	}

	idExpr := "NULL"
	if hasID {
		idExpr = "id"
	}
	q := fmt.Sprintf(`SELECT %s, %s, %s, %s, %s, %s, %s FROM history`,
		idExpr, get("timestamp"), get("duration"), get("exit"), get("command"), get("cwd"), get("hostname"))
	var args []any
	if hasID && sinceID > 0 {
		q += " WHERE id > ?"
		args = append(args, sinceID)
	}
	q += " ORDER BY id"
	rows, err := db.Query(q, args...)
	if err != nil {
		return nil, 0, maxID, err
	}
	defer rows.Close()
	var out []store.Event
	read := 0
	for rows.Next() {
		var id sql.NullInt64
		var ts, dur int64
		var exit int
		var cmd string
		var cwd, host sql.NullString
		if err := rows.Scan(&id, &ts, &dur, &exit, &cmd, &cwd, &host); err != nil {
			return out, read, maxID, err
		}
		read++
		out = append(out, store.Event{
			TS:         normTS(ts),
			Cmd:        cmd,
			CWD:        cwd.String,
			Exit:       exit,
			DurationMS: normDur(dur),
			Source:     "atuin",
			Host:       host.String,
		})
	}
	return out, read, maxID, rows.Err()
}

func parseMcFly(path string) ([]store.Event, int, error) {
	db, err := openRO(path)
	if err != nil {
		return nil, 0, err
	}
	defer db.Close()
	cols := tableColumns(db, "commands")
	if len(cols) == 0 {
		return nil, 0, fmt.Errorf("no commands table")
	}
	q := `SELECT command, "when" FROM commands`
	if cols["directory"] {
		q = `SELECT command, "when", directory FROM commands`
	}
	rows, err := db.Query(q)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []store.Event
	read := 0
	for rows.Next() {
		var cmd string
		var when int64
		var dir sql.NullString
		if cols["directory"] {
			if err := rows.Scan(&cmd, &when, &dir); err != nil {
				return out, read, err
			}
		} else if err := rows.Scan(&cmd, &when); err != nil {
			return out, read, err
		}
		read++
		out = append(out, store.Event{TS: normTS(when), Cmd: cmd, CWD: dir.String, Exit: -1, DurationMS: -1, Source: "mcfly"})
	}
	return out, read, rows.Err()
}

// normTS guesses the unit: seconds, millis, micros or nanos.
func normTS(v int64) int64 {
	switch {
	case v > 1e17:
		return v / 1e9
	case v > 1e14:
		return v / 1e6
	case v > 1e11:
		return v / 1e3
	default:
		return v
	}
}

func normDur(v int64) int64 {
	if v <= 0 {
		return -1
	}
	switch {
	case v > 1e12:
		return v / 1e6 // ns
	case v > 1e9:
		return v / 1e3 // µs
	default:
		return v // ms
	}
}
