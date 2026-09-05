# Feature: Delve debugger support in Air debug config

- **Type:** feature
- **Tags:** dev-tooling, core, dx, debugger
- **Status:** done
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Add Delve (`dlv`) debugger support to `.air.debug.toml` so that `air -c .air.debug.toml` runs the core binary under Delve, enabling breakpoints, step-through debugging, and live code inspection.

## Background / context

The debug Air config currently just sets `DEBUG=1`. For actual debugging, Delve needs to be the entrypoint. The official Air example shows the pattern:

```toml
entrypoint = [
  "dlv", "exec", "--accept-multiclient", "--log", "--headless", "--continue",
  "--listen=:8999", "--api-version", "2", "./tmp/main",
]
```

## Scope

- In scope:
  - Update `.air.debug.toml` to use Delve as the entrypoint
  - Enable `dlv` in headless mode with `--accept-multiclient` for IDE integration
  - Keep `DEBUG=1` environment variable so zap uses development logger
- Out of scope:
  - IDE-specific launch configs (VS Code, GoLand, etc.)
  - Non-headless Delve mode

## Plan

1. Update `.air.debug.toml`:
   - Change `entrypoint` to use `dlv exec` with headless flags
   - Add `full_bin = "DEBUG=1"` for the environment
   - Keep `cmd` as `go build -o ./tmp/core ./cmd/core` (no DEBUG flag in build)
2. Verify the config parses and Delve is available
3. Document usage

## Decision log

| Date       | Decision                               | Reasoning                                                 |
| ---------- | -------------------------------------- | --------------------------------------------------------- |
| 2026-09-06 | Headless Delve (`dlv exec --headless`) | Works with IDEs (VS Code Delve extension, GoLand) and CLI |
| 2026-09-06 | `--accept-multiclient`                 | Allows IDE to attach while air controls the process       |
| 2026-09-06 | Port `:8999` for Delve                 | Standard port; avoids conflict with app port :8080        |

## Acceptance criteria

- [x] `.air.debug.toml` uses `dlv exec --headless` as entrypoint
- [x] `DEBUG=1` is set so zap uses development logger
- [x] `air -c .air.debug.toml --help` parses without error
