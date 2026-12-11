package main

import (
	"strings"
	"testing"
	"time"
)

func TestServiceTemplates(t *testing.T) {
	plist := launchdPlist("/opt/homebrew/bin/histdx", 15*time.Minute)
	for _, want := range []string{
		"dev.devinatencio.histdx",
		"<string>/opt/homebrew/bin/histdx</string>",
		"<string>import</string>",
		"<string>--quiet</string>",
		"<integer>900</integer>",
		"histdx.log",
	} {
		if !strings.Contains(plist, want) {
			t.Fatalf("plist missing %q:\n%s", want, plist)
		}
	}

	unit := systemdUnit("/usr/bin/histdx")
	if !strings.Contains(unit, "ExecStart=/usr/bin/histdx import --quiet") {
		t.Fatalf("unit missing ExecStart:\n%s", unit)
	}
	timer := systemdTimer(15 * time.Minute)
	for _, want := range []string{"OnUnitActiveSec=15min", "Persistent=true", "WantedBy=timers.target"} {
		if !strings.Contains(timer, want) {
			t.Fatalf("timer missing %q:\n%s", want, timer)
		}
	}
	if got := systemdDuration(90 * time.Second); got != "90s" {
		t.Fatalf("systemdDuration = %q", got)
	}
	if got := systemdDuration(2 * time.Hour); got != "2h" {
		t.Fatalf("systemdDuration = %q", got)
	}
}

func TestParseServiceInterval(t *testing.T) {
	if got := parseServiceInterval("15m"); got != 15*time.Minute {
		t.Fatalf("interval = %v", got)
	}
	if got := parseServiceInterval("1h30m"); got != 90*time.Minute {
		t.Fatalf("interval = %v", got)
	}
}
