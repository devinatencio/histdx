package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/store"
)

func pickIndex() *analyze.Index {
	base := time.Now().Add(-2 * time.Hour).Unix()
	return analyze.Build([]store.Event{
		{ID: 1, TS: base, Cmd: "docker compose up -d", CWD: "/tmp/app", Exit: 0, Source: "test"},
		{ID: 2, TS: base + 60, Cmd: "docker compose up -d", CWD: "/tmp/app", Exit: 0, Source: "test"},
		{ID: 3, TS: base + 120, Cmd: "kubectl get pods -n prod", CWD: "/tmp/k8s", Exit: 0, Source: "test"},
		{ID: 4, TS: base + 180, Cmd: "git status", CWD: "/tmp/git", Exit: 0, Source: "test"},
		// histdx's own invocations must never be offered.
		{ID: 5, TS: base + 240, Cmd: "./histdx", CWD: "/tmp/git", Exit: 0, Source: "test"},
		{ID: 6, TS: base + 300, Cmd: "histdx doctor", CWD: "/tmp/git", Exit: 0, Source: "test"},
	})
}

func pickPress(m *PickModel, k string) {
	m.Update(tea.KeyPressMsg{Text: k})
}

func pickType(m *PickModel, s string) {
	for _, r := range s {
		m.Update(tea.KeyPressMsg{Text: string(r)})
	}
}

func TestPickRecentAndSelect(t *testing.T) {
	m := NewPick(pickIndex(), "")
	if len(m.hits) != 3 {
		t.Fatalf("recent unique = %d, want 3", len(m.hits))
	}
	// Newest first, duplicates collapsed.
	if got := m.hits[0].Ev.Cmd; got != "git status" {
		t.Fatalf("top = %q", got)
	}
	pickPress(m, "enter")
	cmd, ok := m.Result()
	if !ok || cmd != "git status" {
		t.Fatalf("selected = %q ok=%v", cmd, ok)
	}
}

func TestPickFiltersAndMoves(t *testing.T) {
	m := NewPick(pickIndex(), "")
	pickType(m, "docker")
	if len(m.hits) != 1 {
		t.Fatalf("hits = %d, want 1 after collapse", len(m.hits))
	}
	pickPress(m, "enter")
	if cmd, ok := m.Result(); !ok || cmd != "docker compose up -d" {
		t.Fatalf("selected = %q ok=%v", cmd, ok)
	}

	m = NewPick(pickIndex(), "")
	pickPress(m, "down")
	pickPress(m, "enter")
	if cmd, _ := m.Result(); cmd != "kubectl get pods -n prod" {
		t.Fatalf("second row = %q", cmd)
	}
}

func TestPickSeededQuery(t *testing.T) {
	m := NewPick(pickIndex(), "kube")
	if len(m.hits) == 0 || !strings.Contains(m.hits[0].Ev.Cmd, "kubectl") {
		t.Fatalf("seeded query hits = %+v", m.hits)
	}
}

func TestPickCancel(t *testing.T) {
	m := NewPick(pickIndex(), "")
	pickPress(m, "esc")
	if cmd, ok := m.Result(); ok || cmd != "" {
		t.Fatalf("cancel returned %q ok=%v", cmd, ok)
	}
}

func TestPickEmptyQueryBackspace(t *testing.T) {
	m := NewPick(pickIndex(), "docker")
	m.Update(tea.KeyPressMsg{Text: "ctrl+u"}) // no-op unless the key string matches
	m.query = "docker"
	pickPress(m, "backspace")
	if m.query != "docke" {
		t.Fatalf("query = %q", m.query)
	}
	if len(m.hits) == 0 {
		t.Fatal("backspace lost all hits")
	}
}

func TestPickHidesHistCommands(t *testing.T) {
	m := NewPick(pickIndex(), "")
	for _, h := range m.hits {
		if isHistCommand(h.Ev.Cmd) {
			t.Fatalf("histdx command offered: %q", h.Ev.Cmd)
		}
	}
	m = NewPick(pickIndex(), "histdx")
	if len(m.hits) != 0 {
		t.Fatalf("query histdx returned %d hits, want 0", len(m.hits))
	}
}

func TestPickPageKeys(t *testing.T) {
	m := NewPick(pickIndex(), "")
	m.h = 32
	pickPress(m, "pgdown")
	if m.idx != len(m.hits)-1 {
		t.Fatalf("pgdown = %d, want last %d", m.idx, len(m.hits)-1)
	}
	pickPress(m, "pgup")
	if m.idx != 0 {
		t.Fatalf("pgup = %d, want 0", m.idx)
	}
}
