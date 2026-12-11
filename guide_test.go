package main

import (
	"testing"
	"time"

	"github.com/devinatencio/histdx/internal/store"
)

func TestParseGuideTime(t *testing.T) {
	now := time.Date(2026, 12, 11, 15, 0, 0, 0, time.Local)
	cases := []struct {
		in   string
		want time.Time
	}{
		{"now", now},
		{"", now},
		{"14:30", time.Date(2026, 12, 11, 14, 30, 0, 0, time.Local)},
		{"2h ago", now.Add(-2 * time.Hour)},
		{"-30m", now.Add(-30 * time.Minute)},
		{"45m", now.Add(-45 * time.Minute)},
		{"2026-12-11 14:30", time.Date(2026, 12, 11, 14, 30, 0, 0, time.Local)},
	}
	for _, c := range cases {
		if got := parseGuideTime(c.in, now); got != c.want.Unix() {
			t.Errorf("parseGuideTime(%q) = %s, want %s", c.in,
				time.Unix(got, 0).Format("15:04"), c.want.Format("15:04"))
		}
	}
}

func TestDraftGuideKeepsIncludedSteps(t *testing.T) {
	d := store.GuideDraft{
		Name: "Install", Note: "note", StartTS: 100, EndTS: 200,
		Steps: []store.GuideDraftStep{
			{GuideStep: store.GuideStep{Cmd: "keep"}, Included: true},
			{GuideStep: store.GuideStep{Cmd: "drop"}, Included: false},
			{GuideStep: store.GuideStep{Cmd: "also keep", Note: "why", Optional: true}, Included: true},
		},
	}
	g, err := draftGuide(d)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Steps) != 2 || g.Steps[0].Cmd != "keep" || g.Steps[1].Cmd != "also keep" {
		t.Fatalf("steps = %+v", g.Steps)
	}
	if g.Source != "marker" || g.StartTS != 100 || g.EndTS != 200 {
		t.Fatalf("guide = %+v", g)
	}
	if !g.Steps[1].Optional || g.Steps[1].Note != "why" {
		t.Fatalf("step metadata lost: %+v", g.Steps[1])
	}

	d.Steps[0].Included = false
	d.Steps[2].Included = false
	if _, err := draftGuide(d); err == nil {
		t.Fatal("empty guide was allowed")
	}
}
