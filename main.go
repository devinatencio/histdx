// hist — a time machine for your shell history.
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

	"hist/internal/analyze"
	"hist/internal/sources"
	"hist/internal/store"
	"hist/internal/tui"
)

const version = "0.2.0"

func main() {
	args, noAnim := parseFlags(os.Args[1:])
	dbPath := filepath.Join(store.DataDir(), "hist.db")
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
		runImport(db)
	case "doctor":
		runDoctor(db)
	case "label", "labels":
		runLabel(db, args[1:])
	case "demo":
		runDemo(noAnim)
	case "stats":
		runStats(db)
	case "snapshot":
		runSnapshot(db, args[1:])
	case "version":
		fmt.Println("hist", version)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", cmd)
		usage()
		os.Exit(2)
	}
}

func parseFlags(args []string) ([]string, bool) {
	noAnim := false
	var rest []string
	for _, a := range args {
		switch a {
		case "--no-anim":
			noAnim = true
		case "--version":
			fmt.Println("hist", version)
			os.Exit(0)
		case "-h", "--help":
			rest = append(rest, "help")
		default:
			rest = append(rest, a)
		}
	}
	return rest, noAnim
}

func usage() {
	fmt.Print(`hist — a time machine for your shell history

usage:
  hist              open the timeline
  hist import       import history from zsh, bash, fish, atuin or mcfly
  hist doctor       check how much history you are actually keeping
  hist stats        print a plain-text summary
  hist label list   list named command families
  hist label add "deploy prod" "docker compose up" "docker compose -f prod.yml up -d"
  hist label rm "docker compose up"
  hist version

flags:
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
		if err := importAndReport(db); err != nil {
			fatal("import failed: %v", err)
		}
	}
	ix, err := loadIndex(db)
	if err != nil {
		fatal("load: %v", err)
	}
	if len(ix.Events) == 0 {
		fmt.Println("No history found.")
		fmt.Println()
		fmt.Println("hist looked for ~/.zsh_history, ~/.bash_history, fish history, atuin and mcfly.")
		fmt.Println("If your shell keeps history somewhere else, set HISTFILE and try again.")
		return
	}
	notes := doctorNotes(db, ix)
	m := tui.New(tui.Options{
		Index:  ix,
		Labels: loadLabels(db),
		Store:  labelStore{db: db},
		Doctor: notes,
		NoAnim: noAnim,
	})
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

func importAndReport(db *store.DB) error {
	before, _ := db.Count()
	results, err := sources.ImportAll(db)
	after, _ := db.Count()
	printImport(results, after-before, before == 0)
	return err
}

func printImport(results []sources.Result, added int, firstRun bool) {
	fmt.Printf("%s\n", bold("sources"))
	found := false
	for _, r := range results {
		if r.Err != nil {
			fmt.Printf("  %-7s %s  %s\n", r.Name, dim(shortPath(r.Path)), dim("skipped: "+r.Err.Error()))
			continue
		}
		if r.Kept == 0 && r.Read == 0 {
			continue
		}
		found = true
		fmt.Printf("  %-7s %-52s %6d parsed  %6d kept\n", r.Name, dim(shortPath(r.Path)), r.Read, r.Kept)
	}
	if !found && added == 0 {
		fmt.Println("  no readable history files found")
	}
	if added > 0 {
		fmt.Printf("\n%s\n", bold(fmt.Sprintf("imported %d new commands", added)))
	} else if !firstRun {
		fmt.Printf("\n%s\n", dim("nothing new"))
	}
}

func runImport(db *store.DB) {
	if err := importAndReport(db); err != nil {
		fatal("%v", err)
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

func runDoctor(db *store.DB) {
	ix, err := loadIndex(db)
	if err != nil {
		fatal("%v", err)
	}
	fmt.Printf("%s %s\n\n", bold("hist doctor"), dim("v"+version))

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
	for _, s := range []string{"zsh", "bash", "fish", "atuin", "mcfly"} {
		if n, ok := srcs[s]; ok {
			fmt.Printf("  %-12s %s\n", "source", fmt.Sprintf("%s (%d)", s, n))
		}
	}
	if ix.Redacted > 0 {
		fmt.Printf("  %-12s %d commands (tokens, passwords, keys)\n", "scrubbed", ix.Redacted)
	}

	z := shellConfig()
	fmt.Printf("\n%s\n", bold("shell"))
	if z.file == "" {
		fmt.Printf("  %s\n", dim("no ~/.zshrc found"))
	} else {
		fmt.Printf("  %-12s %s\n", "config", shortPath(z.file))
		fmt.Printf("  %-12s HISTSIZE=%d  SAVEHIST=%d\n", "limits", z.histSize, z.saveHist)
		if z.saveHist <= 0 {
			fmt.Println("  " + warn("this shell keeps NO history file"))
		} else {
			perDay := 0
			if ix.ActiveDays() > 0 {
				perDay = len(ix.Events) / ix.ActiveDays()
			}
			if perDay > 0 {
				fmt.Printf("  %-12s %d entries (~%d days at your pace)\n", "capacity", z.saveHist, z.saveHist/perDay)
			} else {
				fmt.Printf("  %-12s %d entries\n", "capacity", z.saveHist)
			}
		}
		if z.incAppend {
			fmt.Printf("  %-12s %s\n", "append", good("on — history is written as you go"))
		} else {
			fmt.Printf("  %-12s %s\n", "append", warn("off — commands are lost if the shell dies"))
		}
	}

	var issues []string
	if len(ix.Events) > 0 && ix.Span() < 90 {
		issues = append(issues, fmt.Sprintf(
			"only %d days of history. Your timeline starts %s.", ix.Span(), ix.First.Format("Jan 2")))
	}
	if z.saveHist > 0 && z.saveHist < 50000 {
		issues = append(issues, fmt.Sprintf("SAVEHIST=%d will silently truncate older commands.", z.saveHist))
	}
	if !z.incAppend && z.file != "" {
		issues = append(issues, "history is only flushed on clean exit; add INC_APPEND_HISTORY.")
	}
	if _, ok := srcs["atuin"]; !ok {
		issues = append(issues, "no exit codes, working directory or durations captured (install atuin to fill this in).")
	}
	if len(issues) > 0 {
		fmt.Printf("\n%s\n", bold("findings"))
		for _, s := range issues {
			fmt.Println("  " + warn("! ") + s)
		}
	}

	fmt.Printf("\n%s\n", bold("keep more history"))
	fmt.Print(`  add to ~/.zshrc:

    HISTSIZE=200000
    SAVEHIST=200000
    setopt EXTENDED_HISTORY INC_APPEND_HISTORY SHARE_HISTORY

`)
	fmt.Println(dim("  this only affects the future — commands already dropped cannot be recovered."))
}

func runLabel(db *store.DB, args []string) {
	if len(args) == 0 || args[0] == "list" {
		ls, err := db.Labels()
		if err != nil {
			fatal("%v", err)
		}
		if len(ls) == 0 {
			fmt.Println("no labels yet — press l in the catalog, or:")
			fmt.Println(`  hist label add "deploy prod" "docker compose up" "docker compose -f prod.yml up -d"`)
			return
		}
		for _, l := range ls {
			fmt.Printf("  %-22s %-28s %s\n", bold(l.Name), l.Signature, dim(l.Template))
		}
		return
	}
	switch args[0] {
	case "add", "set":
		if len(args) < 4 {
			fatal(`usage: hist label add "deploy prod" "docker compose up" "docker compose up -d"`)
		}
		if err := db.SaveLabel(store.Label{Name: args[1], Signature: args[2], Template: args[3]}); err != nil {
			fatal("%v", err)
		}
		fmt.Printf("saved %s → %s\n", bold(args[1]), args[2])
	case "rm", "remove", "delete":
		if len(args) < 2 {
			fatal("usage: hist label rm <signature>")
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
	ix, err := loadIndex(db)
	if err != nil {
		fatal("%v", err)
	}
	if len(ix.Events) == 0 {
		fmt.Println("no history imported yet — run `hist import`")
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
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--demo":
			demo = true
		case "--catalog":
			catalog = true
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
	opts := tui.Options{Index: ix, Doctor: doctorNotes(db, ix), NoAnim: true}
	if demo {
		opts.Title = "hist demo"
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
	evs, err := db.Load()
	if err != nil {
		return nil, err
	}
	return analyze.Build(evs), nil
}

// doctorNotes is the short version shown inside the TUI.
func doctorNotes(db *store.DB, ix *analyze.Index) []string {
	var out []string
	z := shellConfig()
	if len(ix.Events) > 0 {
		out = append(out, fmt.Sprintf("%d commands across %d days, starting %s",
			len(ix.Events), ix.ActiveDays(), ix.First.Format("Jan 2, 2006")))
	}
	if z.saveHist > 0 && z.saveHist < 50000 {
		out = append(out, fmt.Sprintf("SAVEHIST=%d caps your history — see `hist doctor`", z.saveHist))
	}
	if !z.incAppend {
		out = append(out, "history only flushes on clean exit — add INC_APPEND_HISTORY")
	}
	srcs, _ := db.Sources()
	if _, ok := srcs["atuin"]; !ok {
		out = append(out, "no cwd or exit codes yet — atuin imports fix that")
	}
	if ix.Redacted > 0 {
		out = append(out, fmt.Sprintf("%d commands had secrets scrubbed at capture", ix.Redacted))
	}
	return out
}

type zshConf struct {
	file      string
	histSize  int
	saveHist  int
	incAppend bool
}

var (
	reHistSize  = regexp.MustCompile(`(?m)^\s*(?:export\s+)?HISTSIZE=(\d+)`)
	reSaveHist  = regexp.MustCompile(`(?m)^\s*(?:export\s+)?SAVEHIST=(\d+)`)
	reIncAppend = regexp.MustCompile(`(?m)INC_APPEND_HISTORY|SHARE_HISTORY`)
)

func shellConfig() zshConf {
	var z zshConf
	z.histSize, z.saveHist = 500, 10000 // zsh defaults
	home, _ := os.UserHomeDir()
	for _, name := range []string{".zshrc", ".zshenv"} {
		p := filepath.Join(home, name)
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		z.file = p
		s := string(b)
		if m := reHistSize.FindStringSubmatch(s); m != nil {
			z.histSize, _ = strconv.Atoi(m[1])
		}
		if m := reSaveHist.FindStringSubmatch(s); m != nil {
			z.saveHist, _ = strconv.Atoi(m[1])
		}
		z.incAppend = reIncAppend.MatchString(s)
	}
	return z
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
	fmt.Fprintf(os.Stderr, "hist: "+format+"\n", args...)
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
