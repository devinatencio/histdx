package tui

import (
	"testing"
	"time"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/store"
)

func pagingIndex(t *testing.T, n int) *analyze.Index {
	t.Helper()
	base := time.Now().Add(-2 * time.Hour).Unix()
	evs := make([]store.Event, 0, n)
	for i := 0; i < n; i++ {
		evs = append(evs, store.Event{
			ID: int64(i + 1), TS: base + int64(i), Cmd: "echo " + string(rune('a'+i%26)),
			CWD: "/tmp/app", Source: "test",
		})
	}
	return analyze.Build(evs)
}

func TestPageKeysMoveFamilyList(t *testing.T) {
	ix := pagingIndex(t, 60)
	m := New(Options{Index: ix})
	m.mode = ModeFamily
	m.fam = ix.Events
	m.listIdx, m.listScroll = 0, 0
	m.keyFamily("pgdown")
	if m.listIdx != m.listHeight() {
		t.Fatalf("pgdown = %d, want %d", m.listIdx, m.listHeight())
	}
	m.keyFamily("pgup")
	if m.listIdx != 0 {
		t.Fatalf("pgup = %d, want 0", m.listIdx)
	}
	m.keyFamily("pgdown")
	m.keyFamily("pgdown")
	if m.listIdx != 2*m.listHeight() {
		t.Fatalf("pgdown twice = %d, want %d", m.listIdx, 2*m.listHeight())
	}
	m.keyFamily("pgdown")
	if m.listIdx != 59 {
		t.Fatalf("pgdown to end = %d, want 59", m.listIdx)
	}
}
