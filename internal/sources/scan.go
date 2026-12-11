package sources

import "github.com/devinatencio/histdx/internal/store"

// ScannedCommand is one raw command from a source file. It is never stored by
// ScanAll; the secrets command only inspects it.
type ScannedCommand struct {
	TS  int64
	Cmd string
}

// ScannedSource is the read-only view of one history source.
type ScannedSource struct {
	Name     string
	Path     string
	Read     int
	Commands []ScannedCommand
	Err      error
}

// ScanAll reads every available history source without importing, redacting or
// modifying it. It is used by `histdx secrets --sources` so histdx can report
// raw secrets that live outside its own database and spool.
func ScanAll() []ScannedSource {
	var out []ScannedSource
	add := func(name, path string, evs []store.Event, read int, err error) {
		if path == "" {
			return
		}
		s := ScannedSource{Name: name, Path: path, Read: read, Err: err}
		if err == nil {
			s.Commands = make([]ScannedCommand, 0, len(evs))
			for _, e := range evs {
				s.Commands = append(s.Commands, ScannedCommand{TS: e.TS, Cmd: e.Cmd})
			}
		}
		out = append(out, s)
	}

	if p := histPath("HISTFILE", ".zsh_history"); p != "" {
		evs, n, err := parseZsh(p)
		add("zsh", p, evs, n, err)
	}
	if p := histPath("BASH_HISTORY", ".bash_history"); p != "" {
		evs, n, err := parseBash(p)
		add("bash", p, evs, n, err)
	}
	if p := fishPath(); p != "" {
		evs, n, err := parseFish(p)
		add("fish", p, evs, n, err)
	}
	if p := firstExisting(atuinPaths()); p != "" {
		evs, n, _, err := parseAtuin(p, 0)
		add("atuin", p, evs, n, err)
	}
	if p := firstExisting(mcflyPaths()); p != "" {
		evs, n, err := parseMcFly(p)
		add("mcfly", p, evs, n, err)
	}
	return out
}
