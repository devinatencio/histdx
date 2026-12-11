# hist

**A time machine for your shell history.** Every command you have ever run, as a shape you can see, a search you can trust, and a day you can step through.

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

## Why not just `Ctrl-R`?

Because you already have fuzzy search. `fzf`, `atuin`, `hishtory`, `mcfly` all do it well. What none of them do is answer *"what did my month look like, and what was I doing on the 6th?"*

`hist` is built around three ideas:

1. **History is a shape, not a list.** The timeline adapts to the data you actually have: a daily pulse chart when you only have weeks of history, a full GitHub-style calendar once you have months.
2. **A command is only half the memory.** The detail pane shows the exit code, duration, directory, how often you have run it, your success rate, and what you ran immediately before and after. That context is what turns "I think it was `docker build`" into the actual command.
3. **Fast, offline, and boring about it.** Deterministic ranking, no model download, no network calls, all data in one local SQLite file with `0600` permissions.

Secrets are scrubbed **at capture time**, before they are stored: tokens, `--password=`, `Authorization: Bearer`, JWTs, credentials in URLs. Your history is a credential leak with a search box; `hist` treats it that way.

## Install

```sh
git clone <this repo> && cd hist
make install          # go install .
# or
make build && ./hist
```

Requires the Go toolchain listed in `go.mod` (1.27). No cgo, no runtime dependencies — a single static binary.

## Use

```sh
hist                  # open the timeline
hist import           # (re)import zsh / bash / fish / atuin / mcfly
hist doctor           # how much history are you actually keeping?
hist stats            # plain-text summary for scripts
hist demo             # synthetic year of history, real DB untouched
```

## Keys

| Key | Action |
| --- | --- |
| `←` `→` / `h` `l` | move one day |
| `↑` `↓` / `j` `k` | move one week |
| `g` / `G` | first / last day |
| `t` | jump to today |
| `enter` | open the day's commands |
| `/` | search everything |
| `enter` (search) | open a command |
| `ctrl+a` (search) | toggle unique / every occurrence |
| `n` / `p` | next / previous command (detail) |
| `y` | copy day or command |
| `?` | help |
| `q` | quit |

## Sources

| Source | Timestamps | Exit code | cwd | Duration |
| --- | --- | --- | --- | --- |
| atuin (`history.db`) | yes | yes | yes | yes |
| zsh extended history | yes | no | no | partial |
| bash (`HISTTIMEFORMAT`) | yes | no | no | no |
| fish | yes | no | no | no |
| mcfly | yes | no | no | no |

If atuin is installed, `hist` imports from it and skips the flat files — richer data wins. Otherwise it reads `~/.zsh_history`, `~/.bash_history` and fish history, deduping across sources by command + minute.

**The honest limitation:** a flat history file contains commands and timestamps, nothing else. Semantic recall ("the time I fixed nginx") needs cwd and exit codes, which is exactly why `hist doctor` tells you to install atuin or add the capture hook. No tool can invent context that was never recorded.

## Commands

| Command | Purpose |
| --- | --- |
| `hist` | interactive timeline |
| `hist import` | import and dedupe sources |
| `hist doctor` | data quality report + exact `SAVEHIST` fix |
| `hist stats` | top tools, hours, busiest day |
| `hist demo` | tour with a synthetic year |
| `hist snapshot --w 120 --h 34 [--demo] [--q text] [--open text]` | render one frame to stdout |

`snapshot` is what produced the artwork above; it also makes layout regressions visible without a terminal.

## Design notes

- **Adaptive visualisation.** Under 8 weeks of history, a calendar lies (a year grid that is 95% empty reads as "you do nothing"). `hist` switches to a full-width daily pulse, then to the calendar when there is enough data for it to mean something.
- **Quantile heatmap buckets.** Colour levels are computed from *your* distribution, not fixed counts, so a day with 12 commands can still light up if that is a busy day for you.
- **`×N` search results.** Twenty identical `docker ps` rows is noise, not search. Identical commands collapse into one row with a count; `ctrl+a` shows every occurrence.
- **Export is a feature.** `y` copies a day or command as text that pastes cleanly into a chat.
- **No animation on the critical path.** The reveal runs at 45fps for 400ms; input is never blocked, and `--no-anim` / `NO_COLOR` are honoured.

## Privacy

- One SQLite file, `0600`, in `~/Library/Application Support/hist` (macOS) or `~/.local/share/hist`.
- No telemetry, no network calls, no accounts.
- Redaction happens before insertion, so secrets never reach disk, not even transiently.
- `hist doctor` reports how many commands were scrubbed.

## Roadmap

1. **Sessions.** Group commands into work sessions by repo + time gap, then answer "what did I ship today" from structure — not from a model guessing.
2. **Catalog / labels.** Auto-cluster command families (`docker compose up` ×47) into a named, parameterised catalog you can run by label.
3. **Optional narration.** Only after 1 and 2: a local 3–4B model that turns a 40-event session into three sentences, plus a natural-language → filter compiler. Off the typing path, opt-in, local-only.
4. **Sync.** Probably never. Atuin already does end-to-end encrypted sync better than a weekend project will; the differentiator is the lens, not the pipe.

## Limits

- Flat history files cap your past at `SAVEHIST` lines. `hist doctor` prints the two lines to add to `~/.zshrc`; they only help going forward.
- Command explanations are heuristic (known tools, subcommands and common flags), not man pages. The UI says so.
- No Windows shell support yet.
