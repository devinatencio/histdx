package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/devinatencio/histdx/internal/analyze"
)

// PickModel is a minimal command selector for the shell widget. The UI renders
// to stderr; the chosen command is printed to stdout by the caller.
type PickModel struct {
	ix        *analyze.Index
	th        *Theme
	themeMode ThemeMode
	themeDark bool
	w, h      int
	query     string
	hits      []analyze.Hit
	idx       int
	chosen    string
}

// NewPick builds a picker with automatic theme detection.
func NewPick(ix *analyze.Index, query string) *PickModel {
	return NewPickTheme(ix, query, ThemeAuto)
}

// NewPickTheme builds a picker with an explicit theme mode.
func NewPickTheme(ix *analyze.Index, query string, mode ThemeMode) *PickModel {
	m := &PickModel{ix: ix, th: NewTheme(mode, true), themeMode: mode, themeDark: true, w: 100, h: 24}
	m.query = query
	m.refresh()
	return m
}

// Result returns the selected command. ok is false when the user cancelled.
func (m *PickModel) Result() (string, bool) { return m.chosen, m.chosen != "" }

func (m *PickModel) Init() tea.Cmd {
	if m.themeMode == ThemeAuto {
		return requestBackground()
	}
	return nil
}

func (m *PickModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		if m.themeMode == ThemeAuto {
			m.themeDark = msg.IsDark()
			m.th = NewTheme(m.themeMode, m.themeDark)
		}
		return m, nil
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.w = msg.Width
		}
		if msg.Height > 0 {
			m.h = msg.Height
		}
	case tea.PasteMsg:
		m.query += msg.String()
		m.refresh()
		m.idx = 0
	case tea.KeyPressMsg:
		switch k := msg.String(); k {
		case "ctrl+c", "esc":
			return m, tea.Quit
		case "enter":
			if m.idx >= 0 && m.idx < len(m.hits) {
				m.chosen = m.hits[m.idx].Ev.Cmd
				return m, tea.Quit
			}
		case "up", "ctrl+k":
			if m.idx > 0 {
				m.idx--
			}
		case "down", "ctrl+j":
			if m.idx < len(m.hits)-1 {
				m.idx++
			}
		case "pgup":
			step := m.h - 5
			if step < 1 {
				step = 1
			}
			m.idx -= step
			if m.idx < 0 {
				m.idx = 0
			}
		case "pgdown":
			step := m.h - 5
			if step < 1 {
				step = 1
			}
			m.idx += step
			if m.idx >= len(m.hits) {
				m.idx = len(m.hits) - 1
			}
			if m.idx < 0 {
				m.idx = 0
			}
		case "backspace", "ctrl+h":
			m.query = trimLastRune(m.query)
			m.refresh()
			m.idx = 0
		case "ctrl+u":
			m.query = ""
			m.refresh()
			m.idx = 0
		default:
			if t := printable(msg); t != "" {
				m.query += t
				m.refresh()
				m.idx = 0
			}
		}
	}
	return m, nil
}

func (m *PickModel) refresh() {
	if m.query == "" {
		m.hits = recentUnique(m.ix, 300)
		return
	}
	hits := m.ix.Search(m.query, 300)
	// Never offer histdx's own invocations: selecting one would launch the TUI
	// instead of running the command the user was looking for.
	filtered := hits[:0]
	for _, h := range hits {
		if !isHistCommand(h.Ev.Cmd) {
			filtered = append(filtered, h)
		}
	}
	m.hits, _ = collapseHits(filtered)
}

func isHistCommand(cmd string) bool {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return false
	}
	switch filepath.Base(fields[0]) {
	case "histdx", "hist":
		return true
	}
	return false
}

// recentUnique returns the newest distinct commands, preserving order.
func recentUnique(ix *analyze.Index, limit int) []analyze.Hit {
	seen := map[string]bool{}
	out := make([]analyze.Hit, 0, limit)
	for i := len(ix.Events) - 1; i >= 0 && len(out) < limit; i-- {
		e := ix.Events[i]
		if isHistCommand(e.Cmd) {
			continue
		}
		key := analyze.CmdKey(e.Cmd)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, analyze.Hit{Ev: e})
	}
	return out
}

func (m *PickModel) View() tea.View {
	th := m.th
	if m.w < 40 {
		m.w = 40
	}
	lines := []string{
		pickHeader(th, m.w, len(m.hits)),
		th.Dim.Render("/ ") + th.Text.Render(m.query) + th.Accent.Render("█"),
		th.Faint.Render(strings.Repeat("─", m.w)),
	}

	if len(m.hits) == 0 {
		lines = append(lines, "", "  "+th.Dim.Render("no matches"))
	} else {
		height := m.h - 5
		if height < 1 {
			height = 1
		}
		start := 0
		if m.idx >= height {
			start = m.idx - height + 1
		}
		end := start + height
		if end > len(m.hits) {
			end = len(m.hits)
		}
		for i := start; i < end; i++ {
			lines = append(lines, m.row(i))
		}
	}

	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.th.Key.Render("[enter]")+m.th.Dim.Render(" insert  ")+
		m.th.Key.Render("[↑↓]")+m.th.Dim.Render(" move  ")+
		m.th.Key.Render("[esc]")+m.th.Dim.Render(" cancel"))

	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	return v
}

func (m *PickModel) row(i int) string {
	e := m.hits[i].Ev
	selected := i == m.idx
	when := e.Time().Format("Jan 2 15:04")

	cwdW := 22
	if m.w < 96 {
		cwdW = 0
	}
	cmdW := m.w - 2 - len(when) - 2 - 2
	if cwdW > 0 {
		cmdW -= cwdW
	}
	if cmdW < 10 {
		cmdW = 10
	}
	cmd := padRight(clip(oneLine(e.Cmd), cmdW), cmdW)
	cwd := ""
	if cwdW > 0 {
		cwd = padRight(clip(oneLine(analyze.ShortHome(e.CWD)), cwdW), cwdW)
	}

	if selected {
		plain := " " + when + "  " + cmd
		if cwdW > 0 {
			plain += "  " + cwd
		}
		return m.th.Marker.Render("▌") + m.th.RowSel.Render(clip(plain, m.w-1))
	}
	line := "  " + m.th.Faint.Render(when) + "  " + m.th.Text.Render(cmd)
	if cwdW > 0 {
		line += "  " + m.th.Faint.Render(cwd)
	}
	return line
}

func pickHeader(th *Theme, width, count int) string {
	left := th.Title.Render("histdx") + th.Dim.Render("  ·  pick")
	right := th.Faint.Render(fmt.Sprintf("%d", count))
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	return left + strings.Repeat(" ", gap) + right
}
