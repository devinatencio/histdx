package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/guide"
	"github.com/devinatencio/histdx/internal/store"
	"github.com/devinatencio/histdx/internal/tui"
)

func runGuide(db *store.DB, args []string, noAnim bool) {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		guideUsage()
		return
	}
	switch args[0] {
	case "start", "begin":
		runGuideStart(db, args[1:])
	case "status":
		runGuideStatus(db)
	case "cancel", "discard":
		runGuideCancel(db)
	case "save", "add":
		runGuideSave(db, args[1:], noAnim)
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

  start "Name" [--note TEXT] [--replace]
        start recording a guide at this point (only a timestamp is stored)
  status
        show the open guide, elapsed time and steps so far
  save [--at TIME] [--note TEXT] [--force] [--dry-run] [--yes] [name]
        finish an open guide and review it; without an open guide, save the
        most recent session or --last N commands
  cancel
        discard the open guide
  list  list saved guides
  show <name> [--md | --script]
        read a guide; --md for Markdown, --script for commands only
  export <name> [-o FILE]
        write a guide as Markdown (stdout unless -o is given)
  rm <name>
        remove a saved guide

save flags for an open guide:
  --at TIME       end the range at a time (15:04, 2h ago, 2026-12-11 15:04)
  --yes, -y       save without the TUI review
  --dry-run       print the steps; change nothing

without an open guide:
  --last N        use the newest N commands
  --session last  use the most recent session (the default)
`
}

func runGuideStart(db *store.DB, args []string) {
	note := ""
	replace := false
	var nameParts []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--note":
			if i+1 >= len(args) {
				fatal("--note needs text")
			}
			i++
			note = args[i]
		case strings.HasPrefix(a, "--note="):
			note = strings.TrimPrefix(a, "--note=")
		case a == "--replace":
			replace = true
		case a == "-h" || a == "--help":
			guideUsage()
			return
		case strings.HasPrefix(a, "-"):
			fatal("unknown flag %q", a)
		default:
			nameParts = append(nameParts, a)
		}
	}
	draft, err := db.Draft()
	if err != nil {
		fatal("%v", err)
	}
	if draft != nil && !replace {
		fatal("a guide is already open: %q (started %s); finish it with `histdx guide save`, discard it with `histdx guide cancel`, or use --replace",
			draft.Name, time.Unix(draft.StartTS, 0).Format("Jan 2 15:04"))
	}
	if draft != nil {
		fmt.Printf("%s %s\n", dim("discarded"), bold(draft.Name))
		if err := db.ClearDraft(); err != nil {
			fatal("%v", err)
		}
	}
	now := time.Now()
	name := strings.TrimSpace(strings.Join(nameParts, " "))
	if name == "" {
		name = "Guide · " + now.Format("Jan 2 15:04")
	}
	d := store.GuideDraft{Name: name, Note: note, StartTS: now.Unix(), CreatedAt: now.Unix()}
	if err := db.SaveDraft(d); err != nil {
		fatal("%v", err)
	}
	fmt.Printf("%s %s\n", good("recording guide"), bold(name))
	fmt.Printf("  %-8s %s\n", "started", now.Format("Mon Jan 2 15:04"))
	if note != "" {
		fmt.Printf("  %-8s %s\n", "note", note)
	}
	fmt.Println()
	fmt.Println("  finish and review   histdx guide save")
	fmt.Println("  see progress        histdx guide status")
	fmt.Println("  discard             histdx guide cancel")
	if _, err := db.Guide(name); err == nil {
		fmt.Println()
		fmt.Println(warn("  a saved guide already has that name; saving will need --force or a new name"))
	}
}

func runGuideStatus(db *store.DB) {
	d, err := db.Draft()
	if err != nil {
		fatal("%v", err)
	}
	if d == nil {
		fmt.Println("no guide is open")
		fmt.Println(`  start one: histdx guide start "Install Postgres"`)
		fmt.Println(`  or save history: histdx guide save --last 20 "Install Postgres"`)
		return
	}
	elapsed := time.Since(time.Unix(d.StartTS, 0))
	fmt.Printf("%s\n", bold(d.Name))
	fmt.Printf("  started %s · %s\n", time.Unix(d.StartTS, 0).Format("Mon Jan 2 15:04"), analyze.HumanWall(elapsed))
	if note := strings.TrimSpace(d.Note); note != "" {
		fmt.Printf("  note    %s\n", note)
	}
	if len(d.Steps) > 0 {
		included := 0
		for _, s := range d.Steps {
			if s.Included {
				included++
			}
		}
		end := "not frozen"
		if d.EndTS > 0 {
			end = time.Unix(d.EndTS, 0).Format("15:04")
		}
		fmt.Printf("  range   %s → %s · %d steps (%d included)\n",
			time.Unix(d.StartTS, 0).Format("15:04"), end, len(d.Steps), included)
		fmt.Println("  resume  histdx guide save")
		return
	}
	// Nothing frozen yet: count live without persisting.
	refreshFlat(db)
	ingestCapture(db)
	events, err := guideEvents(db)
	if err != nil {
		fatal("%v", err)
	}
	steps := guide.Between(events, d.StartTS, time.Now().Unix(), showAgents())
	fmt.Printf("  steps   %d so far (not frozen)\n", len(steps))
	fmt.Println("  finish  histdx guide save")
}

func runGuideCancel(db *store.DB) {
	d, err := db.Draft()
	if err != nil {
		fatal("%v", err)
	}
	if d == nil {
		fmt.Println("no guide is open")
		return
	}
	if err := db.ClearDraft(); err != nil {
		fatal("%v", err)
	}
	fmt.Printf("%s %s\n", good("discarded guide"), bold(d.Name))
}

func runGuideSave(db *store.DB, args []string, noAnim bool) {
	lastN := 0
	session := ""
	note := ""
	at := ""
	force, yes, dry := false, false, false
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
		case a == "--at":
			if i+1 >= len(args) {
				fatal("--at needs a time")
			}
			i++
			at = args[i]
		case strings.HasPrefix(a, "--at="):
			at = strings.TrimPrefix(a, "--at=")
		case a == "--force" || a == "-f":
			force = true
		case a == "--yes" || a == "-y":
			yes = true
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

	draft, err := db.Draft()
	if err != nil {
		fatal("%v", err)
	}
	if draft != nil {
		runGuideSaveDraft(db, draft, nameParts, note, at, force, yes, dry, noAnim, lastN, session)
		return
	}
	if at != "" {
		fatal("--at only applies to an open guide; start one with `histdx guide start`")
	}
	if lastN == 0 && session == "" {
		session = "last"
	}

	// Make sure the command that just ran is actually in the database before
	// deriving steps from it.
	refreshFlat(db)
	ingestCapture(db)

	events, err := guideEvents(db)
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

func runGuideSaveDraft(db *store.DB, draft *store.GuideDraft, nameParts []string, note, at string, force, yes, dry, noAnim bool, lastN int, session string) {
	if lastN > 0 || session != "" {
		fatal("a guide is open: %q; finish it with `histdx guide save` or discard it with `histdx guide cancel`", draft.Name)
	}
	if name := strings.TrimSpace(strings.Join(nameParts, " ")); name != "" {
		draft.Name = name
	}
	if note != "" {
		draft.Note = note
	}
	// Freeze the range the first time, or when --at asks for a new boundary.
	if at != "" || draft.EndTS == 0 || len(draft.Steps) == 0 {
		end := draftEnd(at, draft.StartTS)
		refreshFlat(db)
		ingestCapture(db)
		events, err := guideEvents(db)
		if err != nil {
			fatal("%v", err)
		}
		steps := guide.Between(events, draft.StartTS, end, showAgents())
		if len(steps) == 0 {
			fatal("no commands between %s and %s — nothing to save",
				time.Unix(draft.StartTS, 0).Format("15:04"), time.Unix(end, 0).Format("15:04"))
		}
		draft.EndTS = end
		draft.Steps = make([]store.GuideDraftStep, 0, len(steps))
		for _, s := range steps {
			draft.Steps = append(draft.Steps, store.GuideDraftStep{GuideStep: s, Included: true})
		}
	}
	if err := db.SaveDraft(*draft); err != nil {
		fatal("%v", err)
	}
	if dry {
		g, err := draftGuide(*draft)
		if err != nil {
			fatal("%v", err)
		}
		printGuide(g)
		return
	}
	if yes || !isInteractive() {
		if !yes {
			fatal("not a terminal — pass --yes to save without the review, or run `histdx guide save` from a terminal")
		}
		finalizeDraft(db, *draft, force)
		return
	}
	runDraftReview(db, noAnim, force)
	if d2, _ := db.Draft(); d2 != nil {
		fmt.Println("draft kept — run `histdx guide save` to resume the review")
		return
	}
	// The review saved or discarded the draft. A saved guide keeps the draft's
	// start timestamp; a discarded one leaves nothing.
	gs, _ := db.Guides()
	for _, g := range gs {
		if g.StartTS == draft.StartTS {
			fmt.Printf("%s %s · %d steps\n", good("saved"), bold(g.Name), g.Steps)
			return
		}
	}
	fmt.Println("draft discarded")
}

func draftEnd(at string, start int64) int64 {
	end := parseGuideTime(at, time.Now())
	if end < start {
		fatal("end %s is before the guide started at %s",
			time.Unix(end, 0).Format("15:04"), time.Unix(start, 0).Format("15:04"))
	}
	if end > time.Now().Add(time.Minute).Unix() {
		fatal("end %s is in the future", time.Unix(end, 0).Format("15:04"))
	}
	return end
}

func parseGuideTime(s string, now time.Time) int64 {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "now") {
		return now.Unix()
	}
	lower := strings.ToLower(s)
	if strings.HasSuffix(lower, " ago") {
		if d, err := time.ParseDuration(strings.TrimSpace(lower[:len(lower)-4])); err == nil {
			return now.Add(-d).Unix()
		}
	}
	if strings.HasPrefix(lower, "-") {
		if d, err := time.ParseDuration(lower[1:]); err == nil {
			return now.Add(-d).Unix()
		}
	}
	if d, err := time.ParseDuration(lower); err == nil {
		return now.Add(-d).Unix()
	}
	for _, layout := range []string{"15:04", "15:04:05", "2006-01-02 15:04", "2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02T15:04:05", time.RFC3339, "2006-01-02"} {
		t, err := time.ParseInLocation(layout, s, time.Local)
		if err != nil {
			continue
		}
		if layout == "15:04" || layout == "15:04:05" {
			y, m, d := now.Date()
			t = time.Date(y, m, d, t.Hour(), t.Minute(), t.Second(), 0, time.Local)
		}
		return t.Unix()
	}
	fatal("cannot parse time %q (try 15:04, 2h ago, or 2026-12-11 15:04)", s)
	return 0
}

func finalizeDraft(db *store.DB, d store.GuideDraft, force bool) {
	g, err := draftGuide(d)
	if err != nil {
		fatal("%v", err)
	}
	if err := db.SaveGuide(g, force); err != nil {
		if errors.Is(err, store.ErrGuideExists) {
			fatal("guide %q already exists (use --force to replace it, or rename it)", g.Name)
		}
		fatal("%v", err)
	}
	if err := db.ClearDraft(); err != nil {
		fatal("%v", err)
	}
	fmt.Printf("%s %s · %d steps\n", good("saved"), bold(g.Name), len(g.Steps))
	fmt.Printf("  %s %s\n", dim("view"), "histdx guide show "+strconv.Quote(g.Name))
}

func draftGuide(d store.GuideDraft) (store.Guide, error) {
	var steps []store.GuideStep
	for _, s := range d.Steps {
		if s.Included {
			steps = append(steps, s.GuideStep)
		}
	}
	if len(steps) == 0 {
		return store.Guide{}, errors.New("no steps are included — keep at least one in the review")
	}
	return store.Guide{
		Name:      d.Name,
		Note:      d.Note,
		Source:    "marker",
		StartTS:   d.StartTS,
		EndTS:     d.EndTS,
		CreatedAt: time.Now().Unix(),
		Steps:     steps,
	}, nil
}

func guideEvents(db *store.DB) ([]store.Event, error) {
	if showAgents() {
		return db.Load()
	}
	return db.LoadUser()
}

func guideInt(s, flag string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		fatal("%s needs a positive number", flag)
	}
	return n
}

func isInteractive() bool {
	if !isTTY() {
		return false
	}
	out, err := os.Stdout.Stat()
	return err == nil && out.Mode()&os.ModeCharDevice != 0
}

func runDraftReview(db *store.DB, noAnim, force bool) {
	ix, err := loadIndex(db)
	if err != nil {
		fatal("%v", err)
	}
	opts := tui.Options{
		Index:         ix,
		Labels:        loadLabels(db),
		Store:         labelStore{db: db},
		Guides:        db,
		Doctor:        doctorNotes(db, ix),
		NoAnim:        noAnim,
		Theme:         themeMode,
		IncludeAgents: showAgents(),
		StartDraft:    true,
		DraftReplace:  force,
	}
	m := tui.New(opts)
	p := tea.NewProgram(m)
	if _, err := p.Run(); err != nil {
		fatal("%v", err)
	}
}

func runGuideList(db *store.DB) {
	gs, err := db.Guides()
	if err != nil {
		fatal("%v", err)
	}
	d, _ := db.Draft()
	if len(gs) == 0 && d == nil {
		fmt.Println("no guides yet — save one from a day's session, or:")
		fmt.Println(`  histdx guide save --last 20 "Install something"`)
		return
	}
	fmt.Printf("%s\n", bold("guides"))
	if d != nil {
		fmt.Printf("  %-34s %4d steps  %s\n", clipName("OPEN · "+d.Name, 34), len(d.Steps), dim("open now · histdx guide save"))
	}
	for _, g := range gs {
		when := time.Unix(g.UpdatedAt, 0).Format("Jan 2")
		fmt.Printf("  %-34s %4d steps  %s\n", clipName(g.Name, 34), g.Steps, dim(when+" · "+g.Source))
	}
	if len(gs) == 0 {
		fmt.Println("  " + dim("no saved guides yet — finish the open one with `histdx guide save`"))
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
		if s.Optional {
			meta = append(meta, "optional")
		}
		if s.CWD != "" {
			meta = append(meta, "in "+guide.ShortHome(s.CWD))
		}
		if s.Exit > 0 {
			meta = append(meta, fmt.Sprintf("exit %d", s.Exit))
		}
		if len(meta) > 0 {
			fmt.Printf("      %s\n", dim(strings.Join(meta, " · ")))
		}
		if s.Note != "" {
			fmt.Printf("      %s\n", "note: "+s.Note)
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
