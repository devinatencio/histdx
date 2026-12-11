# Getting started

## Requirements

- Go 1.27 (see `go.mod`) to build. No cgo, no runtime dependencies.
- macOS or Linux. Windows shell capture is not supported.
- A shell: zsh for the built-in capture hook; Atuin covers bash, fish and zsh.

## Install

macOS with Homebrew:

```sh
brew install devinatencio/tap/histdx
```

Linux from the release page (use `arm64` on ARM):

```sh
# Debian / Ubuntu
sudo dpkg -i histdx_0.22.0-1_amd64.deb
# Fedora / RHEL / AlmaLinux
sudo rpm -i histdx-0.22.0-1.x86_64.rpm
```

From source:

```sh
go install github.com/devinatencio/histdx@latest

# or from a clone:
git clone https://github.com/devinatencio/histdx.git && cd histdx
make install
# or
make build && ./histdx
```

The binary is `histdx`. It works from any directory.

## First run

```sh
histdx
```

On an empty database `histdx` looks for, in order:

- Atuin's `history.db` (richest: cwd, exit, duration)
- `~/.zsh_history` (or `$HISTFILE`)
- `~/.bash_history` (commands without `HISTTIMEFORMAT` timestamps are imported with an estimated file time; see [Bash](troubleshooting.md#bash-history-has-no-timestamps))
- fish's `history` file
- McFly's `history.db`

It imports what it finds into SQLite at:

- macOS: `~/Library/Application Support/histdx/histdx.db`
- Linux: `${XDG_DATA_HOME:-~/.local/share}/histdx/histdx.db`
- anywhere: `$HISTDX_DATA_DIR/histdx.db`

The first import is persisted. The TUI then loads it into memory to build the calendar, search index, sessions and families. Nothing is lost when you quit.

## Choose how commands get captured

This is the most important decision, and you should pick **exactly one**:

| Option | What you get | When to choose it |
| --- | --- | --- |
| **Atuin** | cwd, exit code, duration, hostname, sync across machines, Ctrl-R UI | You want a mature recorder, multiple shells, or multiple machines |
| **`histdx init` (zsh hook)** | cwd, exit code, duration, no extra dependency | You use zsh and want the smallest possible setup |
| **Neither (flat files)** | timestamps and commands only | You just want to look at what is already there |

Running both Atuin and the hook records every command twice; `histdx doctor` warns about it.

### Option A: the zsh hook

```sh
histdx init            # preview the exact block; changes nothing
histdx init --write    # back up ~/.zshrc, then install
```

Open a new terminal (or `source ~/.zshrc`), run a command, then `histdx`. New commands now carry cwd, exit code and duration. `histdx init --remove` takes it back out. `histdx init --print` prints the block for a dotfiles repo.

**Optional: Up-arrow search.** `histdx init --write --keys` also binds Up and Ctrl-R to `histdx pick`:

```zsh
# press Up, type, Enter inserts the selected command; Enter again runs it
```

It replaces the shell's normal Up/Ctrl-R and overrides Atuin's bindings if both are installed. The block embeds the absolute path of the `histdx` binary, so it works even when `histdx` is not on `PATH`; set `HISTDX_BIN` to override.

Without Atuin, the one-command version is:

```sh
histdx init --write --insert-key '^X^P'
```

That keeps Up/Ctrl-R untouched and adds Ctrl-X Ctrl-P instead.

**Using Atuin?** Keep its Up/Ctrl-R and bind a separate key instead:

```zsh
__histdx_insert() {
  local cmd
  cmd=$(histdx pick --query "$BUFFER") || return
  BUFFER=$cmd
  CURSOR=${#BUFFER}
  zle reset-prompt
}
zle -N __histdx_insert
bindkey '^X^P' __histdx_insert
```

Put that at the end of `~/.zshrc`, after Atuin's init, then `source ~/.zshrc`. Press **Ctrl-X Ctrl-P** at the prompt; the selected command is inserted but not executed. See **[Insert a command without running it](picker.md)** for the full explanation, verification and troubleshooting.

Details, including what it does to `SAVEHIST` and how the spool rotates: **[Capture](capture.md)**.

### Option B: Atuin

```sh
brew install atuin
atuin init zsh                 # follow Atuin's installer for other shells
histdx init --remove             # remove the histdx hook if it was installed
```

Open a new shell. `histdx` imports Atuin's database incrementally on every launch. Do not run `atuin import auto` to backfill until you read the duplicate note in [Capture](capture.md#switching-to-atuin).

### Option C: flat files only

Do nothing. `histdx` re-imports a flat file when its size or mtime changes, so the timeline stays current. Bash only writes the file at the end of a shell session by default; add `PROMPT_COMMAND="history -a${PROMPT_COMMAND:+; $PROMPT_COMMAND}"` if you want new commands visible before then. You will not get directories or exit codes, and the review will say **no directory context** rather than invent them.

## Keep importing in the background

A capped shell history can discard commands before you next open histdx. Install the scheduled importer once:

```sh
histdx service install       # every 15 minutes; launchd or systemd --user
histdx service status
```

On macOS it is a launchd user agent with logs in `~/Library/Logs/histdx.log`. On Linux it is a systemd `--user` timer; on a headless server use the cron fallback in **[Background import](service.md)**. Remove it with `histdx service uninstall`.

## Check your setup

```sh
histdx doctor
```

It reports:

- database path, size, event count, span
- where the events came from
- shell history limits (`SAVEHIST`, append behaviour)
- capture hook state, spool size, rotation, last recorded command
- context coverage: what fraction of recent commands have exit codes and cwd
- findings and exact fixes

`histdx doctor` is also where the "only N days tracked" warning comes from. It is based on your data span, not your configuration; see [Troubleshooting](troubleshooting.md#why-only-n-days).

## Existing history and secrets

Credential-looking values are scrubbed before insertion, but rules improve and older rows are not rewritten automatically. Scan what is already stored:

```sh
histdx secrets                 # summary, read-only
histdx secrets --details       # masked matches and rule names
histdx secrets --apply         # back up, scrub the database, purge the raw spool
histdx secrets --sources       # also report shell/Atuin matches, read-only
```

`--details` shows the full masked command (wrapped), value length, and fingerprint; add `--peek` to reveal only the first/last few characters of a long value. `--apply` writes a private backup first; delete it when you have verified the scrub. The backup still contains the original values. See [CLI reference](commands.md#histdx-secrets---details---peek---sources---json).

## The five-minute tour

1. Open the timeline. Move with `←`/`→` one day, `j`/`k` one week. The heatmap and the day panel update.
2. Press `enter` on a busy day. You get sessions, not a wall of commands.
3. Press `s`. The full timeline: every session, newest first, grouped by day.
4. Press `v`. The review for that day; `tab` switches to the week; `y` copies it.
5. Press `/` and type part of a command. Results are newest-first; `ctrl+l` labels the selected command; `enter` opens it.
6. Press `c`. The catalog: families like `docker compose up` with success rates. Press `l` on one to name it.
7. Press `b` to see saved guides. In a day's session list, `b` saves the selected session as a guide.
8. Before an install, run `histdx guide start "Install X"`; after it, `histdx guide save` opens a draft review where you can drop noise and add notes.
9. Press `?` anywhere for the keymap.

## Where things live

| Path | Contents |
| --- | --- |
| `histdx.db` | events, labels, guides, open guide draft, meta (import cursors, fingerprints) |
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
histdx service uninstall        # stop the background importer, if installed
histdx init --remove            # remove the zsh capture block, if installed
```

Then remove the binary with the same tool that installed it:

```sh
brew uninstall histdx           # macOS / Homebrew
# or, from a .deb / .rpm:
sudo dpkg -r histdx
sudo rpm -e histdx
# or, if you used `make install`:
rm ~/go/bin/histdx
```

Remove the local data separately; this deletes events, labels and guides:

```sh
rm -rf "$HOME/Library/Application Support/histdx"       # macOS
rm -rf "${XDG_DATA_HOME:-$HOME/.local/share}/histdx"    # Linux
```

If you used Atuin, removing histdx does not touch Atuin's database or your shell history files.

Next: **[Timeline](timeline.md)** or jump to **[Keyboard](keyboard.md)**.
