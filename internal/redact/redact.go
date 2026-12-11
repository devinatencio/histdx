// Package redact scrubs credentials out of commands before they are stored.
// Shell history is a credential leak with a search box; this runs at ingest,
// never at display time.
package redact

import (
	"regexp"
	"sort"
	"strings"
)

// Version identifies the rule set. Histdx stores the version that last scanned
// the database so `histdx doctor` can nudge after a rule change.
const Version = 2

const mask = "[redacted]"

type rule struct {
	name string
	re   *regexp.Regexp
	repl string
	// valueGroup is the capture group that contains the secret value. Zero
	// means the whole match. -1 means the rule has no safely revealable value.
	valueGroup int
}

// value matches a quoted or bare command argument. A bare value stops before a
// quote, so masking a value inside a quoted shell word leaves the closing quote
// in place (Authorization: Bearer [redacted]').
const value = `("[^"]*"|'[^']*'|[^\s"']+)`

// credName matches an environment variable or config key that names a
// credential. The name is built from tokens separated by _ or -, so MONKEY and
// COMPASS are left alone, while AWS_SECRET_ACCESS_KEY and DB_PASSWORD match.
// Exact compound names cover common spellings without a separator.
const credName = `(?:[_-]?[A-Za-z0-9]+[_-])*[_-]*(?:PASSWORD|PASSWD|PASSPHRASE|SECRET|TOKEN|CREDENTIAL|APIKEY|ACCESSTOKEN|AUTHTOKEN|PRIVATEKEY|ACCESSKEY|PGPASSWORD|SSHPASS|REDISCLI_AUTH|COMPOSER_AUTH|DOCKER_AUTH_CONFIG|SECRET_KEY_BASE|API[_-]?KEY|ACCESS[_-]?KEY|PRIVATE[_-]?KEY|SIGNING[_-]?KEY|ENCRYPTION[_-]?KEY|MASTER[_-]?KEY|SECRET[_-]?KEY|CLIENT[_-]?KEY|APP[_-]?KEY|SESSION[_-]?KEY|PUBLIC[_-]?KEY)`

// passName matches suffixed forms like DB_PASS and MYSQL_PWD. Bare PWD is the
// shell's current-directory variable, so it needs a compound prefix to match.
const passName = `(?:[_-]?[A-Za-z0-9]+[_-])+(?:PASS|PWD)`

// Order matters: specific token shapes first, then generic key=value forms.
var rules = []rule{
	// Private key blocks: nuke the whole command, nothing useful survives.
	{name: "private-key", re: regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*`), repl: "[redacted private key]", valueGroup: -1},
	// Well-known token shapes.
	{name: "aws-access-key", re: regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), repl: mask},
	{name: "github-token", re: regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})\b`), repl: mask},
	{name: "openai-key", re: regexp.MustCompile(`\bsk-(?:proj-|ant-)?[A-Za-z0-9_-]{16,}\b`), repl: mask},
	{name: "stripe-key", re: regexp.MustCompile(`\b(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{16,}\b`), repl: mask},
	{name: "gitlab-token", re: regexp.MustCompile(`\bgl(?:pat|rt|ptt)-[A-Za-z0-9_-]{16,}\b`), repl: mask},
	{name: "npm-token", re: regexp.MustCompile(`\bnpm_[A-Za-z0-9]{20,}\b`), repl: mask},
	{name: "pypi-token", re: regexp.MustCompile(`\bpypi-[A-Za-z0-9_-]{20,}\b`), repl: mask},
	{name: "sendgrid-key", re: regexp.MustCompile(`\bSG\.[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{16,}\b`), repl: mask},
	{name: "vault-token", re: regexp.MustCompile(`\bhvs\.[A-Za-z0-9_-]{20,}\b`), repl: mask},
	{name: "shopify-token", re: regexp.MustCompile(`\bshp(?:at|ca|pa)_[A-Fa-f0-9]{20,}\b`), repl: mask},
	{name: "digitalocean-token", re: regexp.MustCompile(`\bdop_v1_[a-f0-9]{64}\b`), repl: mask},
	{name: "age-key", re: regexp.MustCompile(`\bAGE-SECRET-KEY-1[A-Z0-9]{20,}\b`), repl: mask},
	{name: "slack-token", re: regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`), repl: mask},
	{name: "slack-app-token", re: regexp.MustCompile(`\bxapp-[A-Za-z0-9-]{10,}\b`), repl: mask},
	{name: "jwt", re: regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`), repl: mask},
	{name: "google-api-key", re: regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{30,}\b`), repl: mask},
	{name: "slack-webhook", re: regexp.MustCompile(`https://hooks\.slack\.com/services/[A-Za-z0-9/_-]+`), repl: mask},
	{name: "discord-webhook", re: regexp.MustCompile(`https://(?:discord|discordapp)\.com/api/webhooks/[0-9]+/[A-Za-z0-9_-]+`), repl: mask},
	{name: "telegram-bot-token", re: regexp.MustCompile(`(?i)(bot)?([0-9]{8,10}:[A-Za-z0-9_-]{30,})`), repl: "${1}" + mask, valueGroup: 2},
	// scheme://user:password@host
	{name: "url-password", re: regexp.MustCompile(`(://[^:/\s]+:)([^@\s]+)(@)`), repl: "${1}" + mask + "${3}", valueGroup: 2},
	// scheme://token@host. A short userinfo (git@github.com) is a username, so
	// only a token-looking value is masked.
	{name: "url-token", re: regexp.MustCompile(`(://)([A-Za-z0-9_-]{20,})(@)`), repl: "${1}" + mask + "${3}", valueGroup: 2},
	// URL query parameters that carry secrets.
	{name: "query-secret", re: regexp.MustCompile(`(?i)([?&](?:token|api_key|apikey|access_token|auth_token|private_token|password|passwd|secret|key|sig|signature|access_key)=)([^&\s]+)`), repl: "${1}" + mask, valueGroup: 2},
	// Authorization: Bearer ... / Basic ...
	{name: "auth-header", re: regexp.MustCompile(`(?i)((?:proxy-)?authorization:\s*(?:bearer|basic|token|api[-_]?key)\s+)` + value), repl: "${1}" + mask, valueGroup: 2},
	// Any environment variable or config key whose name ends in a credential
	// word, with either = or : as the separator.
	{name: "credential-assignment", re: regexp.MustCompile(`(?i)\b(` + credName + `\s*[:=]\s*)` + value), repl: "${1}" + mask, valueGroup: 2},
	// Suffixed forms such as DB_PASS= and MYSQL_PWD=.
	{name: "pass-assignment", re: regexp.MustCompile(`(?i)\b(` + passName + `\s*[:=]\s*)` + value), repl: "${1}" + mask, valueGroup: 2},
	// A bare KEY is only a credential when it is upper-case (KEY=). Lower-case
	// key: is far more often an object field in code; leave it alone.
	{name: "bare-key-assignment", re: regexp.MustCompile(`\b((?:[A-Z0-9]+_)*KEY\s*[:=]\s*)` + value), repl: "${1}" + mask, valueGroup: 2},
	// Prefixed forms remain useful in either case: api_key, aws_secret_access_key.
	{name: "compound-key-assignment", re: regexp.MustCompile(`(?i)\b((?:[A-Za-z0-9]+[_-])+KEY\s*[:=]\s*)` + value), repl: "${1}" + mask, valueGroup: 2},
	// aws configure set aws_secret_access_key VALUE (space separated).
	{name: "aws-cli-secret", re: regexp.MustCompile(`(?i)(\baws_(?:secret_access_key|session_token)\s+)(\S+)`), repl: "${1}" + mask, valueGroup: 2},
	// --password value / --token value / --secret value (requires a dash, so
	// prose such as "create secret generic" is left alone).
	{name: "secret-flag", re: regexp.MustCompile(`(?i)((?:^|\s)--?(?:password|passwd|pass|token|api[-_]?key|apikey|secret|client[-_]?secret|auth[-_]?token|access[-_]?token|private[-_]?key)(?:\s+))` + value), repl: "${1}" + mask, valueGroup: 2},
	// curl -u user:pass / curl --user user:pass
	{name: "curl-user", re: regexp.MustCompile(`(?i)(\s(?:-u|--user)(?:=|\s+)[^\s:]+:)(\S+)`), repl: "${1}" + mask, valueGroup: 2},
	// Tool-specific compact password flags where a bare -p/-a is unambiguous.
	// mysql/mariadb use -pVALUE with no space; "-p value" means prompt, so the
	// following word is a database name, not a password.
	{name: "mysql-password", re: regexp.MustCompile(`(?i:(\b(?:mysql|mariadb|mysqldump|mariadbdump)\b))([^\n]*?\s-p)([^\s-]\S*)`), repl: "${1}${2}" + mask, valueGroup: 3},
	{name: "sshpass-password", re: regexp.MustCompile(`(?i:(\bsshpass\b))([^\n]*?\s-p\s+)` + value), repl: "${1}${2}" + mask, valueGroup: 3},
	{name: "docker-password", re: regexp.MustCompile(`(?i:(\bdocker\s+login\b))([^\n]*?\s-p\s*)([^\s-]\S*)`), repl: "${1}${2}" + mask, valueGroup: 3},
	{name: "redis-password", re: regexp.MustCompile(`(?i:(\bredis-cli\b))([^\n]*?\s-a\s+)` + value), repl: "${1}${2}" + mask, valueGroup: 3},
}

// Result is the outcome of Inspect.
type Result struct {
	Cmd       string
	Changed   bool
	Sensitive bool // a credential rule fired, not just normalisation
	Rules     []string
}

// Match is one detected credential inside a raw command. Start and End are byte
// offsets into the command passed to Find. Value is empty for a private-key
// block, whose contents are never exposed.
type Match struct {
	Rule  string
	Value string
	Start int
	End   int
}

// Find returns the credential spans in a raw command without changing it. It is
// used by `histdx secrets --details` to show masked context and, only with
// --peek, a first/last character view of a long value.
func Find(cmd string) []Match {
	var out []Match
	for _, r := range rules {
		if r.valueGroup < 0 {
			continue
		}
		for _, loc := range r.re.FindAllStringSubmatchIndex(cmd, -1) {
			gi := r.valueGroup * 2
			if gi+1 >= len(loc) || loc[gi] < 0 {
				continue
			}
			out = append(out, Match{
				Rule:  r.name,
				Value: cmd[loc[gi]:loc[gi+1]],
				Start: loc[gi],
				End:   loc[gi+1],
			})
		}
	}
	// A specific token can also match a generic header/assignment rule. Keep
	// the earliest matching span and drop anything wholly inside it.
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Start < out[j].Start
	})
	var kept []Match
	for _, m := range out {
		if len(kept) > 0 && m.Start < kept[len(kept)-1].End {
			continue
		}
		kept = append(kept, m)
	}
	return kept
}

// Scrub returns the command with secrets masked and whether anything changed.
func Scrub(cmd string) (string, bool) {
	out, changed, _, _ := apply(cmd, false)
	return out, changed
}

// Inspect returns the scrubbed command and the names of the rules that fired.
func Inspect(cmd string) Result {
	out, changed, names, sensitive := apply(cmd, true)
	return Result{Cmd: out, Changed: changed, Sensitive: sensitive, Rules: names}
}

func apply(cmd string, collect bool) (string, bool, []string, bool) {
	out := cmd
	changed := false
	sensitive := false
	var names []string
	for _, r := range rules {
		next := r.re.ReplaceAllString(out, r.repl)
		if next != out {
			changed = true
			sensitive = true
			out = next
			if collect {
				names = append(names, r.name)
			}
		}
	}
	// Collapse runs of the mask inside one command so it stays readable.
	if strings.Contains(out, mask+" "+mask) {
		for strings.Contains(out, mask+" "+mask) {
			out = strings.ReplaceAll(out, mask+" "+mask, mask)
		}
		changed = true
		if collect {
			names = append(names, "collapse")
		}
	}
	if len(out) > 4000 {
		out = out[:4000] + "…"
		changed = true
		if collect {
			names = append(names, "truncated")
		}
	}
	return out, changed, names, sensitive
}

// Count returns the number of credential rules that match.
func Count(cmd string) int {
	n := 0
	for _, name := range Inspect(cmd).Rules {
		if name != "collapse" && name != "truncated" {
			n++
		}
	}
	return n
}
