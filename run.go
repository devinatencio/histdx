package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	xterm "github.com/charmbracelet/x/term"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/runs"
	"github.com/devinatencio/histdx/internal/store"
	"github.com/devinatencio/histdx/internal/tui"
)

const runUsage = `usage: histdx run <label> [--print] [--yes] [--set name=value] [--cwd dir]
       histdx run --list

  --print       print the assembled command, run nothing
  --yes, -y     skip the confirmation prompt
  --set k=v     fill a template slot (repeatable)
  --cwd dir     run in dir instead of the label's usual directory
  --list, -l    list labels
`

// runRun implements `histdx run <label>`: resolve a label, fill its slots, then
// execute it. Interactive by default; --print and --yes make it scriptable.
func runRun(db *store.DB, args []string) {
	sets := map[string]string{}
	printOnly, assumeYes, list := false, false, false
	cwd := ""
	name := ""

	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help":
			fmt.Print(runUsage)
			return
		case a == "--print":
			printOnly = true
		case a == "--yes" || a == "-y":
			assumeYes = true
		case a == "--list" || a == "-l":
			list = true
		case a == "--cwd":
			if i+1 >= len(args) {
				fatal("--cwd needs a directory")
			}
			cwd = args[i+1]
			i++
		case strings.HasPrefix(a, "--cwd="):
			cwd = strings.TrimPrefix(a, "--cwd=")
		case a == "--set":
			if i+1 >= len(args) {
				fatal("--set needs name=value")
			}
			if err := parseSet(sets, args[i+1]); err != nil {
				fatal("%v", err)
			}
			i++
		case strings.HasPrefix(a, "--set="):
			if err := parseSet(sets, strings.TrimPrefix(a, "--set=")); err != nil {
				fatal("%v", err)
			}
		case strings.HasPrefix(a, "-"):
			fatal("unknown flag %q", a)
		default:
			if name != "" {
				fatal("unexpected argument %q", a)
			}
			name = a
		}
	}

	labels := loadLabels(db)
	if list || name == "" {
		printRunList(labels)
		return
	}

	label := findLabel(labels, name)
	if label == nil {
		printRunList(labels)
		fatal("\nno label named %q", name)
	}

	tpl, err := analyze.CompileTemplate(label.Template)
	if err != nil {
		fatal("template %q: %v", label.Template, err)
	}

	valid := map[string]bool{}
	for _, s := range tpl.Slots {
		valid[s] = true
	}
	for k := range sets {
		if !valid[k] {
			if len(tpl.Slots) == 0 {
				fatal("%q has no slots; --set %s=... does not apply", label.Name, k)
			}
			fatal("no slot %q in this template (slots: %s)", k, strings.Join(tpl.Slots, ", "))
		}
	}

	var cands map[string][]analyze.Candidate
	var dir = cwd
	if len(tpl.Slots) > 0 || dir == "" {
		ix, err := loadIndex(db)
		if err != nil {
			fatal("%v", err)
		}
		cl := ix.ClusterBySig[label.Signature]
		if cl != nil {
			cands = tpl.Infer(cl.Variants)
			if dir == "" {
				dir = cl.TopCWD
			}
		}
	}

	reader := bufio.NewReader(os.Stdin)
	for _, slot := range tpl.Slots {
		if strings.TrimSpace(sets[slot]) != "" {
			continue
		}
		if !isTTY() {
			fatal("slot %q has no value and stdin is not a terminal; use --set %s=...", slot, slot)
		}
		v, err := pickSlot(reader, slot, cands[slot])
		if err != nil {
			fatal("%v", err)
		}
		sets[slot] = v
	}

	command := tpl.Fill(sets)
	if printOnly {
		fmt.Println(command)
		return
	}

	if dir != "" {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			dir = ""
		}
	}

	if !assumeYes {
		if !isTTY() {
			fatal("refusing to run without confirmation; pass --yes")
		}
		where := ""
		if dir != "" {
			where = " in " + shortPath(dir)
		}
		fmt.Fprintf(os.Stderr, "histdx run · %s%s\n  %s\n\n", label.Name, where, command)
		if !confirm(reader) {
			fmt.Fprintln(os.Stderr, "cancelled")
			return
		}
	}

	fmt.Fprintf(os.Stderr, "histdx run: %s\n", command)
	if dir != "" {
		fmt.Fprintf(os.Stderr, "     in: %s\n", shortPath(dir))
	}
	start := time.Now()
	code, runErr := runShell(command, dir)
	if runErr == nil {
		if err := runs.Record(db, command, dir, start, code); err != nil {
			fmt.Fprintf(os.Stderr, "histdx: could not record run: %v\n", err)
		}
	}
	if runErr != nil {
		fatal("%v", runErr)
	}
	if code != 0 {
		os.Exit(code)
	}
}

func parseSet(sets map[string]string, arg string) error {
	i := strings.IndexByte(arg, '=')
	if i <= 0 {
		return fmt.Errorf("--set expects name=value, got %q", arg)
	}
	sets[arg[:i]] = arg[i+1:]
	return nil
}

func findLabel(labels []tui.Label, name string) *tui.Label {
	for i := range labels {
		if labels[i].Name == name {
			return &labels[i]
		}
	}
	for i := range labels {
		if strings.EqualFold(labels[i].Name, name) {
			return &labels[i]
		}
	}
	return nil
}

func printRunList(labels []tui.Label) {
	if len(labels) == 0 {
		fmt.Println("no labels yet — press l in the catalog, or:")
		fmt.Println(`  histdx label add "deploy prod" "docker compose up" "docker compose -f prod.yml up -d"`)
		return
	}
	fmt.Println("labels")
	width := 0
	for _, l := range labels {
		if len(l.Name) > width {
			width = len(l.Name)
		}
	}
	if width > 24 {
		width = 24
	}
	for _, l := range labels {
		fmt.Printf("  %-*s  %s\n", width, clipText(l.Name, width), dim(l.Template))
	}
	fmt.Println()
	fmt.Println(dim("run one with: histdx run <label>"))
}

func clipText(s string, w int) string {
	r := []rune(s)
	if len(r) <= w {
		return s
	}
	if w < 2 {
		return string(r[:w])
	}
	return strings.TrimRight(string(r[:w-1]), " ") + "…"
}

func isTTY() bool {
	return xterm.IsTerminal(os.Stdin.Fd())
}

func pickSlot(reader *bufio.Reader, name string, cands []analyze.Candidate) (string, error) {
	if len(cands) == 0 {
		fmt.Fprintf(os.Stderr, "%s: ", name)
		return readValue(reader, name, "")
	}
	fmt.Fprintln(os.Stderr, name)
	for i, c := range cands {
		fmt.Fprintf(os.Stderr, "  %d) %s (×%d)\n", i+1, c.Value, c.N)
	}
	fmt.Fprintf(os.Stderr, "value [1]: ")
	line, err := readLine(reader)
	if err != nil {
		return "", err
	}
	if line == "" {
		return cands[0].Value, nil
	}
	if n, err := strconv.Atoi(line); err == nil && n >= 1 && n <= len(cands) {
		return cands[n-1].Value, nil
	}
	return line, nil
}

func readValue(reader *bufio.Reader, name, def string) (string, error) {
	line, err := readLine(reader)
	if err != nil {
		return "", err
	}
	if line == "" {
		line = def
	}
	if line == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	return line, nil
}

func confirm(reader *bufio.Reader) bool {
	fmt.Fprint(os.Stderr, "run it? [y/N] ")
	line, err := readLine(reader)
	if err != nil {
		return false
	}
	switch strings.ToLower(line) {
	case "y", "yes":
		return true
	}
	return false
}

func readLine(reader *bufio.Reader) (string, error) {
	line, err := reader.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func runShell(command, dir string) (int, error) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	c := exec.Command(shell, "-lc", command)
	c.Dir = dir
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	err := c.Run()
	if err == nil {
		return 0, nil
	}
	if ee, ok := err.(*exec.ExitError); ok {
		return ee.ExitCode(), nil
	}
	return -1, err
}
