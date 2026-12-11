package secrets

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/devinatencio/histdx/internal/capture"
	"github.com/devinatencio/histdx/internal/store"
)

func TestScanAndApplyStoredSpoolAndSources(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HISTDX_DATA_DIR", dir)
	t.Setenv("HOME", dir)
	t.Setenv("BASH_HISTORY", "")
	t.Setenv("ATUIN_DB", "")
	t.Setenv("MCFLY_HISTORY_DB", "")

	dbPath := filepath.Join(dir, "histdx.db")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().Unix()
	if _, err := db.Insert([]store.Event{
		{TS: now, Cmd: "export AWS_SECRET_ACCESS_KEY=abc123supersecret", CWD: "/a", Source: "zsh"},
		{TS: now + 1, Cmd: "echo " + strings.Repeat("x", 4500), CWD: "/a", Source: "zsh"},
	}); err != nil {
		t.Fatal(err)
	}

	spool := capture.Path()
	if err := os.MkdirAll(filepath.Dir(spool), 0o700); err != nil {
		t.Fatal(err)
	}
	rawSpool := capture.Format(capture.Record{TS: now + 1, Cmd: "mysql -phunter2 -u root app"}) + "\n"
	if err := os.WriteFile(spool, []byte(rawSpool), 0o600); err != nil {
		t.Fatal(err)
	}

	zsh := filepath.Join(dir, ".zsh_history")
	if err := os.WriteFile(zsh, []byte(": "+strconv.FormatInt(now, 10)+":0;export DB_PASS=zshpassword\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HISTFILE", zsh)

	rep, err := Scan(db, Options{IncludeSources: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Stored.Changed != 1 {
		t.Fatalf("stored changed = %d, want 1", rep.Stored.Changed)
	}
	if rep.Spool.Changed != 1 {
		t.Fatalf("spool changed = %d, want 1", rep.Spool.Changed)
	}
	var zshStats *SourceStats
	for i := range rep.Sources {
		if rep.Sources[i].Name == "zsh" {
			zshStats = &rep.Sources[i]
		}
	}
	if zshStats == nil || zshStats.Changed != 1 {
		t.Fatalf("zsh stats = %+v", zshStats)
	}
	for _, f := range rep.Findings {
		if strings.Contains(f.Preview, "supersecret") || strings.Contains(f.Preview, "hunter2") || strings.Contains(f.Preview, "zshpassword") {
			t.Fatalf("raw secret in preview: %+v", f)
		}
		if strings.Contains(f.Context, "supersecret") || strings.Contains(f.Context, "hunter2") || strings.Contains(f.Context, "zshpassword") {
			t.Fatalf("raw secret in context: %+v", f)
		}
	}

	peekRep, err := Scan(db, Options{IncludeSources: true, Peek: true})
	if err != nil {
		t.Fatal(err)
	}
	var aws *Finding
	for i := range peekRep.Findings {
		f := &peekRep.Findings[i]
		if len(f.Secrets) > 0 && f.Secrets[0].Rule == "credential-assignment" {
			aws = f
			break
		}
	}
	if aws == nil || len(aws.Secrets) != 1 {
		t.Fatalf("no credential finding for --peek: %+v", peekRep.Findings)
	}
	if aws.Secrets[0].Peek != "abc…ret" {
		t.Fatalf("peek = %q, want abc…ret", aws.Secrets[0].Peek)
	}
	if strings.Contains(aws.Context, "abc123supersecret") {
		t.Fatalf("raw secret in peek context: %+v", aws)
	}

	rep, err = Apply(db, Options{IncludeSources: true})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Applied || rep.Backup == "" {
		t.Fatalf("apply report = %+v", rep)
	}
	if fi, err := os.Stat(rep.Backup); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("backup = %q err=%v", rep.Backup, err)
	}

	evs, _ := db.Load()
	if len(evs) != 3 {
		t.Fatalf("events = %d, want 3 (two old, one from the spool)", len(evs))
	}
	for _, e := range evs {
		if strings.Contains(e.Cmd, "supersecret") || strings.Contains(e.Cmd, "hunter2") {
			t.Fatalf("stored secret after apply: %+v", e)
		}
		if !e.Redacted {
			t.Fatalf("event not marked redacted: %+v", e)
		}
	}
	if fi, err := os.Stat(spool); err != nil || fi.Size() != 0 {
		t.Fatalf("spool not purged: %v", err)
	}
	if _, err := os.Stat(capture.OldPath()); !os.IsNotExist(err) {
		t.Fatal("rotated spool still exists after apply")
	}
	if b, err := os.ReadFile(zsh); err != nil || !strings.Contains(string(b), "zshpassword") {
		t.Fatalf("external source was modified: %q %v", b, err)
	}
	if v, _ := db.Meta(store.ScrubVersionKey); v != strconv.Itoa(Version) {
		t.Fatalf("scan version = %q, want %d", v, Version)
	}

	// After apply the stored and spool areas are clean; the external source is
	// still reported because histdx does not own it.
	rep, err = Scan(db, Options{IncludeSources: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Stored.Changed != 0 || rep.Spool.Changed != 0 {
		t.Fatalf("stored/spool still dirty: %+v", rep)
	}
	if len(rep.Sources) != 1 || rep.Sources[0].Changed != 1 {
		t.Fatalf("source report = %+v", rep.Sources)
	}
}
