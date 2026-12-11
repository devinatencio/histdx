package analyze

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Candidate is one observed value for a template slot.
type Candidate struct {
	Value string
	N     int
}

type slotOcc struct {
	name       string
	start, end int // byte range of "{name}" in Raw
	quote      byte
}

// Template is a command with {slot} placeholders. Slots are filled from values
// the user actually typed; literals act as anchors when inferring candidates.
type Template struct {
	Raw    string
	Slots  []string
	groups []string // capture group i -> slot name
	occ    []slotOcc
	re     *regexp.Regexp
	seen   map[string]bool
}

var slotNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// CompileTemplate parses placeholders. `${SHELL}` is left alone, `{{` escapes a
// literal brace, and names must look like identifiers (so awk's `{print $1}`
// is not a slot).
func CompileTemplate(raw string) (*Template, error) {
	t := &Template{Raw: raw, seen: map[string]bool{}}
	var re strings.Builder
	re.WriteString("^")
	last := 0
	var quote byte

	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if quote == '\'' {
			if c == '\'' {
				quote = 0
			}
			continue
		}
		if quote == '"' {
			if c == '\\' {
				i++
				continue
			}
			if c == '"' {
				quote = 0
				continue
			}
			if c == '{' && !(i > 0 && raw[i-1] == '$') {
				if end, name, ok := slotAt(raw, i); ok {
					re.WriteString(regexp.QuoteMeta(raw[last:i]))
					re.WriteString(`([^\s]+?)`)
					t.addGroup(name, i, end, '"')
					i = end - 1
					last = end
				}
			}
			continue
		}
		switch c {
		case '\\':
			i++
		case '\'', '"':
			quote = c
		case '{':
			if i > 0 && raw[i-1] == '$' {
				continue // ${VAR} is the shell's business
			}
			if i+1 < len(raw) && raw[i+1] == '{' {
				i++ // {{ escapes a literal brace
				continue
			}
			end, name, ok := slotAt(raw, i)
			if !ok {
				continue
			}
			re.WriteString(regexp.QuoteMeta(raw[last:i]))
			re.WriteString(`([^\s]+?)`)
			t.addGroup(name, i, end, 0)
			i = end - 1
			last = end
		}
	}
	re.WriteString(regexp.QuoteMeta(raw[last:]))
	re.WriteString("$")

	if len(t.groups) > 0 {
		compiled, err := regexp.Compile(re.String())
		if err != nil {
			return nil, err
		}
		t.re = compiled
	}
	return t, nil
}

func (t *Template) addGroup(name string, start, end int, quote byte) {
	t.groups = append(t.groups, name)
	t.occ = append(t.occ, slotOcc{name: name, start: start, end: end, quote: quote})
	if !t.seen[name] {
		t.seen[name] = true
		t.Slots = append(t.Slots, name)
	}
}

func slotAt(raw string, i int) (end int, name string, ok bool) {
	j := strings.IndexByte(raw[i:], '}')
	if j < 0 {
		return 0, "", false
	}
	end = i + j + 1
	name = raw[i+1 : end-1]
	if !slotNameRe.MatchString(name) {
		return 0, "", false
	}
	return end, name, true
}

// Fill assembles the command. Missing values keep their placeholder so a
// preview never silently loses a slot. Values with spaces are quoted unless the
// template already put the slot inside quotes.
func (t *Template) Fill(values map[string]string) string {
	var b strings.Builder
	last := 0
	for _, o := range t.occ {
		b.WriteString(t.Raw[last:o.start])
		v := values[o.name]
		switch {
		case v == "":
			b.WriteString(t.Raw[o.start:o.end])
		case o.quote == 0 && needsQuote(v):
			b.WriteString(shellQuote(v))
		default:
			b.WriteString(v)
		}
		last = o.end
	}
	b.WriteString(t.Raw[last:])
	return b.String()
}

func needsQuote(s string) bool {
	return strings.ContainsAny(s, " \t\n\"'`$;&|<>()*?[]{}!#~\\")
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Infer extracts candidate values for each slot by matching the template's
// literals against the family's real commands. Weight comes from how often each
// exact command was run.
func (t *Template) Infer(variants []Variant) map[string][]Candidate {
	if t.re == nil || len(variants) == 0 {
		return nil
	}
	counts := map[string]map[string]int{}
	for _, v := range variants {
		m := t.re.FindStringSubmatch(v.Cmd)
		if m == nil {
			continue
		}
		weight := v.N
		if weight < 1 {
			weight = 1
		}
		for i, name := range t.groups {
			val := m[i+1]
			if val == "" {
				continue
			}
			if counts[name] == nil {
				counts[name] = map[string]int{}
			}
			counts[name][val] += weight
		}
	}
	out := make(map[string][]Candidate, len(counts))
	for name, m := range counts {
		list := make([]Candidate, 0, len(m))
		for val, n := range m {
			list = append(list, Candidate{Value: val, N: n})
		}
		sort.Slice(list, func(i, j int) bool {
			if list[i].N != list[j].N {
				return list[i].N > list[j].N
			}
			return list[i].Value < list[j].Value
		})
		if len(list) > 8 {
			list = list[:8]
		}
		out[name] = list
	}
	return out
}

// String is for debugging.
func (t *Template) String() string {
	return fmt.Sprintf("template(%q, slots=%v)", t.Raw, t.Slots)
}
