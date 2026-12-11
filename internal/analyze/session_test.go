package analyze

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/devinatencio/histdx/internal/store"
)

func mkEv(id int64, t time.Time, cmd, cwd string, exit int) store.Event {
	return store.Event{ID: id, TS: t.Unix(), Cmd: cmd, CWD: cwd, Exit: exit, DurationMS: 100, Source: "test"}
}

func TestSessionSplitting(t *testing.T) {
	base := time.Date(2026, 12, 8, 9, 0, 0, 0, time.Local)
	at := func(m int) time.Time { return base.Add(time.Duration(m) * time.Minute) }

	cases := []struct {
		name string
		evs  []store.Event
		want int
	}{
		{
			name: "same project, short gaps",
			evs: []store.Event{
				mkEv(1, at(0), "ls", "/tmp/a", 0),
				mkEv(2, at(10), "make", "/tmp/a", 0),
				mkEv(3, at(20), "make test", "/tmp/a", 0),
			},
			want: 1,
		},
		{
			name: "long gap splits",
			evs: []store.Event{
				mkEv(1, at(0), "ls", "/tmp/a", 0),
				mkEv(2, at(10), "make", "/tmp/a", 0),
				mkEv(3, at(45), "make test", "/tmp/a", 0),
			},
			want: 2,
		},
		{
			name: "project switch after a pause splits",
			evs: []store.Event{
				mkEv(1, at(0), "ls", "/tmp/a", 0),
				mkEv(2, at(10), "ls", "/tmp/b", 0),
			},
			want: 2,
		},
		{
			name: "quick project hop stays one session",
			evs: []store.Event{
				mkEv(1, at(0), "ls", "/tmp/a", 0),
				mkEv(2, at(2), "ls", "/tmp/b", 0),
			},
			want: 1,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ix := Build(c.evs)
			if len(ix.Sessions) != c.want {
				t.Fatalf("sessions = %d, want %d", len(ix.Sessions), c.want)
			}
			// Every event belongs to exactly one session.
			n := 0
			for _, s := range ix.Sessions {
				n += len(s.Events)
			}
			if n != len(c.evs) {
				t.Fatalf("session events = %d, want %d", n, len(c.evs))
			}
		})
	}
}

func TestProjectRootDetection(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	deep := filepath.Join(root, "internal", "server")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	ix := Build([]store.Event{
		mkEv(1, base, "go test ./...", deep, 0),
		mkEv(2, base.Add(time.Minute), "git status", deep, 0),
	})
	if len(ix.Sessions) != 1 {
		t.Fatalf("sessions = %d", len(ix.Sessions))
	}
	if got := ix.Sessions[0].ProjectKey; got != root {
		t.Fatalf("project root = %q, want %q", got, root)
	}
	if got := ix.Sessions[0].Project; got != filepath.Base(root) {
		t.Fatalf("project name = %q", got)
	}
}

func TestSessionRetries(t *testing.T) {
	base := time.Now().Add(-time.Hour)
	ix := Build([]store.Event{
		mkEv(1, base, "make build", "/tmp/a", 1),
		mkEv(2, base.Add(time.Minute), "make build", "/tmp/a", 1),
		mkEv(3, base.Add(2*time.Minute), "make build", "/tmp/a", 0),
		mkEv(4, base.Add(3*time.Minute), "git status", "/tmp/a", 0),
		mkEv(5, base.Add(4*time.Minute), "go test ./...", "/tmp/a", 1),
	})
	s := ix.Sessions[0]
	if len(s.Retries) != 1 {
		t.Fatalf("retries = %+v, want only make build (go test never succeeded)", s.Retries)
	}
	if s.Retries[0].Sig != "make build" || s.Retries[0].Fails != 2 {
		t.Fatalf("retry = %+v", s.Retries[0])
	}
}

func TestReviewDayAndWeek(t *testing.T) {
	mon := time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local) // Monday
	evs := []store.Event{
		mkEv(1, mon, "make build", "/tmp/app", 1),
		mkEv(2, mon.Add(2*time.Minute), "make build", "/tmp/app", 0),
		mkEv(3, mon.Add(4*time.Minute), "go test ./...", "/tmp/app", 0),
		mkEv(4, mon.Add(3*time.Hour), "docker compose up -d", "/tmp/other", 0),
		mkEv(5, mon.AddDate(0, 0, 1), "git status", "/tmp/app", 0),
		mkEv(6, mon.AddDate(0, 0, 3), "kubectl get pods", "/tmp/other", 0),
	}
	ix := Build(evs)

	day := ix.ReviewDay(mon)
	if day.Empty {
		t.Fatal("day review empty")
	}
	if day.Events != 4 {
		t.Fatalf("day events = %d, want 4", day.Events)
	}
	if day.Fails != 1 {
		t.Fatalf("day fails = %d, want 1", day.Fails)
	}
	if len(day.Projects) != 2 {
		t.Fatalf("day projects = %+v", day.Projects)
	}
	if len(day.Retries) != 1 || day.Retries[0].Sig != "make build" || day.Retries[0].Fails != 1 {
		t.Fatalf("day retries = %+v", day.Retries)
	}
	if day.Longest <= 0 {
		t.Fatal("longest session not computed")
	}

	week := ix.ReviewWeek(mon)
	if week.Events != 6 {
		t.Fatalf("week events = %d, want 6", week.Events)
	}
	if got := week.SuccessRate(); got != 83 {
		t.Fatalf("success rate = %d, want 83", got)
	}
	if len(week.Projects) != 2 {
		t.Fatalf("week projects = %+v", week.Projects)
	}

	text := week.Text()
	for _, want := range []string{"histdx · week of Dec 7", "6 commands", "failed 1 (17%)", "make build"} {
		if !strings.Contains(text, want) {
			t.Errorf("review text missing %q:\n%s", want, text)
		}
	}
}

func TestSessionsOnIncludesOverlap(t *testing.T) {
	day := time.Date(2026, 12, 8, 0, 0, 0, 0, time.Local)
	base := day.Add(-30 * time.Minute)
	ix := Build([]store.Event{
		mkEv(1, base, "deploy", "/tmp/app", 0),
		mkEv(2, base.Add(50*time.Minute), "smoke test", "/tmp/app", 0),
	})
	// One session crossing midnight must appear on both days.
	if got := len(ix.SessionsOn(day)); got != 1 {
		t.Fatalf("sessions on day = %d, want 1", got)
	}
	if got := len(ix.SessionsOn(day.AddDate(0, 0, -1))); got != 1 {
		t.Fatalf("sessions on previous day = %d, want 1", got)
	}
}

func TestProjectUsesTimeAndMixedLabel(t *testing.T) {
	base := time.Now().Add(-time.Hour)
	slow := mkEv(1, base, "make", "/tmp/slow", 0)
	slow.DurationMS = 60000
	quick := mkEv(2, base.Add(time.Minute), "ls", "/tmp/quick", 0)
	quick.DurationMS = 100
	ix := Build([]store.Event{slow, quick})
	s := ix.Sessions[0]
	if s.ProjectKey != "/tmp/slow" || s.Project != "slow" {
		t.Fatalf("time-weighted project = %q / %q, want slow", s.ProjectKey, s.Project)
	}

	// Neither project has 60% of the weighted work: show a mixed label while
	// keeping the largest key for grouping.
	a := mkEv(1, base, "make", "/tmp/a", 0)
	a.DurationMS = 10000
	b1 := mkEv(2, base.Add(time.Minute), "ls", "/tmp/b", 0)
	b1.DurationMS = 5000
	b2 := mkEv(3, base.Add(2*time.Minute), "pwd", "/tmp/b", 0)
	b2.DurationMS = 5000
	ix = Build([]store.Event{a, b1, b2})
	s = ix.Sessions[0]
	if s.ProjectKey != "/tmp/b" {
		t.Fatalf("mixed key = %q, want /tmp/b", s.ProjectKey)
	}
	if s.Project != "mixed · b + a" {
		t.Fatalf("mixed label = %q", s.Project)
	}
}

func TestSessionProjectGapUsesPreviousDirectory(t *testing.T) {
	base := time.Date(2026, 12, 8, 9, 0, 0, 0, time.Local)
	at := func(m int) time.Time { return base.Add(time.Duration(m) * time.Minute) }

	// Quick hop A -> B, then a longer pause in B. The session should not split
	// just because it started in A.
	ix := Build([]store.Event{
		mkEv(1, at(0), "ls", "/tmp/a", 0),
		mkEv(2, at(2), "ls", "/tmp/b", 0),
		mkEv(3, at(10), "make", "/tmp/b", 0),
	})
	if len(ix.Sessions) != 1 {
		t.Fatalf("sessions = %d, want 1", len(ix.Sessions))
	}

	// Going back to A after a real pause in B is a project change.
	ix = Build([]store.Event{
		mkEv(1, at(0), "ls", "/tmp/a", 0),
		mkEv(2, at(2), "ls", "/tmp/b", 0),
		mkEv(3, at(10), "make", "/tmp/a", 0),
	})
	if len(ix.Sessions) != 2 {
		t.Fatalf("sessions = %d, want 2", len(ix.Sessions))
	}
}
