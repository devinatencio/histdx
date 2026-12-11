package store

import (
	"testing"
	"time"
)

func TestInsertIsIdempotentAndLoadsOrdered(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	now := time.Now().Unix()
	evs := []Event{
		{TS: now, Cmd: "git status", CWD: "/a", Exit: 0, DurationMS: 12, Source: "test"},
		{TS: now - 60, Cmd: "make build", CWD: "/a", Exit: 1, DurationMS: 900, Source: "test"},
	}
	n, err := db.Insert(evs)
	if err != nil || n != 2 {
		t.Fatalf("insert n=%d err=%v", n, err)
	}
	// Same events again must not duplicate.
	if n, err = db.Insert(evs); err != nil || n != 0 {
		t.Fatalf("second insert n=%d err=%v, want 0", n, err)
	}
	got, err := db.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("loaded %d", len(got))
	}
	if got[0].Cmd != "make build" {
		t.Fatalf("not ordered by time: %q first", got[0].Cmd)
	}
	if got[1].Exit != 0 || got[1].DurationMS != 12 {
		t.Fatalf("roundtrip lost fields: %+v", got[1])
	}
}

func TestSources(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Unix()
	db.Insert([]Event{
		{TS: now, Cmd: "a", Source: "zsh"},
		{TS: now + 1, Cmd: "b", Source: "zsh"},
		{TS: now + 2, Cmd: "c", Source: "atuin"},
	})
	srcs, err := db.Sources()
	if err != nil {
		t.Fatal(err)
	}
	if srcs["zsh"] != 2 || srcs["atuin"] != 1 {
		t.Fatalf("sources = %+v", srcs)
	}
}
