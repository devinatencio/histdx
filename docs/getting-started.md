# Getting started

## Requirements

- Go 1.27 (see `go.mod`) to build. No cgo, no runtime dependencies.
- macOS or Linux. Windows shell capture is not supported.
- A shell: zsh for the built-in capture hook; Atuin covers bash, fish and zsh.

## Install

```sh
git clone <repo> && cd hist
make install          # go install .
# or
make build && ./hist
```

The binary is `hist`. It works from any directory.

## First run

```sh
hist
```

On an empty database `hist` looks for, in order:

- Atuin's `history.db` (richest: cwd, exit, duration)
- `~/.zsh_history` (or `$HISTFILE`)
- `~/.bash_history` (usable only if `HISTTIMEFORMAT` was set when the commands ran; see [Bash](troubleshooting.md#bash-imported-nothing))
- fish's `history` file
- McFly's `history.db`

It imports what it finds into SQLite at:

- macOS: `~/Library/Application Support/hist/hist.db`
- Linux: `${XDG_DATA_HOME:-~/.local/share}/hist/hist.db`
- anywhere: `$HIST_DATA_DIR/hist.db`

The first import is persisted. The TUI then loads it into memory to build the calendar, search index, sessions and families. Nothing is lost when you quit.

## Choose how commands get captured

This is the most important decision, and you should pick **exactly one**:

| Option | What you get | When to choose it |
| --- | --- | --- |
| **Atuin** | cwd, exit code, duration, hostname, sync across machines, Ctrl-R UI | You want a mature recorder, multiple shells, or multiple machines |
| **`hist init` (zsh hook)** | cwd, exit code, duration, no extra dependency | You use zsh and want the smallest possible setup |
| **Neither (flat files)** | timestamps and commands only | You just want to look at what is already there |

Running both Atuin and the hook records every command twice; `hist doctor` warns about it.

### Option A: the zsh hook

```sh
hist init            # preview the exact block; changes nothing
hist init --write    # back up ~/.zshrc, then install
```

Open a new terminal (or `source ~/.zshrc`), run a command, then `hist`. New commands now carry cwd, exit code and duration. `hist init --remove` takes it back out. `hist init --print` prints the block for a dotfiles repo.

**Optional: Up-arrow search.** `hist init --write --keys` also binds Up and Ctrl-R to `hist pick`:

```zsh
# press Up, type, Enter inserts the selected command; Enter again runs it
```

It replaces the shell's normal Up/Ctrl-R and overrides Atuin's bindings if both are installed. The block embeds the absolute path of the `hist` binary, so it works even when `hist` is not on `PATH`; set `HIST_BIN` to override.

Details, including what it does to `SAVEHIST` and how the spool rotates: **[Capture](capture.md)**.

### Option B: Atuin

```sh
brew install atuin
atuin init zsh                 # follow Atuin's installer for other shells
hist init --remove             # remove the hist hook if it was installed
```

Open a new shell. `hist` imports Atuin's database incrementally on every launch. Do not run `atuin import auto` to backfill until you read the duplicate note in [Capture](capture.md#switching-to-atuin).

### Option C: flat files only

Do nothing. `hist` re-imports a flat file when its size or mtime changes, so the timeline stays current. You will not get directories or exit codes, and the review will say **no directory context** rather than invent them.

## Check your setup

```sh
hist doctor
```

It reports:

- database path, size, event count, span
- where the events came from
- shell history limits (`SAVEHIST`, append behaviour)
- capture hook state, spool size, rotation, last recorded command
- context coverage: what fraction of recent commands have exit codes and cwd
- findings and exact fixes

`hist doctor` is also where the "only N days tracked" warning comes from. It is based on your data span, not your configuration; see [Troubleshooting](troubleshooting.md#why-only-n-days).

## The five-minute tour

1. Open the timeline. Move with `←`/`→` one day, `j`/`k` one week. The heatmap and the day panel update.
2. Press `enter` on a busy day. You get sessions, not a wall of commands.
3. Press `s`. The full timeline: every session, newest first, grouped by day.
4. Press `v`. The review for that day; `tab` switches to the week; `y` copies it.
5. Press `/` and type part of a command. Results are newest-first; `ctrl+l` labels the selected command; `enter` opens it.
6. Press `c`. The catalog: families like `docker compose up` with success rates. Press `l` on one to name it.
7. Press `?` anywhere for the keymap.

## Where things live

| Path | Contents |
| --- | --- |
| `hist.db` | events, labels, meta (import cursors, fingerprints) |
| `capture.log` | append-only spool from the zsh hook, `0600` |
| `capture.log.1` | previous spool generation, drained on the next launch |

Everything is local. There is no account, no telemetry, and no network call.

## Upgrading

```sh
git pull && make install
```

The schema migrates itself with `CREATE TABLE IF NOT EXISTS`; existing data and labels are preserved.

## Uninstalling

```sh
hist init --remove            # if you installed the hook
rm -rf ~/Library/Application\ Support/hist   # macOS
# or: rm -rf ~/.local/share/hist             # Linux
rm "$(command -v hist)"
```

If you used Atuin, removing `hist` does not touch Atuin's database.

Next: **[Timeline](timeline.md)** or jump to **[Keyboard](keyboard.md)**.
