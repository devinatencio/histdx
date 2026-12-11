package tui

import "charm.land/lipgloss/v2"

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

	ramp [5]string
}

// NewTheme builds the dark palette. mono disables color entirely (NO_COLOR).
func NewTheme(mono bool) *Theme {
	t := &Theme{Mono: mono}
	c := func(s string) lipgloss.Style {
		if mono {
			return lipgloss.NewStyle()
		}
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
	if mono {
		t.RowSel = lipgloss.NewStyle().Bold(true)
		t.Marker = lipgloss.NewStyle().Bold(true)
		t.MarkerMuted = lipgloss.NewStyle()
	} else {
		t.RowSel = lipgloss.NewStyle().Foreground(lipgloss.Color("#e6ebff")).Background(lipgloss.Color("#232c47"))
		t.Marker = lipgloss.NewStyle().Foreground(lipgloss.Color("#bb9af7"))
		t.MarkerMuted = lipgloss.NewStyle().Foreground(lipgloss.Color("#6f5d9f"))
	}
	t.ramp = [5]string{"#141926", "#24345c", "#37548f", "#5a82d6", "#a3c0ff"}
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
		return lipgloss.NewStyle().Background(lipgloss.Color("#bb9af7")).Render(body)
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
