// Package capture reads the append-only spool written by the shell hook.
//
// The hook writes one line per command:
//
//	ts \t duration_ms \t exit \t cwd \t cmd
//
// with backslash, tab, carriage return and newline escaped in the two text
// fields. Writes are append-only and offset-based so the TUI can ingest only
// what is new without risking commands the shell is still writing.
package capture

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"hist/internal/redact"
	"hist/internal/store"
)

const (
	// FileName is the spool file inside the hist data directory.
	FileName = "capture.log"
	// OffsetKey is the ingest cursor stored in the database.
	OffsetKey = "capture_offset"

	maxReadPerCall = 64 << 20
	maxChunk       = 8 << 20
)

// Record is one captured command.
type Record struct {
	TS         int64
	DurationMS int64
	Exit       int
	CWD        string
	Cmd        string
}

// Path returns the spool location, honouring HIST_DATA_DIR.
func Path() string { return filepath.Join(store.DataDir(), FileName) }

// Escape encodes one field for the spool format.
func Escape(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 8)
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Unescape decodes one field. A trailing lone backslash is kept literally.
func Unescape(s string) string {
	if !strings.ContainsRune(s, '\\') {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		switch s[i+1] {
		case '\\':
			b.WriteByte('\\')
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		default:
			b.WriteByte('\\')
			continue
		}
		i++
	}
	return b.String()
}

// Format renders a record in the spool format (used by tests and tooling).
func Format(r Record) string {
	return strconv.FormatInt(r.TS, 10) + "\t" +
		strconv.FormatInt(r.DurationMS, 10) + "\t" +
		strconv.Itoa(r.Exit) + "\t" +
		Escape(r.CWD) + "\t" +
		Escape(r.Cmd)
}

// ParseLine decodes one spool line.
func ParseLine(line string) (Record, bool) {
	parts := strings.SplitN(strings.TrimSuffix(line, "\r"), "\t", 5)
	if len(parts) != 5 {
		return Record{}, false
	}
	ts, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return Record{}, false
	}
	dur := int64(-1)
	if v, err := strconv.ParseInt(parts[1], 10, 64); err == nil {
		dur = v
	}
	exit := -1
	if v, err := strconv.ParseInt(parts[2], 10, 64); err == nil {
		exit = int(v)
	}
	return Record{TS: ts, DurationMS: dur, Exit: exit, CWD: Unescape(parts[3]), Cmd: Unescape(parts[4])}, true
}

func validTS(ts int64) bool {
	const minTS = 946684800 // 2000-01-01
	return ts >= minTS && ts <= time.Now().Add(24*time.Hour).Unix()
}

// Event converts a record into a storable event. Redaction happens here, before
// anything reaches the database, exactly as it does for imported sources.
func (r Record) Event(host string) (store.Event, bool) {
	cmd := strings.TrimSpace(strings.ReplaceAll(r.Cmd, "\x00", ""))
	if cmd == "" || !validTS(r.TS) {
		return store.Event{}, false
	}
	cmd, changed := redact.Scrub(cmd)
	exit := r.Exit
	if exit < 0 || exit > 255 {
		exit = -1
	}
	dur := r.DurationMS
	if dur < 0 {
		dur = -1
	}
	return store.Event{
		TS:         r.TS,
		Cmd:        cmd,
		CWD:        r.CWD,
		Exit:       exit,
		DurationMS: dur,
		Host:       host,
		Source:     "hook",
		Redacted:   changed,
	}, true
}

// Ingest reads everything appended since the last run and stores it. It never
// truncates the spool; the cursor is a byte offset in the database. A last
// line without a newline is left for the next run, because the shell may still
// be writing it.
func Ingest(db *store.DB) (int, error) {
	path := Path()
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	size := fi.Size()
	if fi.Mode().Perm() != 0o600 {
		_ = os.Chmod(path, 0o600)
	}

	var off int64
	if v, err := db.Meta(OffsetKey); err == nil && v != "" {
		off, _ = strconv.ParseInt(v, 10, 64)
	}
	if off > size {
		// The spool was truncated or replaced; start over.
		off = 0
		if err := db.SetMeta(OffsetKey, "0"); err != nil {
			return 0, err
		}
	}
	if off >= size {
		return 0, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	host, _ := os.Hostname()
	total := 0
	read := int64(0)
	for off < size && read < maxReadPerCall {
		want := size - off
		if want > maxChunk {
			want = maxChunk
		}
		buf := make([]byte, want)
		n, readErr := f.ReadAt(buf, off)
		if n == 0 {
			break
		}
		if readErr != nil && readErr != io.EOF {
			return total, readErr
		}
		read += int64(n)
		buf = buf[:n]

		end := bytes.LastIndexByte(buf, '\n')
		if end < 0 {
			break // incomplete first line; wait for the newline
		}
		chunk := buf[:end+1]
		evs := parseChunk(chunk, host)
		if len(evs) > 0 {
			added, err := db.IngestHook(evs)
			if err != nil {
				return total, err
			}
			total += added
		}
		off += int64(end + 1)
		if err := db.SetMeta(OffsetKey, strconv.FormatInt(off, 10)); err != nil {
			return total, err
		}
	}
	return total, nil
}

func parseChunk(chunk []byte, host string) []store.Event {
	lines := bytes.Split(chunk, []byte{'\n'})
	out := make([]store.Event, 0, len(lines))
	for _, line := range lines {
		if len(line) == 0 {
			continue
		}
		r, ok := ParseLine(string(line))
		if !ok {
			continue
		}
		ev, ok := r.Event(host)
		if !ok {
			continue
		}
		out = append(out, ev)
	}
	return out
}

// Recorded returns how many hook events are stored.
func Recorded(db *store.DB) int {
	n, _ := db.SourceCount("hook")
	return n
}

// LastRecorded returns the newest hook event time, if any.
func LastRecorded(events []store.Event) (time.Time, bool) {
	var best time.Time
	for _, e := range events {
		if e.Source != "hook" {
			continue
		}
		if t := e.Time(); t.After(best) {
			best = t
		}
	}
	return best, !best.IsZero()
}
