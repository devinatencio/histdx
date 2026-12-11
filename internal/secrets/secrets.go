// Package secrets scans stored history, the raw capture spool and optionally
// the underlying shell/Atuin files for values that the current redaction rules
// would mask. It can scrub the data histdx owns (its database and spool); shell
// files and Atuin are only reported, never modified.
package secrets

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/devinatencio/histdx/internal/capture"
	"github.com/devinatencio/histdx/internal/redact"
	"github.com/devinatencio/histdx/internal/sources"
	"github.com/devinatencio/histdx/internal/store"
)

// Options controls a scan.
type Options struct {
	// IncludeSources also reads zsh/bash/fish/McFly history and Atuin's
	// database. Those copies are reported but never modified.
	IncludeSources bool
	// Peek shows the first and last four characters of a detected value when
	// it is at least 12 characters long. The middle is never printed.
	Peek bool
}

// Finding is one value that the current rules would scrub. Preview is already
// masked; the raw value is never put in a Report.
type Finding struct {
	Scope   string       `json:"scope"` // stored, spool, source
	Kind    string       `json:"kind"`  // event, label, guide, ... or source name
	Field   string       `json:"field,omitempty"`
	Source  string       `json:"source,omitempty"`
	Path    string       `json:"path,omitempty"`
	Line    int          `json:"line,omitempty"`
	TS      int64        `json:"ts,omitempty"`
	Rules   []string     `json:"rules"`
	Command string       `json:"command,omitempty"`
	Context string       `json:"context,omitempty"`
	Preview string       `json:"preview"`
	Secrets []SecretInfo `json:"secrets,omitempty"`
}

// SecretInfo describes a detected value without exposing it by default.
type SecretInfo struct {
	Rule        string `json:"rule"`
	Length      int    `json:"length"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Peek        string `json:"peek,omitempty"`
}

// Stats summarizes one scan area.
type Stats struct {
	Scanned int `json:"scanned"`
	Changed int `json:"changed"`
	Dropped int `json:"dropped,omitempty"`
	Skipped int `json:"skipped,omitempty"`
}

// SourceStats summarizes one external history source.
type SourceStats struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Scanned int    `json:"scanned"`
	Changed int    `json:"changed"`
	Err     string `json:"error,omitempty"`
}

// Report is the result of Scan or Apply.
type Report struct {
	Stored      Stats         `json:"stored"`
	Spool       Stats         `json:"spool"`
	Sources     []SourceStats `json:"sources,omitempty"`
	Findings    []Finding     `json:"findings"`
	Applied     bool          `json:"applied"`
	Backup      string        `json:"backup,omitempty"`
	SpoolPurged bool          `json:"spool_purged,omitempty"`
}

// Version is the rule-set version currently understood by this build.
const Version = redact.Version

// Scan inspects data without changing anything.
func Scan(db *store.DB, opts Options) (Report, error) {
	rep := Report{Findings: []Finding{}}

	hits, stats, err := db.ScrubText(redact.Scrub, false)
	if err != nil {
		return rep, err
	}
	// Scrub also truncates long commands and collapses repeated masks. Those
	// are normalisation, not a credential hit, so keep them out of the report.
	sensitive := hits[:0]
	for _, h := range hits {
		if redact.Inspect(h.Before).Sensitive {
			sensitive = append(sensitive, h)
		}
	}
	hits = sensitive
	rep.Stored = Stats{Scanned: stats.Scanned, Changed: len(hits)}
	for _, h := range hits {
		rep.Findings = append(rep.Findings, storedFinding(h, opts.Peek))
	}

	spoolStats, spoolFindings, err := scanSpool(opts.Peek)
	if err != nil {
		return rep, err
	}
	rep.Spool = spoolStats
	rep.Findings = append(rep.Findings, spoolFindings...)

	if opts.IncludeSources {
		for _, src := range sources.ScanAll() {
			s := SourceStats{Name: src.Name, Path: src.Path, Scanned: src.Read}
			if src.Err != nil {
				s.Err = src.Err.Error()
				rep.Sources = append(rep.Sources, s)
				continue
			}
			for _, c := range src.Commands {
				r := redact.Inspect(c.Cmd)
				if !r.Sensitive {
					continue
				}
				s.Changed++
				rep.Findings = append(rep.Findings, newFinding(
					"source", src.Name, "", src.Name, src.Path, 0, c.TS, c.Cmd, r, opts.Peek))
			}
			rep.Sources = append(rep.Sources, s)
		}
	}

	sortFindings(rep.Findings)
	return rep, nil
}

// Apply scrubs histdx's database and raw spool. External history sources are
// still only reported. A backup is written before the first database write.
func Apply(db *store.DB, opts Options) (Report, error) {
	rep, err := Scan(db, opts)
	if err != nil {
		return rep, err
	}

	if rep.Stored.Changed > 0 {
		if db.Path != "" && db.Path != ":memory:" {
			backup := backupPath(db.Path)
			if err := db.Backup(backup); err != nil {
				return rep, err
			}
			rep.Backup = backup
		}
		_, stats, err := db.ScrubText(redact.Scrub, true)
		if err != nil {
			return rep, err
		}
		rep.Stored.Dropped = stats.Dropped
		rep.Stored.Skipped = stats.Skipped
		if err := db.Checkpoint(); err != nil {
			return rep, err
		}
		if err := db.Vacuum(); err != nil {
			return rep, err
		}
	}

	// Purge the raw spool whenever there was anything in it, not only when a
	// rule matched. The redacted copies are already in SQLite, and a rule can
	// always miss an unusual token shape.
	if rep.Spool.Scanned > 0 {
		if _, err := capture.CompactAndPurge(db); err != nil {
			return rep, err
		}
		rep.SpoolPurged = true
	}

	if rep.Stored.Skipped == 0 {
		MarkScanned(db)
	}
	rep.Applied = true
	return rep, nil
}

// MarkScanned records that the stored data has been checked with the current
// rule set. Doctor uses this to nudge after a rule change.
func MarkScanned(db *store.DB) {
	_ = db.SetMeta(store.ScrubVersionKey, fmt.Sprintf("%d", Version))
}

func storedFinding(h store.TextHit, peek bool) Finding {
	r := redact.Inspect(h.Before)
	return newFinding("stored", h.Kind, h.Field, h.Source, "", 0, h.TS, h.Before, r, peek)
}

// newFinding builds the masked view used by the CLI and JSON. Context is a
// window around the first match, so a long command cannot hide what triggered
// the rule. SecretInfo carries only length, a short fingerprint and, with
// --peek, four leading/trailing characters.
func newFinding(scope, kind, field, source, path string, line int, ts int64, raw string, r redact.Result, peek bool) Finding {
	f := Finding{
		Scope: scope, Kind: kind, Field: field, Source: source, Path: path,
		Line: line, TS: ts, Rules: rulesOrUnknown(r.Rules),
		Command: r.Cmd, Preview: preview(r.Cmd), Context: preview(r.Cmd),
	}
	matches := redact.Find(raw)
	if len(matches) == 0 {
		return f
	}
	f.Context = contextWindow(raw, matches[0])
	f.Secrets = make([]SecretInfo, 0, len(matches))
	for _, m := range matches {
		f.Secrets = append(f.Secrets, secretInfo(m, peek))
	}
	return f
}

func secretInfo(m redact.Match, peek bool) SecretInfo {
	value := unquote(m.Value)
	n := utf8.RuneCountInString(value)
	info := SecretInfo{Rule: m.Rule, Length: n}
	if n > 0 {
		sum := sha256.Sum256([]byte(value))
		info.Fingerprint = hex.EncodeToString(sum[:])[:8]
	}
	if peek && n >= 16 {
		runes := []rune(value)
		edge := 3
		if n >= 24 {
			edge = 4
		}
		info.Peek = string(runes[:edge]) + "…" + string(runes[n-edge:])
	}
	return info
}

func unquote(v string) string {
	if len(v) >= 2 {
		if (v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'') {
			return v[1 : len(v)-1]
		}
	}
	return v
}

func contextWindow(cmd string, m redact.Match) string {
	const radius = 60
	lo, hi := m.Start-radius, m.End+radius
	if lo < 0 {
		lo = 0
	}
	if hi > len(cmd) {
		hi = len(cmd)
	}
	for lo > 0 && !utf8.RuneStart(cmd[lo]) {
		lo--
	}
	for hi < len(cmd) && !utf8.RuneStart(cmd[hi]) {
		hi++
	}
	prefix, _ := redact.Scrub(cmd[lo:m.Start])
	suffix, _ := redact.Scrub(cmd[m.End:hi])
	out := prefix + "[redacted]" + suffix
	out = strings.Join(strings.Fields(out), " ")
	if lo > 0 {
		out = "…" + out
	}
	if hi < len(cmd) {
		out += "…"
	}
	return truncate(out, 200)
}

func rulesOrUnknown(rules []string) []string {
	if len(rules) == 0 {
		return []string{"redacted"}
	}
	return rules
}

func scanSpool(peek bool) (Stats, []Finding, error) {
	var stats Stats
	var findings []Finding
	for _, path := range []string{capture.Path(), capture.OldPath()} {
		if _, err := os.Stat(path); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return stats, findings, err
		}
		f, err := os.Open(path)
		if err != nil {
			return stats, findings, err
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		line := 0
		for sc.Scan() {
			line++
			rec, ok := capture.ParseLine(sc.Text())
			if !ok {
				continue
			}
			stats.Scanned++
			r := redact.Inspect(strings.TrimSpace(rec.Cmd))
			if !r.Sensitive {
				continue
			}
			stats.Changed++
			findings = append(findings, newFinding(
				"spool", "capture", "", "", path, line, rec.TS, strings.TrimSpace(rec.Cmd), r, peek))
		}
		err = sc.Err()
		f.Close()
		if err != nil {
			return stats, findings, err
		}
	}
	return stats, findings, nil
}

func sortFindings(findings []Finding) {
	sort.SliceStable(findings, func(i, j int) bool {
		ri, rj := scopeRank(findings[i].Scope), scopeRank(findings[j].Scope)
		if ri != rj {
			return ri < rj
		}
		return findings[i].TS > findings[j].TS
	})
}

func scopeRank(scope string) int {
	switch scope {
	case "stored":
		return 0
	case "spool":
		return 1
	default:
		return 2
	}
}

func preview(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return truncate(s, 160)
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	runes := []rune(s)
	return string(runes[:n]) + "…"
}

func backupPath(dbPath string) string {
	base := strings.TrimSuffix(filepath.Base(dbPath), ".db")
	if base == "" {
		base = "histdx"
	}
	return filepath.Join(filepath.Dir(dbPath), fmt.Sprintf("%s.secrets-%s.db", base, time.Now().Format("20060102-150405")))
}
