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

	"github.com/devinatencio/histdx/internal/redact"
	"github.com/devinatencio/histdx/internal/store"
)

const (
	// FileName is the spool file inside the histdx data directory.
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

// Path returns the spool location, honouring HISTDX_DATA_DIR.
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

// OldOffsetKey is the cursor inside the rotated spool.
const OldOffsetKey = "capture_old_offset"

// oldSuffix names the previous generation kept after rotation. It exists only
// to catch a write that was in flight during the rename.
const oldSuffix = ".1"

// OldPath returns the rotated spool path.
func OldPath() string { return Path() + oldSuffix }

// maxSpool is the rotation threshold. Override with HISTDX_CAPTURE_MAX_BYTES.
func maxSpool() int64 {
	if v := os.Getenv("HISTDX_CAPTURE_MAX_BYTES"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return 8 << 20
}

// Limit returns the rotation threshold in bytes.
func Limit() int64 { return maxSpool() }

// Ingest reads everything appended since the last run and stores it. It never
// truncates unread data: the spool is consumed by byte offset, and rotation
// happens only after every byte is safely in SQLite. A last line without a
// newline is left for the next run, because the shell may still be writing it.
func Ingest(db *store.DB) (int, error) { return ingest(db, false) }

// Compact ingests the spool and rotates it regardless of size. Useful to drop
// raw command text once it is safely stored.
func Compact(db *store.DB) (int, error) { return ingest(db, true) }

// CompactAndPurge ingests the spool, rotates it and drains the previous
// generation in the same call, so no raw command text remains on disk. It is
// for an explicit privacy cleanup; a command being written during the rotation
// can still be lost, which is why the background importer uses Compact.
func CompactAndPurge(db *store.DB) (int, error) {
	n, err := ingest(db, true)
	if err != nil {
		return n, err
	}
	m, err := drainOld(db)
	return n + m, err
}

func ingest(db *store.DB, force bool) (int, error) {
	total := 0

	// Drain the previous generation first: any late write that landed in the
	// renamed inode is still picked up.
	n, err := drainOld(db)
	total += n
	if err != nil {
		return total, err
	}

	n, off, size, err := readCurrent(db)
	total += n
	if err != nil {
		return total, err
	}

	// Rotate only when fully consumed, so nothing unread is ever discarded.
	if off > 0 && off == size && (force || size >= maxSpool()) {
		if err := rotate(db, size); err != nil {
			return total, err
		}
	}
	return total, nil
}

func readCurrent(db *store.DB) (inserted int, off, size int64, err error) {
	path := Path()
	fi, statErr := os.Stat(path)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			return 0, 0, 0, nil
		}
		return 0, 0, 0, statErr
	}
	size = fi.Size()
	if fi.Mode().Perm() != 0o600 {
		_ = os.Chmod(path, 0o600)
	}
	if v, err := db.Meta(OffsetKey); err == nil && v != "" {
		off, _ = strconv.ParseInt(v, 10, 64)
	}
	if off > size {
		// The spool was truncated or replaced; start over.
		off = 0
		if err := db.SetMeta(OffsetKey, "0"); err != nil {
			return 0, 0, size, err
		}
	}
	if off >= size {
		return 0, off, size, nil
	}

	f, err := os.Open(path)
	if err != nil {
		return 0, off, size, err
	}
	defer f.Close()

	host, _ := os.Hostname()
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
			return inserted, off, size, readErr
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
				return inserted, off, size, err
			}
			inserted += added
		}
		off += int64(end + 1)
		if err := db.SetMeta(OffsetKey, strconv.FormatInt(off, 10)); err != nil {
			return inserted, off, size, err
		}
	}
	return inserted, off, size, nil
}

// drainOld consumes the rotated generation from the point where rotation
// happened, then deletes it. Re-ingesting is idempotent, so a crash here only
// costs a repeated pass.
func drainOld(db *store.DB) (int, error) {
	path := OldPath()
	fi, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	size := fi.Size()
	var off int64
	if v, err := db.Meta(OldOffsetKey); err == nil && v != "" {
		off, _ = strconv.ParseInt(v, 10, 64)
	}
	if off > size {
		off = 0
	}
	inserted := 0
	if off < size {
		data, err := os.ReadFile(path)
		if err != nil {
			return 0, err
		}
		data = data[off:]
		if end := bytes.LastIndexByte(data, '\n'); end >= 0 {
			host, _ := os.Hostname()
			evs := parseChunk(data[:end+1], host)
			if len(evs) > 0 {
				added, err := db.IngestHook(evs)
				if err != nil {
					return 0, err
				}
				inserted = added
			}
		}
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return inserted, err
	}
	if err := db.SetMeta(OldOffsetKey, ""); err != nil {
		return inserted, err
	}
	return inserted, nil
}

// rotate renames the current spool and starts a fresh one. The old size is
// recorded so the next run reads only bytes written after the rename.
func rotate(db *store.DB, size int64) error {
	if _, err := os.Stat(OldPath()); err == nil {
		return nil // previous generation still pending; try next time
	}
	if err := db.SetMeta(OldOffsetKey, strconv.FormatInt(size, 10)); err != nil {
		return err
	}
	if err := os.Rename(Path(), OldPath()); err != nil {
		return err
	}
	f, err := os.OpenFile(Path(), os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return db.SetMeta(OffsetKey, "0")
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
