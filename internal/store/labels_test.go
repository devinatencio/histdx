package store

import (
	"testing"
)

func TestLabelsLifecycle(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := db.SaveLabel(Label{Name: "deploy", Signature: "docker compose up", Template: "docker compose up -d"}); err != nil {
		t.Fatal(err)
	}
	ls, err := db.Labels()
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 1 || ls[0].Name != "deploy" || ls[0].Signature != "docker compose up" {
		t.Fatalf("labels = %+v", ls)
	}
	if ls[0].CreatedAt == 0 {
		t.Fatal("created_at not set")
	}

	// Same signature updates in place, it does not duplicate.
	if err := db.SaveLabel(Label{Name: "deploy prod", Signature: "docker compose up", Template: "docker compose -f prod.yml up -d"}); err != nil {
		t.Fatal(err)
	}
	ls, _ = db.Labels()
	if len(ls) != 1 {
		t.Fatalf("upsert duplicated: %+v", ls)
	}
	if ls[0].Name != "deploy prod" || ls[0].Template != "docker compose -f prod.yml up -d" {
		t.Fatalf("upsert did not update: %+v", ls[0])
	}

	if err := db.DeleteLabel("docker compose up"); err != nil {
		t.Fatal(err)
	}
	ls, _ = db.Labels()
	if len(ls) != 0 {
		t.Fatalf("delete failed: %+v", ls)
	}
}

func TestLabelNamesAreUnique(t *testing.T) {
	db, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.SaveLabel(Label{Name: "deploy", Signature: "a", Template: "a"}); err != nil {
		t.Fatal(err)
	}
	err = db.SaveLabel(Label{Name: "deploy", Signature: "b", Template: "b"})
	if err == nil {
		t.Fatal("duplicate label name was accepted")
	}
}
