// Package analyze turns raw events into the shapes the UI needs: days,
// tool breakdowns, heatmap levels, search ranking and explanations.
package analyze

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sahilm/fuzzy"

	"hist/internal/store"
)

// Event is a stored event with derived fields cached at load time.
type Event struct {
	store.Event
	Lower string
	Tool  string
	Sig   string
}

// Count is a named tally.
type Count struct {
	Name string
	N    int
}

// Day aggregates one calendar day.
type Day struct {
	Date   time.Time
	Events []*Event
	Count  int
	Fails  int
	Tools  []Count
	Dirs   []Count
}

// Index is the in-memory view of all history.
type Index struct {
	Events   []*Event
	Days     []*Day
	ByKey    map[string]*Day
	First    time.Time
	Last     time.Time
	Tools    []Count
	Hours    [24]int
	CmdN     map[string]int
	Fails    int
	Redacted int
	HasCWD   bool
	pos      map[int64]int
	levels   [5]int

	Clusters     []*Cluster
	ClusterBySig map[string]*Cluster

	Sessions      []*Session
	sessionsByDay map[string][]*Session
	projects      *projector
	projKnown     int // sessions with a known working directory
}

// Build indexes events (which must be sorted by time).
func Build(raw []store.Event) *Index {
	ix := &Index{
		ByKey: map[string]*Day{},
		CmdN:  map[string]int{},
		pos:   map[int64]int{},
	}
	toolN := map[string]int{}
	for i := range raw {
		e := &Event{Event: raw[i]}
		e.Lower = strings.ToLower(e.Cmd)
		e.Tool = ToolOf(e.Cmd)
		e.Sig = Signature(e.Cmd)
		ix.Events = append(ix.Events, e)
		ix.pos[e.ID] = i

		key := e.Time().Format("2006-01-02")
		d := ix.ByKey[key]
		if d == nil {
			y, m, dd := e.Time().Date()
			d = &Day{Date: time.Date(y, m, dd, 0, 0, 0, 0, time.Local)}
			ix.ByKey[key] = d
			ix.Days = append(ix.Days, d)
		}
		d.Events = append(d.Events, e)
		d.Count++
		if e.Exit > 0 {
			d.Fails++
			ix.Fails++
		}
		if e.Redacted {
			ix.Redacted++
		}
		if e.CWD != "" {
			ix.HasCWD = true
		}
		toolN[e.Tool]++
		ix.CmdN[e.Cmd]++
		ix.Hours[e.Time().Hour()]++
	}
	sort.Slice(ix.Days, func(i, j int) bool { return ix.Days[i].Date.Before(ix.Days[j].Date) })
	if n := len(ix.Events); n > 0 {
		ix.First = ix.Events[0].Time()
		ix.Last = ix.Events[n-1].Time()
	}
	ix.Tools = topN(toolN, 8)
	for _, d := range ix.Days {
		d.Tools = topN(countTools(d.Events), 5)
		d.Dirs = topN(countDirs(d.Events), 4)
	}
	ix.computeLevels()
	ix.buildClusters()
	ix.buildSessions()
	return ix
}

func (ix *Index) computeLevels() {
	var counts []int
	for _, d := range ix.Days {
		if d.Count > 0 {
			counts = append(counts, d.Count)
		}
	}
	if len(counts) == 0 {
		ix.levels = [5]int{0, 1, 2, 3, 4}
		return
	}
	sort.Ints(counts)
	q := func(p float64) int {
		i := int(math.Floor(p * float64(len(counts)-1)))
		return counts[i]
	}
	l := [5]int{0, q(0.25), q(0.50), q(0.75), q(0.92)}
	// Enforce monotonic, non-zero thresholds so levels never collapse.
	for i := 1; i < 5; i++ {
		if l[i] < l[i-1]+1 {
			l[i] = l[i-1] + 1
		}
	}
	ix.levels = l
}

// Level maps a day's command count to 0..4 for the heatmap.
func (ix *Index) Level(n int) int {
	if n <= 0 {
		return 0
	}
	lv := 1
	for i := 1; i < 5; i++ {
		if n >= ix.levels[i] {
			lv = i
		}
	}
	return lv
}

// Day returns the aggregate for a date, or nil.
func (ix *Index) Day(t time.Time) *Day {
	return ix.ByKey[t.In(time.Local).Format("2006-01-02")]
}

// DayStats returns totals for a whole period.
func (ix *Index) ActiveDays() int { return len(ix.Days) }

// Span returns the number of days covered, inclusive.
func (ix *Index) Span() int {
	if len(ix.Days) == 0 {
		return 0
	}
	return int(ix.Last.Sub(ix.First).Hours()/24) + 1
}

// TopIn returns the busiest day.
func (ix *Index) TopIn() *Day {
	var best *Day
	for _, d := range ix.Days {
		if best == nil || d.Count > best.Count {
			best = d
		}
	}
	return best
}

// Neighbors returns up to n events before and after the event with id.
func (ix *Index) Neighbors(id int64, n int) (before, after []*Event) {
	i, ok := ix.pos[id]
	if !ok {
		return nil, nil
	}
	for j := i - n; j < i; j++ {
		if j >= 0 {
			before = append(before, ix.Events[j])
		}
	}
	for j := i + 1; j <= i+n && j < len(ix.Events); j++ {
		after = append(after, ix.Events[j])
	}
	return
}

// Hit is a ranked search result.
type Hit struct {
	Ev    *Event
	Score int
}

// Search ranks events for a query. It is deliberately deterministic: substring
// matches for every token, boosted by recency, frequency and word boundaries,
// with a fuzzy pass as a fallback for typos. No model, no latency.
// Search returns matches newest-first. History is a timeline, and the date
// column should read like one; relevance still decides *whether* a row matches.
func (ix *Index) Search(q string, limit int) []Hit { return ix.search(q, limit, false) }

// SearchRanked orders the same matches by match quality instead of time.
func (ix *Index) SearchRanked(q string, limit int) []Hit { return ix.search(q, limit, true) }

func (ix *Index) search(q string, limit int, byScore bool) []Hit {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return nil
	}
	tokens := strings.Fields(q)
	now := time.Now()
	hits := make([]Hit, 0, 64)
	matched := map[int64]bool{}

	for _, e := range ix.Events {
		hay := e.Lower + "\x00" + strings.ToLower(e.CWD)
		score := 0
		ok := true
		for _, t := range tokens {
			pos := strings.Index(hay, t)
			if pos < 0 {
				ok = false
				break
			}
			score += 120 - min(pos, 100)
			if pos == 0 || hay[pos-1] == ' ' || hay[pos-1] == '/' || hay[pos-1] == '\x00' ||
				hay[pos-1] == '=' || hay[pos-1] == '-' || hay[pos-1] == '_' {
				score += 60
			}
		}
		if !ok {
			continue
		}
		score += int(60 / (1 + now.Sub(e.Time()).Hours()/24/30))
		score += int(math.Log1p(float64(ix.CmdN[e.Cmd])) * 9)
		if e.Exit > 0 {
			score += 5 // failures are what people search for
		}
		hits = append(hits, Hit{Ev: e, Score: score})
		matched[e.ID] = true
	}

	sort.SliceStable(hits, func(i, j int) bool {
		if byScore && hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Ev.TS > hits[j].Ev.TS
	})

	// Fuzzy fallback for skips and abbreviations ("dkr" -> docker). Only used
	// when exact matching came up short, and always ranked *below* any exact
	// match: the two scoring scales are not comparable.
	out := hits
	if len(tokens) > 0 && len(hits) < 8 && len(q) >= 3 {
		corpus := make([]string, len(ix.Events))
		for i, e := range ix.Events {
			corpus[i] = e.Lower
		}
		var extra []Hit
		for _, m := range fuzzy.Find(q, corpus) {
			e := ix.Events[m.Index]
			if matched[e.ID] {
				continue
			}
			extra = append(extra, Hit{Ev: e, Score: m.Score})
			matched[e.ID] = true
			if len(extra) >= limit {
				break
			}
		}
		sort.SliceStable(extra, func(i, j int) bool { return extra[i].Score > extra[j].Score })
		out = append(out, extra...)
	}

	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// CmdStats summarizes how often one exact command has been used.
type CmdStats struct {
	N      int
	Fails  int
	Known  int // events with a real exit code
	Last   time.Time
	TopCWD string
}

// StatsFor scans for one exact command. Cheap enough for on-demand detail views.
func (ix *Index) StatsFor(cmd string) CmdStats {
	var s CmdStats
	dirs := map[string]int{}
	for _, e := range ix.Events {
		if e.Cmd != cmd {
			continue
		}
		s.N++
		if e.Exit >= 0 {
			s.Known++
			if e.Exit > 0 {
				s.Fails++
			}
		}
		if t := e.Time(); t.After(s.Last) {
			s.Last = t
		}
		if e.CWD != "" {
			dirs[e.CWD]++
		}
	}
	s.TopCWD = topName(dirs)
	return s
}

func topName(m map[string]int) string {
	best, n := "", -1
	for k, v := range m {
		if v > n {
			best, n = k, v
		}
	}
	return best
}

// Related returns the commands most often run near e (same hour, same dir).
func (ix *Index) Related(e *Event, limit int) []Count {
	n := map[string]int{}
	for _, o := range ix.Events {
		if o.ID == e.ID || o.Tool == e.Tool {
			continue
		}
		if o.CWD != "" && o.CWD == e.CWD && abs64(o.TS-e.TS) < 900 {
			n[o.Tool]++
		}
	}
	out := topN(n, limit)
	return out
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func countTools(evs []*Event) map[string]int {
	m := map[string]int{}
	for _, e := range evs {
		m[e.Tool]++
	}
	return m
}

func countDirs(evs []*Event) map[string]int {
	m := map[string]int{}
	for _, e := range evs {
		if e.CWD == "" {
			continue
		}
		m[ShortHome(e.CWD)]++
	}
	return m
}

func topN(m map[string]int, n int) []Count {
	out := make([]Count, 0, len(m))
	for k, v := range m {
		out = append(out, Count{k, v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}

var wrappers = map[string]bool{
	"sudo": true, "doas": true, "command": true, "builtin": true,
	"time": true, "nohup": true, "exec": true, "env": true, "xargs": true,
}

// ToolOf extracts the program being run, skipping wrappers and env prefixes.
func ToolOf(cmd string) string {
	fields := strings.Fields(cmd)
	for i := 0; i < len(fields) && i < 4; i++ {
		f := fields[i]
		if f == "" || strings.HasPrefix(f, "#") {
			continue
		}
		if strings.Contains(f, "=") && !strings.Contains(f, "/") && i+1 < len(fields) {
			continue // VAR=value prefix
		}
		if wrappers[f] {
			continue
		}
		base := filepath.Base(f)
		if base == "." || base == "/" {
			continue
		}
		return base
	}
	return "?"
}

// Signature is a stable label for a command family: the tool plus up to two
// non-flag words. `docker compose up -d` and `docker compose up x` share one.
func Signature(cmd string) string {
	fields := strings.Fields(cmd)
	parts := []string{}
	for _, f := range fields {
		if strings.HasPrefix(f, "-") || strings.Contains(f, "=") {
			continue
		}
		parts = append(parts, filepath.Base(f))
		if len(parts) == 3 {
			break
		}
	}
	return strings.Join(parts, " ")
}

// CmdKey normalizes whitespace for grouping identical commands.
func CmdKey(cmd string) string { return strings.Join(strings.Fields(cmd), " ") }

// ShortHome replaces the home directory with "~".
func ShortHome(p string) string {
	h, err := os.UserHomeDir()
	if err != nil || h == "" {
		return p
	}
	if p == h {
		return "~"
	}
	if strings.HasPrefix(p, h+"/") {
		return "~" + strings.TrimPrefix(p, h)
	}
	return p
}

// HumanDur renders a duration compactly.
func HumanDur(ms int64) string {
	switch {
	case ms < 0:
		return ""
	case ms < 1000:
		return fmt.Sprintf("%dms", ms)
	case ms < 60_000:
		return fmt.Sprintf("%.1fs", float64(ms)/1000)
	case ms < 3_600_000:
		return fmt.Sprintf("%dm%02ds", ms/60_000, (ms%60_000)/1000)
	default:
		return fmt.Sprintf("%dh%02dm", ms/3_600_000, (ms%3_600_000)/60_000)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
