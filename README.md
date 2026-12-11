# hist

**A time machine for your shell history.** Every command you have ever run, as a shape you can see, a search you can trust, a day you can step through, and a week you can paste into standup.

```
hist  ·  2,981 commands  ·  20 active days  ·  Nov 21 → Dec 10

                                   ████        ████    ████    ████            ████
                                   ████        ████    ████    ████            ████
                                   ████        ████    ████    ████        ████████
           ████                    ████        ████    ████    ████        ████████
       ████████                    ████        ████████████    ████████████████████
   ████████████        ████    ████████        ████████████████████████████████████
   ████████████████    ████████████████        ████████████████████████████████████
   ████████████████████████████████████████████████████████████████████████████████
   Nov 21                                  Dec 1                             Dec 10
   peak 313 · Sun Dec 6
```

`hist` is the layer your shell history is missing: a calendar and a timeline, search that reads like one, work sessions, a weekly review, and a catalog of commands you can name and run. Local-only, deterministic, and fast.

## What you get

| Feature | What it does |
| --- | --- |
| **[Timeline](docs/timeline.md)** | Adaptive calendar (or daily pulse for short histories), day scrub, day sessions, reverse-chronological stream |
| **[Search](docs/search.md)** | Newest-first by default, `ctrl+s` for best-match, identical commands collapsed with `×N`, label a result in place |
| **[Command detail](docs/search.md#detail)** | Exit code, duration, cwd, success rate, usual directory, neighbours, heuristic flag decoder |
| **[Sessions](docs/sessions.md)** | Work grouped by project + time gap; retries; day and week reviews you can copy |
| **[Catalog](docs/catalog.md)** | Command families derived from real use, success rates, curated labels, templates, `{slot}` pickers |
| **[Capture](docs/capture.md)** | Zero-fork zsh hook, or import Atuin; cwd, exit code, duration for every new command |
| **[Backup](docs/commands.md)** | JSONL export of events and labels; idempotent re-import |
| **[Privacy](docs/capture.md#privacy)** | Local SQLite, `0600`, secrets scrubbed at ingest, no telemetry, no network |

## Quick start

```sh
git clone <this repo> && cd hist
make install                    # or: make build && ./hist

hist init                       # preview the zsh capture hook
hist init --write               # install it (backs up ~/.zshrc)
hist init --write --keys        # also bind Up / Ctrl-R to the picker
# open a new terminal, run a command, then:
hist
```

Using **Atuin** already? Do not run both recorders. Install Atuin, run `hist init --remove`, and `hist` will import Atuin's database instead — see **[Capture](docs/capture.md)**.

No hook and no Atuin also works: `hist` imports `~/.zsh_history`, `~/.bash_history`, fish and mcfly. It just cannot know the directory or exit code of commands that were never recorded.

### 30-second tour

| Key | Does |
| --- | --- |
| `←` `→` | scrub one day (the heatmap and day panel follow) |
| `enter` | open that day's sessions |
| `s` | timeline: every session, newest first |
| `v` | review: day, `tab` for the week, `y` to copy |
| `/` | search; `ctrl+s` flips newest/best-match |
| `c` | catalog: everything you can do, with labels |
| `?` | full keymap |

## Documentation

| Page | Contents |
| --- | --- |
| [Getting started](docs/getting-started.md) | install, first run, choosing a capture source, doctor |
| [Timeline](docs/timeline.md) | calendar, pulse, scrub, day view, stream, ordering |
| [Search and detail](docs/search.md) | ranking, sorting, dedupe, labels from results, the detail pane |
| [Sessions and review](docs/sessions.md) | how sessions split, projects, retries, day/week review |
| [Catalog, labels, templates](docs/catalog.md) | families, labels, slots, running recipes |
| [Capture](docs/capture.md) | hook, Atuin, flat files, spool rotation, privacy |
| [Keyboard reference](docs/keyboard.md) | every key on every screen |
| [CLI reference](docs/commands.md) | every command and flag, including `snapshot` |
| [Use cases](docs/use-cases.md) | eight concrete workflows |
| [Architecture](docs/architecture.md) | packages, schema, pipeline, performance |
| [Troubleshooting](docs/troubleshooting.md) | the questions everyone asks |

## Status

`hist` is a working v0.11 with about 10.7k lines of Go and tests for the import pipeline, redaction, sessions, search, labels, slots, and the TUI flows. It is not a history *recorder* in competition with Atuin: it is the lens. Sync, LLM narration and Windows are deliberate non-features for now — see [Limits](docs/troubleshooting.md#limits).

## Development

```sh
make test        # go test ./...
make demo        # synthetic year, real DB untouched
make bench       # 500k-event benchmark in a temp database
make snapshot    # render one frame (README art)
```

Go 1.27 per `go.mod`. No cgo, no runtime dependencies. Bubble Tea v2 + Lip Gloss for the TUI, `modernc.org/sqlite` for storage.

