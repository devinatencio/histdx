# Background import

`histdx` is a lens, not a daemon: it imports when you run it. If your shell history is capped (for example `HISTSIZE=10000`), commands can roll out of the flat file before the next time you open the TUI. The background importer fixes that by running a quiet import on a schedule.

```sh
histdx service install       # every 15 minutes, as your user
histdx service status
```

It runs:

```sh
histdx import --quiet
```

`--quiet` suppresses the normal source report; errors still go to the log. Imports are idempotent, so the service is cheap when nothing has changed.

## What it does and does not solve

**Solves:** flat bash/zsh files and the zsh hook spool are consumed regularly, long before a capped history file can discard them. Atuin users also get fresher local data.

**Does not solve:** commands that rolled out of the file before histdx ever imported them. Start with Atuin or the hook if you need capture from the very first command. It also does not invent timestamps; see [Capture](capture.md#bash-and-fish).

## macOS

`histdx service install` writes a launchd user agent:

```
~/Library/LaunchAgents/dev.devinatencio.histdx.plist
```

It runs at load and then every `StartInterval` seconds. Output goes to:

```
~/Library/Logs/histdx.log
```

Check and control it with:

```sh
histdx service status
histdx service print          # show the plist, change nothing
histdx service uninstall
```

The command uses the `histdx` on your `PATH` by default, so Homebrew upgrades are picked up automatically. Override it with `--bin`:

```sh
histdx service install --bin /opt/homebrew/bin/histdx
```

## Linux

`histdx service install` writes a systemd **user** service and timer:

```
~/.config/systemd/user/histdx.service
~/.config/systemd/user/histdx.timer
```

Then it runs `systemctl --user daemon-reload` and `enable --now histdx.timer`. The timer runs two minutes after boot and every 15 minutes after that, with `Persistent=true` so a missed run is caught up on the next login.

Check and control it with:

```sh
histdx service status
systemctl --user status histdx.timer
systemctl --user list-timers histdx.timer
journalctl --user -u histdx.service
histdx service uninstall
```

The package installs `histdx` in `/usr/bin`; the service uses the `histdx` found on `PATH`, or pass `--bin`:

```sh
histdx service install --bin /usr/bin/histdx
```

### Headless servers

A systemd **user** manager is only running while that user has a session. On a server, either enable lingering once:

```sh
loginctl enable-linger "$USER"
```

or use cron instead:

```cron
*/15 * * * * /usr/bin/histdx import --quiet
```

Both options run as the user who owns the history and the database; do not run the importer as root for another user's account.

On Debian/Ubuntu, install the `.deb`; on Fedora/RHEL/AlmaLinux, the `.rpm`. The scheduled command is the same.

## Schedule and inspection

```sh
histdx service install --interval 30m
histdx service print --interval 30m
```

The interval must be at least one minute; 15 minutes is a good default for a 10k or larger shell file. The service is independent of the TUI, so you can leave it running while using `histdx`, `histdx import` or Atuin.

To see whether it is working:

```sh
histdx service status
histdx doctor
tail -n 20 ~/Library/Logs/histdx.log          # macOS
journalctl --user -u histdx.service -n 20      # Linux, systemd
```

`histdx doctor` still reports the span of imported data and whether the shell itself has timestamps. The service does not change shell history settings.
