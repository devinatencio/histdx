# Architecture

## Shape

```
                 ┌─────────────┐
  shell hook ───▶│ capture.log │──┐
  histdx run  ────▶│  runs.Record │  │
  Atuin db  ────▶│  (importer) │  │
  zsh/bash/fish ─▶│  (importer) │  ▼
                 └─────────────┘ ┌──────────────┐   ┌──────────────┐
                                 │   SQLite     │──▶│ in-memory    │──▶ Bubble Tea
                                 │ events/labels│   │ analyze.Index│    TUI
                                 │ meta         │   └──────────────┘
                                 └──────────────┘
```

Every reader (TUI, `stats`, `doctor`, `review`, `snapshot`) builds the same in-memory index from the database. Shells never write SQLite directly; they append to a spool, which is ingested.

## Packages

| Package | Responsibility |
| --- | --- |
| `internal/store` | SQLite schema, insert/query, labels, guides, meta, hook ingest (flat-duplicate replacement), in-place text scrub |
| `internal/config` | small JSON preferences such as the saved theme |
| `internal/sources` | zsh/bash/fish/McFly/Atuin parsers, cross-source dedupe, fingerprints, Atuin cursor, read-only scan for `histdx secrets` |
| `internal/capture` | spool format, escaping, offset ingest, rotation, redaction at ingest, purge |
| `internal/shellhook` | zsh block generation, install/uninstall, shell + rc detection |
| `internal/redact` | credential patterns, rule version, applied before insertion and on rescans |
| `internal/secrets` | retrospective scan of stored text, spool and source files; backup-and-scrub orchestration |
| `internal/analyze` | index building: days, levels, clusters/families, sessions, reviews, search, template slots |
| `internal/guide` | guide derivation from events/sessions, Markdown and script rendering |
| `internal/tui` | Bubble Tea model, screens, keymaps, theme, rendering |
| `main` | CLI dispatch, import/doctor/init/review/run/guide/service/snapshot, label persistence adapter |

## Schema

```sql
events(
  id, ts, cmd, cwd, exit, duration_ms, host, source,
  redacted, agent, approx, approx_occ, dedupe UNIQUE
)
labels(
  id, name UNIQUE, signature UNIQUE, template, created_at
)
guides(
  id, name UNIQUE, note, source, start_ts, end_ts,
  created_at, updated_at
)
guide_steps(
  id, guide_id, pos, cmd, cwd, exit, ts, note, optional
)
guide_drafts(
  id CHECK(id=1), name, note, start_ts, end_ts, created_at
)
guide_draft_steps(
  draft_id, pos, cmd, cwd, exit, ts, note, optional, included
)
meta(key PRIMARY KEY, value)
```

- `source` is `zsh`, `bash`, `fish`, `atuin`, `mcfly`, `hook` or `histdx` (a command histdx launched). When Atuin is present it is canonical: importing it deletes flat and hook copies within two seconds.
- `agent = 1` marks a command recorded by an AI coding agent; those rows are stored and exported but hidden from the default index.
- `approx = 1` marks a timestamp estimated from the history file mtime (bash without `HISTTIMEFORMAT`, zsh without `EXTENDED_HISTORY`). The command is real; only its time is a guess.
- `exit = -1` means unknown; `duration_ms = -1` means unknown.
- `dedupe` is a hash of source, timestamp, command, cwd, host; estimated flat events also include their occurrence (`approx_occ`) so a shifting file mtime does not create duplicates.
- `meta` holds the capture offset, rotated offset, flat fingerprint, Atuin row cursor, one-time agent backfill marker and the redaction rule version last scanned.
- `guide_steps` copies commands rather than referencing event ids, so a guide survives event cleanup.
- `guide_drafts` holds the single open guide; `guide_draft_steps` keeps both included and dropped steps so review edits survive leaving the screen.

## Import pipeline

1. **Snapshot** source fingerprints (size + mtime per flat file, presence of Atuin/McFly).
2. **Read** sources: Atuin incrementally (`rowid > cursor`, skipping soft-deleted rows), flat files whole.
3. **Scrub** every command through the redaction rules.
4. **Replace/dedupe**: hook events delete flat copies within ±2s; cross-source duplicates in the same minute collapse; repeats within a source survive.
5. **Insert** with `INSERT OR IGNORE` (idempotent).
6. **Store** the new fingerprints/cursors only after a successful insert. A change during the read causes another import next time, never a silently skipped tail.

The hook spool is ingested after flat files, so its richer rows win.

## Retrospective scrub

Redaction at ingest only protects rows written after a rule exists. `histdx secrets` rescans the stored text with the current rule set:

1. **Scan** event commands, label signatures/templates, guide notes/steps, draft steps, `capture.log` and `capture.log.1`; `--sources` also parses shell history and Atuin read-only.
2. **Report** counts and masked previews, never the recovered value.
3. **Apply** (opt-in) writes a `VACUUM INTO` backup, rewrites changed text in one transaction, sets `redacted`, re-keys `dedupe`, drops events that collapse to the same masked command, checkpoints and vacuums, then purges both spool generations.

Label signatures that collide after masking are left untouched and reported instead of silently merging user labels. `histdx doctor` compares `meta.scrub_redact_version` with the compiled rule version and nudges until a clean scan records it.

## In-memory index

Built once per process:

- **Days**: per-day events, counts, failures, top tools/dirs; sorted.
- **Levels**: quantiles of non-zero day counts at 25/50/75/92%.
- **Clusters**: family → variants, counts, known/failed exits, last, top cwd.
- **Sessions**: events grouped by gap/project rules; retries; measured duration; dominant project.
- **Search**: linear scan over events per query, with cached lowercase text.

At 3k events this is sub-millisecond; at 500k it is the known scaling limit. An FTS5 prefilter is the planned fix, not something the current design needs yet.

## TUI

Bubble Tea v2 + Lip Gloss v2. The model is a single struct with explicit screens (`timeline`, `search`, `day`, `stream`, `detail`, `catalog`, `family`, `review`, `slots`, `form`, `guides`, `guide`, `guide form`, `draft`, `draft form`, `confirm`, `help`). Each screen has a key handler and a view function; the renderer composes lines, clips to the terminal, and keeps the footer on the last line.

Design rules:

- Never block input on animation; `--no-anim` exists.
- No mouse dependency.
- Width/height are respected at 80×24 and above; footers drop hints rather than truncating, and always keep the way out.
- Dark and light palettes share one accent system; `--theme auto` uses the terminal background query and `NO_COLOR` falls back to glyphs.

## Export and import

`histdx export` streams a JSONL document: a versioned header, events, labels. Ids and cursors are omitted. Commands are scrubbed again on export, so a database written before a rule existed does not leak through a backup file. `histdx import --file` batches events through the same insert rule (so re-import is idempotent) and merges labels additively, with existing signatures/names winning. Commands are re-scrubbed on import as well.

Guides are not part of the JSONL document yet; `histdx guide export` writes portable Markdown. The event `agent` flag is preserved by `export`/`import`.

## Performance

Measured with `histdx bench --events 500000` on an Apple M5 Pro (48GB), Go 1.27, macOS. The corpus is synthetic: 500,000 commands across seven calendar years, 4,906 sessions, 1,966 active days, 64 families.

| Operation | Result |
| --- | --- |
| Generate the corpus | 31ms |
| First insert (500k rows) | 3.3s — 151k rows/s |
| Database on disk | 108MB (~216 B/event) |
| Load from SQLite | 236ms |
| Build the in-memory index | 416ms (0.8µs/event) |
| Cold start (load + build) | **~0.65s** |
| Search, newest-first (default) | **40µs–0.6ms** |
| Search, ranked (`ctrl+s`) | 13–37ms |
| Fuzzy typo fallback | ~33ms |
| Render a frame (120×40) | 0.04–0.5ms |
| Heap after build | 168MB (353 B/event) |

Why the numbers look like this:

- **Newest-first walks backwards and stops when the page is full.** A common query touches a few thousand events, not 500k. It needs no sort.
- **Ranked scores and sorts every match**, which is why it is 20–40× slower. It is opt-in, and 37ms is the worst case (a very common token like `docker`).
- **The fuzzy fallback scans only the most recent 200k commands**, so a typo cannot make typing lag on a huge history.
- **Lowercased commands, lowercased directories (shared per directory) and per-command frequency are precomputed**, so a query allocates almost nothing.
- **Rendering is line composition**; the heatmap is 53×7 cells and the stream shows a window.
- The first import is the expensive part (3.3s for 500k rows). It happens once; after that, hook/Atuin ingestion is incremental.

Smaller histories are faster than these numbers, not slower. At 3k events, cold start is tens of milliseconds and every query is sub-millisecond.

The spool rotates at 8 MB and keeps at most two generations, so raw-disk growth is bounded independently of database growth.

`histdx bench` uses a temporary database and never touches your data. `make bench` runs the default 500k corpus.

## Design decisions

- **Deterministic first.** No model in the search path, no network, no telemetry. A local LLM would only narrate a bounded session later; it would never decide what matches.
- **Newest-first.** History is a timeline; relevance is a toggle.
- **Honest absence.** Unknown exit codes are not successes; missing directories are `—`, not guesses; the review says "no directory context" instead of inventing projects.
- **One recorder.** The hook and Atuin both work, but running both duplicates. histdx imports rather than reimplements Atuin's sync.
- **No auto-run.** TUI and CLI both confirm before executing; non-interactive use requires `--yes`.
- **Lens, not pipe.** Sync belongs to Atuin; histdx owns the calendar, sessions, review, catalog, guides and recall surface.
- **Guides are a view, not a recorder.** A guide copies a slice of already-recorded commands; no second hook, no marker required to start.

## Tests

`go test ./...` covers:

- import formats (zsh multi-line, timestamps, Atuin ns, cursor, reset, untimed bash/zsh fallback)
- redaction patterns and idempotence
- capture spool escaping, partial lines, rotation, late writes, permissions
- sessions (gaps, project switches, retries, midnight overlap)
- guides (step derivation, self/agent filtering, Markdown/script, store round-trip, TUI form/list, live draft review, time parsing)
- background service templates and interval parsing
- search ordering (newest/ranked/fuzzy-below-exact), clusters, slot parsing/inference/quoting
- TUI flows: catalog, labels, slots, sessions, stream, review, ordering toggle
- the real zsh hook, sourced in a real zsh and parsed back

## Development

```sh
make build        # ./histdx
make test
make demo
make snapshot     # README art
go run . snapshot --demo --stream --w 120 --h 34
```

To inspect the database:

```sh
sqlite3 "$HOME/Library/Application Support/histdx/histdx.db" \
  "select source, count(*) from events group by source;"
```

Next: **[Troubleshooting](troubleshooting.md)**.
