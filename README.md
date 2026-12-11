# histdx

**A time machine for your shell history.** Every command you have ever run, as a shape you can see, a search you can trust, a day you can step through, and a week you can paste into standup.

```
histdx  ·  2,981 commands  ·  20 active days  ·  Nov 21 → Dec 10

                                   ████        ████    ████    ████            ████
                                   ████        ████    ████    ████            ████
                                   ████        ████    ████    ████        ████████
           ████                    ████        ████    ████    ████        ████████
       ████████                    ████        ████████████    ████████████████████
   ████████████        ████    ████████        ████████████████████████████████████
   ████████████████    ████████████████        ████████████████████████████████████
   ████████████████████████████████████████████████████████████████████████████████
   Nov 21                                  Dec 1                             Dec 10
   peak 313 · Sun Dec 6
```

`histdx` is the layer your shell history is missing: a calendar and a timeline, search that reads like one, work sessions, a weekly review, a catalog of commands you can name and run, and guides that keep a whole install or deploy sequence. Local-only, deterministic, and fast.

**[Website](https://devinatencio.github.io/histdx/)** · **[Releases](https://github.com/devinatencio/histdx/releases)** · **[Documentation](docs/getting-started.md)** · **[Feedback](https://github.com/devinatencio/histdx/issues)**

![histdx timeline](site/assets/og.png)

## What you get

| Feature | What it does |
| --- | --- |
| **[Timeline](docs/timeline.md)** | Adaptive calendar (or daily pulse for short histories), day scrub, day sessions, reverse-chronological stream |
| **[Search](docs/search.md)** | Newest-first by default, `ctrl+s` for best-match, identical commands collapsed with `×N`, label a result in place |
| **[Command detail](docs/search.md#detail)** | Exit code, duration, cwd, success rate, usual directory, neighbours, heuristic flag decoder |
| **[Sessions](docs/sessions.md)** | Work grouped by project + time gap; retries; day and week reviews you can copy |
| **[Catalog](docs/catalog.md)** | Command families derived from real use, success rates, curated labels, templates, `{slot}` pickers |
| **[Guides](docs/guides.md)** | Record a live range or save a session as a named runbook; draft review, notes, Markdown export |
| **[Capture](docs/capture.md)** | Zero-fork zsh hook, or import Atuin; cwd, exit code, duration; untimed shell history imported with estimated time |
| **[Retention](docs/capture.md#automatic-import)** | Background launchd/systemd import every 15 minutes, so a capped shell file cannot roll over first |
| **[Backup](docs/commands.md)** | JSONL export of events and labels; idempotent re-import |
| **[Privacy](docs/capture.md#privacy)** | Local SQLite, `0600`, secrets scrubbed at ingest, `histdx secrets` scan/scrub for existing rows, no telemetry, no network |

## Install

macOS with Homebrew:

```sh
brew install devinatencio/tap/histdx
```

Linux from the release page:

```sh
# Debian / Ubuntu
sudo dpkg -i histdx_0.22.0-1_amd64.deb
# Fedora / RHEL / AlmaLinux
sudo rpm -i histdx-0.22.0-1.x86_64.rpm
```

`arm64` packages are published alongside `amd64`. The packages install the
`histdx` binary, man page and documentation; run `histdx init` afterwards if
you want the zsh capture hook.

From source:

```sh
go install github.com/devinatencio/histdx@latest

# or from a clone:
git clone https://github.com/devinatencio/histdx.git
cd histdx
make install
```

## Quick start

```sh
git clone <this repo> && cd histdx
make install                    # or: make build && ./histdx

histdx init                       # preview the zsh capture hook
histdx init --write               # install it (backs up ~/.zshrc)
histdx init --write --keys        # also bind Up / Ctrl-R to the picker
histdx init --write --insert-key '^X^P'   # or: add a separate picker key
# Atuin user? Keep its keys and bind a separate picker key:
# see docs/picker.md
# open a new terminal, run a command, then:
histdx

# light/white terminal?
histdx theme light
```

That saves the preference. The default `auto` asks the terminal for its background and falls back to dark. Use `histdx --theme dark` for a one-off override, or `HISTDX_THEME=dark` for a per-shell override.

Using **Atuin** already? Do not run both recorders. Install Atuin, run `histdx init --remove`, and `histdx` will import Atuin's database instead — see **[Capture](docs/capture.md)**.

Typed a credential before the rules could catch it, or upgraded from an older build? Scan what is already stored:

```sh
histdx secrets                 # summary, read-only
histdx secrets --details       # full masked command, length and fingerprint
histdx secrets --details --peek # first/last few characters of long values
histdx secrets --apply         # back up, scrub the database, purge the raw spool
histdx secrets --sources       # also report secrets in shell/Atuin files, read-only
```

Atuin also records commands run by AI coding agents. `histdx` imports them but tags them and hides them from the timeline, search and picker by default; start it with `--agents` (or `HISTDX_SHOW_AGENTS=1`) to include them.

No hook and no Atuin also works: `histdx` imports `~/.zsh_history`, `~/.bash_history`, fish and mcfly. It just cannot know the directory or exit code of commands that were never recorded. Commands without timestamps are still imported using the history file's mtime and marked estimated; add `HISTTIMEFORMAT='%s'` (bash) or `EXTENDED_HISTORY` (zsh) for exact new times.

A capped shell history can drop commands before histdx sees them. Install the background importer so that does not happen:

```sh
histdx service install       # every 15 minutes; launchd or systemd --user
histdx service status
```

Or use Atuin, which keeps its own database outside the shell cap. `histdx service uninstall` removes the importer. See **[Background import](docs/service.md)** for macOS, Linux, logs and the cron fallback.

Save the install you just did as a guide:

```sh
histdx guide save --last 25 "Install Postgres 17"
histdx guide show "Install Postgres 17" --script
```

Or start recording before the work, then review what was captured:

```sh
histdx guide start "Install Postgres 17"
# ... install ...
histdx guide save
```

### Renamed from `hist`

The tool was previously called `hist`. The first `histdx` run moves
`~/Library/Application Support/hist` (or `~/.local/share/hist`) into the
`histdx` directory and renames `hist.db` to `histdx.db`. `HIST_DATA_DIR`
and old `hist-export` backup files are still accepted, and the old zsh
capture block is replaced the next time you run `histdx init --write`.

### 30-second tour

| Key | Does |
| --- | --- |
| `←` `→` | scrub one day (the heatmap and day panel follow) |
| `enter` | open that day's sessions |
| `s` | timeline: every session, newest first |
| `v` | review: day, `tab` for the week, `y` to copy |
| `/` | search; `ctrl+s` flips newest/best-match |
| `c` | catalog: everything you can do, with labels |
| `b` | guides; in a day's session list, `b` saves that session as a guide |
| `?` | full keymap |

## Documentation

| Page | Contents |
| --- | --- |
| [Getting started](docs/getting-started.md) | install, first run, choosing a capture source, doctor |
| [Timeline](docs/timeline.md) | calendar, pulse, scrub, day view, stream, ordering |
| [Search and detail](docs/search.md) | ranking, sorting, dedupe, labels from results, the detail pane |
| [Sessions and review](docs/sessions.md) | how sessions split, projects, retries, day/week review |
| [Catalog, labels, templates](docs/catalog.md) | families, labels, slots, running recipes |
| [Guides](docs/guides.md) | live or retrospective, draft review, notes, Markdown export |
| [Capture](docs/capture.md) | hook, Atuin, flat files, spool rotation, privacy |
| [Insert without running](docs/picker.md) | `histdx pick`, zsh widget, custom keys, Atuin setup |
| [Background import](docs/service.md) | launchd/systemd schedule, logs, status, cron fallback |
| [Keyboard reference](docs/keyboard.md) | every key on every screen |
| [CLI reference](docs/commands.md) | every command and flag, including `snapshot` and `secrets` |
| [Use cases](docs/use-cases.md) | eight concrete workflows |
| [Architecture](docs/architecture.md) | packages, schema, pipeline, performance |
| [Troubleshooting](docs/troubleshooting.md) | the questions everyone asks |

## Status

`histdx` is a working v0.22 with tests for the import pipeline, redaction, sessions, search, labels, slots, guides, background import, and the TUI flows. It is not a history *recorder* in competition with Atuin: it is the lens. Sync, LLM narration and Windows are deliberate non-features for now — see [Limits](docs/troubleshooting.md#limits).

## Feedback

Early testers: please open an [issue](https://github.com/devinatencio/histdx/issues) with the command, OS, and redacted `histdx doctor` output. Bug reports and workflow suggestions are both useful. See [Contributing](CONTRIBUTING.md) and [Security](SECURITY.md).

## Development

```sh
make test        # go test ./...
make demo        # synthetic year, real DB untouched
make bench       # 500k-event benchmark in a temp database
make snapshot    # render one frame (README art)
```

Go 1.27 per `go.mod`. No cgo, no runtime dependencies. Bubble Tea v2 + Lip Gloss for the TUI, `modernc.org/sqlite` for storage.

## Packaging

Release artifacts are built by `scripts/release.sh` (also run from the tag
workflow in `.github/workflows/release.yml`):

```sh
make release VERSION=0.22.0
```

It writes to `dist/`:

- source tarball used by the Homebrew formula
- macOS and Linux tarballs for `amd64` and `arm64`
- `.deb` and `.rpm` packages for Linux `amd64` and `arm64`
- `checksums.txt`

`nfpm` is required for the Linux packages and works on macOS without
`rpmbuild` or Docker. The Homebrew tap lives at
[`devinatencio/homebrew-tap`](https://github.com/devinatencio/homebrew-tap).
After the release workflow publishes the source tarball, refresh the formula's
URL and checksum with:

```sh
./scripts/update-homebrew.sh 0.22.0
```

Then commit and push the tap.

