package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/devinatencio/histdx/internal/store"
)

func TestExportImportRoundTrip(t *testing.T) {
	src, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()

	if _, err := src.Insert([]store.Event{
		{TS: 1795304618, Cmd: "git status", CWD: "/tmp/a", Exit: 0, DurationMS: 12, Host: "mac", Source: "hook"},
		{TS: 1795304700, Cmd: "make build", CWD: "/tmp/a", Exit: 1, DurationMS: 900, Host: "mac", Source: "hook", Redacted: true},
	}); err != nil {
		t.Fatal(err)
	}
	if err := src.SaveLabel(store.Label{Name: "deploy", Signature: "docker compose up", Template: "docker compose up -d"}); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	counts, err := exportTo(src, &buf)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Events != 2 || counts.Labels != 1 {
		t.Fatalf("export counts = %+v", counts)
	}
	if !strings.Contains(buf.String(), `"type":"histdx-export"`) {
		t.Fatalf("missing header:\n%s", buf.String())
	}

	dst, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()

	got, skipped, err := importFrom(dst, bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if got.Events != 2 || got.Labels != 1 || skipped != 0 {
		t.Fatalf("import counts = %+v skipped=%d", got, skipped)
	}

	evs, err := dst.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 {
		t.Fatalf("loaded %d events", len(evs))
	}
	e := evs[0]
	if e.Cmd != "git status" || e.CWD != "/tmp/a" || e.Exit != 0 || e.DurationMS != 12 || e.Source != "hook" {
		t.Fatalf("event roundtrip lost fields: %+v", e)
	}
	if !evs[1].Redacted {
		t.Fatal("redacted flag lost")
	}
	ls, _ := dst.Labels()
	if len(ls) != 1 || ls[0].Name != "deploy" || ls[0].Template != "docker compose up -d" {
		t.Fatalf("labels = %+v", ls)
	}

	// Re-import: events dedupe, the label conflicts and is skipped.
	got, skipped, err = importFrom(dst, bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if got.Events != 0 || got.Labels != 0 || skipped != 1 {
		t.Fatalf("second import = %+v skipped=%d", got, skipped)
	}
}

func TestExportRescrubsLegacyRows(t *testing.T) {
	src, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if _, err := src.Insert([]store.Event{{
		TS: 1795304618, Cmd: "export DB_PASS=hunter2", CWD: "/tmp/a", Source: "zsh",
	}}); err != nil {
		t.Fatal(err)
	}
	if err := src.SaveLabel(store.Label{Name: "deploy", Signature: "export TOKEN=labelsecret", Template: "echo password: labelsecret"}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := exportTo(src, &buf); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "hunter2") || strings.Contains(buf.String(), "labelsecret") {
		t.Fatalf("export leaked a legacy secret:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "[redacted]") || !strings.Contains(buf.String(), `"redacted":true`) {
		t.Fatalf("export did not mark the scrubbed row:\n%s", buf.String())
	}
}

func TestImportRejectsBadHeader(t *testing.T) {
	db, _ := store.Open(":memory:")
	defer db.Close()

	if _, _, err := importFrom(db, strings.NewReader(`{"type":"event","ts":1,"cmd":"ls"}`)); err == nil {
		t.Fatal("import without a header should fail")
	}
	if _, _, err := importFrom(db, strings.NewReader(`{"type":"histdx-export","version":99}`)); err == nil {
		t.Fatal("newer export version should fail")
	}
}

func TestImportSkipsGarbageAndRedacts(t *testing.T) {
	db, _ := store.Open(":memory:")
	defer db.Close()

	doc := strings.Join([]string{
		`{"type":"histdx-export","version":1}`,
		`{"type":"nonsense"}`,
		`{"type":"event","ts":0,"cmd":""}`,
		`{"type":"event","ts":1795304618,"cmd":"export TOKEN=supersecretvalue"}`,
		``,
	}, "\n")

	counts, skipped, err := importFrom(db, strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	if counts.Events != 1 || skipped != 2 {
		t.Fatalf("counts=%+v skipped=%d", counts, skipped)
	}
	evs, _ := db.Load()
	if len(evs) != 1 || !evs[0].Redacted || strings.Contains(evs[0].Cmd, "supersecretvalue") {
		t.Fatalf("import did not redact: %+v", evs)
	}
}

func TestExportPreservesApproxOccurrence(t *testing.T) {
	src, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if _, err := src.Insert([]store.Event{{
		TS: 1795304618, Cmd: "make build", CWD: "/tmp/a", Source: "zsh",
		Approx: true, ApproxOcc: 4,
	}}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := exportTo(src, &buf); err != nil {
		t.Fatal(err)
	}
	dst, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if _, _, err := importFrom(dst, bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatal(err)
	}
	evs, _ := dst.Load()
	if len(evs) != 1 || !evs[0].Approx || evs[0].ApproxOcc != 4 {
		t.Fatalf("approx occurrence lost: %+v", evs)
	}
}

func TestExportPreservesAgentFlag(t *testing.T) {
	src, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if _, err := src.Insert([]store.Event{{
		TS: 1795304618, Cmd: "go test ./...", CWD: "/tmp/a", Source: "atuin", Agent: true,
	}}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := exportTo(src, &buf); err != nil {
		t.Fatal(err)
	}
	dst, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if _, _, err := importFrom(dst, bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatal(err)
	}
	all, _ := dst.Load()
	if len(all) != 1 || !all[0].Agent {
		t.Fatalf("agent flag lost: %+v", all)
	}
	if user, _ := dst.LoadUser(); len(user) != 0 {
		t.Fatalf("agent event appears in LoadUser: %+v", user)
	}
}

func TestExportPreservesApproxFlag(t *testing.T) {
	src, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if _, err := src.Insert([]store.Event{{
		TS: 1795304618, Cmd: "git status", Source: "bash", Approx: true,
	}}); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := exportTo(src, &buf); err != nil {
		t.Fatal(err)
	}
	dst, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	if _, _, err := importFrom(dst, bytes.NewReader(buf.Bytes())); err != nil {
		t.Fatal(err)
	}
	evs, _ := dst.Load()
	if len(evs) != 1 || !evs[0].Approx {
		t.Fatalf("approx flag lost: %+v", evs)
	}
}
