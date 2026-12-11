package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShellConfigKeepsFlagsFromBashrc(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/bash")
	t.Setenv("ZDOTDIR", "")

	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte(`
HISTTIMEFORMAT='%s'
HISTSIZE=200000
HISTFILESIZE=200000
shopt -s histappend
`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Login-shell files are read too; they must not reset what .bashrc set.
	if err := os.WriteFile(filepath.Join(home, ".bash_profile"), []byte("# no history settings\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".profile"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	z := shellConfig()
	if z.shell != "bash" {
		t.Fatalf("shell = %q", z.shell)
	}
	if !z.timestamps {
		t.Fatal("HISTTIMEFORMAT in .bashrc was lost")
	}
	if !z.append {
		t.Fatal("shopt -s histappend in .bashrc was lost")
	}
	if z.histSize != 200000 || z.fileSize != 200000 {
		t.Fatalf("limits = %d/%d", z.histSize, z.fileSize)
	}
}
