package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const serviceLabel = "dev.devinatencio.histdx"

func runService(args []string) {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		serviceUsage()
		return
	}
	cmd := args[0]
	interval := 15 * time.Minute
	binOverride := ""
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case i == 0:
			// cmd, already captured
		case a == "--interval":
			if i+1 >= len(args) {
				fatal("--interval needs a duration")
			}
			i++
			interval = parseServiceInterval(args[i])
		case strings.HasPrefix(a, "--interval="):
			interval = parseServiceInterval(strings.TrimPrefix(a, "--interval="))
		case a == "--bin":
			if i+1 >= len(args) {
				fatal("--bin needs a path")
			}
			i++
			binOverride = args[i]
		case strings.HasPrefix(a, "--bin="):
			binOverride = strings.TrimPrefix(a, "--bin=")
		case a == "-h" || a == "--help":
			serviceUsage()
			return
		default:
			rest = append(rest, a)
		}
	}
	if len(rest) > 0 {
		fatal("unexpected argument %q", rest[0])
	}
	bin := serviceBinary(binOverride)

	switch cmd {
	case "install":
		installService(bin, interval)
	case "uninstall", "remove":
		uninstallService()
	case "status":
		serviceStatus()
	case "print":
		printService(bin, interval)
	default:
		fatal("unknown service command %q\n\n%s", cmd, serviceUsageText())
	}
}

func serviceUsage() { fmt.Print(serviceUsageText()) }

func serviceUsageText() string {
	return `usage: histdx service <command> [--interval 15m] [--bin PATH]

  install    install a background importer that runs every interval
  uninstall  stop and remove the background importer
  status     show whether it is installed and running
  print      print the platform service files; change nothing

macOS uses a launchd user agent. Linux uses a systemd --user timer.
The importer runs ` + "`histdx import --quiet`" + `, so flat history files,
Atuin and the hook spool are consumed regularly even when you do not
open the TUI.
`
}

func parseServiceInterval(s string) time.Duration {
	d, err := time.ParseDuration(strings.TrimSpace(s))
	if err != nil || d < time.Minute {
		fatal("--interval needs a duration of at least 1m (for example 15m or 3600s)")
	}
	return d
}

func serviceBinary(override string) string {
	if override != "" {
		if p, err := filepath.Abs(override); err == nil {
			return p
		}
		return override
	}
	if p, err := exec.LookPath("histdx"); err == nil {
		return p
	}
	if p, err := os.Executable(); err == nil {
		return p
	}
	return "histdx"
}

func installService(bin string, interval time.Duration) {
	switch runtime.GOOS {
	case "darwin":
		installLaunchd(bin, interval)
	case "linux":
		installSystemd(bin, interval)
	default:
		fatal("service install is not supported on %s; run `histdx import --quiet` from your scheduler", runtime.GOOS)
	}
}

func uninstallService() {
	switch runtime.GOOS {
	case "darwin":
		uninstallLaunchd()
	case "linux":
		uninstallSystemd()
	default:
		fatal("service uninstall is not supported on %s", runtime.GOOS)
	}
}

func serviceStatus() {
	switch runtime.GOOS {
	case "darwin":
		statusLaunchd()
	case "linux":
		statusSystemd()
	default:
		fatal("service status is not supported on %s", runtime.GOOS)
	}
}

func printService(bin string, interval time.Duration) {
	switch runtime.GOOS {
	case "darwin":
		fmt.Print(launchdPlist(bin, interval))
	case "linux":
		fmt.Print(systemdUnit(bin))
		fmt.Println()
		fmt.Print(systemdTimer(interval))
	default:
		fatal("service print is not supported on %s", runtime.GOOS)
	}
}

// ---------------------------------------------------------------- macOS

func launchdPlistPath() string {
	return filepath.Join(homeDir(), "Library", "LaunchAgents", serviceLabel+".plist")
}

func launchdLogPath() string {
	return filepath.Join(homeDir(), "Library", "Logs", "histdx.log")
}

func launchdPlist(bin string, interval time.Duration) string {
	secs := int(interval.Seconds())
	if secs < 60 {
		secs = 60
	}
	logPath := launchdLogPath()
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>` + serviceLabel + `</string>
  <key>ProgramArguments</key>
  <array>
    <string>` + xmlEscape(bin) + `</string>
    <string>import</string>
    <string>--quiet</string>
  </array>
  <key>StartInterval</key><integer>` + strconv.Itoa(secs) + `</integer>
  <key>RunAtLoad</key><true/>
  <key>ProcessType</key><string>Background</string>
  <key>StandardOutPath</key><string>` + xmlEscape(logPath) + `</string>
  <key>StandardErrorPath</key><string>` + xmlEscape(logPath) + `</string>
</dict>
</plist>
`
}

func installLaunchd(bin string, interval time.Duration) {
	if runtime.GOOS != "darwin" {
		fatal("launchd is macOS only")
	}
	path := launchdPlistPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		fatal("%v", err)
	}
	if err := os.MkdirAll(filepath.Dir(launchdLogPath()), 0o755); err != nil {
		fatal("%v", err)
	}
	if err := os.WriteFile(path, []byte(launchdPlist(bin, interval)), 0o644); err != nil {
		fatal("%v", err)
	}
	domain := "gui/" + strconv.Itoa(os.Getuid())
	_, _ = exec.Command("launchctl", "bootout", domain+"/"+serviceLabel).CombinedOutput()
	if out, err := exec.Command("launchctl", "bootstrap", domain, path).CombinedOutput(); err != nil {
		fatal("launchctl bootstrap: %v\n%s", err, strings.TrimSpace(string(out)))
	}
	_, _ = exec.Command("launchctl", "enable", domain+"/"+serviceLabel).CombinedOutput()
	_, _ = exec.Command("launchctl", "kickstart", "-k", domain+"/"+serviceLabel).CombinedOutput()
	fmt.Printf("%s %s\n", good("installed"), serviceLabel)
	fmt.Printf("  %-9s %s\n", "plist", shortPath(path))
	fmt.Printf("  %-9s %s\n", "interval", interval)
	fmt.Printf("  %-9s %s\n", "log", shortPath(launchdLogPath()))
	fmt.Println(dim("  runs `histdx import --quiet` in the background"))
}

func uninstallLaunchd() {
	domain := "gui/" + strconv.Itoa(os.Getuid())
	_, _ = exec.Command("launchctl", "bootout", domain+"/"+serviceLabel).CombinedOutput()
	path := launchdPlistPath()
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		fatal("%v", err)
	}
	fmt.Printf("%s %s\n", good("removed"), shortPath(path))
}

func statusLaunchd() {
	path := launchdPlistPath()
	if _, err := os.Stat(path); err != nil {
		fmt.Println("histdx background importer is not installed")
		fmt.Println(`  install: histdx service install`)
		return
	}
	domain := "gui/" + strconv.Itoa(os.Getuid())
	out, err := exec.Command("launchctl", "print", domain+"/"+serviceLabel).CombinedOutput()
	state := "installed, not loaded"
	if err == nil {
		state = "installed and loaded"
	}
	fmt.Printf("%s\n  %-9s %s\n  %-9s %s\n", state, "plist", shortPath(path), "log", shortPath(launchdLogPath()))
	if err != nil {
		fmt.Print(dim("  " + strings.TrimSpace(string(out)) + "\n"))
	}
}

// ---------------------------------------------------------------- Linux

func systemdDir() string {
	return filepath.Join(homeDir(), ".config", "systemd", "user")
}

func systemdUnitPath() string  { return filepath.Join(systemdDir(), "histdx.service") }
func systemdTimerPath() string { return filepath.Join(systemdDir(), "histdx.timer") }

func systemdUnit(bin string) string {
	return `[Unit]
Description=histdx background history import
Documentation=https://github.com/devinatencio/histdx

[Service]
Type=oneshot
ExecStart=` + bin + ` import --quiet
`
}

func systemdTimer(interval time.Duration) string {
	// systemd accepts durations like 15min and 1h.
	return `[Unit]
Description=Run histdx history import periodically

[Timer]
OnBootSec=2min
OnUnitActiveSec=` + systemdDuration(interval) + `
Persistent=true

[Install]
WantedBy=timers.target
`
}

func systemdDuration(d time.Duration) string {
	if d%time.Hour == 0 {
		return strconv.Itoa(int(d.Hours())) + "h"
	}
	if d%time.Minute == 0 {
		return strconv.Itoa(int(d.Minutes())) + "min"
	}
	return strconv.Itoa(int(d.Seconds())) + "s"
}

func installSystemd(bin string, interval time.Duration) {
	if _, err := exec.LookPath("systemctl"); err != nil {
		fatal("systemctl not found; add this to your crontab instead:\n  */15 * * * * %s import --quiet", bin)
	}
	if err := os.MkdirAll(systemdDir(), 0o755); err != nil {
		fatal("%v", err)
	}
	if err := os.WriteFile(systemdUnitPath(), []byte(systemdUnit(bin)), 0o644); err != nil {
		fatal("%v", err)
	}
	if err := os.WriteFile(systemdTimerPath(), []byte(systemdTimer(interval)), 0o644); err != nil {
		fatal("%v", err)
	}
	if out, err := exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput(); err != nil {
		fatal("systemctl --user daemon-reload: %v\n%s", err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("systemctl", "--user", "enable", "--now", "histdx.timer").CombinedOutput(); err != nil {
		fatal("systemctl --user enable --now histdx.timer: %v\n%s", err, strings.TrimSpace(string(out)))
	}
	// Run once now; the timer handles the rest.
	_, _ = exec.Command("systemctl", "--user", "start", "histdx.service").CombinedOutput()
	fmt.Printf("%s %s\n", good("installed"), "histdx.timer")
	fmt.Printf("  %-9s %s\n", "service", shortPath(systemdUnitPath()))
	fmt.Printf("  %-9s %s\n", "timer", shortPath(systemdTimerPath()))
	fmt.Printf("  %-9s %s\n", "interval", interval)
	fmt.Println(dim("  runs `histdx import --quiet` in the background"))
	fmt.Println(dim("  on a server without a user systemd session, use cron instead"))
}

func uninstallSystemd() {
	_, _ = exec.Command("systemctl", "--user", "disable", "--now", "histdx.timer").CombinedOutput()
	for _, p := range []string{systemdTimerPath(), systemdUnitPath()} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			fatal("%v", err)
		}
	}
	_, _ = exec.Command("systemctl", "--user", "daemon-reload").CombinedOutput()
	fmt.Println(good("removed"), "histdx.timer")
}

func statusSystemd() {
	_, err := os.Stat(systemdTimerPath())
	if err != nil {
		fmt.Println("histdx background importer is not installed")
		fmt.Println(`  install: histdx service install`)
		return
	}
	out, _ := exec.Command("systemctl", "--user", "is-active", "histdx.timer").Output()
	state := strings.TrimSpace(string(out))
	if state == "" {
		state = "unknown"
	}
	fmt.Printf("timer %s\n  %-9s %s\n  %-9s %s\n", state, "service", shortPath(systemdUnitPath()), "timer", shortPath(systemdTimerPath()))
	fmt.Println(dim("  if this is a server, keep the user session alive with: loginctl enable-linger $USER"))
}

// ---------------------------------------------------------------- helpers

func homeDir() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return h
}

func xmlEscape(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}
