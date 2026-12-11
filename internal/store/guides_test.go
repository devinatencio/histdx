package store

import (
	"errors"
	"testing"
)

func TestGuidesRoundTrip(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	g := Guide{
		Name:    "Install Postgres",
		Note:    "Local dev server.\nRemember the service name.",
		Source:  "session",
		StartTS: 100,
		EndTS:   200,
		Steps: []GuideStep{
			{Cmd: "brew install postgresql@17", CWD: "/tmp/app", Exit: 0, TS: 100},
			{Cmd: "brew services start postgresql@17", CWD: "/tmp/app", Exit: 1, TS: 150, Note: "service"},
			{Cmd: "createdb myapp", CWD: "/tmp/app", Exit: 0, TS: 200, Optional: true},
		},
	}
	if err := db.SaveGuide(g, false); err != nil {
		t.Fatal(err)
	}

	got, err := db.Guide("install postgres")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != g.Name || got.Note != g.Note || got.Source != g.Source {
		t.Fatalf("guide = %+v", got)
	}
	if len(got.Steps) != 3 {
		t.Fatalf("steps = %d, want 3", len(got.Steps))
	}
	if got.Steps[1].Exit != 1 || got.Steps[1].Note != "service" {
		t.Fatalf("step 2 = %+v", got.Steps[1])
	}
	if !got.Steps[2].Optional {
		t.Fatal("optional flag lost")
	}
	if got.Steps[0].Cmd != "brew install postgresql@17" || got.Steps[2].Cmd != "createdb myapp" {
		t.Fatalf("step order lost: %+v", got.Steps)
	}

	list, err := db.Guides()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Steps != 3 {
		t.Fatalf("summaries = %+v", list)
	}

	// Duplicate name is rejected unless replacing.
	g.Steps = g.Steps[:1]
	if err := db.SaveGuide(g, false); !errors.Is(err, ErrGuideExists) {
		t.Fatalf("duplicate error = %v", err)
	}
	if err := db.SaveGuide(g, true); err != nil {
		t.Fatalf("replace: %v", err)
	}
	got, err = db.Guide(g.Name)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Steps) != 1 {
		t.Fatalf("replace left %d steps, want 1", len(got.Steps))
	}

	if err := db.DeleteGuide(g.Name); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Guide(g.Name); !errors.Is(err, ErrGuideNotFound) {
		t.Fatalf("after delete: %v", err)
	}
	if err := db.DeleteGuide(g.Name); !errors.Is(err, ErrGuideNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestSaveGuideRejectsEmpty(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveGuide(Guide{Name: "  "}, false); err == nil {
		t.Fatal("empty name accepted")
	}
	if err := db.SaveGuide(Guide{Name: "Empty"}, false); err == nil {
		t.Fatal("guide with no steps accepted")
	}
}
