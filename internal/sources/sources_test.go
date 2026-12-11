package sources

import (
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/devinatencio/histdx/internal/store"
)

func TestParseZsh(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history")
	body := ": 1795304618:0;brew install starship\n" +
		": 1795304700:120;git status\n" +
		": 1795304800:0;docker build -t app \\\n  --no-cache .\n" +
		": 1795304900:0;ls\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	evs, read, err := parseZsh(path)
	if err != nil {
		t.Fatal(err)
	}
	if read != 4 || len(evs) != 4 {
		t.Fatalf("read=%d kept=%d, want 4/4", read, len(evs))
	}
	if !strings.Contains(evs[2].Cmd, "--no-cache .") || !strings.Contains(evs[2].Cmd, "\n") {
		t.Fatalf("multiline command parsed as %q", evs[2].Cmd)
	}
	if strings.Contains(evs[2].Cmd, "\\\n") {
		t.Fatalf("line continuation not unpacked: %q", evs[2].Cmd)
	}
	if evs[1].DurationMS != 120000 {
		t.Fatalf("duration = %d, want 120000", evs[1].DurationMS)
	}
	if evs[0].Source != "zsh" {
		t.Fatalf("source = %q", evs[0].Source)
	}
}

func TestParseZshImportsUntimed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history")
	body := "brew install starship\ngit status\n: 1795304618:0;ls\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	mtime := time.Now().Add(-time.Hour).Unix()
	if err := os.Chtimes(path, time.Unix(mtime, 0), time.Unix(mtime, 0)); err != nil {
		t.Fatal(err)
	}
	evs, read, err := parseZsh(path)
	if err != nil {
		t.Fatal(err)
	}
	if read != 3 || len(evs) != 3 {
		t.Fatalf("read=%d kept=%d, want 3/3", read, len(evs))
	}
	if evs[0].Cmd != "ls" || evs[0].Approx {
		t.Fatalf("timed event = %+v", evs[0])
	}
	if !evs[1].Approx || !evs[2].Approx {
		t.Fatalf("untimed events = %+v", evs[1:])
	}
	if evs[1].TS != mtime-2 || evs[2].TS != mtime-1 {
		t.Fatalf("approx times = %d,%d want %d,%d", evs[1].TS, evs[2].TS, mtime-2, mtime-1)
	}
}

func TestDedupeKeepsRepeatsWithinOneSource(t *testing.T) {
	in := []store.Event{
		{Cmd: "docker ps", Source: "zsh", TS: 1000},
		{Cmd: "docker ps", Source: "zsh", TS: 1000},
		{Cmd: "docker ps", Source: "atuin", TS: 1000},
	}
	out := dedupe(in)
	if len(out) != 2 {
		t.Fatalf("kept %d, want 2 (both zsh repeats, atuin duplicate dropped)", len(out))
	}
	if out[0].Source != "zsh" || out[1].Source != "zsh" {
		t.Fatalf("wrong survivors: %+v", out)
	}
}

func TestNormTS(t *testing.T) {
	const sec = int64(1795304618)
	for _, v := range []int64{sec, sec * 1000, sec * 1000000, sec * 1000000000} {
		if got := normTS(v); got != sec {
			t.Errorf("normTS(%d) = %d, want %d", v, got, sec)
		}
	}
}

func TestFingerprintTracksChanges(t *testing.T) {
	dir := t.TempDir()
	histdx := filepath.Join(dir, "zsh_history")
	t.Setenv("HOME", dir)
	t.Setenv("HISTFILE", histdx)
	t.Setenv("BASH_HISTORY", "")
	t.Setenv("ATUIN_DB", "")
	t.Setenv("MCFLY_HISTORY_DB", "")
	if err := os.WriteFile(histdx, []byte(": 1795304618:0;ls\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fp1 := Fingerprint()
	if fp1 == "" {
		t.Fatal("empty fingerprint with a history file present")
	}
	if err := os.WriteFile(histdx, []byte(": 1795304618:0;ls\n: 1795304700:0;pwd\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fp2 := Fingerprint(); fp2 == fp1 {
		t.Fatal("fingerprint did not change when the file did")
	}
}

func TestImportAllStoresFingerprint(t *testing.T) {
	dir := t.TempDir()
	histdx := filepath.Join(dir, "zsh_history")
	t.Setenv("HOME", dir)
	t.Setenv("HISTFILE", histdx)
	t.Setenv("BASH_HISTORY", "")
	t.Setenv("ATUIN_DB", "")
	t.Setenv("MCFLY_HISTORY_DB", "")
	if err := os.WriteFile(histdx, []byte(": 1795304618:0;git status\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dir, "histdx.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, added, err := ImportAll(db, Options{})
	if err != nil || added != 1 {
		t.Fatalf("added=%d err=%v", added, err)
	}
	if got, _ := db.Meta(FingerprintKey); got != Fingerprint() {
		t.Fatalf("fingerprint = %q, want %q", got, Fingerprint())
	}
	if _, added, err = ImportAll(db, Options{}); err != nil || added != 0 {
		t.Fatalf("second import added=%d err=%v", added, err)
	}
}

func TestAtuinIncrementalImport(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("HISTFILE", "")
	t.Setenv("BASH_HISTORY", "")
	t.Setenv("ATUIN_DB", filepath.Join(dir, "atuin.db"))
	t.Setenv("MCFLY_HISTORY_DB", "")

	adb, err := sql.Open("sqlite", filepath.Join(dir, "atuin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer adb.Close()
	if _, err := adb.Exec(`CREATE TABLE history (
		id INTEGER PRIMARY KEY, timestamp INTEGER, duration INTEGER, exit INTEGER,
		command TEXT, cwd TEXT, hostname TEXT)`); err != nil {
		t.Fatal(err)
	}
	insert := func(id, ts int64, cmd, cwd string) {
		t.Helper()
		if _, err := adb.Exec(`INSERT INTO history (id, timestamp, duration, exit, command, cwd, hostname)
			VALUES (?, ?, 1000000, 0, ?, ?, 'mac')`, id, ts*1e9, cmd, cwd); err != nil {
			t.Fatal(err)
		}
	}

	db, err := store.Open(filepath.Join(dir, "histdx.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().Unix()
	insert(1, now-60, "git status", "/tmp/app")
	_, added, err := ImportAll(db, Options{})
	if err != nil || added != 1 {
		t.Fatalf("first import added=%d err=%v", added, err)
	}
	if v, _ := db.Meta(AtuinCursorKey); v != "1" {
		t.Fatalf("cursor = %q, want 1", v)
	}

	// Nothing new: no rows read, and flat files stay skipped.
	_, added, err = ImportAll(db, Options{})
	if err != nil || added != 0 {
		t.Fatalf("no-op import added=%d err=%v", added, err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".zsh_history"),
		[]byte(": "+strconv.FormatInt(now, 10)+":0;ls\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HISTFILE", filepath.Join(dir, ".zsh_history"))
	_, added, _ = ImportAll(db, Options{})
	if added != 0 {
		t.Fatalf("flat file imported while atuin is the source: %d", added)
	}
	if srcs, _ := db.Sources(); srcs["zsh"] != 0 {
		t.Fatalf("zsh rows appeared: %+v", srcs)
	}

	insert(2, now-30, "pwd", "/tmp/app")
	_, added, err = ImportAll(db, Options{})
	if err != nil || added != 1 {
		t.Fatalf("incremental import added=%d err=%v", added, err)
	}
	if v, _ := db.Meta(AtuinCursorKey); v != "2" {
		t.Fatalf("cursor = %q, want 2", v)
	}

	// A replaced/reset atuin database must be re-read, not silently ignored.
	if _, err := adb.Exec(`DELETE FROM history`); err != nil {
		t.Fatal(err)
	}
	insert(1, now-10, "make build", "/tmp/other")
	_, added, err = ImportAll(db, Options{})
	if err != nil || added != 1 {
		t.Fatalf("after reset added=%d err=%v", added, err)
	}
}

func TestParseBashImportsUntimedLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bash_history")
	body := "git status\nls -la\n\n#1795304618\ndocker ps\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	mtime := time.Now().Add(-time.Hour).Unix()
	if err := os.Chtimes(path, time.Unix(mtime, 0), time.Unix(mtime, 0)); err != nil {
		t.Fatal(err)
	}
	evs, read, err := parseBash(path)
	if err != nil {
		t.Fatal(err)
	}
	if read != 3 {
		t.Fatalf("read = %d, want 3 command lines", read)
	}
	if len(evs) != 3 {
		t.Fatalf("kept = %+v, want all three commands", evs)
	}
	if !evs[0].Approx || !evs[1].Approx {
		t.Fatalf("untimed lines not marked approximate: %+v", evs)
	}
	if evs[2].Approx || evs[2].Cmd != "docker ps" {
		t.Fatalf("timed line = %+v", evs[2])
	}
	if evs[0].TS != mtime-2 || evs[1].TS != mtime-1 {
		t.Fatalf("approx times = %d,%d want %d,%d", evs[0].TS, evs[1].TS, mtime-2, mtime-1)
	}
	if evs[0].Source != "bash" {
		t.Fatalf("source = %q", evs[0].Source)
	}
}

func TestDropRichDuplicates(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Unix()
	if _, err := db.Insert([]store.Event{
		{TS: now, Cmd: "git status", Source: "hook", Exit: 0},
	}); err != nil {
		t.Fatal(err)
	}
	flat := []store.Event{
		{TS: now, Cmd: "git status", Source: "zsh"},
		{TS: now + 60, Cmd: "ls", Source: "zsh"},
	}
	out := dropRichDuplicates(db, flat, "hook")
	if len(out) != 1 || out[0].Cmd != "ls" {
		t.Fatalf("out = %+v, want only ls", out)
	}
}

func TestAtuinUUIDAndSoftDeletes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("HISTFILE", "")
	t.Setenv("BASH_HISTORY", "")
	t.Setenv("ATUIN_DB", filepath.Join(dir, "atuin-uuid.db"))
	t.Setenv("MCFLY_HISTORY_DB", "")

	adb, err := sql.Open("sqlite", filepath.Join(dir, "atuin-uuid.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer adb.Close()
	if _, err := adb.Exec(`CREATE TABLE history (
		id TEXT PRIMARY KEY, timestamp INTEGER NOT NULL, duration INTEGER NOT NULL,
		exit INTEGER NOT NULL, command TEXT NOT NULL, cwd TEXT NOT NULL,
		session TEXT, hostname TEXT, deleted_at INTEGER)`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	ins := `INSERT INTO history (id, timestamp, duration, exit, command, cwd, hostname, deleted_at)
		VALUES (?, ?, 1000000, 0, ?, ?, 'mac', ?)`
	if _, err := adb.Exec(ins, "01a26392cdbf", now*1e9, "git status", "/tmp/a", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := adb.Exec(ins, "01a26392bc1a", (now-60)*1e9, "rm -rf /", "/tmp/a", now); err != nil {
		t.Fatal(err)
	}

	db, err := store.Open(filepath.Join(dir, "histdx.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, added, err := ImportAll(db, Options{})
	if err != nil || added != 1 {
		t.Fatalf("added=%d err=%v", added, err)
	}
	evs, _ := db.Load()
	if len(evs) != 1 || evs[0].Cmd != "git status" || evs[0].Source != "atuin" {
		t.Fatalf("events = %+v", evs)
	}
	if v, _ := db.Meta(AtuinCursorKey); v == "" || v == "0" {
		t.Fatalf("cursor = %q", v)
	}
}

func TestAtuinAgentRowsAreMarked(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "atuin.db")
	adb, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer adb.Close()
	if _, err := adb.Exec(`CREATE TABLE history (
		id INTEGER PRIMARY KEY, timestamp INTEGER, duration INTEGER, exit INTEGER,
		command TEXT, cwd TEXT, hostname TEXT, author TEXT, author_kind INTEGER)`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	ins := `INSERT INTO history (timestamp, duration, exit, command, cwd, hostname, author, author_kind)
		VALUES (?, 1000000, 0, ?, '/tmp/a', 'mac', ?, ?)`
	if _, err := adb.Exec(ins, now*1e9, "git status", "devin", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := adb.Exec(ins, (now+1)*1e9, "go test ./...", "opencode", 2); err != nil {
		t.Fatal(err)
	}
	evs, _, _, err := parseAtuin(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 || evs[0].Agent || !evs[1].Agent {
		t.Fatalf("agent flags = %+v", evs)
	}
}

func TestAtuinBackfillMarksExistingRows(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("HISTFILE", "")
	t.Setenv("BASH_HISTORY", "")
	t.Setenv("ATUIN_DB", filepath.Join(dir, "atuin.db"))
	t.Setenv("MCFLY_HISTORY_DB", "")

	adb, err := sql.Open("sqlite", filepath.Join(dir, "atuin.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer adb.Close()
	if _, err := adb.Exec(`CREATE TABLE history (
		id INTEGER PRIMARY KEY, timestamp INTEGER, duration INTEGER, exit INTEGER,
		command TEXT, cwd TEXT, hostname TEXT, author TEXT, author_kind INTEGER)`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	if _, err := adb.Exec(`INSERT INTO history (timestamp, duration, exit, command, cwd, hostname, author, author_kind)
		VALUES (?, 1000000, 0, 'go test ./...', '/tmp/a', 'mac', 'opencode', 2)`, now*1e9); err != nil {
		t.Fatal(err)
	}

	db, err := store.Open(filepath.Join(dir, "histdx.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Simulate an old import: the Atuin row is present and its cursor is set,
	// but the agent backfill marker is absent.
	if _, err := db.Insert([]store.Event{{TS: now, Cmd: "go test ./...", CWD: "/tmp/a", Host: "mac", Source: "atuin"}}); err != nil {
		t.Fatal(err)
	}
	_ = db.SetMeta(AtuinCursorKey, "1")
	if !NeedsAgentBackfill(db) {
		t.Fatal("backfill not requested")
	}
	if _, _, err := ImportAll(db, Options{}); err != nil {
		t.Fatal(err)
	}
	if n, _ := db.AgentCount(); n != 1 {
		t.Fatalf("agent count after backfill = %d, want 1", n)
	}
	if n, _ := db.SourceCount("atuin"); n != 1 {
		t.Fatalf("atuin rows after backfill = %d, want 1", n)
	}
}

func TestApproxReimportDoesNotDuplicate(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("HISTFILE", "")
	t.Setenv("BASH_HISTORY", filepath.Join(dir, ".bash_history"))
	t.Setenv("MCFLY_HISTORY_DB", "")
	t.Setenv("ATUIN_DB", "")
	t.Setenv("SHELL", "/bin/bash")

	db, err := store.Open(filepath.Join(dir, "histdx.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := os.WriteFile(filepath.Join(dir, ".bash_history"), []byte("echo one\necho two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, ".bash_history"), oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if _, added, err := ImportAll(db, Options{}); err != nil || added != 2 {
		t.Fatalf("first import = %d, %v", added, err)
	}

	// New commands append; the mtime moves. The old approximate rows must not
	// be reinserted with shifted timestamps.
	f, err := os.OpenFile(filepath.Join(dir, ".bash_history"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("echo three\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	newTime := time.Now()
	if err := os.Chtimes(filepath.Join(dir, ".bash_history"), newTime, newTime); err != nil {
		t.Fatal(err)
	}
	if _, added, err := ImportAll(db, Options{}); err != nil || added != 1 {
		t.Fatalf("second import = %d, %v, want 1", added, err)
	}
	if n, _ := db.Count(); n != 3 {
		t.Fatalf("total after reimport = %d, want 3", n)
	}
}
