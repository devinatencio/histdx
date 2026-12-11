package main

import (
	"bufio"
	"strings"
	"testing"

	"github.com/devinatencio/histdx/internal/analyze"
	"github.com/devinatencio/histdx/internal/tui"
)

func TestParseSet(t *testing.T) {
	m := map[string]string{}
	if err := parseSet(m, "host=web01"); err != nil {
		t.Fatal(err)
	}
	if m["host"] != "web01" {
		t.Fatalf("host = %q", m["host"])
	}
	if err := parseSet(m, "cmd=a=b"); err != nil || m["cmd"] != "a=b" {
		t.Fatalf("values with = should keep the rest: %q err=%v", m["cmd"], err)
	}
	for _, bad := range []string{"", "novalue", "=x"} {
		if err := parseSet(m, bad); err == nil {
			t.Errorf("parseSet(%q) accepted invalid input", bad)
		}
	}
}

func TestConfirm(t *testing.T) {
	cases := map[string]bool{
		"y\n":   true,
		"yes\n": true,
		"Y\n":   true,
		"n\n":   false,
		"\n":    false,
		"no\n":  false,
	}
	for in, want := range cases {
		if got := confirm(bufio.NewReader(strings.NewReader(in))); got != want {
			t.Errorf("confirm(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestPickSlot(t *testing.T) {
	cands := []analyze.Candidate{{Value: "alpha", N: 2}, {Value: "beta", N: 1}}

	cases := []struct {
		in    string
		cands []analyze.Candidate
		want  string
	}{
		{"2\n", cands, "beta"},
		{"\n", cands, "alpha"},
		{"custom\n", cands, "custom"},
		{"typed\n", nil, "typed"},
	}
	for _, c := range cases {
		got, err := pickSlot(bufio.NewReader(strings.NewReader(c.in)), "word", c.cands)
		if err != nil {
			t.Fatalf("in=%q: %v", c.in, err)
		}
		if got != c.want {
			t.Errorf("in=%q got %q, want %q", c.in, got, c.want)
		}
	}

	if _, err := pickSlot(bufio.NewReader(strings.NewReader("\n")), "word", nil); err == nil {
		t.Fatal("empty free-text value should error")
	}
}

func TestFindLabel(t *testing.T) {
	labels := []tui.Label{
		{Name: "deploy prod", Signature: "docker compose up"},
		{Name: "ssh host", Signature: "ssh"},
	}
	if l := findLabel(labels, "ssh host"); l == nil || l.Signature != "ssh" {
		t.Fatalf("exact lookup failed: %+v", l)
	}
	if l := findLabel(labels, "SSH HOST"); l == nil {
		t.Fatal("case-insensitive lookup failed")
	}
	if l := findLabel(labels, "nope"); l != nil {
		t.Fatalf("unexpected match: %+v", l)
	}
}

func TestClipText(t *testing.T) {
	if got := clipText("short", 10); got != "short" {
		t.Fatalf("got %q", got)
	}
	if got := clipText("a long label", 8); got != "a long…" {
		t.Fatalf("got %q", got)
	}
}
