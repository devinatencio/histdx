// histdx — a time machine for your shell history.
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/capture"
	"github.com/devinatencio/histdx/internal/config"
	"github.com/devinatencio/histdx/internal/runs"
	"github.com/devinatencio/histdx/internal/secrets"
	"github.com/devinatencio/histdx/internal/shellhook"
	"github.com/devinatencio/histdx/internal/sources"
	"github.com/devinatencio/histdx/internal/store"
	"github.com/devinatencio/histdx/internal/tui"
)

// version is a variable so release builds can set it with -ldflags
// "-X main.version=...". The value here is the development default.
var version = "0.22.1"

func main() {
	themeMode = themeFromConfig()
	args, noAnim := parseFlags(os.Args[1:])
	// Theme is a preference command and does not need the history database.
	if len(args) > 0 && args[0] == "theme" {
		runTheme(args[1:])
		return
	}
	// Bring a pre-rename hist data directory across before opening the DB.
	_, _ = store.MigrateLegacy()
	dbPath := filepath.Join(store.DataDir(), "histdx.db")
	db, err := store.Open(dbPath)
	if err != nil {
		fatal("cannot open %s: %v", dbPath, err)
	}
	defer db.Close()

	cmd := ""
	if len(args) > 0 {
		cmd = args[0]
	}
	switch cmd {
	case "", "tui", "open":
		runTUI(db, noAnim)
	case "import":
		runImport(db, args[1:])
	case "export":
		runExport(db, args[1:])
	case "doctor":
		runDoctor(db)
	case "secrets":
		runSecrets(db, args[1:])
	case "init":
		runInit(db, args[1:])
	case "label", "labels":
		runLabel(db, args[1:])
	case "guide", "guides":
		runGuide(db, args[1:], noAnim)
	case "service", "services":
		runService(args[1:])
	case "run":
		runRun(db, args[1:])
	case "pick":
		runPick(db, args[1:])
	case "bench":
		runBench(args[1:])
	case "capture":
		runCapture(db, args[1:])
	case "dedupe":
		runDedupe(db, args[1:])
	case "review":
		runReview(db, args[1:])
	case "demo":
		runDemo(noAnim)
	case "stats":
		runStats(db)
	case "snapshot":
		runSnapshot(db, args[1:])
	case "version":
		fmt.Println("histdx", version)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		usage()
		os.Exit(2)
	}
}

// themeMode is resolved once from --theme or HISTDX_THEME and passed to every
// TUI entry point (timeline, picker, demo, snapshot, guide review).
var themeMode = tui.ThemeAuto

// themeFromConfig is the base preference. parseFlags then applies
// HISTDX_THEME and --theme as overrides.
func themeFromConfig() tui.ThemeMode {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "histdx: %v; using auto\n", err)
		return tui.ThemeAuto
	}
	if cfg.Theme == "" {
		return tui.ThemeAuto
	}
	mode, err := tui.ParseTheme(cfg.Theme)
	if err != nil {
		fmt.Fprintf(os.Stderr, "histdx: %v; using auto\n", err)
		return tui.ThemeAuto
	}
	return mode
}

func parseFlags(args []string) ([]string, bool) {
	noAnim := false
	themeSet := false
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--no-anim":
			noAnim = true
		case a == "--no-color":
			os.Setenv("NO_COLOR", "1")
		case a == "--agents":
			os.Setenv("HISTDX_SHOW_AGENTS", "1")
		case a == "--theme":
			if i+1 >= len(args) {
				fatal("--theme needs auto, dark, light or mono")
			}
			i++
			mode, err := tui.ParseTheme(args[i])
			if err != nil {
				fatal("%v", err)
			}
			themeMode = mode
			themeSet = true
		case strings.HasPrefix(a, "--theme="):
			mode, err := tui.ParseTheme(strings.TrimPrefix(a, "--theme="))
			if err != nil {
				fatal("%v", err)
			}
			themeMode = mode
			themeSet = true
		case a == "--version":
			fmt.Println("histdx", version)
			os.Exit(0)
		case a == "-h" || a == "--help":
			if len(rest) == 0 {
				rest = append(rest, "help")
			} else {
				rest = append(rest, a)
			}
		default:
			rest = append(rest, a)
		}
	}
	if !themeSet {
		if v := os.Getenv("HISTDX_THEME"); v != "" {
			mode, err := tui.ParseTheme(v)
			if err != nil {
				fmt.Fprintf(os.Stderr, "histdx: %v; using auto\n", err)
			} else {
				themeMode = mode
			}
		}
	}
	return rest, noAnim
}

func runTheme(args []string) {
	cfg, err := config.Load()
	if err != nil {
		fatal("%v", err)
	}
	if len(args) == 0 {
		configured := cfg.Theme
		if configured == "" {
			configured = "auto (default)"
		}
		fmt.Printf("%s\n\n", bold("histdx theme"))
		fmt.Printf("  %-11s %s\n", "configured", configured)
		fmt.Printf("  %-11s %s\n", "effective", themeMode)
		fmt.Printf("  %-11s %s\n", "file", shortPath(config.Path()))
		return
	}
	if args[0] == "-h" || args[0] == "--help" {
		fmt.Print("usage: histdx theme [auto|dark|light|mono]\n")
		return
	}
	if len(args) > 1 {
		fatal("usage: histdx theme [auto|dark|light|mono]")
	}
	mode, err := tui.ParseTheme(args[0])
	if err != nil {
		fatal("%v", err)
	}
	cfg.Theme = mode.String()
	if err := config.Save(cfg); err != nil {
		fatal("%v", err)
	}
	fmt.Printf("%s %s\n", good("saved"), mode.String())
	fmt.Printf("  %-11s %s\n", "file", shortPath(config.Path()))
	fmt.Println(dim("  applies to the timeline, picker, demo and snapshot"))
	if v := os.Getenv("HISTDX_THEME"); v != "" {
		fmt.Printf("  %s\n", warn("HISTDX_THEME="+v+" overrides the saved value for this environment"))
	}
}

func usage() {
	fmt.Print(`histdx — a time machine for your shell history

usage:
  histdx              open the timeline
  histdx --agents     include commands run by AI coding agents (hidden by default)
  histdx init         install the zsh capture hook (exit code, cwd, duration)
  histdx import       import history from zsh, bash, fish, atuin or mcfly
  histdx import --file history.jsonl   merge a histdx export
  histdx import --reset-approx        rebuild estimated flat history
  histdx service install   import in the background (launchd/systemd --user)
  histdx service status | uninstall
  histdx export [-o FILE]              write a JSONL export of events and labels
  histdx doctor       check how much history you are actually keeping
  histdx theme light  save the default palette (auto, dark, light or mono)
  histdx secrets [--details] [--peek] [--sources]   scan stored history for secrets
  histdx secrets --apply      scrub the database and raw spool (backs up first)
  histdx stats        print a plain-text summary
  histdx review       what you did today (--week for the week, --day YYYY-MM-DD)
  histdx label list   list named command families
  histdx label add "deploy prod" "docker compose up" "docker compose -f prod.yml up -d"
  histdx label rm "docker compose up"
  histdx guide save --last 20 "Install Postgres"  save a command sequence
  histdx guide start "Install Postgres"  record a range; save to review it
  histdx guide status | save | cancel
  histdx guide list | show NAME | export NAME -o FILE
  histdx run <label>  run a labeled command (--print, --yes, --set k=v, --cwd dir)
  histdx capture compact   ingest the spool and start a fresh one
  histdx dedupe [--dry-run]  remove flat copies of commands a richer source has
  histdx pick [--query TEXT]  interactive picker for shell widgets
  histdx bench [--events N]  measure a synthetic corpus (never touches your DB)
  histdx version

init flags:
  --write           apply the hook to your shell config (backs it up first)
  --print           print the hook for dotfiles, change nothing
  --remove          remove the hook
  --keys            also bind Up / Ctrl-R to histdx pick
  --insert-key KEY  also bind KEY to histdx pick, e.g. --insert-key '^X^P' (zsh)

flags:
  --theme MODE      one-off palette: auto, dark, light or mono
                    persist with: histdx theme MODE; also HISTDX_THEME
  --no-anim         disable the reveal animation
  --no-color        disable color (also honours NO_COLOR)
`)
}

func runTUI(db *store.DB, noAnim bool) {
	n, err := db.Count()
	if err != nil {
		fatal("read database: %v", err)
	}
	if n == 0 {
		fmt.Fprintln(os.Stderr, dim("first run — importing your shell history…"))
		if err := importAndReport(db, false, false); err != nil {
			fatal("import failed: %v", err)
		}
	} else {
		refreshFlat(db)
		ingestCapture(db)
	}
	ix, err := loadIndex(db)
	if err != nil {
		fatal("load: %v", err)
	}
	if len(ix.Events) == 0 {
		fmt.Println("No history found.")
		fmt.Println()
		fmt.Println("histdx looked for ~/.zsh_history, ~/.bash_history, fish history, atuin and mcfly.")
		fmt.Println("If your shell keeps history somewhere else, set HISTFILE and try again.")
		return
	}
	notes := doctorNotes(db, ix)
	opts := tui.Options{
		Index:         ix,
		Labels:        loadLabels(db),
		Store:         labelStore{db: db},
		Guides:        db,
		Doctor:        notes,
		NoAnim:        noAnim,
		Theme:         themeMode,
		IncludeAgents: showAgents(),
		RecordRun: func(cmd, cwd string, start time.Time, exit int) error {
			return runs.Record(db, cmd, cwd, start, exit)
		},
	}
	m := tui.New(opts)
	p := tea.NewProgram(m)
	if _, err := p.Run(); err != nil {
		fatal("%v", err)
	}
}

// labelStore adapts the database to the TUI's persistence interface.
type labelStore struct{ db *store.DB }

func (l labelStore) SaveLabel(name, signature, template string) error {
	return l.db.SaveLabel(store.Label{Name: name, Signature: signature, Template: template})
}

func (l labelStore) DeleteLabel(signature string) error {
	return l.db.DeleteLabel(signature)
}

func loadLabels(db *store.DB) []tui.Label {
	ls, err := db.Labels()
	if err != nil {
		return nil
	}
	out := make([]tui.Label, 0, len(ls))
	for _, l := range ls {
		out = append(out, tui.Label{Name: l.Name, Signature: l.Signature, Template: l.Template, CreatedAt: l.CreatedAt})
	}
	return out
}

func importAndReport(db *store.DB, forceFlat, quiet bool) error {
	before, _ := db.Count()
	skip := false
	if before > 0 && !forceFlat {
		skip = skipFlatImports(db)
	}
	results, added, err := sources.ImportAll(db, sources.Options{SkipFlat: skip})
	if err != nil {
		return err
	}
	// Ingest after the flat files: hook events replace flat duplicates.
	hookN := ingestCapture(db)
	if quiet {
		// A background import is a good moment to rotate the spool. Otherwise
		// raw command text sits in capture.log until the 8 MB threshold, long
		// after the redacted copy is safely in SQLite.
		if _, err := capture.Compact(db); err != nil {
			fmt.Fprintf(os.Stderr, "histdx: capture compact: %v\n", err)
		}
		return nil
	}
	agentN, _ := db.AgentCount()
	printImport(results, added, before == 0, hookN, skip, agentN)
	return nil
}

func skipFlatImports(db *store.DB) bool {
	sh := shellhook.Detect()
	if !sh.Supported || !shellhook.Installed(sh.RC) {
		return false
	}
	n, err := db.SourceCount("hook")
	return err == nil && n > 0
}

func ingestCapture(db *store.DB) int {
	n, err := capture.Ingest(db)
	if err != nil {
		fmt.Fprintf(os.Stderr, "histdx: capture: %v\n", err)
	}
	// The spool holds raw commands; keep it readable only by the user.
	if p := capture.Path(); n > 0 {
		_ = os.Chmod(p, 0o600)
	}
	return n
}

// refreshFlat re-imports flat history files when they changed since the last
// import. Without this, a hunt through ~/.zsh_history would only see commands
// from the previous `histdx import`. Costs one stat per source when nothing moved.
func refreshFlat(db *store.DB) {
	// A database imported before agent commands were marked needs one Atuin
	// re-read even when the source fingerprint has not moved.
	if sources.NeedsAgentBackfill(db) {
		_, _, _ = sources.ImportAll(db, sources.Options{SkipFlat: skipFlatImports(db)})
		return
	}
	if skipFlatImports(db) {
		return
	}
	fp := sources.Fingerprint()
	if fp == "" {
		return
	}
	if last, _ := db.Meta(sources.FingerprintKey); last == fp {
		return
	}
	_, _, _ = sources.ImportAll(db, sources.Options{})
}

func printImport(results []sources.Result, added int, firstRun bool, hookN int, skippedFlat bool, agentN int) {
	fmt.Printf("%s\n", bold("sources"))
	found := false
	for _, r := range results {
		if r.Err != nil {
			fmt.Printf("  %-7s %s  %s\n", r.Name, dim(shortPath(r.Path)), dim("skipped: "+r.Err.Error()))
			continue
		}
		if r.Kept == 0 && r.Read == 0 && r.Notes == "" {
			continue
		}
		found = true
		fmt.Printf("  %-7s %-52s %6d parsed  %6d kept\n", r.Name, dim(shortPath(r.Path)), r.Read, r.Kept)
		if r.Notes != "" {
			fmt.Printf("  %-7s %s\n", "", dim("↳ "+r.Notes))
		}
	}
	if hookN > 0 {
		found = true
		fmt.Printf("  %-7s %-52s %6d new\n", "hook", dim(shortPath(capture.Path())), hookN)
	}
	if skippedFlat {
		fmt.Println("  " + dim("flat history skipped — capture hook is active (use `histdx import --flat` to merge)"))
	}
	if agentN > 0 && !showAgents() {
		fmt.Printf("  %-7s %s\n", "agents", dim(fmt.Sprintf("%d hidden — launch with --agents to show", agentN)))
	}
	if !found && added == 0 && !skippedFlat {
		fmt.Println("  no readable history files found")
	}
	if added > 0 {
		fmt.Printf("\n%s\n", bold(fmt.Sprintf("imported %d new commands", added)))
	} else if !firstRun {
		fmt.Printf("\n%s\n", dim("nothing new"))
	}
}

func runImport(db *store.DB, args []string) {
	forceFlat := false
	quiet := false
	resetApprox := false
	file := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			fmt.Print(`usage: histdx import [--flat] [--file FILE] [--quiet] [--reset-approx]

Reads zsh, bash, fish, Atuin and McFly history and ingests the hook spool.
  --flat           force flat files even when a hook or Atuin is active
  --file FILE, -f  merge a histdx JSONL export instead
  --quiet, -q      no report; used by the background importer
  --reset-approx   delete estimated events and rebuild flat history once
`)
			return
		case a == "--flat":
			forceFlat = true
		case a == "--quiet" || a == "-q":
			quiet = true
		case a == "--reset-approx":
			resetApprox = true
		case a == "--file" || a == "-f":
			if i+1 >= len(args) {
				fatal("--file needs a path")
			}
			file = args[i+1]
			i++
		case strings.HasPrefix(a, "--file="):
			file = strings.TrimPrefix(a, "--file=")
		}
	}
	if file != "" {
		runImportFile(db, file)
		return
	}
	if resetApprox {
		n, err := db.DeleteApprox()
		if err != nil {
			fatal("%v", err)
		}
		fmt.Printf("%s %d estimated commands\n", good("removed"), n)
	}
	if err := importAndReport(db, forceFlat, quiet); err != nil {
		fatal("%v", err)
	}
	if quiet {
		return
	}
	ix, err := loadIndex(db)
	if err != nil {
		fatal("%v", err)
	}
	if len(ix.Events) > 0 {
		fmt.Printf("%s\n", dim(fmt.Sprintf("%d commands · %d active days · %s → %s",
			len(ix.Events), ix.ActiveDays(), ix.First.Format("Jan 2"), ix.Last.Format("Jan 2"))))
	}
}

func runInit(db *store.DB, args []string) {
	write, remove, printOnly, keys := false, false, false, false
	insertKey := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--write":
			write = true
		case a == "--remove":
			remove = true
		case a == "--print":
			printOnly = true
		case a == "--keys":
			keys = true
		case a == "--insert-key":
			if i+1 >= len(args) {
				fatal("--insert-key needs a zsh key sequence, for example ^X^P")
			}
			i++
			insertKey = args[i]
		case strings.HasPrefix(a, "--insert-key="):
			insertKey = strings.TrimPrefix(a, "--insert-key=")
		}
	}
	if insertKey != "" && !shellhook.ValidInsertKey(insertKey) {
		fatal("--insert-key must be a zsh key sequence such as ^X^P")
	}
	sh := shellhook.Detect()

	if remove {
		if !sh.Supported {
			fatal("histdx does not manage a hook for %s", sh.Name)
		}
		backup, err := shellhook.Uninstall(sh.RC)
		if err != nil {
			fatal("%v", err)
		}
		fmt.Printf("removed histdx capture from %s\n", shortPath(sh.RC))
		if backup != "" {
			fmt.Printf("backup: %s\n", shortPath(backup))
		}
		fmt.Println(dim("commands already captured stay in the database"))
		return
	}

	includeHistory := true
	if z := shellConfig(); z.fileSize >= 200000 && z.histSize >= 200000 {
		includeHistory = false
	}
	exe, err := os.Executable()
	if err != nil || exe == "" {
		exe = "histdx"
	}
	block := shellhook.ZshBlockWithKey(store.DefaultDataDir(), includeHistory, keys, insertKey, exe)

	if printOnly {
		fmt.Print(block)
		return
	}

	fmt.Printf("%s %s\n\n", bold("histdx init"), dim("v"+version))
	if !sh.Supported {
		fmt.Printf("  %-12s %s\n", "shell", sh.Name)
		if sh.RC != "" {
			fmt.Printf("  %-12s %s\n", "config", shortPath(sh.RC))
		}
		fmt.Println()
		fmt.Println("  zsh is the only shell with a tested capture hook today.")
		fmt.Println("  On bash or fish, use atuin — histdx already imports its exit codes,")
		fmt.Println("  working directories and durations.")
		if sh.Name == "bash" {
			fmt.Println()
			fmt.Println("  For plain bash history, add to ~/.bashrc:")
			fmt.Printf("    HISTTIMEFORMAT='%%s'\n")
			fmt.Println("  New commands will then carry timestamps; existing lines cannot")
			fmt.Println("  be placed on the timeline because bash never recorded their time.")
		}
		return
	}

	fmt.Printf("  %-12s %s\n", "shell", "zsh")
	fmt.Printf("  %-12s %s\n", "config", shortPath(sh.RC))
	fmt.Printf("  %-12s %s\n", "spool", shortPath(capture.Path()))
	if includeHistory {
		z := shellConfig()
		from := "unset"
		if z.fileSize > 0 {
			from = fmt.Sprintf("%d", z.fileSize)
		}
		fmt.Printf("  %-12s SAVEHIST %s → 200000\n", "history", from)
	} else {
		fmt.Printf("  %-12s already large enough\n", "history")
	}
	fmt.Println()
	fmt.Println("  Records each command with time, exit code, duration and directory.")
	fmt.Println("  Uses shell builtins only, so your prompt does not spawn a process.")
	fmt.Println()
	fmt.Println(dim("  --- what will be added to " + shortPath(sh.RC) + " ---"))
	for _, line := range strings.Split(block, "\n") {
		fmt.Println("  " + line)
	}
	fmt.Println(dim("  --- end ---"))
	fmt.Println()
	if shellhook.Installed(sh.RC) {
		fmt.Println(warn("  replacing the existing histdx block"))
	} else if shellhook.LegacyInstalled(sh.RC) {
		fmt.Println(warn("  replacing the old hist capture block"))
	}
	if keys {
		fmt.Println("  keys:      Up / Ctrl-R will open `histdx pick`")
		if n, _ := db.SourceCount("atuin"); n > 0 {
			fmt.Println(warn("  note: atuin also binds Up / Ctrl-R; --keys will override it"))
		}
	}
	if insertKey != "" {
		fmt.Printf("  insert key: %s will open `histdx pick`\n", insertKey)
	}

	if !write {
		apply := "histdx init --write"
		printHint := "histdx init --print"
		if keys {
			apply += " --keys"
			printHint += " --keys"
		}
		if insertKey != "" {
			apply += " --insert-key '" + insertKey + "'"
			printHint += " --insert-key '" + insertKey + "'"
		}
		fmt.Printf("  apply:     %s\n", apply)
		fmt.Printf("  dotfiles:  %s\n", printHint)
		return
	}

	if err := os.MkdirAll(store.DataDir(), 0o700); err != nil {
		fatal("%v", err)
	}
	// Bring the past in first: the hook only records forward.
	hookN, _ := db.SourceCount("hook")
	if err := importAndReport(db, hookN == 0, false); err != nil {
		fatal("import: %v", err)
	}
	backup, err := shellhook.Install(sh.RC, block)
	if err != nil {
		fatal("%v", err)
	}
	fmt.Printf("\n%s\n", good("  installed"))
	if backup != "" {
		fmt.Printf("  %-10s %s\n", "backup", shortPath(backup))
	}
	fmt.Printf("  %-10s open a new terminal (or: source %s)\n", "next", shortPath(sh.RC))
	fmt.Println("             run a command, then `histdx` — it will have cwd, exit and duration")
	if keys {
		fmt.Printf("  %-10s Up / Ctrl-R open the picker\n", "keys")
	}
	fmt.Printf("  %-10s histdx init --remove\n", "undo")
	if n, _ := db.SourceCount("atuin"); n > 0 {
		fmt.Println()
		fmt.Println(warn("  note: atuin is already recording. Running both duplicates history;"))
		fmt.Println(warn("        the hook is only useful on shells atuin is not covering."))
	}
}

func runDoctor(db *store.DB) {
	refreshFlat(db)
	ingestCapture(db)
	ix, err := loadIndex(db)
	if err != nil {
		fatal("%v", err)
	}
	fmt.Printf("%s %s\n\n", bold("histdx doctor"), dim("v"+version))

	size := int64(0)
	if fi, err := os.Stat(db.Path); err == nil {
		size = fi.Size()
	}
	fmt.Printf("  %-12s %s\n", "database", shortPath(db.Path))
	fmt.Printf("  %-12s %s\n", "size", humanBytes(size))
	fmt.Printf("  %-12s %d\n", "events", len(ix.Events))
	if len(ix.Events) > 0 {
		fmt.Printf("  %-12s %s → %s (%d days)\n", "span",
			ix.First.Format("Jan 2, 2006"), ix.Last.Format("Jan 2, 2006"), ix.Span())
		fmt.Printf("  %-12s %d active · %.0f per active day\n", "days",
			ix.ActiveDays(), float64(len(ix.Events))/float64(max(1, ix.ActiveDays())))
	}
	srcs, _ := db.Sources()
	for _, s := range []string{"zsh", "bash", "fish", "atuin", "mcfly", "histdx"} {
		if n, ok := srcs[s]; ok {
			fmt.Printf("  %-12s %s\n", "source", fmt.Sprintf("%s (%d)", s, n))
		}
	}
	if agentN, _ := db.AgentCount(); agentN > 0 {
		fmt.Printf("  %-12s %d hidden (AI agents; --agents to show)\n", "agents", agentN)
	}
	if d, _ := db.Draft(); d != nil {
		detail := "started " + time.Unix(d.StartTS, 0).Format("Jan 2 15:04")
		if len(d.Steps) > 0 {
			detail += fmt.Sprintf(" · %d steps", len(d.Steps))
		}
		fmt.Printf("  %-12s %s · %s\n", "open guide", d.Name, detail)
	}
	if ix.Redacted > 0 {
		fmt.Printf("  %-12s %d commands (tokens, passwords, keys)\n", "scrubbed", ix.Redacted)
	}
	if len(ix.Events) > 0 {
		if v, _ := db.Meta(store.ScrubVersionKey); v != strconv.Itoa(secrets.Version) {
			fmt.Printf("  %-12s %s\n", "secrets", dim("run `histdx secrets` to scan stored history with the current rules"))
		}
	}
	if n, _ := db.ApproxCount(); n > 0 {
		fmt.Printf("  %-12s %d commands (no shell timestamps; file mtime)\n", "estimated", n)
	}

	z := shellConfig()
	fmt.Printf("\n%s\n", bold("shell"))
	switch {
	case z.file == "":
		fmt.Printf("  %s\n", dim("no shell config found"))
	case z.shell == "fish":
		fmt.Printf("  %-12s %s\n", "config", shortPath(z.file))
		fmt.Printf("  %-12s %s\n", "history", dim("fish keeps its own history file"))
	default:
		fmt.Printf("  %-12s %s\n", "config", shortPath(z.file))
		label := "SAVEHIST"
		if z.shell == "bash" {
			label = "HISTFILESIZE"
		}
		fmt.Printf("  %-12s HISTSIZE=%d  %s=%d\n", "limits", z.histSize, label, z.fileSize)
		if z.fileSize <= 0 {
			fmt.Println("  " + warn("this shell keeps NO history file"))
		} else {
			perDay := 0
			if ix.ActiveDays() > 0 {
				perDay = len(ix.Events) / ix.ActiveDays()
			}
			if perDay > 0 {
				fmt.Printf("  %-12s %d entries (~%d days at your pace)\n", "capacity", z.fileSize, z.fileSize/perDay)
			} else {
				fmt.Printf("  %-12s %d entries\n", "capacity", z.fileSize)
			}
		}
		if z.append {
			fmt.Printf("  %-12s %s\n", "append", good("on — history is written as you go"))
		} else {
			advice := "add INC_APPEND_HISTORY"
			if z.shell == "bash" {
				advice = "add `shopt -s histappend`"
			}
			fmt.Printf("  %-12s %s\n", "append", warn("off — "+advice))
		}
		if !z.timestamps {
			advice := "add EXTENDED_HISTORY"
			if z.shell == "bash" {
				advice = "set HISTTIMEFORMAT='%s'"
			}
			fmt.Printf("  %-12s %s\n", "timestamps", warn("off — "+advice+" for new commands"))
		}
	}

	// Capture hook.
	sh := shellhook.Detect()
	hookOn := sh.Supported && shellhook.Installed(sh.RC)
	spoolPath := capture.Path()
	var spoolSize int64
	if fi, err := os.Stat(spoolPath); err == nil {
		spoolSize = fi.Size()
	}
	hookN, _ := db.SourceCount("hook")
	oldPath := capture.OldPath()
	_, oldErr := os.Stat(oldPath)
	hasOld := oldErr == nil
	var lastHook time.Time
	for _, e := range ix.Events {
		if e.Source == "hook" && e.Time().After(lastHook) {
			lastHook = e.Time()
		}
	}
	fmt.Printf("\n%s\n", bold("capture"))
	if hookOn {
		fmt.Printf("  %-12s %s\n", "hook", good("on")+" · "+shortPath(sh.RC))
		if shellhook.KeysInstalled(sh.RC) {
			fmt.Printf("  %-12s %s\n", "keys", "on · Up / Ctrl-R open histdx pick")
		} else {
			fmt.Printf("  %-12s %s\n", "keys", dim("off — histdx init --write --keys"))
		}
	} else if srcs["atuin"] > 0 {
		fmt.Printf("  %-12s %s\n", "hook", dim("off")+" · atuin is capturing")
	} else if sh.Name == "zsh" {
		fmt.Printf("  %-12s %s\n", "hook", warn("off")+" · run `histdx init`")
	} else {
		fmt.Printf("  %-12s %s\n", "hook", warn("off")+" · install Atuin (histdx init is zsh-only)")
	}
	if hookOn || spoolSize > 0 || hookN > 0 || hasOld {
		fmt.Printf("  %-12s %s (%s · rotates at %s)\n", "spool",
			shortPath(spoolPath), humanBytes(spoolSize), humanBytes(capture.Limit()))
		if hasOld {
			fi, _ := os.Stat(oldPath)
			fmt.Printf("  %-12s %s (%s, drained on next run)\n", "rotated",
				shortPath(oldPath), humanBytes(fi.Size()))
		}
	}
	if hookN > 0 {
		if hookOn {
			fmt.Printf("  %-12s %d commands · last %s\n", "recorded", hookN, ago(lastHook))
		} else {
			fmt.Printf("  %-12s %d historical (hook off) · last %s\n", "recorded", hookN, ago(lastHook))
		}
		withExit, withCWD, n := hookContext(ix)
		fmt.Printf("  %-12s exit %d%% · cwd %d%% of last %d\n", "context",
			100*withExit/max(1, n), 100*withCWD/max(1, n), n)
	} else if hookOn {
		fmt.Printf("  %-12s %s\n", "recorded", dim("0 yet — open a new shell and run a command"))
	}

	var issues []string
	if len(ix.Events) > 0 && ix.Span() < 90 {
		issues = append(issues, fmt.Sprintf(
			"only %d days of history. Your timeline starts %s.", ix.Span(), ix.First.Format("Jan 2")))
	}
	if z.fileSize > 0 && z.fileSize < 50000 {
		name := "SAVEHIST"
		if z.shell == "bash" {
			name = "HISTFILESIZE"
		}
		issues = append(issues, fmt.Sprintf("%s=%d will silently truncate older commands.", name, z.fileSize))
	}
	if !z.append && z.file != "" && z.shell != "fish" {
		advice := "add INC_APPEND_HISTORY"
		if z.shell == "bash" {
			advice = "add `shopt -s histappend`"
		}
		issues = append(issues, "history is only flushed on clean exit; "+advice+".")
	}
	if z.shell == "bash" && !z.timestamps {
		issues = append(issues, "bash history has no timestamps; add HISTTIMEFORMAT='%s' (existing lines cannot be placed on the timeline).")
	}
	if _, ok := srcs["atuin"]; !ok && hookN == 0 {
		if sh.Name == "zsh" {
			issues = append(issues, "no exit codes, cwd or durations — run `histdx init` (or install atuin).")
		} else {
			issues = append(issues, "no exit codes, cwd or durations — install Atuin (histdx init is zsh-only).")
		}
	}
	if n, ok := srcs["atuin"]; ok && n > 0 && hookOn {
		issues = append(issues, "capture hook and atuin are both recording — commands will duplicate; keep one (`histdx init --remove` drops the hook).")
	}
	if len(issues) > 0 {
		fmt.Printf("\n%s\n", bold("findings"))
		for _, s := range issues {
			fmt.Println("  " + warn("! ") + s)
		}
	}

	fmt.Printf("\n%s\n", bold("keep more history"))
	if hookOn {
		fmt.Println(dim("  capture is on: new commands are stored with cwd, exit code and duration."))
		fmt.Println(dim("  your shell's own file is still capped by SAVEHIST; histdx init raised it if needed."))
		return
	}
	switch z.shell {
	case "bash":
		var lines []string
		if z.histSize < 200000 || z.fileSize < 200000 {
			lines = append(lines, "HISTSIZE=200000", "HISTFILESIZE=200000")
		}
		if !z.append {
			lines = append(lines, "shopt -s histappend")
		}
		if !z.timestamps {
			lines = append(lines, "HISTTIMEFORMAT='%s'")
		}
		if len(lines) == 0 {
			fmt.Println(dim("  nothing to change — limits, append and timestamps are already set."))
			return
		}
		fmt.Print("  add to ~/.bashrc:\n\n")
		for _, l := range lines {
			fmt.Printf("    %s\n", l)
		}
		fmt.Println()
		if !z.timestamps {
			fmt.Println(dim("  HISTTIMEFORMAT only affects new commands; existing lines have no timestamps."))
		}
	case "fish":
		fmt.Println(dim("  fish keeps its own history file; use atuin for cwd, exit codes and durations."))
	default:
		var lines []string
		if z.histSize < 200000 || z.fileSize < 200000 {
			lines = append(lines, "HISTSIZE=200000", "SAVEHIST=200000")
		}
		var opts []string
		if !z.timestamps {
			opts = append(opts, "EXTENDED_HISTORY")
		}
		if !z.append {
			opts = append(opts, "INC_APPEND_HISTORY", "SHARE_HISTORY")
		}
		if len(opts) > 0 {
			lines = append(lines, "setopt "+strings.Join(opts, " "))
		}
		if len(lines) == 0 {
			fmt.Println(dim("  nothing to change — limits, append and timestamps are already set."))
			return
		}
		fmt.Print("  add to ~/.zshrc:\n\n")
		for _, l := range lines {
			fmt.Printf("    %s\n", l)
		}
		fmt.Println()
		fmt.Println(dim("  this only affects the future — commands already dropped cannot be recovered."))
	}
}

func runReview(db *store.DB, args []string) {
	week := false
	dayStr := ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--week", "-w":
			week = true
		case "--day", "--date":
			if i+1 < len(args) {
				dayStr = args[i+1]
				i++
			}
		}
	}
	refreshFlat(db)
	ingestCapture(db)
	ix, err := loadIndex(db)
	if err != nil {
		fatal("%v", err)
	}
	ref := time.Now()
	if dayStr != "" {
		t, err := time.ParseInLocation("2006-01-02", dayStr, time.Local)
		if err != nil {
			fatal("bad date %q — use YYYY-MM-DD", dayStr)
		}
		ref = t
	}
	var r *analyze.Review
	if week {
		r = ix.ReviewWeek(ref)
	} else {
		r = ix.ReviewDay(ref)
	}
	fmt.Print(r.Text())
	if r.Empty && len(ix.Sessions) > 0 {
		last := ix.Sessions[len(ix.Sessions)-1].Start
		fmt.Printf("\ntry: histdx review --day %s\n", last.Format("2006-01-02"))
	}
}

func runDedupe(db *store.DB, args []string) {
	dry := false
	for _, a := range args {
		switch a {
		case "--dry-run", "-n":
			dry = true
		default:
			fatal("unknown flag %q (use --dry-run)", a)
		}
	}
	if dry {
		flat, err := db.CountFlatDuplicates()
		if err != nil {
			fatal("%v", err)
		}
		hook, err := db.CountHookDuplicates()
		if err != nil {
			fatal("%v", err)
		}
		fmt.Printf("would remove %d duplicate events (%d flat, %d hook)\n", flat+hook, flat, hook)
		return
	}
	flat, err := db.DeleteFlatDuplicates()
	if err != nil {
		fatal("%v", err)
	}
	hook, err := db.DeleteHookDuplicates()
	if err != nil {
		fatal("%v", err)
	}
	fmt.Printf("removed %d duplicate events (%d flat, %d hook)\n", flat+hook, flat, hook)
	if flat+hook > 0 {
		fmt.Println(dim("the atuin copies were kept"))
	}
}

func runCapture(db *store.DB, args []string) {
	if len(args) == 0 || args[0] != "compact" {
		fatal("usage: histdx capture compact")
	}
	n, err := capture.Compact(db)
	if err != nil {
		fatal("%v", err)
	}
	var size int64
	if fi, err := os.Stat(capture.Path()); err == nil {
		size = fi.Size()
	}
	fmt.Printf("compacted · %d events ingested · active spool %s · rotates at %s\n",
		n, humanBytes(size), humanBytes(capture.Limit()))
}

func runLabel(db *store.DB, args []string) {
	if len(args) == 0 || args[0] == "list" {
		ls, err := db.Labels()
		if err != nil {
			fatal("%v", err)
		}
		if len(ls) == 0 {
			fmt.Println("no labels yet — press l in the catalog, or:")
			fmt.Println(`  histdx label add "deploy prod" "docker compose up" "docker compose -f prod.yml up -d"`)
			return
		}
		for _, l := range ls {
			fmt.Printf("  %-22s %-28s %s\n", bold(l.Name), l.Signature, dim(l.Template))
		}
		return
	}

	force := false
	pos := make([]string, 0, len(args))
	for _, a := range args {
		if a == "--force" || a == "-f" {
			force = true
			continue
		}
		pos = append(pos, a)
	}
	args = pos

	switch args[0] {
	case "add", "set":
		if len(args) < 4 {
			fatal(`usage: histdx label add "deploy prod" "docker compose up" "docker compose up -d" [--force]`)
		}
		name, sig, tpl := args[1], args[2], args[3]
		existing, err := db.Labels()
		if err != nil {
			fatal("%v", err)
		}
		for _, l := range existing {
			if l.Signature == sig && l.Name != name && !force {
				fatal("signature %q is already labeled %q — use --force to replace it", sig, l.Name)
			}
			if l.Name == name && l.Signature != sig {
				fatal("label %q already exists for signature %q", name, l.Signature)
			}
		}
		if err := db.SaveLabel(store.Label{Name: name, Signature: sig, Template: tpl}); err != nil {
			fatal("%v", err)
		}
		fmt.Printf("saved %s → %s\n", bold(name), sig)
	case "rm", "remove", "delete":
		if len(args) < 2 {
			fatal("usage: histdx label rm <signature>")
		}
		if err := db.DeleteLabel(args[1]); err != nil {
			fatal("%v", err)
		}
		fmt.Printf("removed label for %s\n", args[1])
	default:
		fatal("unknown label command %q (use list, add or rm)", args[0])
	}
}

func runStats(db *store.DB) {
	refreshFlat(db)
	ingestCapture(db)
	ix, err := loadIndex(db)
	if err != nil {
		fatal("%v", err)
	}
	if len(ix.Events) == 0 {
		fmt.Println("no history imported yet — run `histdx import`")
		return
	}
	fmt.Printf("%s\n", bold(fmt.Sprintf("%s commands · %d active days · %s → %s",
		comma(len(ix.Events)), ix.ActiveDays(), ix.First.Format("Jan 2"), ix.Last.Format("Jan 2"))))
	fmt.Printf("%s\n", dim(fmt.Sprintf("%.0f commands per active day · %d failed · %d scrubbed",
		float64(len(ix.Events))/float64(max(1, ix.ActiveDays())), ix.Fails, ix.Redacted)))
	if top := ix.TopIn(); top != nil {
		fmt.Printf("%s\n", dim(fmt.Sprintf("busiest day: %s with %d commands",
			top.Date.Format("Mon Jan 2"), top.Count)))
	}

	fmt.Printf("\n%s\n", bold("top tools"))
	maxN := 1
	for _, t := range ix.Tools {
		if t.N > maxN {
			maxN = t.N
		}
	}
	for _, t := range ix.Tools {
		fmt.Printf("  %-14s %5d  %s\n", t.Name, t.N, strings.Repeat("█", 24*t.N/maxN))
	}

	fmt.Printf("\n%s\n", bold("when you work"))
	maxH := 1
	for _, n := range ix.Hours {
		if n > maxH {
			maxH = n
		}
	}
	for h, n := range ix.Hours {
		if n == 0 && h < 6 {
			continue
		}
		bar := ""
		if n > 0 {
			bar = strings.Repeat("█", max(1, 30*n/maxH))
		}
		fmt.Printf("  %02d  %-30s %d\n", h, bar, n)
	}
}

// runSnapshot renders one frame to stdout at a fixed size. Useful for README
// art and for checking layout without a live terminal.
func runSnapshot(db *store.DB, args []string) {
	refreshFlat(db)
	ingestCapture(db)
	w, h := 120, 34
	q := ""
	demo := false
	open := ""
	dayStr := ""
	catalog := false
	family := ""
	labelSig := ""
	runSig := ""
	labelFrom := ""
	review := false
	week := false
	slotTemplate := ""
	slotSig := ""
	stream := false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--demo":
			demo = true
		case "--catalog":
			catalog = true
		case "--stream":
			stream = true
		case "--slots":
			if i+1 < len(args) {
				slotTemplate = args[i+1]
				i++
			}
		case "--slot-sig":
			if i+1 < len(args) {
				slotSig = args[i+1]
				i++
			}
		case "--review":
			review = true
		case "--week":
			week = true
		case "--label-from":
			if i+1 < len(args) {
				labelFrom = args[i+1]
				i++
			}
		case "--label":
			if i+1 < len(args) {
				labelSig = args[i+1]
				i++
			}
		case "--run":
			if i+1 < len(args) {
				runSig = args[i+1]
				i++
			}
		case "--family":
			if i+1 < len(args) {
				family = args[i+1]
				i++
			}
		case "--open":
			if i+1 < len(args) {
				open = args[i+1]
				i++
			}
		case "--day":
			if i+1 < len(args) {
				dayStr = args[i+1]
				i++
			}
		case "--w", "--width":
			if i+1 < len(args) {
				w, _ = strconv.Atoi(args[i+1])
				i++
			}
		case "--h", "--height":
			if i+1 < len(args) {
				h, _ = strconv.Atoi(args[i+1])
				i++
			}
		case "--q", "--query":
			if i+1 < len(args) {
				q = args[i+1]
				i++
			}
		}
	}
	ix, err := loadIndex(db)
	if err != nil {
		fatal("%v", err)
	}
	if demo {
		ix = analyze.Build(generateYear())
	}
	opts := tui.Options{Index: ix, Doctor: doctorNotes(db, ix), NoAnim: true, Theme: themeMode}
	if demo {
		opts.Title = "histdx demo"
		opts.Labels = demoLabels()
	} else {
		opts.Labels = loadLabels(db)
		opts.Store = labelStore{db: db}
	}
	m := tui.New(opts)
	if catalog {
		m.ShowCatalog()
	}
	if family != "" {
		m.ShowFamily(family)
	}
	if labelSig != "" {
		m.ShowLabelForm(labelSig)
	}
	if runSig != "" {
		m.ShowRunConfirm(runSig)
	}
	if labelFrom != "" {
		m.ShowLabelFromQuery(labelFrom)
	}
	if review {
		m.ShowReview(week)
	}
	if slotTemplate != "" {
		m.ShowSlots(slotTemplate, slotSig)
	}
	if stream {
		m.ShowStream()
	}
	if open != "" {
		if hits := ix.Search(open, 1); len(hits) > 0 {
			m.ShowDetail(hits[0].Ev)
		}
	}
	if dayStr != "" {
		if t, err := time.ParseInLocation("2006-01-02", dayStr, time.Local); err == nil {
			m.ShowDay(ix.Day(t))
		}
	}
	fmt.Println(m.Snapshot(w, h, q))
}

// ---------------------------------------------------------------- helpers

func loadIndex(db *store.DB) (*analyze.Index, error) {
	load := db.LoadUser
	if showAgents() {
		load = db.Load
	}
	evs, err := load()
	if err != nil {
		return nil, err
	}
	return analyze.Build(evs), nil
}

// showAgents reports whether commands run by AI coding agents should appear.
// They are stored (so they can be exported and inspected on demand) but hidden
// from the timeline, search and picker by default.
func showAgents() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("HISTDX_SHOW_AGENTS"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// doctorNotes is the short version shown inside the TUI.
func doctorNotes(db *store.DB, ix *analyze.Index) []string {
	var out []string
	z := shellConfig()
	if len(ix.Events) > 0 {
		out = append(out, fmt.Sprintf("%d commands across %d days, starting %s",
			len(ix.Events), ix.ActiveDays(), ix.First.Format("Jan 2, 2006")))
	}
	if n, _ := db.AgentCount(); n > 0 && !showAgents() {
		out = append(out, fmt.Sprintf("%d agent commands hidden — launch with --agents to show", n))
	}
	if z.fileSize > 0 && z.fileSize < 50000 {
		name := "SAVEHIST"
		if z.shell == "bash" {
			name = "HISTFILESIZE"
		}
		out = append(out, fmt.Sprintf("%s=%d caps your history — see `histdx doctor`", name, z.fileSize))
	}
	if !z.append && z.file != "" && z.shell != "fish" {
		advice := "add INC_APPEND_HISTORY"
		if z.shell == "bash" {
			advice = "add `shopt -s histappend`"
		}
		out = append(out, "history only flushes on clean exit — "+advice)
	}
	if z.shell == "bash" && !z.timestamps {
		out = append(out, "bash needs HISTTIMEFORMAT='%s' for timestamps")
	}
	sh := shellhook.Detect()
	srcs, _ := db.Sources()
	if sh.Supported && !shellhook.Installed(sh.RC) && shellhook.LegacyInstalled(sh.RC) {
		out = append(out, "old hist hook in "+shortPath(sh.RC)+" — run `histdx init --write` to replace it")
	}
	if sh.Supported && shellhook.Installed(sh.RC) {
		if n, _ := db.SourceCount("hook"); n > 0 {
			out = append(out, fmt.Sprintf("capture on — %d commands with exit codes and cwd", n))
		} else {
			out = append(out, "capture installed — open a new shell to start recording")
		}
	} else if _, ok := srcs["atuin"]; !ok {
		if sh.Name == "zsh" {
			out = append(out, "capture off — run `histdx init` for exit codes and cwd")
		} else {
			out = append(out, "capture off — install Atuin for cwd, exit codes and duration")
		}
	}
	if ix.Redacted > 0 {
		out = append(out, fmt.Sprintf("%d commands had secrets scrubbed at capture", ix.Redacted))
	}
	if len(ix.Events) > 0 {
		if v, _ := db.Meta(store.ScrubVersionKey); v != strconv.Itoa(secrets.Version) {
			out = append(out, "secrets scan pending — run `histdx secrets`")
		}
	}
	if n, _ := db.ApproxCount(); n > 0 {
		out = append(out, fmt.Sprintf("%d commands have estimated timestamps — add HISTTIMEFORMAT='%%s' for exact times", n))
	}
	return out
}

type shellConf struct {
	shell      string
	file       string
	histSize   int  // in-memory entries
	fileSize   int  // SAVEHIST (zsh) or HISTFILESIZE (bash)
	append     bool // INC_APPEND_HISTORY / histappend
	timestamps bool // EXTENDED_HISTORY / HISTTIMEFORMAT
}

var (
	reHistSize   = regexp.MustCompile(`(?m)^\s*(?:export\s+)?HISTSIZE=(\d+)`)
	reSaveHist   = regexp.MustCompile(`(?m)^\s*(?:export\s+)?SAVEHIST=(\d+)`)
	reHistFile   = regexp.MustCompile(`(?m)^\s*(?:export\s+)?HISTFILESIZE=(\d+)`)
	reIncAppend  = regexp.MustCompile(`(?m)INC_APPEND_HISTORY|SHARE_HISTORY`)
	reHistAppend = regexp.MustCompile(`(?m)shopt\s+-s\s+histappend|HISTAPPEND`)
	reExtended   = regexp.MustCompile(`(?m)EXTENDED_HISTORY`)
	reHistTime   = regexp.MustCompile(`(?m)HISTTIMEFORMAT`)
)

func shellConfig() shellConf {
	sh := shellhook.Detect()
	z := shellConf{shell: sh.Name}
	home, _ := os.UserHomeDir()

	var paths []string
	switch sh.Name {
	case "bash":
		z.histSize, z.fileSize = 500, 500
		paths = []string{sh.RC, filepath.Join(home, ".bash_profile"), filepath.Join(home, ".profile")}
	case "fish":
		z.file = sh.RC
		z.timestamps = true
		return z
	default: // zsh, or unknown (treat as zsh)
		z.histSize, z.fileSize = 500, 10000
		paths = []string{sh.RC, filepath.Join(home, ".zshrc"), filepath.Join(home, ".zshenv")}
	}

	seen := map[string]bool{}
	if sh.RC != "" {
		if _, err := os.Stat(sh.RC); err == nil {
			z.file = sh.RC
		}
	}
	for _, p := range paths {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if z.file == "" {
			z.file = p
		}
		s := string(b)
		if m := reHistSize.FindStringSubmatch(s); m != nil {
			z.histSize, _ = strconv.Atoi(m[1])
		}
		if sh.Name == "bash" {
			if m := reHistFile.FindStringSubmatch(s); m != nil {
				z.fileSize, _ = strconv.Atoi(m[1])
			}
			z.append = z.append || reHistAppend.MatchString(s)
			z.timestamps = z.timestamps || reHistTime.MatchString(s)
		} else {
			if m := reSaveHist.FindStringSubmatch(s); m != nil {
				z.fileSize, _ = strconv.Atoi(m[1])
			}
			z.append = z.append || reIncAppend.MatchString(s)
			z.timestamps = z.timestamps || reExtended.MatchString(s)
		}
	}
	return z
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

// hookContext reports how many of the most recent hook events carry the
// context that makes search useful.
func hookContext(ix *analyze.Index) (withExit, withCWD, n int) {
	for i := len(ix.Events) - 1; i >= 0 && n < 200; i-- {
		e := ix.Events[i]
		if e.Source != "hook" {
			continue
		}
		n++
		if e.Exit >= 0 {
			withExit++
		}
		if e.CWD != "" {
			withCWD++
		}
	}
	return
}

func shortPath(p string) string {
	home, err := os.UserHomeDir()
	if err == nil && strings.HasPrefix(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGT"[exp])
}

func comma(n int) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var out []byte
	pre := len(s) % 3
	if pre > 0 {
		out = append(out, s[:pre]...)
		out = append(out, ',')
	}
	for i := pre; i < len(s); i += 3 {
		out = append(out, s[i:i+3]...)
		if i+3 < len(s) {
			out = append(out, ',')
		}
	}
	return string(out)
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "histdx: "+format+"\n", args...)
	os.Exit(1)
}

func dim(s string) string {
	if noANSI() {
		return s
	}
	return "\x1b[2m" + s + "\x1b[0m"
}
func bold(s string) string {
	if noANSI() {
		return s
	}
	return "\x1b[1m" + s + "\x1b[0m"
}
func good(s string) string {
	if noANSI() {
		return s
	}
	return "\x1b[32m" + s + "\x1b[0m"
}
func warn(s string) string {
	if noANSI() {
		return s
	}
	return "\x1b[33m" + s + "\x1b[0m"
}

func noANSI() bool {
	return os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" || os.Getenv("CLICOLOR") == "0"
}
