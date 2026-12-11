package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"histdx/internal/analyze"
	"histdx/internal/guide"
	"histdx/internal/store"
)

func runGuide(db *store.DB, args []string) {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		guideUsage()
		return
	}
	switch args[0] {
	case "save", "add":
		runGuideSave(db, args[1:])
	case "list", "ls":
		runGuideList(db)
	case "show", "view":
		runGuideShow(db, args[1:])
	case "export":
		runGuideExport(db, args[1:])
	case "rm", "remove", "delete":
		runGuideRemove(db, args[1:])
	default:
		fatal("unknown guide command %q\n\n%s", args[0], guideUsageText())
	}
}

func guideUsage() { fmt.Print(guideUsageText()) }

func guideUsageText() string {
	return `usage: histdx guide <command>

  save [--last N | --session last] [--note TEXT] [--force] [--dry-run] [name]
        save a sequence of recent commands as a guide
  list  list saved guides
  show <name> [--md | --script]
        read a guide; --md for Markdown, --script for commands only
  export <name> [-o FILE]
        write a guide as Markdown (stdout unless -o is given)
  rm <name>
        remove a guide

With no source flag, save uses the most recent session.
`
}

func runGuideSave(db *store.DB, args []string) {
	lastN := 0
	session := ""
	note := ""
	force, dry := false, false
	var nameParts []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--last" || a == "-n":
			if i+1 >= len(args) {
				fatal("--last needs a number")
			}
			i++
			lastN = guideInt(args[i], "--last")
		case strings.HasPrefix(a, "--last="):
			lastN = guideInt(strings.TrimPrefix(a, "--last="), "--last")
		case a == "--session":
			if i+1 >= len(args) {
				fatal("--session needs a value (last)")
			}
			i++
			session = args[i]
		case strings.HasPrefix(a, "--session="):
			session = strings.TrimPrefix(a, "--session=")
		case a == "--note":
			if i+1 >= len(args) {
				fatal("--note needs text")
			}
			i++
			note = args[i]
		case strings.HasPrefix(a, "--note="):
			note = strings.TrimPrefix(a, "--note=")
		case a == "--force" || a == "-f":
			force = true
		case a == "--dry-run":
			dry = true
		case a == "-h" || a == "--help":
			guideUsage()
			return
		case strings.HasPrefix(a, "-"):
			fatal("unknown flag %q", a)
		default:
			nameParts = append(nameParts, a)
		}
	}
	if lastN > 0 && session != "" {
		fatal("choose one source: --last N or --session last")
	}
	if session != "" && session != "last" {
		fatal("only --session last is supported for now")
	}
	if lastN == 0 && session == "" {
		session = "last"
	}

	// Make sure the command that just ran is actually in the database before
	// deriving steps from it.
	refreshFlat(db)
	ingestCapture(db)

	events, err := db.LoadUser()
	if showAgents() {
		events, err = db.Load()
	}
	if err != nil {
		fatal("%v", err)
	}
	name := strings.TrimSpace(strings.Join(nameParts, " "))
	var steps []store.GuideStep
	var start, end int64
	var source string

	if lastN > 0 {
		if showAgents() {
			steps = guide.LastAll(events, lastN)
		} else {
			steps = guide.Last(events, lastN)
		}
		source = fmt.Sprintf("last %d", lastN)
	} else {
		ix := analyze.Build(events)
		if len(ix.Sessions) == 0 {
			fatal("no sessions found — nothing to save")
		}
		s := ix.Sessions[len(ix.Sessions)-1]
		if showAgents() {
			steps = guide.FromSessionAll(s)
		} else {
			steps = guide.FromSession(s)
		}
		start, end = s.Start.Unix(), s.End.Unix()
		source = "session"
		if name == "" {
			project := s.Project
			if project == "" || project == "—" {
				project = "Guide"
			}
			name = fmt.Sprintf("%s · %s", project, s.Start.Format("Jan 2 15:04"))
		}
		fmt.Printf("%s %s\n", dim("session"), dim(s.Title()))
	}
	if len(steps) == 0 {
		fatal("no commands to save — try --last N or do some work first")
	}
	if start == 0 {
		start = steps[0].TS
		end = steps[len(steps)-1].TS
	}
	if name == "" {
		name = "Guide · " + time.Unix(end, 0).Format("Jan 2 15:04")
	}
	g := store.Guide{
		Name:      name,
		Note:      note,
		Source:    source,
		StartTS:   start,
		EndTS:     end,
		CreatedAt: time.Now().Unix(),
		Steps:     steps,
	}
	if dry {
		printGuide(g)
		return
	}
	if err := db.SaveGuide(g, force); err != nil {
		if errors.Is(err, store.ErrGuideExists) {
			fatal("guide %q already exists (use --force to replace it)", name)
		}
		fatal("%v", err)
	}
	fmt.Printf("%s %s · %d steps\n", good("saved"), bold(name), len(steps))
	fmt.Printf("  %s %s\n", dim("view"), "histdx guide show "+strconv.Quote(name))
}

func guideInt(s, flag string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		fatal("%s needs a positive number", flag)
	}
	return n
}

func runGuideList(db *store.DB) {
	gs, err := db.Guides()
	if err != nil {
		fatal("%v", err)
	}
	if len(gs) == 0 {
		fmt.Println("no guides yet — save one from a day's session, or:")
		fmt.Println(`  histdx guide save --last 20 "Install something"`)
		return
	}
	fmt.Printf("%s\n", bold("guides"))
	for _, g := range gs {
		when := time.Unix(g.UpdatedAt, 0).Format("Jan 2")
		fmt.Printf("  %-34s %4d steps  %s\n", clipName(g.Name, 34), g.Steps, dim(when+" · "+g.Source))
	}
}

func clipName(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n <= 1 {
		return string(r[:n])
	}
	return string(r[:n-1]) + "…"
}

func runGuideShow(db *store.DB, args []string) {
	md, script := false, false
	name := ""
	for _, a := range args {
		switch a {
		case "--md", "--markdown":
			md = true
		case "--script", "--sh":
			script = true
		case "-h", "--help":
			fmt.Println("usage: histdx guide show <name> [--md | --script]")
			return
		default:
			if strings.HasPrefix(a, "-") {
				fatal("unknown flag %q", a)
			}
			if name != "" {
				name += " "
			}
			name += a
		}
	}
	if name == "" {
		fatal("usage: histdx guide show <name> [--md | --script]")
	}
	if md && script {
		fatal("choose one: --md or --script")
	}
	g, err := db.Guide(name)
	if errors.Is(err, store.ErrGuideNotFound) {
		fatal("no guide named %q — run `histdx guide list`", name)
	}
	if err != nil {
		fatal("%v", err)
	}
	if script {
		fmt.Print(guide.Script(*g))
		return
	}
	if md {
		fmt.Print(guide.Markdown(*g))
		return
	}
	printGuide(*g)
}

func printGuide(g store.Guide) {
	fmt.Printf("%s\n", bold(g.Name))
	when := time.Unix(g.CreatedAt, 0).Format("Jan 2, 2006")
	meta := fmt.Sprintf("%d steps · saved %s", len(g.Steps), when)
	if g.Source != "" {
		meta += " · from " + g.Source
	}
	fmt.Printf("  %s\n", dim(meta))
	if note := strings.TrimSpace(g.Note); note != "" {
		fmt.Println()
		for _, line := range strings.Split(note, "\n") {
			fmt.Printf("  %s\n", line)
		}
	}
	fmt.Println()
	for i, s := range g.Steps {
		lines := strings.Split(strings.TrimRight(s.Cmd, "\n"), "\n")
		fmt.Printf("  %2d  %s\n", i+1, lines[0])
		for _, line := range lines[1:] {
			fmt.Printf("      %s\n", line)
		}
		var meta []string
		if s.CWD != "" {
			meta = append(meta, "in "+guide.ShortHome(s.CWD))
		}
		if s.Exit > 0 {
			meta = append(meta, fmt.Sprintf("exit %d", s.Exit))
		}
		if len(meta) > 0 {
			fmt.Printf("      %s\n", dim(strings.Join(meta, " · ")))
		}
	}
}

func runGuideExport(db *store.DB, args []string) {
	out := ""
	name := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-o" || a == "--out":
			if i+1 >= len(args) {
				fatal("-o needs a file path")
			}
			i++
			out = args[i]
		case strings.HasPrefix(a, "--out="):
			out = strings.TrimPrefix(a, "--out=")
		case a == "-h" || a == "--help":
			fmt.Println("usage: histdx guide export <name> [-o FILE]")
			return
		case strings.HasPrefix(a, "-"):
			fatal("unknown flag %q", a)
		default:
			if name != "" {
				name += " "
			}
			name += a
		}
	}
	if name == "" {
		fatal("usage: histdx guide export <name> [-o FILE]")
	}
	g, err := db.Guide(name)
	if errors.Is(err, store.ErrGuideNotFound) {
		fatal("no guide named %q — run `histdx guide list`", name)
	}
	if err != nil {
		fatal("%v", err)
	}
	body := guide.Markdown(*g)
	if out == "" || out == "-" {
		fmt.Print(body)
		return
	}
	if err := os.WriteFile(out, []byte(body), 0o600); err != nil {
		fatal("%v", err)
	}
	fmt.Printf("%s %s\n", good("wrote"), shortPath(out))
}

func runGuideRemove(db *store.DB, args []string) {
	name := strings.TrimSpace(strings.Join(args, " "))
	if name == "" {
		fatal("usage: histdx guide rm <name>")
	}
	if err := db.DeleteGuide(name); errors.Is(err, store.ErrGuideNotFound) {
		fatal("no guide named %q", name)
	} else if err != nil {
		fatal("%v", err)
	}
	fmt.Printf("%s %s\n", good("removed"), bold(name))
}
