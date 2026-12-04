# herdr-autostop design

The plan: goals, decisions, the CLI, and the package structure. Keep it in step as decisions change.

## Goals

Power a herdr machine off after N idle hours, or N hours after boot.

## Decisions

| Decision | Why |
|----------|-----|
|          |     |

## CLI

| Command                    | What it does                      |
|----------------------------|-----------------------------------|
| `herdr-autostop version`   | Print the version                 |
| `herdr-autostop --version` | Same as `version --dont-prettify` |

## Package structure

```text
herdr-autostop/
├── main.go          # cmd.Execute(), the single error print, os.Exit
└── internal/
    └── cmd/         # one file per Cobra command
```
