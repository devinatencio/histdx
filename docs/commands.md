# CLI reference

```
histdx [command] [flags]
```

With no command, `histdx` opens the interactive timeline.

## Global flags

| Flag | Effect |
| --- | --- |
| `--theme auto\|dark\|light\|mono` | one-off palette override; `auto` asks the terminal for its background and falls back to dark. Persist with `histdx theme`. |
| `--no-anim` | disable the timeline reveal animation |
| `--no-color` | disable colour (also `NO_COLOR=1`, `CLICOLOR=0`, `TERM=dumb`) |
| `--agents` | include commands run by AI coding agents (hidden by default; also applies to guides) |
| `--version` | print the version |
| `-h`, `--help` | usage |

## Commands

### `histdx`

Opens the TUI. On an empty database it imports every source it can find first. Otherwise it:

1. re-imports flat files if they changed,
2. ingests new hook spool bytes,
3. loads everything into memory.

`b` opens saved guides; `b` in a day's session list saves the selected session as a new guide.

### `histdx init [--write|--print|--remove] [--keys] [--insert-key KEY]`

Installs the zsh capture hook.

| Flag | Effect |
| --- | --- |
| *(none)* | preview the exact block and the `SAVEHIST` change |
| `--write` | back up the rc file, then install (idempotent) |
| `--print` | print only the zsh block, for dotfiles |
| `--remove` | remove the block (timestamped backup) |
| `--keys` | also bind Up / Ctrl-R to the picker (zsh) |
| `--insert-key '^X^P'` | also bind a separate picker key; does not change Up/Ctrl-R |

Honours `$ZDOTDIR` for locating `.zshrc`. Warns if Atuin is already recording.

### `histdx theme [auto|dark|light|mono]`

Saves the default palette for future launches:

```sh
histdx theme light
histdx theme dark
histdx theme auto
histdx theme mono
```

With no argument it prints the configured value, the effective value after
flags/environment, and the config file path. `--theme` remains a one-off
override; `HISTDX_THEME` overrides the saved file for the current environment.

The file is JSON, mode `0600`:

```json
{
  "theme": "light"
}
```

Location is `os.UserConfigDir()/histdx/config.json` — on macOS
`~/Library/Application Support/histdx/config.json`, on Linux
`${XDG_CONFIG_HOME:-~/.config}/histdx/config.json`. `HISTDX_CONFIG_DIR`
overrides the directory.

Precedence:

```text
--theme  >  HISTDX_THEME  >  config.json  >  terminal auto-detect  >  dark
```

`NO_COLOR`, `CLICOLOR=0` and `TERM=dumb` still force mono.

### `histdx pick [--query TEXT]`

A compact selector for shell widgets. The UI is drawn on `/dev/tty`; the chosen command is the **only** thing written to stdout, and cancelling exits 1. Running it directly only prints the command — it does not modify the parent shell's prompt. To put the command on the line, bind the zsh widget described in **[Insert a command without running it](picker.md)**:

```sh
cmd=$(histdx pick --query "$BUFFER") || return
```

Typing filters (newest-first, identical commands collapsed), `↑`/`↓` move, `pgup`/`pgdn` page, `enter` selects, `esc` cancels, `ctrl+u` clears. `--query` seeds the search with the current shell buffer. histdx's own invocations are hidden, so selecting cannot accidentally launch the TUI.

`histdx init --write --keys` installs the widget for Up/Ctrl-R. Atuin users, or anyone who wants a different key, should use the custom `^X^P` binding in **[Insert a command without running it](picker.md)** instead.

### `histdx import [--flat] [--file FILE]`

Imports all sources, reports parsed/kept per source, and ingests the hook spool. `--flat` forces flat files even when a capture hook or Atuin is active. `--file` (or `-f`) merges a JSONL export instead of reading shell sources. `--quiet` suppresses the report; it is what the background service uses.

`--reset-approx` removes events whose timestamps were estimated, then imports flat history once more. Use it after upgrading from a version that created duplicate estimated batches as an untimed history file grew. Commands still present in the flat file come back with one stable occurrence each; commands that have already rolled out of the file cannot be recovered.

### `histdx service …`

Installs a background importer so a capped shell history cannot roll over before histdx sees it.

| Command | Effect |
| --- | --- |
| `histdx service install [--interval 15m] [--bin PATH]` | install and start the importer |
| `histdx service status` | show whether it is installed and running |
| `histdx service uninstall` | stop and remove it |
| `histdx service print` | print the launchd/systemd files; change nothing |

On macOS it writes a launchd user agent (`~/Library/LaunchAgents/dev.devinatencio.histdx.plist`) and logs to `~/Library/Logs/histdx.log`. On Linux it writes a systemd `--user` service and timer under `~/.config/systemd/user/`. The scheduled command is:

```sh
histdx import --quiet
```

After a successful import the service also rotates the capture spool, so raw command text does not sit in `capture.log` until the 8 MB threshold. The interval defaults to 15 minutes. On a headless server without a user systemd session, use cron instead:

```cron
*/15 * * * * /usr/bin/histdx import --quiet
```

`--bin PATH` pins the executable path; by default histdx uses the `histdx` on `PATH`. Full macOS/Linux details, logs and status commands are in **[Background import](service.md)**.

### `histdx export [-o FILE]`

Writes a streaming JSONL export: a header, one object per event, one per label. Output is `0600` when written to a file, and the command reminds you the file contains your history. Guides are not part of this export yet; use `histdx guide export`.

```
{"type":"histdx-export","version":1,"exported_at":"..."}
{"type":"event","ts":1795304618,"cmd":"git status","cwd":"/tmp/a","exit":0,...}
{"type":"label","name":"deploy","signature":"docker compose up","template":"..."}
```

Ids and local cursors are not included; re-import is idempotent via the normal dedupe key. Existing labels win over imported ones (the conflicting label is reported as skipped). Commands are re-scrubbed on export and on import.

### `histdx secrets [--details] [--peek] [--sources] [--json]`

Scans data histdx already owns for values that the current redaction rules would mask: event commands, label signatures and templates, guide notes and steps, open-draft steps, and the raw capture spool (`capture.log` and `capture.log.1`). The default is read-only.

| Flag | Effect |
| --- | --- |
| *(none)* | summary per area; no writes |
| `--details`, `-v` | print the full masked command (wrapped), value length, and fingerprint; long commands also get a match-window line |
| `--peek` | with `--details`, show the first/last 3 characters of a value at least 16 characters long (4 for 24+); never the middle |
| `--sources` | also scan zsh, bash, fish, McFly and Atuin read-only |
| `--json` | machine-readable report |
| `--apply` | scrub histdx's database and purge the raw spool |

`--apply` writes a consistent backup next to the database (`<name>.secrets-YYYYMMDD-HHMMSS.db`, mode `0600`) before its first write, then:

- rewrites matching event commands and re-keys `dedupe` so re-imports stay idempotent;
- drops events that collapse into the same masked command at the same time/source/cwd;
- rewrites label templates/signatures and guide commands/notes; a label whose masked signature collides with another is reported as skipped;
- checkpoints and vacuums the database, then purges both spool generations (even when no rule matched, because the spool is raw by design).

The backup still contains the original values — delete it when you are done. `--sources` never modifies shell history or Atuin's database; it only reports what it finds there and prints the file path.

`--details` prints the full masked command, wrapped across lines, so long commands are not hidden by a fixed preview length. For long commands it also prints a short match window around the rule hit. It shows the value length and a short SHA-256 fingerprint; `--peek` adds the first/last few characters of long values. The middle is never printed, which makes `--peek` useful for recognising a key without putting the whole credential in terminal scrollback. Short values are never peeked.

Detection is deliberately heuristic, so a bare value such as `echo hunter2` cannot be recognised; the reliable control remains not putting secrets on command lines and using the shell's leading-space convention to keep a command out of capture.

`histdx doctor` shows `secrets` until the database has been scanned with the current rule version. A clean scan (or `--apply`) records that version in `meta`.

### `histdx doctor`

Full data-quality report:

- database path, size, events, span, active days, per-day average
- event counts per source
- scrubbed secret count
- shell config: `HISTSIZE` and `SAVEHIST` (zsh) or `HISTFILESIZE` (bash), append/histappend, timestamps, capacity estimate
- capture: hook state, spool size and rotation limit, pending rotated file, recorded count, last capture, context coverage
- findings with exact fixes

### `histdx stats`

Plain-text summary: totals, failures, busiest day, top tools with bars, hour-of-day histogram.

### `histdx review [--week] [--day YYYY-MM-DD]`

Prints the day or week review. `--date` is an alias for `--day`. `--week` uses the week containing the reference date (today, or `--day`).

### `histdx label …`

| Command | Effect |
| --- | --- |
| `histdx label` / `histdx label list` | list names, signatures and templates |
| `histdx label add <name> <signature> <template> [--force]` | create or edit a label |
| `histdx label rm <signature>` | remove the label for a family |

A family can have only one label. `add` refuses to replace a different name unless `--force` is passed. Names are unique.

### `histdx guide …`

Guides are ordered command sequences with a note — install recipes, deploy runbooks, "how I set this up". They can be saved retrospectively from history or recorded live with a start marker; histdx never starts a second recorder.

| Command | Effect |
| --- | --- |
| `histdx guide start "Name" [--note TEXT] [--replace]` | record a live range from now |
| `histdx guide status` | show the open guide, elapsed time and steps so far |
| `histdx guide save [flags] [name]` | finish an open guide (review it), or save the latest session / last N commands |
| `histdx guide cancel` | discard the open guide |
| `histdx guide list` | list guides, newest first, with the open one at the top |
| `histdx guide show <name> [--md \| --script]` | read a guide; Markdown or commands only |
| `histdx guide export <name> [-o FILE]` | write Markdown (stdout unless `-o` is given) |
| `histdx guide rm <name>` | remove a saved guide |

`start` / `save` flags:

| Flag | Effect |
| --- | --- |
| `--note TEXT` | add or change the guide's note |
| `--at TIME` | end an open guide at a time (`15:04`, `2h ago`, `2026-12-11 15:04`) |
| `--yes`, `-y` | save an open guide without opening the draft review |
| `--dry-run` | print the steps; save nothing |
| `--replace` | `start`: discard the open guide and start over |
| `--last N` | without an open guide: take the newest N commands |
| `--session last` | without an open guide: use the most recent session (the default) |
| `--force`, `-f` | replace a saved guide with the same name |

Only one guide can be open. `start` stores a timestamp; `save` freezes the range and opens the TUI review (drop steps, mark optional, add notes). The review persists its edits, so `esc` is safe. Without a terminal, `--yes` saves the frozen steps directly. If you forget to stop, the open guide is shown by `doctor`, the timeline and `guide list`; `--at` trims the end.

Names are case-insensitive. A guide excludes AI-agent commands and histdx's own invocations by default (`--agents` includes agent commands); failed commands and their exit codes are kept. `--script` is the safe way to reuse one:

```sh
histdx guide show "Install Postgres 17" --script | pbcopy
```

Guides and open drafts are stored in `histdx.db`; they are not yet included in the JSONL export. Use `histdx guide export` for a portable Markdown copy. See **[Guides](guides.md)**.

### `histdx run <label> [flags]`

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
- Records the run as an event with source `histdx`: the real command, exit code, duration and cwd, redacted before insertion. A run does not double up with the shell hook, which skips `histdx` invocations.

### `histdx capture compact`

Ingests the hook spool and rotates it immediately (`capture.log` → `capture.log.1`, which is drained and removed on the next run). Useful to discard raw text without waiting for the 8 MB threshold.

### `histdx dedupe [--dry-run]`

Removes duplicate copies of commands across sources: flat-file rows (`zsh`, `bash`, `fish`, `mcfly`) that a hook or Atuin row also recorded, and hook rows that Atuin also recorded. Atuin wins, then hook, then flat. Use `--dry-run` first. Importing flat files already performs this check for new rows; this cleans history collected before the check existed.

### `histdx bench [--events N] [--keep]`

Generates a synthetic corpus (default 500,000 commands over several years) in a temporary database and reports timings:

- generation, first insert, database size
- load and in-memory index build
- search latency for newest, ranked and fuzzy queries
- render time for timeline, stream, catalog and review
- heap per event

It never touches the real database; `--keep` leaves the temp directory for inspection. `--events` changes the size.

### `histdx demo`

Opens the TUI over a synthetic year of history, in memory. It never touches the real database and never writes to disk. Includes example labels (including a slotted `ssh {host}`).

### `histdx snapshot [flags]`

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
histdx snapshot --demo --stream
histdx snapshot --demo --review --week
histdx snapshot --demo --slots 'ssh {host}' --slot-sig ssh
histdx snapshot --catalog --w 100 --h 24
```

### `histdx version`, `histdx help`

Print the version or usage.

## Exit codes

| Code | Meaning |
| --- | --- |
| 0 | success / confirmed run succeeded |
| 1 | error (bad input, missing label, no TTY for a prompt, import failure) |
| N | `histdx run` propagates the child's exit code |

## Environment

| Variable | Effect |
| --- | --- |
| `HISTDX_DATA_DIR` | override the data directory (DB and spool) |
| `HISTFILE` | zsh history file path |
| `BASH_HISTORY` | bash history file path |
| `ATUIN_DB` | Atuin database path |
| `MCFLY_HISTORY_DB` | McFly database path |
| `HISTDX_CAPTURE_MAX_BYTES` | spool rotation threshold (default 8 MB) |
| `HISTDX_SHOW_AGENTS` | include AI-agent commands (`1`/`true`; same as `--agents`) |
| `HISTDX_THEME` | `auto`, `dark`, `light` or `mono`; overrides `histdx theme` |
| `HISTDX_CONFIG_DIR` | override the config directory |
| `ZDOTDIR` | where `histdx init` looks for `.zshrc` |
| `SHELL` | shell used by `histdx run` and detected by `histdx init` |
| `NO_COLOR`, `CLICOLOR`, `TERM` | colour control |

## Data locations

- macOS: `~/Library/Application Support/histdx/`
- Linux: `${XDG_DATA_HOME:-~/.local/share}/histdx/`
- `HISTDX_DATA_DIR` overrides both.

Files: `histdx.db`, `capture.log`, `capture.log.1`.

Next: **[Use cases](use-cases.md)**.
