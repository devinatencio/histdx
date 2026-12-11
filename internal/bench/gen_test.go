package bench

import "testing"

func TestGenerateInvariants(t *testing.T) {
	evs := Generate(5000)
	if len(evs) != 5000 {
		t.Fatalf("generated %d events", len(evs))
	}
	for i := 1; i < len(evs); i++ {
		if evs[i].TS < evs[i-1].TS {
			t.Fatalf("events not time-ordered at %d: %d < %d", i, evs[i].TS, evs[i-1].TS)
		}
	}
	for _, e := range evs {
		if e.Cmd == "" || e.TS <= 0 || e.DurationMS < 0 || e.CWD == "" {
			t.Fatalf("invalid event: %+v", e)
		}
		if e.Exit < 0 || e.Exit > 2 {
			t.Fatalf("invalid exit: %+v", e)
		}
	}

	// Deterministic across runs.
	a := Generate(200)
	b := Generate(200)
	for i := range a {
		if a[i].TS != b[i].TS || a[i].Cmd != b[i].Cmd || a[i].CWD != b[i].CWD {
			t.Fatalf("not deterministic at %d", i)
		}
	}
}
