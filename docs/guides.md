# Guides

A **guide** is a named, ordered sequence of commands with a note: an install recipe, a deploy runbook, the steps you took to get a service running. It is different from a [label](catalog.md): a label names one command family with `{slots}`; a guide keeps a whole narrative.

histdx does not record anything twice. Commands are already in your history with their time, directory and exit code. A guide is a curated copy of a slice of that history, stored in the local database and exportable as Markdown.

## Save one after the work

The easiest way is retrospective — you do not need to remember a start marker.

```sh
histdx guide save --last 25 "Install Postgres 17"
histdx guide save --session last "Install Postgres 17"
histdx guide save --last 20 --note "Local dev server; the brew formula is keg-only." "Install Postgres 17"
```

With no source flag, `guide save` uses the most recent session. A session is a stretch of work in one project (see [Sessions](sessions.md)), which is usually exactly the install you want.

`--last N` takes the newest N commands rather than a session. Both modes leave out:

- commands run by AI coding agents (add `--agents` to include them),
- histdx's own `histdx ...` invocations,
- empty commands.

Failed commands are kept, with their exit code. Installs often include a wrong turn worth remembering.

To include commands an AI agent ran, use `--agents` (or launch the TUI with `--agents`):

```sh
histdx --agents guide save --last 25 "Install Postgres 17"
```

Use `--dry-run` to preview the steps without saving:

```sh
histdx guide save --last 25 --dry-run "Install Postgres 17"
```

`--force` replaces an existing guide with the same name (names are case-insensitive).

## Record one live

When you know you are about to install or deploy something, start a guide first:

```sh
histdx guide start "Install Postgres 17"
# ... do the install ...
histdx guide save
```

`guide start` stores only a timestamp and the name; it does **not** start a second recorder. `guide save` freezes the range at that moment and opens the draft review.

```sh
histdx guide status        # name, elapsed time, steps so far
histdx guide cancel        # discard the open guide
histdx guide start --replace "Another guide"   # discard the open one and start over
```

Only one guide can be open at a time. `guide status` works before the range is frozen by counting commands since the start; after the first `guide save` it reports the frozen steps.

### The draft review

`guide save` freezes the commands and opens a TUI review (or `--yes` saves without it):

| Key | Action |
| --- | --- |
| `space` | keep or drop the selected step |
| `o` | mark the step optional |
| `e` | edit the step's note |
| `n` | rename the guide |
| `i` | edit the guide's note |
| `s` / `enter` | save the guide |
| `ctrl+r` | save, replacing a guide with the same name |
| `d` | discard the draft (asks first) |
| `esc` | leave the draft open and come back later |

Dropped steps and notes are saved in the draft, so leaving the review does not lose them. The commands stay in your history either way.

### Trimming the range

If you forget to stop, the guide stays open. On the timeline, histdx shows an **open guide** notice; `histdx doctor` and `histdx guide list` show it too. You can close the range at a specific time:

```sh
histdx guide save --at "15:42"
histdx guide save --at "2h ago"
histdx guide save --at "2026-12-11 15:42"
```

`--at` re-freezes the steps from the start to that time, so do it before you have made review edits you want to keep.

If you forget to start, use the retrospective save above. If you forget both, save a session or the last N commands. No marker is required.

### Forgot to stop, and forgot the guide exists?

Nothing is lost. The open guide is a row in `histdx.db`; it is shown on the timeline and in `histdx doctor` until you `save` or `cancel` it. If the terminal crashed, the same notice appears next time.

### Agent-run installs

By default guides include only commands you ran. If an AI agent did the install, use `--agents`:

```sh
histdx guide start "Install Postgres 17"
# ... agent runs commands ...
histdx --agents guide save --yes
```

The saved guide contains the agent commands; your normal timeline keeps hiding them.

## Save one from the TUI

Open a day (`enter`), select a session, and press **`b`**. histdx suggests a name from the project and time; edit it, add a one-line note, and press `enter` again. The new guide opens immediately.

Press **`b`** on the timeline to open the guide list. `enter` opens a guide, `j`/`k` move, `d` removes it, `esc` goes back.

Inside a guide:

| Key | Action |
| --- | --- |
| `j` / `k` | move between steps |
| `ctrl+d` / `ctrl+u` | page |
| `g` / `G` | first / last step |
| `y` | copy the whole guide as a script |
| `Y` | copy the selected step |
| `m` | copy the guide as Markdown |
| `d` | remove the guide (asks first) |
| `esc` | back to the list |

## Read and export

```sh
histdx guide list
histdx guide show "Install Postgres 17"
histdx guide show "Install Postgres 17" --script
histdx guide show "Install Postgres 17" --md
histdx guide export "Install Postgres 17" -o install-postgres.md
```

`show` prints a numbered list with the directory each command ran in and any non-zero exit code. `--script` prints only the commands, in order, ready to paste or pipe into a shell. `--md` and `export` produce a Markdown document you can commit, paste into a README, or keep in a notes app:

```md
# Install Postgres 17

> Local dev server; the brew formula is keg-only.

_6 steps · saved Dec 11, 2026 · from session_

1. `brew install postgresql@17`  
   _in `~/Code/app`_
2. `brew services start postgresql@17`  
   _in `~/Code/app`_
3. `createdb myapp`  
   _in `~/Code/app` · exit 1_
```

## Remove

```sh
histdx guide rm "Install Postgres 17"
```

The commands stay in your history; only the guide is removed.

## What is stored

A guide stores its name, note, source, creation time, and for each step the command, working directory, exit code and original timestamp. Commands are copied, not referenced, so a guide survives event cleanup and can be edited later.

Guides live in the same `histdx.db` as events and labels. They are **not** part of the JSONL `histdx export` yet; use `histdx guide export` for a portable copy. Backup is still local-only: nothing leaves the machine unless you export it.

## Not yet

- Running a guide step-by-step (Phase 3). `--script` is the safe primitive today: read it, then run it yourself.
- Editing a *saved* guide's steps. Use the draft review before saving; after that, delete and re-save, or edit the Markdown export.
- Guides in the JSONL export. `histdx guide export` is the portable copy for now.
