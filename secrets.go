package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/devinatencio/histdx/internal/secrets"
	"github.com/devinatencio/histdx/internal/store"
)

func runSecrets(db *store.DB, args []string) {
	var opts secrets.Options
	apply := false
	details := false
	jsonOut := false
	for _, a := range args {
		switch a {
		case "--apply":
			apply = true
		case "--sources":
			opts.IncludeSources = true
		case "--details", "-v":
			details = true
		case "--peek":
			opts.Peek = true
		case "--json":
			jsonOut = true
		case "-h", "--help":
			printSecretsUsage()
			return
		default:
			fatal("unknown flag %q\n\n%s", a, secretsUsageText())
		}
	}

	var rep secrets.Report
	var err error
	if apply {
		rep, err = secrets.Apply(db, opts)
	} else {
		rep, err = secrets.Scan(db, opts)
		if err == nil && rep.Stored.Changed == 0 {
			secrets.MarkScanned(db)
		}
	}
	if err != nil {
		fatal("%v", err)
	}

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(rep); err != nil {
			fatal("%v", err)
		}
		return
	}
	printSecretsReport(rep, details)
}

func printSecretsUsage() { fmt.Print(secretsUsageText()) }

func secretsUsageText() string {
	return `usage: histdx secrets [--details] [--peek] [--sources] [--json]
       histdx secrets --apply [--sources]

Scans stored commands, labels, guides and the raw capture spool for values the
current redaction rules would mask.

  --details   print the full masked command, length and fingerprint
  --peek      with --details, show the first/last few characters of long values
  --sources   also scan ~/.zsh_history, bash/fish/McFly history and Atuin
              read-only; histdx does not modify those files
  --json      machine-readable report
  --apply     scrub histdx's database and purge the raw spool; backs up first
`
}

func printSecretsReport(rep secrets.Report, details bool) {
	fmt.Printf("%s\n\n", bold("histdx secrets"))
	fmt.Printf("  %-10s %s\n", "stored", sectionSummary(rep.Stored, "values"))
	fmt.Printf("  %-10s %s\n", "spool", sectionSummary(rep.Spool, "raw lines"))
	for _, s := range rep.Sources {
		if s.Err != "" {
			fmt.Printf("  %-10s %s  %s\n", s.Name, shortPath(s.Path), dim("skipped: "+s.Err))
			continue
		}
		fmt.Printf("  %-10s %s\n", s.Name, sourceSummary(s))
	}

	if len(rep.Findings) == 0 {
		fmt.Println()
		fmt.Println(dim("no matches — nothing to scrub."))
		if !rep.Applied {
			fmt.Println(dim("redaction is best-effort; a leading space keeps a command out of capture."))
			return
		}
	}

	if details {
		fmt.Printf("\n%s\n", bold("matches"))
		for _, f := range rep.Findings {
			printFinding(f)
		}
	}

	fmt.Println()
	if rep.Applied {
		printSecretsApplied(rep)
	} else {
		if !details {
			fmt.Println("  run " + bold("histdx secrets --details") + " to see masked matches")
		}
		if rep.Stored.Changed > 0 || rep.Spool.Changed > 0 {
			fmt.Println("  run " + bold("histdx secrets --apply") + " to scrub the database and raw spool")
		}
		if !hasSourceFindings(rep) {
			fmt.Println("  add " + bold("--sources") + " to scan shell history and Atuin read-only")
		}
	}
	if hasSourceFindings(rep) {
		fmt.Println(dim("  source-file matches are read-only: histdx does not modify shell history or Atuin's database."))
	}
}

func printSecretsApplied(rep secrets.Report) {
	if rep.Backup != "" {
		fmt.Println("  backup: " + shortPath(rep.Backup))
		fmt.Println(dim("  the backup still contains the original values; delete it when you are done."))
	}
	if applied := rep.Stored.Changed - rep.Stored.Skipped; applied > 0 {
		fmt.Printf("  scrubbed %d stored %s", applied, pluralWord(applied, "value", "values"))
		if rep.Stored.Dropped > 0 {
			fmt.Printf(" · dropped %d duplicate%s", rep.Stored.Dropped, pluralWord(rep.Stored.Dropped, "", "s"))
		}
		fmt.Println()
	}
	if rep.Spool.Changed > 0 {
		fmt.Printf("  purged %d raw spool %s\n", rep.Spool.Changed, pluralWord(rep.Spool.Changed, "line", "lines"))
	} else if rep.SpoolPurged {
		fmt.Println("  purged the raw capture spool")
	}
	if rep.Stored.Skipped > 0 {
		fmt.Printf("  %s %d label %s collided after masking; review them manually\n",
			warn("!"), rep.Stored.Skipped, pluralWord(rep.Stored.Skipped, "value", "values"))
	}
	if rep.Stored.Changed == 0 && !rep.SpoolPurged {
		fmt.Println("  nothing to apply — histdx's database and spool are clean")
	}
}

func printFinding(f secrets.Finding) {
	where := f.Kind
	switch f.Scope {
	case "spool":
		where = shortPath(f.Path) + ":" + strconv.Itoa(f.Line)
	case "source":
		where = f.Source + " " + shortPath(f.Path)
	default:
		if f.Field != "" && f.Field != "cmd" {
			where += "/" + f.Field
		}
	}
	when := ""
	if f.TS > 0 {
		when = time.Unix(f.TS, 0).Format("2006-01-02 15:04") + "  "
	}
	fmt.Printf("  %s%s\n", dim(when), bold(where))
	printCommand(f.Command)
	if f.Context != "" && f.Context != f.Command && len([]rune(f.Command)) > 200 {
		fmt.Printf("      %s%s\n", dim("match: "), dim(f.Context))
	}
	if len(f.Secrets) > 0 {
		for _, s := range f.Secrets {
			line := s.Rule
			if s.Peek != "" {
				line += " " + s.Peek
			}
			line += fmt.Sprintf(" len=%d", s.Length)
			if s.Fingerprint != "" {
				line += " fp=" + s.Fingerprint
			}
			fmt.Printf("      %s\n", dim(line))
		}
	} else {
		fmt.Printf("      %s\n", dim(strings.Join(f.Rules, ", ")))
	}
}

// printCommand prints the full masked command, wrapping long lines so the
// terminal does not make it look like the command was truncated.
func printCommand(s string) {
	const width = 100
	for _, line := range strings.Split(s, "\n") {
		runes := []rune(line)
		if len(runes) == 0 {
			fmt.Println("      ")
			continue
		}
		for len(runes) > 0 {
			n := width
			if len(runes) < n {
				n = len(runes)
			}
			if n < len(runes) {
				for i := n - 1; i > width/2; i-- {
					if runes[i] == ' ' {
						n = i
						break
					}
				}
			}
			fmt.Printf("      %s\n", string(runes[:n]))
			runes = runes[n:]
			for len(runes) > 0 && runes[0] == ' ' {
				runes = runes[1:]
			}
		}
	}
}

func sectionSummary(s secrets.Stats, noun string) string {
	if s.Changed == 0 {
		return fmt.Sprintf("no matches (%d %s scanned)", s.Scanned, noun)
	}
	out := fmt.Sprintf("%d %s in %d scanned", s.Changed, pluralWord(s.Changed, "match", "matches"), s.Scanned)
	if s.Dropped > 0 {
		out += fmt.Sprintf(" · %d duplicate%s dropped", s.Dropped, pluralWord(s.Dropped, "", "s"))
	}
	if s.Skipped > 0 {
		out += fmt.Sprintf(" · %d skipped", s.Skipped)
	}
	return out
}

func sourceSummary(s secrets.SourceStats) string {
	if s.Changed == 0 {
		return fmt.Sprintf("no matches (%d scanned) · %s", s.Scanned, dim(shortPath(s.Path)))
	}
	return fmt.Sprintf("%d %s in %d scanned · %s", s.Changed, pluralWord(s.Changed, "match", "matches"), s.Scanned, dim(shortPath(s.Path)))
}

func hasSourceFindings(rep secrets.Report) bool {
	for _, f := range rep.Findings {
		if f.Scope == "source" {
			return true
		}
	}
	return false
}

func pluralWord(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
