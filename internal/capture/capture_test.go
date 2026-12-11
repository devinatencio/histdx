package capture

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devinatencio/histdx/internal/store"
)

func TestEscapeRoundTrip(t *testing.T) {
	cases := []string{
		"plain command",
		`echo "a\tb"`,
		"line one\nline two",
		"back\\slash",
		"tab\there",
		"carriage\rreturn",
		"mixed \\ and \t and \n end",
	}
	for _, in := range cases {
		got := Unescape(Escape(in))
		if got != in {
			t.Errorf("round trip failed: %q -> %q -> %q", in, Escape(in), got)
		}
	}
}

func TestParseLine(t *testing.T) {
	r := Record{TS: 1795304618, DurationMS: 1200, Exit: 2, CWD: "/tmp/a b", Cmd: "make test\n  -race"}
	line := Format(r)
	got, ok := ParseLine(line)
	if !ok {
		t.Fatalf("ParseLine failed on %q", line)
	}
	if got != r {
		t.Fatalf("got %+v, want %+v", got, r)
	}
	if _, ok := ParseLine("not a record"); ok {
		t.Fatal("garbage parsed as a record")
	}
	if _, ok := ParseLine("123\t0\t0\t/tmp\t"); !ok {
		t.Fatal("empty command should parse then be rejected at Event()")
	}
	if _, ok := (Record{TS: r.TS, Cmd: ""}).Event("h"); ok {
		t.Fatal("empty command produced an event")
	}
}

func newTestDB(t *testing.T) (*store.DB, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HISTDX_DATA_DIR", dir)
	db, err := store.Open(filepath.Join(dir, "histdx.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, dir
}

func appendSpool(t *testing.T, dir, lines string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(dir, FileName), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(lines); err != nil {
		t.Fatal(err)
	}
}

func TestIngestIncrementalAndPartialLines(t *testing.T) {
	db, dir := newTestDB(t)
	now := time.Now().Unix()
	appendSpool(t, dir, Format(Record{TS: now, DurationMS: 12, Exit: 0, CWD: "/tmp/app", Cmd: "git status"})+"\n")

	n, err := Ingest(db)
	if err != nil || n != 1 {
		t.Fatalf("first ingest n=%d err=%v", n, err)
	}
	if n, _ = Ingest(db); n != 0 {
		t.Fatalf("second ingest added %d, want 0", n)
	}

	// A line the shell has not finished writing must not be consumed.
	full := Format(Record{TS: now + 1, Exit: 0, Cmd: "half-written command"})
	appendSpool(t, dir, full[:12])
	if n, _ = Ingest(db); n != 0 {
		t.Fatalf("partial line ingested: %d", n)
	}
	appendSpool(t, dir, full[12:]+"\n")
	if n, _ = Ingest(db); n != 1 {
		t.Fatalf("completed line not ingested: %d", n)
	}

	evs, err := db.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 {
		t.Fatalf("stored %d events", len(evs))
	}
	if evs[0].Source != "hook" || evs[0].CWD != "/tmp/app" || evs[0].DurationMS != 12 {
		t.Fatalf("context lost: %+v", evs[0])
	}
}

func TestIngestResetsWhenSpoolShrinks(t *testing.T) {
	db, dir := newTestDB(t)
	now := time.Now().Unix()
	var lines string
	for i := 0; i < 5; i++ {
		lines += Format(Record{TS: now + int64(i), Cmd: "command number one"}) + "\n"
	}
	appendSpool(t, dir, lines)
	if n, _ := Ingest(db); n != 5 {
		t.Fatalf("n=%d", n)
	}
	// Simulate rotation: a new, smaller file starting from zero.
	path := filepath.Join(dir, FileName)
	if err := os.WriteFile(path, []byte(Format(Record{TS: now + 50, Cmd: "two"})+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n, err := Ingest(db); err != nil || n != 1 {
		t.Fatalf("after shrink n=%d err=%v", n, err)
	}
	evs, _ := db.Load()
	if len(evs) != 6 || evs[5].Cmd != "two" {
		t.Fatalf("events = %d", len(evs))
	}
}

func TestIngestRedactsBeforeStoring(t *testing.T) {
	db, dir := newTestDB(t)
	now := time.Now().Unix()
	appendSpool(t, dir, Format(Record{
		TS: now, Cmd: `curl -H "Authorization: Bearer sk-proj-abcdefghijklmnop" https://api.example.com`,
	})+"\n")
	if _, err := Ingest(db); err != nil {
		t.Fatal(err)
	}
	evs, _ := db.Load()
	if len(evs) != 1 {
		t.Fatalf("stored %d", len(evs))
	}
	if strings.Contains(evs[0].Cmd, "sk-proj") {
		t.Fatalf("secret stored in plain text: %q", evs[0].Cmd)
	}
	if !evs[0].Redacted {
		t.Fatal("event not marked redacted")
	}
}

func TestIngestReplacesFlatDuplicates(t *testing.T) {
	db, dir := newTestDB(t)
	now := time.Now().Unix()
	// A flat-file event for the same command, same second, no context.
	if _, err := db.Insert([]store.Event{{
		TS: now, Cmd: "docker compose up -d", Source: "zsh", Exit: -1,
	}}); err != nil {
		t.Fatal(err)
	}
	appendSpool(t, dir, Format(Record{TS: now, DurationMS: 800, Exit: 0, CWD: "/tmp/app", Cmd: "docker compose up -d"})+"\n")
	if _, err := Ingest(db); err != nil {
		t.Fatal(err)
	}
	evs, _ := db.Load()
	if len(evs) != 1 {
		t.Fatalf("expected the hook copy to replace the flat one, got %d events: %+v", len(evs), evs)
	}
	if evs[0].Source != "hook" || evs[0].Exit != 0 || evs[0].CWD != "/tmp/app" {
		t.Fatalf("wrong survivor: %+v", evs[0])
	}
}

func TestIngestSetsSpoolPermissions(t *testing.T) {
	db, dir := newTestDB(t)
	path := filepath.Join(dir, FileName)
	if err := os.WriteFile(path, []byte(Format(Record{TS: time.Now().Unix(), Cmd: "ls"})+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Ingest(db); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("spool mode = %o, want 600", perm)
	}
}

func TestRotationBoundsSpoolAndKeepsLateWrites(t *testing.T) {
	db, dir := newTestDB(t)
	t.Setenv("HISTDX_CAPTURE_MAX_BYTES", "300")
	now := time.Now().Unix()

	var spool string
	for i := 0; i < 8; i++ {
		spool += Format(Record{TS: now + int64(i), Exit: 0, CWD: "/tmp/app", Cmd: "echo a fairly long command here"}) + "\n"
	}
	appendSpool(t, dir, spool)
	if fi, _ := os.Stat(filepath.Join(dir, FileName)); fi.Size() < 300 {
		t.Fatalf("spool only %d bytes, test cannot trip rotation", fi.Size())
	}

	n, err := Ingest(db)
	if err != nil || n != 8 {
		t.Fatalf("ingest n=%d err=%v", n, err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, FileName)); fi.Size() != 0 {
		t.Fatalf("active spool not reset: %d bytes", fi.Size())
	}
	old := filepath.Join(dir, FileName+".1")
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("rotated generation missing: %v", err)
	}

	// A shell that had the old inode open writes after the rename.
	f, err := os.OpenFile(old, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(Format(Record{TS: now + 100, Cmd: "late command"}) + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()

	appendSpool(t, dir, Format(Record{TS: now + 101, Cmd: "fresh command"})+"\n")
	n, err = Ingest(db)
	if err != nil || n != 2 {
		t.Fatalf("second ingest n=%d err=%v", n, err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("rotated generation was not cleaned up")
	}
	evs, _ := db.Load()
	if len(evs) != 10 {
		t.Fatalf("stored %d events, want 10", len(evs))
	}
	found := false
	for _, e := range evs {
		if e.Cmd == "late command" {
			found = true
		}
	}
	if !found {
		t.Fatal("late write lost during rotation")
	}
}

func TestCompactAndPurgeRemovesRawText(t *testing.T) {
	db, dir := newTestDB(t)
	appendSpool(t, dir, Format(Record{TS: time.Now().Unix(), Cmd: "export TOKEN=secret"})+"\n")
	if _, err := CompactAndPurge(db); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName+".1")); !os.IsNotExist(err) {
		t.Fatal("raw rotated generation still exists")
	}
	if fi, err := os.Stat(filepath.Join(dir, FileName)); err != nil || fi.Size() != 0 {
		t.Fatalf("active spool not empty: %v", err)
	}
	evs, _ := db.Load()
	if len(evs) != 1 || evs[0].Cmd != "export TOKEN=[redacted]" {
		t.Fatalf("event not ingested and redacted: %+v", evs)
	}
}

func TestCompactRotatesSmallSpool(t *testing.T) {
	db, dir := newTestDB(t)
	appendSpool(t, dir, Format(Record{TS: time.Now().Unix(), Cmd: "ls"})+"\n")
	if _, err := Compact(db); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(filepath.Join(dir, FileName)); fi.Size() != 0 {
		t.Fatalf("active spool = %d bytes, want 0", fi.Size())
	}
	if _, err := os.Stat(filepath.Join(dir, FileName+".1")); err != nil {
		t.Fatal("compact did not rotate")
	}
	// The next ingest drains the generation and cleans it up.
	if _, err := Ingest(db); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName+".1")); !os.IsNotExist(err) {
		t.Fatal("drained generation not removed")
	}
	evs, _ := db.Load()
	if len(evs) != 1 {
		t.Fatalf("stored %d events, want 1", len(evs))
	}
}
