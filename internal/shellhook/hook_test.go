package shellhook

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devinatencio/histdx/internal/capture"
)

func TestZshBlockIsParseable(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh not available")
	}
	path := filepath.Join(t.TempDir(), "block.zsh")
	if err := os.WriteFile(path, []byte(ZshBlock("/tmp/histdx", true, false, "histdx")), 0o600); err != nil {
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
	block := ZshBlock(dir, true, false, "histdx")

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

func TestInstallReplacesLegacyBlock(t *testing.T) {
	dir := t.TempDir()
	rc := filepath.Join(dir, ".zshrc")
	legacy := legacyBeginMarker + "\n__hist_pick() { : }\n" + legacyEndMarker + "\n"
	if err := os.WriteFile(rc, []byte("export FOO=1\n"+legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	if !LegacyInstalled(rc) {
		t.Fatal("legacy block not detected")
	}
	if _, err := Install(rc, ZshBlock(dir, false, false, "histdx")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(rc)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), legacyBeginMarker) {
		t.Fatal("legacy block survived install")
	}
	if LegacyInstalled(rc) {
		t.Fatal("LegacyInstalled() = true after install")
	}
	if !strings.Contains(string(data), "export FOO=1") {
		t.Fatal("user config was lost")
	}
	if !Installed(rc) {
		t.Fatal("new block missing")
	}
}

func TestInstallCreatesMissingFile(t *testing.T) {
	rc := filepath.Join(t.TempDir(), ".zshrc")
	if _, err := Install(rc, ZshBlock("/tmp/histdx", false, false, "histdx")); err != nil {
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
	if err := os.WriteFile(blockFile, []byte(ZshBlock(dir, false, false, "histdx")), 0o600); err != nil {
		t.Fatal(err)
	}

	script := `
HISTDX_DATA_DIR=` + shellQuote(dir) + `
source ` + shellQuote(blockFile) + `
cd ` + shellQuote(work) + `
__histdx_preexec 'echo hello'$'\t''world'$'\n''echo two'
( exit 7 )
__histdx_precmd
# Leading space means "do not record this one".
__histdx_preexec ' secret command'
__histdx_precmd
# histdx itself is not history, however it is invoked.
__histdx_preexec 'histdx import'
__histdx_precmd
__histdx_preexec './histdx run demo'
__histdx_precmd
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
	block := ZshBlock("/tmp/histdx", false, true, "/opt/histdx")
	for _, want := range []string{
		"__histdx_pick",
		`command histdx pick --query "$BUFFER"`,
		"zle reset-prompt",
		"bindkey '^[[A'",
		"bindkey '^R'",
		"/opt/histdx",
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

func TestZshBlockInsertKey(t *testing.T) {
	block := ZshBlockWithKey("/tmp/histdx", false, false, "^X^P", "/opt/histdx")
	for _, want := range []string{
		"__histdx_pick",
		`bindkey '^X^P' __histdx_pick`,
		"zle reset-prompt",
	} {
		if !strings.Contains(block, want) {
			t.Fatalf("insert-key block missing %q", want)
		}
	}
	for _, unwanted := range []string{"bindkey '^[[A'", `bindkey '^R'`} {
		if strings.Contains(block, unwanted) {
			t.Fatalf("insert-key block unexpectedly binds %q", unwanted)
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

	both := ZshBlockWithKey("/tmp/histdx", false, true, "^X^P", "/opt/histdx")
	for _, want := range []string{`bindkey '^[[A'`, `bindkey '^R'`, `bindkey '^X^P'`} {
		if !strings.Contains(both, want) {
			t.Fatalf("combined block missing %q", want)
		}
	}
}

func TestValidInsertKey(t *testing.T) {
	for _, key := range []string{"^X^P", "^X^R", "^[", "^?", "^[[A", "^R"} {
		if !ValidInsertKey(key) {
			t.Errorf("ValidInsertKey(%q) = false", key)
		}
	}
	for _, key := range []string{"", "X^P", "^X P", "^X'; rm -rf /", "^X$P", "^X\nP"} {
		if ValidInsertKey(key) {
			t.Errorf("ValidInsertKey(%q) = true", key)
		}
	}
}

func TestZshBlockWithoutKeys(t *testing.T) {
	block := ZshBlock("/tmp/histdx", false, false, "histdx")
	if strings.Contains(block, "__histdx_pick") {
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
	if _, err := Install(rc, ZshBlock(dir, false, true, "/opt/histdx")); err != nil {
		t.Fatal(err)
	}
	if !KeysInstalled(rc) {
		t.Fatal("keys not detected after install")
	}
	// Replacing with a keyless block removes the bindings.
	if _, err := Install(rc, ZshBlock(dir, false, false, "/opt/histdx")); err != nil {
		t.Fatal(err)
	}
	if KeysInstalled(rc) {
		t.Fatal("keys survived a keyless reinstall")
	}
}
