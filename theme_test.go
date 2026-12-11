package main

import (
	"testing"

	"github.com/devinatencio/histdx/internal/config"
	"github.com/devinatencio/histdx/internal/tui"
)

func TestThemeFromConfig(t *testing.T) {
	t.Setenv("HISTDX_CONFIG_DIR", t.TempDir())
	if got := themeFromConfig(); got != tui.ThemeAuto {
		t.Fatalf("empty config = %v, want auto", got)
	}
	if err := config.Save(config.Config{Theme: "light"}); err != nil {
		t.Fatal(err)
	}
	if got := themeFromConfig(); got != tui.ThemeLight {
		t.Fatalf("saved config = %v, want light", got)
	}
}

func TestRunThemeSaves(t *testing.T) {
	old := themeMode
	defer func() { themeMode = old }()
	t.Setenv("HISTDX_CONFIG_DIR", t.TempDir())
	t.Setenv("HISTDX_THEME", "")
	runTheme([]string{"mono"})
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Theme != "mono" {
		t.Fatalf("saved theme = %q", cfg.Theme)
	}
}

func TestParseThemeFlagAndEnv(t *testing.T) {
	old := themeMode
	defer func() { themeMode = old }()

	t.Setenv("HISTDX_THEME", "")
	themeMode = tui.ThemeAuto
	rest, _ := parseFlags([]string{"version"})
	if themeMode != tui.ThemeAuto || len(rest) != 1 || rest[0] != "version" {
		t.Fatalf("default theme/flags = %v %v", themeMode, rest)
	}

	themeMode = tui.ThemeAuto
	rest, _ = parseFlags([]string{"--theme", "light", "version"})
	if themeMode != tui.ThemeLight || len(rest) != 1 || rest[0] != "version" {
		t.Fatalf("--theme light = %v %v", themeMode, rest)
	}

	themeMode = tui.ThemeAuto
	rest, _ = parseFlags([]string{"--theme=mono", "version"})
	if themeMode != tui.ThemeMono || len(rest) != 1 || rest[0] != "version" {
		t.Fatalf("--theme=mono = %v %v", themeMode, rest)
	}

	t.Setenv("HISTDX_THEME", "dark")
	themeMode = tui.ThemeAuto
	rest, _ = parseFlags([]string{"version"})
	if themeMode != tui.ThemeDark || len(rest) != 1 || rest[0] != "version" {
		t.Fatalf("HISTDX_THEME dark = %v %v", themeMode, rest)
	}

	// The explicit flag wins over the environment.
	themeMode = tui.ThemeAuto
	rest, _ = parseFlags([]string{"--theme", "light", "version"})
	if themeMode != tui.ThemeLight || len(rest) != 1 || rest[0] != "version" {
		t.Fatalf("flag over env = %v %v", themeMode, rest)
	}
}
