package shellhook

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"hist/internal/capture"
)

func TestZshBlockIsParseable(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not available")
	}
	path := filepath.Join(t.TempDir(), "block.zsh")
	if err := os.WriteFile(path, []byte(ZshBlock("/tmp/hist", true, false, "hist")), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(zsh, "-n", path).CombinedOutput(); err != nil {
		t.Fatalf("zsh -n failed: %v\n%s", err, out)
	}
}

func TestInstallIsIdempotentAndPreservesUserConfig(t *testing.T) {
	dir := t.TempDir()
	rc := filepath.Join(dir, ".zshrc")
	if err := os.WriteFile(rc, []byte("export FOO=1\nalias gs='git status'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	block := ZshBlock(dir, true, false, "hist")

	backup, err := Install(rc, block)
	if err != nil {
		t.Fatal(err)
	}
	if backup == "" {
		t.Fatal("no backup path returned")
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("backup missing: %v", err)
	}

	// Installing again must replace, not stack.
	if _, err := Install(rc, block); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(rc)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(data), beginMarker); got != 1 {
		t.Fatalf("found %d blocks, want 1", got)
	}
	if !strings.Contains(string(data), "export FOO=1") || !strings.Contains(string(data), "alias gs=") {
		t.Fatal("user config was lost")
	}

	if !Installed(rc) {
		t.Fatal("Installed() = false after install")
	}

	// Uninstall removes only the block.
	if _, err := Uninstall(rc); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(rc)
	if strings.Contains(string(data), beginMarker) || strings.Contains(string(data), endMarker) {
		t.Fatal("markers survived uninstall")
	}
	if !strings.Contains(string(data), "alias gs=") {
		t.Fatal("user config was lost on uninstall")
	}
	if Installed(rc) {
		t.Fatal("Installed() = true after uninstall")
	}
}

func TestInstallCreatesMissingFile(t *testing.T) {
	rc := filepath.Join(t.TempDir(), ".zshrc")
	if _, err := Install(rc, ZshBlock("/tmp/hist", false, false, "hist")); err != nil {
		t.Fatal(err)
	}
	if !Installed(rc) {
		t.Fatal("block not written")
	}
}

// TestZshHookCaptures sources the real block in a real zsh, fires the hooks,
// and asserts the spool line parses back into the right record. This is the
// contract between shell code and Go code.
func TestZshHookCaptures(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not available")
	}
	dir := t.TempDir()
	work := filepath.Join(dir, "project")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	blockFile := filepath.Join(dir, "block.zsh")
	if err := os.WriteFile(blockFile, []byte(ZshBlock(dir, false, false, "hist")), 0o600); err != nil {
		t.Fatal(err)
	}

	script := `
HIST_DATA_DIR=` + shellQuote(dir) + `
source ` + shellQuote(blockFile) + `
cd ` + shellQuote(work) + `
__hist_preexec 'echo hello'$'\t''world'$'\n''echo two'
( exit 7 )
__hist_precmd
# Leading space means "do not record this one".
__hist_preexec ' secret command'
__hist_precmd
# hist itself is not history, however it is invoked.
__hist_preexec 'hist import'
__hist_precmd
__hist_preexec './hist run demo'
__hist_precmd
`
	if out, err := exec.Command(zsh, "-f", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("zsh failed: %v\n%s", err, out)
	}

	data, err := os.ReadFile(filepath.Join(dir, capture.FileName))
	if err != nil {
		t.Fatalf("spool not written: %v", err)
	}
	line := strings.TrimSpace(string(data))
	if line == "" {
		t.Fatal("spool is empty")
	}
	if got := strings.Count(line, "\n"); got != 0 {
		t.Fatalf("spool has %d raw newlines; records must stay one line: %q", got, line)
	}
	r, ok := capture.ParseLine(line)
	if !ok {
		t.Fatalf("hook wrote an unparseable line: %q", line)
	}
	if r.Cmd != "echo hello\tworld\necho two" {
		t.Fatalf("cmd = %q, want tabs and newlines preserved through escaping", r.Cmd)
	}
	if r.Exit != 7 {
		t.Fatalf("exit = %d, want 7", r.Exit)
	}
	if r.CWD != work {
		t.Fatalf("cwd = %q, want %q", r.CWD, work)
	}
	if r.TS == 0 {
		t.Fatal("timestamp not recorded")
	}
	if r.DurationMS < 0 {
		t.Fatal("duration not recorded")
	}
}

func TestDetectReturnsSomething(t *testing.T) {
	t.Setenv("SHELL", "/bin/zsh")
	t.Setenv("HOME", t.TempDir())
	sh := Detect()
	if sh.Name != "zsh" {
		t.Fatalf("name = %q, want zsh", sh.Name)
	}
	if !strings.HasSuffix(sh.RC, ".zshrc") {
		t.Fatalf("rc = %q", sh.RC)
	}
	if !sh.Supported {
		t.Fatal("zsh should be supported")
	}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func TestDetectFallsBackToBash(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "")
	t.Setenv("ZDOTDIR", "")
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("HISTSIZE=1000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sh := Detect()
	if sh.Name != "bash" {
		t.Fatalf("name = %q, want bash", sh.Name)
	}
	if !strings.HasSuffix(sh.RC, ".bashrc") {
		t.Fatalf("rc = %q", sh.RC)
	}
}

func TestZshBlockKeys(t *testing.T) {
	block := ZshBlock("/tmp/hist", false, true, "/opt/hist")
	for _, want := range []string{
		"__hist_pick",
		`command hist pick --query "$BUFFER"`,
		"bindkey '^[[A'",
		"bindkey '^R'",
		"/opt/hist",
	} {
		if !strings.Contains(block, want) {
			t.Fatalf("key block missing %q", want)
		}
	}
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not available")
	}
	path := filepath.Join(t.TempDir(), "block.zsh")
	if err := os.WriteFile(path, []byte(block), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(zsh, "-n", path).CombinedOutput(); err != nil {
		t.Fatalf("zsh -n failed: %v\n%s", err, out)
	}
}

func TestZshBlockWithoutKeys(t *testing.T) {
	block := ZshBlock("/tmp/hist", false, false, "hist")
	if strings.Contains(block, "__hist_pick") {
		t.Fatal("keys installed without --keys")
	}
}

func TestKeysInstalled(t *testing.T) {
	dir := t.TempDir()
	rc := filepath.Join(dir, ".zshrc")
	if err := os.WriteFile(rc, []byte("export FOO=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if KeysInstalled(rc) {
		t.Fatal("keys reported before install")
	}
	if _, err := Install(rc, ZshBlock(dir, false, true, "/opt/hist")); err != nil {
		t.Fatal(err)
	}
	if !KeysInstalled(rc) {
		t.Fatal("keys not detected after install")
	}
	// Replacing with a keyless block removes the bindings.
	if _, err := Install(rc, ZshBlock(dir, false, false, "/opt/hist")); err != nil {
		t.Fatal(err)
	}
	if KeysInstalled(rc) {
		t.Fatal("keys survived a keyless reinstall")
	}
}
