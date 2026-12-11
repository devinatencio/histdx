package store

import "database/sql"

// ScrubVersionKey stores the redaction rule version that last scanned the
// database. `histdx doctor` uses it to suggest a fresh scan after rules change.
const ScrubVersionKey = "scrub_redact_version"

// TextHit is one stored string that a scrub callback changed.
type TextHit struct {
	Kind   string // event, label, guide, guide step, guide draft, draft step
	Field  string // cmd, signature, template, note
	ID     int64
	Pos    int // draft-step position; zero for rows with a normal id
	Source string
	TS     int64
	Before string
	After  string
}

// ScrubStats reports what a ScrubText pass looked at and changed.
type ScrubStats struct {
	Scanned int
	Changed int
	Dropped int
	Skipped int
}

type guideNoteRow struct {
	ID     int64
	Note   string
	Source string
	TS     int64
}

type guideStepRow struct {
	ID      int64
	GuideID int64
	Cmd     string
	Note    string
	TS      int64
}

type draftRow struct {
	ID   int64
	Note string
}

type draftStepRow struct {
	DraftID int64
	Pos     int
	Cmd     string
	Note    string
	TS      int64
}

// ScrubText scans every user-visible text field with the callback and, when
// apply is true, rewrites the changed values. Event commands are re-keyed so
// re-imports stay idempotent; two commands that collapse to the same masked
// value are deduplicated. Label signatures that collide are left alone and
// counted as skipped rather than silently merging labels.
func (d *DB) ScrubText(scrub func(string) (string, bool), apply bool) ([]TextHit, ScrubStats, error) {
	var hits []TextHit
	var stats ScrubStats

	check := func(kind, field string, id int64, pos int, source string, ts int64, value string) {
		stats.Scanned++
		after, changed := scrub(value)
		if !changed {
			return
		}
		stats.Changed++
		hits = append(hits, TextHit{
			Kind: kind, Field: field, ID: id, Pos: pos,
			Source: source, TS: ts, Before: value, After: after,
		})
	}

	events, err := d.Load()
	if err != nil {
		return nil, stats, err
	}
	for _, e := range events {
		check("event", "cmd", e.ID, 0, e.Source, e.TS, e.Cmd)
	}

	labels, err := d.Labels()
	if err != nil {
		return nil, stats, err
	}
	for _, l := range labels {
		check("label", "signature", l.ID, 0, "label", l.CreatedAt, l.Signature)
		check("label", "template", l.ID, 0, "label", l.CreatedAt, l.Template)
	}

	guides, err := d.guideNotes()
	if err != nil {
		return nil, stats, err
	}
	for _, g := range guides {
		check("guide", "note", g.ID, 0, g.Source, g.TS, g.Note)
	}

	steps, err := d.guideStepTexts()
	if err != nil {
		return nil, stats, err
	}
	for _, s := range steps {
		check("guide step", "cmd", s.ID, 0, "guide", s.TS, s.Cmd)
		check("guide step", "note", s.ID, 0, "guide", s.TS, s.Note)
	}

	drafts, err := d.draftTexts()
	if err != nil {
		return nil, stats, err
	}
	for _, g := range drafts {
		check("guide draft", "note", g.ID, 0, "draft", 0, g.Note)
	}

	draftSteps, err := d.draftStepTexts()
	if err != nil {
		return nil, stats, err
	}
	for _, s := range draftSteps {
		check("draft step", "cmd", s.DraftID, s.Pos, "draft", s.TS, s.Cmd)
		check("draft step", "note", s.DraftID, s.Pos, "draft", s.TS, s.Note)
	}

	if !apply || stats.Changed == 0 {
		return hits, stats, nil
	}

	// Removed values should not linger in free pages. This is best effort:
	// VACUUM plus disk encryption are the real controls.
	if _, err := d.sql.Exec(`PRAGMA secure_delete = ON`); err == nil {
		defer func() { _, _ = d.sql.Exec(`PRAGMA secure_delete = OFF`) }()
	}

	byID := make(map[int64]Event, len(events))
	for _, e := range events {
		byID[e.ID] = e
	}

	tx, err := d.sql.Begin()
	if err != nil {
		return nil, stats, err
	}
	defer tx.Rollback()

	for _, h := range hits {
		switch h.Kind {
		case "event":
			e := byID[h.ID]
			e.Cmd = h.After
			e.Redacted = true
			if e.Approx && e.ApproxOcc == 0 {
				// Rows written before approx_occ was stored have an occurrence
				// encoded only in the old dedupe hash. Leave it alone so two
				// repeats of the same masked command do not collapse into one.
				if _, err := tx.Exec(`UPDATE events SET cmd = ?, redacted = 1 WHERE id = ?`,
					e.Cmd, e.ID); err != nil {
					return nil, stats, err
				}
				continue
			}
			key := dedupeKey(e)
			var other int64
			err := tx.QueryRow(`SELECT id FROM events WHERE dedupe = ? AND id <> ?`, key, e.ID).Scan(&other)
			switch {
			case err == nil:
				// Two different secrets masked to the same visible command at
				// the same second. Keep the first and drop this duplicate.
				if _, err := tx.Exec(`DELETE FROM events WHERE id = ?`, e.ID); err != nil {
					return nil, stats, err
				}
				stats.Dropped++
				continue
			case err != sql.ErrNoRows:
				return nil, stats, err
			}
			if _, err := tx.Exec(`UPDATE events SET cmd = ?, redacted = 1, dedupe = ? WHERE id = ?`,
				e.Cmd, key, e.ID); err != nil {
				return nil, stats, err
			}
		case "label":
			if h.Field == "signature" {
				var other int64
				err := tx.QueryRow(`SELECT id FROM labels WHERE signature = ? AND id <> ?`,
					h.After, h.ID).Scan(&other)
				switch {
				case err == nil:
					stats.Skipped++
					continue
				case err != sql.ErrNoRows:
					return nil, stats, err
				}
			}
			col := "template"
			if h.Field == "signature" {
				col = "signature"
			}
			if _, err := tx.Exec(`UPDATE labels SET `+col+` = ? WHERE id = ?`, h.After, h.ID); err != nil {
				return nil, stats, err
			}
		case "guide":
			if _, err := tx.Exec(`UPDATE guides SET note = ? WHERE id = ?`, h.After, h.ID); err != nil {
				return nil, stats, err
			}
		case "guide step":
			col := "cmd"
			if h.Field == "note" {
				col = "note"
			}
			if _, err := tx.Exec(`UPDATE guide_steps SET `+col+` = ? WHERE id = ?`, h.After, h.ID); err != nil {
				return nil, stats, err
			}
		case "guide draft":
			if _, err := tx.Exec(`UPDATE guide_drafts SET note = ? WHERE id = ?`, h.After, h.ID); err != nil {
				return nil, stats, err
			}
		case "draft step":
			col := "cmd"
			if h.Field == "note" {
				col = "note"
			}
			if _, err := tx.Exec(`UPDATE guide_draft_steps SET `+col+` = ? WHERE draft_id = ? AND pos = ?`,
				h.After, h.ID, h.Pos); err != nil {
				return nil, stats, err
			}
		}
	}
	return hits, stats, tx.Commit()
}

func (d *DB) guideNotes() ([]guideNoteRow, error) {
	rows, err := d.sql.Query(`SELECT id, note, source, start_ts FROM guides`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []guideNoteRow
	for rows.Next() {
		var g guideNoteRow
		if err := rows.Scan(&g.ID, &g.Note, &g.Source, &g.TS); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (d *DB) guideStepTexts() ([]guideStepRow, error) {
	rows, err := d.sql.Query(`SELECT id, guide_id, cmd, note, ts FROM guide_steps`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []guideStepRow
	for rows.Next() {
		var s guideStepRow
		if err := rows.Scan(&s.ID, &s.GuideID, &s.Cmd, &s.Note, &s.TS); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (d *DB) draftTexts() ([]draftRow, error) {
	rows, err := d.sql.Query(`SELECT id, note FROM guide_drafts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []draftRow
	for rows.Next() {
		var g draftRow
		if err := rows.Scan(&g.ID, &g.Note); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (d *DB) draftStepTexts() ([]draftStepRow, error) {
	rows, err := d.sql.Query(`SELECT draft_id, pos, cmd, note, ts FROM guide_draft_steps`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []draftStepRow
	for rows.Next() {
		var s draftStepRow
		if err := rows.Scan(&s.DraftID, &s.Pos, &s.Cmd, &s.Note, &s.TS); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
