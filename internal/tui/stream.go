package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/devinatencio/histdx/internal/analyze"
)

type streamRow struct {
	header bool
	date   time.Time
	s      *analyze.Session
}

// openStream builds the reverse-chronological session feed, newest first.
func (m *Model) openStream() {
	m.streamRows = m.streamRows[:0]
	last := ""
	for i := len(m.ix.Sessions) - 1; i >= 0; i-- {
		s := m.ix.Sessions[i]
		if s.Day != last {
			if t, err := time.ParseInLocation("2006-01-02", s.Day, time.Local); err == nil {
				m.streamRows = append(m.streamRows, streamRow{header: true, date: t})
			}
			last = s.Day
		}
		m.streamRows = append(m.streamRows, streamRow{s: s})
	}
	m.streamRow, m.streamStart = 0, 0
	if len(m.streamRows) > 0 && m.streamRows[0].header {
		m.streamRow = 1
	}
	if len(m.streamRows) == 0 {
		m.streamRow = 0
	}
	m.clampStream()
	m.mode = ModeStream
}

// ShowStream opens the timeline feed (snapshot/testing).
func (m *Model) ShowStream() { m.openStream() }

func (m *Model) streamHeight() int {
	h := m.h - 3
	if h < 1 {
		h = 1
	}
	return h
}

func (m *Model) clampStream() {
	n := len(m.streamRows)
	if n == 0 {
		m.streamRow, m.streamStart = 0, 0
		return
	}
	if m.streamRow < 0 {
		m.streamRow = 0
	}
	if m.streamRow >= n {
		m.streamRow = n - 1
	}
	h := m.streamHeight()
	if m.streamRow < m.streamStart {
		m.streamStart = m.streamRow
	}
	if m.streamRow >= m.streamStart+h {
		m.streamStart = m.streamRow - h + 1
	}
	if m.streamStart < 0 {
		m.streamStart = 0
	}
}

func (m *Model) moveStream(d int) {
	i := m.streamRow + d
	for i >= 0 && i < len(m.streamRows) {
		if !m.streamRows[i].header {
			m.streamRow = i
			break
		}
		i += d
	}
	m.clampStream()
}

func (m *Model) streamFirst() {
	for i, r := range m.streamRows {
		if !r.header {
			m.streamRow = i
			break
		}
	}
	m.clampStream()
}

func (m *Model) streamLast() {
	for i := len(m.streamRows) - 1; i >= 0; i-- {
		if !m.streamRows[i].header {
			m.streamRow = i
			break
		}
	}
	m.clampStream()
}

func (m *Model) streamSession() *analyze.Session {
	if m.streamRow >= 0 && m.streamRow < len(m.streamRows) {
		return m.streamRows[m.streamRow].s
	}
	return nil
}

func (m *Model) keyStream(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc", "q":
		m.mode = ModeTimeline
	case "j", "down":
		m.moveStream(1)
	case "k", "up":
		m.moveStream(-1)
	case "pgdown", "ctrl+d":
		m.moveStream(m.streamHeight())
	case "pgup", "ctrl+u":
		m.moveStream(-m.streamHeight())
	case "g":
		m.streamFirst()
	case "G":
		m.streamLast()
	case "enter":
		if s := m.streamSession(); s != nil {
			m.fam = reverseEvents(s.Events)
			m.famNewest = true
			m.famTitle = s.Title()
			m.listBack = ModeStream
			m.listIdx, m.listScroll = 0, 0
			m.mode = ModeFamily
		}
	case "v":
		if s := m.streamSession(); s != nil {
			m.sel = m.clampDay(s.Start)
			m.openReview(ModeStream, false)
		}
	case "?":
		m.from = ModeStream
		m.mode = ModeHelp
	}
	return m, nil
}

func (m *Model) viewStream() []string {
	th := m.th
	lines := []string{m.header("timeline", analyze.Plural(len(m.ix.Sessions), "session"))}
	lines = append(lines, th.Faint.Render(strings.Repeat("─", min(m.w, 80))))
	if m.ix.Approx > 0 {
		notice := fmt.Sprintf("%d commands have estimated timestamps — add HISTTIMEFORMAT='%%s' for exact times", m.ix.Approx)
		lines = append(lines, "  "+th.Warn.Render(clip(notice, m.w-2)))
	}

	showProject := m.ix.ProjectCoverage() > 0.8

	if len(m.streamRows) == 0 {
		lines = append(lines, "", "  "+th.Dim.Render("no sessions yet"))
	} else {
		m.clampStream()
		h := m.streamHeight()
		if !showProject {
			h -= 2
			if h < 1 {
				h = 1
			}
		}
		end := m.streamStart + h
		if end > len(m.streamRows) {
			end = len(m.streamRows)
		}
		for i := m.streamStart; i < end; i++ {
			r := m.streamRows[i]
			if r.header {
				lines = append(lines, th.Accent2.Render(streamDate(r.date)))
				continue
			}
			lines = append(lines, m.streamLine(r.s, i == m.streamRow, showProject))
		}
		if !showProject {
			lines = append(lines, "", "  "+th.Faint.Render("no directory context — Atuin records cwd, exit and duration (or use zsh with histdx init)"))
		}
	}

	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(
		key("enter"), "commands",
		key("v"), "review",
		key("j/k"), "move",
		key("esc"), "back",
	))
	return lines
}

func streamDate(t time.Time) string {
	if t.Year() == time.Now().Year() {
		return t.Format("Mon Jan 2")
	}
	return t.Format("Mon Jan 2, 2006")
}

func (m *Model) streamLine(s *analyze.Session, selected bool, showProject bool) string {
	rng := s.Start.Format("15:04") + "–" + s.End.Format("15:04")
	if s.Approx > 0 {
		rng = "~" + rng
	}
	projW := 22
	if m.w < 92 {
		projW = 14
	}
	proj := ""
	if showProject && s.ProjectKey != "" {
		proj = padRight(clip(s.Project, projW), projW)
	}
	right := analyze.HumanWall(s.Span()) + " · " + analyze.Plural(len(s.Events), "command")
	if s.Fails > 0 {
		right += fmt.Sprintf(" · %d failed", s.Fails)
	}
	if selected {
		plain := " " + rng
		if showProject && s.ProjectKey != "" {
			plain += "  " + proj
		}
		plain += "  " + right
		return m.th.MarkerMuted.Render("▌") + m.th.RowSel.Render(clip(plain, m.w-1))
	}
	line := "  " + m.th.Faint.Render(rng)
	if showProject && s.ProjectKey != "" {
		line += "  " + m.th.Accent2.Render(proj)
	}
	return line + "  " + m.th.Dim.Render(right)
}
