# Capture: where the data comes from

`histdx` is only as good as the data underneath it. This page explains the sources, what each records, and how to keep exactly one recorder.

## What each source knows

| Source | Timestamps | Exit code | cwd | Duration | Notes |
| --- | --- | --- | --- | --- | --- |
| Atuin | yes | yes | yes | yes | hostname and session too; optional E2E sync |
| zsh hook (`histdx init`) | yes | yes | yes | yes | zsh only; zero fork |
| zsh extended history | yes | no | no | partial | `EXTENDED_HISTORY` timestamps; plain lines use an estimated file time |
| bash | yes* | no | no | no | *exact only with `HISTTIMEFORMAT`; otherwise estimated from the file mtime |
| fish | yes | no | no | no | YAML-ish history file |
| McFly | yes | no | no | no | `commands` table |
| `histdx run` / TUI run | yes | yes | yes | yes | commands histdx itself launched |

## Priority and deduplication

1. **Atuin wins.** If an Atuin database exists, flat files are skipped on every import. Flat commands that Atuin has backfilled would otherwise duplicate.
2. **The hook wins over flat.** A hook event replaces a flat copy of the same command within ±2 seconds — the hook's copy has cwd, exit and duration.
3. **Across sources in one import**, events with the same command in the same wall-clock minute are collapsed, but repeats within one source are preserved (people really do run `ls` three times).
4. Flat files are re-imported when their size or mtime changes (a stat per source otherwise). The fingerprint is stored in `meta`. On import, a flat event is dropped if a hook or Atuin event with the same command exists within two seconds — otherwise removing the hook would duplicate the flat file's copy. `histdx dedupe` cleans rows collected before this check.

## The zsh hook

```sh
histdx init            # preview; no changes
histdx init --write    # backup ~/.zshrc, install
histdx init --print    # print the block, e.g. for dotfiles
histdx init --remove   # remove the block
```

What it does:

- `preexec` records the command, start time and timestamp.
- `precmd` records the exit code (captured first, before anything can clobber `$?`), the duration, and the working directory.
- Writes one line with shell builtins only (`print`), so the prompt does not spawn a process.
- Skips commands starting with a space (the shell convention for "don't record this"), and skips `histdx` itself so the tool does not pollute its own history.
- Preserves `$?` for the next `precmd` hook, because prompt themes read it.
- Adds `HISTSIZE=200000`, `SAVEHIST=200000` and `EXTENDED_HISTORY INC_APPEND_HISTORY SHARE_HISTORY` **only if yours are below 200k**. Removing the hook removes these lines too.

`histdx init` is idempotent: re-running replaces the block instead of stacking it. The previous rc file is at `~/.zshrc.histdx.bak`; `--remove` writes a timestamped backup.

Add `--keys` to also bind Up and Ctrl-R to `histdx pick`. The widget embeds the absolute path of the binary (override with `HISTDX_BIN`), so it works without `PATH` setup. It overrides the shell's default Up/Ctrl-R; do not combine it with Atuin's own keybindings.

### Spool format

`$DATA_DIR/capture.log`, one line per command:

```
ts <TAB> duration_ms <TAB> exit <TAB> cwd <TAB> command
```

Backslash, tab, carriage return and newline are escaped in the two text fields. A line is only consumed once it ends in a newline, so a half-written command is never ingested.

The cursor is a byte offset in SQLite, not in the file's memory. A shell holding the file open cannot lose data.

### Rotation

- The spool rotates at **8 MB** by default (`HISTDX_CAPTURE_MAX_BYTES` overrides).
- Rotation happens **only after every byte is in SQLite**.
- The previous generation is kept as `capture.log.1` until the next launch; bytes written into the renamed inode are drained from the recorded offset, then the file is deleted. This catches a write that was in flight during the rename.
- `histdx capture compact` forces a rotation now (useful to drop raw text immediately).
- The spool is created `0600` and chmodded `0600` on ingest.

`histdx doctor` shows the active spool, the rotation limit, a pending rotated generation, and how many recent commands have exit codes and cwd.

## Runs launched by histdx

`histdx run` and the TUI launch commands through a shell, but they are not typed into a shell, so the capture hook would only ever see the wrapper. Instead histdx records the child itself: when it exits, an event with source `histdx` is inserted containing the assembled command, its exit code, duration and working directory. It goes through the same redaction as everything else.

- The hook skips `histdx` invocations (including `./histdx` and absolute paths), so there is no duplicate wrapper row.
- A killed run records `exit = -1` with the elapsed duration.
- A run that never starts (bad directory, missing shell) records nothing.
- These events appear in the timeline, sessions, review, search and the catalog's success rate.

## Atuin

If Atuin is installed, `histdx` reads its `history.db` directly (read-only). It looks in `~/.atuin/data/history.db` (Atuin 18's default and the location of a custom `ATUIN_HOME`), then the standard macOS/Linux data directories. `ATUIN_DB` overrides the path.

Imports are **incremental by SQLite rowid**: Atuin 18 uses UUID primary keys, so histdx uses the table's implicit monotonic `rowid` as the cursor and skips rows with `deleted_at` set. If the local Atuin database is replaced or rebuilt (max rowid below the cursor), histdx detects it and re-reads from zero. Flat files are skipped whenever an Atuin database exists, even on launches with no new rows.

When Atuin is present it is **canonical**: importing it removes flat-file and hook copies of the same command within two seconds. The hook also refuses to add a command Atuin already recorded, so switching recorders does not double your history.

Atuin 18 also captures commands run by AI coding agents, tagged with the agent's name. histdx stores them (so `export` keeps them) but marks them as agent events and hides them from the timeline, search and picker by default. Use `histdx --agents` or `HISTDX_SHOW_AGENTS=1` to include them. `histdx doctor` reports how many are hidden.

### Switching to Atuin

Pick one recorder. Running both duplicates every command; `histdx doctor` warns.

```sh
brew install atuin
atuin init zsh
histdx init --remove
# open a new shell
histdx doctor      # source: atuin; hook: off
histdx import
```

Your existing histdx data stays. Atuin starts empty and records from install; histdx already has the past.

**Backfilling Atuin with `atuin import auto`** makes Atuin's Ctrl-R cover old history, but those rows arrive in histdx as Atuin events and duplicate the flat history histdx already has. histdx does not currently merge Atuin rows against existing flat rows. If you need this, keep reading in [Troubleshooting](troubleshooting.md#duplicates).

## Flat files only

Without Atuin and without the hook, histdx re-imports changed flat files and shows `—` for directories and unknown exit codes. The review says "no directory context" instead of guessing. This is the honest floor, not a failure.

## Bash and fish

- **bash**: exact timestamps exist only if `HISTTIMEFORMAT='%s'` was set **before** the commands ran. Without it, histdx still imports the commands using the history file's mtime as an estimated time (spread one second apart in file order) and marks them as estimated; add `HISTTIMEFORMAT='%s'` for exact new commands. Capture (cwd, exit code, duration) comes from Atuin. `histdx doctor` reads `.bashrc`, `.bash_profile` and `.profile` for `HISTSIZE`, `HISTFILESIZE`, `shopt -s histappend` and `HISTTIMEFORMAT`, and prints the exact fixes. `shopt -s histappend` only flushes the session at exit; add `PROMPT_COMMAND="history -a${PROMPT_COMMAND:+; $PROMPT_COMMAND}"` if you want new commands visible to histdx immediately.
- **zsh without `EXTENDED_HISTORY`**: plain history lines are imported the same way, with an estimated file time; `EXTENDED_HISTORY` gives exact times.
- **fish**: timestamps are recorded by default; cwd and exit codes are not. Use Atuin for context.
- The `histdx init` hook currently supports **zsh only**. Bash needs a `DEBUG` trap and fish needs a non-forking clock; both are future work. Atuin covers them today.

## Automatic import

A shell history file is capped by `HISTSIZE`/`HISTFILESIZE`/`SAVEHIST`. If histdx only runs when you open the TUI, a burst of commands can push older ones out of the file before histdx imports them. Two things prevent that:

- **Atuin or the histdx hook**: both record outside the capped shell file. Atuin keeps its own database; the hook appends to `capture.log`. histdx imports the retained source when it next runs.
- **The background importer**: `histdx service install` runs `histdx import --quiet` every 15 minutes through launchd (macOS) or systemd `--user` (Linux). That is close enough to continuous for a 10k shell file. Check it with `histdx service status`; remove it with `histdx service uninstall`. See **[Background import](service.md)** for the platform details, logs and cron fallback.

Flat files are re-read only when their size/mtime changes, and imports are idempotent, so the service is cheap when nothing has changed. Once an event is in `histdx.db` the shell cap no longer affects it.

## Privacy

- Everything is local: one SQLite file, `0600`, and the spool, `0600`.
- No telemetry, no network calls, no account.
- **Redaction happens before insertion**, never at display time. It masks AWS keys, GitHub/GitLab/npm/Stripe/OpenAI/Slack tokens, JWTs, Google API keys, webhook and bot URLs, private key blocks, credentials in URLs, query-string tokens, credential-named environment variables, `password: …`, `--password …`, `Authorization: Bearer …`, `curl -u user:pass`, `mysql -p…`, `sshpass -p`, and similar shapes.
- Scrubbed commands are marked in the detail pane; `histdx doctor` counts them.
- Rules improve over time, but old rows are not silently rewritten. `histdx secrets` scans stored events, labels, guides and the spool with the current rules; `histdx secrets --details` shows the full masked command plus a length/fingerprint, and `--peek` reveals only the first/last few characters of long values. `histdx secrets --apply` backs up the database, rewrites matches, re-keys dedupe and vacuums. `--sources` scans shell history and Atuin read-only. See **[CLI reference](commands.md#histdx-secrets---details---peek---sources---json)**.
- `histdx doctor` keeps showing a `secrets` finding until a clean scan or `--apply` records the current rule version.
- The spool contains raw text until it is ingested and rotated; it is `0600`, never uploaded, and bounded at roughly two generations of 8 MB. The background importer rotates it after every import, and `histdx capture compact` or `histdx secrets --apply` drops it immediately.
- Atuin's sync is optional and end-to-end encrypted; histdx never syncs anything.

### How masking works

Masking replaces the credential value, not the command:

```text
export AWS_SECRET_ACCESS_KEY=[redacted]
mysql -p[redacted] -u root app
curl -H 'Authorization: Bearer [redacted]' https://api.example.com
```

- The stored value is the masked string. `[redacted]` is the normal marker; a private-key block becomes `[redacted private key]`.
- The same pass runs at hook ingest, flat-file/Atuin import, `histdx run`, export and import, and `histdx secrets --apply`.
- The TUI detail pane and `histdx secrets --details` show the **masked** command. The detail output prints the full command, wrapped, plus the value length and a short SHA-256 fingerprint.
- `histdx secrets --details --peek` adds only the first/last three characters of values at least 16 characters long (four for 24+). The middle is never printed. Short values are never peeked.
- `--json` contains the same masked command, context, length and fingerprint; it does not contain the recovered value.
- `histdx secrets --apply` is the only operation that writes a raw copy: the backup database it creates before scrubbing still contains the original values. Delete it when you have verified the scrub.
- `--sources` reads shell history and Atuin but never masks or rewrites those files; it only reports what is there.
- Capturing a command with a leading space skips it entirely. Detection remains heuristic: an arbitrary bare value such as `echo hunter2`, an unknown token format, or a secret split across lines may not be recognised.

See **[CLI reference](commands.md#histdx-secrets---details---peek---sources---json)** for the scan and apply commands.

Next: **[Keyboard reference](keyboard.md)**.
