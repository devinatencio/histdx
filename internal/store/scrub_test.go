package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func scrubSecret(s string) (string, bool) {
	if !strings.Contains(s, "secret") {
		return s, false
	}
	return strings.ReplaceAll(s, "secret", "[redacted]"), true
}

func scrubTokenValue(s string) (string, bool) {
	if !strings.HasPrefix(s, "token=") {
		return s, false
	}
	return "token=[redacted]", true
}

func TestScrubTextScanDoesNotWrite(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Unix()
	if _, err := db.Insert([]Event{{TS: now, Cmd: "export TOKEN=secret", CWD: "/a", Source: "zsh"}}); err != nil {
		t.Fatal(err)
	}
	hits, stats, err := db.ScrubText(scrubSecret, false)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Scanned != 1 || stats.Changed != 1 || len(hits) != 1 {
		t.Fatalf("stats = %+v hits = %d", stats, len(hits))
	}
	evs, _ := db.Load()
	if evs[0].Cmd != "export TOKEN=secret" || evs[0].Redacted {
		t.Fatalf("scan modified the database: %+v", evs[0])
	}
}

func TestScrubTextAppliesAndRekeys(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Unix()
	if _, err := db.Insert([]Event{{TS: now, Cmd: "export TOKEN=secret", CWD: "/a", Source: "zsh"}}); err != nil {
		t.Fatal(err)
	}
	if _, stats, err := db.ScrubText(scrubSecret, true); err != nil {
		t.Fatal(err)
	} else if stats.Changed != 1 || stats.Dropped != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	evs, _ := db.Load()
	if evs[0].Cmd != "export TOKEN=[redacted]" || !evs[0].Redacted {
		t.Fatalf("event not scrubbed: %+v", evs[0])
	}
	// The dedupe key was re-keyed, so importing the scrubbed command again is
	// still idempotent.
	added, err := db.Insert([]Event{{TS: now, Cmd: evs[0].Cmd, CWD: "/a", Source: "zsh"}})
	if err != nil || added != 0 {
		t.Fatalf("reimport added=%d err=%v, want 0", added, err)
	}
}

func TestScrubTextDedupesCollapsedCommands(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Unix()
	if _, err := db.Insert([]Event{
		{TS: now, Cmd: "token=one", CWD: "/a", Source: "zsh"},
		{TS: now, Cmd: "token=two", CWD: "/a", Source: "zsh"},
	}); err != nil {
		t.Fatal(err)
	}
	_, stats, err := db.ScrubText(scrubTokenValue, true)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Changed != 2 || stats.Dropped != 1 {
		t.Fatalf("stats = %+v, want 2 changed and 1 dropped", stats)
	}
	evs, _ := db.Load()
	if len(evs) != 1 || evs[0].Cmd != "token=[redacted]" {
		t.Fatalf("events = %+v", evs)
	}
}

func TestScrubTextKeepsApproxIdentity(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Unix()
	if _, err := db.Insert([]Event{{
		TS: now, Cmd: "export TOKEN=secret", CWD: "/a", Source: "zsh",
		Approx: true, ApproxOcc: 3,
	}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.ScrubText(scrubSecret, true); err != nil {
		t.Fatal(err)
	}
	evs, _ := db.Load()
	if evs[0].ApproxOcc != 3 {
		t.Fatalf("approx occurrence lost: %+v", evs[0])
	}
	added, err := db.Insert([]Event{{
		TS: now, Cmd: "export TOKEN=[redacted]", CWD: "/a", Source: "zsh",
		Approx: true, ApproxOcc: 3,
	}})
	if err != nil || added != 0 {
		t.Fatalf("approx reimport added=%d err=%v, want 0", added, err)
	}
}

func TestScrubTextKeepsLegacyApproxRepeats(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Unix()
	if _, err := db.Insert([]Event{
		{TS: now, Cmd: "token=one", CWD: "/a", Source: "zsh", Approx: true, ApproxOcc: 1},
		{TS: now, Cmd: "token=two", CWD: "/a", Source: "zsh", Approx: true, ApproxOcc: 2},
	}); err != nil {
		t.Fatal(err)
	}
	// Simulate rows written before approx_occ was stored: the old dedupe hash
	// still carries the occurrence.
	if _, err := db.sql.Exec(`UPDATE events SET approx_occ = 0`); err != nil {
		t.Fatal(err)
	}
	_, stats, err := db.ScrubText(scrubTokenValue, true)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Changed != 2 || stats.Dropped != 0 {
		t.Fatalf("stats = %+v, want 2 changed and no drops", stats)
	}
	evs, _ := db.Load()
	if len(evs) != 2 {
		t.Fatalf("legacy approx repeats collapsed: %+v", evs)
	}
}

func TestScrubTextUpdatesLabelsAndGuides(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveLabel(Label{Name: "deploy", Signature: "export TOKEN=secret", Template: "deploy secret"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveGuide(Guide{
		Name: "setup",
		Note: "uses secret",
		Steps: []GuideStep{
			{Cmd: "export TOKEN=secret", Note: "secret note"},
		},
	}, false); err != nil {
		t.Fatal(err)
	}
	_, stats, err := db.ScrubText(scrubSecret, true)
	if err != nil {
		t.Fatal(err)
	}
	if stats.Changed != 5 || stats.Skipped != 0 {
		t.Fatalf("stats = %+v, want 5 changes", stats)
	}
	labels, _ := db.Labels()
	if strings.Contains(labels[0].Signature, "secret") || strings.Contains(labels[0].Template, "secret") {
		t.Fatalf("label not scrubbed: %+v", labels[0])
	}
	g, err := db.Guide("setup")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(g.Note, "secret") || strings.Contains(g.Steps[0].Cmd, "secret") || strings.Contains(g.Steps[0].Note, "secret") {
		t.Fatalf("guide not scrubbed: %+v", g)
	}
}

func TestBackupCreatesPrivateCopy(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "histdx.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Insert([]Event{{TS: time.Now().Unix(), Cmd: "ls", Source: "zsh"}}); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, "backup.db")
	if err := db.Backup(backup); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(backup)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("backup mode = %o", fi.Mode().Perm())
	}
	copyDB, err := Open(backup)
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	if n, err := copyDB.Count(); err != nil || n != 1 {
		t.Fatalf("backup count = %d err = %v", n, err)
	}
	if err := db.Backup(backup); err == nil {
		t.Fatal("second backup overwrote an existing file")
	}
}
