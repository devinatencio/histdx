package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/store"
)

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
