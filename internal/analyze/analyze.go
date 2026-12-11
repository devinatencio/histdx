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

	"github.com/devinatencio/histdx/internal/store"
)

// Event is a stored event with derived fields cached at load time.
type Event struct {
	store.Event
	Lower string
	Tool  string
	Sig   string
	CWDl  string // lowercased cwd, shared per directory
	Freq  int    // times this exact command appears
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
	Approx   int
	HasCWD   bool
	pos      map[int64]int
	levels   [5]int

	Clusters     []*Cluster
	ClusterBySig map[string]*Cluster

	Sessions      []*Session
	sessionsByDay map[string][]*Session
	projects      *projector
	projKnown     int // sessions with a known working directory
	fuzzyCorpus   []string
}

// Build indexes events (which must be sorted by time).
func Build(raw []store.Event) *Index {
	ix := &Index{
		ByKey: map[string]*Day{},
		CmdN:  map[string]int{},
		pos:   map[int64]int{},
	}
	toolN := map[string]int{}
	cwdLower := map[string]string{}
	for i := range raw {
		e := &Event{Event: raw[i]}
		e.Lower = strings.ToLower(e.Cmd)
		e.Tool = ToolOf(e.Cmd)
		e.Sig = Signature(e.Cmd)
		if e.CWD != "" {
			if v, ok := cwdLower[e.CWD]; ok {
				e.CWDl = v
			} else {
				v := strings.ToLower(e.CWD)
				cwdLower[e.CWD] = v
				e.CWDl = v
			}
		}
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
		if e.Approx {
			ix.Approx++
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
	for _, e := range ix.Events {
		e.Freq = ix.CmdN[e.Cmd]
	}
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
	Fuzzy bool // matched by the fallback pass, not a substring match
}

// Search ranks events for a query. It is deliberately deterministic: substring
// matches for every token, boosted by recency, frequency and word boundaries,
// with a fuzzy pass as a fallback for typos. No model, no latency.
// Search returns matches newest-first. History is a timeline, and the date
// column should read like one; relevance still decides *whether* a row matches.
func (ix *Index) Search(q string, limit int) []Hit { return ix.search(q, limit, false) }

// SearchRanked orders the same matches by match quality instead of time.
func (ix *Index) SearchRanked(q string, limit int) []Hit { return ix.search(q, limit, true) }

const (
	fuzzyMinExact  = 8
	fuzzyMaxCorpus = 200000
	// Long commands can match a short query by scattering its letters across
	// unrelated words. The fuzzy library scores real word/abbreviation matches
	// positive and scattered noise deeply negative, so drop the noise.
	fuzzyMinScore = -20
)

func (ix *Index) search(q string, limit int, byScore bool) []Hit {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" || limit <= 0 {
		return nil
	}
	tokens := strings.Fields(q)
	if len(tokens) == 0 {
		return nil
	}
	matched := make(map[int64]bool, 64)

	if !byScore {
		// Newest-first needs no sort and no full scan: walk backwards and stop
		// once the page is full. On a 500k history this is the difference
		// between reading a few thousand events and all of them.
		hits := make([]Hit, 0, min(limit, 64))
		for i := len(ix.Events) - 1; i >= 0 && len(hits) < limit; i-- {
			e := ix.Events[i]
			if _, ok := ix.matchEvent(e, tokens, 0); ok {
				hits = append(hits, Hit{Ev: e})
				matched[e.ID] = true
			}
		}
		if len(hits) < fuzzyMinExact && len(q) >= 3 {
			hits = append(hits, ix.fuzzyHits(q, limit, matched)...)
		}
		if len(hits) > limit {
			hits = hits[:limit]
		}
		return hits
	}

	now := time.Now().Unix()
	hits := make([]Hit, 0, 64)
	for _, e := range ix.Events {
		score, ok := ix.matchEvent(e, tokens, now)
		if !ok {
			continue
		}
		hits = append(hits, Hit{Ev: e, Score: score})
		matched[e.ID] = true
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Ev.TS > hits[j].Ev.TS
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	if len(hits) < fuzzyMinExact && len(q) >= 3 {
		hits = append(hits, ix.fuzzyHits(q, limit, matched)...)
		if len(hits) > limit {
			hits = hits[:limit]
		}
	}
	return hits
}

// matchEvent checks every token against the command and then the directory.
// now=0 means "no ranking", used by the newest-first path.
func (ix *Index) matchEvent(e *Event, tokens []string, now int64) (int, bool) {
	score := 0
	for _, t := range tokens {
		pos := strings.Index(e.Lower, t)
		if pos >= 0 {
			score += 120 - min(pos, 100)
			if pos == 0 || isWordStart(e.Lower[pos-1]) {
				score += 60
			}
			continue
		}
		if e.CWDl == "" {
			return 0, false
		}
		pos = strings.Index(e.CWDl, t)
		if pos < 0 {
			return 0, false
		}
		score += 120 - min(pos, 100)
		if pos == 0 || isWordStart(e.CWDl[pos-1]) {
			score += 60
		}
	}
	if now > 0 {
		ageDays := (now - e.TS) / 86400
		if ageDays < 0 {
			ageDays = 0
		}
		score += int(60 / (1 + float64(ageDays)/30))
		score += int(math.Log1p(float64(e.Freq)) * 9)
		if e.Exit > 0 {
			score += 5 // failures are what people search for
		}
	}
	return score, true
}

func isWordStart(b byte) bool {
	switch b {
	case ' ', '/', '=', '-', '_', '.', ':':
		return true
	}
	return false
}

// fuzzyHits is the fallback for skips and abbreviations ("dkr" -> docker). It
// only runs when exact matching came up short, and its scores are not mixed
// with exact scores. A match must stay in a short span and cross at most two
// word shells, so d-o-c-k-e-r spread through a long pipeline is rejected while
// "gst" -> "git status" and "dkr" -> "docker" still work. On very large
// histories it scans the most recent 200k commands, which keeps typing
// responsive while covering the useful range.
func (ix *Index) fuzzyHits(q string, limit int, matched map[int64]bool) []Hit {
	if len(ix.Events) == 0 || limit <= 0 {
		return nil
	}
	start := 0
	if len(ix.Events) > fuzzyMaxCorpus {
		start = len(ix.Events) - fuzzyMaxCorpus
	}
	if ix.fuzzyCorpus == nil {
		ix.fuzzyCorpus = make([]string, len(ix.Events))
		for i, e := range ix.Events {
			ix.fuzzyCorpus[i] = e.Lower
		}
	}
	corpus := ix.fuzzyCorpus[start:]
	var extra []Hit
	for _, m := range fuzzy.Find(q, corpus) {
		if m.Score < fuzzyMinScore {
			continue
		}
		if !fuzzySpanOK(corpus[m.Index], m.MatchedIndexes, len(q)) {
			continue
		}
		e := ix.Events[start+m.Index]
		if matched[e.ID] {
			continue
		}
		extra = append(extra, Hit{Ev: e, Score: m.Score, Fuzzy: true})
		matched[e.ID] = true
		if len(extra) >= limit {
			break
		}
	}
	sort.SliceStable(extra, func(i, j int) bool { return extra[i].Score > extra[j].Score })
	return extra
}

// fuzzySpanOK rejects a match whose characters are scattered across a long
// command or many words. It still allows compact abbreviations that cross one
// or two word boundaries, such as gst -> git status.
func fuzzySpanOK(s string, idx []int, qlen int) bool {
	if qlen == 0 || len(idx) == 0 {
		return false
	}
	first, last := idx[0], idx[len(idx)-1]
	if first < 0 || last >= len(s) || last < first {
		return false
	}
	if last-first+1 > 3*qlen+6 {
		return false
	}
	seps := 0
	for i := first; i <= last; i++ {
		if isFuzzySep(s[i]) {
			seps++
			if seps > 2 {
				return false
			}
		}
	}
	return true
}

func isFuzzySep(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\r', '/', '\\', '-', '_', '.', ':', '=', '|', ';', '&', '(', ')', '[', ']', '{', '}', ',':
		return true
	}
	return false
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
