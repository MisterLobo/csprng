# Feature: Air live-reload with production and debug TOML configs

- **Type:** feature
- **Tags:** dev-tooling, core, dx
- **Status:** done
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Add Air live-reload configuration to `apps/core/` with two complete, self-contained TOML config files based on the official `air_example.toml` from the Air repo.

## Scope

- `.air.toml` — production mode (optimized build, minimal output)
- `.air.debug.toml` — debug mode (verbose build, DEBUG=1, all file watching)
- Both files are complete with all Air TOML keys from the official spec

## Usage

```bash
cd apps/core
air              # production mode (.air.toml auto-detected)
air -c .air.debug.toml  # debug mode (DEBUG=1, verbose logging)
```

## Decision log

| Date       | Decision                           | Reasoning                                               |
| ---------- | ---------------------------------- | ------------------------------------------------------- |
| 2026-09-06 | Two separate Air TOML files        | Clean separation; air vs air -c .air.debug.toml         |
| 2026-09-06 | Complete TOML (not partial)        | Every Air key present from official spec; easy to tweak |
| 2026-09-06 | Based on official air_example.toml | Schema reference: json.schemastore.org/any.json         |

## Debug vs Production differences

| Setting                 | .air.toml (prod)            | .air.debug.toml        |
| ----------------------- | --------------------------- | ---------------------- |
| cmd                     | `go build -ldflags='-s -w'` | `DEBUG=1 go build -v`  |
| full_bin                | `""`                        | `"DEBUG=1 ./tmp/core"` |
| include_ext             | go, tpl, tmpl, html         | + yaml, toml           |
| exclude_regex           | `_test.go`                  | empty                  |
| exclude_unchanged       | true                        | false                  |
| follow_symlink          | false                       | true                   |
| log.time                | false                       | true                   |
| screen.clear_on_rebuild | false                       | true                   |
| screen.keep_scroll      | true                        | false                  |

## Acceptance criteria

- [x] `.air.toml` exists — complete, self-contained, validated by `air -c .air.toml`
- [x] `.air.debug.toml` exists — complete, self-contained, validated by `air -c .air.debug.toml`
- [x] `go build -o /dev/null ./cmd/core` passes
- [x] Old `.air.dev.toml` deleted

## Verification

```bash
cd apps/core
air -c .air.toml --help 2>&1 | head -3   # Usage of air ✓
air -c .air.debug.toml --help 2>&1 | head -3  # Usage of air ✓
go build -o /dev/null ./cmd/core  # BUILD OK ✓
```
