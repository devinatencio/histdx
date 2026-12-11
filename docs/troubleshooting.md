# Troubleshooting

## Why only N days?

The timeline hint appears while your **data span** is under 90 days. It is not about configuration: `histdx init` and Atuin record forward only, so they cannot create the missing past. The message disappears when the oldest event in the database is 90 days before the newest.

Flat history also silently truncates at `SAVEHIST` (zsh) or `HISTFILESIZE` (bash). `histdx doctor` prints the exact lines to add; they only affect the future. The only way to get older data back is to import a source that still has it (a backup, another machine, an export).

## Project shows `—`, or the column disappeared

`—` means the working directory was never recorded. Flat history files store commands and timestamps only. The project column is hidden entirely unless more than 80% of sessions have a directory, because a column of `—` is noise.

Fix: use Atuin, or install the zsh capture hook with `histdx init --write` if you use zsh. New commands gain cwd, exit code and duration; historical ones cannot.

## Duplicates

Two recorders are active. The usual case is the zsh hook **and** Atuin. `histdx doctor` reports:

> capture hook and atuin are both recording — commands will duplicate; keep one

```sh
histdx init --remove       # keep Atuin
# or uninstall Atuin      # keep the hook
```

A second case is `atuin import auto`: it backfills Atuin from `.zsh_history`, and those rows arrive in histdx alongside the flat rows histdx already imported. histdx does not currently merge Atuin rows against existing flat rows. If you need the backfill, the overlap will double until a merge ships; otherwise skip it — histdx already has the past.

A third case is `histdx import --flat` while a hook or Atuin is active. That flag forces a flat merge by design.

When the hook block is removed with `histdx init --remove`, the next run sees no hook and re-imports the flat file, which duplicates commands the hook had already recorded. New flat imports now drop copies of commands a richer source recorded within two seconds. For history collected before that fix:

```sh
histdx dedupe --dry-run   # count
histdx dedupe             # remove the flat copies, keep the hook/atuin ones
```

## My label disappeared, or a new one replaced it

Labels are **one per command family** (`signature`). `histdx label add` with the same signature but a different name is refused unless you pass `--force`. The TUI's label form edits the existing label in place, so it does not need the flag.

If you removed history that a label pointed at, the label remains and is marked `stale`; its template still works.

## Search order looks wrong

Search is **newest-first** by default. Press `ctrl+s` for best-match ordering; the footer shows `newest` or `best match`. Identical commands are collapsed with `×N`; `ctrl+a` shows every occurrence.

## `histdx run` refuses

- **`refusing to run without confirmation; pass --yes`** — stdin is not a terminal (piped, cron, CI). Add `--yes`.
- **`slot "x" has no value and stdin is not a terminal`** — provide `--set x=value` (repeatable).
- **`no slot "x" in this template`** — the `--set` name does not match any `{slot}`. The error lists the real slots.
- **`no label named …`** — run `histdx run --list`; names are case-insensitive but must otherwise match.

`histdx run` does not ask when `--print` is used, since nothing executes.

## Runs in my history

A command launched by `histdx run` or the TUI **is** recorded, as source `histdx`, with the real command, exit code, duration and cwd. The shell hook skips `histdx` invocations (including `./histdx`), so you should not see a duplicate wrapper row. If you do, you are running an older hook: re-run `histdx init --write` and open a new shell.

## `No history found`

`histdx` looked for Atuin, `$HISTFILE`/`~/.zsh_history`, `~/.bash_history`, fish history and McFly, and found nothing readable.

- Check that the file exists and has content.
- Set `HISTFILE=/path/to/history` if your shell stores it elsewhere.
- bash history without timestamps is imported with an estimated file time; add `HISTTIMEFORMAT='%s'` for exact new commands.
- `histdx doctor` shows what it detected.

## New commands don't appear yet

If histdx is importing flat `~/.bash_history`, bash does not write the file after every command. `shopt -s histappend` only appends the session when the shell exits. Quitting and reopening histdx does not flush another shell's in-memory history.

Add this to `~/.bashrc` to append each command at the next prompt:

```bash
shopt -s histappend
PROMPT_COMMAND="history -a${PROMPT_COMMAND:+; $PROMPT_COMMAND}"
```

Then a new command is in `~/.bash_history` before the prompt returns, and `histdx` or `histdx import` sees it on its next run. Atuin does not have this delay; the zsh capture hook writes to its spool immediately. The background importer only consumes the file, so it cannot bypass this.

Check with:

```sh
tail -5 ~/.bash_history
histdx import
histdx doctor
```

## Bash history has no timestamps

Bash only writes exact timestamps when `HISTTIMEFORMAT` is set **before** the commands run. histdx does not throw the old commands away: it imports them using the history file's modification time, one second apart in file order, and marks those events as **estimated** (shown in the command detail and counted by `histdx doctor`). They are searchable, but their dates are approximate.

Versions up to 0.20.3 could import the same untimed commands again when the file's mtime moved, creating a second estimated batch. **0.20.4** gives estimated commands a stable occurrence identity, so reimports no longer duplicate. To clean up an existing database:

```sh
histdx import --reset-approx
```

This deletes estimated rows and reimports the flat history once. Commands still in the file come back; commands already rolled out cannot be recovered.

Set this for exact new commands:

```bash
# ~/.bashrc
HISTTIMEFORMAT='%s'
HISTSIZE=200000
HISTFILESIZE=200000
shopt -s histappend
```

Only new commands gain timestamps; existing lines cannot be placed on a timeline. `histdx doctor` reports the same and prints these lines. For cwd, exit codes and durations on bash, use Atuin.

## Up arrow doesn't open the picker

- It is opt-in: install with `histdx init --write --keys`, then open a new shell. `histdx init --keys` alone only previews; `histdx doctor` shows `keys off` until the `--write` run.
- The block embeds the binary's absolute path. If you moved `histdx`, re-run `histdx init --write --keys`, or set `HISTDX_BIN=/path/to/histdx`.
- It binds Up and Ctrl-R. Atuin or fzf may bind the same keys; keep one.
- On bash there is no hook installer. Bind Ctrl-R manually:

```bash
__histdx_pick() {
  local cmd
  cmd=$(command histdx pick --query "$READLINE_LINE") || return
  READLINE_LINE=$cmd
  READLINE_POINT=${#READLINE_LINE}
}
bind -x '"\C-r": __histdx_pick'
```

Up arrow binding in bash depends on the terminal's escape sequences and is not installed for you.

## A command is in history that I didn't want recorded

Prefix it with a space. Atuin treats a leading space as a one-off exclusion, and the histdx hook ignores such commands too. For zsh's own history file, add:

```zsh
setopt HIST_IGNORE_SPACE
```

Already recorded? Atuin can delete matching entries with `atuin search --delete 'the command'`.

## Agent commands are in my timeline

histdx imports Atuin's AI-agent rows but hides them by default, so the timeline, search and picker stay yours. `histdx --agents` (or `HISTDX_SHOW_AGENTS=1`) includes them; `histdx export` always does. To stop Atuin recording agent commands at all, run `atuin setup --only --no-agent-history`; re-enable with `atuin setup --only --agent-history --agents opencode`.

## How do I keep history if I don't run histdx every day?

Install the background importer so a capped shell file cannot roll over first:

```sh
histdx service install
histdx service status
```

macOS uses launchd; Linux uses a systemd `--user` timer. On a headless server without a user systemd session, use cron:

```cron
*/15 * * * * /usr/bin/histdx import --quiet
```

See [Background import](service.md) for the plist/unit paths, logs, interval changes and uninstall commands. Atuin is the alternative: it keeps its own database independent of `HISTSIZE`.

## How do I save an install guide?

Open the day, select the session, press `b`, name it. Or start one before the work:

```sh
histdx guide start "Install Postgres"
# ... install ...
histdx guide save
```

`guide save` opens a draft review: `space` drops a noisy step, `e` adds a note, `s` saves. Forgotten to stop? The timeline and `histdx doctor` show the open guide; `histdx guide save --at "15:42"` trims the end, or `histdx guide cancel` discards it. Forgotten to start? Save the session or `histdx guide save --last 25 "Install Postgres"`. Read it later with `histdx guide show "Install Postgres" --script`, or export Markdown with `histdx guide export`. See [Guides](guides.md).

## The timeline is bars, not a calendar

Under 56 days of data, a calendar would be almost entirely empty, so histdx uses a full-width daily pulse. The calendar appears once the span justifies it.

## I may have stored a secret

`histdx secrets` scans stored commands, labels, guides and the raw spool with the current rules. Add `--details` for the full masked command (wrapped), length and fingerprint; add `--peek` to reveal only the first/last few characters of long values. `--apply` backs up the database, rewrites matches, re-keys dedupe and purges the spool. `--sources` also reports secrets in zsh/bash/fish/McFly history and Atuin read-only; histdx does not modify those files. See [CLI reference](commands.md#histdx-secrets---details---peek---sources---json).

## The spool is large

`capture.log` rotates at 8 MB (`HISTDX_CAPTURE_MAX_BYTES` to change). A previous generation (`capture.log.1`) is kept until the next launch to catch writes that were in flight during rotation. `histdx capture compact` forces a rotation now, and the background importer rotates after every `import --quiet`. Raw spool text is discarded on the next ingest after rotation; the database keeps the redacted copy. `histdx secrets --apply` ingests and purges both generations in one step.

Deleting `capture.log` while a shell has it open is safe for that shell (appends recreate it), but unread bytes are lost. Use `histdx capture compact` instead.

## `histdx init` says zsh is the only supported shell

The hook is zsh-only today. On bash or fish, use Atuin; histdx imports its cwd, exit codes and durations. `histdx init --print` still prints the zsh block if you want it for reference or a dotfiles repo.

## The database is locked or unreadable

histdx opens Atuin's database **read-only**, so concurrent Atuin writes are fine. histdx's own database uses WAL and is only written by histdx processes. If a second histdx is importing at the same moment, writes serialize; retry.

## I want to reset everything

```sh
rm -rf "$HOME/Library/Application Support/histdx"   # macOS
# or: rm -rf "${XDG_DATA_HOME:-$HOME/.local/share}/histdx"
histdx
```

This removes events, labels and cursors. It does not touch Atuin's database or your shell history files. Run `histdx import` (or just open the TUI) to rebuild from available sources.

## Labels don't sync across machines

Correct: only history is imported, and labels live in the local SQLite file. Atuin syncs commands, not histdx's labels. Recreate labels per machine, or copy the `labels` table:

```sh
sqlite3 old.db "select name, signature, template from labels;" > labels.txt
```

## Why is a command's success rate missing?

Success rates use **known** exit codes only. Flat history has none; the UI shows `—` (catalog) or "no exit codes recorded" (detail) rather than pretending everything worked. Reviews say `of known` when coverage is partial.

## Colour or animation is wrong

`histdx theme light` is for a white/light terminal and saves the preference; `histdx theme dark` forces the default palette, and `histdx theme auto` (the default) asks the terminal for its background. `--theme` is a one-off override and `HISTDX_THEME` overrides the saved file for the current environment. `--no-color` (or `NO_COLOR=1`) switches to glyphs; `--no-anim` disables the reveal. `TERM=dumb` also disables colour.

## Limits

- No Windows shell support.
- Capture hook: zsh only.
- Runs launched by histdx are not recorded.
- Labels and pins are local; no sync.
- Template slot inference is strict: only variants matching the template's literals contribute.
- No LLM narration yet. It is deliberately last: a session is a bounded object, so it can be added later without touching search or storage.
- No cloud service, account, telemetry or network call.
- Search is a linear scan; fine at current sizes, FTS later.
- The 90-day hint cannot be satisfied by configuration; only by data.

Next: back to **[Getting started](getting-started.md)**.
