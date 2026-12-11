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

func TestScrubLeavesNormalCommandsAlone(t *testing.T) {
	for _, cmd := range []string{
		"git status",
		"docker compose up -d",
		"go test ./... -race",
		"rg -n 'password' internal/",
		"ssh prod-1 systemctl status vespid",
	} {
		out, changed := Scrub(cmd)
		if changed || out != cmd {
			t.Errorf("scrubbed ordinary command: %q -> %q", cmd, out)
		}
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
