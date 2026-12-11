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

	"github.com/devinatencio/histdx/internal/redact"
	"github.com/devinatencio/histdx/internal/store"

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

// AgentBackfillKey marks the one-time Atuin reimport that tags agent commands.
const AgentBackfillKey = "agent_backfill_v1"

// NeedsAgentBackfill reports whether an existing Atuin import predates the
// agent column and should be re-read so agent commands can be hidden.
func NeedsAgentBackfill(db *store.DB) bool {
	if v, _ := db.Meta(AgentBackfillKey); v == "done" {
		return false
	}
	return firstExisting(atuinPaths()) != ""
}

// Fingerprint identifies the state of the flat files histdx imports. It is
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
	// the histdx capture hook) is already recording those commands.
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
	// One-time upgrade: pre-agent-flag versions imported Atuin rows as ordinary
	// user commands. Re-read Atuin so agent rows get marked and can be hidden.
	backfill := NeedsAgentBackfill(db)
	if backfill {
		_, _ = db.DeleteSource("atuin")
		_ = db.SetMeta(AtuinCursorKey, "")
		cursor = 0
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
	var flatEvents []store.Event
	skipFiles := foundAtuin || opts.SkipFlat
	if p := histPath("HISTFILE", ".zsh_history"); p != "" && !skipFiles {
		ev, n, err := parseZsh(p)
		r := Result{Name: "zsh", Path: p, Read: n, Kept: len(ev), Err: err}
		if err == nil && len(ev) == 0 {
			r.Notes = "no timestamps — enable EXTENDED_HISTORY"
		}
		if err == nil {
			if a := approxCount(ev); a > 0 {
				r.Notes = fmt.Sprintf("%d commands had no timestamps — using the file mtime (approx); enable EXTENDED_HISTORY for exact times", a)
			}
		}
		results = append(results, r)
		flatEvents = append(flatEvents, ev...)
	}
	if p := histPath("BASH_HISTORY", ".bash_history"); p != "" && !skipFiles {
		ev, n, err := parseBash(p)
		r := Result{Name: "bash", Path: p, Read: n, Kept: len(ev), Err: err}
		if err == nil && len(ev) == 0 && n > 0 {
			r.Notes = "no timestamps — add HISTTIMEFORMAT='%s' (new commands only)"
		}
		if err == nil {
			if a := approxCount(ev); a > 0 {
				r.Notes = fmt.Sprintf("%d commands had no timestamps — using the file mtime (approx); add HISTTIMEFORMAT='%%s' for exact times", a)
			}
		}
		results = append(results, r)
		flatEvents = append(flatEvents, ev...)
	}
	if p := fishPath(); p != "" && !skipFiles {
		ev, n, err := parseFish(p)
		results = append(results, Result{Name: "fish", Path: p, Read: n, Kept: len(ev), Err: err})
		flatEvents = append(flatEvents, ev...)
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
		flatEvents = append(flatEvents, ev...)
		break
	}

	// A flat file is rewritten on every command, and may be re-imported after a
	// hook block is removed. Drop copies of commands that a richer source
	// already recorded within two seconds.
	flatEvents = dropRichDuplicates(db, flatEvents, "hook")
	flatEvents = dropRichDuplicates(db, flatEvents, "atuin")
	all = append(all, flatEvents...)

	all = scrub(all)
	all = dedupe(all)
	sort.SliceStable(all, func(i, j int) bool { return all[i].TS < all[j].TS })

	added, err := db.Insert(all)
	if err != nil {
		return results, 0, err
	}
	// Atuin is canonical when present: remove flat and hook copies of commands
	// it has recorded. This also cleans the transition from the histdx hook.
	if foundAtuin {
		_, _ = db.DeleteFlatDuplicates()
		_, _ = db.DeleteHookDuplicates()
	}
	_ = db.SetMeta(FingerprintKey, fingerprint)
	if foundAtuin && atuinMax > cursor {
		_ = db.SetMeta(AtuinCursorKey, strconv.FormatInt(atuinMax, 10))
	}
	if foundAtuin && backfill {
		_ = db.SetMeta(AgentBackfillKey, "done")
	}
	return results, added, nil
}

// dropRichDuplicates removes flat events that an existing richer source already
// recorded within two seconds. The command is compared after redaction, because
// stored rows are already scrubbed.
func dropRichDuplicates(db *store.DB, evs []store.Event, source string) []store.Event {
	if len(evs) == 0 {
		return evs
	}
	minTS, maxTS := evs[0].TS, evs[0].TS
	for _, e := range evs {
		if e.TS < minTS {
			minTS = e.TS
		}
		if e.TS > maxTS {
			maxTS = e.TS
		}
	}
	times, err := db.SourceTimesInRange(source, minTS-2, maxTS+2)
	if err != nil || len(times) == 0 {
		return evs
	}
	out := evs[:0]
	for _, e := range evs {
		cmd, _ := redact.Scrub(e.Cmd)
		dup := false
		for _, t := range times[cmd] {
			if t >= e.TS-2 && t <= e.TS+2 {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, e)
		}
	}
	return out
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
	paths := []string{
		// Atuin 18's default location and common custom home.
		filepath.Join(home(), ".atuin", "data", "history.db"),
	}
	if h := os.Getenv("ATUIN_HOME"); h != "" {
		paths = append(paths, filepath.Join(h, "data", "history.db"))
	}
	return append(paths,
		filepath.Join(home(), "Library", "Application Support", "atuin", "history.db"),
		filepath.Join(home(), ".local", "share", "atuin", "history.db"),
	)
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
// Plain pre-EXTENDED_HISTORY lines are imported with an estimated timestamp
// from the file mtime, rather than dropped.
func parseZsh(path string) ([]store.Event, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()

	mtime := time.Now().Unix()
	if fi, err := f.Stat(); err == nil {
		if t := fi.ModTime().Unix(); validTS(t) {
			mtime = t
		}
	}

	var out []store.Event
	var plain []string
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
			if strings.TrimSpace(line) == "" {
				continue
			}
			read++
			plain = append(plain, line)
			continue
		}
		buf.WriteString("\n")
		buf.WriteString(line)
	}
	flush()
	if err := sc.Err(); err != nil {
		return nil, read, err
	}
	occ := map[string]int{}
	for i, cmd := range plain {
		ts := mtime - int64(len(plain)-i)
		if !validTS(ts) {
			ts = mtime
		}
		if e, ok := mkEvent(ts, cmd, "", -1, -1, "zsh", ""); ok {
			e.Approx = true
			occ[cmd]++
			e.ApproxOcc = occ[cmd]
			out = append(out, e)
		}
	}
	return out, read, nil
}

func approxCount(events []store.Event) int {
	n := 0
	for _, e := range events {
		if e.Approx {
			n++
		}
	}
	return n
}

var bashHeader = regexp.MustCompile(`^#(\d{9,})$`)

// parseBash handles HISTTIMEFORMAT headers ("#1700000000") and falls back to
// approximate timestamps when the file has none. Without a fallback, a fresh
// Linux machine with a large ~/.bash_history would import nothing at all.
func parseBash(path string) ([]store.Event, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()

	mtime := time.Now().Unix()
	if fi, err := f.Stat(); err == nil {
		if t := fi.ModTime().Unix(); validTS(t) {
			mtime = t
		}
	}

	type rawCmd struct {
		ts     int64
		cmd    string
		approx bool
	}
	var raw []rawCmd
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
			raw = append(raw, rawCmd{cmd: line, approx: true})
		} else {
			raw = append(raw, rawCmd{ts: ts, cmd: line})
		}
	}
	if err := sc.Err(); err != nil {
		return nil, read, err
	}

	totalApprox := 0
	for _, r := range raw {
		if r.approx {
			totalApprox++
		}
	}
	var out []store.Event
	approxSeen := 0
	occ := map[string]int{}
	for _, r := range raw {
		t := r.ts
		if r.approx {
			approxSeen++
			t = mtime - int64(totalApprox-approxSeen+1)
			if !validTS(t) {
				t = mtime
			}
		}
		if e, ok := mkEvent(t, r.cmd, "", -1, -1, "bash", ""); ok {
			e.Approx = r.approx
			if r.approx {
				occ[r.cmd]++
				e.ApproxOcc = occ[r.cmd]
			}
			out = append(out, e)
		}
	}
	return out, read, nil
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

// atuinAgent decides whether an Atuin row was run by an AI coding agent.
// Atuin 18 stores author_kind as 2 for agents and 1 for users; older rows only
// have an author name, so fall back to the known agent names.
func atuinAgent(kind any, author string) bool {
	switch v := kind.(type) {
	case int64:
		return v == 2
	case string:
		return strings.EqualFold(v, "agent")
	}
	return isAgentAuthor(author)
}

var knownAgentAuthors = map[string]bool{
	"amp": true, "claude-code": true, "codex": true, "copilot": true,
	"grok": true, "hermes": true, "kiro": true, "omp": true,
	"opencode": true, "pi": true, "vibe": true,
}

func isAgentAuthor(author string) bool {
	if !knownAgentAuthors[strings.ToLower(author)] {
		return false
	}
	// Atuin falls back to the login name when no author is declared. Do not
	// mistake a user who happens to be called "pi" for the pi agent.
	user := os.Getenv("USER")
	if user == "" {
		user = os.Getenv("USERNAME")
	}
	return !strings.EqualFold(author, user)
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

	// Atuin 18 uses string UUID primary keys, so use SQLite's implicit rowid as
	// the incremental cursor. It is monotonic for local inserts (including
	// synced rows, which get a local rowid).
	rowidOK := false
	if rows, err := db.Query(`SELECT rowid FROM history LIMIT 1`); err == nil {
		rowidOK = true
		rows.Close()
	}
	if !rowidOK {
		sinceID = 0
	}
	idExpr := "NULL"
	if rowidOK {
		idExpr = "rowid"
	}

	var maxID int64
	if rowidOK {
		_ = db.QueryRow(`SELECT COALESCE(MAX(rowid), 0) FROM history`).Scan(&maxID)
	}

	q := fmt.Sprintf(`SELECT %s, %s, %s, %s, %s, %s, %s, %s, %s FROM history`,
		idExpr, get("timestamp"), get("duration"), get("exit"), get("command"),
		get("cwd"), get("hostname"), get("author_kind"), get("author"))
	var where []string
	var args []any
	if cols["deleted_at"] {
		where = append(where, "deleted_at IS NULL")
	}
	if rowidOK && sinceID > 0 {
		where = append(where, "rowid > ?")
		args = append(args, sinceID)
	}
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY rowid"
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
		var kind any
		var author sql.NullString
		if err := rows.Scan(&id, &ts, &dur, &exit, &cmd, &cwd, &host, &kind, &author); err != nil {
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
			Agent:      atuinAgent(kind, author.String),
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
