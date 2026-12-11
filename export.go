package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/devinatencio/histdx/internal/redact"
	"github.com/devinatencio/histdx/internal/store"
)

const exportVersion = 1

type exportHeader struct {
	Type       string `json:"type"`
	Version    int    `json:"version"`
	ExportedAt string `json:"exported_at"`
}

type exportEvent struct {
	Type       string `json:"type"`
	TS         int64  `json:"ts"`
	Cmd        string `json:"cmd"`
	CWD        string `json:"cwd,omitempty"`
	Exit       int    `json:"exit"`
	DurationMS int64  `json:"duration_ms"`
	Host       string `json:"host,omitempty"`
	Source     string `json:"source"`
	Redacted   bool   `json:"redacted,omitempty"`
	Agent      bool   `json:"agent,omitempty"`
	Approx     bool   `json:"approx,omitempty"`
	ApproxOcc  int    `json:"approx_occ,omitempty"`
}

type exportLabel struct {
	Type      string `json:"type"`
	Name      string `json:"name"`
	Signature string `json:"signature"`
	Template  string `json:"template"`
	CreatedAt int64  `json:"created_at"`
}

type exportCounts struct {
	Events int
	Labels int
}

// exportTo writes a streaming JSONL document: a header, one line per event,
// one per label. Ids and local cursors are deliberately excluded.
func exportTo(db *store.DB, w io.Writer) (exportCounts, error) {
	var c exportCounts
	enc := json.NewEncoder(w)
	if err := enc.Encode(exportHeader{
		Type:       "histdx-export",
		Version:    exportVersion,
		ExportedAt: time.Now().Format(time.RFC3339),
	}); err != nil {
		return c, err
	}
	evs, err := db.Load()
	if err != nil {
		return c, err
	}
	for _, e := range evs {
		// Defence in depth for databases written before a rule existed: the
		// stored row may still contain a value current rules would mask.
		cmd, changed := redact.Scrub(e.Cmd)
		if err := enc.Encode(exportEvent{
			Type:       "event",
			TS:         e.TS,
			Cmd:        cmd,
			CWD:        e.CWD,
			Exit:       e.Exit,
			DurationMS: e.DurationMS,
			Host:       e.Host,
			Source:     e.Source,
			Redacted:   e.Redacted || changed,
			Agent:      e.Agent,
			Approx:     e.Approx,
			ApproxOcc:  e.ApproxOcc,
		}); err != nil {
			return c, err
		}
		c.Events++
	}
	ls, err := db.Labels()
	if err != nil {
		return c, err
	}
	for _, l := range ls {
		signature, _ := redact.Scrub(l.Signature)
		template, _ := redact.Scrub(l.Template)
		if err := enc.Encode(exportLabel{
			Type:      "label",
			Name:      l.Name,
			Signature: signature,
			Template:  template,
			CreatedAt: l.CreatedAt,
		}); err != nil {
			return c, err
		}
		c.Labels++
	}
	return c, nil
}

// importFrom merges a JSONL export. Events are deduped by the normal insert
// rule. Labels are additive: an existing signature or name wins, and the
// imported label is counted as skipped.
func importFrom(db *store.DB, r io.Reader) (exportCounts, int, error) {
	var c exportCounts
	skipped := 0
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	headerSeen := false
	lineNo := 0
	var batch []store.Event
	var labels []exportLabel

	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		added, err := db.Insert(batch)
		if err != nil {
			return err
		}
		c.Events += added
		batch = batch[:0]
		return nil
	}

	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var probe struct {
			Type    string `json:"type"`
			Version int    `json:"version"`
		}
		if err := json.Unmarshal([]byte(line), &probe); err != nil {
			return c, skipped, fmt.Errorf("line %d: %v", lineNo, err)
		}
		switch probe.Type {
		case "histdx-export", "hist-export":
			if probe.Version > exportVersion {
				return c, skipped, fmt.Errorf("export version %d is newer than this histdx (supports %d)", probe.Version, exportVersion)
			}
			headerSeen = true
		case "event":
			var er exportEvent
			if err := json.Unmarshal([]byte(line), &er); err != nil {
				return c, skipped, fmt.Errorf("line %d: %v", lineNo, err)
			}
			cmd, changed := redact.Scrub(strings.TrimSpace(er.Cmd))
			if er.TS <= 0 || cmd == "" {
				skipped++
				continue
			}
			exit := er.Exit
			if exit < -1 || exit > 255 {
				exit = -1
			}
			dur := er.DurationMS
			if dur < -1 {
				dur = -1
			}
			src := er.Source
			if src == "" {
				src = "import"
			}
			batch = append(batch, store.Event{
				TS:         er.TS,
				Cmd:        cmd,
				CWD:        er.CWD,
				Exit:       exit,
				DurationMS: dur,
				Host:       er.Host,
				Source:     src,
				Redacted:   er.Redacted || changed,
				Agent:      er.Agent,
				Approx:     er.Approx,
				ApproxOcc:  er.ApproxOcc,
			})
			if len(batch) >= 1000 {
				if err := flush(); err != nil {
					return c, skipped, err
				}
			}
		case "label":
			var lr exportLabel
			if err := json.Unmarshal([]byte(line), &lr); err != nil {
				return c, skipped, fmt.Errorf("line %d: %v", lineNo, err)
			}
			labels = append(labels, lr)
		default:
			skipped++
		}
	}
	if err := sc.Err(); err != nil {
		return c, skipped, err
	}
	if !headerSeen {
		return c, skipped, fmt.Errorf("not a histdx export: no histdx-export header")
	}
	if err := flush(); err != nil {
		return c, skipped, err
	}

	existing, err := db.Labels()
	if err != nil {
		return c, skipped, err
	}
	bySig := map[string]bool{}
	byName := map[string]bool{}
	for _, l := range existing {
		bySig[l.Signature] = true
		byName[l.Name] = true
	}
	for _, l := range labels {
		if l.Name == "" || l.Signature == "" || l.Template == "" {
			skipped++
			continue
		}
		if bySig[l.Signature] || byName[l.Name] {
			skipped++
			continue
		}
		if err := db.SaveLabel(store.Label{
			Name:      l.Name,
			Signature: l.Signature,
			Template:  l.Template,
			CreatedAt: l.CreatedAt,
		}); err != nil {
			skipped++
			continue
		}
		bySig[l.Signature] = true
		byName[l.Name] = true
		c.Labels++
	}
	return c, skipped, nil
}

func runExport(db *store.DB, args []string) {
	out := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-o" || args[i] == "--output":
			if i+1 >= len(args) {
				fatal("--output needs a file")
			}
			out = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--output="):
			out = strings.TrimPrefix(args[i], "--output=")
		case strings.HasPrefix(args[i], "-"):
			fatal("unknown flag %q", args[i])
		default:
			fatal("unexpected argument %q", args[i])
		}
	}

	refreshFlat(db)
	ingestCapture(db)

	var w io.Writer = os.Stdout
	if out != "" {
		f, err := os.OpenFile(out, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			fatal("%v", err)
		}
		defer f.Close()
		w = f
	}
	counts, err := exportTo(db, w)
	if err != nil {
		fatal("%v", err)
	}
	if out != "" {
		fmt.Fprintf(os.Stderr, "exported %s and %s to %s\n",
			plural(counts.Events, "event"), plural(counts.Labels, "label"), out)
		fmt.Fprintln(os.Stderr, dim("this file contains your command history — keep it private"))
	}
}

func runImportFile(db *store.DB, path string) {
	f, err := os.Open(path)
	if err != nil {
		fatal("%v", err)
	}
	defer f.Close()
	counts, skipped, err := importFrom(db, f)
	if err != nil {
		fatal("import: %v", err)
	}
	fmt.Printf("imported %s and %s", plural(counts.Events, "event"), plural(counts.Labels, "label"))
	if skipped > 0 {
		fmt.Printf("  ·  %d skipped", skipped)
	}
	fmt.Println()
}

func plural(n int, word string) string {
	s := fmt.Sprintf("%s %s", comma(n), word)
	if n != 1 {
		s += "s"
	}
	return s
}
