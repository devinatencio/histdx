package sources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hist/internal/store"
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

func TestParseZshSkipsUntimed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history")
	body := "brew install starship\ngit status\n: 1795304618:0;ls\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	evs, _, err := parseZsh(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 || evs[0].Cmd != "ls" {
		t.Fatalf("got %+v, want only the timed entry", evs)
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
	hist := filepath.Join(dir, "zsh_history")
	t.Setenv("HOME", dir)
	t.Setenv("HISTFILE", hist)
	t.Setenv("BASH_HISTORY", "")
	t.Setenv("ATUIN_DB", "")
	t.Setenv("MCFLY_HISTORY_DB", "")
	if err := os.WriteFile(hist, []byte(": 1795304618:0;ls\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fp1 := Fingerprint()
	if fp1 == "" {
		t.Fatal("empty fingerprint with a history file present")
	}
	if err := os.WriteFile(hist, []byte(": 1795304618:0;ls\n: 1795304700:0;pwd\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if fp2 := Fingerprint(); fp2 == fp1 {
		t.Fatal("fingerprint did not change when the file did")
	}
}

func TestImportAllStoresFingerprint(t *testing.T) {
	dir := t.TempDir()
	hist := filepath.Join(dir, "zsh_history")
	t.Setenv("HOME", dir)
	t.Setenv("HISTFILE", hist)
	t.Setenv("BASH_HISTORY", "")
	t.Setenv("ATUIN_DB", "")
	t.Setenv("MCFLY_HISTORY_DB", "")
	if err := os.WriteFile(hist, []byte(": 1795304618:0;git status\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dir, "hist.db"))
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
