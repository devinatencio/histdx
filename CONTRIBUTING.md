# Contributing

Thanks for trying histdx. Early feedback is most useful as a GitHub issue with the command, the operating system, and the relevant `histdx doctor` output (redact anything private).

## Build and test

```sh
make build
make test
go test -race ./...
```

Go 1.27 or newer. No cgo, no network calls, no runtime dependencies.

## What to keep intact

- **Local only.** histdx must not add telemetry, analytics, cloud sync, or network calls.
- **One recorder.** The zsh hook and Atuin are alternatives. histdx imports; it does not start a second recorder.
- **No auto-run.** Commands are only executed after confirmation, and `histdx run` is explicit.
- **Honest absence.** Do not invent a directory or exit code. Estimated timestamps are labelled; leave them that way.
- **The database is the user's.** Schema changes need a migration and a test. Never delete user events implicitly.

## Areas

| Area | Files |
| --- | --- |
| parsers / import | `internal/sources` |
| SQLite, labels, guides | `internal/store` |
| timeline, search, sessions | `internal/analyze` |
| TUI / keymaps / theme | `internal/tui` |
| CLI | `main.go`, `run.go`, `guide.go`, `service.go` |
| packaging / release | `Makefile`, `packaging`, `scripts`, `.github/workflows` |
| docs / site | `docs`, `site` |

## Style

- `gofmt`, `go vet`, and tests must pass.
- Comments explain *why*, not just what.
- Keep the TUI responsive at 80×24; footers drop hints rather than truncating the way out.
- Add a test for parser, dedupe, ranking, schema and CLI-contract changes.
- Update `docs/` when behaviour changes. The man page (`docs/histdx.1`) is user-facing too.

## Commits

Small, focused commits with a present-tense subject. Mention the user-visible change in the body. There is no formal sign-off requirement.

## Packaging

`make release VERSION=x.y.z` builds the source tarball, macOS/Linux tarballs, `.deb`, `.rpm` and checksums in `dist/`. It requires `nfpm`:

```sh
brew install nfpm
```

The Homebrew formula lives in `devinatencio/homebrew-tap`; run `scripts/update-homebrew.sh x.y.z` after publishing a release.
