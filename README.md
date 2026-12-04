# herdr-autostop

Power a herdr machine off after N idle hours, or N hours after boot.

## Install

Download the archive for your platform from the [latest release](https://github.com/specsnl/herdr-autostop/releases/latest).
Each release has `herdr-autostop_<os>_<arch>.tar.gz` for linux on amd64
and arm64, and a `checksums.txt`.

## Usage

```bash
herdr-autostop version
```

## Development

Every command runs through [Task](https://taskfile.dev) and Docker; see [AGENTS.md](AGENTS.md).

```bash
task checkall   # every check CI runs
task build      # ./herdr-autostop for this machine
```

## License

The MIT License (MIT). Please see [License File](LICENSE) for more information.
