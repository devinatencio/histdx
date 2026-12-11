# Search and command detail

Press `/` anywhere on the timeline. Type. Results update on every keystroke.

## What a query means

- Lowercased, split on whitespace. Every token must appear somewhere in the command **or** its recorded directory.
- Matching is substring-based, not fuzzy-first. `docker` matches `docker`, `docker-compose` and `dockerd`.
- Ranking (when you ask for it) rewards matches at word starts, matches early in the command, recent commands, frequently used commands, and commands that failed.
- A fuzzy subsequence pass exists for abbreviations (`dkr` → `docker`). It runs only when fewer than 8 exact matches exist and the query is at least 3 characters, and its results are always appended **below** exact matches — the two scoring scales are not comparable. Low-score scattered matches are rejected: a long `cat | grep` command does not match `docker` just because those letters appear somewhere in it. Fuzzy rows use `~` instead of `·` and the footer counts them separately.

## Ordering

| Order | How to get it | Use when |
| --- | --- | --- |
| **Newest first** | default | "What did I run recently that matches?" |
| **Best match** | `ctrl+s` | "Find the closest command to this phrase" |

The footer shows the active mode and the match count. `ctrl+s` re-orders the same match set; it does not change which rows match.

Newest-first is deliberate: history is a timeline, and the date column invites chronological reading. The `×N` collapse always keeps the most recent instance.

## Duplicates

Identical commands collapse into one row with a `×N` badge:

```
· Dec 10 19:37  docker ps ×6
```

"Identical" means whitespace-normalised, so `docker  ps` and `docker ps` collapse. Press `ctrl+a` to show every occurrence instead. The badge counts the collapsed copies; the row is the newest one.

## Result rows

```
▌ · Dec 10 21:11  cat ~/.zsh_history          ~/Code/histdx
  ✗ Dec 10 21:04  cat '~/Library/.../log'     ~/Code/histdx
```

- `·` normal exit, `✗` a recorded failure, `~` a fuzzy (non-substring) match, `?` not shown (unknown exits stay `·`).
- The cwd column appears when at least one event has a directory.
- `enter` opens the command, `ctrl+l` labels it, `ctrl+y` copies it, `esc` returns to the timeline.

## Detail

`enter` on a result (or on any command list) opens:

```
Sun Dec 6, 2026 · 12:06:48 · exit ? · zsh

  git remote add origin git@github.com:you/portdx.git

WHAT IT DOES  (heuristic — check the man page)
  git     version control
  remote  manage remotes
  add     argument
  origin  argument

PATTERN
  ran 1× · last 4d ago

AROUND IT
  ← 12:06  git commit -am "Initial Release"
  ← 12:06  git push
  → 12:06  git commit -m "Release 0.9.10"
```

- **Meta**: timestamp, duration if recorded, exit status, source (`zsh`, `hook`, `atuin`).
- **Explain**: known tools, known subcommands, common flags, paths and env assignments. It is a heuristic, not man pages, and says so. Subcommand groups are handled (`git remote add` is not explained as `git add`). Redacted arguments are marked.
- **Pattern**: how often this exact command ran, success over **known** exit codes only, when it last ran, and the most common directory.
- **Nearby**: tools you usually run around it in the same directory within 15 minutes.
- **Around it**: the two commands before and after in time, regardless of source.

Keys: `y` copy, `r` run (asks first), `l` label, `n`/`p` next/previous command in time, `j`/`k` scroll, `esc` back.

## Labelling from a result

`ctrl+l` on a selected result (or `l` in detail) opens the label form with:

- **family** derived from the command (`docker compose up`)
- **name** = the existing label's name if that family already has one, otherwise the family signature
- **template** = the exact command you selected, not the family's most common variant

If the family is already labelled, the form warns that saving replaces its template. `esc` returns you to search with the query and cursor intact. See **[Catalog](catalog.md#labels)**.

## Performance

Measured at 500,000 events with `histdx bench`:

- **Newest-first (default): 40µs–0.6ms.** It walks the timeline backwards and stops once the page is full, so it never scans the whole corpus for a common query.
- **Best-match (`ctrl+s`): 13–37ms.** It scores every match and sorts them. That is the cost of relevance ordering, and why it is a toggle.
- **Fuzzy fallback: ~33ms.** It only runs when exact matching found fewer than 8 rows, and it scans the most recent 200k commands rather than the whole history, so a typo cannot make typing lag.

Commands, directories and frequencies are precomputed at load time, and a query allocates almost nothing. See [Architecture](architecture.md#performance) for the full table.

Next: **[Sessions and review](sessions.md)**.
