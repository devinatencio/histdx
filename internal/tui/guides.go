package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/guide"
	"github.com/devinatencio/histdx/internal/store"
)

// GuideStore persists guides. nil means an in-memory session (demo, snapshot).
type GuideStore interface {
	Guides() ([]store.GuideSummary, error)
	Guide(name string) (*store.Guide, error)
	SaveGuide(g store.Guide, replace bool) error
	DeleteGuide(name string) error
	Draft() (*store.GuideDraft, error)
	SaveDraft(d store.GuideDraft) error
	ClearDraft() error
}

type guideForm struct {
	from    Mode
	session *analyze.Session
	source  string
	fields  [2][]rune // name, note
	cursors [2]int
	field   int
	err     string
}

func (f *guideForm) insert(s string) {
	r := []rune(s)
	i := f.cursors[f.field]
	f.fields[f.field] = append(f.fields[f.field][:i], append(r, f.fields[f.field][i:]...)...)
	f.cursors[f.field] = i + len(r)
}

func (f *guideForm) backspace() {
	i := f.cursors[f.field]
	if i == 0 {
		return
	}
	f.fields[f.field] = append(f.fields[f.field][:i-1], f.fields[f.field][i:]...)
	f.cursors[f.field] = i - 1
}

func (f *guideForm) del() {
	i := f.cursors[f.field]
	if i >= len(f.fields[f.field]) {
		return
	}
	f.fields[f.field] = append(f.fields[f.field][:i], f.fields[f.field][i+1:]...)
}

func (m *Model) refreshGuides() {
	if m.guideStore == nil {
		m.guides = nil
		m.draft = nil
		return
	}
	gs, err := m.guideStore.Guides()
	if err != nil {
		m.status = "guides: " + err.Error()
		return
	}
	m.guides = gs
	m.clampGuideList()
	d, err := m.guideStore.Draft()
	if err != nil {
		m.status = "guides: " + err.Error()
		return
	}
	m.draft = d
}

func (m *Model) openGuides() {
	m.refreshGuides()
	m.guideListIdx = 0
	m.guideListScroll = 0
	m.mode = ModeGuides
}

func (m *Model) openGuideForm(s *analyze.Session) {
	if s == nil {
		return
	}
	project := s.Project
	if project == "" || project == "—" {
		project = "Guide"
	}
	name := fmt.Sprintf("%s · %s", project, s.Start.Format("Jan 2 15:04"))
	f := &guideForm{from: ModeDay, session: s, source: "session"}
	f.fields[0] = []rune(name)
	f.cursors[0] = len(f.fields[0])
	m.guideForm = f
	m.mode = ModeGuideForm
}

func (m *Model) keyGuides(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc", "q":
		m.mode = ModeTimeline
	case "?":
		m.from = ModeGuides
		m.mode = ModeHelp
	case "up", "k":
		m.moveGuideList(-1)
	case "down", "j":
		m.moveGuideList(1)
	case "pgup":
		m.moveGuideList(-m.guideListHeight())
	case "pgdown":
		m.moveGuideList(m.guideListHeight())
	case "g":
		m.guideListIdx, m.guideListScroll = 0, 0
	case "G":
		if n := len(m.guides); n > 0 {
			m.guideListIdx = n - 1
			m.clampGuideList()
		}
	case "enter":
		return m.openGuide()
	case "u":
		if m.draft != nil {
			m.openDraft(false)
		}
	case "d":
		if g := m.guideSummary(); g != nil {
			m.confirm = &confirmBox{kind: confirmDeleteGuide, label: g.Name, from: ModeGuides}
			m.mode = ModeConfirm
		}
	}
	return m, nil
}

func (m *Model) keyGuide(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc", "q":
		m.refreshGuides()
		m.mode = ModeGuides
	case "?":
		m.from = ModeGuide
		m.mode = ModeHelp
	case "up", "k":
		m.moveGuide(-1)
	case "down", "j":
		m.moveGuide(1)
	case "pgup", "ctrl+u":
		m.moveGuide(-m.guideHeight())
	case "pgdown", "ctrl+d":
		m.moveGuide(m.guideHeight())
	case "g":
		m.guideIdx, m.guideScroll = 0, 0
	case "G":
		if g := m.guide; g != nil && len(g.Steps) > 0 {
			m.guideIdx = len(g.Steps) - 1
			m.clampGuide()
		}
	case "y":
		if m.guide != nil {
			return m.copy(guide.Script(*m.guide))
		}
	case "Y":
		if m.guide != nil && m.guideIdx >= 0 && m.guideIdx < len(m.guide.Steps) {
			return m.copy(m.guide.Steps[m.guideIdx].Cmd)
		}
	case "m":
		if m.guide != nil {
			return m.copy(guide.Markdown(*m.guide))
		}
	case "d":
		if m.guide != nil {
			m.confirm = &confirmBox{kind: confirmDeleteGuide, label: m.guide.Name, from: ModeGuide}
			m.mode = ModeConfirm
		}
	}
	return m, nil
}

func (m *Model) keyGuideForm(k string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.guideForm
	if f == nil {
		m.mode = ModeDay
		return m, nil
	}
	switch k {
	case "esc":
		m.guideForm = nil
		m.mode = f.from
	case "tab", "shift+tab", "down", "up":
		f.field = (f.field + 1) % 2
		f.err = ""
	case "enter":
		return m.saveGuideForm()
	case "left":
		if f.cursors[f.field] > 0 {
			f.cursors[f.field]--
		}
	case "right":
		if f.cursors[f.field] < len(f.fields[f.field]) {
			f.cursors[f.field]++
		}
	case "home", "ctrl+a":
		f.cursors[f.field] = 0
	case "end", "ctrl+e":
		f.cursors[f.field] = len(f.fields[f.field])
	case "backspace", "ctrl+h":
		f.backspace()
	case "delete":
		f.del()
	case "ctrl+u":
		f.fields[f.field] = nil
		f.cursors[f.field] = 0
	default:
		if t := printable(msg); t != "" {
			f.insert(t)
		}
	}
	return m, nil
}

func (m *Model) saveGuideForm() (tea.Model, tea.Cmd) {
	f := m.guideForm
	name := strings.TrimSpace(string(f.fields[0]))
	note := strings.TrimSpace(string(f.fields[1]))
	if name == "" {
		f.err = "name cannot be empty"
		return m, nil
	}
	steps := guide.FromSessionWith(f.session, m.includeAgents)
	if len(steps) == 0 {
		f.err = "this session has no commands to save"
		return m, nil
	}
	g := store.Guide{
		Name:      name,
		Note:      note,
		Source:    f.source,
		StartTS:   f.session.Start.Unix(),
		EndTS:     f.session.End.Unix(),
		CreatedAt: time.Now().Unix(),
		Steps:     steps,
	}
	if m.guideStore != nil {
		if err := m.guideStore.SaveGuide(g, false); err != nil {
			if errors.Is(err, store.ErrGuideExists) {
				f.err = "a guide with that name already exists — choose another"
			} else {
				f.err = err.Error()
			}
			return m, nil
		}
		if saved, err := m.guideStore.Guide(name); err == nil {
			g = *saved
		}
	}
	m.guide = &g
	m.guideForm = nil
	m.guideIdx, m.guideScroll = 0, 0
	m.refreshGuides()
	m.mode = ModeGuide
	return m, m.flash("saved guide " + name)
}

func (m *Model) openGuide() (tea.Model, tea.Cmd) {
	g := m.guideSummary()
	if g == nil {
		return m, nil
	}
	if m.guideStore == nil {
		return m, m.flash("no guide store in this session")
	}
	full, err := m.guideStore.Guide(g.Name)
	if err != nil {
		return m, m.flash("could not open guide: " + err.Error())
	}
	m.guide = full
	m.guideIdx, m.guideScroll = 0, 0
	m.mode = ModeGuide
	return m, nil
}

func (m *Model) guideSummary() *store.GuideSummary {
	if m.guideListIdx < 0 || m.guideListIdx >= len(m.guides) {
		return nil
	}
	g := m.guides[m.guideListIdx]
	return &g
}

func (m *Model) moveGuideList(d int) {
	n := len(m.guides)
	if n == 0 {
		return
	}
	m.guideListIdx += d
	if m.guideListIdx < 0 {
		m.guideListIdx = 0
	}
	if m.guideListIdx >= n {
		m.guideListIdx = n - 1
	}
	m.clampGuideList()
}

func (m *Model) clampGuideList() {
	n := len(m.guides)
	if n == 0 {
		m.guideListIdx, m.guideListScroll = 0, 0
		return
	}
	if m.guideListIdx < 0 {
		m.guideListIdx = 0
	}
	if m.guideListIdx >= n {
		m.guideListIdx = n - 1
	}
	h := m.guideListHeight()
	if m.guideListIdx < m.guideListScroll {
		m.guideListScroll = m.guideListIdx
	}
	if m.guideListIdx >= m.guideListScroll+h {
		m.guideListScroll = m.guideListIdx - h + 1
	}
	if m.guideListScroll < 0 {
		m.guideListScroll = 0
	}
}

func (m *Model) guideListHeight() int {
	h := m.h - 5
	if h < 1 {
		h = 1
	}
	return h
}

func (m *Model) moveGuide(d int) {
	if m.guide == nil || len(m.guide.Steps) == 0 {
		return
	}
	m.guideIdx += d
	if m.guideIdx < 0 {
		m.guideIdx = 0
	}
	if m.guideIdx >= len(m.guide.Steps) {
		m.guideIdx = len(m.guide.Steps) - 1
	}
	m.clampGuide()
}

func (m *Model) clampGuide() {
	if m.guide == nil || len(m.guide.Steps) == 0 {
		m.guideIdx, m.guideScroll = 0, 0
		return
	}
	if m.guideIdx < 0 {
		m.guideIdx = 0
	}
	if m.guideIdx >= len(m.guide.Steps) {
		m.guideIdx = len(m.guide.Steps) - 1
	}
	h := m.guideHeight()
	if m.guideIdx < m.guideScroll {
		m.guideScroll = m.guideIdx
	}
	if m.guideIdx >= m.guideScroll+h {
		m.guideScroll = m.guideIdx - h + 1
	}
	if m.guideScroll < 0 {
		m.guideScroll = 0
	}
}

func (m *Model) guideHeight() int {
	h := m.h - 7
	if h < 1 {
		h = 1
	}
	return h
}

// ---------------------------------------------------------------- views

func (m *Model) viewGuides() []string {
	th := m.th
	lines := []string{m.header("guides", analyze.Plural(len(m.guides), "guide")), ""}
	if m.draft != nil {
		included := 0
		for _, s := range m.draft.Steps {
			if s.Included {
				included++
			}
		}
		open := fmt.Sprintf("OPEN  %s · %d/%d steps · u review", m.draft.Name, included, len(m.draft.Steps))
		lines = append(lines, "  "+th.Warn.Render(clip(open, m.w-2)))
		lines = append(lines, "")
	}
	if len(m.guides) == 0 {
		lines = append(lines, "  "+th.Dim.Render("no saved guides yet"))
		lines = append(lines, "")
		lines = append(lines, "  "+th.Text.Render("Open a day's sessions, select one, and press b to save it as a guide."))
		lines = append(lines, "  "+th.Dim.Render("or: histdx guide save --last 20 \"Install Postgres\""))
		for len(lines) < m.h-1 {
			lines = append(lines, "")
		}
		pairs := []string{key("esc"), "back"}
		if m.draft != nil {
			pairs = append([]string{key("u"), "review open"}, pairs...)
		}
		lines = append(lines, m.footer(pairs...))
		return lines
	}

	top := m.guideListScroll
	if top > len(m.guides) {
		top = len(m.guides)
	}
	for i := top; i < len(m.guides); i++ {
		g := m.guides[i]
		when := time.Unix(g.UpdatedAt, 0).Format("Jan 2")
		right := fmt.Sprintf("%d steps · %s · %s", g.Steps, when, g.Source)
		if i == m.guideListIdx {
			plain := " " + g.Name + "  " + right
			lines = append(lines, th.Marker.Render("▌")+th.RowSel.Render(clip(plain, m.w-1)))
			if len(lines) >= m.h-1 {
				break
			}
			continue
		}
		lines = append(lines, "  "+th.Text.Render(clip(g.Name, m.w-36))+th.Faint.Render(clip("  "+right, 36)))
		if len(lines) >= m.h-1 {
			break
		}
	}
	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	pairs := []string{
		key("enter"), "open",
		key("d"), "remove",
		key("j/k"), "move",
		key("esc"), "back",
	}
	if m.draft != nil {
		pairs = append([]string{key("u"), "review open"}, pairs...)
	}
	lines = append(lines, m.footer(pairs...))
	return lines
}

func (m *Model) viewGuide() []string {
	th := m.th
	if m.guide == nil {
		return m.viewGuides()
	}
	g := m.guide
	when := time.Unix(g.CreatedAt, 0).Format("Jan 2, 2006")
	lines := []string{m.header(g.Name, analyze.Plural(len(g.Steps), "step"), when), ""}
	if note := strings.TrimSpace(g.Note); note != "" {
		for _, l := range wrap(note, m.w-4) {
			lines = append(lines, "  "+th.Text.Render(l))
		}
		lines = append(lines, "")
	}
	top := m.guideScroll
	if top > len(g.Steps) {
		top = len(g.Steps)
	}
	for i := top; i < len(g.Steps); i++ {
		s := g.Steps[i]
		cmdLines := strings.Split(strings.TrimRight(s.Cmd, "\n"), "\n")
		first := ""
		if len(cmdLines) > 0 {
			first = cmdLines[0]
		}
		line := fmt.Sprintf("%2d  %s", i+1, first)
		if i == m.guideIdx {
			lines = append(lines, th.Marker.Render("▌")+th.RowSel.Render(clip(" "+line, m.w-1)))
		} else {
			lines = append(lines, "  "+th.Text.Render(clip(line, m.w-2)))
		}
		for _, extra := range cmdLines[1:] {
			lines = append(lines, "      "+th.Dim.Render(clip(extra, m.w-8)))
		}
		var meta []string
		if s.Optional {
			meta = append(meta, "optional")
		}
		if s.CWD != "" {
			meta = append(meta, "in "+guide.ShortHome(s.CWD))
		}
		if s.Exit > 0 {
			meta = append(meta, fmt.Sprintf("exit %d", s.Exit))
		}
		if len(meta) > 0 {
			lines = append(lines, "      "+th.Faint.Render(strings.Join(meta, " · ")))
		}
		if s.Note != "" {
			lines = append(lines, "      "+th.Accent2.Render("note: "+s.Note))
		}
		if len(lines) >= m.h-1 {
			break
		}
	}
	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(
		key("y"), "copy script",
		key("Y"), "copy step",
		key("m"), "markdown",
		key("d"), "remove",
		key("esc"), "back",
	))
	return lines
}

func (m *Model) viewGuideForm() []string {
	f := m.guideForm
	if f == nil {
		return m.viewDay()
	}
	th := m.th
	title := "session"
	if f.session != nil {
		title = f.session.Title()
	}
	lines := []string{m.header("guide", clip(title, m.w-30), "save"), ""}
	lines = append(lines, "  "+th.Text.Render("Name this guide, then add a note if you want one."))
	lines = append(lines, "  "+th.Dim.Render("The steps are the commands in this session; histdx's own commands are left out."))
	lines = append(lines, "")

	names := [2]string{"name", "note"}
	width := m.w - 16
	if width < 20 {
		width = 20
	}
	for i, label := range names {
		style := th.Dim
		mark := "  "
		if i == f.field {
			style = th.Accent
			mark = th.Marker.Render("▌ ")
		}
		lines = append(lines, mark+style.Render(padRight(label, 10))+fieldView(f.fields[i], f.cursors[i], width, th, i == f.field))
	}
	lines = append(lines, "")
	if f.session != nil {
		lines = append(lines, "  "+th.Faint.Render(fmt.Sprintf("%d steps · %s", len(guide.FromSessionWith(f.session, m.includeAgents)), analyze.HumanWall(f.session.Span()))))
	}
	lines = append(lines, "")
	if f.err != "" {
		lines = append(lines, "  "+th.Bad.Render(f.err))
		lines = append(lines, "")
	}
	lines = append(lines, "  "+th.Dim.Render("tab switches field  ·  enter saves  ·  esc cancels"))
	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(
		key("tab"), "field",
		key("enter"), "save",
		key("esc"), "cancel",
	))
	return lines
}
