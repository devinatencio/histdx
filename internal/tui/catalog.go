package tui

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/devinatencio/histdx/internal/analyze"
)

type catEntry struct {
	sig   string
	name  string
	tpl   string
	cl    *analyze.Cluster
	label bool
}

const (
	confirmRun = iota
	confirmDelete
	confirmDeleteGuide
	confirmDiscardDraft
)

type confirmBox struct {
	kind  int
	cmd   string
	dir   string
	sig   string
	label string
	from  Mode
}

type labelForm struct {
	sig      string
	from     Mode
	origin   string
	fields   [2][]rune
	cursors  [2]int
	field    int
	err      string
	existing bool
}

func (f *labelForm) insert(s string) {
	r := []rune(s)
	i := f.cursors[f.field]
	f.fields[f.field] = append(f.fields[f.field][:i], append(r, f.fields[f.field][i:]...)...)
	f.cursors[f.field] = i + len(r)
}

func (f *labelForm) backspace() {
	i := f.cursors[f.field]
	if i == 0 {
		return
	}
	f.fields[f.field] = append(f.fields[f.field][:i-1], f.fields[f.field][i:]...)
	f.cursors[f.field] = i - 1
}

func (f *labelForm) del() {
	i := f.cursors[f.field]
	if i >= len(f.fields[f.field]) {
		return
	}
	f.fields[f.field] = append(f.fields[f.field][:i], f.fields[f.field][i+1:]...)
}

// ---------------------------------------------------------------- state

func (m *Model) buildCatalog() {
	m.cats = m.cats[:0]
	var labeled, plain []catEntry
	for _, cl := range m.ix.Clusters {
		if l, ok := m.labels[cl.Sig]; ok {
			labeled = append(labeled, catEntry{sig: cl.Sig, name: l.Name, tpl: l.Template, cl: cl, label: true})
		} else {
			plain = append(plain, catEntry{sig: cl.Sig, name: cl.Sig, tpl: cl.TopVariant(), cl: cl})
		}
	}
	// Labels whose family no longer exists still need a way to be removed.
	for sig, l := range m.labels {
		if m.ix.ClusterBySig[sig] == nil {
			labeled = append(labeled, catEntry{sig: sig, name: l.Name, tpl: l.Template, label: true})
		}
	}
	sort.Slice(labeled, func(i, j int) bool { return strings.ToLower(labeled[i].name) < strings.ToLower(labeled[j].name) })
	m.cats = append(labeled, plain...)
}

func (m *Model) visibleCats() []catEntry {
	base := m.cats
	if m.catFilter != "" {
		q := strings.ToLower(m.catFilter)
		out := make([]catEntry, 0, len(base))
		for _, c := range base {
			hay := strings.ToLower(c.name + " " + c.sig + " " + c.tpl)
			if strings.Contains(hay, q) {
				out = append(out, c)
			}
		}
		return out
	}
	if m.catAll {
		return base
	}
	out := make([]catEntry, 0, len(base))
	for _, c := range base {
		if !c.label && navFamilies[c.sig] {
			continue
		}
		out = append(out, c)
	}
	return out
}

// navFamilies are commands that move you around rather than do work. They
// dominate raw counts and make a catalog useless, so they are hidden by
// default (`a` shows everything).
var navFamilies = map[string]bool{
	"cd": true, "ls": true, "lsx": true, "lsd": true, "lsa": true, "lla": true, "ll": true,
	"la": true, "pwd": true, "clear": true, "exit": true, "logout": true, "history": true,
	"echo": true, "export": true, "source": true, "alias": true, "unalias": true,
	"unset": true, "set": true, "which": true, "type": true, "true": true, "false": true,
	"sleep": true, "man": true, "help": true, "open": true,
}

func (m *Model) catSel() *catEntry {
	v := m.visibleCats()
	if m.catIdx < 0 || m.catIdx >= len(v) {
		return nil
	}
	c := v[m.catIdx]
	return &c
}

func (m *Model) clampCat() {
	n := len(m.visibleCats())
	if n == 0 {
		m.catIdx, m.catScroll = 0, 0
		return
	}
	if m.catIdx >= n {
		m.catIdx = n - 1
	}
	if m.catIdx < 0 {
		m.catIdx = 0
	}
	h := m.catListHeight()
	if m.catIdx < m.catScroll {
		m.catScroll = m.catIdx
	}
	if m.catIdx >= m.catScroll+h {
		m.catScroll = m.catIdx - h + 1
	}
	if m.catScroll < 0 {
		m.catScroll = 0
	}
}

func (m *Model) catListHeight() int {
	h := m.h - 5
	if h < 1 {
		h = 1
	}
	return h
}

func (m *Model) moveCat(d int) {
	m.catIdx += d
	m.clampCat()
	// Keep the cursor on screen when jumping with g/G.
	h := m.catListHeight()
	if m.catIdx < m.catScroll {
		m.catScroll = m.catIdx
	}
	if m.catIdx >= m.catScroll+h {
		m.catScroll = m.catIdx - h + 1
	}
}

func (m *Model) openFamily() {
	c := m.catSel()
	if c == nil {
		return
	}
	m.fam = m.ix.EventsFor(c.sig)
	m.famNewest = true
	m.famTitle = c.name
	m.listBack = ModeCatalog
	m.listIdx, m.listScroll = 0, 0
	m.mode = ModeFamily
}

func (m *Model) openForm() {
	c := m.catSel()
	if c == nil {
		return
	}
	f := &labelForm{sig: c.sig, from: ModeCatalog, origin: "catalog"}
	name := c.name
	if !c.label {
		name = c.sig
	}
	tpl := c.tpl
	if tpl == "" && c.cl != nil {
		tpl = c.cl.TopVariant()
	}
	f.fields[0] = []rune(name)
	f.fields[1] = []rune(tpl)
	f.cursors[0] = len(f.fields[0])
	f.cursors[1] = len(f.fields[1])
	m.form = f
	m.mode = ModeForm
}

// openFormFor starts a label from a specific command, wherever you found it.
// The template is that exact command; the family is derived from it.
func (m *Model) openFormFor(ev *analyze.Event, from Mode) {
	if ev == nil {
		return
	}
	sig := analyze.Family(ev.Cmd)
	f := &labelForm{sig: sig, from: from, origin: originName(from)}
	name := sig
	if l, ok := m.labels[sig]; ok {
		name = l.Name
		f.existing = true
	}
	f.fields[0] = []rune(name)
	f.fields[1] = []rune(ev.Cmd)
	f.cursors[0] = len(f.fields[0])
	f.cursors[1] = len(f.fields[1])
	m.form = f
	m.mode = ModeForm
}

func originName(mode Mode) string {
	switch mode {
	case ModeSearch:
		return "search"
	case ModeDetail:
		return "detail"
	case ModeFamily:
		return "family"
	case ModeDay:
		return "day"
	default:
		return "catalog"
	}
}

// askRun is the single entry point for executing a command. Templates with
// {slots} go through the picker first; everything else goes straight to the
// confirmation.
func (m *Model) askRun(cmd, dir, sig string) (tea.Model, tea.Cmd) {
	if cmd == "" {
		return m, m.flash("nothing to run")
	}
	if tpl, err := analyze.CompileTemplate(cmd); err == nil && len(tpl.Slots) > 0 {
		return m.openSlots(cmd, sig, tpl, dir)
	}
	return m.confirmRun(cmd, dir)
}

func (m *Model) confirmRun(cmd, dir string) (tea.Model, tea.Cmd) {
	m.confirm = &confirmBox{kind: confirmRun, cmd: cmd, dir: dir, from: m.mode}
	m.mode = ModeConfirm
	return m, nil
}

func (m *Model) askDelete() (tea.Model, tea.Cmd) {
	c := m.catSel()
	if c == nil || !c.label {
		return m, m.flash("nothing to remove")
	}
	m.confirm = &confirmBox{kind: confirmDelete, sig: c.sig, label: c.name, from: ModeCatalog}
	m.mode = ModeConfirm
	return m, nil
}

// ---------------------------------------------------------------- keys

func (m *Model) keyCatalog(k string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.filtering {
		switch k {
		case "esc":
			m.filtering = false
			m.clampCat()
		case "enter":
			m.filtering = false
			if len(m.visibleCats()) > 0 {
				m.openFamily()
			}
		case "backspace":
			m.catFilter = trimLastRune(m.catFilter)
			m.clampCat()
		case "ctrl+u":
			m.catFilter = ""
			m.clampCat()
		default:
			if t := printable(msg); t != "" {
				m.catFilter += t
				m.clampCat()
			}
		}
		return m, nil
	}
	switch k {
	case "esc", "q":
		m.mode = ModeTimeline
	case "j", "down":
		m.moveCat(1)
	case "k", "up":
		m.moveCat(-1)
	case "pgdown", "ctrl+d":
		m.moveCat(m.catListHeight())
	case "pgup", "ctrl+u":
		m.moveCat(-m.catListHeight())
	case "g":
		m.catIdx = 0
		m.clampCat()
	case "G":
		m.catIdx = len(m.visibleCats()) - 1
		m.clampCat()
	case "enter":
		m.openFamily()
	case "/":
		m.filtering = true
		m.catFilter = ""
		m.clampCat()
	case "y":
		if c := m.catSel(); c != nil {
			return m.copy(c.tpl)
		}
	case "r":
		if c := m.catSel(); c != nil {
			dir := ""
			if c.cl != nil {
				dir = c.cl.TopCWD
			}
			return m.askRun(c.tpl, dir, c.sig)
		}
	case "l", "e":
		m.openForm()
	case "x":
		return m.askDelete()
	case "a":
		m.catAll = !m.catAll
		m.clampCat()
		if m.catAll {
			return m, m.flash("showing navigation commands")
		}
		return m, m.flash("hiding navigation commands")
	case "?":
		m.from = ModeCatalog
		m.mode = ModeHelp
	}
	return m, nil
}

func (m *Model) keyFamily(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc", "q":
		back := m.listBack
		if back == ModeTimeline {
			back = ModeCatalog
		}
		m.mode = back
	case "j", "down":
		m.moveCursor(1)
	case "k", "up":
		m.moveCursor(-1)
	case "pgdown":
		m.moveCursor(m.listHeight())
	case "pgup":
		m.moveCursor(-m.listHeight())
	case "g":
		m.listIdx = 0
		m.clampScroll()
	case "G":
		m.listIdx = len(m.fam) - 1
		m.clampScroll()
	case "enter":
		if ev := m.currentEvent(); ev != nil {
			m.openDetail(ev, ModeFamily)
		}
	case "y":
		if ev := m.currentEvent(); ev != nil {
			return m.copy(ev.Cmd)
		}
	case "r":
		if ev := m.currentEvent(); ev != nil {
			return m.askRun(ev.Cmd, ev.CWD, analyze.Family(ev.Cmd))
		}
	case "l":
		if ev := m.currentEvent(); ev != nil {
			m.openFormFor(ev, ModeFamily)
		}
	case "o":
		for i, j := 0, len(m.fam)-1; i < j; i, j = i+1, j-1 {
			m.fam[i], m.fam[j] = m.fam[j], m.fam[i]
		}
		m.famNewest = !m.famNewest
		m.listIdx, m.listScroll = 0, 0
	case "?":
		m.from = ModeFamily
		m.mode = ModeHelp
	}
	return m, nil
}

func (m *Model) keyForm(k string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	f := m.form
	if f == nil {
		m.mode = ModeCatalog
		return m, nil
	}
	switch k {
	case "esc":
		m.form = nil
		m.mode = f.from
	case "tab", "shift+tab", "down", "up":
		f.field = (f.field + 1) % 2
		f.err = ""
	case "enter":
		return m.saveForm()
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

func (m *Model) saveForm() (tea.Model, tea.Cmd) {
	f := m.form
	name := strings.TrimSpace(string(f.fields[0]))
	tpl := strings.TrimSpace(string(f.fields[1]))
	if name == "" {
		f.err = "name cannot be empty"
		return m, nil
	}
	if tpl == "" {
		f.err = "template cannot be empty"
		return m, nil
	}
	if m.labStore != nil {
		if err := m.labStore.SaveLabel(name, f.sig, tpl); err != nil {
			f.err = friendlyLabelErr(err)
			return m, nil
		}
	}
	m.labels[f.sig] = Label{Name: name, Signature: f.sig, Template: tpl, CreatedAt: time.Now().Unix()}
	from := f.from
	m.form = nil
	m.buildCatalog()
	if from == ModeCatalog {
		m.mode = ModeCatalog
		m.selectSig(f.sig)
	} else if from == ModeDetail && m.detail == nil {
		m.mode = ModeCatalog
	} else {
		m.mode = from
	}
	return m, m.flash("saved ★ " + name)
}

func (m *Model) selectSig(sig string) {
	if sig == "" {
		m.clampCat()
		return
	}
	for i, c := range m.visibleCats() {
		if c.sig == sig {
			m.catIdx = i
			m.clampCat()
			return
		}
	}
	m.clampCat()
}

func (m *Model) keyConfirm(k string) (tea.Model, tea.Cmd) {
	c := m.confirm
	if c == nil {
		m.mode = ModeCatalog
		return m, nil
	}
	switch k {
	case "esc", "n", "q":
		m.confirm = nil
		m.mode = c.from
	case "enter", "y":
		m.confirm = nil
		m.mode = c.from
		if c.kind == confirmRun {
			return m, m.runCommand(c.cmd, c.dir)
		}
		if c.kind == confirmDeleteGuide {
			if m.guideStore != nil {
				if err := m.guideStore.DeleteGuide(c.label); err != nil {
					return m, m.flash("remove failed: " + err.Error())
				}
			}
			m.guide = nil
			m.refreshGuides()
			if m.mode == ModeGuide {
				m.mode = ModeGuides
			}
			return m, m.flash("guide removed")
		}
		if c.kind == confirmDiscardDraft {
			if m.guideStore != nil {
				if err := m.guideStore.ClearDraft(); err != nil {
					return m, m.flash("discard failed: " + err.Error())
				}
			}
			m.draft = nil
			m.refreshGuides()
			m.mode = ModeGuides
			if m.draftOnly {
				m.draftOnly = false
				return m, tea.Quit
			}
			return m, m.flash("draft discarded")
		}
		if m.labStore != nil {
			if err := m.labStore.DeleteLabel(c.sig); err != nil {
				return m, m.flash("remove failed: " + err.Error())
			}
		}
		delete(m.labels, c.sig)
		m.buildCatalog()
		m.selectSig("")
		return m, m.flash("label removed")
	}
	return m, nil
}

func (m *Model) runCommand(cmd, dir string) tea.Cmd {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	c := exec.Command(shell, "-lc", cmd)
	effective := ""
	if dir != "" {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			c.Dir = dir
			effective = dir
		}
	}
	start := time.Now()
	return tea.ExecProcess(c, func(err error) tea.Msg {
		msg := runDoneMsg{cmd: cmd, dir: effective, start: start, ran: true, err: err}
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				msg.exit = ee.ExitCode()
			} else {
				msg.ran = false
				msg.exit = -1
			}
		}
		return msg
	})
}

func (m *Model) flash(s string) tea.Cmd {
	m.status = s
	m.statusSeq++
	seq := m.statusSeq
	return tea.Tick(2400*time.Millisecond, func(time.Time) tea.Msg { return statusMsg{seq} })
}

func friendlyLabelErr(err error) string {
	msg := err.Error()
	if strings.Contains(msg, "labels.name") {
		return "that name is already used"
	}
	return msg
}

// ---------------------------------------------------------------- views

func (m *Model) viewCatalog() []string {
	th := m.th
	labeled := 0
	for _, c := range m.cats {
		if c.label {
			labeled++
		}
	}
	lines := []string{m.header("catalog",
		fmt.Sprintf("%d families", len(m.visibleCats())),
		fmt.Sprintf("%d labeled", labeled))}

	if m.filtering || m.catFilter != "" {
		line := th.Dim.Render("/ ") + th.Text.Render(m.catFilter)
		if m.filtering {
			line += th.Accent.Render("█")
		}
		lines = append(lines, line)
	} else if m.catAll {
		lines = append(lines, th.Faint.Render("everything you can do, including navigation commands"))
	} else {
		lines = append(lines, th.Faint.Render("everything you can do  ·  navigation hidden (a shows all)"))
	}
	lines = append(lines, th.Faint.Render(strings.Repeat("─", min(m.w, 72))))

	if len(m.visibleCats()) == 0 {
		lines = append(lines, "", "  "+th.Dim.Render("no families match"))
	} else if m.w >= 104 {
		listW := m.w * 45 / 100
		if listW < 44 {
			listW = 44
		}
		if listW > 54 {
			listW = 54
		}
		lines = append(lines, columns(m.catList(listW), m.catDetail(m.w-listW-3), listW, 3)...)
	} else {
		lines = append(lines, m.catList(m.w)...)
	}

	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(
		key("enter"), "commands",
		key("y"), "copy",
		key("r"), "run",
		key("l"), "label",
		key("x"), "remove",
		key("a"), "nav",
		key("esc"), "back",
	))
	return lines
}

func (m *Model) catList(width int) []string {
	v := m.visibleCats()
	h := m.catListHeight()
	if h < 1 {
		h = 1
	}
	end := m.catScroll + h
	if end > len(v) {
		end = len(v)
	}
	var out []string
	for i := m.catScroll; i < end; i++ {
		out = append(out, m.catRow(v[i], i == m.catIdx, width))
	}
	return out
}

func (m *Model) catRow(c catEntry, selected bool, width int) string {
	name := c.name
	if c.label {
		name = "★ " + name
	}
	right := ""
	if c.cl != nil {
		rate := "—"
		if sr := c.cl.SuccessRate(); sr >= 0 {
			rate = fmt.Sprintf("%d%%", sr)
		}
		right = padLeft(fmt.Sprintf("×%d", c.cl.N), 5) + " " + padLeft(rate, 4)
	} else if c.label {
		right = padLeft("stale", 10)
	}
	nameW := width - 1 - lipgloss.Width(right) - 2
	if nameW < 6 {
		nameW = 6
	}
	name = clip(name, nameW)
	body := " " + padRight(name, nameW) + " " + right
	if selected {
		return m.th.MarkerMuted.Render("▌") + m.th.RowSel.Render(clip(body, width-1))
	}
	if c.label {
		return "  " + m.th.Accent2.Render(padRight(name, nameW)) + " " + m.th.Dim.Render(right)
	}
	return "  " + m.th.Text.Render(padRight(name, nameW)) + " " + m.th.Dim.Render(right)
}

func (m *Model) catDetail(width int) []string {
	c := m.catSel()
	if c == nil {
		return nil
	}
	th := m.th
	var out []string
	title := c.name
	if c.label {
		title = "★ " + title
	}
	out = append(out, th.Accent.Render(clip(title, width)))
	if c.name != c.sig {
		out = append(out, th.Dim.Render(clip(c.sig, width)))
	}

	if c.cl == nil {
		out = append(out, "", th.Dim.Render("no events for this family any more"))
	} else {
		meta := fmt.Sprintf("%d runs", c.cl.N)
		if sr := c.cl.SuccessRate(); sr >= 0 {
			meta += fmt.Sprintf("  ·  %d%% success", sr)
		}
		meta += "  ·  " + relTime(c.cl.Last)
		out = append(out, "", th.Text.Render(clip(meta, width)))
		if c.cl.TopCWD != "" {
			out = append(out, th.Dim.Render(clip("usually in "+analyze.ShortHome(c.cl.TopCWD), width)))
		}
	}

	if c.label {
		out = append(out, "", th.Faint.Render("TEMPLATE"), th.Good.Render(clip(c.tpl, width)))
	} else {
		out = append(out, "", th.Faint.Render("TOP VARIANT"), th.Good.Render(clip(c.tpl, width)))
		out = append(out, th.Faint.Render("press l to name this family"))
	}

	if c.cl != nil && len(c.cl.Variants) > 1 {
		out = append(out, "", th.Faint.Render("VARIANTS"))
		for _, v := range c.cl.Variants {
			mark := ""
			if v.Fails > 0 {
				mark = th.Bad.Render(" ✗")
			}
			out = append(out, fmt.Sprintf("%s %s%s",
				th.Faint.Render(fmt.Sprintf("×%-3d", v.N)),
				th.Dim.Render(clip(v.Cmd, width-7)), mark))
		}
	}
	return out
}

func (m *Model) viewFamily() []string {
	th := m.th
	title := m.famTitle
	if title == "" {
		title = "family"
	}
	order := "newest first"
	if !m.famNewest {
		order = "oldest first"
	}
	lines := []string{m.header(title, analyze.Plural(len(m.fam), "command"), order), ""}
	if len(m.fam) == 0 {
		lines = append(lines, th.Dim.Render("no commands in this family"))
	}
	h := m.listHeight()
	end := m.listScroll + h
	if end > len(m.fam) {
		end = len(m.fam)
	}
	for i := m.listScroll; i < end; i++ {
		lines = append(lines, m.rowLine(m.fam[i], i == m.listIdx, false, m.w, 1, false))
	}
	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(
		key("enter"), "details",
		key("y"), "copy",
		key("r"), "run",
		key("l"), "label",
		key("o"), "order",
		key("esc"), "back",
	))
	return lines
}

func (m *Model) viewForm() []string {
	f := m.form
	if f == nil {
		return m.viewCatalog()
	}
	th := m.th
	lines := []string{m.header("label", clip(f.sig, m.w-30), "from "+f.origin), ""}
	if f.origin == "catalog" {
		lines = append(lines, "  "+th.Text.Render("Name this command family, then make the template yours."))
	} else {
		lines = append(lines, "  "+th.Text.Render("Template starts as the command you picked."))
	}
	lines = append(lines, "  "+th.Dim.Render("The template is what gets copied or run. It can differ from the signature."))
	if f.existing {
		lines = append(lines, "  "+th.Warn.Render("this family is already labeled — saving replaces its template"))
	}
	lines = append(lines, "")

	names := [2]string{"name", "template"}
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
	if c := m.ix.ClusterBySig[f.sig]; c != nil {
		lines = append(lines, "  "+th.Faint.Render(fmt.Sprintf("%d runs  ·  %s", c.N, relTime(c.Last))))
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

// fieldView renders an editable line with a block cursor, scrolling the window
// so the cursor is always visible.
func fieldView(runes []rune, cursor, width int, th *Theme, active bool) string {
	if cursor < 0 {
		cursor = 0
	}
	if cursor > len(runes) {
		cursor = len(runes)
	}
	start := 0
	if cursor >= width {
		start = cursor - width + 1
	}
	end := start + width
	if end > len(runes) {
		end = len(runes)
	}
	if start > len(runes) {
		start = len(runes)
	}
	seg := string(runes[start:end])
	if !active {
		return th.Text.Render(seg)
	}
	pos := cursor - start
	if pos > len([]rune(seg)) {
		pos = len([]rune(seg))
	}
	runes2 := []rune(seg)
	before := string(runes2[:pos])
	var at, after string
	if pos < len(runes2) {
		at = "█"
		after = string(runes2[pos+1:])
	} else {
		at = "█"
	}
	return th.Text.Render(before) + th.Accent.Render(at) + th.Text.Render(after)
}

func (m *Model) viewConfirm() []string {
	c := m.confirm
	if c == nil {
		return m.viewCatalog()
	}
	th := m.th
	lines := []string{m.header("confirm"), "", ""}
	if c.kind == confirmDeleteGuide {
		lines = append(lines, "  "+th.Bad.Render("REMOVE GUIDE?"))
		lines = append(lines, "")
		lines = append(lines, "    "+th.Text.Render(c.label))
		lines = append(lines, "")
		lines = append(lines, "  "+th.Dim.Render("The guide is removed; the commands stay in your history."))
	} else if c.kind == confirmDiscardDraft {
		lines = append(lines, "  "+th.Bad.Render("DISCARD THE OPEN GUIDE?"))
		lines = append(lines, "")
		lines = append(lines, "    "+th.Text.Render(c.label))
		lines = append(lines, "")
		lines = append(lines, "  "+th.Dim.Render("The commands stay in your history; only the draft is discarded."))
	} else if c.kind == confirmDelete {
		lines = append(lines, "  "+th.Bad.Render("REMOVE LABEL?"))
		lines = append(lines, "")
		lines = append(lines, "    "+th.Text.Render(c.label))
		lines = append(lines, "    "+th.Dim.Render(c.sig))
		lines = append(lines, "")
		lines = append(lines, "  "+th.Dim.Render("The commands stay in the catalog; only the name is removed."))
	} else {
		lines = append(lines, "  "+th.Accent.Render("RUN THIS COMMAND?"))
		lines = append(lines, "")
		for _, l := range wrap(c.cmd, m.w-8) {
			lines = append(lines, "    "+th.Text.Render(l))
		}
		if c.dir != "" {
			lines = append(lines, "    "+th.Faint.Render("in "+analyze.ShortHome(c.dir)))
		}
	}
	lines = append(lines, "", "")
	if c.kind == confirmDelete || c.kind == confirmDeleteGuide || c.kind == confirmDiscardDraft {
		lines = append(lines, "  "+th.Key.Render("[enter]")+th.Dim.Render(" remove    ")+th.Key.Render("[esc]")+th.Dim.Render(" cancel"))
	} else {
		lines = append(lines, "  "+th.Key.Render("[enter]")+th.Dim.Render(" run    ")+th.Key.Render("[esc]")+th.Dim.Render(" cancel"))
	}
	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(key("enter"), "confirm", key("esc"), "cancel"))
	return lines
}

// ShowCatalog opens the catalog screen (snapshot/testing).
func (m *Model) ShowCatalog() {
	m.mode = ModeCatalog
	m.buildCatalog()
	m.clampCat()
}

// ShowLabelForm opens the label editor for a family (snapshot/testing).
func (m *Model) ShowLabelForm(sig string) {
	m.ShowCatalog()
	m.selectSig(sig)
	m.openForm()
}

// ShowRunConfirm opens the run confirmation for a family (snapshot/testing).
func (m *Model) ShowRunConfirm(sig string) {
	m.ShowCatalog()
	m.selectSig(sig)
	if c := m.catSel(); c != nil {
		dir := ""
		if c.cl != nil {
			dir = c.cl.TopCWD
		}
		m.askRun(c.tpl, dir, c.sig)
	}
}

// ShowLabelFromQuery is a snapshot helper: search, then label the top result.
func (m *Model) ShowLabelFromQuery(q string) {
	m.mode = ModeSearch
	m.query = q
	m.runSearch()
	if ev := m.currentEvent(); ev != nil {
		m.openFormFor(ev, ModeSearch)
	}
}

// ShowReview opens the day or week review (snapshot/testing).
func (m *Model) ShowReview(week bool) {
	m.reviewBack = ModeTimeline
	m.reviewWeek = week
	m.refreshReview()
	m.mode = ModeReview
}

func reverseEvents(in []*analyze.Event) []*analyze.Event {
	out := make([]*analyze.Event, len(in))
	for i, e := range in {
		out[len(in)-1-i] = e
	}
	return out
}

// ShowFamily opens one family's command list (snapshot/testing).
func (m *Model) ShowFamily(sig string) {
	m.fam = m.ix.EventsFor(sig)
	m.famNewest = true
	m.famTitle = sig
	if l, ok := m.labels[sig]; ok {
		m.famTitle = l.Name
	}
	m.listIdx, m.listScroll = 0, 0
	m.mode = ModeFamily
}
