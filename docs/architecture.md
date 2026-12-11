# Architecture

## Shape

```
                 ┌─────────────┐
  shell hook ───▶│ capture.log │──┐
  hist run  ────▶│  runs.Record │  │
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
| `internal/store` | SQLite schema, insert/query, labels, meta, hook ingest (flat-duplicate replacement) |
| `internal/sources` | zsh/bash/fish/McFly/Atuin parsers, cross-source dedupe, fingerprints, Atuin cursor |
| `internal/capture` | spool format, escaping, offset ingest, rotation, redaction at ingest |
| `internal/shellhook` | zsh block generation, install/uninstall, shell + rc detection |
| `internal/redact` | credential patterns, applied before insertion |
| `internal/analyze` | index building: days, levels, clusters/families, sessions, reviews, search, template slots |
| `internal/tui` | Bubble Tea model, screens, keymaps, theme, rendering |
| `main` | CLI dispatch, import/doctor/init/review/run/snapshot, label persistence adapter |

## Schema

```sql
events(
  id, ts, cmd, cwd, exit, duration_ms, host, source,
  redacted, dedupe UNIQUE
)
labels(
  id, name UNIQUE, signature UNIQUE, template, created_at
)
meta(key PRIMARY KEY, value)
```

- `source` is `zsh`, `bash`, `fish`, `atuin`, `mcfly`, `hook` or `hist` (a command hist launched).
- `exit = -1` means unknown; `duration_ms = -1` means unknown.
- `dedupe` is a hash of source, timestamp, command, cwd, host.
- `meta` holds the capture offset, rotated offset, flat fingerprint and Atuin row cursor.

## Import pipeline

1. **Snapshot** source fingerprints (size + mtime per flat file, presence of Atuin/McFly).
2. **Read** sources: Atuin incrementally (`id > cursor`), flat files whole.
3. **Scrub** every command through the redaction rules.
4. **Replace/dedupe**: hook events delete flat copies within ±2s; cross-source duplicates in the same minute collapse; repeats within a source survive.
5. **Insert** with `INSERT OR IGNORE` (idempotent).
6. **Store** the new fingerprints/cursors only after a successful insert. A change during the read causes another import next time, never a silently skipped tail.

The hook spool is ingested after flat files, so its richer rows win.

## In-memory index

Built once per process:

- **Days**: per-day events, counts, failures, top tools/dirs; sorted.
- **Levels**: quantiles of non-zero day counts at 25/50/75/92%.
- **Clusters**: family → variants, counts, known/failed exits, last, top cwd.
- **Sessions**: events grouped by gap/project rules; retries; measured duration; dominant project.
- **Search**: linear scan over events per query, with cached lowercase text.

At 3k events this is sub-millisecond; at 500k it is the known scaling limit. An FTS5 prefilter is the planned fix, not something the current design needs yet.

## TUI

Bubble Tea v2 + Lip Gloss v2. The model is a single struct with explicit screens (`timeline`, `search`, `day`, `stream`, `detail`, `catalog`, `family`, `review`, `slots`, `form`, `confirm`, `help`). Each screen has a key handler and a view function; the renderer composes lines, clips to the terminal, and keeps the footer on the last line.

Design rules:

- Never block input on animation; `--no-anim` exists.
- No mouse dependency.
- Width/height are respected at 80×24 and above; footers drop hints rather than truncating, and always keep the way out.
- Colour is a single accent family; `NO_COLOR` falls back to glyphs.

## Export and import

`hist export` streams a JSONL document: a versioned header, events, labels. Ids and cursors are omitted. `hist import --file` batches events through the same insert rule (so re-import is idempotent) and merges labels additively, with existing signatures/names winning. Commands are re-scrubbed on import.

## Performance

| Operation | Cost |
| --- | --- |
| Cold start, 3k events | ~10–30ms |
| Cold start, 100k events | dominated by SQLite load + index build |
| Hook ingest | only new spool bytes |
| Atuin ingest | only rows after the cursor |
| Flat refresh | a stat per source; re-parse only on change |
| Search | O(events) per keystroke; no index needed at current sizes |
| Render | per frame; heatmap/stream are line composition |

The spool rotates at 8 MB and keeps at most two generations, so raw-disk growth is bounded independently of database growth (~200 bytes per event).

## Design decisions

- **Deterministic first.** No model in the search path, no network, no telemetry. A local LLM would only narrate a bounded session later; it would never decide what matches.
- **Newest-first.** History is a timeline; relevance is a toggle.
- **Honest absence.** Unknown exit codes are not successes; missing directories are `—`, not guesses; the review says "no directory context" instead of inventing projects.
- **One recorder.** The hook and Atuin both work, but running both duplicates. hist imports rather than reimplements Atuin's sync.
- **No auto-run.** TUI and CLI both confirm before executing; non-interactive use requires `--yes`.
- **Lens, not pipe.** Sync belongs to Atuin; hist owns the calendar, sessions, review, catalog and recall surface.

## Tests

`go test ./...` covers:

- import formats (zsh multi-line, timestamps, Atuin ns, cursor, reset)
- redaction patterns and idempotence
- capture spool escaping, partial lines, rotation, late writes, permissions
- sessions (gaps, project switches, retries, midnight overlap)
- search ordering (newest/ranked/fuzzy-below-exact), clusters, slot parsing/inference/quoting
- TUI flows: catalog, labels, slots, sessions, stream, review, ordering toggle
- the real zsh hook, sourced in a real zsh and parsed back

## Development

```sh
make build        # ./hist
make test
make demo
make snapshot     # README art
go run . snapshot --demo --stream --w 120 --h 34
```

To inspect the database:

```sh
sqlite3 "$HOME/Library/Application Support/hist/hist.db" \
  "select source, count(*) from events group by source;"
```

Next: **[Troubleshooting](troubleshooting.md)**.
