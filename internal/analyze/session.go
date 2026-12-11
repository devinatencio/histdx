package analyze

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Session boundaries. A session is a stretch of work in one project: long
// enough gaps start a new one, and switching projects only does so after a
// short pause, because quick directory hops are usually the same task.
const (
	SessionGap    = 20 * time.Minute
	SessionSwitch = 5 * time.Minute
)

// maxCmdDuration caps how much a single command can extend its session. A
// forgotten `tail -f` should not swallow the afternoon.
const maxCmdDuration = 10 * time.Minute

// Retry is a command family that failed and later succeeded inside a session.
type Retry struct {
	Sig   string
	Fails int
}

// Session is a contiguous stretch of work.
type Session struct {
	Start      time.Time
	End        time.Time
	Project    string // display name (repo basename or path)
	ProjectKey string // repo root or cwd
	Day        string // start date, YYYY-MM-DD
	Events     []*Event
	Fails      int
	Known      int // events with a real exit code
	Approx     int // events with estimated timestamps
	MeasuredMS int64
	Tools      []Count
	Retries    []Retry
}

// Span is how long the session lasted, wall clock.
func (s *Session) Span() time.Duration {
	if s.End.Before(s.Start) {
		return 0
	}
	return s.End.Sub(s.Start)
}

// Title is the one-line label used in lists.
func (s *Session) Title() string {
	prefix := ""
	if s.Approx > 0 {
		prefix = "~"
	}
	return prefix + s.Start.Format("15:04") + "–" + s.End.Format("15:04") + "  " + s.Project
}

// ProjectLabel turns a project root into a short display name.
func ProjectLabel(root string) string {
	if root == "" {
		return "—"
	}
	if home, err := os.UserHomeDir(); err == nil && root == home {
		return "~"
	}
	base := filepath.Base(root)
	if base == "/" || base == "." {
		return root
	}
	return base
}

type projector struct {
	cache map[string]string
}

func newProjector() *projector { return &projector{cache: map[string]string{}} }

// project returns the nearest git root containing cwd, or cwd itself.
func (p *projector) project(cwd string) string {
	if cwd == "" {
		return ""
	}
	if v, ok := p.cache[cwd]; ok {
		return v
	}
	// Only walk absolute paths. A relative cwd (test data, odd imports) would
	// otherwise resolve against the process's own directory and find its .git.
	if !filepath.IsAbs(cwd) {
		p.cache[cwd] = cwd
		return cwd
	}
	root := cwd
	d := cwd
	for i := 0; i < 32; i++ {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			root = d
			break
		}
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}
	p.cache[cwd] = root
	return root
}

// buildSessions fills ix.Sessions and the per-day lookup.
func (ix *Index) buildSessions() {
	ix.projects = newProjector()
	var out []*Session
	var cur *Session
	var prev *Event
	var prevProj string

	for _, e := range ix.Events {
		proj := ix.projects.project(e.CWD)
		if cur == nil {
			cur = ix.newSession(e, proj)
			out = append(out, cur)
		} else {
			gap := e.Time().Sub(endOf(prev))
			if gap < 0 {
				gap = 0
			}
			// Compare with the previous command's project, not the project the
			// session started in: after a quick hop, staying in the new
			// directory should not split merely because the session began
			// somewhere else.
			if gap > SessionGap || (gap > SessionSwitch && proj != prevProj) {
				cur = ix.newSession(e, proj)
				out = append(out, cur)
			}
		}
		cur.Events = append(cur.Events, e)
		if e.Approx {
			cur.Approx++
		}
		if e.DurationMS > 0 {
			cur.MeasuredMS += e.DurationMS
		}
		prev = e
		prevProj = proj
	}

	for _, s := range out {
		last := s.Events[len(s.Events)-1]
		s.End = endOf(last)
		s.Day = s.Start.Format("2006-01-02")
		s.ProjectKey, s.Project = projectSummary(s.Events, ix.projects)
		for _, e := range s.Events {
			if e.Exit >= 0 {
				s.Known++
				if e.Exit > 0 {
					s.Fails++
				}
			}
		}
		s.Tools = topN(countTools(s.Events), 4)
		s.Retries = sessionRetries(s.Events)
	}

	ix.Sessions = out
	ix.sessionsByDay = map[string][]*Session{}
	projKnown := 0
	for _, s := range out {
		ix.sessionsByDay[s.Day] = append(ix.sessionsByDay[s.Day], s)
		if s.ProjectKey != "" {
			projKnown++
		}
	}
	ix.projKnown = projKnown
}

// ProjectCoverage returns the fraction of sessions with a known working
// directory (0 = none, 1 = all).
func (ix *Index) ProjectCoverage() float64 {
	if len(ix.Sessions) == 0 {
		return 0
	}
	return float64(ix.projKnown) / float64(len(ix.Sessions))
}

func (ix *Index) newSession(e *Event, proj string) *Session {
	return &Session{Start: e.Time(), ProjectKey: proj, Project: ProjectLabel(proj)}
}

// endOf estimates when a command finished without letting one long-running
// command dominate the session.
func endOf(e *Event) time.Time {
	t := e.Time()
	if e.DurationMS > 0 {
		d := time.Duration(e.DurationMS) * time.Millisecond
		if d > maxCmdDuration {
			d = maxCmdDuration
		}
		t = t.Add(d)
	}
	return t
}

// projectScore is the weighted work in one project during a session.
type projectScore struct {
	key   string
	count int
	ms    int64
	first int
}

// projectSummary picks the session's project by measured time, with a
// one-second-per-command floor so instant commands still count. If no project
// has a clear majority, the display label becomes "mixed · top +N" while the
// project key stays the largest one for grouping.
func projectSummary(evs []*Event, p *projector) (string, string) {
	scores := map[string]*projectScore{}
	order := make([]string, 0, 4)
	anyDuration := false
	for _, e := range evs {
		k := p.project(e.CWD)
		if k == "" {
			continue
		}
		ps := scores[k]
		if ps == nil {
			ps = &projectScore{key: k, first: len(order)}
			scores[k] = ps
			order = append(order, k)
		}
		ps.count++
		if e.DurationMS >= 0 {
			anyDuration = true
			if e.DurationMS > 0 {
				ps.ms += e.DurationMS
			}
		}
	}
	if len(order) == 0 {
		return "", ProjectLabel("")
	}
	weight := func(ps *projectScore) int64 {
		if anyDuration {
			return ps.ms + int64(ps.count)*1000
		}
		return int64(ps.count) * 1000
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := scores[order[i]], scores[order[j]]
		if wa, wb := weight(a), weight(b); wa != wb {
			return wa > wb
		}
		if a.count != b.count {
			return a.count > b.count
		}
		return a.first < b.first
	})
	top := scores[order[0]]
	total := int64(0)
	for _, k := range order {
		total += weight(scores[k])
	}
	if len(order) == 1 || total == 0 || weight(top)*100 >= total*60 {
		return top.key, ProjectLabel(top.key)
	}
	label := "mixed · " + ProjectLabel(top.key)
	if len(order) == 2 {
		label += " + " + ProjectLabel(scores[order[1]].key)
	} else {
		label += fmt.Sprintf(" +%d", len(order)-1)
	}
	return top.key, label
}

func sessionRetries(evs []*Event) []Retry {
	type state struct {
		fails     int
		seenFail  bool
		succeeded bool
	}
	m := map[string]*state{}
	var order []string
	for _, e := range evs {
		sig := Family(e.Cmd)
		st := m[sig]
		if st == nil {
			st = &state{}
			m[sig] = st
			order = append(order, sig)
		}
		if e.Exit > 0 {
			st.fails++
			st.seenFail = true
		} else if st.seenFail {
			st.succeeded = true
		}
	}
	var out []Retry
	for _, sig := range order {
		st := m[sig]
		if st.seenFail && st.succeeded && st.fails > 0 {
			out = append(out, Retry{Sig: sig, Fails: st.fails})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Fails != out[j].Fails {
			return out[i].Fails > out[j].Fails
		}
		return out[i].Sig < out[j].Sig
	})
	if len(out) > 3 {
		out = out[:3]
	}
	return out
}

// SessionsOn returns the sessions that overlap a calendar day, newest first.
func (ix *Index) SessionsOn(day time.Time) []*Session {
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.Local)
	end := start.AddDate(0, 0, 1)
	var out []*Session
	for i := len(ix.Sessions) - 1; i >= 0; i-- {
		s := ix.Sessions[i]
		if s.End.After(start) && s.Start.Before(end) {
			out = append(out, s)
		}
	}
	return out
}

// ProjectStat is one row of the review's project breakdown.
type ProjectStat struct {
	Key      string
	Name     string
	Wall     time.Duration
	Commands int
	Fails    int
	Sessions int
}

// Review is the aggregate behind the day/week screen.
type Review struct {
	Label     string
	From      time.Time
	To        time.Time
	Sessions  []*Session
	Events    int
	Fails     int
	Known     int
	Wall      time.Duration
	Longest   time.Duration
	Projects  []ProjectStat
	Retries   []Retry
	Busiest   string
	BusiestN  int
	NoContext bool
	Empty     bool
}

// ReviewDay builds the review for one calendar day.
func (ix *Index) ReviewDay(day time.Time) *Review {
	from := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.Local)
	to := from.AddDate(0, 0, 1)
	return ix.review(from, to, from.Format("Mon Jan 2"), ix.SessionsOn(from))
}

// ReviewWeek builds the review for the week containing day (Monday start).
func (ix *Index) ReviewWeek(day time.Time) *Review {
	from := mondayOf(day)
	to := from.AddDate(0, 0, 7)
	var sessions []*Session
	for _, s := range ix.Sessions {
		if s.End.After(from) && s.Start.Before(to) {
			sessions = append(sessions, s)
		}
	}
	return ix.review(from, to, "week of "+from.Format("Jan 2"), sessions)
}

func mondayOf(t time.Time) time.Time {
	t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
	wd := (int(t.Weekday()) + 6) % 7
	return t.AddDate(0, 0, -wd)
}

func (ix *Index) review(from, to time.Time, label string, sessions []*Session) *Review {
	r := &Review{Label: label, From: from, To: to, Sessions: sessions}
	if len(sessions) == 0 {
		r.Empty = true
		return r
	}
	byProject := map[string]*ProjectStat{}
	var order []string
	retryN := map[string]int{}
	var retryOrder []string
	dayCmds := map[string]int{}

	for _, s := range sessions {
		r.Events += len(s.Events)
		r.Fails += s.Fails
		r.Known += s.Known
		r.Wall += s.Span()
		if s.Span() > r.Longest {
			r.Longest = s.Span()
		}
		ps := byProject[s.ProjectKey]
		if ps == nil {
			ps = &ProjectStat{Key: s.ProjectKey, Name: ProjectLabel(s.ProjectKey)}
			byProject[s.ProjectKey] = ps
			order = append(order, s.ProjectKey)
		}
		ps.Wall += s.Span()
		ps.Commands += len(s.Events)
		ps.Fails += s.Fails
		ps.Sessions++
		dayCmds[s.Day] += len(s.Events)
		for _, rt := range s.Retries {
			if _, ok := retryN[rt.Sig]; !ok {
				retryOrder = append(retryOrder, rt.Sig)
			}
			retryN[rt.Sig] += rt.Fails
		}
	}

	for _, k := range order {
		r.Projects = append(r.Projects, *byProject[k])
	}
	r.NoContext = len(r.Projects) == 1 && r.Projects[0].Key == ""
	sort.Slice(r.Projects, func(i, j int) bool {
		if r.Projects[i].Wall != r.Projects[j].Wall {
			return r.Projects[i].Wall > r.Projects[j].Wall
		}
		return r.Projects[i].Name < r.Projects[j].Name
	})
	for _, sig := range retryOrder {
		r.Retries = append(r.Retries, Retry{Sig: sig, Fails: retryN[sig]})
	}
	for day, n := range dayCmds {
		if n > r.BusiestN || (n == r.BusiestN && day > r.Busiest) {
			r.Busiest, r.BusiestN = day, n
		}
	}
	sort.Slice(r.Retries, func(i, j int) bool {
		if r.Retries[i].Fails != r.Retries[j].Fails {
			return r.Retries[i].Fails > r.Retries[j].Fails
		}
		return r.Retries[i].Sig < r.Retries[j].Sig
	})
	if len(r.Retries) > 3 {
		r.Retries = r.Retries[:3]
	}
	return r
}

// SuccessRate is 100 - failure percentage, rounded.
func (r *Review) SuccessRate() int {
	if r.Events == 0 {
		return 0
	}
	return 100 * (r.Events - r.Fails) / r.Events
}

// FailurePct is the share of known commands that failed, rounded.
func (r *Review) FailurePct() int {
	if r.Known == 0 {
		return 0
	}
	return (100*r.Fails + r.Known/2) / r.Known
}

// HumanWall formats a duration for humans: <1m, 42m, 3h 12m.
func HumanWall(d time.Duration) string {
	if d <= 0 {
		return "0m"
	}
	if d < time.Minute {
		return "<1m"
	}
	m := int(d.Minutes() + 0.5)
	if m < 60 {
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dh %02dm", m/60, m%60)
}

// Plural renders "1 session" / "3 sessions", with thousands separators.
func Plural(n int, word string) string {
	s := comma(n) + " " + word
	if n != 1 {
		s += "s"
	}
	return s
}

// Text renders the review as a plain block that pastes cleanly into chat.
func (r *Review) Text() string {
	var b strings.Builder
	b.WriteString("histdx · " + r.Label + "\n")
	if r.Empty {
		b.WriteString("no sessions recorded\n")
		return b.String()
	}
	line := fmt.Sprintf("%s across %s · %s", HumanWall(r.Wall), Plural(len(r.Sessions), "session"), Plural(r.Events, "command"))
	if !r.NoContext {
		line += " · " + Plural(len(r.Projects), "project")
	}
	b.WriteString(line + "\n\n")

	if r.NoContext {
		b.WriteString("no directory context — run `histdx init` to record cwd and exit codes\n")
	} else {
		maxWall := time.Duration(1)
		for _, p := range r.Projects {
			if p.Wall > maxWall {
				maxWall = p.Wall
			}
		}
		nameW := 0
		for _, p := range r.Projects {
			if len(p.Name) > nameW {
				nameW = len(p.Name)
			}
		}
		if nameW > 14 {
			nameW = 14
		}
		if nameW < 6 {
			nameW = 6
		}
		for _, p := range r.Projects {
			n := int(20 * float64(p.Wall) / float64(maxWall))
			if n < 1 {
				n = 1
			}
			name := p.Name
			if len(name) > nameW {
				name = name[:nameW-1] + "…"
			}
			fmt.Fprintf(&b, "%-*s %6s  %s\n", nameW, name, HumanWall(p.Wall), strings.Repeat("█", n))
		}
		b.WriteString("\n")
	}

	if r.Known == 0 {
		b.WriteString("exit codes not recorded")
	} else if r.Fails == 0 {
		b.WriteString("no failures")
	} else if r.Known == r.Events {
		fmt.Fprintf(&b, "failed %d (%d%%)", r.Fails, r.FailurePct())
	} else {
		fmt.Fprintf(&b, "failed %d (%d%% of known)", r.Fails, r.FailurePct())
	}
	if len(r.Retries) > 0 {
		fmt.Fprintf(&b, " · retried `%s` %d×", r.Retries[0].Sig, r.Retries[0].Fails)
	}
	fmt.Fprintf(&b, " · longest focus %s\n", HumanWall(r.Longest))
	return b.String()
}

func comma(n int) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var out []byte
	pre := len(s) % 3
	if pre > 0 {
		out = append(out, s[:pre]...)
		out = append(out, ',')
	}
	for i := pre; i < len(s); i += 3 {
		out = append(out, s[i:i+3]...)
		if i+3 < len(s) {
			out = append(out, ',')
		}
	}
	return string(out)
}
