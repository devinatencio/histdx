// Package runs records commands that histdx itself executed.
package runs

import (
	"os"
	"time"

	"github.com/devinatencio/histdx/internal/redact"
	"github.com/devinatencio/histdx/internal/store"
)

// Record stores one command launched by histdx. The command is redacted before
// insertion, exactly like shell-captured and imported commands.
func Record(db *store.DB, cmd, cwd string, start time.Time, exit int) error {
	if cmd == "" {
		return nil
	}
	if start.IsZero() {
		start = time.Now()
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	clean, changed := redact.Scrub(cmd)
	if exit < 0 || exit > 255 {
		exit = -1
	}
	dur := time.Since(start).Milliseconds()
	if dur < 0 {
		dur = 0
	}
	host, _ := os.Hostname()
	_, err := db.Insert([]store.Event{{
		TS:         start.Unix(),
		Cmd:        clean,
		CWD:        cwd,
		Exit:       exit,
		DurationMS: dur,
		Host:       host,
		Source:     "histdx",
		Redacted:   changed,
	}})
	return err
}
