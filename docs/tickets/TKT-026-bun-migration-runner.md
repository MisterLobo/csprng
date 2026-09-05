# Feature: Bun migration runner for cmd/migrate

- **Type:** feature
- **Tags:** backend, database, dev-tooling
- **Status:** open
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06

## Goal

Wire Bun ORM's migration package into `cmd/migrate` so `core migrate up/down/status` manages versioned SQL migrations generated from Go model structs.

## Background / context

Bun ORM auto-migrates in dev. Production/CI uses versioned SQL migration files committed to the repo, generated from struct changes via `bun migrate:diff`.

## Workflow

```
1. Update Go struct in models/
2. bun migrate:diff → generates migration SQL file
3. Review generated SQL
4. Commit migration + struct
5. core migrate up (prod/CI) applies pending
6. In dev: core serve auto-migrates on startup
```

## Scope

- Wire `github.com/go-bun/bun/migrate` into `cmd/migrate`
- Commands: `migrate up`, `migrate down`, `migrate status`
- Migration files in `migrations/` directory, versioned (`000042_*.up.sql`, `000042_*.down.sql`)
- `core serve` calls `db.AutoMigrate()` for dev mode
- Migration table managed by Bun

## Out of scope

- Raw hand-written SQL migrations (structs drive schema)
- Multi-tenant migration (handled separately)

## Plan

1. Add `github.com/go-bun/bun/migrate` to `go.mod`
2. Implement `runMigrateUp` using Bun migrate
3. Implement `runMigrateDown` using Bun migrate
4. Implement `runMigrateStatus` using Bun migrate
5. Wire `db.AutoMigrate()` into `core serve` startup for dev mode
6. Verify `core migrate up`, `core migrate down`, `core migrate status` work
7. Write migration file generation instructions for dev workflow

## Decision log

| Date       | Decision                      | Reasoning                                                               |
| ---------- | ----------------------------- | ----------------------------------------------------------------------- |
| 2026-09-06 | Structs drive schema          | Bun migrate:diff generates SQL from structs; models are source of truth |
| 2026-09-06 | Versioned SQL migration files | Committed to repo, reviewed, applied via CLI                            |
| 2026-09-06 | Auto-migrate in dev only      | `core serve` calls AutoMigrate(); prod uses `core migrate up`           |

## Acceptance criteria

- [ ] `core migrate up` applies all pending migrations
- [ ] `core migrate down` rolls back last migration
- [ ] `core migrate status` shows applied vs pending
- [ ] `core serve` in dev mode calls `db.AutoMigrate()`
- [ ] Migration files are generated from structs via `bun migrate:diff`
- [ ] `go test ./...` passes

## Verification

```bash
cd apps/core
go build -o /tmp/core ./cmd/migrate
# Test status
/tmp/core migrate status
# Test up
/tmp/core migrate up
# Test down
/tmp/core migrate down
```
