# herdr-autostop

Power a herdr machine off after N idle hours, or N hours after boot.

A herdr machine is a dev VM on UpCloud. On Cloud Native plans a stopped server bills no CPU or RAM, so a forgotten
box should switch itself off; a guest power-off leaves the server `stopped`. `herdr-autostop` is that power-off,
controlled by the user. It is the Go port of the bash script that the `autostop` role of
[specsnl/specsops-ansible-collection](https://github.com/specsnl/specsops-ansible-collection) installed, with the
same files, decisions and output.

## Install

The `autostop` role of the `specsnl.specsops` collection installs it: the binary in `/usr/local/bin`, a systemd
timer that runs `herdr-autostop check` every 5 minutes, the default config, and a sudoers entry that lets the dev
user run exactly this command as root.

By hand, download the archive for the machine's architecture from the
[latest release](https://github.com/specsnl/herdr-autostop/releases/latest). Each release has
`herdr-autostop_linux_amd64.tar.gz`, `herdr-autostop_linux_arm64.tar.gz` and a `checksums.txt`.

## Usage

```sh
herdr-autostop status               # mode, current activity, when it powers off
herdr-autostop status --json        # the same as one JSON object
herdr-autostop enable --idle 2h     # power off after 2 idle hours
herdr-autostop enable --after 8h    # power off 8 hours after boot
herdr-autostop disable              # never power off
herdr-autostop snooze 1h            # put the power-off back to an hour from now
herdr-autostop check                # what the timer runs every 5 minutes
```

Hours are whole numbers from 1 to 168, with or without the `h`. Bad usage exits 2.

`status` and `status --json` need no privileges. The other commands write `/etc/herdr-autostop.conf` or the state
in `/var/lib/herdr-autostop`; when they cannot, they re-run themselves through `sudo`. `disable` keeps the hours for
a later `enable`.

## Modes

| Mode         | Powers off                                                                     |
|--------------|--------------------------------------------------------------------------------|
| `off`        | never                                                                          |
| `idle <N>h`  | after N hours without an SSH or mosh session and without a working hc terminal |
| `after <N>h` | N hours after boot, whatever is running                                        |

A missing config, or one it cannot parse, counts as `off`: the machine is never powered off because of a file it
cannot read. A broken config is reported on stderr.

## What counts as activity

In `idle` mode the check counts:

- **logins with a terminal**, from `who`: SSH with a pty, mosh and the console;
- **SSH sessions without a terminal** (`sshd-session: <user>@notty`), which is how VS Code Remote-SSH and Zed remote
  connect;
- **hc terminals whose agent is `working`**, from `hc ls --json` run as the dev user. Only local terminals count,
  and not the `herdr-autostop` terminal that shows the warning.

The SSH connection that hc on a laptop keeps to the machine (it ends in `herdr-core connect`) does not count, and hc
is only asked while the dev user's `herdr-core` runs. When hc does not answer, that counts as activity: a monitoring
failure never powers off a machine with work running.

The idle clock starts at boot, or at the first check after `enable --idle`, and restarts at every check that sees
activity.

## The warning

15 minutes before the power-off the check warns through `wall` and, while the dev user's core runs, a short-lived hc
terminal named `herdr-autostop`. A power-off always follows a warning at least 15 minutes old, so a check that comes
late warns first. Activity, `snooze` or `disable` cancel the warning. A warning or activity from before the last
boot is ignored.

## JSON status

`herdr-autostop status --json` prints one JSON object on one line, for herdrctl and the Herdr mod. It exits 0 in
every mode:

```json
{"version":1,"mode":"idle","hours":3,"activity":null,"deadline":1800010800,"snoozed_until":null,"warned_at":null,"now":1800000000}
```

The fields are a stable contract, exported as the Go package
[`github.com/specsnl/herdr-autostop/status`](status/status.go): the `Status` type, `Version` and `Decode`. Later
releases only add fields; renaming or removing one, or changing what it means, raises `version`. Times are epoch
seconds.

| Field           | Type           | Meaning                                                                                                    |
|-----------------|----------------|------------------------------------------------------------------------------------------------------------|
| `version`       | number         | Contract version, `1`                                                                                      |
| `mode`          | string         | `off`, `idle` or `after`                                                                                   |
| `hours`         | number \| null | The limit in hours; `null` when `off`                                                                      |
| `activity`      | string \| null | In `idle` mode, what keeps the machine up, e.g. `1 terminal session(s)`; `null` when idle or not in `idle` |
| `deadline`      | number \| null | When it powers off; `null` when `off` or while activity holds it up                                        |
| `snoozed_until` | number \| null | The snooze, while it is in the future                                                                      |
| `warned_at`     | number \| null | When the power-off warning went out, since the last boot                                                   |
| `now`           | number         | The machine's clock, to compare the times with                                                             |

`deadline` already includes a snooze and the 15 minutes a warning guarantees. The `activity` text is for display
only.

## Files and environment

| Path                       | Content                                                          |
|----------------------------|------------------------------------------------------------------|
| `/etc/herdr-autostop.conf` | `mode=` and `hours=`; written once by the role, then by commands |
| `/var/lib/herdr-autostop/` | `last-active`, `warned-at` and `snooze-until`, in epoch seconds  |

| Variable                     | Default                                  |
|------------------------------|------------------------------------------|
| `HERDR_AUTOSTOP_CONF`        | `/etc/herdr-autostop.conf`               |
| `HERDR_AUTOSTOP_STATE_DIR`   | `/var/lib/herdr-autostop`                |
| `HERDR_AUTOSTOP_UPTIME_FILE` | `/proc/uptime`                           |
| `HERDR_AUTOSTOP_USER`        | `SUDO_USER`, else the user when not root |

`HERDR_AUTOSTOP_USER` is the dev user whose hc terminals count; the role's systemd unit sets it. `sudo` resets the
environment, so a re-run through `sudo` always uses the defaults.

## Development

Every command runs through [Task](https://taskfile.dev) and Docker; see [AGENTS.md](AGENTS.md) and
[docs/design.md](docs/design.md).

```bash
task checkall   # every check CI runs
task build      # ./herdr-autostop for this machine
```

## License

The MIT License (MIT). Please see [License File](LICENSE) for more information.
