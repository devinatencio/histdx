package store

import "testing"

func TestDraftRoundTrip(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	d, err := db.Draft()
	if err != nil || d != nil {
		t.Fatalf("empty draft = %+v, %v", d, err)
	}
	if err := db.SaveDraft(GuideDraft{Name: "Install Postgres", Note: "note", StartTS: 100}); err != nil {
		t.Fatal(err)
	}
	d, err = db.Draft()
	if err != nil || d == nil {
		t.Fatalf("draft = %+v, %v", d, err)
	}
	if d.Name != "Install Postgres" || d.Note != "note" || d.StartTS != 100 {
		t.Fatalf("draft = %+v", d)
	}

	d.EndTS = 200
	d.Steps = []GuideDraftStep{
		{GuideStep: GuideStep{Cmd: "brew install postgresql@17", CWD: "/tmp/app"}, Included: true},
		{GuideStep: GuideStep{Cmd: "ls", Note: "noise"}, Included: false},
	}
	if err := db.SaveDraft(*d); err != nil {
		t.Fatal(err)
	}
	got, err := db.Draft()
	if err != nil || got == nil {
		t.Fatalf("draft after save = %+v, %v", got, err)
	}
	if got.EndTS != 200 || len(got.Steps) != 2 {
		t.Fatalf("draft = %+v", got)
	}
	if !got.Steps[0].Included || got.Steps[1].Included || got.Steps[1].Note != "noise" {
		t.Fatalf("steps = %+v", got.Steps)
	}

	// SaveDraft replaces rather than appends.
	got.Steps = got.Steps[:1]
	if err := db.SaveDraft(*got); err != nil {
		t.Fatal(err)
	}
	again, _ := db.Draft()
	if again == nil || len(again.Steps) != 1 {
		t.Fatalf("after replace = %+v", again)
	}

	if err := db.ClearDraft(); err != nil {
		t.Fatal(err)
	}
	if d, _ := db.Draft(); d != nil {
		t.Fatalf("draft survived clear: %+v", d)
	}
}

func TestDraftValidation(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveDraft(GuideDraft{Name: "  ", StartTS: 1}); err == nil {
		t.Fatal("empty name accepted")
	}
	if err := db.SaveDraft(GuideDraft{Name: "x"}); err == nil {
		t.Fatal("missing start accepted")
	}
}
