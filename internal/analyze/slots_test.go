package analyze

import (
	"reflect"
	"strings"
	"testing"
)

func TestCompileAndFill(t *testing.T) {
	tpl, err := CompileTemplate(`docker run -d --name {name} --restart unless-stopped {image} sleep infinity`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(tpl.Slots, []string{"name", "image"}) {
		t.Fatalf("slots = %v", tpl.Slots)
	}
	got := tpl.Fill(map[string]string{"name": "rpm-builder", "image": "almalinux:9"})
	want := `docker run -d --name rpm-builder --restart unless-stopped almalinux:9 sleep infinity`
	if got != want {
		t.Fatalf("fill = %q, want %q", got, want)
	}

	// Missing values keep the placeholder visible.
	if got := tpl.Fill(map[string]string{"name": "x"}); !strings.Contains(got, "{image}") {
		t.Fatalf("missing slot vanished: %q", got)
	}
}

func TestSlotsIgnoreShellAndQuotedBraces(t *testing.T) {
	cases := []struct {
		raw   string
		slots []string
	}{
		{"echo ${HOME}", nil},
		{"echo {{literal}}", nil},
		{`awk '{print $1}' file`, nil},
		{`find . -name {} -delete`, nil},
		{`json='{"a": 1}'`, nil},
		{"echo {not a slot}", nil},
		{"ssh {host} {user}", []string{"host", "user"}},
		{`deploy/{service} --tag={tag}`, []string{"service", "tag"}},
	}
	for _, c := range cases {
		tpl, err := CompileTemplate(c.raw)
		if err != nil {
			t.Fatalf("%q: %v", c.raw, err)
		}
		if !reflect.DeepEqual(tpl.Slots, c.slots) {
			t.Errorf("%q: slots = %v, want %v", c.raw, tpl.Slots, c.slots)
		}
	}
}

func TestFillQuotesValues(t *testing.T) {
	tpl, _ := CompileTemplate(`grep {pattern} file`)
	if got := tpl.Fill(map[string]string{"pattern": "hello world"}); got != `grep 'hello world' file` {
		t.Fatalf("got %q", got)
	}
	// Already quoted in the template: no double quoting.
	tpl2, _ := CompileTemplate(`grep "{pattern}" file`)
	if got := tpl2.Fill(map[string]string{"pattern": "hello world"}); got != `grep "hello world" file` {
		t.Fatalf("got %q", got)
	}
	// Single quotes make it a literal brace, by design.
	tpl3, _ := CompileTemplate(`grep '{pattern}' file`)
	if len(tpl3.Slots) != 0 {
		t.Fatalf("single-quoted slot parsed as %v", tpl3.Slots)
	}
}

func TestDuplicateSlotFillsEverywhere(t *testing.T) {
	tpl, _ := CompileTemplate(`docker run {image} && docker tag {image} latest`)
	if len(tpl.Slots) != 1 {
		t.Fatalf("slots = %v", tpl.Slots)
	}
	got := tpl.Fill(map[string]string{"image": "nginx:alpine"})
	if got != `docker run nginx:alpine && docker tag nginx:alpine latest` {
		t.Fatalf("got %q", got)
	}
}

func TestInferCandidates(t *testing.T) {
	tpl, _ := CompileTemplate(`ssh {host}`)
	cands := tpl.Infer([]Variant{
		{Cmd: "ssh web01", N: 3},
		{Cmd: "ssh root@demo.vespid.app", N: 1},
		{Cmd: "ssh web01", N: 2},
		{Cmd: "scp file web01:/tmp", N: 5}, // different command shape
	})
	got := cands["host"]
	if len(got) != 2 {
		t.Fatalf("candidates = %+v", got)
	}
	if got[0].Value != "web01" || got[0].N != 5 {
		t.Fatalf("top candidate = %+v, want web01 x5", got[0])
	}
}

func TestInferAnchorsAndPaths(t *testing.T) {
	// A slot inside a path token.
	tpl, _ := CompileTemplate(`kubectl rollout restart deploy/{service} -n {namespace}`)
	cands := tpl.Infer([]Variant{
		{Cmd: "kubectl rollout restart deploy/api -n prod", N: 4},
		{Cmd: "kubectl rollout restart deploy/worker -n prod", N: 2},
		{Cmd: "kubectl rollout restart deploy/api -n staging", N: 1},
	})
	if len(cands["service"]) != 2 {
		t.Fatalf("service candidates = %+v", cands["service"])
	}
	if cands["service"][0].Value != "api" {
		t.Fatalf("service top = %+v", cands["service"][0])
	}
	if len(cands["namespace"]) != 2 || cands["namespace"][0].Value != "prod" {
		t.Fatalf("namespace candidates = %+v", cands["namespace"])
	}

	// Anchors that don't match produce nothing rather than guessing.
	st, _ := CompileTemplate(`docker run --name {name} {image}`)
	if got := st.Infer([]Variant{{Cmd: "docker run -it --name x ubuntu bash", N: 1}}); len(got) != 0 {
		t.Fatalf("unexpected candidates from a different shape: %+v", got)
	}
}

func TestInferCapsAndSorts(t *testing.T) {
	tpl, _ := CompileTemplate(`echo {x}`)
	var variants []Variant
	for i := 0; i < 12; i++ {
		variants = append(variants, Variant{Cmd: "echo v" + strings.Repeat("x", i), N: 12 - i})
	}
	cands := tpl.Infer(variants)["x"]
	if len(cands) != 8 {
		t.Fatalf("cap = %d, want 8", len(cands))
	}
	if cands[0].N != 12 || cands[7].N != 5 {
		t.Fatalf("sorting broken: %+v", cands)
	}
}
