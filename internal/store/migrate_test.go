package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// seedLegacy writes a hist.db with one event and a capture spool at old.
func seedLegacy(t *testing.T, old string) {
	t.Helper()
	if err := os.MkdirAll(old, 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := Open(filepath.Join(old, "hist.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Insert([]Event{{TS: 1700000000, Cmd: "git status", CWD: "/a", Source: "zsh"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "capture.log"), []byte("spool line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateLegacyMovesDirectory(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HISTDX_DATA_DIR", "")
	t.Setenv("HIST_DATA_DIR", "")

	old := legacyDataDir()
	seedLegacy(t, old)

	cur, err := MigrateLegacy()
	if err != nil {
		t.Fatal(err)
	}
	if cur != DefaultDataDir() {
		t.Fatalf("migrated into %q, want %q", cur, DefaultDataDir())
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("legacy dir still present: %v", err)
	}
	db, err := Open(filepath.Join(cur, "histdx.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	evs, err := db.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 || evs[0].Cmd != "git status" {
		t.Fatalf("events after migration = %+v", evs)
	}
	spool, err := os.ReadFile(filepath.Join(cur, "capture.log"))
	if err != nil || !strings.Contains(string(spool), "spool line") {
		t.Fatalf("spool after migration = %q, %v", spool, err)
	}

	// Running again must be a no-op.
	if _, err := MigrateLegacy(); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateLegacyMergesIntoExistingDir(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("HISTDX_DATA_DIR", "")
	t.Setenv("HIST_DATA_DIR", "")

	old := legacyDataDir()
	seedLegacy(t, old)
	cur := DefaultDataDir()
	if err := os.MkdirAll(cur, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cur, "capture.log"), []byte("existing\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := MigrateLegacy(); err != nil {
		t.Fatal(err)
	}
	spool, err := os.ReadFile(filepath.Join(cur, "capture.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(spool), "existing") || !strings.Contains(string(spool), "spool line") {
		t.Fatalf("spools not merged: %q", spool)
	}
	db, err := Open(filepath.Join(cur, "histdx.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if evs, err := db.Load(); err != nil || len(evs) != 1 {
		t.Fatalf("events after merge = %d, %v", len(evs), err)
	}
}

func TestMigrateLegacyHonoursDataDirOverride(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("HISTDX_DATA_DIR", dir)
	t.Setenv("HIST_DATA_DIR", "")

	old := legacyDataDir()
	seedLegacy(t, old)
	if got, err := MigrateLegacy(); err != nil || got != "" {
		t.Fatalf("migration ran with override: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(old, "hist.db")); err != nil {
		t.Fatalf("legacy db touched: %v", err)
	}
}
