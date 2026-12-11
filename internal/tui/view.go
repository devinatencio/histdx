package tui

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/mattn/go-runewidth"

	"github.com/devinatencio/histdx/internal/analyze"
)

// View renders the current screen.
func (m *Model) View() tea.View {
	v := tea.NewView(fit(m.render(), m.w, m.h))
	v.AltScreen = true
	v.WindowTitle = "histdx · your shell history, visualized"
	return v
}

// Snapshot renders one frame at a fixed size, for screenshots and tests.
func (m *Model) Snapshot(w, h int, query string) string {
	if w > 0 {
		m.w = w
	}
	if h > 0 {
		m.h = h
	}
	m.frame = 999
	m.layoutGrid()
	if query != "" {
		m.mode = ModeSearch
		m.query = query
		m.runSearch()
	}
	return fit(m.render(), m.w, m.h)
}

func (m *Model) render() []string {
	var lines []string
	switch m.mode {
	case ModeSearch:
		lines = m.viewSearch()
	case ModeDay:
		lines = m.viewDay()
	case ModeDetail:
		lines = m.viewDetail()
	case ModeHelp:
		lines = m.viewHelp()
	case ModeReview:
		lines = m.viewReview()
	case ModeSlots:
		lines = m.viewSlots()
	case ModeStream:
		lines = m.viewStream()
	case ModeCatalog:
		lines = m.viewCatalog()
	case ModeFamily:
		lines = m.viewFamily()
	case ModeForm:
		lines = m.viewForm()
	case ModeConfirm:
		lines = m.viewConfirm()
	case ModeGuides:
		lines = m.viewGuides()
	case ModeGuide:
		lines = m.viewGuide()
	case ModeGuideForm:
		lines = m.viewGuideForm()
	case ModeDraft:
		lines = m.viewDraft()
	case ModeDraftForm:
		lines = m.viewDraftForm()
	default:
		lines = m.viewTimeline()
	}
	// On short terminals the body can overflow; the footer is the one line we
	// never sacrifice.
	if m.h > 0 && len(lines) > m.h {
		out := make([]string, 0, m.h)
		out = append(out, lines[:m.h-1]...)
		out = append(out, lines[len(lines)-1])
		return out
	}
	return lines
}

// recentLimit adapts the day panel to the available height.
func (m *Model) recentLimit() int {
	switch {
	case m.h < 26:
		return 2
	case m.h < 30:
		return 3
	case m.h < 34:
		return 4
	case m.h < 40:
		return 6
	case m.h < 48:
		return 10
	default:
		return 14
	}
}

// ---------------------------------------------------------------- timeline

func (m *Model) viewTimeline() []string {
	if len(m.ix.Events) == 0 {
		return m.viewEmpty()
	}
	ix := m.ix
	header := m.header(
		fmt.Sprintf("%s commands", comma(len(ix.Events))),
		fmt.Sprintf("%d active days", ix.ActiveDays()),
		spanLabel(ix.First, ix.Last),
	)
	lines := []string{header}

	if hint := m.hint(); hint != "" {
		lines = append(lines, m.th.Warn.Render(clip(hint, m.w)))
	}
	if m.draft != nil {
		elapsed := analyze.HumanWall(time.Since(time.Unix(m.draft.StartTS, 0)))
		notice := fmt.Sprintf("open guide: %s (%s) — press b to review", m.draft.Name, elapsed)
		lines = append(lines, m.th.Warn.Render(clip(notice, m.w)))
	}
	if m.ix.Approx > 0 {
		notice := fmt.Sprintf("%d commands have estimated timestamps — add HISTTIMEFORMAT='%%s' for exact times", m.ix.Approx)
		lines = append(lines, m.th.Warn.Render(clip(notice, m.w)))
	}
	lines = append(lines, "")

	heat := m.heatmapBlock()
	if m.ix.Span() < 56 {
		heat = m.pulseBlock(m.w - 4)
	}
	// Work out how many rows the day panel may use this frame. The panel sits
	// below the graph normally, or beside it in split mode.
	budget := (m.h - 1) - len(lines) - 1
	if !m.split() {
		budget -= len(heat) + 1
	}
	if budget < 4 {
		budget = 4
	}
	m.panelRows = budget
	panel := m.dayPanel()

	if m.split() {
		lines = append(lines, columns(heat, panel, m.leftWidth(), 3)...)
	} else {
		lines = append(lines, heat...)
		lines = append(lines, "")
		lines = append(lines, m.dayPanelWide()...)
	}

	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(
		key("←→"), "day",
		key("j/k"), "week",
		key("/"), "search",
		key("c"), "catalog",
		key("b"), "guides",
		key("enter"), "day",
		key("s"), "stream",
		key("v"), "review",
		key("t"), "today",
		key("?"), "help",
		key("q"), "quit",
	))
	return lines
}

// viewEmpty is the no-data state. Importing happens in main before the TUI
// starts, so this mostly appears in snapshot mode and on exotic systems.
func (m *Model) viewEmpty() []string {
	th := m.th
	lines := []string{th.Title.Render("histdx"), ""}
	lines = append(lines, "  "+th.Text.Render("No shell history found."))
	lines = append(lines, "")
	for _, l := range []string{
		"histdx looks for ~/.zsh_history, ~/.bash_history, fish history,",
		"atuin's database and mcfly's database.",
		"",
		"  histdx import    scan them now",
		"  histdx demo      see what a year of history looks like",
	} {
		lines = append(lines, "  "+th.Dim.Render(l))
	}
	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(key("q"), "quit"))
	return lines
}

func (m *Model) heatmapBlock() []string {
	ix := m.ix
	if m.weeks == 0 {
		return []string{m.th.Dim.Render("no history yet")}
	}
	cw := m.cellW
	gridW := m.weeks * cw
	revealed := m.weeks
	if m.frame < animFrames {
		revealed = 1 + (m.frame * m.weeks / animFrames)
	}

	var out []string
	// Month labels.
	label := make([]rune, gridW)
	for i := range label {
		label[i] = ' '
	}
	prevMonth := ""
	first := m.firstDay()
	for col := 0; col < m.weeks; col++ {
		d := m.gridStart.AddDate(0, 0, col*7)
		if d.AddDate(0, 0, 6).Before(first) {
			continue // week is entirely before we started tracking
		}
		name := d.Format("Jan")
		if name != prevMonth {
			pos := col * cw
			if pos+len(name) > gridW {
				pos = gridW - len(name)
			}
			if pos >= 0 {
				for i, r := range name {
					label[pos+i] = r
				}
			}
			prevMonth = name
		}
	}
	out = append(out, m.th.Faint.Render("   "+string(label)))

	names := []string{"Mo", "Tu", "We", "Th", "Fr", "Sa", "Su"}
	for row := 0; row < 7; row++ {
		var b strings.Builder
		if row == 0 || row == 2 || row == 4 {
			b.WriteString(m.th.Faint.Render(names[row] + " "))
		} else {
			b.WriteString("   ")
		}
		for col := 0; col < m.weeks; col++ {
			day := m.gridStart.AddDate(0, 0, col*7+row)
			selected := sameDay(day, m.sel)
			if col >= revealed {
				b.WriteString(m.th.cell(-1, cw, false))
				continue
			}
			count := 0
			if d := ix.Day(day); d != nil {
				count = d.Count
			}
			if day.Before(first) || day.After(m.today()) {
				b.WriteString(repeat(" ", cw))
				continue
			}
			b.WriteString(m.th.cell(ix.Level(count), cw, selected))
		}
		out = append(out, b.String())
	}

	// Legend.
	var leg strings.Builder
	leg.WriteString(m.th.Faint.Render("   less "))
	for l := 0; l < 5; l++ {
		leg.WriteString(m.th.cell(l, 1, false))
	}
	leg.WriteString(m.th.Faint.Render(" more"))
	if !m.th.Mono {
		leg.WriteString(m.th.Faint.Render("   "))
		leg.WriteString(m.th.cell(1, 1, true))
		leg.WriteString(m.th.Faint.Render(" selected"))
	}
	out = append(out, leg.String())

	// Daily sparkline across the same window.
	out = append(out, m.th.Faint.Render("   ")+m.sparkline(gridW))
	return out
}

func (t *Theme) bar(level int, selected bool) string {
	if level < 0 {
		level = 0
	}
	if level > 4 {
		level = 4
	}
	if t.Mono {
		if selected {
			return "█"
		}
		return "▓"
	}
	col := t.ramp[level]
	if selected {
		col = t.selected
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(col)).Render("█")
}

// pulseBlock is the daily bar chart used when there is too little history for a
// meaningful calendar. One vertical bar per day, height scaled to the busiest day.
func (m *Model) pulseBlock(width int) []string {
	if len(m.ix.Events) == 0 {
		return []string{m.th.Dim.Render("no history yet")}
	}
	last := m.lastDay()
	first := m.firstDay()
	days := int(last.Sub(first).Hours()/24+0.5) + 1
	if days <= 0 {
		return []string{m.th.Dim.Render("no history yet")}
	}
	usable := width - 3
	if usable < 10 {
		usable = 10
	}
	barW := usable / days
	if barW > 10 {
		barW = 10
	}
	if barW < 1 {
		barW = 1
	}
	if days*barW > usable {
		days = usable / barW
	}
	prefix := "   "
	if chartW := days * barW; chartW < usable {
		prefix = strings.Repeat(" ", 3+(usable-chartW)/2)
	}
	start := last.AddDate(0, 0, -(days - 1))

	counts := make([]int, days)
	max := 1
	maxAt := 0
	for i := 0; i < days; i++ {
		d := m.ix.Day(start.AddDate(0, 0, i))
		if d != nil {
			counts[i] = d.Count
			if d.Count > max {
				max = d.Count
				maxAt = i
			}
		}
	}

	rowCount := 8
	switch {
	case m.h < 26:
		rowCount = 5
	case m.h < 30:
		rowCount = 6
	}
	out := make([]string, 0, rowCount+4)
	for row := rowCount - 1; row >= 0; row-- {
		var b strings.Builder
		b.WriteString(prefix)
		for i, c := range counts {
			h := 0
			if c > 0 {
				h = int(math.Ceil(float64(c) / float64(max) * float64(rowCount)))
			}
			day := start.AddDate(0, 0, i)
			sel := sameDay(day, m.sel)
			cell := " "
			if h > row {
				cell = m.th.bar(m.ix.Level(c), sel)
			}
			for k := 0; k < barW; k++ {
				b.WriteString(cell)
			}
		}
		out = append(out, b.String())
	}

	// Selection caret.
	selIdx := int(m.sel.Sub(start).Hours()/24 + 0.5)
	caret := make([]rune, days*barW)
	for i := range caret {
		caret[i] = ' '
	}
	if selIdx >= 0 && selIdx < days {
		pos := selIdx*barW + barW/2
		caret[pos] = '▲'
	}
	out = append(out, prefix+m.th.Marker.Render(string(caret)))

	// Date labels, spaced so they never collide.
	labels := make([]rune, days*barW)
	for i := range labels {
		labels[i] = ' '
	}
	nextFree := 0
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i)
		if i != 0 && day.Day() != 1 && day.Day() != 15 {
			continue
		}
		pos := i * barW
		if pos < nextFree {
			continue
		}
		txt := day.Format("Jan 2")
		for j, r := range txt {
			if pos+j < len(labels) {
				labels[pos+j] = r
			}
		}
		nextFree = pos + len(txt) + 2
	}
	// Always try to label the last day, right-aligned so it never clips.
	if lastPos := (days - 1) * barW; lastPos >= nextFree {
		txt := last.Format("Jan 2")
		if start := len(labels) - len(txt); start < lastPos {
			lastPos = start
		}
		if lastPos >= 0 {
			for j, r := range txt {
				if lastPos+j < len(labels) {
					labels[lastPos+j] = r
				}
			}
		}
	}
	out = append(out, prefix+m.th.Faint.Render(string(labels)))

	peak := fmt.Sprintf("peak %d · %s", max, start.AddDate(0, 0, maxAt).Format("Mon Jan 2"))
	out = append(out, prefix+m.th.Faint.Render(peak))
	return out
}

func (m *Model) sparkline(width int) string {
	days := m.weeks * 7
	if days > width {
		days = width
	}
	if days <= 0 {
		return ""
	}
	start := m.gridStart
	if m.weeks*7 > width {
		start = m.gridStart.AddDate(0, 0, m.weeks*7-width)
	}
	counts := make([]int, days)
	max := 1
	for i := 0; i < days; i++ {
		if d := m.ix.Day(start.AddDate(0, 0, i)); d != nil {
			counts[i] = d.Count
			if d.Count > max {
				max = d.Count
			}
		}
	}
	bars := []rune("▁▂▃▄▅▆▇█")
	var b strings.Builder
	for _, c := range counts {
		if c == 0 {
			b.WriteString(m.th.Faint.Render("·"))
			continue
		}
		idx := int(float64(c) / float64(max) * 7)
		if idx < 0 {
			idx = 0
		}
		if idx > 7 {
			idx = 7
		}
		style := m.th.Accent
		if m.th.Mono {
			style = lipgloss.NewStyle()
		}
		b.WriteString(style.Render(string(bars[idx])))
	}
	return b.String()
}

func (m *Model) dayPanel() []string {
	d := m.ix.Day(m.sel)
	var out []string

	title := m.sel.Format("Mon Jan 2, 2006")
	out = append(out, m.th.Accent.Render(title))
	if d == nil {
		out = append(out, m.th.Dim.Render("no commands on this day"))
		return out
	}
	failTxt := ""
	if d.Fails > 0 {
		failTxt = "  " + m.th.Bad.Render(fmt.Sprintf("%d failed", d.Fails))
	}
	out = append(out, m.th.Text.Render(fmt.Sprintf("%d commands", d.Count))+failTxt)
	out = append(out, "")

	if len(d.Tools) > 0 {
		out = append(out, m.th.Accent.Render("TOP TOOLS"))
		max := d.Tools[0].N
		countW := len(fmt.Sprintf("%d", max))
		if countW < 2 {
			countW = 2
		}
		for _, t := range d.Tools {
			bar := m.th.Faint.Render(strings.Repeat("▮", barLen(t.N, max, 10)))
			out = append(out, fmt.Sprintf("%s %s %s",
				m.th.Text.Render(padRight(clip(t.Name, 14), 14)),
				padRight(bar, 10),
				m.th.Dim.Render(padLeft(fmt.Sprintf("%d", t.N), countW))))
		}
	}

	if len(d.Dirs) > 0 {
		out = append(out, "")
		out = append(out, m.th.Accent2.Render("WHERE"))
		for _, dir := range d.Dirs {
			out = append(out, fmt.Sprintf("%s %s",
				m.th.Accent2.Render("›"),
				m.th.Dim.Render(clip(dir.Name, m.panelWidth()-4))))
		}
	}

	out = append(out, "")
	out = append(out, m.th.Accent.Render("RECENT"))
	evs := d.Events
	limit := m.recentLimit()
	for i := len(evs) - 1; i >= 0 && i >= len(evs)-limit; i-- {
		e := evs[i]
		mark := " "
		if e.Exit > 0 {
			mark = m.th.Bad.Render("✗")
		}
		out = append(out, fmt.Sprintf("%s %s %s",
			m.th.Faint.Render(e.Time().Format("15:04")),
			mark,
			m.th.Dim.Render(clip(oneLine(e.Cmd), m.panelWidth()-9))))
	}
	return out
}

// dayPanelWide is the responsive panel used under the daily pulse. On wide
// terminals the left zone stacks TOP TOOLS over WHERE, and RECENT gets the
// remaining width so long commands stay readable. Medium terminals use the
// same two zones and narrow terminals stack everything. The whole block is
// inset by 10% so it sits just right of the pulse graph's origin.
func (m *Model) dayPanelWide() []string {
	d := m.ix.Day(m.sel)
	left := []string{m.th.Accent.Render(m.sel.Format("Mon Jan 2, 2006"))}
	if d == nil {
		return append(left, m.th.Dim.Render("no commands on this day"))
	}
	const gap = 4

	wide := m.w >= 96
	indent := 0
	leftW := m.w
	rightW := m.w
	if wide {
		indent = m.w / 10
		// Keep the left zone narrow enough that RECENT starts near 45% of the
		// terminal width once the 10% inset and gap are added.
		leftW = m.w * 33 / 100
		if leftW < 34 {
			leftW = 34
		}
		rightW = m.w - leftW - gap - indent
		if rightW < 24 {
			rightW = 24
		}
	}

	count := m.th.Text.Render(fmt.Sprintf("%d commands", d.Count))
	if d.Fails > 0 {
		count += "  " + m.th.Bad.Render(fmt.Sprintf("%d failed", d.Fails))
	}
	left = append(left, count)

	// Grow the left lists with height, then trim them if the frame budget is
	// tight. The date/count rows, both headings and the two spacers use six
	// rows, so tools and directories share what is left.
	toolLimit := 4
	dirLimit := 3
	if m.h >= 44 {
		toolLimit = 6
	}
	if m.h >= 40 {
		dirLimit = 5
	}
	if m.panelRows > 0 {
		room := m.panelRows - 6
		for toolLimit > 1 && toolLimit+dirLimit > room {
			toolLimit--
		}
		for dirLimit > 1 && toolLimit+dirLimit > room {
			dirLimit--
		}
	}

	if len(d.Tools) > 0 {
		left = append(left, "", m.th.Accent.Render("TOP TOOLS"))
		max := d.Tools[0].N
		countW := len(fmt.Sprintf("%d", max))
		if countW < 2 {
			countW = 2
		}
		for i, t := range d.Tools {
			if i >= toolLimit {
				break
			}
			bar := m.th.Faint.Render(strings.Repeat("▮", barLen(t.N, max, 12)))
			left = append(left, fmt.Sprintf("%s %s %s",
				m.th.Text.Render(padRight(clip(t.Name, 14), 14)),
				padRight(bar, 12),
				m.th.Dim.Render(padLeft(fmt.Sprintf("%d", t.N), countW))))
		}
	}

	if len(d.Dirs) > 0 {
		left = append(left, "", m.th.Accent2.Render("WHERE"))
		for i, dir := range d.Dirs {
			if i >= dirLimit {
				break
			}
			left = append(left, m.th.Accent2.Render("›")+" "+
				m.th.Dim.Render(clip(analyze.ShortHome(dir.Name), leftW-2)))
		}
	}

	recent := []string{m.th.Accent.Render("RECENT")}
	evs := d.Events
	limit := m.recentLimit()
	if m.panelRows > 0 {
		// The right column spends three lead-in rows plus the heading. Leave a
		// few rows of breathing room instead of running right into the footer.
		limit = m.panelRows - 4 - 3
	}
	if limit < 1 {
		limit = 1
	}
	if limit > len(evs) {
		limit = len(evs)
	}
	for i := len(evs) - 1; i >= 0 && i >= len(evs)-limit; i-- {
		e := evs[i]
		mark := " "
		if e.Exit > 0 {
			mark = m.th.Bad.Render("✗")
		}
		recent = append(recent, fmt.Sprintf("%s %s %s",
			m.th.Faint.Render(e.Time().Format("15:04")),
			mark,
			m.th.Dim.Render(clip(oneLine(e.Cmd), rightW-9))))
	}

	if !wide {
		out := append([]string{}, left...)
		out = append(out, "")
		out = append(out, recent...)
		return out
	}

	// Date and count occupy the first two rows plus a blank, so give RECENT
	// the same lead-in to keep its heading on the TOP TOOLS row.
	right := append([]string{"", "", ""}, recent...)
	lines := columns(left, right, leftW, gap)
	if indent > 0 {
		prefix := strings.Repeat(" ", indent)
		for i := range lines {
			lines[i] = prefix + lines[i]
		}
	}
	return lines
}

func (m *Model) panelWidth() int {
	if m.split() {
		return m.w - m.leftWidth() - 3
	}
	return m.w
}

func barLen(n, max, width int) int {
	if max <= 0 || width <= 0 {
		return 0
	}
	v := int(float64(n) / float64(max) * float64(width))
	if v < 1 {
		v = 1
	}
	return v
}

// ---------------------------------------------------------------- search

func (m *Model) viewSearch() []string {
	lines := []string{m.header("search")}
	prompt := m.th.Dim.Render("/ ")
	input := m.th.Text.Render(m.query)
	caret := m.th.Accent.Render("█")
	lines = append(lines, prompt+input+caret)
	lines = append(lines, m.th.Faint.Render(strings.Repeat("─", m.w)))

	if len(m.hits) == 0 {
		msg := "type to search every command"
		if m.query != "" {
			msg = "no matches"
		}
		lines = append(lines, "", "  "+m.th.Dim.Render(msg))
	} else {
		h := m.listHeight()
		lines = append(lines, m.searchRows(h)...)
	}

	count := ""
	if m.query != "" {
		order := "newest"
		if m.searchBest {
			order = "best match"
		}
		fuzzy := 0
		for _, h := range m.hits {
			if h.Fuzzy {
				fuzzy++
			}
		}
		count = fmt.Sprintf("%d matches · %s", len(m.hits), order)
		if fuzzy > 0 {
			count += fmt.Sprintf(" · %d fuzzy", fuzzy)
		}
	}
	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footerWith(count,
		key("enter"), "open",
		key("ctrl+l"), "label",
		key("ctrl+y"), "copy",
		key("ctrl+s"), "sort",
		key("ctrl+a"), "all/unique",
		key("esc"), "back",
	))
	return lines
}

func (m *Model) searchRows(height int) []string {
	if height < 1 {
		height = 1
	}
	end := m.listScroll + height
	if end > len(m.hits) {
		end = len(m.hits)
	}
	var out []string
	for i := m.listScroll; i < end; i++ {
		h := m.hits[i]
		out = append(out, m.rowLine(h.Ev, i == m.listIdx, true, m.w, 1+m.hitN[h.Ev.ID], h.Fuzzy))
	}
	return out
}

func (m *Model) viewDay() []string {
	sessions := m.ix.SessionsOn(m.sel)
	var wall time.Duration
	cmds := 0
	for _, s := range sessions {
		wall += s.Span()
		cmds += len(s.Events)
	}
	lines := []string{m.header("day", m.sel.Format("Mon Jan 2, 2006"),
		analyze.Plural(len(sessions), "session"),
		analyze.HumanWall(wall),
		analyze.Plural(cmds, "command"))}
	lines = append(lines, m.th.Faint.Render(strings.Repeat("─", m.w)))
	approx := 0
	for _, s := range sessions {
		approx += s.Approx
	}
	if approx > 0 {
		notice := fmt.Sprintf("timestamps for %d commands are estimated — add HISTTIMEFORMAT='%%s' for exact times", approx)
		lines = append(lines, "  "+m.th.Warn.Render(clip(notice, m.w-2)))
	}

	showProject := m.ix.ProjectCoverage() > 0.8

	if len(sessions) == 0 {
		lines = append(lines, "", "  "+m.th.Dim.Render("no sessions on this day"))
	} else {
		lines = append(lines, m.sessionHeader(showProject))
		m.clampDayScroll()
		h := m.dayHeight()
		if !showProject {
			h -= 2
			if h < 1 {
				h = 1
			}
		}
		end := m.dayScroll + h
		if end > len(sessions) {
			end = len(sessions)
		}
		for i := m.dayScroll; i < end; i++ {
			lines = append(lines, m.sessionLine(sessions[i], i == m.dayIdx, m.w, showProject))
			lines = append(lines, m.sessionSub(sessions[i], m.w, showProject))
		}
		if !showProject {
			lines = append(lines, "", "  "+m.th.Faint.Render("no directory context — Atuin records cwd, exit and duration (or use zsh with histdx init)"))
		}
	}

	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(
		key("enter"), "commands",
		key("b"), "guide",
		key("v"), "review",
		key("j/k"), "move",
		key("esc"), "back",
	))
	return lines
}

const (
	sessionTimeW   = 12
	sessionSpanW   = 7
	sessionCmdsW   = 5
	sessionFailW   = 6
	sessionSubBase = 16 // gutter + time + project gap
)

func sessionProjectW(width int) int {
	if width < 90 {
		return 14
	}
	return 20
}

// sessionHeader names the day columns. Keeping it in the same widths as the
// rows is what makes the list read as a table instead of loose text.
func (m *Model) sessionHeader(showProject bool) string {
	projW := sessionProjectW(m.w)
	parts := []string{padRight("TIME", sessionTimeW)}
	if showProject {
		parts = append(parts, padRight("PROJECT", projW))
	}
	parts = append(parts,
		padRight("SPAN", sessionSpanW),
		padLeft("CMDS", sessionCmdsW),
		padLeft("FAILED", sessionFailW),
	)
	return "  " + m.th.Faint.Render(strings.Join(parts, "  "))
}

// sessionLine is the one-line summary of a session in the day list.
func (m *Model) sessionLine(s *analyze.Session, selected bool, width int, showProject bool) string {
	rng := s.Start.Format("15:04") + "–" + s.End.Format("15:04")
	if s.Approx > 0 {
		rng = "~" + rng
	}
	rng = padRight(rng, sessionTimeW)

	projW := sessionProjectW(width)
	proj := ""
	if showProject {
		if s.ProjectKey != "" {
			proj = "▸ " + s.Project
		} else {
			proj = "—"
		}
		proj = padRight(clip(proj, projW), projW)
	}
	span := padRight(analyze.HumanWall(s.Span()), sessionSpanW)
	cmds := padLeft(fmt.Sprintf("%d", len(s.Events)), sessionCmdsW)
	failed := ""
	if s.Fails > 0 {
		failed = padLeft(fmt.Sprintf("%d", s.Fails), sessionFailW)
	}

	if selected {
		body := " " + rng
		if showProject {
			body += "  " + proj
		}
		body += "  " + span + "  " + cmds + "  " + padLeft(failed, sessionFailW)
		return m.th.MarkerMuted.Render("▌") + m.th.RowSel.Render(clip(body, width-1))
	}

	line := "  " + m.th.Faint.Render(rng)
	if showProject {
		line += "  " + m.th.Accent2.Render(proj)
	}
	line += "  " + m.th.Dim.Render(span) + "  " + m.th.Text.Render(cmds)
	if failed != "" {
		line += "  " + m.th.Bad.Render(failed)
	} else {
		line += "  " + strings.Repeat(" ", sessionFailW)
	}
	return line
}

// sessionSub is the dim second line: what the session was made of. It is
// indented under the project column so it reads as part of that session.
func (m *Model) sessionSub(s *analyze.Session, width int, showProject bool) string {
	indent := 4
	if showProject {
		indent = sessionSubBase
	}
	parts := make([]string, 0, 3)
	for _, t := range s.Tools {
		if isHistCommand(t.Name) {
			continue
		}
		if len(parts) >= 3 {
			break
		}
		parts = append(parts, t.Name)
	}
	sub := strings.Join(parts, " · ")
	if len(s.Retries) > 0 && !isHistCommand(s.Retries[0].Sig) {
		sub += fmt.Sprintf("   retried %s %d×", s.Retries[0].Sig, s.Retries[0].Fails)
	}
	if sub == "" {
		sub = analyze.Plural(len(s.Events), "command")
	}
	return strings.Repeat(" ", indent) + m.th.Faint.Render(clip(sub, width-indent))
}

func (m *Model) viewReview() []string {
	r := m.review
	if r == nil {
		m.mode = ModeTimeline
		return m.viewTimeline()
	}
	th := m.th
	lines := []string{m.header("review", r.Label)}
	if r.Empty {
		lines = append(lines, "", "  "+th.Dim.Render("no sessions in this range"))
		lines = append(lines, "", "  "+th.Faint.Render("the capture hook and atuin both provide the cwd/duration this needs"))
	} else {
		lines = append(lines, "")
		summary := " across " + analyze.Plural(len(r.Sessions), "session") + " · " + analyze.Plural(r.Events, "command")
		if !r.NoContext {
			summary += " · " + analyze.Plural(len(r.Projects), "project")
		}
		lines = append(lines, "  "+th.Accent.Render(analyze.HumanWall(r.Wall))+th.Dim.Render(summary))
		lines = append(lines, "")
		if r.NoContext {
			lines = append(lines, "  "+th.Warn.Render("no directory context")+
				th.Dim.Render(" — Atuin records cwd and exit codes (histdx init is zsh-only)"))
		} else {
			lines = append(lines, "  "+th.Faint.Render("PROJECTS"))
			maxWall := time.Duration(1)
			for _, p := range r.Projects {
				if p.Wall > maxWall {
					maxWall = p.Wall
				}
			}
			barW := 22
			for _, p := range r.Projects {
				n := int(float64(barW) * float64(p.Wall) / float64(maxWall))
				if n < 1 {
					n = 1
				}
				bar := th.Accent.Render(strings.Repeat("█", n))
				lines = append(lines, fmt.Sprintf("  %s %s %s",
					th.Text.Render(padRight(clip(p.Name, 16), 16)),
					bar,
					th.Dim.Render(analyze.HumanWall(p.Wall))))
			}
		}
		lines = append(lines, "")
		if r.Known == 0 {
			lines = append(lines, "  "+th.Dim.Render("exit codes not recorded")+
				th.Faint.Render("  ·  ")+th.Dim.Render("longest focus "+analyze.HumanWall(r.Longest)))
		} else if r.Fails == 0 {
			lines = append(lines, "  "+th.Good.Render("no failures")+
				th.Faint.Render("  ·  ")+th.Dim.Render("longest focus "+analyze.HumanWall(r.Longest)))
		} else {
			suffix := ""
			if r.Known != r.Events {
				suffix = " of known"
			}
			lines = append(lines, "  "+th.Bad.Render(fmt.Sprintf("%d failed", r.Fails))+
				th.Dim.Render(fmt.Sprintf(" (%d%%%s)", r.FailurePct(), suffix))+
				th.Faint.Render("  ·  ")+th.Dim.Render("longest focus "+analyze.HumanWall(r.Longest)))
		}
		if len(r.Retries) > 0 {
			parts := make([]string, 0, len(r.Retries))
			for _, rt := range r.Retries {
				parts = append(parts, fmt.Sprintf("%s %d×", rt.Sig, rt.Fails))
			}
			lines = append(lines, "  "+th.Warn.Render("retried ")+th.Dim.Render(strings.Join(parts, ", ")))
		}
		if r.Busiest != "" && m.reviewWeek {
			if t, err := time.ParseInLocation("2006-01-02", r.Busiest, time.Local); err == nil {
				lines = append(lines, "  "+th.Faint.Render(fmt.Sprintf("busiest %s · %d commands", t.Format("Mon Jan 2"), r.BusiestN)))
			}
		}
	}
	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(
		key("tab"), "day/week",
		key("←→"), "move",
		key("y"), "copy",
		key("esc"), "back",
	))
	return lines
}

func (m *Model) rowLine(e *analyze.Event, selected, search bool, width, count int, fuzzy bool) string {
	fixed := 3 + 12 + 2 // marker + date/time + gaps
	cwdW := 0
	if width >= 100 && m.ix.HasCWD {
		cwdW = 24
		fixed += cwdW + 1
	}
	badge := ""
	if count > 1 {
		badge = fmt.Sprintf(" ×%d", count)
	}
	cmdW := width - fixed
	if cmdW < 8 {
		cmdW = 8
	}
	textW := cmdW - lipgloss.Width(badge)
	if textW < 8 {
		textW = 8
	}
	cmd := clip(oneLine(e.Cmd), textW) + badge

	when := e.Time().Format("Jan 02 15:04")
	if !search {
		when = e.Time().Format("15:04:05")
	}
	status := "·"
	if e.Exit > 0 {
		status = "✗"
	} else if fuzzy {
		status = "~"
	}
	cwd := ""
	if e.CWD != "" {
		cwd = clip(oneLine(analyze.ShortHome(e.CWD)), cwdW)
	}

	// Selected rows are highlighted as one continuous bar: it reads as a
	// cursor rather than a snippet of coloured text.
	if selected {
		plain := fmt.Sprintf(" %s %s %s", status, when, padRight(cmd, cmdW))
		if cwdW > 0 {
			plain += " " + padRight(cwd, cwdW)
		}
		return m.th.Marker.Render("▌") + m.th.RowSel.Render(clip(plain, width-1))
	}

	statusS := m.th.Faint.Render(status)
	if e.Exit > 0 {
		statusS = m.th.Bad.Render(status)
	}
	line := " " + " " + statusS + " " + m.th.Faint.Render(when) + " " + m.th.Text.Render(padRight(cmd, cmdW))
	if cwdW > 0 {
		line += " " + m.th.Faint.Render(padRight(cwd, cwdW))
	}
	return line
}

// ---------------------------------------------------------------- detail

func (m *Model) viewDetail() []string {
	e := m.detail
	if e == nil {
		m.mode = m.detailFrom
		return m.viewTimeline()
	}
	th := m.th
	lines := []string{m.header("command")}

	exit := "exit ?"
	exitS := th.Dim.Render(exit)
	if e.Exit >= 0 {
		exit = fmt.Sprintf("exit %d", e.Exit)
		if e.Exit == 0 {
			exitS = th.Good.Render(exit)
		} else {
			exitS = th.Bad.Render(exit)
		}
	}
	meta := e.Time().Format("Mon Jan 2, 2006 · 15:04:05")
	if e.DurationMS >= 0 {
		meta += "  ·  " + analyze.HumanDur(e.DurationMS)
	}
	line := th.Dim.Render(meta) + th.Faint.Render("  ·  ") + exitS
	if e.Source != "" {
		line += th.Faint.Render("  ·  " + e.Source)
	}
	lines = append(lines, line)
	lines = append(lines, "")

	for _, wl := range wrap(e.Cmd, m.w-2) {
		lines = append(lines, "  "+th.Accent.Render(wl))
	}
	if e.CWD != "" {
		lines = append(lines, "  "+th.Faint.Render(analyze.ShortHome(e.CWD)))
	}
	if e.Redacted {
		lines = append(lines, "  "+th.Warn.Render("secrets scrubbed at capture time"))
	}
	if e.Approx {
		lines = append(lines, "  "+th.Warn.Render("timestamp estimated from the history file — no shell timestamp was recorded"))
	}
	lines = append(lines, "")

	lines = append(lines, th.Faint.Render("WHAT IT DOES")+th.Faint.Render("  (heuristic — check the man page)"))
	expl := analyze.Explain(e.Cmd)
	width := 0
	for _, l := range expl {
		if len(l.Token) > width && len(l.Token) <= 20 {
			width = len(l.Token)
		}
	}
	for _, l := range expl {
		style := th.Text
		switch l.Kind {
		case 0:
			style = th.Accent
		case 1:
			style = th.Accent2
		case 2:
			style = th.Good
		default:
			style = th.Dim
		}
		lines = append(lines, "  "+style.Render(padRight(l.Token, width))+th.Faint.Render("  "+l.Meaning))
	}
	lines = append(lines, "")

	st := m.ix.StatsFor(e.Cmd)
	lines = append(lines, th.Faint.Render("PATTERN"))
	pat := fmt.Sprintf("ran %d×", st.N)
	if st.Known > 1 {
		failPct := (100*st.Fails + st.Known/2) / st.Known
		pat += fmt.Sprintf("  ·  %d%% success · %d known", 100-failPct, st.Known)
	} else if st.Known == 0 {
		pat += "  ·  no exit codes recorded"
	}
	pat += "  ·  last " + relTime(st.Last)
	lines = append(lines, "  "+th.Text.Render(pat))
	if st.TopCWD != "" {
		lines = append(lines, "  "+th.Dim.Render("usually in "+analyze.ShortHome(st.TopCWD)))
	}
	if rel := m.ix.Related(e, 3); len(rel) > 0 {
		names := make([]string, 0, len(rel))
		for _, r := range rel {
			names = append(names, fmt.Sprintf("%s ×%d", r.Name, r.N))
		}
		lines = append(lines, "  "+th.Dim.Render("nearby: "+strings.Join(names, ", ")))
	}

	before, after := m.ix.Neighbors(e.ID, 2)
	if len(before)+len(after) > 0 {
		lines = append(lines, "")
		lines = append(lines, th.Faint.Render("AROUND IT"))
		for _, b := range before {
			lines = append(lines, "  "+th.Faint.Render("← "+b.Time().Format("15:04"))+"  "+th.Dim.Render(clip(oneLine(b.Cmd), m.w-12)))
		}
		for _, a := range after {
			lines = append(lines, "  "+th.Faint.Render("→ "+a.Time().Format("15:04"))+"  "+th.Dim.Render(clip(oneLine(a.Cmd), m.w-12)))
		}
	}

	// Scrolling for short terminals.
	if m.detailScroll > 0 && m.detailScroll < len(lines) {
		lines = append(lines[:1], lines[1+m.detailScroll:]...)
	}

	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(
		key("y"), "copy",
		key("r"), "run",
		key("l"), "label",
		key("n/p"), "next/prev",
		key("j/k"), "scroll",
		key("esc"), "back",
	))
	return lines
}

// ---------------------------------------------------------------- help

func (m *Model) viewHelp() []string {
	th := m.th
	lines := []string{m.header("keys"), ""}
	rows := [][2]string{
		{"←→  h l", "move one day"},
		{"↑↓  j k", "move one week"},
		{"g / G", "first / last day"},
		{"t", "jump to today"},
		{"enter", "open the day's sessions"},
		{"s", "timeline: every session, newest first"},
		{"v", "review this day / week"},
		{"/", "search everything"},
		{"ctrl+l", "label the selected command (search)"},
		{"c", "catalog: everything you can do"},
		{"b", "guides (timeline) / save session (day)"},
		{"y / m", "copy guide script / Markdown"},
		{"space / o", "draft: keep or drop / optional step"},
		{"e / n / i", "draft: step note / name / guide note"},
		{"s / d", "draft: save / discard"},
		{"pgup/pgdn", "page through lists"},
		{"y", "copy day / command"},
		{"n p", "next / previous command (detail)"},
		{"r", "run a command (asks first)"},
		{"l / e", "label a command family"},
		{"esc", "back"},
		{"q", "quit"},
	}
	for _, r := range rows {
		lines = append(lines, fmt.Sprintf("  %s  %s",
			th.Key.Render(padRight(r[0], 12)),
			th.Text.Render(r[1])))
	}
	lines = append(lines, "")
	if len(m.doctor) > 0 {
		lines = append(lines, th.Faint.Render("DATA QUALITY"))
		for _, d := range m.doctor {
			lines = append(lines, "  "+th.Dim.Render("· "+d))
		}
	}
	for len(lines) < m.h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, m.footer(key("esc"), "close"))
	return lines
}

// ---------------------------------------------------------------- chrome

func (m *Model) header(parts ...string) string {
	th := m.th
	word := "histdx"
	if m.label != "" {
		word = m.label
	}
	left := th.Title.Render(word)
	if len(parts) > 0 {
		cleaned := make([]string, 0, len(parts))
		for _, p := range parts {
			if p != "" {
				cleaned = append(cleaned, th.Dim.Render(p))
			}
		}
		if len(cleaned) > 0 {
			left += th.Faint.Render("  ·  ") + strings.Join(cleaned, th.Faint.Render("  ·  "))
		}
	}
	right := th.Faint.Render("? help")
	gap := m.w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return clip(left, m.w)
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m *Model) footer(pairs ...string) string { return m.footerWith("", pairs...) }

func (m *Model) footerWith(right string, pairs ...string) string {
	th := m.th
	sep := th.Faint.Render("   ")
	var parts []string
	for i := 0; i+1 < len(pairs); i += 2 {
		parts = append(parts, th.Key.Render(pairs[i])+th.Dim.Render(" "+pairs[i+1]))
	}
	if m.status != "" {
		right = m.status
	}
	var rightS string
	if right != "" {
		rightS = th.Good.Render(right)
	}
	// Narrow terminals get fewer hints, never a truncated one. The final pair is
	// always kept (quit/back), because losing the way out is worse than losing
	// a reminder.
	for len(parts) > 1 && lipgloss.Width(strings.Join(parts, sep))+lipgloss.Width(rightS)+2 > m.w {
		if len(parts) <= 2 {
			parts = parts[:1]
			break
		}
		parts = append(parts[:len(parts)-2], parts[len(parts)-1])
	}
	left := strings.Join(parts, sep)
	if rightS != "" {
		gap := m.w - lipgloss.Width(left) - lipgloss.Width(rightS)
		if gap > 1 {
			return left + strings.Repeat(" ", gap) + rightS
		}
		rightS = ""
	}
	return clip(left, m.w)
}

func (m *Model) hint() string {
	span := m.ix.Span()
	if span > 0 && span < 90 {
		return fmt.Sprintf("only %d days tracked — run `histdx doctor` to keep more history", span)
	}
	return ""
}

// ---------------------------------------------------------------- helpers

func key(s string) string { return "[" + s + "]" }

func comma(n int) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var out []byte
	pre := len(s) % 3
	if pre > 0 {
		out = append(out, s[:pre]...)
		if len(s) > pre {
			out = append(out, ',')
		}
	}
	for i := pre; i < len(s); i += 3 {
		out = append(out, s[i:i+3]...)
		if i+3 < len(s) {
			out = append(out, ',')
		}
	}
	return string(out)
}

func shortDate(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	now := time.Now()
	if t.Year() != now.Year() {
		return t.Format("Jan 2, 2006")
	}
	return t.Format("Jan 2")
}

func spanLabel(a, b time.Time) string {
	if a.IsZero() || b.IsZero() {
		return "—"
	}
	if a.Year() != b.Year() {
		return a.Format("Jan 2, 2006") + " → " + b.Format("Jan 2, 2006")
	}
	return shortDate(a) + " → " + shortDate(b)
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.In(time.Local).Date()
	by, bm, bd := b.In(time.Local).Date()
	return ay == by && am == bm && ad == bd
}

func monday(t time.Time) time.Time {
	t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
	wd := (int(t.Weekday()) + 6) % 7
	return t.AddDate(0, 0, -wd)
}

func relTime(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return t.Format("Jan 2")
	}
}

func padRight(s string, w int) string {
	gap := w - lipgloss.Width(s)
	if gap <= 0 {
		return s
	}
	return s + strings.Repeat(" ", gap)
}

func padLeft(s string, w int) string {
	gap := w - lipgloss.Width(s)
	if gap <= 0 {
		return s
	}
	return strings.Repeat(" ", gap) + s
}

// clip truncates a plain or styled string to w visible cells.
// oneLine makes a multi-line command safe for a single-row list. The newline
// is shown as ↵ so the user still knows it was a continuation.
func oneLine(s string) string {
	if !strings.ContainsAny(s, "\r\n\t") {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\n", " ↵ ")
	s = strings.ReplaceAll(s, "\t", " ")
	return s
}

func clip(s string, w int) string {
	if w <= 0 {
		return ""
	}
	var b strings.Builder
	vis := 0
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			j := i + 1
			if j < len(s) && s[j] == '[' {
				j++
				for j < len(s) && !(s[j] >= 0x40 && s[j] <= 0x7e) {
					j++
				}
				if j < len(s) {
					j++
				}
			} else if j < len(s) {
				j++
			}
			b.WriteString(s[i:j])
			i = j
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		rw := runewidth.RuneWidth(r)
		if vis+rw > w {
			break
		}
		b.WriteString(s[i : i+size])
		vis += rw
		i += size
	}
	return b.String()
}

func wrap(s string, w int) []string {
	if w < 10 {
		w = 10
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			out = append(out, "")
			continue
		}
		line := words[0]
		for _, word := range words[1:] {
			if len(line)+1+len(word) > w {
				out = append(out, line)
				line = word
				continue
			}
			line += " " + word
		}
		out = append(out, line)
	}
	return out
}

// columns lays two blocks side by side.
func columns(left, right []string, leftW, gap int) []string {
	n := len(left)
	if len(right) > n {
		n = len(right)
	}
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		var l, r string
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out = append(out, padRight(l, leftW)+strings.Repeat(" ", gap)+r)
	}
	return out
}

// fit clips to the terminal and pads to full height.
func fit(lines []string, w, h int) string {
	if w < 20 {
		w = 20
	}
	out := make([]string, 0, h)
	for _, l := range lines {
		if len(out) >= h {
			break
		}
		out = append(out, clip(l, w))
	}
	for len(out) < h {
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}

// sortedCounts is used by callers that need stable ordering.
func sortedCounts(cs []analyze.Count) []analyze.Count {
	out := append([]analyze.Count(nil), cs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].N > out[j].N })
	return out
}
