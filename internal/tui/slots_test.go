package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/store"
)

func slotsIndex() *analyze.Index {
	base := time.Now().Add(-2 * time.Hour).Unix()
	mk := func(id int64, cmd, cwd string, exit int) store.Event {
		return store.Event{ID: id, TS: base + id*60, Cmd: cmd, CWD: cwd, Exit: exit, Source: "test"}
	}
	return analyze.Build([]store.Event{
		mk(1, "docker run -d --name rpm-builder --restart unless-stopped almalinux:9 sleep infinity", "/tmp/app", 0),
		mk(2, "docker run -d --name rpm-builder --restart unless-stopped almalinux:9 sleep infinity", "/tmp/app", 0),
		mk(3, "docker run -d --name web --restart unless-stopped nginx:alpine sleep infinity", "/tmp/app", 0),
		mk(4, "ssh web01", "/tmp/app", 0),
		mk(5, "ssh web01", "/tmp/app", 0),
		mk(6, "ssh prod-1", "/tmp/app", 0),
	})
}

func pressSlot(m *Model, k string) {
	m.keySlots(k, tea.KeyPressMsg{Text: k})
}

func typeInto(m *Model, s string) {
	for _, r := range s {
		m.keySlots(string(r), tea.KeyPressMsg{Text: string(r)})
	}
}

func TestSlotsPickerFlow(t *testing.T) {
	m := New(Options{Index: slotsIndex(), NoAnim: true})
	m.mode = ModeCatalog

	tpl := "docker run -d --name {name} --restart unless-stopped {image} sleep infinity"
	nm, _ := m.askRun(tpl, "/tmp/app", "docker run")
	m = nm.(*Model)

	if m.mode != ModeSlots {
		t.Fatalf("mode = %v, want slots", m.mode)
	}
	if got := m.slotVals["name"]; got != "rpm-builder" {
		t.Fatalf("name default = %q", got)
	}
	if got := m.slotVals["image"]; got != "almalinux:9" {
		t.Fatalf("image default = %q", got)
	}

	// Move to image and cycle to the other observed value.
	pressSlot(m, "tab")
	before := m.slotVals["image"]
	pressSlot(m, "l")
	if m.slotVals["image"] == before {
		t.Fatal("l did not cycle the candidate")
	}
	chosen := m.slotVals["image"]

	pressSlot(m, "enter")
	if m.mode != ModeConfirm {
		t.Fatalf("mode = %v, want confirm", m.mode)
	}
	want := strings.ReplaceAll(tpl, "{name}", "rpm-builder")
	want = strings.ReplaceAll(want, "{image}", chosen)
	if m.confirm == nil || m.confirm.cmd != want {
		t.Fatalf("confirm cmd = %q, want %q", m.confirm.cmd, want)
	}

	// Escaping the confirm returns to where the run started, not the picker.
	nm, _ = m.keyConfirm("esc")
	if nm.(*Model).mode != ModeCatalog {
		t.Fatalf("mode after cancel = %v, want catalog", nm.(*Model).mode)
	}
}

func TestSlotsArrowsCycleValues(t *testing.T) {
	m := New(Options{Index: slotsIndex(), NoAnim: true})
	m.mode = ModeCatalog
	nm, _ := m.askRun("ssh {host}", "", "ssh")
	m = nm.(*Model)
	if m.mode != ModeSlots {
		t.Fatalf("mode = %v, want slots", m.mode)
	}

	first := m.slotVals["host"]
	pressSlot(m, "down")
	if m.slotVals["host"] == first {
		t.Fatal("down did not move to the next value")
	}
	second := m.slotVals["host"]
	pressSlot(m, "up")
	if got := m.slotVals["host"]; got != first {
		t.Fatalf("up = %q, want %q", got, first)
	}
	// h/l stay as aliases for the same value cycling.
	pressSlot(m, "l")
	if got := m.slotVals["host"]; got != second {
		t.Fatalf("l = %q, want %q", got, second)
	}
}

func TestSlotsJKMovesSlots(t *testing.T) {
	m := New(Options{Index: slotsIndex(), NoAnim: true})
	m.mode = ModeCatalog
	tpl := "docker run -d --name {name} --restart unless-stopped {image} sleep infinity"
	nm, _ := m.askRun(tpl, "/tmp/app", "docker run")
	m = nm.(*Model)

	pressSlot(m, "j")
	if m.slotIdx != 1 {
		t.Fatalf("j moved to slot %d, want 1", m.slotIdx)
	}
	pressSlot(m, "k")
	if m.slotIdx != 0 {
		t.Fatalf("k moved to slot %d, want 0", m.slotIdx)
	}
}

func TestSlotsFreeTextAndQuoting(t *testing.T) {
	m := New(Options{Index: slotsIndex(), NoAnim: true})
	m.mode = ModeCatalog
	nm, _ := m.askRun("ssh {host}", "", "ssh")
	m = nm.(*Model)
	if got := m.slotVals["host"]; got != "web01" {
		t.Fatalf("default host = %q", got)
	}

	pressSlot(m, "e")
	pressSlot(m, "ctrl+u")
	typeInto(m, "new host")
	pressSlot(m, "enter") // commit the value
	if got := m.slotVals["host"]; got != "new host" {
		t.Fatalf("host = %q", got)
	}

	pressSlot(m, "enter") // run
	if m.mode != ModeConfirm {
		t.Fatalf("mode = %v", m.mode)
	}
	if got := m.confirm.cmd; got != "ssh 'new host'" {
		t.Fatalf("assembled = %q, want shell-quoted value", got)
	}
}

func TestSlotsRequireEveryValue(t *testing.T) {
	m := New(Options{Index: slotsIndex(), NoAnim: true})
	m.mode = ModeCatalog
	nm, _ := m.askRun("redis-cli -h {host} -p {port}", "", "redis-cli")
	m = nm.(*Model)
	if m.mode != ModeSlots {
		t.Fatalf("mode = %v", m.mode)
	}
	// No observed values for this family, so both slots are empty.
	m.keySlots("enter", tea.KeyPressMsg{})
	if m.mode != ModeSlots {
		t.Fatalf("empty slots should not open the confirm (mode=%v)", m.mode)
	}
	if m.status == "" {
		t.Fatal("expected a status telling the user to fill the slots")
	}
}

func TestSlotsBackToCatalog(t *testing.T) {
	m := New(Options{Index: slotsIndex(), NoAnim: true})
	m.mode = ModeCatalog
	nm, _ := m.askRun("ssh {host}", "", "ssh")
	m = nm.(*Model)
	m.keySlots("esc", tea.KeyPressMsg{})
	if m.mode != ModeCatalog {
		t.Fatalf("mode = %v, want catalog", m.mode)
	}
}
