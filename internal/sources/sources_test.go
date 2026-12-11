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
