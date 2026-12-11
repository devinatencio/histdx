# Use cases

Eight things `histdx` is actually for. The capture column says what the workflow needs to be at its best.

## 1. "What was that command?" — capture: any

You remember a fragment, not the command.

1. `/` and type the fragment (`docker compose`, `geoip`, `pg_dump`).
2. Results are newest-first, so the version you used most recently is at the top.
3. `enter` for the full command, cwd, exit code and neighbours.
4. `y` copies it; `ctrl+l` names the family so next time it is one keystroke.

With only flat history, you still get the command and timestamp; cwd and exit show `—`.

## 2. "I broke something last week" — capture: Atuin or hook

You need the exact sequence around a failure.

1. Search for the thing (`nginx`, `cert`, `migrate`).
2. Rows with a known failure show `✗`.
3. Open the one that failed. **Around it** shows the commands immediately before and after — often the fix.
4. **Pattern** tells you whether this command usually succeeds and where you run it.

Flat history cannot tell you which attempt failed, so this is where a recorder earns its place.

## 3. On-call recall — capture: Atuin or hook

It is 3am and you need the exact `kubectl`/`ssh`/`psql` incantation.

1. `c` opens the catalog; filter `/kubectl`.
2. Read the family, its success rate and its common directory.
3. `enter` shows every occurrence, newest first.
4. `r` runs it after a confirmation in the usual directory; `y` copies it.

## 4. Standup, or a Friday retro — capture: Atuin or hook (better with cwd)

You want to say what you actually did, without reconstructing it.

1. `v` on today, `tab` for the week.
2. `y` copies:

```
histdx · week of Dec 8
11h 42m across 19 sessions · 1,204 commands · 4 projects
vespid  6h 08m ...
failed 71 (6%) · retried `make build` 4× · longest focus 1h 46m
```

3. Or from a script: `histdx review --week`.

The numbers are derived (wall time, known exits, retries), not estimated.

## 5. Returning to a project after a week — capture: Atuin or hook

"Where was I?"

1. `s` opens the stream; jump to the day you left (`g`/`G`, `j`/`k`).
2. Open the last session in that project.
3. Read the commands oldest-first (`o`) to replay the sequence, or newest-first to see the last state.
4. `v` reviews the day you left.

## 6. Building a runbook — capture: any

Your history already contains the deploy, the dump, the rollout. Name them.

1. `c`, find `docker compose up` / `kubectl rollout restart` / `pg_dump`.
2. `l` names the family and edits the template:
   `kubectl rollout restart deploy/{service} -n {namespace}`.
3. `r` opens the slot picker with the services and namespaces you have actually used.
4. `histdx run "deploy api" --set service=api --set namespace=prod` in a script.

Runs are recorded as source `histdx`, so runbook usage shows up in the timeline, sessions and weekly review, and counts toward the family's success rate.

This is the difference between an alias (a fixed string you must maintain) and a recipe (derived from what you actually run).

When the runbook is a *sequence* rather than one command, save the whole block:

1. Start it before the work: `histdx guide start "Install Postgres 17"`.
2. Do the install, then `histdx guide save`. The draft review lets you keep or drop each command, mark optional steps and add notes.
3. Later, `histdx guide list`, then `histdx guide show "Install Postgres 17" --script` to get the commands back in order.

If you forget to start, open the day and the session where you installed it and press `b`, or run `histdx guide save --last 25 "Install Postgres 17"`. A guide keeps the working directory and exit code of each step and can be exported as Markdown. See [Guides](guides.md).

## 7. Understanding your own habits — capture: any

- `histdx stats`: top tools, hour-of-day histogram, busiest day.
- `v` week review: project time, failure rate, retries, longest focus.
- Timeline: which weeks were heavy, which days were empty.

No productivity score, no streak guilt — just the shape of the work.

## 8. Auditing what was captured — capture: any

- `histdx doctor` shows what sources contributed, how many commands were scrubbed, and whether context is being recorded.
- `histdx secrets --details` finds values the current rules would mask in existing rows, labels, guides and the spool. `--apply` backs up and rewrites them; `--sources` also scans shell/Atuin files read-only.
- Search for a token you may have typed (`export`, `token`, `password`) and confirm the value is `[redacted]` in the detail pane.
- `histdx capture compact` discards raw spool text immediately.

Everything is local; there is nothing to audit on a server.

## What each feature needs

| Feature | Flat files | Hook | Atuin |
| --- | --- | --- | --- |
| Calendar / stream / sessions | yes | yes | yes |
| Project column | no | yes | yes |
| Exit codes / success rates | no | yes | yes |
| Retries | no | yes | yes |
| Weekly review with projects | partial | yes | yes |
| Slots from observed values | yes | yes | yes |
| Guides | yes | yes | yes |
| Cross-machine | no | no | yes (Atuin sync) |

Next: **[Architecture](architecture.md)**.
