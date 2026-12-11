package analyze

import (
	"testing"
	"time"

	"github.com/devinatencio/histdx/internal/store"
)

func ev(id int64, ts int64, cmd, cwd string, exit int) store.Event {
	return store.Event{ID: id, TS: ts, Cmd: cmd, CWD: cwd, Exit: exit, DurationMS: 100, Source: "test"}
}

func TestBuildAndLevels(t *testing.T) {
	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local).Unix()
	evs := []store.Event{
		ev(1, base, "git status", "/tmp/a", 0),
		ev(2, base+60, "git status", "/tmp/a", 0),
		ev(3, base+120, "docker build -t app .", "/tmp/b", 1),
		ev(4, base+86400, "ls", "/tmp/a", 0),
		ev(5, base+86400+60, "ls", "/tmp/a", 0),
		ev(6, base+86400+120, "ls", "/tmp/a", 0),
		ev(7, base+86400+180, "go test ./...", "/tmp/b", 0),
		ev(8, base+86400+240, "go test ./...", "/tmp/b", 0),
	}
	ix := Build(evs)
	if ix.ActiveDays() != 2 {
		t.Fatalf("active days = %d, want 2", ix.ActiveDays())
	}
	if ix.Span() != 2 {
		t.Fatalf("span = %d, want 2", ix.Span())
	}
	if ix.Fails != 1 {
		t.Fatalf("fails = %d, want 1", ix.Fails)
	}
	if !ix.HasCWD {
		t.Fatal("HasCWD should be true")
	}
	if lv := ix.Level(0); lv != 0 {
		t.Fatalf("empty day level = %d, want 0", lv)
	}
	if ix.Level(5) <= ix.Level(3) || ix.Level(3) == 0 {
		t.Fatalf("levels not ordered: L3=%d L5=%d", ix.Level(3), ix.Level(5))
	}
	if got := ix.Days[0].Tools[0].Name; got != "git" {
		t.Fatalf("top tool for day 1 = %q, want git", got)
	}
}

func TestSearchRankingAndDedupe(t *testing.T) {
	base := time.Now().Add(-48 * time.Hour).Unix()
	evs := []store.Event{
		ev(1, base, "docker compose up -d", "/tmp/app", 0),
		ev(2, base+60, "docker compose up -d", "/tmp/app", 0),
		ev(3, base+120, "docker ps", "/tmp/app", 0),
		ev(4, base+180, "git status", "/tmp/app", 0),
	}
	ix := Build(evs)
	hits := ix.Search("docker", 10)
	if len(hits) == 0 {
		t.Fatal("no hits")
	}
	if hits[0].Ev.Tool != "docker" {
		t.Fatalf("top hit = %q", hits[0].Ev.Cmd)
	}
	for _, h := range ix.Search("zzzznotfound", 10) {
		t.Fatalf("unexpected fuzzy hit: %q", h.Ev.Cmd)
	}

	// Abbreviation fallback should still find docker.
	if got := ix.Search("dkr", 10); len(got) == 0 {
		t.Fatal("fuzzy fallback produced nothing for an abbreviation")
	}

	// Exact matches must always beat fuzzy ones, even when the fuzzy score is
	// numerically larger (the scales are unrelated).
	base2 := time.Now().Add(-time.Hour).Unix()
	ix2 := Build([]store.Event{
		ev(1, base2, "docker p.s", "", 0),
		ev(2, base2+1, "docker ps", "", 0),
	})
	ranked := ix2.Search("docker ps", 5)
	if len(ranked) < 2 {
		t.Fatalf("expected 2 hits, got %d", len(ranked))
	}
	if ranked[0].Ev.Cmd != "docker ps" {
		t.Fatalf("top hit = %q, want the exact match", ranked[0].Ev.Cmd)
	}

	// Neighbours.
	before, after := ix.Neighbors(3, 1)
	if len(before) != 1 || before[0].ID != 2 {
		t.Fatalf("before = %+v", before)
	}
	if len(after) != 1 || after[0].ID != 4 {
		t.Fatalf("after = %+v", after)
	}

	st := ix.StatsFor("docker compose up -d")
	if st.N != 2 || st.TopCWD != "/tmp/app" {
		t.Fatalf("stats = %+v", st)
	}
}

func TestToolAndSignature(t *testing.T) {
	cases := map[string]string{
		"sudo docker ps -a":               "docker",
		"env FOO=bar go test ./...":       "go",
		"/usr/local/bin/kubectl get pods": "kubectl",
		"cd internal/":                    "cd",
	}
	for cmd, want := range cases {
		if got := ToolOf(cmd); got != want {
			t.Errorf("ToolOf(%q) = %q, want %q", cmd, got, want)
		}
	}
	if got := Signature("docker compose up -d --build"); got != "docker compose up" {
		t.Errorf("Signature = %q", got)
	}
}

func TestExplain(t *testing.T) {
	lines := Explain("git remote add origin git@github.com:x/y.git")
	if len(lines) < 3 {
		t.Fatalf("too few lines: %+v", lines)
	}
	if lines[0].Meaning != "version control" {
		t.Errorf("tool line = %+v", lines[0])
	}
	// `remote add` must not be explained as the top-level `git add`.
	for _, l := range lines {
		if l.Token == "add" && l.Meaning == "stage changes" {
			t.Fatalf("misleading explanation: %+v", l)
		}
	}

	dl := Explain("docker compose up -d")
	var sawDetach bool
	for _, l := range dl {
		if l.Token == "-d" && l.Meaning == "detached (run in background)" {
			sawDetach = true
		}
	}
	if !sawDetach {
		t.Fatalf("missing -d explanation: %+v", dl)
	}
}

func TestRedactionSurfacesInIndex(t *testing.T) {
	base := time.Now().Unix()
	e := ev(1, base, "export TOKEN=[redacted]", "", 0)
	e.Redacted = true
	ix := Build([]store.Event{e})
	if ix.Redacted != 1 {
		t.Fatalf("redacted = %d, want 1", ix.Redacted)
	}
}

func TestSearchNewestByDefault(t *testing.T) {
	base := time.Now().Add(-48 * time.Hour).Unix()
	evs := []store.Event{
		ev(1, base, "cat go.mod", "", 0),
		ev(2, base+1, "cat go.mod", "", 0),
		ev(3, base+2, "cat go.mod", "", 0),
		ev(4, base+3600, "cat recent.log", "", 0),
	}
	ix := Build(evs)

	newest := ix.Search("cat", 10)
	if len(newest) == 0 || newest[0].Ev.Cmd != "cat recent.log" {
		t.Fatalf("newest-first top = %q", newest[0].Ev.Cmd)
	}
	if newest[len(newest)-1].Ev.TS > newest[0].Ev.TS {
		t.Fatal("results are not newest-first")
	}

	ranked := ix.SearchRanked("cat", 10)
	if ranked[0].Ev.Cmd != "cat go.mod" {
		t.Fatalf("ranked top = %q, want the frequent command", ranked[0].Ev.Cmd)
	}
}

func TestFuzzyRejectsScatteredMatches(t *testing.T) {
	now := time.Now().Unix()
	noise := "cat /var/log/httpd/vespid-repo_access.log | grep -v health | grep driftkeep | grep -v packages.asc"
	ix := Build([]store.Event{ev(1, now, noise, "", 0)})
	if hits := ix.Search("docker", 10); len(hits) != 0 {
		t.Fatalf("scattered fuzzy match survived: %+v", hits)
	}
	if hits := ix.SearchRanked("docker", 10); len(hits) != 0 {
		t.Fatalf("scattered ranked fuzzy match survived: %+v", hits)
	}

	ix = Build([]store.Event{ev(1, now, "docker ps", "", 0)})
	hits := ix.SearchRanked("dkr", 10)
	if len(hits) != 1 || !hits[0].Fuzzy {
		t.Fatalf("abbreviation hit = %+v, want one fuzzy match", hits)
	}
	hits = ix.SearchRanked("docker", 10)
	if len(hits) != 1 || hits[0].Fuzzy {
		t.Fatalf("exact hit = %+v, want non-fuzzy", hits)
	}

	// Compact abbreviations across at most two word breaks still work.
	ix = Build([]store.Event{
		ev(1, now, "git status", "", 0),
		ev(2, now+1, "kubectl get pods -n prod", "", 0),
	})
	for q, want := range map[string]string{"gst": "git status", "kgp": "kubectl get pods -n prod"} {
		hits := ix.SearchRanked(q, 10)
		if len(hits) != 1 || !hits[0].Fuzzy || hits[0].Ev.Cmd != want {
			t.Fatalf("%s hits = %+v, want fuzzy %q", q, hits, want)
		}
	}
}
