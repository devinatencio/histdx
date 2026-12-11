package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/devinatencio/histdx/internal/analyze"
)

func TestStreamStatsColumnsAlign(t *testing.T) {
	m := New(Options{Index: analyze.Build(nil), Theme: ThemeMono, NoAnim: true})
	m.w = 120
	base := time.Date(2026, 12, 11, 9, 0, 0, 0, time.Local)
	sessions := []*analyze.Session{
		{
			Start: base, End: base.Add(27 * time.Minute),
			Project: "histdx", ProjectKey: "histdx",
			Events: make([]*analyze.Event, 31),
		},
		{
			Start: base, End: base.Add(time.Hour + 46*time.Minute),
			Project: "histdx", ProjectKey: "histdx",
			Events: make([]*analyze.Event, 113), Fails: 5,
		},
		{
			Start: base, End: base.Add(time.Hour + 30*time.Minute),
			Project: "mixed", ProjectKey: "mixed",
			Events: make([]*analyze.Event, 1), Fails: 9,
		},
	}

	lines := make([]string, len(sessions))
	for i, s := range sessions {
		lines[i] = m.streamLine(s, false, true)
	}

	dots := func(line string) []int {
		var cols []int
		for i, r := range []rune(line) {
			if r == '·' {
				cols = append(cols, i)
			}
		}
		return cols
	}

	first := dots(lines[0])
	for i, line := range lines[1:] {
		got := dots(line)
		if len(got) < 2 {
			t.Fatalf("line %d is missing its separators: %q", i+1, line)
		}
		if got[0] != first[0] {
			t.Fatalf("duration separator misaligned: %d vs %d\n%q\n%q",
				first[0], got[0], lines[0], line)
		}
	}

	failedAt := func(line string) int {
		return strings.Index(line, "failed")
	}
	if a, b := failedAt(lines[1]), failedAt(lines[2]); a < 0 || a != b {
		t.Fatalf("failed column misaligned: %d vs %d\n%q\n%q",
			a, b, lines[1], lines[2])
	}

	for i, line := range lines {
		if got := len([]rune(line)); got > m.w {
			t.Fatalf("line %d width = %d, want <= %d: %q", i, got, m.w, line)
		}
	}
}
