# Feature: CLI command tests for cmd/migrate

- **Type:** feature
- **Tags:** testing, core, ci, dx
- **Status:** open
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06

## Goal

Add test coverage for `cmd/migrate` and `cmd/admin` CLI commands — verifying flag parsing, output, and exit codes.

## Background / context

TKT-021 covers `internal/config` and `internal/server` unit tests. CLI commands in `cmd/*` were intentionally excluded. CLI testing requires subprocess/exec approach since cobra commands aren't easily unit-tested.

## Scope

- `cmd/migrate` — test `up`, `down`, `status`, `diff` commands
- `cmd/admin` — test `--help` and basic flag parsing
- Use subprocess/exec to run compiled binary and verify output
- Exit codes tested for success and failure cases
- Build binary in `tmp/` directory (Air's `tmp_dir`)

## Out of scope

- Integration tests (require full DB)
- Network calls (mock/stub not needed — just output verification)

## Plan

1. Add test files in `cmd/migrate/migrate_test.go` and `cmd/admin/admin_test.go`
2. Test `migrate --help` outputs expected commands
3. Test `migrate status` exits cleanly (even if DB unreachable)
4. Test `admin --help` works
5. Verify `go test ./cmd/...` passes

## Decision log

| Date       | Decision                       | Reasoning                                             |
| ---------- | ------------------------------ | ----------------------------------------------------- |
| 2026-09-06 | Subprocess/exec approach       | Cobra commands need full binary; can't mock easily    |
| 2026-09-06 | Test output only, not DB calls | DB-unreachable is valid state; test the command layer |

## Acceptance criteria

- [ ] `migrate --help` shows up, down, status, diff commands
- [ ] `migrate status` exits with code 0 (even if no DB)
- [ ] `admin --help` exits with code 0
- [ ] `go test ./cmd/...` passes

## Verification

```bash
cd apps/core
go test -v ./cmd/...
```
