package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/devinatencio/histdx/internal/analyze"
)

// openSlots prepares the picker for a template. Candidate values come from the
// family's real variants, so the user picks from what they have already typed.
func (m *Model) openSlots(cmd, sig string, tpl *analyze.Template, dir string) (tea.Model, tea.Cmd) {
	if sig == "" {
		sig = analyze.Family(cmd)
	}
	m.slotBack = m.mode
	m.slotCmd = cmd
	m.slotSig = sig
	m.slotDir = dir
	m.slotTpl = tpl
	m.slotNames = tpl.Slots
	m.slotVals = map[string]string{}
	m.slotCands = map[string][]analyze.Candidate{}
	if cl := m.ix.ClusterBySig[sig]; cl != nil {
		m.slotCands = tpl.Infer(cl.Variants)
	}
	for _, name := range tpl.Slots {
		if c := m.slotCands[name]; len(c) > 0 {
			m.slotVals[name] = c[0].Value
		}
	}
	m.slotIdx = 0
	m.slotEdit = false
	m.slotInput = nil
	m.mode = ModeSlots
	return m, nil
}

// ShowSlots opens the picker for a template (snapshot/testing).
func (m *Model) ShowSlots(cmd, sig string) {
	tpl, err := analyze.CompileTemplate(cmd)
	if err != nil || len(tpl.Slots) == 0 {
		return
	}
	m.openSlots(cmd, sig, tpl, "")
}

func (m *Model) slotName() string {
	if m.slotIdx < 0 || m.slotIdx >= len(m.slotNames) {
		return ""
	}
	return m.slotNames[m.slotIdx]
}

func (m *Model) currentSlotValue() string {
	return m.slotVals[m.slotName()]
}

func (m *Model) slotsFilled() bool {
	for _, name := range m.slotNames {
		if strings.TrimSpace(m.slotVals[name]) == "" {
			return false
		}
	}
	return true
}

func (m *Model) cycleSlot(d int) {
	name := m.slotName()
	cands := m.slotCands[name]
	if len(cands) == 0 {
		return
	}
	idx := -1
	for i, c := range cands {
		if c.Value == m.slotVals[name] {
			idx = i
			break
		}
	}
	if idx < 0 {
		idx = 0
	} else {
		idx = (idx + d + len(cands)) % len(cands)
	}
	m.slotVals[name] = cands[idx].Value
}

func (m *Model) startSlotEdit() {
	m.slotEdit = true
	m.slotInput = []rune(m.currentSlotValue())
	m.slotCur = len(m.slotInput)
}

func (m *Model) slotInsert(s string) {
	r := []rune(s)
	i := m.slotCur
	out := make([]rune, 0, len(m.slotInput)+len(r))
	out = append(out, m.slotInput[:i]...)
	out = append(out, r...)
	out = append(out, m.slotInput[i:]...)
	m.slotInput = out
	m.slotCur = i + len(r)
}

func (m *Model) slotBackspace() {
	i := m.slotCur
	if i == 0 {
		return
	}
	m.slotInput = append(m.slotInput[:i-1], m.slotInput[i:]...)
	m.slotCur = i - 1
}

func (m *Model) slotDelete() {
	i := m.slotCur
	if i >= len(m.slotInput) {
		return
	}
	m.slotInput = append(m.slotInput[:i], m.slotInput[i+1:]...)
}

func (m *Model) commitSlotEdit() {
	name := m.slotName()
	if v := strings.TrimSpace(string(m.slotInput)); v != "" {
		m.slotVals[name] = v
	} else {
		delete(m.slotVals, name)
	}
	m.slotEdit = false
	m.slotInput = nil
}

func (m *Model) keySlots(k string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if len(m.slotNames) == 0 {
		m.mode = m.slotBack
		return m, nil
	}
	if m.slotEdit {
		switch k {
		case "esc":
			m.slotEdit = false
			m.slotInput = nil
		case "enter":
			m.commitSlotEdit()
		case "backspace", "ctrl+h":
			m.slotBackspace()
		case "delete":
			m.slotDelete()
		case "left":
			if m.slotCur > 0 {
				m.slotCur--
			}
		case "right":
			if m.slotCur < len(m.slotInput) {
				m.slotCur++
			}
		case "home", "ctrl+a":
			m.slotCur = 0
		case "end", "ctrl+e":
			m.slotCur = len(m.slotInput)
		case "ctrl+u":
			m.slotInput = nil
			m.slotCur = 0
		default:
			if t := printable(msg); t != "" {
				m.slotInsert(t)
			}
		}
		return m, nil
	}

	switch k {
	case "esc", "q":
		m.mode = m.slotBack
	case "tab", "j":
		m.slotIdx = (m.slotIdx + 1) % len(m.slotNames)
	case "shift+tab", "k":
		m.slotIdx = (m.slotIdx - 1 + len(m.slotNames)) % len(m.slotNames)
	case "up", "left", "h":
		m.cycleSlot(-1)
	case "down", "right", "l":
		m.cycleSlot(1)
	case "e":
		m.startSlotEdit()
	case "enter":
		if !m.slotsFilled() {
			return m, m.flash("fill every slot first — e to type a value")
		}
		m.confirm = &confirmBox{
			kind: confirmRun,
			cmd:  m.slotTpl.Fill(m.slotVals),
			dir:  m.slotDir,
			from: m.slotBack,
		}
		m.mode = ModeConfirm
	case "ctrl+y":
		if !m.slotsFilled() {
			return m, m.flash("fill every slot first — e to type a value")
		}
		return m.copy(m.slotTpl.Fill(m.slotVals))
	case "?":
		m.from = ModeSlots
		m.mode = ModeHelp
	}
	return m, nil
}

func (m *Model) viewSlots() []string {
	th := m.th
	title := m.slotSig
	if title == "" {
		title = analyze.Family(m.slotCmd)
	}
	lines := []string{m.header("fill", clip(title, m.w-24)), ""}

	// Live preview, including a slot currently being typed.
	preview := m.slotVals
	if m.slotEdit {
		preview = make(map[string]string, len(m.slotVals)+1)
		for k, v := range m.slotVals {
			preview[k] = v
		}
		if v := strings.TrimSpace(string(m.slotInput)); v != "" {
			preview[m.slotName()] = v
		} else {
			delete(preview, m.slotName())
		}
	}
	for _, l := range wrap(m.slotTpl.Fill(preview), m.w-4) {
		lines = append(lines, "  "+th.Text.Render(l))
	}
	lines = append(lines, "")

	nameW := 6
	for _, n := range m.slotNames {
		if len(n) > nameW {
			nameW = len(n)
		}
	}
	if nameW > 16 {
		nameW = 16
	}
	for i, name := range m.slotNames {
		active := i == m.slotIdx
		marker := "  "
		if active {
			marker = th.Marker.Render("▌ ")
		}
		label := th.Dim.Render(padRight(clip(name, nameW), nameW))
		if active {
			label = th.Accent.Render(padRight(clip(name, nameW), nameW))
		}
		switch {
		case active && m.slotEdit:
			ew := m.w - nameW - 8
			if ew < 10 {
				ew = 10
			}
			lines = append(lines, marker+label+" "+fieldView(m.slotInput, m.slotCur, ew, th, true))
		case m.slotVals[name] == "":
			lines = append(lines, marker+label+" "+th.Faint.Render("(no value — press e to type)"))
		default:
			val := m.slotVals[name]
			usage := ""
			for _, c := range m.slotCands[name] {
				if c.Value == val && c.N > 1 {
					usage = fmt.Sprintf("  ×%d", c.N)
				}
			}
			nav := ""
			if active && len(m.slotCands[name]) > 1 {
				nav = th.Faint.Render("   ↑↓ change")
			}
			lines = append(lines, marker+label+" "+th.Text.Render(clip(val, m.w-nameW-16))+th.Faint.Render(usage)+nav)
		}
	}

	// Values for the active slot, windowed so the selected one stays visible.
	name := m.slotName()
	if cands := m.slotCands[name]; len(cands) > 0 && !m.slotEdit {
		lines = append(lines, "", "  "+th.Faint.Render("VALUES"))
		room := m.h - len(lines) - 2
		if room < 1 {
			room = 1
		}
		sel := 0
		for i, c := range cands {
			if c.Value == m.slotVals[name] {
				sel = i
				break
			}
		}
		start := 0
		if sel >= room {
			start = sel - room + 1
		}
		if maxStart := len(cands) - room; start > maxStart {
			start = maxStart
		}
		if start < 0 {
			start = 0
		}
		end := start + room
		if end > len(cands) {
			end = len(cands)
		}
		for i := start; i < end; i++ {
			c := cands[i]
			mark := "  "
			style := th.Dim
			if i == sel {
				mark = th.Marker.Render("› ")
				style = th.Text
			}
			lines = append(lines, "  "+mark+style.Render(clip(c.Value, m.w-14))+th.Faint.Render(fmt.Sprintf("  ×%d", c.N)))
		}
	}

	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	if m.slotEdit {
		lines = append(lines, m.footer(
			key("enter"), "set value",
			key("esc"), "cancel edit",
		))
	} else {
		lines = append(lines, m.footer(
			key("tab"), "slot",
			key("↑↓"), "value",
			key("e"), "type",
			key("enter"), "run",
			key("ctrl+y"), "copy",
			key("esc"), "back",
		))
	}
	return lines
}
