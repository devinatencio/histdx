package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShellConfigBash(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/bash")
	rc := filepath.Join(home, ".bashrc")
	body := "HISTSIZE=1000\nHISTFILESIZE=5000\nshopt -s histappend\nHISTTIMEFORMAT='%s'\n"
	if err := os.WriteFile(rc, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	z := shellConfig()
	if z.shell != "bash" {
		t.Fatalf("shell = %q", z.shell)
	}
	if z.file != rc {
		t.Fatalf("file = %q, want %q", z.file, rc)
	}
	if z.histSize != 1000 || z.fileSize != 5000 {
		t.Fatalf("limits = %d/%d", z.histSize, z.fileSize)
	}
	if !z.append || !z.timestamps {
		t.Fatalf("append=%v timestamps=%v", z.append, z.timestamps)
	}
}

func TestShellConfigBashWithoutTimestamps(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/bash")
	if err := os.WriteFile(filepath.Join(home, ".bashrc"), []byte("HISTSIZE=500\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	z := shellConfig()
	if z.timestamps {
		t.Fatal("HISTTIMEFORMAT absent but timestamps reported on")
	}
	if z.append {
		t.Fatal("histappend absent but append reported on")
	}
}

func TestShellConfigZsh(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/zsh")
	t.Setenv("ZDOTDIR", "")
	body := "HISTSIZE=50000\nSAVEHIST=10000\nsetopt EXTENDED_HISTORY SHARE_HISTORY\n"
	if err := os.WriteFile(filepath.Join(home, ".zshrc"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	z := shellConfig()
	if z.shell != "zsh" {
		t.Fatalf("shell = %q", z.shell)
	}
	if z.histSize != 50000 || z.fileSize != 10000 {
		t.Fatalf("limits = %d/%d", z.histSize, z.fileSize)
	}
	if !z.append || !z.timestamps {
		t.Fatalf("append=%v timestamps=%v", z.append, z.timestamps)
	}
}
