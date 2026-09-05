# Feature: Migration system — core CLI manages diffs and versioning

- **Type:** feature
- **Tags:** backend, database, dev-tooling
- **Status:** open
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06

## Goal

Build a migration system where `cmd/migrate` owns the full pipeline: schema diffing from Go structs, migration file generation, and migration execution.

## Background / context

Bun is the ORM for querying — not migrations. Bun has no `migrate:diff`. Migrations are managed entirely by the core CLI, including diff generation. This is custom-built.

## Workflow

```
1. Update Go struct in models/
2. core migrate diff → compares structs against DB schema, generates SQL migration file
3. Review generated SQL (code review)
4. Commit migration + struct
5. core migrate up (prod/CI) applies pending
6. In dev: core serve calls db.AutoMigrate() for iteration
```

**Note:** `db.AutoMigrate()` is dev-only convenience — it mutates schema directly without migration files. Not used in production.

## Scope

- Implement `core migrate diff` — schema diff generator
  - Uses Bun to introspect DB schema
  - Compares against Go struct definitions in `internal/models/`
  - Generates SQL migration files in `migrations/` directory (working directory)
  - Temp diff output stays inside project working directory
- Implement `core migrate up` — apply pending migrations
- Implement `core migrate down` — rollback last migration
- Implement `core migrate status` — show applied vs pending
- Migration files in `migrations/` directory, versioned SQL (`000042_*.up.sql`, `000042_*.down.sql`)
- Migration table tracks applied migrations
- `core serve` calls `db.AutoMigrate()` for dev mode only

## Out of scope

- Bun's migrate package (not used)
- Multi-tenant migration (handled separately)
- Auto-migrate in production (explicit migrations only)

## Plan

1. Design migration file format and naming convention
2. Build schema diff engine — compare Go structs against live DB
3. Implement `core migrate diff` — generates `.up.sql` and `.down.sql`
4. Implement migration table and state tracking
5. Implement `core migrate up`
6. Implement `core migrate down`
7. Implement `core migrate status`
8. Wire `db.AutoMigrate()` into `core serve` dev mode
9. Verify all commands work

## Decision log

| Date       | Decision                        | Reasoning                                                                    |
| ---------- | ------------------------------- | ---------------------------------------------------------------------------- |
| 2026-09-06 | Core CLI owns migration diff    | Bun has no diff; custom-built differ compares structs to DB schema           |
| 2026-09-06 | Structs are source of truth     | Models define schema; diff generates migration SQL from struct changes       |
| 2026-09-06 | Versioned SQL migration files   | Committed to repo, reviewed, applied via CLI in prod/CI                      |
| 2026-09-06 | Temp files in working directory | Diff output stays in project dir, not /tmp; easy to review before committing |
| 2026-09-06 | Auto-migrate dev-only           | `core serve` calls AutoMigrate(); prod uses explicit `core migrate up`       |

## Acceptance criteria

- [ ] `core migrate diff` generates SQL migration from struct changes
- [ ] `core migrate up` applies all pending migrations
- [ ] `core migrate down` rolls back last migration
- [ ] `core migrate status` shows applied vs pending
- [ ] `core serve` in dev mode calls `db.AutoMigrate()`
- [ ] Migration files are versioned and committed to repo
- [ ] `go test ./...` passes

## Verification

```bash
cd apps/core
go build -o ./bin/core ./cmd/migrate
# Generate diff
./bin/core migrate diff
# Apply migrations
./bin/core migrate up
# Check status
./bin/core migrate status
# Rollback
./bin/core migrate down
```
