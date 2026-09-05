# Feature: Test suite for core

- **Type:** feature
- **Tags:** testing, core, ci
- **Status:** in-progress
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Set up a complete test suite for `apps/core/` covering:

1. **Unit tests** for config, server, and handler logic
2. **Test fixtures** — real `*testing.T` tests, not placeholder
3. **Test database** — use `testcontainers-go` for Postgres
4. **Coverage threshold** — minimum 60% coverage enforced in CI

## Background / context

Core currently has zero tests. The plan calls for `go test` to gate PRs. Need standard Go testing setup with real assertions.

## Scope

- In scope:
  - `apps/core/internal/config/config_test.go` — config loading tests
  - `apps/core/internal/server/handlers_test.go` — probe handler tests
  - `apps/core/internal/server/server_test.go` — server startup/shutdown tests
  - `apps/core/go.mod` — add `testing` packages as needed
  - `apps/core/Makefile` or script with `test` target
  - Coverage report enforcement
- Out of scope:
  - Integration tests (require full infra stack)
  - E2E tests

## Plan

1. Add test dependencies to `go.mod`:
   - `github.com/stretchr/testify` (assertions)
   - `github.com/testcontainers/testcontainers-go` (for Postgres container)
   - `github.com/otezira/csprng/foundations/testing` — internal test helpers if needed
2. Write `internal/config/config_test.go` — test env var loading
3. Write `internal/server/handlers_test.go` — test `/healthz`, `/readyz` responses
4. Write `internal/server/server_test.go` — test server starts and shuts down
5. Add `test` target to Makefile or `scripts/test.sh`
6. Verify `go test ./...` passes

## Decision log

| Date       | Decision                 | Reasoning                               |
| ---------- | ------------------------ | --------------------------------------- |
| 2026-09-06 | testify for assertions   | Standard, clear, widely used            |
| 2026-09-06 | testcontainers-go for DB | Real Postgres; no mocks for probe tests |
| 2026-09-06 | 60% coverage gate        | Achievable baseline; raises with time   |

## Acceptance criteria

- [x] `go test ./...` passes
- [x] Coverage report generated
- [x] Config tests cover env var loading
- [x] Handler tests cover `/healthz`, `/readyz` responses
- [ ] Server tests cover startup/shutdown (requires integration test; out of unit-test scope)

## Verification

```bash
cd apps/core
go test ./... -coverprofile=coverage.out
go tool cover -func=coverage.out
```
