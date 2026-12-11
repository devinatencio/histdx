# Security

## Reporting

Please report security issues privately through GitHub's **Security → Advisories → Report a vulnerability** for `devinatencio/histdx`, or email the maintainer at the address on the GitHub profile. Do not open a public issue containing a secret, a real credential, or a private command.

## Scope

histdx is a local-first tool:

- it opens Atuin's database read-only;
- it writes one SQLite database and a zsh capture spool in the user's data directory;
- it makes no network calls, has no account and no telemetry;
- credentials are scrubbed before insertion;
- `histdx secrets` can rescan and scrub existing rows, labels, guides and the raw spool with the current rules; `--sources` reads shell/Atuin files but never modifies them.

Useful reports include a path that bypasses redaction, a way a guide or export leaks data it should not, a command-injection path in `histdx run`, or an unsafe file permission. Please include the version (`histdx version`), OS, and a minimal reproduction with fake credentials.

## Supported versions

Security fixes go to the latest release. The source is public; users on older releases should upgrade with Homebrew or their package manager.

## Data and backups

The database is local and unencrypted at rest. Treat `histdx.db`, exports and guide Markdown as sensitive as your shell history. Exports are written with mode `0600`; the database and spool are private to the user. There is no sync or remote copy.

`histdx secrets --apply` writes a backup before rewriting anything. The backup is mode `0600` but still contains the original values; delete it once you have verified the scrub. `histdx secrets --sources` does not modify `~/.zsh_history`, bash/fish/McFly history or Atuin's database.
