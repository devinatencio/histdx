package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/devinatencio/histdx/internal/store"
)

func draftFixture(t *testing.T) (*Model, *store.DB) {
	t.Helper()
	ix, db := guideIndex(t)
	now := time.Now().Unix()
	d := store.GuideDraft{
		Name:    "Install Postgres",
		Note:    "Local dev",
		StartTS: now - 3600,
		EndTS:   now,
		Steps: []store.GuideDraftStep{
			{GuideStep: store.GuideStep{Cmd: "brew install postgresql@17", CWD: "/tmp/app"}, Included: true},
			{GuideStep: store.GuideStep{Cmd: "createdb myapp", CWD: "/tmp/app", Exit: 1}, Included: true},
		},
	}
	if err := db.SaveDraft(d); err != nil {
		t.Fatal(err)
	}
	m := New(Options{Index: ix, Guides: db, StartDraft: true})
	return m, db
}

func TestDraftReviewSave(t *testing.T) {
	m, db := draftFixture(t)
	defer db.Close()
	if m.mode != ModeDraft || !m.draftOnly {
		t.Fatalf("mode = %v draftOnly=%v", m.mode, m.draftOnly)
	}
	// Drop the first step.
	m.keyDraft(" ")
	if d, _ := db.Draft(); d == nil || d.Steps[0].Included {
		t.Fatalf("drop was not persisted: %+v", d)
	}
	// Add a note to the remaining step.
	m.keyDraft("j")
	m.keyDraft("e")
	if m.draftForm == nil {
		t.Fatal("note form did not open")
	}
	m.draftForm.field = []rune("creates the app database")
	if _, _ = m.saveDraftForm(); m.mode != ModeDraft {
		t.Fatalf("mode after note = %v", m.mode)
	}
	if d, _ := db.Draft(); d == nil || d.Steps[1].Note != "creates the app database" {
		t.Fatalf("step note not persisted: %+v", d)
	}
	// Save the guide.
	if _, _ = m.keyDraft("s"); m.mode != ModeGuide {
		t.Fatalf("mode after save = %v (err %q)", m.mode, m.draftErr)
	}
	if m.guide == nil || len(m.guide.Steps) != 1 {
		t.Fatalf("guide = %+v", m.guide)
	}
	if m.guide.Steps[0].Cmd != "createdb myapp" || m.guide.Steps[0].Note != "creates the app database" {
		t.Fatalf("saved step = %+v", m.guide.Steps[0])
	}
	if _, err := db.Guide("Install Postgres"); err != nil {
		t.Fatalf("guide not in store: %v", err)
	}
	if d, _ := db.Draft(); d != nil {
		t.Fatalf("draft survived save: %+v", d)
	}
}

func TestDraftReviewDuplicateNeedsReplace(t *testing.T) {
	m, db := draftFixture(t)
	defer db.Close()
	if err := db.SaveGuide(store.Guide{
		Name: "Install Postgres", Source: "test",
		Steps: []store.GuideStep{{Cmd: "old"}},
	}, false); err != nil {
		t.Fatal(err)
	}
	m.keyDraft("s")
	if m.mode != ModeDraft || !strings.Contains(m.draftErr, "that name") {
		t.Fatalf("mode=%v err=%q", m.mode, m.draftErr)
	}
	m.keyDraft("ctrl+r")
	if m.mode != ModeGuide {
		t.Fatalf("mode after replace = %v (err %q)", m.mode, m.draftErr)
	}
	g, _ := db.Guide("Install Postgres")
	if len(g.Steps) != 2 {
		t.Fatalf("replace left %d steps", len(g.Steps))
	}
}

func TestDraftDiscard(t *testing.T) {
	m, db := draftFixture(t)
	defer db.Close()
	m.keyDraft("d")
	if m.mode != ModeConfirm {
		t.Fatalf("mode = %v, want confirm", m.mode)
	}
	m.keyConfirm("enter")
	if m.mode != ModeGuides {
		t.Fatalf("mode = %v, want guides", m.mode)
	}
	if d, _ := db.Draft(); d != nil {
		t.Fatalf("draft survived discard: %+v", d)
	}
	if _, err := db.Guide("Install Postgres"); err == nil {
		t.Fatal("discard saved a guide")
	}
}

func TestTimelineShowsOpenGuide(t *testing.T) {
	ix, db := guideIndex(t)
	defer db.Close()
	if err := db.SaveDraft(store.GuideDraft{Name: "Install Postgres", StartTS: time.Now().Add(-time.Hour).Unix()}); err != nil {
		t.Fatal(err)
	}
	m := New(Options{Index: ix, Guides: db})
	view := strings.Join(m.viewTimeline(), "\n")
	if !strings.Contains(view, "open guide: Install Postgres") {
		t.Fatalf("timeline missing draft notice:\n%s", view)
	}
	m.keyTimeline("b")
	if m.mode != ModeGuides {
		t.Fatalf("mode = %v", m.mode)
	}
	view = strings.Join(m.viewGuides(), "\n")
	if !strings.Contains(view, "OPEN") || !strings.Contains(view, "u review") {
		t.Fatalf("guides missing draft:\n%s", view)
	}
	m.keyGuides("u")
	if m.mode != ModeDraft {
		t.Fatalf("u did not open draft, mode = %v", m.mode)
	}
}
