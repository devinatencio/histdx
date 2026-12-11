package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrGuideExists is returned when a guide name is already in use.
var ErrGuideExists = errors.New("guide already exists")

// ErrGuideNotFound is returned when no guide has the requested name.
var ErrGuideNotFound = errors.New("guide not found")

// GuideSummary is one row in the guide list.
type GuideSummary struct {
	ID        int64
	Name      string
	Note      string
	Source    string
	Steps     int
	StartTS   int64
	EndTS     int64
	CreatedAt int64
	UpdatedAt int64
}

// GuideStep is one command in a saved guide. Commands are copied rather than
// referenced, so a guide survives event cleanup and can be edited later.
type GuideStep struct {
	Cmd      string
	CWD      string
	Exit     int
	TS       int64
	Note     string
	Optional bool
}

// Guide is a named, ordered sequence of commands with notes.
type Guide struct {
	ID        int64
	Name      string
	Note      string
	Source    string
	StartTS   int64
	EndTS     int64
	CreatedAt int64
	UpdatedAt int64
	Steps     []GuideStep
}

// Guides returns every guide, most recently updated first.
func (d *DB) Guides() ([]GuideSummary, error) {
	rows, err := d.sql.Query(`SELECT g.id, g.name, g.note, g.source, g.start_ts, g.end_ts,
		g.created_at, g.updated_at,
		(SELECT COUNT(*) FROM guide_steps s WHERE s.guide_id = g.id)
		FROM guides g
		ORDER BY g.updated_at DESC, g.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GuideSummary
	for rows.Next() {
		var g GuideSummary
		if err := rows.Scan(&g.ID, &g.Name, &g.Note, &g.Source, &g.StartTS, &g.EndTS,
			&g.CreatedAt, &g.UpdatedAt, &g.Steps); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// Guide returns one guide and its steps, or ErrGuideNotFound.
func (d *DB) Guide(name string) (*Guide, error) {
	var g Guide
	err := d.sql.QueryRow(`SELECT id, name, note, source, start_ts, end_ts, created_at, updated_at
		FROM guides WHERE name = ? COLLATE NOCASE`, name).
		Scan(&g.ID, &g.Name, &g.Note, &g.Source, &g.StartTS, &g.EndTS, &g.CreatedAt, &g.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrGuideNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := d.sql.Query(`SELECT cmd, cwd, exit, ts, note, optional
		FROM guide_steps WHERE guide_id = ? ORDER BY pos, id`, g.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var s GuideStep
		var optional int
		if err := rows.Scan(&s.Cmd, &s.CWD, &s.Exit, &s.TS, &s.Note, &optional); err != nil {
			return nil, err
		}
		s.Optional = optional == 1
		g.Steps = append(g.Steps, s)
	}
	return &g, rows.Err()
}

// SaveGuide stores a guide and its steps. When replace is false a duplicate
// name returns ErrGuideExists; when true the existing guide is replaced.
func (d *DB) SaveGuide(g Guide, replace bool) error {
	name := strings.TrimSpace(g.Name)
	if name == "" {
		return fmt.Errorf("guide name cannot be empty")
	}
	if len(g.Steps) == 0 {
		return fmt.Errorf("guide has no steps")
	}
	now := time.Now().Unix()
	if g.CreatedAt == 0 {
		g.CreatedAt = now
	}
	g.UpdatedAt = now

	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var existing int64
	err = tx.QueryRow(`SELECT id FROM guides WHERE name = ? COLLATE NOCASE`, name).Scan(&existing)
	switch {
	case err == nil:
		if !replace {
			return ErrGuideExists
		}
		if _, err := tx.Exec(`DELETE FROM guide_steps WHERE guide_id = ?`, existing); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM guides WHERE id = ?`, existing); err != nil {
			return err
		}
	case err != sql.ErrNoRows:
		return err
	}

	res, err := tx.Exec(`INSERT INTO guides (name, note, source, start_ts, end_ts, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		name, g.Note, g.Source, g.StartTS, g.EndTS, g.CreatedAt, g.UpdatedAt)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	stmt, err := tx.Prepare(`INSERT INTO guide_steps (guide_id, pos, cmd, cwd, exit, ts, note, optional)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, s := range g.Steps {
		if _, err := stmt.Exec(id, i, s.Cmd, s.CWD, s.Exit, s.TS, s.Note, boolInt(s.Optional)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteGuide removes a guide by name and returns ErrGuideNotFound when it did
// not exist.
func (d *DB) DeleteGuide(name string) error {
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRow(`SELECT id FROM guides WHERE name = ? COLLATE NOCASE`, name).Scan(&id)
	if err == sql.ErrNoRows {
		return ErrGuideNotFound
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM guide_steps WHERE guide_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM guides WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}
