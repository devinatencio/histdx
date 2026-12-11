package tui

import (
	"image/color"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/store"
)

func clearColorEnv(t *testing.T) {
	t.Helper()
	t.Setenv("NO_COLOR", "")
	t.Setenv("CLICOLOR", "")
	t.Setenv("TERM", "xterm-256color")
}

func TestParseTheme(t *testing.T) {
	cases := map[string]ThemeMode{
		"":      ThemeAuto,
		"auto":  ThemeAuto,
		"dark":  ThemeDark,
		"LIGHT": ThemeLight,
		"mono":  ThemeMono,
		"off":   ThemeMono,
	}
	for in, want := range cases {
		got, err := ParseTheme(in)
		if err != nil || got != want {
			t.Fatalf("ParseTheme(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := ParseTheme("solarized"); err == nil {
		t.Fatal("unknown theme was accepted")
	}
}

func TestLightAndDarkThemesDiffer(t *testing.T) {
	clearColorEnv(t)
	dark := NewTheme(ThemeDark, true)
	light := NewTheme(ThemeLight, true)
	if dark.Mono || light.Mono {
		t.Fatal("palettes unexpectedly mono")
	}
	if dark.Text.Render("text") == light.Text.Render("text") {
		t.Fatal("light and dark text styles are identical")
	}
	if dark.ramp[0] == light.ramp[0] {
		t.Fatal("light and dark heatmap ramps are identical")
	}
}

func TestAutoThemeUsesBackgroundDetection(t *testing.T) {
	clearColorEnv(t)
	ix := analyze.Build([]store.Event{{ID: 1, TS: time.Now().Unix(), Cmd: "git status", Source: "test"}})
	m := New(Options{Index: ix, Theme: ThemeAuto, NoAnim: true})
	darkText := m.th.Text.Render("text")
	m.Update(tea.BackgroundColorMsg{Color: color.RGBA{R: 255, G: 255, B: 255, A: 255}})
	lightText := m.th.Text.Render("text")
	if darkText == lightText {
		t.Fatalf("auto theme did not switch on a light background: %q", lightText)
	}
	m.Update(tea.BackgroundColorMsg{Color: color.RGBA{A: 255}})
	if m.th.Text.Render("text") != darkText {
		t.Fatal("auto theme did not switch back to dark")
	}
}

func TestExplicitThemeIgnoresBackground(t *testing.T) {
	clearColorEnv(t)
	ix := analyze.Build([]store.Event{{ID: 1, TS: time.Now().Unix(), Cmd: "git status", Source: "test"}})
	m := New(Options{Index: ix, Theme: ThemeLight, NoAnim: true})
	before := m.th.Text.Render("text")
	m.Update(tea.BackgroundColorMsg{Color: color.RGBA{A: 255}})
	if m.th.Text.Render("text") != before {
		t.Fatal("explicit --theme light changed after a background message")
	}
}

func TestMonoThemeWinsOverColor(t *testing.T) {
	clearColorEnv(t)
	mono := NewTheme(ThemeMono, true)
	if !mono.Mono {
		t.Fatal("mono theme not marked mono")
	}
	t.Setenv("NO_COLOR", "1")
	if !NewTheme(ThemeLight, true).Mono {
		t.Fatal("NO_COLOR did not force mono")
	}
}
