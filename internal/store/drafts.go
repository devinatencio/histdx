package store

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// GuideDraftStep is one candidate command in an open guide. Included is false
// when the user has dropped it from the review; the row is kept so the choice
// survives leaving and resuming the review.
type GuideDraftStep struct {
	GuideStep
	Included bool
}

// GuideDraft is the single open guide. EndTS is 0 until the range is frozen
// (the first `guide save`); Steps is empty until then.
type GuideDraft struct {
	Name      string
	Note      string
	StartTS   int64
	EndTS     int64
	CreatedAt int64
	Steps     []GuideDraftStep
}

// Draft returns the open guide, or nil when none is open.
func (d *DB) Draft() (*GuideDraft, error) {
	var g GuideDraft
	err := d.sql.QueryRow(`SELECT name, note, start_ts, end_ts, created_at
		FROM guide_drafts WHERE id = 1`).
		Scan(&g.Name, &g.Note, &g.StartTS, &g.EndTS, &g.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := d.sql.Query(`SELECT cmd, cwd, exit, ts, note, optional, included
		FROM guide_draft_steps WHERE draft_id = 1 ORDER BY pos`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s GuideDraftStep
		var optional, included int
		if err := rows.Scan(&s.Cmd, &s.CWD, &s.Exit, &s.TS, &s.Note, &optional, &included); err != nil {
			return nil, err
		}
		s.Optional = optional == 1
		s.Included = included == 1
		g.Steps = append(g.Steps, s)
	}
	return &g, rows.Err()
}

// SaveDraft creates or updates the open guide and its candidate steps.
func (d *DB) SaveDraft(g GuideDraft) error {
	name := strings.TrimSpace(g.Name)
	if name == "" {
		return fmt.Errorf("guide name cannot be empty")
	}
	if g.StartTS <= 0 {
		return fmt.Errorf("guide start time is missing")
	}
	now := time.Now().Unix()
	if g.CreatedAt == 0 {
		g.CreatedAt = now
	}
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO guide_drafts (id, name, note, start_ts, end_ts, created_at)
		VALUES (1, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name, note = excluded.note,
			start_ts = excluded.start_ts, end_ts = excluded.end_ts`,
		name, g.Note, g.StartTS, g.EndTS, g.CreatedAt); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM guide_draft_steps WHERE draft_id = 1`); err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO guide_draft_steps
		(draft_id, pos, cmd, cwd, exit, ts, note, optional, included)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, s := range g.Steps {
		if _, err := stmt.Exec(i, s.Cmd, s.CWD, s.Exit, s.TS, s.Note, boolInt(s.Optional), boolInt(s.Included)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ClearDraft removes the open guide and its candidate steps.
func (d *DB) ClearDraft() error {
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM guide_draft_steps WHERE draft_id = 1`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM guide_drafts WHERE id = 1`); err != nil {
		return err
	}
	return tx.Commit()
}
