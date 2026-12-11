package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/store"
)

type fakeStore struct {
	saved   []string
	deleted []string
}

func (f *fakeStore) SaveLabel(name, signature, template string) error {
	f.saved = append(f.saved, signature)
	return nil
}

func (f *fakeStore) DeleteLabel(signature string) error {
	f.deleted = append(f.deleted, signature)
	return nil
}

func testIndex() *analyze.Index {
	base := time.Now().Add(-72 * time.Hour).Unix()
	var evs []store.Event
	i := int64(1)
	add := func(cmd, cwd string, exit int) {
		evs = append(evs, store.Event{ID: i, TS: base + i*60, Cmd: cmd, CWD: cwd, Exit: exit, Source: "test"})
		i++
	}
	add("docker compose up -d", "/tmp/app", 0)
	add("docker compose up -d", "/tmp/app", 0)
	add("docker compose up api", "/tmp/app", 1)
	add("docker compose logs api", "/tmp/app", 0)
	add("kubectl rollout restart deploy/api -n prod", "/tmp/app", 0)
	add("cd /tmp/app", "/tmp/app", 0)
	return analyze.Build(evs)
}

func newTestModel(ls LabelStore) *Model {
	return New(Options{Index: testIndex(), Store: ls, NoAnim: true})
}

func findCat(m *Model, sig string) int {
	for i, c := range m.visibleCats() {
		if c.sig == sig {
			return i
		}
	}
	return -1
}

func TestCatalogHidesNavigationByDefault(t *testing.T) {
	m := newTestModel(nil)
	m.ShowCatalog()
	if findCat(m, "cd") >= 0 {
		t.Fatal("navigation family should be hidden")
	}
	if findCat(m, "docker compose up") < 0 {
		t.Fatal("docker family missing")
	}
	m.keyCatalog("a", tea.KeyPressMsg{})
	if findCat(m, "cd") < 0 {
		t.Fatal("navigation family should appear after pressing a")
	}
}

func TestCatalogLabelLifecycle(t *testing.T) {
	fs := &fakeStore{}
	m := newTestModel(fs)
	m.ShowCatalog()

	idx := findCat(m, "docker compose up")
	if idx < 0 {
		t.Fatal("docker compose up family missing")
	}
	m.catIdx = idx

	// Open the editor; defaults should be prefilled.
	m.keyCatalog("l", tea.KeyPressMsg{})
	if m.mode != ModeForm {
		t.Fatalf("mode = %v, want form", m.mode)
	}
	if got := string(m.form.fields[0]); got != "docker compose up" {
		t.Fatalf("default name = %q", got)
	}
	if got := string(m.form.fields[1]); got != "docker compose up -d" {
		t.Fatalf("default template = %q", got)
	}

	// Save.
	m.keyForm("enter", tea.KeyPressMsg{})
	if m.mode != ModeCatalog {
		t.Fatalf("mode after save = %v", m.mode)
	}
	if len(fs.saved) != 1 || fs.saved[0] != "docker compose up" {
		t.Fatalf("saved = %+v", fs.saved)
	}
	if _, ok := m.labels["docker compose up"]; !ok {
		t.Fatal("label not stored in memory")
	}
	if findCat(m, "docker compose up") != 0 {
		t.Fatal("labeled family should sort first")
	}

	// Remove it, with confirmation.
	m.keyCatalog("x", tea.KeyPressMsg{})
	if m.mode != ModeConfirm {
		t.Fatalf("mode = %v, want confirm", m.mode)
	}
	m.keyConfirm("enter")
	if len(fs.deleted) != 1 || fs.deleted[0] != "docker compose up" {
		t.Fatalf("deleted = %+v", fs.deleted)
	}
	if _, ok := m.labels["docker compose up"]; ok {
		t.Fatal("label still in memory")
	}
}

func TestCatalogRunRequiresConfirmation(t *testing.T) {
	m := newTestModel(nil)
	m.ShowCatalog()
	m.catIdx = findCat(m, "kubectl rollout restart")

	m.keyCatalog("r", tea.KeyPressMsg{})
	if m.mode != ModeConfirm {
		t.Fatalf("mode = %v, want confirm", m.mode)
	}
	if m.confirm == nil || m.confirm.cmd == "" {
		t.Fatal("confirm box not populated")
	}
	// Escaping must not run anything.
	nm, cmd := m.keyConfirm("esc")
	if cmd != nil {
		t.Fatal("escape returned a command")
	}
	if nm.(*Model).mode != ModeCatalog {
		t.Fatalf("mode = %v, want catalog", nm.(*Model).mode)
	}
}

func TestFamilyListAndDetail(t *testing.T) {
	m := newTestModel(nil)
	m.ShowCatalog()
	m.catIdx = findCat(m, "docker compose up")
	m.keyCatalog("enter", tea.KeyPressMsg{})
	if m.mode != ModeFamily {
		t.Fatalf("mode = %v", m.mode)
	}
	if len(m.fam) != 3 {
		t.Fatalf("family events = %d, want 3", len(m.fam))
	}
	m.keyFamily("enter")
	if m.mode != ModeDetail {
		t.Fatalf("mode = %v, want detail", m.mode)
	}
	if m.detail == nil || m.detail.Cmd == "" {
		t.Fatal("detail not set")
	}
	m.keyDetail("esc")
	if m.mode != ModeFamily {
		t.Fatalf("back mode = %v, want family", m.mode)
	}
}

func TestLabelFromSearchResult(t *testing.T) {
	m := newTestModel(nil)
	m.mode = ModeSearch
	m.query = "docker compose up api"
	m.runSearch()

	idx := -1
	for i, h := range m.hits {
		if h.Ev.Cmd == "docker compose up api" {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatalf("api variant not in results: %+v", m.hits)
	}
	m.listIdx = idx

	m.keySearch("ctrl+l", tea.KeyPressMsg{})
	if m.mode != ModeForm {
		t.Fatalf("mode = %v, want form", m.mode)
	}
	if m.form.sig != "docker compose up" {
		t.Fatalf("family = %q", m.form.sig)
	}
	if got := string(m.form.fields[1]); got != "docker compose up api" {
		t.Fatalf("template = %q, want the selected command, not the top variant", got)
	}

	m.keyForm("enter", tea.KeyPressMsg{})
	if m.mode != ModeSearch {
		t.Fatalf("after save mode = %v, want search", m.mode)
	}
	if got := m.labels["docker compose up"].Template; got != "docker compose up api" {
		t.Fatalf("saved template = %q", got)
	}
}

func TestLabelFromDetailEscapesBackToDetail(t *testing.T) {
	m := newTestModel(nil)
	ev := testIndex().Events[0]
	m.openDetail(ev, ModeSearch)
	m.keyDetail("l")
	if m.mode != ModeForm {
		t.Fatalf("mode = %v, want form", m.mode)
	}
	if m.form.from != ModeDetail {
		t.Fatalf("form.from = %v, want detail", m.form.from)
	}
	m.keyForm("esc", tea.KeyPressMsg{})
	if m.mode != ModeDetail {
		t.Fatalf("mode = %v, want detail", m.mode)
	}
}

func TestLabelFromSearchKeepsExistingName(t *testing.T) {
	m := newTestModel(nil)
	m.labels["docker compose up"] = Label{Name: "dev stack", Signature: "docker compose up", Template: "docker compose up -d"}
	m.mode = ModeSearch
	m.query = "docker compose up api"
	m.runSearch()
	for i, h := range m.hits {
		if h.Ev.Cmd == "docker compose up api" {
			m.listIdx = i
			break
		}
	}
	m.keySearch("ctrl+l", tea.KeyPressMsg{})

	if got := string(m.form.fields[0]); got != "dev stack" {
		t.Fatalf("name = %q, want existing label", got)
	}
	if !m.form.existing {
		t.Fatal("form should know it is editing an existing label")
	}
	// The template still follows the command the user acted on.
	if got := string(m.form.fields[1]); got != "docker compose up api" {
		t.Fatalf("template = %q", got)
	}
}

func TestFamilyClustering(t *testing.T) {
	cases := map[string]string{
		"docker compose up -d":                       "docker compose up",
		"docker compose up api":                      "docker compose up",
		"docker compose logs -f api":                 "docker compose logs",
		"git commit -m x":                            "git commit",
		"git -C /tmp/repo status":                    "git",
		"kubectl rollout restart deploy/api -n prod": "kubectl rollout restart",
		"kubectl get pods -n prod":                   "kubectl get",
		"go test ./... -race":                        "go test",
		"ls -la":                                     "ls",
		"sudo docker ps":                             "docker ps",
		"brew services restart postgresql@16":        "brew services restart",
	}
	for cmd, want := range cases {
		if got := analyze.Family(cmd); got != want {
			t.Errorf("Family(%q) = %q, want %q", cmd, got, want)
		}
	}
}

func TestClusterStats(t *testing.T) {
	ix := testIndex()
	cl := ix.ClusterBySig["docker compose up"]
	if cl == nil {
		t.Fatal("cluster missing")
	}
	if cl.N != 3 {
		t.Fatalf("N = %d, want 3", cl.N)
	}
	if cl.Known != 3 || cl.Fails != 1 {
		t.Fatalf("known/fails = %d/%d", cl.Known, cl.Fails)
	}
	if sr := cl.SuccessRate(); sr != 66 {
		t.Fatalf("success rate = %d, want 66", sr)
	}
	if cl.TopVariant() != "docker compose up -d" {
		t.Fatalf("top variant = %q", cl.TopVariant())
	}
	if len(cl.Variants) != 2 {
		t.Fatalf("variants = %d, want 2", len(cl.Variants))
	}
}

func TestDaySessionsFlow(t *testing.T) {
	m := newTestModel(nil)
	m.keyTimeline("enter")
	if m.mode != ModeDay {
		t.Fatalf("mode = %v, want day", m.mode)
	}
	sessions := m.daySessions()
	if len(sessions) == 0 {
		t.Fatal("no sessions for the selected day")
	}
	body := strings.Join(m.render(), "\n")
	if !strings.Contains(body, "session") || !strings.Contains(body, "commands") {
		t.Fatalf("day view missing session summary:\n%s", body)
	}
	m.keyDay("enter")
	if m.mode != ModeFamily {
		t.Fatalf("mode = %v, want family", m.mode)
	}
	if len(m.fam) == 0 || m.listBack != ModeDay {
		t.Fatalf("session commands not opened (fam=%d back=%v)", len(m.fam), m.listBack)
	}
	m.keyFamily("esc")
	if m.mode != ModeDay {
		t.Fatalf("esc returned to %v, want day", m.mode)
	}
}

func TestReviewTogglesAndCopies(t *testing.T) {
	m := newTestModel(nil)
	m.keyTimeline("v")
	if m.mode != ModeReview || m.review == nil {
		t.Fatalf("mode=%v review=%v", m.mode, m.review)
	}
	if m.review.Empty {
		t.Fatal("review empty for test data")
	}
	m.keyReview("tab")
	if !m.reviewWeek {
		t.Fatal("tab did not switch to week")
	}
	body := strings.Join(m.render(), "\n")
	if !strings.Contains(body, "PROJECTS") || !strings.Contains(body, "longest focus") {
		t.Fatalf("review body missing sections:\n%s", body)
	}
	if _, cmd := m.keyReview("y"); cmd == nil {
		t.Fatal("y did not produce a copy command")
	}
	m.keyReview("esc")
	if m.mode != ModeTimeline {
		t.Fatalf("esc returned to %v", m.mode)
	}
}

func TestSearchSortToggle(t *testing.T) {
	base := time.Now().Add(-48 * time.Hour)
	m := New(Options{
		Index: analyze.Build([]store.Event{
			{ID: 1, TS: base.Unix(), Cmd: "cat go.mod", Source: "test"},
			{ID: 2, TS: base.Unix() + 1, Cmd: "cat go.mod", Source: "test"},
			{ID: 3, TS: base.Unix() + 2, Cmd: "cat go.mod", Source: "test"},
			{ID: 4, TS: base.Unix() + 3600, Cmd: "cat recent.log", Source: "test"},
		}),
		NoAnim: true,
	})
	m.mode = ModeSearch
	m.query = "cat"
	m.runSearch()

	if len(m.hits) != 2 {
		t.Fatalf("hits = %d, want 2 unique commands", len(m.hits))
	}
	if got := m.hits[0].Ev.Cmd; got != "cat recent.log" {
		t.Fatalf("default order top = %q, want newest", got)
	}
	m.keySearch("ctrl+s", tea.KeyPressMsg{})
	if !m.searchBest {
		t.Fatal("ctrl+s did not switch to best-match")
	}
	if got := m.hits[0].Ev.Cmd; got != "cat go.mod" {
		t.Fatalf("ranked top = %q, want the frequent command", got)
	}
}

func TestStreamFlow(t *testing.T) {
	m := newTestModel(nil)
	m.keyTimeline("s")
	if m.mode != ModeStream {
		t.Fatalf("mode = %v, want stream", m.mode)
	}
	if len(m.streamRows) == 0 || m.streamSession() == nil {
		t.Fatal("stream has no sessions")
	}
	if body := strings.Join(m.render(), "\n"); !strings.Contains(body, "timeline") {
		t.Fatalf("stream view missing header:\n%s", body)
	}
	m.keyStream("enter")
	if m.mode != ModeFamily || m.listBack != ModeStream {
		t.Fatalf("mode=%v back=%v", m.mode, m.listBack)
	}
	m.keyFamily("esc")
	if m.mode != ModeStream {
		t.Fatalf("mode = %v, want stream", m.mode)
	}
	m.keyStream("esc")
	if m.mode != ModeTimeline {
		t.Fatalf("mode = %v, want timeline", m.mode)
	}
}

func TestFamilyOrderToggle(t *testing.T) {
	m := newTestModel(nil)
	m.mode = ModeCatalog
	m.catIdx = findCat(m, "docker compose up")
	m.keyCatalog("enter", tea.KeyPressMsg{})
	if m.mode != ModeFamily {
		t.Fatalf("mode = %v, want family", m.mode)
	}
	if !m.famNewest {
		t.Fatal("famNewest should default to true")
	}
	if len(m.fam) < 3 {
		t.Fatalf("fam len = %d, want >= 3", len(m.fam))
	}
	// Newest first means the most recent event is at index 0.
	// In test data, docker compose up -d runs at base+0 and base+60,
	// docker compose up api runs at base+120 (newest).
	if m.fam[0].TS <= m.fam[len(m.fam)-1].TS {
		t.Fatalf("family not newest-first: first=%d last=%d", m.fam[0].TS, m.fam[len(m.fam)-1].TS)
	}

	// Toggle order with 'o'
	m.keyFamily("o")
	if m.famNewest {
		t.Fatal("famNewest should be false after toggle")
	}
	if m.fam[0].TS >= m.fam[len(m.fam)-1].TS {
		t.Fatalf("family not oldest-first: first=%d last=%d", m.fam[0].TS, m.fam[len(m.fam)-1].TS)
	}

	// Toggle back
	m.keyFamily("o")
	if !m.famNewest {
		t.Fatal("famNewest should be true after second toggle")
	}
}

func TestShowFamilyNewestFirst(t *testing.T) {
	m := newTestModel(nil)
	m.ShowFamily("docker compose up")
	if m.mode != ModeFamily {
		t.Fatalf("mode = %v", m.mode)
	}
	if !m.famNewest {
		t.Fatal("ShowFamily should set newest-first")
	}
	if len(m.fam) < 1 {
		t.Fatal("no family events")
	}
	if m.fam[0].TS < m.fam[len(m.fam)-1].TS {
		t.Fatal("family not newest-first")
	}
}

func TestRunCompletionIsRecorded(t *testing.T) {
	called := 0
	var gotCmd, gotCwd string
	var gotExit int
	m := New(Options{
		Index:  testIndex(),
		NoAnim: true,
		RecordRun: func(cmd, cwd string, start time.Time, exit int) error {
			called++
			gotCmd, gotCwd, gotExit = cmd, cwd, exit
			return nil
		},
	})
	m.Update(runDoneMsg{cmd: "echo hi", dir: "/tmp", start: time.Now(), exit: 7, ran: true})
	if called != 1 || gotCmd != "echo hi" || gotCwd != "/tmp" || gotExit != 7 {
		t.Fatalf("recorded called=%d cmd=%q cwd=%q exit=%d", called, gotCmd, gotCwd, gotExit)
	}
	// A process that never started must not be recorded.
	m.Update(runDoneMsg{cmd: "never", ran: false, exit: -1})
	if called != 1 {
		t.Fatalf("recorded a run that never started (calls=%d)", called)
	}
}
