package main

import (
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/devinatencio/histdx/internal/store"
	"github.com/devinatencio/histdx/internal/tui"
)

// runPick is the shell-facing selector: the UI renders on stderr and the chosen
// command is the only thing printed to stdout, so a widget can capture it.
func runPick(db *store.DB, args []string) {
	query := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--query" || args[i] == "-q":
			if i+1 >= len(args) {
				fatal("--query needs text")
			}
			query = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--query="):
			query = strings.TrimPrefix(args[i], "--query=")
		case args[i] == "-h" || args[i] == "--help":
			fmt.Println("usage: histdx pick [--query TEXT]")
			return
		default:
			fatal("unknown flag %q", args[i])
		}
	}

	refreshFlat(db)
	ingestCapture(db)
	ix, err := loadIndex(db)
	if err != nil {
		fatal("%v", err)
	}
	if len(ix.Events) == 0 {
		fmt.Fprintln(os.Stderr, "histdx: no history yet — run `histdx init` or install atuin")
		os.Exit(1)
	}

	// A shell widget captures stdout, and zsh's command substitution can leave
	// stdin non-tty. Use the controlling terminal for input and UI output; the
	// selected command is the only thing written to stdout.
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		fatal("histdx pick needs a terminal")
	}
	defer tty.Close()

	m := tui.NewPickTheme(ix, query, themeMode)
	p := tea.NewProgram(m, tea.WithOutput(tty), tea.WithInput(tty))
	if _, err := p.Run(); err != nil {
		fatal("%v", err)
	}
	cmd, ok := m.Result()
	if !ok {
		os.Exit(1) // cancelled: the widget leaves the buffer untouched
	}
	fmt.Println(cmd)
}
