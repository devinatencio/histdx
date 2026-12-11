package analyze

import (
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Variant is one exact command inside a family.
type Variant struct {
	Cmd   string
	N     int
	Fails int
	Last  time.Time
}

// Cluster is a command family: the auto-derived "things I can do" unit.
type Cluster struct {
	Sig      string
	Tool     string
	N        int
	Fails    int
	Known    int // events with a real exit code
	Last     time.Time
	TopCWD   string
	Variants []Variant
}

// SuccessRate returns 0..100, or -1 when no exit codes were recorded.
func (c Cluster) SuccessRate() int {
	if c.Known == 0 {
		return -1
	}
	return 100 * (c.Known - c.Fails) / c.Known
}

// TopVariant returns the most frequent exact command in the family.
func (c Cluster) TopVariant() string {
	if len(c.Variants) == 0 {
		return ""
	}
	return c.Variants[0].Cmd
}

// familyTools are the programs where the second word carries meaning. For
// everything else (`ls`, `python`, `rg`) the program alone is the family.
var familyTools = map[string]bool{
	"docker": true, "podman": true, "docker-compose": true,
	"git": true, "gh": true, "kubectl": true, "helm": true, "terraform": true,
	"brew": true, "apt": true, "dnf": true, "yum": true, "pacman": true,
	"go": true, "cargo": true, "npm": true, "pnpm": true, "yarn": true,
	"pip": true, "pip3": true, "uv": true, "poetry": true,
	"systemctl": true, "aws": true, "gcloud": true, "az": true,
	"make": true, "mvn": true, "gradle": true, "rails": true,
}

// familyGroups are subcommands whose *next* word is the real verb.
var familyGroups = map[string]bool{
	"compose": true, "remote": true, "config": true, "stash": true, "tag": true,
	"branch": true, "worktree": true, "submodule": true, "volume": true,
	"network": true, "system": true, "container": true, "image": true,
	"context": true, "rollout": true, "mod": true, "repo": true,
	"services": true, "state": true, "s3": true, "ec2": true, "iam": true,
	"logs": true, "eks": true, "lambda": true,
}

// Family collapses a command to its family: `docker compose up -d` and
// `docker compose up api` both become "docker compose up".
func Family(cmd string) string {
	tool := ToolOf(cmd)
	if tool == "?" {
		return "?"
	}
	if !familyTools[tool] {
		return tool
	}
	toks := strings.Fields(cmd)
	start := -1
	for i, t := range toks {
		if filepath.Base(t) == tool {
			start = i
			break
		}
	}
	if start < 0 {
		return tool
	}
	parts := []string{tool}
	for i := start + 1; i < len(toks) && len(parts) < 3; i++ {
		t := toks[i]
		if strings.HasPrefix(t, "-") || strings.Contains(t, "=") {
			continue
		}
		// A path or a quoted argument is data, not a verb.
		if strings.HasPrefix(t, "~") || strings.HasPrefix(t, ".") || strings.Contains(t, "/") ||
			strings.Contains(t, ":") || strings.HasPrefix(t, "\"") || strings.HasPrefix(t, "'") {
			break
		}
		parts = append(parts, t)
		if !familyGroups[t] {
			break
		}
	}
	return strings.Join(parts, " ")
}

// buildClusters fills ix.Clusters. Called once from Build.
func (ix *Index) buildClusters() {
	type build struct {
		c    Cluster
		dirs map[string]int
		vars map[string]*Variant
	}
	bySig := map[string]*build{}
	for _, e := range ix.Events {
		sig := Family(e.Cmd)
		b := bySig[sig]
		if b == nil {
			b = &build{
				c:    Cluster{Sig: sig, Tool: ToolOf(e.Cmd)},
				dirs: map[string]int{},
				vars: map[string]*Variant{},
			}
			bySig[sig] = b
		}
		b.c.N++
		if e.Exit >= 0 {
			b.c.Known++
			if e.Exit > 0 {
				b.c.Fails++
			}
		}
		if t := e.Time(); t.After(b.c.Last) {
			b.c.Last = t
		}
		if e.CWD != "" {
			b.dirs[e.CWD]++
		}
		key := CmdKey(e.Cmd)
		v := b.vars[key]
		if v == nil {
			v = &Variant{Cmd: key}
			b.vars[key] = v
		}
		v.N++
		if e.Exit > 0 {
			v.Fails++
		}
		if t := e.Time(); t.After(v.Last) {
			v.Last = t
		}
	}

	ix.ClusterBySig = make(map[string]*Cluster, len(bySig))
	for sig, b := range bySig {
		b.c.TopCWD = topName(b.dirs)
		for _, v := range b.vars {
			b.c.Variants = append(b.c.Variants, *v)
		}
		sort.Slice(b.c.Variants, func(i, j int) bool {
			if b.c.Variants[i].N != b.c.Variants[j].N {
				return b.c.Variants[i].N > b.c.Variants[j].N
			}
			return b.c.Variants[i].Last.After(b.c.Variants[j].Last)
		})
		if len(b.c.Variants) > 6 {
			b.c.Variants = b.c.Variants[:6]
		}
		c := b.c
		ix.Clusters = append(ix.Clusters, &c)
		ix.ClusterBySig[sig] = &c
	}
	sort.Slice(ix.Clusters, func(i, j int) bool {
		if ix.Clusters[i].N != ix.Clusters[j].N {
			return ix.Clusters[i].N > ix.Clusters[j].N
		}
		return ix.Clusters[i].Sig < ix.Clusters[j].Sig
	})
}

// EventsFor returns the family's events, newest first.
func (ix *Index) EventsFor(sig string) []*Event {
	var out []*Event
	for i := len(ix.Events) - 1; i >= 0; i-- {
		if Family(ix.Events[i].Cmd) == sig {
			out = append(out, ix.Events[i])
		}
	}
	return out
}
