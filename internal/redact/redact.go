// Package redact scrubs credentials out of commands before they are stored.
// Shell history is a credential leak with a search box; this runs at ingest,
// never at display time.
package redact

import (
	"regexp"
	"strings"
)

const mask = "[redacted]"

type rule struct {
	re   *regexp.Regexp
	repl string
}

// Order matters: specific token shapes first, then generic key=value forms.
var rules = []rule{
	// Private key blocks: nuke the whole command, nothing useful survives.
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*`), "[redacted private key]"},
	// Well-known token shapes.
	{regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`), mask},
	{regexp.MustCompile(`\bASIA[0-9A-Z]{16}\b`), mask},
	{regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{20,}\b`), mask},
	{regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}\b`), mask},
	{regexp.MustCompile(`\bsk-(?:proj-|ant-)?[A-Za-z0-9_-]{16,}\b`), mask},
	{regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`), mask},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`), mask},
	{regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{30,}\b`), mask},
	// scheme://user:password@host
	{regexp.MustCompile(`(://[^:/\s]+:)[^@\s]+(@)`), "${1}" + mask + "${2}"},
	// URL query parameters that carry secrets.
	{regexp.MustCompile(`(?i)([?&](?:token|api_key|apikey|access_token|key|sig|signature)=)[^&\s]+`), "${1}" + mask},
	// Any environment variable whose name ends in a credential word.
	{regexp.MustCompile(`(?i)\b([A-Z0-9_]*(?:KEY|TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIAL)[A-Z0-9_]*\s*=\s*)("[^"]*"|'[^']*'|\S+)`), "${1}" + mask},
	// --password value / --token=value / API_KEY=... (covers export too).
	{regexp.MustCompile(`(?i)((?:^|\s)(?:--?)?(?:password|passwd|pass|token|api[-_]?key|apikey|secret|client[-_]?secret|auth[-_]?token|access[-_]?token|private[-_]?key)(?:=|\s+))("[^"]*"|'[^']*'|\S+)`), "${1}" + mask},
	// Authorization: Bearer ...
	{regexp.MustCompile(`(?i)(authorization:\s*(?:bearer|basic|token)\s+)\S+`), "${1}" + mask},
	// curl -u user:pass
	{regexp.MustCompile(`(?i)(\s-u\s+[^\s:]+:)\S+`), "${1}" + mask},
}

// Scrub returns the command with secrets masked and whether anything changed.
func Scrub(cmd string) (string, bool) {
	out := cmd
	changed := false
	for _, r := range rules {
		next := r.re.ReplaceAllString(out, r.repl)
		if next != out {
			changed = true
			out = next
		}
	}
	// Collapse runs of the mask inside one command so it stays readable.
	for strings.Contains(out, mask+" "+mask) {
		out = strings.ReplaceAll(out, mask+" "+mask, mask)
	}
	if len(out) > 4000 {
		out = out[:4000] + "…"
		changed = true
	}
	return out, changed
}

// Count returns the number of rules that match, used by `histdx doctor`.
func Count(cmd string) int {
	n := 0
	for _, r := range rules {
		if r.re.MatchString(cmd) {
			n++
		}
	}
	return n
}
