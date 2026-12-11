package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Backup writes a consistent copy of the database to path and sets the copy to
// 0600. It refuses to overwrite an existing file.
func (d *DB) Backup(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("backup already exists: %s", path)
	} else if !os.IsNotExist(err) {
		return err
	}
	// VACUUM INTO needs a string literal, not a bound parameter on every
	// SQLite build. Escape single quotes in the path.
	q := `VACUUM INTO '` + strings.ReplaceAll(path, `'`, `''`) + `'`
	if _, err := d.sql.Exec(q); err != nil {
		return err
	}
	return os.Chmod(path, 0o600)
}

// Vacuum rebuilds the database file so deleted pages are not left behind. Disk
// encryption is still the final control for data that reaches the filesystem.
func (d *DB) Vacuum() error {
	_, err := d.sql.Exec(`VACUUM`)
	return err
}
