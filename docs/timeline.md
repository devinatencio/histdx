# Timeline

The timeline is the default screen. It answers "when did I work, and what was I doing?"

## Two visualisations, chosen by data

**Under 56 days of history**: a full-width daily pulse chart. A year-shaped calendar with 20 lit cells reads as "you do nothing"; the pulse is honest about a short span and fills the width.

```
       ████        ████    ████    ████            ████
       ████        ████    ████    ████        ████████
   ████████████    ████████████████    ████████████████
   Nov 21                                  Dec 1
   peak 313 · Sun Dec 6
```

**56 days or more**: the GitHub-style calendar, 12–53 weeks wide, Monday-first, with month labels and a density sparkline.

- Cell width adapts from 1 to 4 columns so a short grid still uses the panel.
- Colour levels are **quantiles of your own day counts** (25th/50th/75th/92nd percentiles), not fixed buckets, so a 12-command day can light up if that is busy for you.
- Days before your first event and after today are blank, not "zero activity".
- `less … more` legend, and the selected day is highlighted.

## Scrubbing

| Key | Action |
| --- | --- |
| `←` `→` / `h` `l` | one day |
| `↑` `↓` / `j` `k` | one week |
| `g` / `G` | first / last day with data |
| `t` | today (clamped to your range) |
| `y` | copy that day's commands as text |

The right-hand (or lower) panel follows the selection:

- date and command count, failed count
- top tools with proportional bars
- directories (only when cwd exists)
- recent commands from that day

## Day view (`enter`)

Sessions for the selected day, newest first:

```
histdx · day · Thu Dec 10, 2026 · 3 sessions · 2h 41m · 214 commands
▌ 12:06–12:24  web        18m · 7 commands
    git · go · make
  10:51–11:13  portdx     22m · 7 commands · 1 failed
    git · go · make
```

- `j`/`k` move between sessions.
- `enter` opens that session's commands (newest first; `o` flips to oldest-first).
- `v` opens the review for that day.
- If **no** session has a working directory, the project column is hidden and a hint explains how to get it.

Each session's second line shows its top tools and, when relevant, a retry such as `retried make build 2×`.

## Stream (`s`)

Every session, newest first, grouped under day headers:

```
Thu Dec 10
▌ 19:34–21:36  histdx       2h 03m · 98 commands · 1 failed
  16:49–16:49  —          0m · 1 command
Wed Dec 9
  17:27–17:33  lsdx       6m · 13 commands
```

- `j`/`k`, `ctrl+d`/`ctrl+u` page, `g`/`G` ends.
- `enter` opens the session's commands; `v` reviews its day; `esc` returns.
- Day headers are not selectable; the cursor only lands on sessions.
- The project column is hidden unless more than 80% of sessions have a directory. Pre-hook sessions show `—` if the column is visible.

## Ordering, everywhere

The whole app is newest-first: search results, the stream, day sessions, and a session's commands. The one place a narrative order matters more is a session replay, so `o` flips the command list to oldest-first and the header shows which order is active.

See **[Sessions](sessions.md)** for the rules that define a session, and **[Keyboard](keyboard.md)** for the full keymap.
