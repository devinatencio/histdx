package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/store"
)

func TestRowLineHasFixedWidth(t *testing.T) {
	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.Local)
	ix := analyze.Build([]store.Event{{
		ID: 1, TS: base.Unix(), Cmd: "ls", CWD: "/tmp/app", Source: "test",
	}})
	m := New(Options{Index: ix, Theme: ThemeMono, NoAnim: true})
	row := m.rowLine(ix.Events[0], false, true, 120, 10, false)
	if got := lipgloss.Width(row); got != 120 {
		t.Fatalf("row width = %d, want 120: %q", got, row)
	}
}

func TestRowLineFlattensMultilineCommands(t *testing.T) {
	now := time.Now()
	cmd := "scp app.rpm web01:/tmp/\nssh web01 'sudo dnf install -y /tmp/app.rpm'"
	ix := analyze.Build([]store.Event{{
		ID: 1, TS: now.Unix(), Cmd: cmd, CWD: "/tmp/app", Source: "test",
	}})
	m := New(Options{Index: ix, Theme: ThemeMono, NoAnim: true})
	row := m.rowLine(ix.Events[0], false, true, 120, 1, false)
	if strings.Contains(row, "\n") {
		t.Fatalf("row contains a newline: %q", row)
	}
	if !strings.Contains(row, "↵") {
		t.Fatalf("row lost the command continuation marker: %q", row)
	}
	if lipgloss.Width(row) > 120 {
		t.Fatalf("row is %d cells, want <= 120: %q", lipgloss.Width(row), row)
	}
}

func TestDayPanelWideStacksWhereUnderTools(t *testing.T) {
	now := time.Now()
	ix := analyze.Build([]store.Event{{
		ID: 1, TS: now.Unix(), Cmd: "git status", CWD: "/tmp/app", Source: "test",
	}})
	m := New(Options{Index: ix, Theme: ThemeMono, NoAnim: true})
	m.sel = now
	m.w = 180
	m.h = 40
	lines := m.dayPanelWide()
	topRow, whereRow, recentRow := -1, -1, -1
	for i, line := range lines {
		if strings.Contains(line, "TOP TOOLS") {
			topRow = i
		}
		if strings.Contains(line, "WHERE") {
			whereRow = i
		}
		if strings.Contains(line, "RECENT") {
			recentRow = i
		}
	}
	if topRow < 0 || recentRow != topRow {
		t.Fatalf("TOP TOOLS and RECENT should share a row (top=%d recent=%d): %+v", topRow, recentRow, lines)
	}
	if whereRow <= topRow {
		t.Fatalf("WHERE should sit below TOP TOOLS (top=%d where=%d): %+v", topRow, whereRow, lines)
	}
}

func TestDayPanelWideInsetsContentByTenPercent(t *testing.T) {
	now := time.Now()
	ix := analyze.Build([]store.Event{{
		ID: 1, TS: now.Unix(), Cmd: "git status", CWD: "/tmp/app", Source: "test",
	}})
	m := New(Options{Index: ix, Theme: ThemeMono, NoAnim: true})
	m.sel = now
	m.w = 200
	m.h = 40
	lines := m.dayPanelWide()
	for _, line := range lines {
		if !strings.Contains(line, "TOP TOOLS") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent < 18 || indent > 22 {
			t.Fatalf("wide panel indent = %d, want about 10%% of 200: %+v", indent, lines)
		}
		return
	}
	t.Fatalf("wide panel did not render TOP TOOLS: %+v", lines)
}

func TestDayPanelWideRecentStartsNearFortyFivePercent(t *testing.T) {
	now := time.Now()
	ix := analyze.Build([]store.Event{{
		ID: 1, TS: now.Unix(), Cmd: "git status", CWD: "/tmp/app", Source: "test",
	}})
	m := New(Options{Index: ix, Theme: ThemeMono, NoAnim: true})
	m.sel = now
	m.w = 200
	m.h = 40
	for _, line := range m.dayPanelWide() {
		if col := strings.Index(line, "RECENT"); col >= 0 {
			if col < 88 || col > 92 {
				t.Fatalf("RECENT starts at %d, want about 45%% of 200: %+v", col, line)
			}
			return
		}
	}
	t.Fatal("wide panel did not render RECENT")
}

func TestDayPanelWideFillsPanelBudgetWithRecent(t *testing.T) {
	now := time.Now()
	var evs []store.Event
	for i := 0; i < 40; i++ {
		evs = append(evs, store.Event{
			ID: int64(i + 1), TS: now.Unix() + int64(i),
			Cmd: fmt.Sprintf("run-%d", i), CWD: "/tmp/app", Source: "test",
		})
	}
	ix := analyze.Build(evs)
	m := New(Options{Index: ix, Theme: ThemeMono, NoAnim: true})
	m.sel = now
	m.w = 200
	m.h = 50
	m.panelRows = 30

	recent := 0
	for _, line := range m.dayPanelWide() {
		if strings.Contains(line, ":") { // every recent row has HH:MM
			recent++
		}
	}
	if recent < 20 {
		t.Fatalf("recent rows = %d, want the frame budget used", recent)
	}
}

func TestDayPanelWideAlignsToolCounts(t *testing.T) {
	now := time.Now()
	var evs []store.Event
	id := int64(1)
	add := func(cmd string, n int) {
		for i := 0; i < n; i++ {
			evs = append(evs, store.Event{ID: id, TS: now.Unix() + id, Cmd: cmd, CWD: "/tmp/app", Source: "test"})
			id++
		}
	}
	add("ls", 9)
	add("git status", 5)
	add("cd /tmp/app", 2)
	ix := analyze.Build(evs)
	m := New(Options{Index: ix, Theme: ThemeMono, NoAnim: true})
	m.sel = now
	m.w = 180
	m.h = 40

	var rows []string
	for _, line := range m.dayPanelWide() {
		line = strings.TrimLeft(line, " ")
		if strings.HasPrefix(line, "ls ") || strings.HasPrefix(line, "git ") || strings.HasPrefix(line, "cd ") {
			rows = append(rows, line)
		}
	}
	if len(rows) != 3 {
		t.Fatalf("tool rows = %d, want 3: %+v", len(rows), rows)
	}
	column := func(row string) int {
		runes := []rune(strings.TrimRight(clip(row, 34), " "))
		for i := len(runes) - 1; i >= 0; i-- {
			if runes[i] == ' ' {
				return i
			}
		}
		return -1
	}
	want := column(rows[0])
	for _, row := range rows[1:] {
		if got := column(row); got != want {
			t.Fatalf("tool counts are not aligned: %q vs %q (columns %d/%d)", rows[0], row, want, got)
		}
	}
}

func TestDayPanelWideUsesAvailableWidthForRecent(t *testing.T) {
	long := strings.Repeat("x", 60) + "TAILMARK"
	now := time.Now()
	ix := analyze.Build([]store.Event{{
		ID: 1, TS: now.Unix(), Cmd: long, CWD: "/tmp/app", Source: "test",
	}})
	m := New(Options{Index: ix, NoAnim: true})
	m.sel = now
	m.h = 40

	for _, width := range []int{80, 180} {
		m.w = width
		lines := m.dayPanelWide()
		if got := strings.Join(lines, "\n"); !strings.Contains(got, "TAILMARK") {
			t.Fatalf("width %d clipped the recent command:\n%s", width, got)
		}
	}
}
