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

func TestFlatDuplicates(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Unix()
	if _, err := db.Insert([]Event{
		{TS: now, Cmd: "git status", CWD: "/tmp", Source: "hook", Exit: 0},
		{TS: now, Cmd: "git status", Source: "zsh", Exit: -1},
		{TS: now + 60, Cmd: "ls", Source: "zsh", Exit: -1},
	}); err != nil {
		t.Fatal(err)
	}
	n, err := db.CountFlatDuplicates()
	if err != nil || n != 1 {
		t.Fatalf("count = %d err=%v", n, err)
	}
	removed, err := db.DeleteFlatDuplicates()
	if err != nil || removed != 1 {
		t.Fatalf("removed = %d err=%v", removed, err)
	}
	evs, _ := db.Load()
	if len(evs) != 2 {
		t.Fatalf("remaining = %d, want 2", len(evs))
	}
	for _, e := range evs {
		if e.Cmd == "git status" && e.Source != "hook" {
			t.Fatalf("kept the wrong copy: %+v", e)
		}
	}
}

func TestHookDuplicates(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Unix()
	if _, err := db.Insert([]Event{
		{TS: now, Cmd: "du -sh", CWD: "/tmp", Source: "atuin", Exit: 0},
		{TS: now, Cmd: "du -sh", CWD: "/tmp", Source: "hook", Exit: 0},
		{TS: now + 60, Cmd: "ls", CWD: "/tmp", Source: "hook", Exit: 0},
	}); err != nil {
		t.Fatal(err)
	}
	n, err := db.CountHookDuplicates()
	if err != nil || n != 1 {
		t.Fatalf("count = %d err=%v", n, err)
	}
	if removed, err := db.DeleteHookDuplicates(); err != nil || removed != 1 {
		t.Fatalf("removed = %d err=%v", removed, err)
	}
	evs, _ := db.Load()
	if len(evs) != 2 {
		t.Fatalf("remaining = %d", len(evs))
	}
	for _, e := range evs {
		if e.Cmd == "du -sh" && e.Source != "atuin" {
			t.Fatalf("kept the wrong copy: %+v", e)
		}
	}
}

func TestIngestHookSkipsAtuin(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Unix()
	if _, err := db.Insert([]Event{
		{TS: now, Cmd: "git status", Source: "atuin", Exit: 0},
	}); err != nil {
		t.Fatal(err)
	}
	added, err := db.IngestHook([]Event{
		{TS: now, Cmd: "git status", Source: "hook", Exit: 0},
	})
	if err != nil || added != 0 {
		t.Fatalf("added = %d err=%v", added, err)
	}
	if n, _ := db.SourceCount("hook"); n != 0 {
		t.Fatalf("hook rows = %d, want 0", n)
	}
}

func TestAgentEventsAreStoredButHidden(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Unix()
	if _, err := db.Insert([]Event{
		{TS: now, Cmd: "git status", CWD: "/me", Source: "atuin"},
		{TS: now + 1, Cmd: "go test ./...", CWD: "/me", Source: "atuin", Agent: true},
	}); err != nil {
		t.Fatal(err)
	}
	all, err := db.Load()
	if err != nil || len(all) != 2 {
		t.Fatalf("Load = %d events, %v", len(all), err)
	}
	if !all[1].Agent {
		t.Fatal("agent flag was not persisted")
	}
	user, err := db.LoadUser()
	if err != nil || len(user) != 1 || user[0].Cmd != "git status" {
		t.Fatalf("LoadUser = %+v, %v", user, err)
	}
	if n, _ := db.AgentCount(); n != 1 {
		t.Fatalf("AgentCount = %d, want 1", n)
	}
}

func TestApproxEventsRoundTrip(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().Unix()
	if _, err := db.Insert([]Event{
		{TS: now, Cmd: "git status", Source: "bash", Approx: true},
	}); err != nil {
		t.Fatal(err)
	}
	evs, err := db.Load()
	if err != nil || len(evs) != 1 || !evs[0].Approx {
		t.Fatalf("Load = %+v, %v", evs, err)
	}
	if n, _ := db.ApproxCount(); n != 1 {
		t.Fatalf("ApproxCount = %d", n)
	}
}

func TestApproxDedupeIgnoresShiftingTimestamps(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	first := Event{TS: 100, Cmd: "ls", Source: "bash", Approx: true, ApproxOcc: 1}
	if n, err := db.Insert([]Event{first}); err != nil || n != 1 {
		t.Fatalf("first insert = %d, %v", n, err)
	}
	// A reimport with a newer mtime would shift TS; the occurrence identity
	// keeps it from becoming a duplicate.
	shifted := first
	shifted.TS = 200
	if n, err := db.Insert([]Event{shifted}); err != nil || n != 0 {
		t.Fatalf("shifted reimport = %d, %v, want 0", n, err)
	}
	second := first
	second.TS = 201
	second.ApproxOcc = 2
	if n, err := db.Insert([]Event{second}); err != nil || n != 1 {
		t.Fatalf("second occurrence = %d, %v, want 1", n, err)
	}
	if n, err := db.ApproxCount(); err != nil || n != 2 {
		t.Fatalf("approx count = %d, %v", n, err)
	}
	if n, err := db.DeleteApprox(); err != nil || n != 2 {
		t.Fatalf("delete approx = %d, %v", n, err)
	}
	if n, _ := db.ApproxCount(); n != 0 {
		t.Fatalf("approx survived delete: %d", n)
	}
}
