// Package guide turns recorded commands into named, ordered guides.
package guide

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/store"
)

// Steps copies the useful commands from events into guide steps. Agent
// commands and histdx's own invocations are left out: a guide is for the work
// the user wants to repeat, not for the tooling that recorded it.
func Steps(events []store.Event) []store.GuideStep { return stepsFrom(events, false) }

// AllSteps is Steps with AI-agent commands included. Use it when the guide is
// meant to record work an agent performed.
func AllSteps(events []store.Event) []store.GuideStep { return stepsFrom(events, true) }

func stepsFrom(events []store.Event, includeAgents bool) []store.GuideStep {
	return betweenFrom(events, 0, 0, includeAgents)
}

// Between returns the useful commands recorded from start through end
// (inclusive), in chronological order. A zero end means now.
func Between(events []store.Event, start, end int64, includeAgents bool) []store.GuideStep {
	if end <= 0 {
		end = time.Now().Unix()
	}
	return betweenFrom(events, start, end, includeAgents)
}

func betweenFrom(events []store.Event, start, end int64, includeAgents bool) []store.GuideStep {
	out := make([]store.GuideStep, 0, len(events))
	for _, e := range events {
		if start > 0 && e.TS < start {
			continue
		}
		if end > 0 && e.TS > end {
			continue
		}
		if (!includeAgents && e.Agent) || strings.TrimSpace(e.Cmd) == "" || IsSelf(e.Cmd) {
			continue
		}
		out = append(out, store.GuideStep{
			Cmd:  e.Cmd,
			CWD:  e.CWD,
			Exit: e.Exit,
			TS:   e.TS,
		})
	}
	return out
}

// Last returns the newest n useful commands, in chronological order.
func Last(events []store.Event, n int) []store.GuideStep { return lastFrom(events, n, false) }

// LastAll is Last with AI-agent commands included.
func LastAll(events []store.Event, n int) []store.GuideStep { return lastFrom(events, n, true) }

func lastFrom(events []store.Event, n int, includeAgents bool) []store.GuideStep {
	if n <= 0 {
		return nil
	}
	steps := stepsFrom(events, includeAgents)
	if len(steps) > n {
		steps = steps[len(steps)-n:]
	}
	return steps
}

// FromSession returns the useful commands in a session, in order.
func FromSession(s *analyze.Session) []store.GuideStep { return FromSessionWith(s, false) }

// FromSessionAll is FromSession with AI-agent commands included.
func FromSessionAll(s *analyze.Session) []store.GuideStep { return FromSessionWith(s, true) }

// FromSessionWith returns a session's commands, optionally including agent
// commands.
func FromSessionWith(s *analyze.Session, includeAgents bool) []store.GuideStep {
	if s == nil {
		return nil
	}
	events := make([]store.Event, 0, len(s.Events))
	for _, e := range s.Events {
		events = append(events, e.Event)
	}
	return stepsFrom(events, includeAgents)
}

// IsSelf reports whether cmd invokes histdx (or its pre-rename name).
func IsSelf(cmd string) bool {
	fields := strings.Fields(cmd)
	if len(fields) == 0 {
		return false
	}
	switch filepath.Base(fields[0]) {
	case "histdx", "hist":
		return true
	}
	return false
}

// Markdown renders a guide as a human-readable document that can be pasted into
// a README, notes app or repo.
func Markdown(g store.Guide) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", g.Name)
	if note := strings.TrimSpace(g.Note); note != "" {
		for _, line := range strings.Split(note, "\n") {
			fmt.Fprintf(&b, "> %s\n", line)
		}
		b.WriteString("\n")
	}
	when := time.Unix(g.CreatedAt, 0).Format("Jan 2, 2006")
	fmt.Fprintf(&b, "_%d steps · saved %s", len(g.Steps), when)
	if g.Source != "" {
		fmt.Fprintf(&b, " · from %s", g.Source)
	}
	b.WriteString("_\n\n")
	for i, s := range g.Steps {
		fmt.Fprintf(&b, "%d. ", i+1)
		if strings.Contains(s.Cmd, "\n") || strings.Contains(s.Cmd, "`") {
			fmt.Fprintf(&b, "\n\n   ```sh\n")
			for _, line := range strings.Split(strings.TrimRight(s.Cmd, "\n"), "\n") {
				fmt.Fprintf(&b, "   %s\n", line)
			}
			fmt.Fprintf(&b, "   ```")
		} else {
			fmt.Fprintf(&b, "`%s`", s.Cmd)
		}
		var meta []string
		if s.Optional {
			meta = append(meta, "optional")
		}
		if s.CWD != "" {
			meta = append(meta, "in `"+ShortHome(s.CWD)+"`")
		}
		if s.Exit > 0 {
			meta = append(meta, fmt.Sprintf("exit %d", s.Exit))
		}
		if len(meta) > 0 {
			fmt.Fprintf(&b, "  \n   _%s_", strings.Join(meta, " · "))
		}
		if s.Note != "" {
			fmt.Fprintf(&b, "  \n   > %s", s.Note)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Script renders only the commands, with optional steps and notes as comments.
func Script(g store.Guide) string {
	var b strings.Builder
	for _, s := range g.Steps {
		if s.Optional {
			b.WriteString("# optional\n")
		}
		if s.Note != "" {
			for _, line := range strings.Split(s.Note, "\n") {
				b.WriteString("# " + line + "\n")
			}
		}
		b.WriteString(s.Cmd)
		if !strings.HasSuffix(s.Cmd, "\n") {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// ShortHome abbreviates a path under the user's home directory.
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
