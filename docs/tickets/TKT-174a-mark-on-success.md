# Ticket: Migration runner marks applied only on success

- **Type:** bugfix
- **Priority:** P2 (provisional — `verify`, product DRI ratifies)
- **Tags:** devops, database
- **Status:** draft
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** devops-deploy (author/cutter)
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`

## Goal

`cmd/migrate` records a migration as applied only after its statements succeed, proven by a deliberately failing migration that leaves a clean ledger — so a failed data migration can never leave a false "applied" row that later runs skip.

## Background / context

Child of `docs/tickets/TKT-174-migration-runner-safety.md` (parent keeps goal + phase/scope map; this slice owns the mark-on-success lane). TKT-174:18-20: `cmd/migrate/migrate.go:134-137` does not pass mark-on-success, and Bun v1.2.18 marks a migration applied before `Up` runs (`migrate/migrator.go:211-233`). The parent's 2026-10-04 pre-start decision (a) puts a ledger audit before the flip: owner devops-deploy, trigger this ticket's Plan step 1, database-lead consulted on disposition.

## Scope

- In scope:
  - Pre-start ledger audit of every named venue (Plan step 1): row counts recorded, any applied-without-success row dispositioned before any flip commit.
  - Enable mark-on-success (`WithMarkAppliedOnSuccess(true)`) or an equivalent two-phase ledger in `cmd/migrate`, with the mechanism named in the Decision log.
  - Failing-migration proof on a scratch database: non-zero exit, zero ledger rows for the failed migration.
- Out of scope / non-goals:
  - Migration-content fixes or quarantine (TKT-197 owns the `000001`/`000017` fix shape; this lane touches no committed migration file).
  - Comparator normalization (sibling TKT-174b).
  - Rewrite/lock budgeting (sibling TKT-174c).
  - `migrate diff` capability (TKT-026 owns its open `diff` AC; this lane proceeds on the disclosed render-and-transcribe interim per TKT-154:41 — named handoff, never an AC box).
  - Any production migration run.

## Prerequisites

- WHAT: scratch PostgreSQL for the failing-migration proof (exact host/role/database recorded in Verification at run time). Canonical scratch shape per 188b precedent: Tilt `pgtest` on `127.0.0.1:15432`; the proof itself runs on a scratch database, never on a shared ledger.
- HOW: `CSPRNG_RLS_TEST_DATABASE_URL` + `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1` pair for armed runs; `psql "$SCRATCH_DSN"` for ledger reads.
- WHO: the lane creates its scratch database; the Tilt `pgtest` resource already exists — no new provisioning in this lane.
- STOP LINE: venue unreachable → record the missing path in Verification and stop; never improvise access, never touch the durable cluster (`5432`) or any shared ledger as fallback.

## Plan

1. Ledger audit (owner devops-deploy): read `schema_migrations` on every named venue, record row counts, disposition any applied-without-success row before any flip commit.
2. Implement the flip (`WithMarkAppliedOnSuccess(true)` or the Decision-log-named equivalent) in `cmd/migrate`.
3. Failing-migration proof on a scratch database (AC3 bar).
4. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-04 | Cut as the first 174 child: ledger semantics only, no content/gate/budget work | The false-applied ledger is the unrecoverable hazard (manual ledger surgery afterwards); it is runner behavior independent of any one migration, and it must land before the parent e2e can assert ledger exactness | Fold back into the parent (rejected: re-creates the multi-lane close bar the 2026-10-04 review ruled unpromotable) |
| 2026-10-04 | Provisional priority P2 (`verify`; product DRI ratifies via append-only re-level row) | A false "applied" row loses data by skipping real statements on re-run: P2-band data-integrity risk in landed code | P5 venue/CI enablement (rejected: this changes ledger semantics, not just test wiring) |
| 2026-10-04 | Audit runs inside this lane before the flip commit, owned by the implementing lane | Only the lane that flips the semantics controls flip timing; an unaudited flip launders prior false-applied rows into silently skipped migrations; database-lead is consulted on disposition, not owner of timing | Separate audit ticket (rejected: splits the guard from the guarded change across two closes) |

## Acceptance criteria

- [ ] Ledger audit recorded before any flip commit: every named venue's `schema_migrations` row count pasted in Verification, each applied-without-success row dispositioned. Pass: `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -tAc 'SELECT count(*) FROM schema_migrations;'` exit 0 with the count recorded, plus the disposition list (an empty list with the venues named counts as recorded).
- [ ] Mark-on-success enabled in `cmd/migrate` (Bun `WithMarkAppliedOnSuccess(true)` or the Decision-log-named equivalent). Pass: `rg -n 'WithMarkAppliedOnSuccess' apps/core/cmd/migrate/migrate.go` exit 0 showing the enabled form (or the named equivalent's call site).
- [ ] A deliberately failing migration leaves a clean ledger on a scratch database. Pass (workdir `apps/core`): `go run ./cmd/migrate up --migrations-dir <scratch-dir-with-failing-migration>` exit non-zero, and `psql "$SCRATCH_DSN" -tAc "SELECT count(*) FROM schema_migrations WHERE name='<failing-name>'"` outputs `0`.

## Verification

Not yet run.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | testing + QA (pending) | QA gate: scoped suite + coverage | Not run |
| — | QA (pending) | Static gate: `go vet ./...` | Not run |
| — | devops-qa (pending) | Doc-integrity gate (FINAL gate, read-only) | Not run |
| — | team lead (pending) | Close verdict + commits | Not run — Status stays `draft` until this row lands |

## Risks / open questions

- The flip may surface venues whose ledgers already contain applied-without-success rows — that is exactly what the Plan-step-1 audit exists to find before the semantics change.
- No CI (TKT-172 `open`): all bars above run manually until CI lands (close-qualifier, not start-blocker).
- `migrate diff` stays missing (`unknown command "diff"`): owned by TKT-026; this lane proceeds on the render-and-transcribe interim per TKT-154:41.
