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

const (
	draftEditName = iota
	draftEditNote
	draftEditStep
)

type draftForm struct {
	target int
	from   Mode
	field  []rune
	cursor int
	err    string
}

func (f *draftForm) insert(s string) {
	r := []rune(s)
	i := f.cursor
	f.field = append(f.field[:i], append(r, f.field[i:]...)...)
	f.cursor = i + len(r)
}

func (f *draftForm) backspace() {
	if f.cursor == 0 {
		return
	}
	f.field = append(f.field[:f.cursor-1], f.field[f.cursor:]...)
	f.cursor--
}

func (f *draftForm) del() {
	if f.cursor >= len(f.field) {
		return
	}
	f.field = append(f.field[:f.cursor], f.field[f.cursor+1:]...)
}

// openDraft enters the review. When the CLI has frozen the range, the steps
// are already in the draft; from the Guides screen we freeze them here from
// the in-memory index.
func (m *Model) openDraft(draftOnly bool) {
	if m.draft == nil {
		m.refreshGuides()
	}
	if m.draft == nil {
		m.mode = ModeGuides
		return
	}
	if len(m.draft.Steps) == 0 {
		events := make([]store.Event, 0, len(m.ix.Events))
		for _, e := range m.ix.Events {
			events = append(events, e.Event)
		}
		end := time.Now().Unix()
		steps := guide.Between(events, m.draft.StartTS, end, m.includeAgents)
		m.draft.EndTS = end
		m.draft.Steps = make([]store.GuideDraftStep, 0, len(steps))
		for _, s := range steps {
			m.draft.Steps = append(m.draft.Steps, store.GuideDraftStep{GuideStep: s, Included: true})
		}
		_ = m.saveDraft()
	}
	m.draftIdx, m.draftScroll = 0, 0
	m.draftErr = ""
	m.draftOnly = draftOnly
	m.mode = ModeDraft
}

func (m *Model) keyDraft(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc", "q":
		if m.draftOnly {
			return m, tea.Quit
		}
		m.mode = ModeGuides
	case "?":
		m.from = ModeDraft
		m.mode = ModeHelp
	case "up", "k":
		m.moveDraft(-1)
	case "down", "j":
		m.moveDraft(1)
	case "pgup", "ctrl+u":
		m.moveDraft(-m.draftHeight())
	case "pgdown", "ctrl+d":
		m.moveDraft(m.draftHeight())
	case "g":
		m.draftIdx, m.draftScroll = 0, 0
	case "G":
		if m.draft != nil && len(m.draft.Steps) > 0 {
			m.draftIdx = len(m.draft.Steps) - 1
			m.clampDraft()
		}
	case " ", "space":
		m.toggleDraftStep()
	case "o":
		m.toggleDraftOptional()
	case "e":
		m.openDraftForm(draftEditStep)
	case "n":
		m.openDraftForm(draftEditName)
	case "i":
		m.openDraftForm(draftEditNote)
	case "s", "enter":
		return m.finishDraft(false)
	case "ctrl+r":
		return m.finishDraft(true)
	case "d":
		if m.draft != nil {
			m.confirm = &confirmBox{kind: confirmDiscardDraft, label: m.draft.Name, from: ModeDraft}
			m.mode = ModeConfirm
		}
	}
	return m, nil
}

func (m *Model) keyDraftForm(k string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.draftForm
	if f == nil {
		m.mode = ModeDraft
		return m, nil
	}
	switch k {
	case "esc":
		m.draftForm = nil
		m.mode = f.from
	case "enter":
		return m.saveDraftForm()
	case "left":
		if f.cursor > 0 {
			f.cursor--
		}
	case "right":
		if f.cursor < len(f.field) {
			f.cursor++
		}
	case "home", "ctrl+a":
		f.cursor = 0
	case "end", "ctrl+e":
		f.cursor = len(f.field)
	case "backspace", "ctrl+h":
		f.backspace()
	case "delete":
		f.del()
	case "ctrl+u":
		f.field = nil
		f.cursor = 0
	default:
		if t := printable(msg); t != "" {
			f.insert(t)
		}
	}
	return m, nil
}

func (m *Model) openDraftForm(target int) {
	if m.draft == nil {
		return
	}
	f := &draftForm{target: target, from: ModeDraft}
	switch target {
	case draftEditName:
		f.field = []rune(m.draft.Name)
	case draftEditNote:
		f.field = []rune(m.draft.Note)
	case draftEditStep:
		if m.draftIdx < 0 || m.draftIdx >= len(m.draft.Steps) {
			return
		}
		f.field = []rune(m.draft.Steps[m.draftIdx].Note)
	}
	f.cursor = len(f.field)
	m.draftForm = f
	m.mode = ModeDraftForm
}

func (m *Model) saveDraftForm() (tea.Model, tea.Cmd) {
	f := m.draftForm
	value := strings.TrimSpace(string(f.field))
	if f.target == draftEditName && value == "" {
		f.err = "name cannot be empty"
		return m, nil
	}
	switch f.target {
	case draftEditName:
		m.draft.Name = value
	case draftEditNote:
		m.draft.Note = value
	case draftEditStep:
		m.draft.Steps[m.draftIdx].Note = value
	}
	if err := m.saveDraft(); err != nil {
		f.err = err.Error()
		return m, nil
	}
	m.draftForm = nil
	m.mode = ModeDraft
	m.draftErr = ""
	return m, m.flash("draft updated")
}

func (m *Model) saveDraft() error {
	if m.guideStore == nil || m.draft == nil {
		return nil
	}
	if err := m.guideStore.SaveDraft(*m.draft); err != nil {
		return err
	}
	return nil
}

func (m *Model) moveDraft(d int) {
	if m.draft == nil || len(m.draft.Steps) == 0 {
		return
	}
	m.draftIdx += d
	if m.draftIdx < 0 {
		m.draftIdx = 0
	}
	if m.draftIdx >= len(m.draft.Steps) {
		m.draftIdx = len(m.draft.Steps) - 1
	}
	m.clampDraft()
}

func (m *Model) clampDraft() {
	if m.draft == nil || len(m.draft.Steps) == 0 {
		m.draftIdx, m.draftScroll = 0, 0
		return
	}
	if m.draftIdx < 0 {
		m.draftIdx = 0
	}
	if m.draftIdx >= len(m.draft.Steps) {
		m.draftIdx = len(m.draft.Steps) - 1
	}
	h := m.draftHeight()
	if m.draftIdx < m.draftScroll {
		m.draftScroll = m.draftIdx
	}
	if m.draftIdx >= m.draftScroll+h {
		m.draftScroll = m.draftIdx - h + 1
	}
	if m.draftScroll < 0 {
		m.draftScroll = 0
	}
}

func (m *Model) draftHeight() int {
	h := m.h - 8
	if h < 1 {
		h = 1
	}
	return h
}

func (m *Model) toggleDraftStep() {
	if m.draft == nil || m.draftIdx < 0 || m.draftIdx >= len(m.draft.Steps) {
		return
	}
	m.draft.Steps[m.draftIdx].Included = !m.draft.Steps[m.draftIdx].Included
	if err := m.saveDraft(); err != nil {
		m.draftErr = err.Error()
	} else {
		m.draftErr = ""
	}
}

func (m *Model) toggleDraftOptional() {
	if m.draft == nil || m.draftIdx < 0 || m.draftIdx >= len(m.draft.Steps) {
		return
	}
	m.draft.Steps[m.draftIdx].Optional = !m.draft.Steps[m.draftIdx].Optional
	if err := m.saveDraft(); err != nil {
		m.draftErr = err.Error()
	} else {
		m.draftErr = ""
	}
}

func (m *Model) finishDraft(replace bool) (tea.Model, tea.Cmd) {
	if m.draft == nil {
		return m, nil
	}
	g, err := m.draftToGuide()
	if err != nil {
		m.draftErr = err.Error()
		return m, nil
	}
	if m.guideStore != nil {
		if err := m.guideStore.SaveGuide(g, replace || m.draftReplace); err != nil {
			if errors.Is(err, store.ErrGuideExists) {
				m.draftErr = "a saved guide has that name — press n to rename, or ctrl+r to replace"
			} else {
				m.draftErr = err.Error()
			}
			return m, nil
		}
		if err := m.guideStore.ClearDraft(); err != nil {
			m.draftErr = err.Error()
			return m, nil
		}
		if saved, err := m.guideStore.Guide(g.Name); err == nil {
			g = *saved
		}
	}
	m.draft = nil
	m.draftOnly = false
	m.draftErr = ""
	m.guide = &g
	m.guideIdx, m.guideScroll = 0, 0
	m.refreshGuides()
	m.mode = ModeGuide
	return m, m.flash("saved guide " + g.Name)
}

func (m *Model) draftToGuide() (store.Guide, error) {
	var steps []store.GuideStep
	for _, s := range m.draft.Steps {
		if s.Included {
			steps = append(steps, s.GuideStep)
		}
	}
	if len(steps) == 0 {
		return store.Guide{}, errors.New("no steps included — keep at least one")
	}
	return store.Guide{
		Name:      m.draft.Name,
		Note:      m.draft.Note,
		Source:    "marker",
		StartTS:   m.draft.StartTS,
		EndTS:     m.draft.EndTS,
		CreatedAt: time.Now().Unix(),
		Steps:     steps,
	}, nil
}

// ---------------------------------------------------------------- views

func (m *Model) viewDraft() []string {
	th := m.th
	if m.draft == nil {
		return m.viewGuides()
	}
	d := m.draft
	included := 0
	for _, s := range d.Steps {
		if s.Included {
			included++
		}
	}
	elapsed := analyze.HumanWall(time.Since(time.Unix(d.StartTS, 0)))
	lines := []string{m.header("draft", d.Name, elapsed), ""}
	if note := strings.TrimSpace(d.Note); note != "" {
		for _, l := range wrap(note, m.w-4) {
			lines = append(lines, "  "+th.Text.Render(l))
		}
		lines = append(lines, "")
	}
	lines = append(lines, "  "+th.Dim.Render(fmt.Sprintf("%d included of %d steps · space keeps or drops the selected step", included, len(d.Steps))), "")
	if len(d.Steps) == 0 {
		lines = append(lines, "  "+th.Dim.Render("no steps yet — run `histdx guide save` to freeze the range"))
	}
	top := m.draftScroll
	for i := top; i < len(d.Steps); i++ {
		s := d.Steps[i]
		mark := "[ ]"
		if s.Included {
			mark = "[x]"
		}
		if s.Optional {
			mark += "~"
		} else {
			mark += " "
		}
		cmdLines := strings.Split(strings.TrimRight(s.Cmd, "\n"), "\n")
		first := ""
		if len(cmdLines) > 0 {
			first = cmdLines[0]
		}
		line := fmt.Sprintf("%s %2d  %s", mark, i+1, first)
		if i == m.draftIdx {
			lines = append(lines, th.Marker.Render("▌")+th.RowSel.Render(clip(" "+line, m.w-1)))
		} else {
			lines = append(lines, "  "+th.Text.Render(clip(line, m.w-2)))
		}
		for _, extra := range cmdLines[1:] {
			lines = append(lines, "        "+th.Dim.Render(clip(extra, m.w-8)))
		}
		var meta []string
		if s.CWD != "" {
			meta = append(meta, "in "+guide.ShortHome(s.CWD))
		}
		if s.Exit > 0 {
			meta = append(meta, fmt.Sprintf("exit %d", s.Exit))
		}
		if len(meta) > 0 {
			lines = append(lines, "        "+th.Faint.Render(strings.Join(meta, " · ")))
		}
		if s.Note != "" {
			lines = append(lines, "        "+th.Accent2.Render("note: "+s.Note))
		}
		if len(lines) >= m.h-1 {
			break
		}
	}
	if m.draftErr != "" {
		if len(lines) < m.h-1 {
			lines = append(lines, "")
		}
		lines = append(lines, "  "+th.Bad.Render(m.draftErr))
	}
	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(
		key("space"), "keep/drop",
		key("o"), "optional",
		key("e"), "note",
		key("n"), "name",
		key("i"), "guide note",
		key("s"), "save",
		key("d"), "discard",
		key("esc"), "leave",
	))
	return lines
}

func (m *Model) viewDraftForm() []string {
	f := m.draftForm
	if f == nil || m.draft == nil {
		return m.viewDraft()
	}
	th := m.th
	title := "step note"
	hint := "Explain why this step matters, or what to check after it."
	switch f.target {
	case draftEditName:
		title = "guide name"
		hint = "This is how the guide is listed and looked up."
	case draftEditNote:
		title = "guide note"
		hint = "A sentence about the install, deploy or setup."
	}
	lines := []string{m.header("draft", title), ""}
	lines = append(lines, "  "+th.Text.Render(hint))
	lines = append(lines, "")
	width := m.w - 16
	if width < 20 {
		width = 20
	}
	lines = append(lines, th.Marker.Render("▌ ")+th.Accent.Render(padRight("value", 10))+fieldView(f.field, f.cursor, width, th, true))
	lines = append(lines, "")
	if f.err != "" {
		lines = append(lines, "  "+th.Bad.Render(f.err))
		lines = append(lines, "")
	}
	lines = append(lines, "  "+th.Dim.Render("enter applies  ·  esc cancels"))
	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(
		key("enter"), "apply",
		key("esc"), "cancel",
	))
	return lines
}
