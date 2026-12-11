// Package config stores small user preferences separately from shell history.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Config is intentionally small. Add fields only when they are real settings.
type Config struct {
	Theme string `json:"theme,omitempty"`
}

// Dir returns the config directory, honouring HISTDX_CONFIG_DIR for tests and
// unusual setups. The normal location follows os.UserConfigDir.
func Dir() string {
	if v := os.Getenv("HISTDX_CONFIG_DIR"); v != "" {
		return v
	}
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		home, _ := os.UserHomeDir()
		d = filepath.Join(home, ".config")
	}
	return filepath.Join(d, "histdx")
}

// Path returns the config file location.
func Path() string { return filepath.Join(Dir(), "config.json") }

// Load reads the config. A missing file is not an error.
func Load() (Config, error) {
	b, err := os.ReadFile(Path())
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", Path(), err)
	}
	return c, nil
}

// Save writes the config atomically with mode 0600.
func Save(c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')

	dir := Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, Path()); err != nil {
		return err
	}
	return os.Chmod(Path(), 0o600)
}
