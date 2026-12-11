# Sessions and review

A session is a stretch of work in one project. It is the unit behind the day view, the stream and the review.

## How sessions are split

Three rules, applied in order to the event stream:

1. A gap of **more than 20 minutes** starts a new session, regardless of directory.
2. A gap of **more than 5 minutes** starts a new session if the project changed from the **previous command**.
3. Otherwise the command joins the current session.

The thresholds are strict: exactly 5 minutes and exactly 20 minutes do not split.

| Gap since previous command ended | Same project | Different project |
| --- | --- | --- |
| 2 minutes | same | same |
| 6 minutes | same | **new session** |
| 15 minutes | same | **new session** |
| 21 minutes | **new session** | **new session** |

The gap is measured from the previous command's **end** (start + duration), capped at 10 minutes so a forgotten `tail -f` cannot swallow the afternoon. Commands imported with estimated timestamps are spaced one second apart, so a flat-history batch normally forms one session.

On a machine without a git repository, every distinct cwd is its own project: moving from `/var/log` to `/etc/nginx` is a project change. Inside a repo, all subdirectories map to the repo root, so only leaving the repo — or a gap over 20 minutes — splits the session.

## Projects

The project is the nearest ancestor directory containing `.git`, starting from the recorded cwd. `.git` may be a directory or a file (worktrees). No repo, no problem: the project is the cwd itself. Display uses the basename (`~/Code/vespid` → `vespid`).

Within a session with several projects, the winner is weighted by **measured command time**, with a one-second floor per command so instant commands still count. A project must have at least **60%** of that weight to name the session. Otherwise the label is `mixed · top +N` while the largest project remains the grouping key for reviews.

Sessions dominated by commands without a directory (flat-file imports) get `—`. When a session mixes old flat events with new hook/Atuin events, the project is chosen from the events that **do** have a directory, so a recent session correctly shows `histdx` instead of `—`.

## Retries

Within a session, a command family that **failed and later succeeded** becomes a retry:

```
retried make build 2×
```

A family that only failed (never succeeded in that session) is not called a retry. This is what makes the review feel observant without a model.

## Day view

`enter` on the timeline opens the day's sessions, newest first. Each card shows:

- time range and project in a labeled table (`TIME`, `PROJECT`, `SPAN`, `CMDS`, `FAILED`)
- wall duration, command count, failures
- top tools and the strongest retry, indented under the project

`enter` opens the session's commands (newest first, `o` to reverse), `v` reviews the day, `esc` returns.

## Stream

`s` from the timeline is the same sessions, across all days, newest first, grouped by day headers. It is the "what was I doing back then" view. `enter` opens a session, `v` reviews its day, `j`/`k` walk backwards.

If 80% or fewer of sessions have a directory, the project column is hidden and a hint explains how to get it (Atuin, or the zsh hook). Pre-hook sessions show `—` when the column is visible.

## Review (`v`, or `histdx review`)

Day by default; `tab` toggles the week containing the selected day.

```
histdx · week of Dec 8
11h 42m across 19 sessions · 1,204 commands · 4 projects

PROJECTS
vespid     6h 08m  ██████████████████
lsdx       2h 41m  ████████
portdx     1h 37m  █████

failed 71 (6%) · retried `make build` 4× · longest focus 1h 46m
busiest Wed Dec 9 · 22 commands
```

- **Wall time** is the sum of session spans.
- **Projects** are sorted by wall time; time is attributed to the session's weighted project. `mixed · …` sessions are grouped under their largest project.
- **Failures** count only commands with a known exit code. If some commands have no exit code, the line says `of known`.
- **Retries** are aggregated across sessions and capped at three.
- **Longest focus** is the longest single session.
- **Busiest day** appears for week reviews.

`y` copies the block as plain text for Slack/standup. `←`/`→` move a day (or a week), `t` jumps to today.

## Honesty rules

- No estimated hours. Wall clock from timestamps; nothing invented.
- No success percentage when no exit codes exist — the line reads "exit codes not recorded".
- No projects when no cwd exists — the section is omitted and a hint appears instead.
- Sessions are structural, not semantic: a session is not labelled "debugging nginx" because that would require guessing.

## CLI

```sh
histdx review                     # today
histdx review --day 2026-12-06
histdx review --week              # the week containing today
histdx review --week --day 2026-12-08
```

The text is identical to what `y` copies.

Next: **[Catalog](catalog.md)**.
