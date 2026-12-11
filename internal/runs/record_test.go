package runs

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devinatencio/histdx/internal/store"
)

func TestRecord(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	start := time.Now().Add(-1500 * time.Millisecond)
	if err := Record(db, `docker run -e API_KEY=sk-proj-abcdefghijklmnop alpine`, "/tmp/app", start, 0); err != nil {
		t.Fatal(err)
	}
	evs, err := db.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 {
		t.Fatalf("stored %d events", len(evs))
	}
	e := evs[0]
	if e.Source != "histdx" {
		t.Fatalf("source = %q", e.Source)
	}
	if e.CWD != "/tmp/app" || e.Exit != 0 {
		t.Fatalf("fields = %+v", e)
	}
	if e.DurationMS < 1000 {
		t.Fatalf("duration = %dms", e.DurationMS)
	}
	if strings.Contains(e.Cmd, "sk-proj") || !e.Redacted {
		t.Fatalf("secret not redacted: %q", e.Cmd)
	}
	if e.TS != start.Unix() {
		t.Fatalf("ts = %d, want %d", e.TS, start.Unix())
	}
}

func TestRecordDefaults(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Empty cwd falls back to the process directory; invalid exit becomes unknown.
	if err := Record(db, "ls", "", time.Time{}, 999); err != nil {
		t.Fatal(err)
	}
	evs, _ := db.Load()
	if len(evs) != 1 {
		t.Fatalf("stored %d", len(evs))
	}
	if evs[0].CWD == "" || !filepath.IsAbs(evs[0].CWD) {
		t.Fatalf("cwd = %q", evs[0].CWD)
	}
	if evs[0].Exit != -1 {
		t.Fatalf("exit = %d, want -1", evs[0].Exit)
	}
	if evs[0].DurationMS < 0 {
		t.Fatalf("duration = %d", evs[0].DurationMS)
	}
}
