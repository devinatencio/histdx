# CLI reference

```
hist [command] [flags]
```

With no command, `hist` opens the interactive timeline.

## Global flags

| Flag | Effect |
| --- | --- |
| `--no-anim` | disable the timeline reveal animation |
| `--no-color` | disable colour (also `NO_COLOR=1`, `CLICOLOR=0`, `TERM=dumb`) |
| `--version` | print the version |
| `-h`, `--help` | usage |

## Commands

### `hist`

Opens the TUI. On an empty database it imports every source it can find first. Otherwise it:

1. re-imports flat files if they changed,
2. ingests new hook spool bytes,
3. loads everything into memory.

### `hist init [--write|--print|--remove]`

Installs the zsh capture hook.

| Flag | Effect |
| --- | --- |
| *(none)* | preview the exact block and the `SAVEHIST` change |
| `--write` | back up the rc file, then install (idempotent) |
| `--print` | print only the zsh block, for dotfiles |
| `--remove` | remove the block (timestamped backup) |
| `--keys` | also bind Up / Ctrl-R to the picker (zsh) |

Honours `$ZDOTDIR` for locating `.zshrc`. Warns if Atuin is already recording.

### `hist pick [--query TEXT]`

A compact selector for shell widgets. The UI is drawn on `/dev/tty`; the chosen command is the **only** thing written to stdout, and cancelling exits 1. That makes it safe to bind from a shell:

```sh
cmd=$(hist pick --query "$BUFFER") || return
```

Typing filters (newest-first, identical commands collapsed), `↑`/`↓` move, `enter` selects, `esc` cancels, `ctrl+u` clears. `--query` seeds the search with the current shell buffer. hist's own invocations are hidden, so selecting cannot accidentally launch the TUI.

### `hist import [--flat] [--file FILE]`

Imports all sources, reports parsed/kept per source, and ingests the hook spool. `--flat` forces flat files even when a capture hook or Atuin is active. `--file` (or `-f`) merges a JSONL export instead of reading shell sources.

### `hist export [-o FILE]`

Writes a streaming JSONL export: a header, one object per event, one per label. Output is `0600` when written to a file, and the command reminds you the file contains your history.

```
{"type":"hist-export","version":1,"exported_at":"..."}
{"type":"event","ts":1795304618,"cmd":"git status","cwd":"/tmp/a","exit":0,...}
{"type":"label","name":"deploy","signature":"docker compose up","template":"..."}
```

Ids and local cursors are not included; re-import is idempotent via the normal dedupe key. Existing labels win over imported ones (the conflicting label is reported as skipped). Commands are re-scrubbed on import as defence in depth.

### `hist doctor`

Full data-quality report:

- database path, size, events, span, active days, per-day average
- event counts per source
- scrubbed secret count
- shell config: `HISTSIZE` and `SAVEHIST` (zsh) or `HISTFILESIZE` (bash), append/histappend, timestamps, capacity estimate
- capture: hook state, spool size and rotation limit, pending rotated file, recorded count, last capture, context coverage
- findings with exact fixes

### `hist stats`

Plain-text summary: totals, failures, busiest day, top tools with bars, hour-of-day histogram.

### `hist review [--week] [--day YYYY-MM-DD]`

Prints the day or week review. `--date` is an alias for `--day`. `--week` uses the week containing the reference date (today, or `--day`).

### `hist label …`

| Command | Effect |
| --- | --- |
| `hist label` / `hist label list` | list names, signatures and templates |
| `hist label add <name> <signature> <template> [--force]` | create or edit a label |
| `hist label rm <signature>` | remove the label for a family |

A family can have only one label. `add` refuses to replace a different name unless `--force` is passed. Names are unique.

### `hist run <label> [flags]`

Runs a label after filling its slots.

| Flag | Effect |
| --- | --- |
| `--print` | print the assembled command, run nothing |
| `--yes`, `-y` | skip the confirmation prompt |
| `--set name=value` | fill a slot (repeatable; `--set=name=value` also works) |
| `--cwd dir` | run here instead of the label's usual directory |
| `--list`, `-l` | list labels |
| `-h`, `--help` | command help |

Behaviour:

- Prompts for missing slots on a TTY, offering observed values; free text is accepted.
- Shows the label, directory and command, then waits for `y`.
- Without a TTY, refuses to prompt or confirm; use `--set` and `--yes`.
- Runs via `$SHELL -lc` in the label's most common directory.
- Propagates the child's exit code.
- Records the run as an event with source `hist`: the real command, exit code, duration and cwd, redacted before insertion. A run does not double up with the shell hook, which skips `hist` invocations.

### `hist capture compact`

Ingests the hook spool and rotates it immediately (`capture.log` → `capture.log.1`, which is drained and removed on the next run). Useful to discard raw text without waiting for the 8 MB threshold.

### `hist dedupe [--dry-run]`

Removes duplicate copies of commands across sources: flat-file rows (`zsh`, `bash`, `fish`, `mcfly`) that a hook or Atuin row also recorded, and hook rows that Atuin also recorded. Atuin wins, then hook, then flat. Use `--dry-run` first. Importing flat files already performs this check for new rows; this cleans history collected before the check existed.

### `hist bench [--events N] [--keep]`

Generates a synthetic corpus (default 500,000 commands over several years) in a temporary database and reports timings:

- generation, first insert, database size
- load and in-memory index build
- search latency for newest, ranked and fuzzy queries
- render time for timeline, stream, catalog and review
- heap per event

It never touches the real database; `--keep` leaves the temp directory for inspection. `--events` changes the size.

### `hist demo`

Opens the TUI over a synthetic year of history, in memory. It never touches the real database and never writes to disk. Includes example labels (including a slotted `ssh {host}`).

### `hist snapshot [flags]`

Renders **one frame** to stdout and exits. This is for screenshots and layout checks, not an interactive mode.

| Flag | Effect |
| --- | --- |
| `--w`, `--width N` | terminal width (default 120) |
| `--h`, `--height N` | terminal height (default 34) |
| `--demo` | use the synthetic year |
| `--q`, `--query TEXT` | open search with a query |
| `--catalog` | open the catalog |
| `--stream` | open the timeline stream |
| `--review` | open the review |
| `--week` | week review (with `--review`) |
| `--day YYYY-MM-DD` | open a day's sessions |
| `--family SIG` | open a family's command list |
| `--open TEXT` | open the detail of the first match |
| `--label SIG` | open the label form for a family |
| `--label-from TEXT` | search, then open the label form |
| `--run SIG` | open the run confirmation for a family |
| `--slots TEMPLATE` | open the slot picker for a template |
| `--slot-sig SIG` | family to take slot values from |

Examples:

```sh
hist snapshot --demo --stream
hist snapshot --demo --review --week
hist snapshot --demo --slots 'ssh {host}' --slot-sig ssh
hist snapshot --catalog --w 100 --h 24
```

### `hist version`, `hist help`

Print the version or usage.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | success / confirmed run succeeded |
| 1 | error (bad input, missing label, no TTY for a prompt, import failure) |
| N | `hist run` propagates the child's exit code |

## Environment

| Variable | Effect |
| --- | --- |
| `HIST_DATA_DIR` | override the data directory (DB and spool) |
| `HISTFILE` | zsh history file path |
| `BASH_HISTORY` | bash history file path |
| `ATUIN_DB` | Atuin database path |
| `MCFLY_HISTORY_DB` | McFly database path |
| `HIST_CAPTURE_MAX_BYTES` | spool rotation threshold (default 8 MB) |
| `ZDOTDIR` | where `hist init` looks for `.zshrc` |
| `SHELL` | shell used by `hist run` and detected by `hist init` |
| `NO_COLOR`, `CLICOLOR`, `TERM` | colour control |

## Data locations

- macOS: `~/Library/Application Support/hist/`
- Linux: `${XDG_DATA_HOME:-~/.local/share}/hist/`
- `HIST_DATA_DIR` overrides both.

Files: `hist.db`, `capture.log`, `capture.log.1`.

Next: **[Use cases](use-cases.md)**.
