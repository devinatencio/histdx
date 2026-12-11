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

There is a fourth idea, and it is the one that turns this from a viewer into a tool: **the catalog**. Search answers "what did I run"; the catalog answers "what can I do here". It groups your commands into families (`docker compose up` ×84, `kubectl rollout restart` ×75), computes a success rate from exit codes, and lets you name the ones that matter:

```
hist demo  ·  catalog  ·  43 families  ·  4 labeled

▌ ★ deploy api                            ×75   94%    ★ deploy api
  ★ dev stack                             ×84   91%    kubectl rollout restart
  ★ ship                                  ×74   93%
  ★ sync                                  ×80   92%    75 runs · 94% success · 2d ago
  go test                                ×320   92%    usually in ~/Code/vespid
  ssh                                    ×249   93%
  git add                                ×163   95%    TEMPLATE
  git commit                             ×163   90%    kubectl rollout restart deploy/api -n prod
  nvim                                   ×163   92%
  psql                                   ×158   92%
  git diff                               ×155   96%
  rg                                     ×155   94%
```

Name a family, give it a template that differs from the raw signature, and it becomes a recipe you can copy or run.

### Template slots

A template can leave parts open. `{host}`, `{image}`, `{service}` become pickers filled with the values you have actually typed in that family:

```
hist · fill · ssh

  ssh {host}

▌ host   prod-1  ×75   h/l change

  VALUES
  › prod-1  ×75
    staging  ×75
    web01  ×75
```

Nothing is configured. `hist` matches the template's literals (`ssh`, the flags, `deploy/`) against the exact commands in the family and collects whatever fills the slots, weighted by how often each command ran. New hosts, images and services show up as you use them.

- `${SHELL}` and single-quoted braces are left alone; `{{` escapes a literal brace, so `awk '{print $1}'` is not a template.
- Values with spaces are shell-quoted unless the template already quotes the slot.
- No candidates? Press `e` and type one. `enter` runs it, `ctrl+y` copies it.

A template with slots is never guessed at: you see the assembled command in the same confirmation as every other run.

### Running a label

```sh
hist run "deploy prod"                  # prompts for slots, shows the command, asks
hist run "deploy prod" --print          # print the assembled command, run nothing
hist run "ssh host" --set host=web01 --yes
hist run --list
```

- The run happens in the label's usual directory (the family's most common cwd), or `--cwd dir`.
- Without a terminal, nothing prompts and nothing is assumed: pass `--set name=value` for slots and `--yes` to confirm. Otherwise it refuses.
- The child's exit code becomes `hist`'s exit code, so `hist run tests` works in scripts.
- `--print` is the scripting primitive: `$(hist run --print deploy)`.

Labels are one per command family. `hist label add` refuses to silently replace a family's existing label; use `--force` if you mean it.

You do not have to go to the catalog to label something. When you find the command you meant, label it right there: `ctrl+l` on a search result, or `l` on a command's detail screen. The template starts as that exact command — not the family's most common variant — because that is the memory you are trying to keep.

## Install

```sh
git clone <this repo> && cd hist
make install          # go install .
# or
make build && ./hist
```

Requires the Go toolchain listed in `go.mod` (1.27). No cgo, no runtime dependencies — a single static binary.

Then, once:

```sh
hist init --write     # install the capture hook (backs up ~/.zshrc first)
```

Without that line, `hist` can only see what your history file kept: commands and timestamps. With it, every new command carries its exit code, working directory, duration — and the timeline stops being a picture of a thin file.

## Capture: make the data good

A flat history file has commands and timestamps, nothing else. No tool can invent the exit code or directory of a command that was never recorded, so `hist` ships the recorder:

```sh
hist init          # preview exactly what will be added
hist init --write  # install it
hist init --remove # take it back out
hist init --print  # print it for a dotfiles repo
```

The hook appends one line per command to `capture.log` using only shell builtins — no fork, no prompt latency. It records the exit code, the duration, the working directory, and the command as typed (multi-line included). Details that matter:

- **Leading space still means "don't record this"**, matching every shell's convention.
- **`hist` itself is not recorded**, so the tool does not pollute its own data.
- **Ingest is offset-based.** `hist` reads only new bytes since last time (the cursor lives in SQLite), so startup does not depend on spool size. The spool rotates at 8 MB (`HIST_CAPTURE_MAX_BYTES`), but only after every byte is safely in the database; the previous generation is kept until the next launch, so a write that was in flight during the rename cannot be lost.
- **The spool is `0600`** and redacted on the way into the database.
- **Retention is bounded.** At roughly 150–250 bytes per command, 8 MB is tens of thousands of commands — months for most people — and raw text older than the last rotation is gone. The database is the long-term store.
- **Your shell's history is still yours.** `SAVEHIST` is raised only if it was below 200000, and the preview shows the change.

zsh is supported today. On bash or fish, use atuin — `hist` already imports its exit codes, cwd and durations, and `hist doctor` tells you what is missing. Running both atuin and the hook will duplicate history.

**Using Atuin instead?** That is a supported path, and the better one for multi-machine users: install Atuin, run `hist init --remove`, and `hist` imports from Atuin's database on every launch — incrementally, by row id, so it stays fast as the history grows. Pick exactly one recorder; running both duplicates every command, and `hist doctor` will say so.

`hist doctor` reports the result:

```
capture
  hook         on · ~/.zshrc
  spool        ~/Library/Application Support/hist/capture.log (1.2 KB)
  recorded     412 commands · last 2m ago
  context      exit 100% · cwd 100% of last 200
```

## Sessions and the week in review

With a working directory on every command, history stops being a list and becomes a sequence of work sessions: same project, no long gap. `enter` on a day shows them:

```
hist · day · Thu Dec 10, 2026 · 3 sessions · 2h 41m · 214 commands
──────────────────────────────────────────────────────────────────
▌ 09:19–10:12  vespid              53m · 41 commands · 2 failed
    docker · make · go test
  13:18–14:05  lsdx                47m · 38 commands
    git · rg · mdbook
```

`v` opens the review — day by default, `tab` for the week:

```
hist · week of Dec 8
11h 42m across 19 sessions · 1,204 commands · 4 projects

PROJECTS
vespid     6h 08m  ██████████████████
lsdx       2h 41m  ████████
portdx     1h 37m  █████

failed 71 (6%) · retried `make build` 4× · longest focus 1h 46m
```

`y` copies it as plain text for standup; `hist review --week` prints the same from a script.

### Timeline and ordering

Search is **newest-first**. History is a timeline and the date column should read like one; relevance still decides whether a row matches, but no longer scrambles the order. `ctrl+s` re-orders the same matches by match quality instead, and the `×N` collapse always keeps the most recent instance.

`s` opens the full timeline: every session, newest first, grouped by day. `enter` opens a session's commands, `v` reviews that day, `j/k` walks backwards through your work.

```
Thu Dec 10
▌ 19:34–21:24  hist                  1h 50m · 89 commands · 1 failed
  16:49–16:49  —                     0m · 1 command
  14:10–15:19  vespid                1h 08m · 149 commands
Wed Dec 9
  17:27–17:33  lsdx                  6m · 13 commands
```

Sessions from before the capture hook show `—` for the project: the directory was never recorded, and the app does not invent one.

Three rules keep it honest:

- A 20-minute gap starts a new session; switching projects starts one only after a 5-minute pause, because quick directory hops are usually one task.
- A project is the nearest `.git` above the recorded cwd. No repo registry, no config.
- Time is wall clock. Failure rates count only commands with a known exit code, and say `of known` when partial. Flat history files have no cwd, so the review says **no directory context** rather than guessing.


## Use

```sh
hist                  # open the timeline
hist init --write     # record exit codes, cwd and duration from now on
hist import           # (re)import zsh / bash / fish / atuin / mcfly
hist doctor           # how much history are you actually keeping?
hist stats            # plain-text summary for scripts
hist label list       # named command families
hist run <label>      # run one (--print to just print it)
hist demo             # synthetic year of history, real DB untouched
```

Labels are also scriptable, which is handy from dotfiles:

```sh
hist label add "deploy prod" "docker compose up" "docker compose -f prod.yml up -d"
hist label rm "docker compose up"
```

## Keys

| Key | Action |
| --- | --- |
| `←` `→` / `h` `l` | move one day |
| `↑` `↓` / `j` `k` | move one week |
| `g` / `G` | first / last day |
| `t` | jump to today |
| `enter` | open the day's sessions |
| `s` | timeline: every session, newest first |
| `v` | review: day, `tab` for the week |
| `tab` (review) | toggle day / week |
| `/` | search everything |
| `enter` (search) | open a command |
| `ctrl+l` (search) | label the selected command |
| `l` (detail / day / family) | label the selected command |
| `ctrl+a` (search) | toggle unique / every occurrence |
| `ctrl+s` (search) | newest-first ↔ best-match ordering |
| `c` | open the catalog |
| `enter` (catalog) | the family's commands |
| `/` (catalog) | filter families |
| `l` (catalog) | label: name + editable template |
| `a` (catalog) | show navigation commands too |
| `y` / `r` | copy / run the selected template |
| `tab` / `h` `l` (slots) | move between slots / pick a value |
| `e` (slots) | type a value instead of picking one |
| `x` (catalog) | remove a label |
| `n` / `p` | next / previous command (detail) |
| `y` | copy day or command |
| `?` | help |
| `q` | quit |

## Sources

| Source | Timestamps | Exit code | cwd | Duration |
| --- | --- | --- | --- | --- |
| capture hook (zsh) | yes | yes | yes | yes |
| atuin (`history.db`) | yes | yes | yes | yes |
| zsh extended history | yes | no | no | partial |
| bash (`HISTTIMEFORMAT`) | yes | no | no | no |
| fish | yes | no | no | no |
| mcfly | yes | no | no | no |

If atuin is installed, `hist` imports from it and skips the flat files — richer data wins. When the capture hook is recording, flat files are skipped too (they would duplicate every command); `hist import --flat` forces a merge.

Without the hook, `hist` checks the flat files on every launch and re-imports only when their size or mtime changed, so it does not go stale between runs. With the hook, it reads only the new spool bytes and leaves the flat file alone.

**The honest limitation:** a flat history file contains commands and timestamps, nothing else. Semantic recall ("the time I fixed nginx") needs cwd and exit codes, which is exactly why `hist doctor` tells you to install atuin or add the capture hook. No tool can invent context that was never recorded.

## Commands

| Command | Purpose |
| --- | --- |
| `hist` | interactive timeline |
| `hist init` | install / preview / remove the zsh capture hook |
| `hist import` | import and dedupe sources (`--flat` forces flat files) |
| `hist doctor` | data quality report + capture status |
| `hist stats` | top tools, hours, busiest day |
| `hist review` | day/week summary (`--week`, `--day YYYY-MM-DD`) |
| `hist label list` / `add` / `rm` | manage named command families |
| `hist run <label>` | run a label (`--print`, `--yes`, `--set k=v`, `--cwd`) |
| `hist capture compact` | ingest the spool and start a fresh one now |
| `hist demo` | tour with a synthetic year |
| `hist snapshot --w 120 --h 34 [--demo] [--q text] [--open text]` | render one frame to stdout |

`snapshot` is what produced the artwork above; it also makes layout regressions visible without a terminal.

## Design notes

- **Adaptive visualisation.** Under 8 weeks of history, a calendar lies (a year grid that is 95% empty reads as "you do nothing"). `hist` switches to a full-width daily pulse, then to the calendar when there is enough data for it to mean something.
- **Quantile heatmap buckets.** Colour levels are computed from *your* distribution, not fixed counts, so a day with 12 commands can still light up if that is a busy day for you.
- **`×N` search results.** Twenty identical `docker ps` rows is noise, not search. Identical commands collapse into one row with a count; `ctrl+a` shows every occurrence.
- **Export is a feature.** `y` copies a day or command as text that pastes cleanly into a chat.
- **Families, not strings.** A family is tool + verb (`docker compose up`), derived with no configuration. Success rates only appear when exit codes exist — the UI shows `—` rather than inventing a number.
- **Running asks once.** `r` shows the exact command and directory and waits for `enter`. A single keystroke never executes anything from your history.
- **No animation on the critical path.** The reveal runs at 45fps for 400ms; input is never blocked, and `--no-anim` / `NO_COLOR` are honoured.

## Privacy

- One SQLite file, `0600`, in `~/Library/Application Support/hist` (macOS) or `~/.local/share/hist`.
- No telemetry, no network calls, no accounts.
- Redaction happens before insertion, so secrets never reach disk, not even transiently.
- The capture spool is `0600`, stores commands in the same raw form as your shell's history file, and is discarded on rotation; it is never uploaded anywhere.
- `hist doctor` reports how many commands were scrubbed.

## Roadmap

1. **Git branch at capture time.** Read `.git/HEAD` in the hook so sessions know which branch they happened on, without forking.
2. **Optional narration.** A local 3–4B model that turns one session into three sentences, plus a natural-language → filter compiler. Off the typing path, opt-in, local-only.
3. **Sync.** Probably never. Atuin already does end-to-end encrypted sync better than a weekend project will; the differentiator is the lens, not the pipe.

## Limits

- Flat history files cap your past at `SAVEHIST` lines. `hist doctor` prints the two lines to add to `~/.zshrc`; they only help going forward.
- The capture hook records forward only. It cannot invent the exit code of a command you ran last month.
- Sessions need a working directory. Flat history files produce time-only sessions, and the review says so instead of guessing.
- Command explanations are heuristic (known tools, subcommands and common flags), not man pages. The UI says so.
- Families are structural, not semantic: `docker compose up` and `docker-compose up` are two families until you label them.
- A run from `hist` is not recorded back into the database yet, so recipe usage does not feed the timeline.
- No Windows shell support yet.
