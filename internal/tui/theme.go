package tui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// ThemeMode selects a palette. Auto uses the terminal background query.
type ThemeMode int

const (
	ThemeAuto ThemeMode = iota
	ThemeDark
	ThemeLight
	ThemeMono
)

// ParseTheme parses a CLI/env theme name.
func ParseTheme(s string) (ThemeMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "auto":
		return ThemeAuto, nil
	case "dark":
		return ThemeDark, nil
	case "light":
		return ThemeLight, nil
	case "mono", "none", "off":
		return ThemeMono, nil
	default:
		return ThemeAuto, fmt.Errorf("unknown theme %q (use auto, dark, light or mono)", s)
	}
}

func (m ThemeMode) String() string {
	switch m {
	case ThemeDark:
		return "dark"
	case ThemeLight:
		return "light"
	case ThemeMono:
		return "mono"
	default:
		return "auto"
	}
}

// Theme holds every style the UI draws with, so the whole look is in one file.
type Theme struct {
	Mono bool

	Title   lipgloss.Style
	Dim     lipgloss.Style
	Faint   lipgloss.Style
	Text    lipgloss.Style
	Accent  lipgloss.Style
	Accent2 lipgloss.Style
	Good    lipgloss.Style
	Bad     lipgloss.Style
	Warn    lipgloss.Style
	Key     lipgloss.Style
	Row     lipgloss.Style
	RowSel  lipgloss.Style
	Marker  lipgloss.Style
	// MarkerMuted is the selected-row bar in list views where the background
	// already carries the selection; it should not compete with it.
	MarkerMuted lipgloss.Style

	ramp     [5]string
	selected string
}

// NewTheme builds a palette. dark is the terminal background answer used by
// auto; an explicit dark/light/mono mode overrides it. NO_COLOR still wins.
func NewTheme(mode ThemeMode, dark bool) *Theme {
	mono := mode == ThemeMono || noColor()
	if mode == ThemeAuto {
		if dark {
			mode = ThemeDark
		} else {
			mode = ThemeLight
		}
	}
	if mono || mode == ThemeMono {
		return newMonoTheme()
	}
	if mode == ThemeLight {
		return newLightTheme()
	}
	return newDarkTheme()
}

func newMonoTheme() *Theme {
	t := &Theme{Mono: true}
	t.RowSel = lipgloss.NewStyle().Bold(true)
	t.Marker = lipgloss.NewStyle().Bold(true)
	t.MarkerMuted = lipgloss.NewStyle()
	t.ramp = [5]string{"", "", "", "", ""}
	t.selected = ""
	return t
}

func newDarkTheme() *Theme {
	t := &Theme{}
	c := func(s string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(s))
	}
	t.Title = c("#7aa2f7").Bold(true)
	t.Dim = c("#6b7699")
	t.Faint = c("#39425f")
	t.Text = c("#c8d3f5")
	t.Accent = c("#7aa2f7")
	t.Accent2 = c("#bb9af7")
	t.Good = c("#9ece6a")
	t.Bad = c("#f7768e")
	t.Warn = c("#e0af68")
	t.Key = c("#bb9af7").Bold(true)
	t.Row = c("#c8d3f5")
	t.RowSel = lipgloss.NewStyle().Foreground(lipgloss.Color("#e6ebff")).Background(lipgloss.Color("#232c47"))
	t.Marker = lipgloss.NewStyle().Foreground(lipgloss.Color("#bb9af7"))
	t.MarkerMuted = lipgloss.NewStyle().Foreground(lipgloss.Color("#6f5d9f"))
	t.ramp = [5]string{"#141926", "#24345c", "#37548f", "#5a82d6", "#a3c0ff"}
	t.selected = "#bb9af7"
	return t
}

func newLightTheme() *Theme {
	t := &Theme{}
	c := func(s string) lipgloss.Style {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(s))
	}
	t.Title = c("#1a56b3").Bold(true)
	t.Dim = c("#5f6b85")
	t.Faint = c("#8b94a8")
	t.Text = c("#1d2330")
	t.Accent = c("#2563c4")
	t.Accent2 = c("#6d3fd1")
	t.Good = c("#247a3d")
	t.Bad = c("#b42318")
	t.Warn = c("#8a5200")
	t.Key = c("#6d3fd1").Bold(true)
	t.Row = c("#1d2330")
	t.RowSel = lipgloss.NewStyle().Foreground(lipgloss.Color("#111827")).Background(lipgloss.Color("#dbe7ff"))
	t.Marker = lipgloss.NewStyle().Foreground(lipgloss.Color("#6d3fd1"))
	t.MarkerMuted = lipgloss.NewStyle().Foreground(lipgloss.Color("#8a7ac2"))
	t.ramp = [5]string{"#e8eef8", "#cadcf7", "#9ebfea", "#6a97d6", "#2f5f9f"}
	t.selected = "#6d3fd1"
	return t
}

// cell paints one heatmap cell. width is the number of columns it occupies.
func (t *Theme) cell(level, width int, selected bool) string {
	if level < 0 {
		level = 0
	}
	if level > 4 {
		level = 4
	}
	body := " "
	if t.Mono {
		glyphs := []string{"·", "░", "▒", "▓", "█"}
		body = glyphs[level]
		if selected {
			body = "◆"
		}
	}
	if width > 1 {
		body = body + repeat(" ", width-1)
	}
	if t.Mono {
		return body
	}
	if selected {
		return lipgloss.NewStyle().Background(lipgloss.Color(t.selected)).Render(body)
	}
	return lipgloss.NewStyle().Background(lipgloss.Color(t.ramp[level])).Render(body)
}

func repeat(s string, n int) string {
	if n <= 0 {
		return ""
	}
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}
