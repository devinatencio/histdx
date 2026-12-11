package guide

import (
	"strings"
	"testing"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/store"
)

func TestStepsFiltersSelfAndAgents(t *testing.T) {
	in := []store.Event{
		{TS: 1, Cmd: "brew install postgresql@17", CWD: "/tmp/app"},
		{TS: 2, Cmd: "histdx guide list"},
		{TS: 3, Cmd: "/usr/local/bin/hist --help"},
		{TS: 4, Cmd: "go test ./...", Agent: true},
		{TS: 5, Cmd: "   "},
		{TS: 6, Cmd: "brew services start postgresql@17", CWD: "/tmp/app", Exit: 1},
	}
	out := Steps(in)
	if len(out) != 2 {
		t.Fatalf("steps = %+v, want the two non-self commands", out)
	}
	if out[0].Cmd != "brew install postgresql@17" || out[1].Exit != 1 {
		t.Fatalf("steps = %+v", out)
	}
	all := AllSteps(in)
	if len(all) != 3 || all[1].Cmd != "go test ./..." {
		t.Fatalf("all steps = %+v, want the agent command included", all)
	}
}

func TestLastReturnsNewestAndKeepsOrder(t *testing.T) {
	in := []store.Event{
		{TS: 1, Cmd: "one"},
		{TS: 2, Cmd: "two"},
		{TS: 3, Cmd: "histdx guide save"},
		{TS: 4, Cmd: "three"},
		{TS: 5, Cmd: "four"},
	}
	out := Last(in, 2)
	if len(out) != 2 || out[0].Cmd != "three" || out[1].Cmd != "four" {
		t.Fatalf("last = %+v", out)
	}
	if got := Last(in, 0); got != nil {
		t.Fatalf("Last(0) = %+v", got)
	}
}

func TestFromSession(t *testing.T) {
	s := &analyze.Session{Events: []*analyze.Event{
		{Event: store.Event{TS: 1, Cmd: "make build", CWD: "/tmp/app"}},
		{Event: store.Event{TS: 2, Cmd: "histdx doctor", CWD: "/tmp/app"}},
		{Event: store.Event{TS: 3, Cmd: "make test", CWD: "/tmp/app"}},
	}}
	out := FromSession(s)
	if len(out) != 2 || out[0].Cmd != "make build" || out[1].Cmd != "make test" {
		t.Fatalf("session steps = %+v", out)
	}
	if FromSession(nil) != nil {
		t.Fatal("nil session should produce no steps")
	}
}

func TestMarkdownAndScript(t *testing.T) {
	g := store.Guide{
		Name:      "Install Postgres",
		Note:      "Local dev\nservice name is postgresql@17",
		Source:    "session",
		CreatedAt: 1797000000,
		Steps: []store.GuideStep{
			{Cmd: "brew install postgresql@17", CWD: "/tmp/app", Exit: 0},
			{Cmd: "psql -c \"select 1\"", CWD: "/tmp/app", Exit: 1},
			{Cmd: "echo one\necho two", CWD: "/tmp/app"},
		},
	}
	md := Markdown(g)
	for _, want := range []string{
		"# Install Postgres",
		"> Local dev",
		"> service name is postgresql@17",
		"`brew install postgresql@17`",
		"exit 1",
		"echo one",
		"echo two",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q:\n%s", want, md)
		}
	}
	script := Script(g)
	if script != "brew install postgresql@17\npsql -c \"select 1\"\necho one\necho two\n" {
		t.Fatalf("script = %q", script)
	}
}

func TestIsSelf(t *testing.T) {
	for _, cmd := range []string{"histdx", "histdx guide list", "./histdx run x", "/opt/histdx pick", "hist status"} {
		if !IsSelf(cmd) {
			t.Fatalf("IsSelf(%q) = false", cmd)
		}
	}
	for _, cmd := range []string{"history", "ls", "cd histdx", "git status"} {
		if IsSelf(cmd) {
			t.Fatalf("IsSelf(%q) = true", cmd)
		}
	}
}

func TestBetween(t *testing.T) {
	in := []store.Event{
		{TS: 10, Cmd: "before"},
		{TS: 20, Cmd: "histdx guide start"},
		{TS: 30, Cmd: "brew install postgresql@17", CWD: "/tmp/app"},
		{TS: 40, Cmd: "go test ./...", Agent: true},
		{TS: 50, Cmd: "createdb myapp", CWD: "/tmp/app"},
		{TS: 60, Cmd: "after"},
	}
	out := Between(in, 20, 50, false)
	if len(out) != 2 || out[0].Cmd != "brew install postgresql@17" || out[1].Cmd != "createdb myapp" {
		t.Fatalf("between = %+v", out)
	}
	all := Between(in, 20, 50, true)
	if len(all) != 3 || all[1].Cmd != "go test ./..." {
		t.Fatalf("between with agents = %+v", all)
	}
	if got := Between(in, 20, 0, false); len(got) != 3 {
		t.Fatalf("open-ended between = %+v", got)
	}
}

func TestMarkdownAndScriptIncludeStepNotes(t *testing.T) {
	g := store.Guide{
		Name: "Install", Source: "marker", CreatedAt: 1797000000,
		Steps: []store.GuideStep{
			{Cmd: "brew install app", Optional: true, Note: "only on macOS"},
			{Cmd: "app --version"},
		},
	}
	md := Markdown(g)
	for _, want := range []string{"optional", "> only on macOS"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q:\n%s", want, md)
		}
	}
	script := Script(g)
	for _, want := range []string{"# optional\n", "# only on macOS\n", "brew install app\n", "app --version\n"} {
		if !strings.Contains(script, want) {
			t.Fatalf("script missing %q:\n%s", want, script)
		}
	}
}
