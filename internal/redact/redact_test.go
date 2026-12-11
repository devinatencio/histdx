package redact

import (
	"strings"
	"testing"
)

func TestScrubSecrets(t *testing.T) {
	cases := []struct {
		name string
		in   string
		leak string
	}{
		{"aws key", "export AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY", "wJalrXUtnFEMI"},
		{"github token", "git clone https://ghp_1234567890abcdefghijklmnopqrstuvwxyz@github.com/x/y", "ghp_1234"},
		{"openai key", "curl -H 'Authorization: Bearer sk-proj-abcdefghijklmnopqrstuvwxyz' https://api.example.com", "sk-proj"},
		{"password flag", "mysql --password=hunter2 -u root app", "hunter2"},
		{"postgres url", "psql postgres://app:s3cretpass@db.internal:5432/app", "s3cretpass"},
		{"jwt", "curl -H 'Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U'", "eyJhbGci"},
		{"slack token", "export SLACK=xoxb-123456789012-abcdefghijkl", "xoxb-"},
		{"auth api key", "curl -H 'Authorization: ApiKey abc123secret' https://x", "abc123secret"},
		{"query token", "curl 'https://api.example.com/v1?token=abc123def456&x=1'", "abc123def456"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, changed := Scrub(c.in)
			if !changed {
				t.Fatalf("expected a scrub, got unchanged %q", out)
			}
			if strings.Contains(out, c.leak) {
				t.Fatalf("secret leaked: %q", out)
			}
			if !strings.Contains(out, mask) {
				t.Fatalf("no mask marker in %q", out)
			}
		})
	}
}

func TestScrubMoreCredentialShapes(t *testing.T) {
	cases := []struct {
		name string
		in   string
		leak string
		rule string
	}{
		{"db pass", "export DB_PASS=hunter2", "hunter2", "pass-assignment"},
		{"mysql pwd", "export MYSQL_PWD=hunter2", "hunter2", "pass-assignment"},
		{"mysql compact", "mysql -phunter2 -u root app", "hunter2", "mysql-password"},
		{"mysqldump compact", "mysqldump -u root -psecret app", "secret", "mysql-password"},
		{"sshpass", "sshpass -p hunter2 ssh me@host", "hunter2", "sshpass-password"},
		{"docker login", "docker login -u me -p hunter2", "hunter2", "docker-password"},
		{"redis auth", "redis-cli -a hunter2 ping", "hunter2", "redis-password"},
		{"api key header", "curl -H 'X-Api-Key: abc123secret' https://x", "abc123secret", "credential-assignment"},
		{"private token header", "curl -H 'PRIVATE-TOKEN: abc123secret' https://x", "abc123secret", "credential-assignment"},
		{"curl long user", "curl --user me:hunter2 https://x", "hunter2", "curl-user"},
		{"curl long user equals", "curl --user=me:hunter2 https://x", "hunter2", "curl-user"},
		{"yaml password", "echo 'password: hunter2' > config.yml", "hunter2", "credential-assignment"},
		{"npm auth token", "npm config set //registry.npmjs.org/:_authToken=abc123def456", "abc123def456", "credential-assignment"},
		{"url token", "git clone https://abc123def456ghi789jkl@github.com/x/y", "abc123def456", "url-token"},
		{"stripe", "export STRIPE=sk_live_" + strings.Repeat("x", 24), "sk_live_", "stripe-key"},
		{"gitlab", "export GITLAB=glpat-abcdefghijklmnopqrst", "glpat-", "gitlab-token"},
		{"npm", "export NPM=npm_abcdefghijklmnopqrstuvwxyz", "npm_", "npm-token"},
		{"pg password", "export PGPASSWORD=hunter2", "hunter2", "credential-assignment"},
		{"ssh pass", "export SSHPASS=hunter2", "hunter2", "credential-assignment"},
		{"docker auth", `export DOCKER_AUTH_CONFIG='{"auth":"abc"}'`, `"auth"`, "credential-assignment"},
		{"composer auth", `export COMPOSER_AUTH='{"http-basic":{}}'`, `"http-basic"`, "credential-assignment"},
		{"rails secret key base", "export SECRET_KEY_BASE=abc123secret", "abc123secret", "credential-assignment"},
		{"openssl pass", "openssl enc -pass pass:hunter2 -in a -out b", "hunter2", "secret-flag"},
		{"aws cli secret", "aws configure set aws_secret_access_key abc123secret", "abc123secret", "aws-cli-secret"},
		{"lowercase compound key", "export aws_secret_access_key=abc123secret", "abc123secret", "credential-assignment"},
		{"uppercase bare key", "export KEY=abc123secret", "abc123secret", "bare-key-assignment"},
		{"slack webhook", "curl https://hooks.slack.com/services/T000/B000/abc123secret", "abc123secret", "slack-webhook"},
		{"discord webhook", "curl https://discord.com/api/webhooks/123456/abc123secret", "abc123secret", "discord-webhook"},
		{"telegram token", "curl https://api.telegram.org/bot12345678:abcdefghijklmnopqrstuvwxyz123456/getMe", "abcdefghijklmnopqrstuvwxyz123456", "telegram-bot-token"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := Inspect(c.in)
			if !r.Changed {
				t.Fatalf("expected a scrub, got unchanged %q", r.Cmd)
			}
			if strings.Contains(r.Cmd, c.leak) {
				t.Fatalf("secret leaked: %q", r.Cmd)
			}
			if !strings.Contains(r.Cmd, mask) {
				t.Fatalf("no mask marker in %q", r.Cmd)
			}
			found := false
			for _, name := range r.Rules {
				if name == c.rule {
					found = true
				}
			}
			if !found {
				t.Fatalf("rule %q did not fire, got %v", c.rule, r.Rules)
			}
		})
	}
}

func TestScrubLeavesNormalCommandsAlone(t *testing.T) {
	for _, cmd := range []string{
		"git status",
		"docker compose up -d",
		"go test ./... -race",
		"rg -n 'password' internal/",
		"ssh prod-1 systemctl status vespid",
		"git commit -m 'add password validation'",
		"kubectl create secret generic db",
		"export COMPASS=west",
		"export MONKEY=banana",
		"export PWD=/tmp",
		"export SSH_KEY_PATH=/home/me/.ssh/id_ed25519",
		"export API_KEY_FILE=/run/secrets/key",
		"export key=value",
		"ps := &projectScore{key: k, first: len(order)}",
	} {
		out, changed := Scrub(cmd)
		if changed || out != cmd {
			t.Errorf("scrubbed ordinary command: %q -> %q", cmd, out)
		}
	}
}

func TestScrubKeepsSecretNameAfterCreateSecret(t *testing.T) {
	in := "kubectl create secret generic db --from-literal=password=hunter2"
	out, changed := Scrub(in)
	if !changed {
		t.Fatal("expected the literal value to be scrubbed")
	}
	if !strings.Contains(out, "secret generic db") {
		t.Fatalf("masked ordinary words: %q", out)
	}
	if strings.Contains(out, "hunter2") {
		t.Fatalf("secret leaked: %q", out)
	}
}

func TestFindReturnsCredentialSpans(t *testing.T) {
	cases := []struct {
		in    string
		rule  string
		value string
	}{
		{"export AWS_SECRET_ACCESS_KEY=abc123secret", "credential-assignment", "abc123secret"},
		{"mysql -phunter2 -u root app", "mysql-password", "hunter2"},
		{"sshpass -p hunter2 ssh me@host", "sshpass-password", "hunter2"},
		{"curl --user me:hunter2 https://x", "curl-user", "hunter2"},
		{"openssl enc -pass pass:hunter2 -in a -out b", "secret-flag", "pass:hunter2"},
		{"curl 'https://x?token=abc123&x=1'", "query-secret", "abc123"},
		{"curl -H 'Authorization: Bearer ghp_abcdefghijklmnopqrstuvwxyz' https://x", "github-token", "ghp_abcdefghijklmnopqrstuvwxyz"},
	}
	for _, c := range cases {
		matches := Find(c.in)
		if len(matches) != 1 {
			t.Fatalf("%q: matches = %+v, want 1", c.in, matches)
		}
		if matches[0].Rule != c.rule || matches[0].Value != c.value {
			t.Fatalf("%q: match = %+v, want %s %q", c.in, matches[0], c.rule, c.value)
		}
		if c.in[matches[0].Start:matches[0].End] != c.value {
			t.Fatalf("%q: span does not point at the value: %+v", c.in, matches[0])
		}
	}
}

func TestInspectSeparatesNormalisationFromCredentials(t *testing.T) {
	long := Inspect(strings.Repeat("x", 4500))
	if !long.Changed || long.Sensitive {
		t.Fatalf("long command: changed=%v sensitive=%v rules=%v", long.Changed, long.Sensitive, long.Rules)
	}
	repeated := Inspect("[redacted] [redacted]")
	if !repeated.Changed || repeated.Sensitive {
		t.Fatalf("repeated mask: changed=%v sensitive=%v rules=%v", repeated.Changed, repeated.Sensitive, repeated.Rules)
	}
	secret := Inspect("export DB_PASS=hunter2")
	if !secret.Changed || !secret.Sensitive {
		t.Fatalf("secret assignment: changed=%v sensitive=%v rules=%v", secret.Changed, secret.Sensitive, secret.Rules)
	}
}

func TestFindSkipsPrivateKeyValue(t *testing.T) {
	if matches := Find("-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----"); len(matches) != 0 {
		t.Fatalf("private key exposed as a value: %+v", matches)
	}
}

func TestScrubIdempotent(t *testing.T) {
	in := "curl -H 'Authorization: Bearer abcdefghijklmnop' https://x"
	once, _ := Scrub(in)
	twice, changed := Scrub(once)
	if changed || twice != once {
		t.Fatalf("second pass changed output: %q -> %q", once, twice)
	}
}
