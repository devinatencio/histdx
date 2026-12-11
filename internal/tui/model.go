package tui

import (
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/store"
)

// Mode is the current screen.
type Mode int

const (
	ModeTimeline Mode = iota
	ModeSearch
	ModeDay
	ModeDetail
	ModeHelp
	ModeCatalog
	ModeFamily
	ModeForm
	ModeConfirm
	ModeReview
	ModeSlots
	ModeStream
	ModeGuides
	ModeGuide
	ModeGuideForm
	ModeDraft
	ModeDraftForm
)

type animMsg struct{}
type statusMsg struct{ seq int }
type runDoneMsg struct {
	cmd   string
	dir   string
	start time.Time
	exit  int
	ran   bool
	err   error
}

// Label is a user-curated name bound to one command family.
type Label struct {
	Name      string
	Signature string
	Template  string
	CreatedAt int64
}

// LabelStore persists labels. nil means an in-memory session (demo, snapshot).
type LabelStore interface {
	SaveLabel(name, signature, template string) error
	DeleteLabel(signature string) error
}

// Options configures a Model.
type Options struct {
	Index  *analyze.Index
	Labels []Label
	Store  LabelStore
	Doctor []string
	NoAnim bool
	Title  string // wordmark, defaults to "histdx"
	// Theme is auto, dark, light or mono. Auto requests the terminal
	// background and falls back to dark when the terminal does not answer.
	Theme  ThemeMode
	Guides GuideStore
	// IncludeAgents lets guides include commands run by AI coding agents. The
	// timeline index must already include them (--agents).
	IncludeAgents bool
	// StartDraft opens the model directly on the open-guide review. Used by
	// `histdx guide save` when a draft is frozen.
	StartDraft bool
	// DraftReplace lets the review replace a saved guide with the same name
	// without asking (the CLI --force flag).
	DraftReplace bool

	// RecordRun persists a command histdx executed, after it finishes.
	RecordRun func(cmd, cwd string, start time.Time, exit int) error
}

const animFrames = 18

// Model is the whole application state.
type Model struct {
	th        *Theme
	themeMode ThemeMode
	themeDark bool
	ix        *analyze.Index
	w         int
	h         int
	panelRows int // rows available to the day detail panel this frame
	now       time.Time

	mode Mode
	from Mode

	sel       time.Time // selected day, local midnight
	gridStart time.Time // Monday of the first rendered week
	weeks     int
	cellW     int

	frame     int
	noAnim    bool
	status    string
	statusSeq int

	query      string
	searchBest bool
	rawHits    []analyze.Hit
	hits       []analyze.Hit
	hitN       map[int64]int
	showAll    bool
	listIdx    int
	listScroll int

	day          *analyze.Day
	dayIdx       int
	dayScroll    int
	detail       *analyze.Event
	detailFrom   Mode
	detailScroll int
	listBack     Mode

	// catalog
	labels    map[string]Label
	labStore  LabelStore
	cats      []catEntry
	catIdx    int
	catScroll int
	catFilter string
	filtering bool
	catAll    bool
	form      *labelForm
	confirm   *confirmBox
	fam       []*analyze.Event
	famTitle  string

	review     *analyze.Review
	reviewWeek bool
	reviewBack Mode

	guideStore      GuideStore
	guides          []store.GuideSummary
	guide           *store.Guide
	guideIdx        int
	guideScroll     int
	guideListIdx    int
	guideListScroll int
	guideForm       *guideForm
	includeAgents   bool

	draft        *store.GuideDraft
	draftIdx     int
	draftScroll  int
	draftOnly    bool
	draftErr     string
	draftForm    *draftForm
	draftReplace bool

	slotTpl   *analyze.Template
	slotCmd   string
	slotSig   string
	slotDir   string
	slotNames []string
	slotVals  map[string]string
	slotCands map[string][]analyze.Candidate
	slotIdx   int
	slotEdit  bool
	slotInput []rune
	slotCur   int
	slotBack  Mode

	famNewest bool

	streamRows  []streamRow
	streamRow   int
	streamStart int

	doctor []string
	label  string
	record func(cmd, cwd string, start time.Time, exit int) error
}

// New builds the model over an index.
func New(opts Options) *Model {
	m := &Model{
		th:            NewTheme(opts.Theme, true),
		themeMode:     opts.Theme,
		themeDark:     true,
		ix:            opts.Index,
		w:             100,
		h:             32,
		now:           time.Now(),
		frame:         1,
		noAnim:        opts.NoAnim,
		doctor:        opts.Doctor,
		label:         opts.Title,
		labels:        map[string]Label{},
		labStore:      opts.Store,
		record:        opts.RecordRun,
		guideStore:    opts.Guides,
		includeAgents: opts.IncludeAgents,
		draftReplace:  opts.DraftReplace,
	}
	for _, l := range opts.Labels {
		m.labels[l.Signature] = l
	}
	if n := len(m.ix.Days); n > 0 {
		last := m.ix.Days[n-1].Date
		m.sel = last
	} else {
		t := m.now
		m.sel = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
	}
	if opts.NoAnim {
		m.frame = 999
	}
	m.layoutGrid()
	m.buildCatalog()
	m.refreshGuides()
	if opts.StartDraft && m.draft != nil {
		m.mode = ModeDraft
		m.draftOnly = true
		m.draftIdx, m.draftScroll = 0, 0
	}
	return m
}

// SetLabel overrides the wordmark, e.g. "histdx demo".
func (m *Model) SetLabel(s string) { m.label = s }

// ShowDetail opens the detail screen for one event.
func (m *Model) ShowDetail(ev *analyze.Event) { m.openDetail(ev, ModeTimeline) }

// ShowDay opens the full-screen list for one day.
func (m *Model) ShowDay(d *analyze.Day) {
	if d == nil {
		return
	}
	m.day = d
	m.sel = d.Date
	m.dayIdx, m.dayScroll = 0, 0
	m.mode = ModeDay
}

// Init starts the reveal animation and, in auto mode, asks the terminal for its
// background color.
func (m *Model) Init() tea.Cmd {
	var cmds []tea.Cmd
	if m.themeMode == ThemeAuto {
		cmds = append(cmds, requestBackground())
	}
	if !m.noAnim {
		cmds = append(cmds, m.tick())
	}
	return tea.Batch(cmds...)
}

func requestBackground() tea.Cmd {
	return func() tea.Msg { return tea.RequestBackgroundColor() }
}

func (m *Model) tick() tea.Cmd {
	return tea.Tick(22*time.Millisecond, func(time.Time) tea.Msg { return animMsg{} })
}

// Update handles messages.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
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
		m.layoutGrid()
		return m, nil
	case animMsg:
		if m.frame < animFrames {
			m.frame++
			return m, m.tick()
		}
		m.frame = 999
		return m, nil
	case statusMsg:
		if msg.seq == m.statusSeq {
			m.status = ""
		}
		return m, nil
	case tea.PasteMsg:
		if m.mode == ModeSearch {
			m.query += msg.String()
			m.runSearch()
		} else if m.mode == ModeCatalog && m.filtering {
			m.catFilter += msg.String()
			m.clampCat()
		} else if m.mode == ModeForm {
			m.form.insert(msg.String())
		}
		return m, nil
	case runDoneMsg:
		var recordErr error
		if msg.ran && m.record != nil {
			recordErr = m.record(msg.cmd, msg.dir, msg.start, msg.exit)
		}
		if msg.err != nil {
			return m, m.flash("run failed: " + msg.err.Error())
		}
		if recordErr != nil {
			return m, m.flash("finished; could not record: " + recordErr.Error())
		}
		return m, m.flash("command finished")
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m *Model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	switch m.mode {
	case ModeTimeline:
		return m.keyTimeline(k)
	case ModeSearch:
		return m.keySearch(k, msg)
	case ModeDay:
		return m.keyDay(k)
	case ModeDetail:
		return m.keyDetail(k)
	case ModeReview:
		return m.keyReview(k)
	case ModeSlots:
		return m.keySlots(k, msg)
	case ModeStream:
		return m.keyStream(k)
	case ModeCatalog:
		return m.keyCatalog(k, msg)
	case ModeFamily:
		return m.keyFamily(k)
	case ModeForm:
		return m.keyForm(k, msg)
	case ModeConfirm:
		return m.keyConfirm(k)
	case ModeGuides:
		return m.keyGuides(k)
	case ModeGuide:
		return m.keyGuide(k)
	case ModeGuideForm:
		return m.keyGuideForm(k, msg)
	case ModeDraft:
		return m.keyDraft(k)
	case ModeDraftForm:
		return m.keyDraftForm(k, msg)
	case ModeHelp:
		if k == "esc" || k == "q" || k == "?" || k == "enter" || k == " " {
			m.mode = m.from
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) keyTimeline(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "q":
		return m, tea.Quit
	case "?":
		m.from = ModeTimeline
		m.mode = ModeHelp
	case "/":
		m.mode = ModeSearch
		m.query = ""
		m.hits = nil
		m.listIdx, m.listScroll = 0, 0
	case "c":
		m.mode = ModeCatalog
		m.catFilter = ""
		m.filtering = false
		m.buildCatalog()
		m.clampCat()
	case "b":
		m.openGuides()
	case "left", "h":
		m.shiftDay(-1)
	case "right", "l":
		m.shiftDay(1)
	case "up", "k":
		m.shiftDay(-7)
	case "down", "j":
		m.shiftDay(7)
	case "g":
		m.sel = m.firstDay()
	case "G":
		m.sel = m.lastDay()
	case "t":
		m.sel = m.clampDay(m.today())
	case "enter":
		if d := m.ix.Day(m.sel); d != nil {
			m.day = d
			m.dayIdx, m.dayScroll = 0, 0
			m.mode = ModeDay
		}
	case "v":
		m.openReview(ModeTimeline, false)
	case "s":
		m.openStream()
	case "y":
		if d := m.ix.Day(m.sel); d != nil {
			return m.copy(dayClipboard(d))
		}
	}
	return m, nil
}

func (m *Model) keySearch(k string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k {
	case "esc":
		m.mode = ModeTimeline
		m.query = ""
		m.hits = nil
	case "enter":
		if ev := m.currentEvent(); ev != nil {
			m.openDetail(ev, ModeSearch)
		}
	case "up", "ctrl+k":
		m.moveCursor(-1)
	case "down", "ctrl+j":
		m.moveCursor(1)
	case "pgup":
		m.moveCursor(-m.listHeight())
	case "pgdown":
		m.moveCursor(m.listHeight())
	case "ctrl+n":
		m.moveCursor(1)
	case "ctrl+p":
		m.moveCursor(-1)
	case "backspace":
		m.query = trimLastRune(m.query)
		m.runSearch()
	case "ctrl+u":
		m.query = ""
		m.runSearch()
	case "ctrl+y":
		if ev := m.currentEvent(); ev != nil {
			return m.copy(ev.Cmd)
		}
	case "ctrl+l":
		if ev := m.currentEvent(); ev != nil {
			m.openFormFor(ev, ModeSearch)
		}
	case "ctrl+a":
		m.showAll = !m.showAll
		m.rebuildHits()
		m.listIdx, m.listScroll = 0, 0
	case "ctrl+s":
		m.searchBest = !m.searchBest
		m.runSearch()
	default:
		if t := printable(msg); t != "" {
			m.query += t
			m.runSearch()
		}
	}
	return m, nil
}

func (m *Model) keyDay(k string) (tea.Model, tea.Cmd) {
	sessions := m.daySessions()
	switch k {
	case "esc", "q":
		m.mode = ModeTimeline
	case "up", "k":
		m.moveDay(-1)
	case "down", "j":
		m.moveDay(1)
	case "pgup":
		m.moveDay(-m.dayHeight())
	case "pgdown":
		m.moveDay(m.dayHeight())
	case "g":
		m.dayIdx, m.dayScroll = 0, 0
	case "G":
		m.dayIdx = len(sessions) - 1
		m.clampDayScroll()
	case "enter":
		if m.dayIdx >= 0 && m.dayIdx < len(sessions) {
			s := sessions[m.dayIdx]
			m.fam = reverseEvents(s.Events)
			m.famNewest = true
			m.famTitle = s.Title()
			m.listBack = ModeDay
			m.listIdx, m.listScroll = 0, 0
			m.mode = ModeFamily
		}
	case "v":
		m.openReview(ModeDay, false)
	case "b":
		if m.dayIdx >= 0 && m.dayIdx < len(sessions) {
			m.openGuideForm(sessions[m.dayIdx])
		}
	case "?":
		m.from = ModeDay
		m.mode = ModeHelp
	}
	return m, nil
}

func (m *Model) daySessions() []*analyze.Session {
	return m.ix.SessionsOn(m.sel)
}

func (m *Model) dayHeight() int {
	h := (m.h - 5) / 2
	if h < 1 {
		h = 1
	}
	return h
}

func (m *Model) moveDay(d int) {
	n := len(m.daySessions())
	if n == 0 {
		return
	}
	m.dayIdx += d
	if m.dayIdx < 0 {
		m.dayIdx = 0
	}
	if m.dayIdx >= n {
		m.dayIdx = n - 1
	}
	m.clampDayScroll()
}

func (m *Model) clampDayScroll() {
	n := len(m.daySessions())
	if n == 0 {
		m.dayIdx, m.dayScroll = 0, 0
		return
	}
	if m.dayIdx >= n {
		m.dayIdx = n - 1
	}
	h := m.dayHeight()
	if m.dayIdx < m.dayScroll {
		m.dayScroll = m.dayIdx
	}
	if m.dayIdx >= m.dayScroll+h {
		m.dayScroll = m.dayIdx - h + 1
	}
	if m.dayScroll < 0 {
		m.dayScroll = 0
	}
}

func (m *Model) openReview(from Mode, week bool) {
	m.reviewBack = from
	m.reviewWeek = week
	m.refreshReview()
	m.mode = ModeReview
}

func (m *Model) refreshReview() {
	if m.reviewWeek {
		m.review = m.ix.ReviewWeek(m.sel)
	} else {
		m.review = m.ix.ReviewDay(m.sel)
	}
}

func (m *Model) keyReview(k string) (tea.Model, tea.Cmd) {
	step := 1
	if m.reviewWeek {
		step = 7
	}
	switch k {
	case "esc", "q":
		m.mode = m.reviewBack
	case "tab", "w":
		m.reviewWeek = !m.reviewWeek
		m.refreshReview()
	case "h", "left":
		m.sel = m.clampDay(m.sel.AddDate(0, 0, -step))
		m.refreshReview()
	case "l", "right":
		m.sel = m.clampDay(m.sel.AddDate(0, 0, step))
		m.refreshReview()
	case "t":
		m.sel = m.clampDay(m.today())
		m.refreshReview()
	case "y":
		if m.review != nil {
			return m.copy(m.review.Text())
		}
	}
	return m, nil
}

func (m *Model) keyDetail(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "esc", "q":
		m.mode = m.detailFrom
	case "y":
		if m.detail != nil {
			return m.copy(m.detail.Cmd)
		}
	case "up", "k":
		if m.detailScroll > 0 {
			m.detailScroll--
		}
	case "down", "j":
		m.detailScroll++
	case "pgup":
		m.detailScroll -= 10
		if m.detailScroll < 0 {
			m.detailScroll = 0
		}
	case "pgdown":
		m.detailScroll += 10
	case "n":
		m.stepDetail(1)
	case "p":
		m.stepDetail(-1)
	case "r":
		if m.detail != nil {
			return m.askRun(m.detail.Cmd, m.detail.CWD, analyze.Family(m.detail.Cmd))
		}
	case "l":
		m.openFormFor(m.detail, ModeDetail)
	case "?":
		m.from = ModeDetail
		m.mode = ModeHelp
	}
	return m, nil
}

func (m *Model) stepDetail(dir int) {
	if m.detail == nil {
		return
	}
	before, after := m.ix.Neighbors(m.detail.ID, 1)
	var next *analyze.Event
	if dir > 0 && len(after) > 0 {
		next = after[0]
	}
	if dir < 0 && len(before) > 0 {
		next = before[0]
	}
	if next != nil {
		m.detail = next
		m.detailScroll = 0
	}
}

func (m *Model) openDetail(ev *analyze.Event, from Mode) {
	m.detail = ev
	m.detailFrom = from
	m.detailScroll = 0
	m.mode = ModeDetail
}

func (m *Model) copy(s string) (tea.Model, tea.Cmd) {
	m.status = "copied to clipboard"
	m.statusSeq++
	seq := m.statusSeq
	return m, tea.Batch(
		tea.SetClipboard(s),
		tea.Tick(1800*time.Millisecond, func(time.Time) tea.Msg { return statusMsg{seq} }),
	)
}

func (m *Model) shiftDay(d int) {
	m.sel = m.clampDay(m.sel.AddDate(0, 0, d))
}

func (m *Model) clampDay(t time.Time) time.Time {
	t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
	first, last := m.firstDay(), m.lastDay()
	if len(m.ix.Days) == 0 {
		return t
	}
	if t.Before(first) {
		return first
	}
	if t.After(last) {
		return last
	}
	return t
}

func (m *Model) firstDay() time.Time {
	if len(m.ix.Days) == 0 {
		return m.today()
	}
	return m.ix.Days[0].Date
}

func (m *Model) lastDay() time.Time {
	if len(m.ix.Days) == 0 {
		return m.today()
	}
	return m.ix.Days[len(m.ix.Days)-1].Date
}

func (m *Model) today() time.Time {
	t := time.Now()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
}

// layoutGrid sizes the heatmap to the current span and terminal width.
func (m *Model) layoutGrid() {
	if len(m.ix.Days) == 0 {
		return
	}
	first := m.firstDay()
	last := m.lastDay()
	start := monday(first)
	weeks := int(math.Round(last.Sub(start).Hours()/24))/7 + 1
	if weeks < 12 {
		start = start.AddDate(0, 0, -7*(12-weeks))
		weeks = 12
	}
	if weeks > 53 {
		start = start.AddDate(0, 0, 7*(weeks-53))
		weeks = 53
	}
	m.gridStart = start
	m.weeks = weeks

	avail := m.w - 4
	if m.split() {
		avail = m.leftWidth() - 4
	}
	cw := avail / weeks
	if cw > 4 {
		cw = 4
	}
	if cw < 1 {
		cw = 1
	}
	m.cellW = cw
}

func (m *Model) split() bool {
	// A short history gets the full-width daily pulse instead of a split.
	return m.w >= 112 && m.ix.Span() >= 56
}

func (m *Model) leftWidth() int {
	left := m.w / 2
	if left < 56 {
		left = 56
	}
	if left > 74 {
		left = 74
	}
	return left
}

func (m *Model) runSearch() {
	if m.searchBest {
		m.rawHits = m.ix.SearchRanked(m.query, 400)
	} else {
		m.rawHits = m.ix.Search(m.query, 400)
	}
	m.rebuildHits()
	m.listIdx = 0
	m.listScroll = 0
}

// rebuildHits collapses identical commands into one row with a ×N badge,
// unless the user asked for every occurrence. A wall of `docker ps` is not
// search results, it is noise.
func (m *Model) rebuildHits() {
	if m.showAll {
		m.hitN = map[int64]int{}
		m.hits = m.rawHits
		return
	}
	m.hits, m.hitN = collapseHits(m.rawHits)
}

// collapseHits folds identical commands into one row and counts the copies.
// The first occurrence wins, which is the newest because search is newest-first.
func collapseHits(hits []analyze.Hit) ([]analyze.Hit, map[int64]int) {
	counts := map[int64]int{}
	seen := map[string]int{}
	out := make([]analyze.Hit, 0, len(hits))
	for _, h := range hits {
		key := analyze.CmdKey(h.Ev.Cmd)
		if idx, ok := seen[key]; ok {
			counts[out[idx].Ev.ID]++
			continue
		}
		seen[key] = len(out)
		out = append(out, h)
	}
	return out, counts
}

func (m *Model) moveCursor(d int) {
	n := m.listLen()
	if n == 0 {
		return
	}
	m.listIdx += d
	if m.listIdx < 0 {
		m.listIdx = 0
	}
	if m.listIdx >= n {
		m.listIdx = n - 1
	}
	m.clampScroll()
}

func (m *Model) clampScroll() {
	h := m.listHeight()
	if h < 1 {
		h = 1
	}
	if m.listIdx < m.listScroll {
		m.listScroll = m.listIdx
	}
	if m.listIdx >= m.listScroll+h {
		m.listScroll = m.listIdx - h + 1
	}
	if m.listScroll < 0 {
		m.listScroll = 0
	}
}

func (m *Model) listHeight() int {
	if m.mode == ModeSearch {
		return m.h - 6
	}
	return m.h - 5
}

func (m *Model) listLen() int {
	if m.mode == ModeSearch {
		return len(m.hits)
	}
	if m.mode == ModeFamily {
		return len(m.fam)
	}
	return len(m.dayEvents())
}

// dayEvents returns the day's events newest-first.
func (m *Model) dayEvents() []*analyze.Event {
	if m.day == nil {
		return nil
	}
	out := make([]*analyze.Event, 0, len(m.day.Events))
	for i := len(m.day.Events) - 1; i >= 0; i-- {
		out = append(out, m.day.Events[i])
	}
	return out
}

func (m *Model) currentEvent() *analyze.Event {
	switch m.mode {
	case ModeSearch:
		if m.listIdx >= 0 && m.listIdx < len(m.hits) {
			return m.hits[m.listIdx].Ev
		}
	case ModeDay:
		evs := m.dayEvents()
		if m.listIdx >= 0 && m.listIdx < len(evs) {
			return evs[m.listIdx]
		}
	case ModeFamily:
		if m.listIdx >= 0 && m.listIdx < len(m.fam) {
			return m.fam[m.listIdx]
		}
	}
	return nil
}

func dayClipboard(d *analyze.Day) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s · %d commands\n", d.Date.Format("Mon Jan 2, 2006"), d.Count)
	for _, e := range d.Events {
		fmt.Fprintf(&b, "%s  %s\n", e.Time().Format("15:04"), e.Cmd)
	}
	return b.String()
}

func printable(msg tea.KeyPressMsg) string {
	t := msg.Key().Text
	if t == "" && msg.String() == "space" {
		return " "
	}
	if t == "" {
		if r := msg.String(); len([]rune(r)) == 1 {
			t = r
		}
	}
	for _, r := range t {
		if r < 0x20 || r == 0x7f {
			return ""
		}
	}
	return t
}

func trimLastRune(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return string(r[:len(r)-1])
}

func noColor() bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return true
	}
	if os.Getenv("CLICOLOR") == "0" {
		return true
	}
	return false
}
