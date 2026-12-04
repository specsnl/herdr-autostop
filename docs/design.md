# herdr-autostop design

The plan: goals, decisions, the CLI, and the package structure. Keep it in step as decisions change.

## Goals

Power a herdr machine off after N idle hours, or N hours after boot.

- Keep the behaviour of the bash script it replaces, from the `autostop` role of
  [specsnl/specsops-ansible-collection](https://github.com/specsnl/specsops-ansible-collection): the modes, files,
  commands, output, exit codes and environment variables. The role switches from the script to this binary
  without anything else changing.
- Make the `status --json` contract importable: herdrctl and other Go readers use the `status` package instead of
  a copy of the fields.

## Decisions

| Decision                                                         | Why                                                                                                                                             |
|------------------------------------------------------------------|-------------------------------------------------------------------------------------------------------------------------------------------------|
| The script's tests are the spec, one Go test each                | `test-herdr-autostop.sh` had 39 cases with fake commands; `internal/cmd/autostop_test.go` has the same names in CamelCase, fakes and assertions |
| Three interfaces: `Clock`, `Uptime` and `Runner`                 | Every decision runs without a machine to power off, with the fake clock and the fake `who`, `ps`, `pgrep`, `hc`, `wall`, `systemctl` and `sudo` |
| The tests drive the Cobra tree, not the functions                | As the bash tests ran the script: arguments in, stdout, stderr, exit code, config, state and command calls out                                  |
| Commands disable Cobra's flag parsing                            | `--json`, `--idle` and `--after` stay positional, bad usage keeps the script's messages and exit code 2, and `--help` means what it meant       |
| `status.Status.Encode` writes the JSON                           | One encoder, without HTML escaping, gives the bytes the script's `jq -c` printed; a golden test holds them                                      |
| `Decode` rejects another `version`                               | Fields may be added within a version, and are ignored; anything else raises the version, which a v1 reader cannot read                          |
| Writes re-run as `sudo -- <self> <args>`                         | `<self>` is the path the binary was started by, as the script's `$0`, because the sudoers entry names that path                                 |
| `hc ls --json` runs under a 30-second context that sends SIGTERM | What `timeout 30` did, without the extra process                                                                                                |
| No `jq`                                                          | The script needed it for `hc ls --json` and the status; Go reads and writes JSON itself                                                         |

### Differences from the script

On purpose, and none in the files, the JSON or the exit codes:

- the usage lists `version`, and `version` and `--version` print the version;
- a config with bad hours is reported with the value it holds (`hours '0' is not 1-168`), where the script always
  printed `hours ''`;
- a failing system call (an unreadable uptime file, a failing `ps`) is reported in Go's words, where bash printed
  its own; both exit 1;
- the dev user's uid and home come from `/etc/passwd` (Go's `os/user`), where the script asked `id` and `getent`.

The script's oddities that are kept: a missing config is `off` without a warning, `disable` on an `off` config
writes the default 3 hours, `check` ignores its arguments, and `snooze ""` is `snooze 1h`.

## CLI

| Command                              | What it does                                                   |
|--------------------------------------|----------------------------------------------------------------|
| `herdr-autostop status [--json]`     | The mode, the activity and when the machine powers off         |
| `herdr-autostop enable --idle <N>h`  | Power off after N hours without sessions or working terminals  |
| `herdr-autostop enable --after <N>h` | Power off N hours after boot                                   |
| `herdr-autostop disable`             | Never power off; keeps the hours                               |
| `herdr-autostop snooze [<N>h]`       | Put the power-off back to N hours (default 1) from now         |
| `herdr-autostop check`               | Track activity, warn, power off; the timer runs it every 5 min |
| `herdr-autostop version`             | Print the version                                              |
| `herdr-autostop --version`           | Same as `version --dont-prettify`                              |

## Package structure

```text
herdr-autostop/
├── main.go          # cmd.Execute(), the single error print, os.Exit with cmd.ExitCode
├── status/          # the status --json contract: Status, Version, Encode, Decode
└── internal/
    ├── autostop/    # config, state, activity, check, status; the Clock, Uptime and Runner interfaces
    └── cmd/         # the Cobra tree, argument checks, and the ported bash tests
```
