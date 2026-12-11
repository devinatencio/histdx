package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/store"
)

func guideIndex(t *testing.T) (*analyze.Index, *store.DB) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-2 * time.Hour).Unix()
	evs := []store.Event{
		{TS: base, Cmd: "brew install postgresql@17", CWD: "/tmp/app", Exit: 0, Source: "test"},
		{TS: base + 60, Cmd: "brew services start postgresql@17", CWD: "/tmp/app", Exit: 0, Source: "test"},
		{TS: base + 120, Cmd: "histdx doctor", CWD: "/tmp/app", Exit: 0, Source: "test"},
		{TS: base + 180, Cmd: "createdb myapp", CWD: "/tmp/app", Exit: 1, Source: "test"},
	}
	for i := range evs {
		evs[i].ID = int64(i + 1)
	}
	if _, err := db.Insert(evs); err != nil {
		t.Fatal(err)
	}
	return analyze.Build(evs), db
}

func TestGuideFormSavesSessionAndShowsGuide(t *testing.T) {
	ix, db := guideIndex(t)
	defer db.Close()
	m := New(Options{Index: ix, Guides: db, Title: "histdx"})
	if len(ix.Sessions) == 0 {
		t.Fatal("no sessions in fixture")
	}
	m.openGuideForm(ix.Sessions[0])
	if m.mode != ModeGuideForm {
		t.Fatalf("mode = %v", m.mode)
	}
	m.guideForm.fields[0] = []rune("Install Postgres")
	m.guideForm.fields[1] = []rune("local dev")
	if _, _ = m.saveGuideForm(); m.mode != ModeGuide {
		t.Fatalf("mode after save = %v, err = %q", m.mode, m.guideForm.err)
	}
	if m.guide == nil || m.guide.Name != "Install Postgres" {
		t.Fatalf("guide = %+v", m.guide)
	}
	if len(m.guide.Steps) != 3 {
		t.Fatalf("steps = %+v, want the three non-histdx commands", m.guide.Steps)
	}
	if _, err := db.Guide("Install Postgres"); err != nil {
		t.Fatalf("guide not persisted: %v", err)
	}
	view := strings.Join(m.viewGuide(), "\n")
	for _, want := range []string{"Install Postgres", "brew install postgresql@17", "createdb myapp"} {
		if !strings.Contains(view, want) {
			t.Fatalf("view missing %q:\n%s", want, view)
		}
	}
}

func TestGuideDuplicateNameStaysInForm(t *testing.T) {
	ix, db := guideIndex(t)
	defer db.Close()
	if err := db.SaveGuide(store.Guide{Name: "Taken", Source: "test", Steps: []store.GuideStep{{Cmd: "ls"}}}, false); err != nil {
		t.Fatal(err)
	}
	m := New(Options{Index: ix, Guides: db})
	m.openGuideForm(ix.Sessions[0])
	m.guideForm.fields[0] = []rune("taken")
	if _, _ = m.saveGuideForm(); m.mode != ModeGuideForm {
		t.Fatalf("mode = %v, want form", m.mode)
	}
	if !strings.Contains(m.guideForm.err, "already exists") {
		t.Fatalf("err = %q", m.guideForm.err)
	}
}

func TestGuideListOpenAndDelete(t *testing.T) {
	ix, db := guideIndex(t)
	defer db.Close()
	if err := db.SaveGuide(store.Guide{
		Name: "Install Postgres", Note: "note", Source: "test",
		Steps: []store.GuideStep{{Cmd: "brew install postgresql@17", CWD: "/tmp/app"}},
	}, false); err != nil {
		t.Fatal(err)
	}
	m := New(Options{Index: ix, Guides: db})
	m.keyTimeline("b")
	if m.mode != ModeGuides {
		t.Fatalf("mode = %v, want guides", m.mode)
	}
	if len(m.guides) != 1 {
		t.Fatalf("guides = %+v", m.guides)
	}
	m.keyGuides("enter")
	if m.mode != ModeGuide || m.guide == nil || m.guide.Name != "Install Postgres" {
		t.Fatalf("opened guide = %+v, mode %v", m.guide, m.mode)
	}
	m.keyGuide("d")
	if m.mode != ModeConfirm {
		t.Fatalf("mode = %v, want confirm", m.mode)
	}
	m.keyConfirm("enter")
	if m.mode != ModeGuides {
		t.Fatalf("mode after delete = %v", m.mode)
	}
	if len(m.guides) != 0 {
		t.Fatalf("guides after delete = %+v", m.guides)
	}
	if _, err := db.Guide("Install Postgres"); err == nil {
		t.Fatal("guide still in store")
	}
}
