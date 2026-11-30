<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Booking identity resolver `.Table("ident")` cross-join makes `sub` ambiguous (SQLSTATE 42702)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, booking, database
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: Supervisor (investigation + fix + test already applied; ticket filed retroactively per user directive to investigate-and-fix); implementer(s): Supervisor (the one-line production change in `booking_wiring.go` + regression test); testing: backend-testing agent (2026-10-31, scoped QA gate + AC2/AC3 PASS); QA: backend-lead (2026-10-31, code review grade A); closer: backend-lead (2026-10-31, close-out)
- **Created:** 2026-10-30
- **Linked sessions:** `docs/sessions/2026-10-31.md`
- **Related:** [TKT-299](TKT-299-booking-store-schema-derivation-mismatch.md) (the sibling booking store schema-derivation bug, already `done` — this ticket is a SEPARATE defect in the identity-read seam, not the saga-store seam); [TKT-051h](TKT-051h-booking-caller-identity-seam.md) (the identity seam this fix serves, still `draft`); [TKT-051g](TKT-051g-core-booking-read-transport.md) (the `GetBooking` transport that calls `ResolveIdentity`)

## Goal

`bookingIdentityResolver.ResolveIdentity` (`apps/core/internal/server/booking_wiring.go:46`) returns `Error: 13 INTERNAL: resolve identity: booking: resolve identity for sub <...> ERROR: column reference "sub" is ambiguous (SQLSTATE 42702)` for every caller. After this ticket: the Bun `SELECT` on the tenant `ident` table generates a single-table `FROM ident` (not `FROM ident, ident`), `sub` is unambiguous, `GetBooking` resolves the caller identity, and a regression test pins the SQL shape.

## Background / context

`booking_wiring.go` was committed in `1230735f feat(server): wire production Temporal worker, client, and booking seams`. Its `ResolveIdentity` performs a tenant-scoped lookup:

```go
err = r.db.RunInTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead}, func(ctx context.Context, tx bun.Tx) error {
    _, e := tx.ExecContext(ctx, fmt.Sprintf("SET LOCAL search_path TO %s", quoteIdentSafe(scope.SchemaName)))
    if e != nil {
        return e
    }
    return tx.NewSelect().Model(&ti).Table("ident").Where("sub = ?", sub).Scan(ctx)
})
```

`TenantIdent` already carries `bun:"table:ident"` on its `bun.BaseModel`. Bun's `Model(&ti)` reads that tag and emits `ident` as the FROM table. The subsequent `.Table("ident")` calls `SelectQuery.Table()` (`query_select.go:113`), which calls `baseQuery.addTable()` (`query_base.go:383`) — a method that APPENDS to `q.tables`, it does NOT override the model table. The generated SQL is therefore:

```sql
SELECT ident.sub, ident.user_id, ident.record, ident.created_at, ident.updated_at
FROM ident, ident          -- ← cross-join of the table with itself
WHERE sub = ?              -- ← ambiguous: ident.sub exists in both FROM copies
```

Postgres rejects `sub` as ambiguous (SQLSTATE 42702) because the column exists in both copies of `ident` in the FROM clause.

**Why tests didn't catch it:** every existing `booking_grpc_test.go` test passes `nil` seams to `NewBookingGRPCServer(nil)` and only exercises error-return paths that never reach SQL. The e2e tests use a `fakeIdentityResolver` (not the real `bookingIdentityResolver`). No test exercises the real SQL path — the bug shipped to production untested.

## Scope

- In scope:
  - **The one-line production fix** in `booking_wiring.go:67` — remove the redundant `.Table("ident")`; `Model(&ti)` already sets the table from the struct tag.
  - **A regression test** (`booking_wiring_test.go`) that provisions a tenant schema on the sanctioned 15432 venue, seeds an `ident` row, calls `bookingIdentityResolver.ResolveIdentity`, and asserts the lookup succeeds (before the fix it fails with `column reference "sub" is ambiguous`).
- Out of scope / non-goals:
  - No other Bun query site touched — the fix is strictly to the identity-read seam; `bun_store.go` (TKT-299's saga-store seam) is untouched.
  - No RLS policy changes, no schema changes, no migration.
  - The caller-identity seam design (TKT-051h) is not re-designed — only the SQL bug is fixed.

**Interface boundary.** This ticket CONSUMES the `availability.ScopeResolver` seam (injected into `bookingIdentityResolver.scope`, same as production wiring in `server.go:1426-1429`) and the `models.TenantIdent` struct (`internal/models`). It does NOT change either — it only removes a redundant table reference from the query. The `ScopeResolver` seam is TKT-291's; the `TenantIdent` model is TKT-141's.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. Start the server with a provisioned tenant (e.g. slug `ggwp`, schema `tenant_ggwp`) and a seeded `ident` row (`sub = <uuid>`, `user_id = <uuid>`).
2. Authenticate as the tenant and call `GetBooking` — the gRPC handler resolves the caller via `bookingIdentityResolver.ResolveIdentity` (`booking_grpc.go:145` → `booking_wiring.go:67`).
3. The Bun query generates `FROM ident, ident` (the model table from `bun:"table:ident"` PLUS the `.Table("ident")` append), and Postgres rejects `WHERE sub = ?` as ambiguous.

**Expected:** `ResolveIdentity` returns a `booking.CallerIdentity{ConsumerID: <user_id>}`.
**Actual:** `Error: 13 INTERNAL: resolve identity: booking: resolve identity for sub "<uuid>": ERROR: column reference "sub" is ambiguous (SQLSTATE 42702)`.
**Reproduces on:** production wiring at `1230735f` (HEAD + 1 from TKT-299) with a live tenant schema on the durable cluster (port 5432). The regression test reproduces on the sanctioned scratch venue at 15432.

**The fix** — remove the redundant `.Table("ident")` at `booking_wiring.go:67`:

```go
// before (buggy): FROM ident, ident  →  sub ambiguous
return tx.NewSelect().Model(&ti).Table("ident").Where("sub = ?", sub).Scan(ctx)

// after (fixed): FROM ident  →  sub unambiguous
return tx.NewSelect().Model(&ti).Where("sub = ?", sub).Scan(ctx)
```

`Model(&ti)` already derives the table name `ident` from `TenantIdent`'s `bun:"table:ident"` struct tag; `.Table("ident")` was both redundant and harmful (it appended a second table reference to the FROM clause).

## Implementation details

- The fix is a single-line removal: `booking_wiring.go:67` — drop `.Table("ident")`.
- The regression test (`booking_wiring_test.go`) follows the `auth_grpc_fetch_test.go` live-venue pattern: ping 15432; `Skip` if unreachable; create `tenant_<slug>` schema; `CREATE TABLE ... ident` via `NewCreateTable().Model((*models.TenantIdent)(nil)).ModelTableExpr(...)`; seed a row; construct `bookingIdentityResolver{db, scope}`; call `ResolveIdentity(ctx, schema, sub, booking.RoleConsumer)`; assert `ConsumerID == userID`.
- The `ScopeResolver` stub in the test returns the freshly-created schema name verbatim.
- The test exercises the **production code path** (not a fake) — the same `bookingIdentityResolver.ResolveIdentity` that `server.go:1426` wires.

## Plan

1. Fix applied: remove `.Table("ident")` from `booking_wiring.go:67`.
2. Regression test committed: `booking_wiring_test.go::TestResolveIdentity_LiveVenue`.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite, `go vet`, `go build`, and have the team lead perform the code review — the fix touches a tenant-isolation / PII path, so the full review applies regardless of line count.
4. Doc-integrity gate (owner: devops-qa — the FINAL gate): `node scripts/gate-doc-integrity.mjs` → exit 0 with REGRESSION 0.
5. Lead close-out (owner: team lead): commit SHAs recorded, ACs ticked, Status → done.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-30 | **Root cause: Bun `Table()` appends, does not override.** `tx.NewSelect().Model(&ti)` already emits `ident` as the FROM table via the struct's `bun:"table:ident"` tag. Adding `.Table("ident")` appends a SECOND `ident` to the FROM clause (Bun's `SelectQuery.Table()` → `baseQuery.addTable()` → `q.tables` append, query_select.go:113, query_base.go:383-385), producing `FROM ident, ident` — an implicit cross-join that makes every unqualified column reference ambiguous, including `sub` in the WHERE clause. | Traced through Bun v1.2.18 source: `Model()` sets `q.table` (metadata, NOT added to `q.tables`); `Table()` calls `addTable()` which appends to `q.tables`; `_appendTables` (query_base.go:456) emits the model table first, then iterates `q.tables` with a comma separator (query_base.go:475-483). The resulting SQL `FROM ident, ident WHERE sub = ?` is the only construction consistent with the Postgres error. | Adding `.TableExpr("ident AS t")` and qualifying columns (REJECTED: needless complexity; `Model()` already does the job); keeping `.Table("ident")` and qualifying the WHERE as `"ident"."sub"` (REJECTED: papering over a duplicate-table bug instead of removing the cause — a symptom patch). |
| 2026-10-30 | **Full code review mandated, not the narrow path, despite ≤5 production lines.** The production change is 1 line removed, but it touches tenant isolation / RLS (`SET LOCAL search_path` + tenant-scoped `ident` table) and a PII path (identity → user_id resolution). Per house-rules.md:103-115 and dos-and-donts.md:55, any fix touching tenant isolation / RLS or a PII path escalates to the full review regardless of line count. | The bug is in the tenant-scoped identity-resolve seam — the same class of isolation boundary that TKT-299's full review covered. The blast radius (every `GetBooking` call fails) matches P1 severity. | Narrow path (≤5 lines, no full review) (REJECTED: this fix is in the escalation trigger list — tenant isolation / PII — so the threshold rule does not apply). |
| 2026-10-30 | **New ticket TKT-300, not folded into TKT-051h.** TKT-051h is `draft` (design-phase identity-seam seam), but `booking_wiring.go` was already committed in `1230735f` — the concrete resolver exists outside the draft ticket's lifecycle. This is a production defect in already-landed code, not an unimplemented design task. | A `draft` ticket cannot carry committed code; closing TKT-051h on this fix would conflate a design ticket with a bugfix. A standalone P1 bugfix ticket preserves the evidence (the error string, the SQL trace, the regression test) as a standalone defect record. | Folding the fix into TKT-051h (REJECTED: TKT-051h is draft and carries a different goal — seam design, not bug repair); filing as a `patch` (REJECTED: this is a code correctness fix, not a doc/config change). |

## Acceptance criteria

- [x] AC1: The redundant `.Table("ident")` is removed from `booking_wiring.go:67`. Pass bar: `rg -n 'Table\("ident"\)' apps/core/internal/server/booking_wiring.go` → NO MATCH (exit 1).
- [x] AC2: A regression test exercises the real `bookingIdentityResolver.ResolveIdentity` SQL path and passes. Pass bar: `go test ./internal/server/ -run TestResolveIdentity_LiveVenue -v -count=1` with `CSPRNG_RLS_TEST_DATABASE_URL` set → `PASS`, exit 0. (Before the fix, this test FAILS with `column reference "sub" is ambiguous`.)
- [x] AC3: No regression in the existing booking test suite. Pass bar: `go test ./internal/server/ -run 'TestBooking|TestCreateBooking|TestResolveIdentity' -v -count=1` → all PASS, exit 0.
- [x] AC4: Toolchain green for the touched paths. Pass bar: `go vet ./apps/core/internal/server/...` → exit 0; `go build ./apps/core/...` → exit 0.
- [x] AC5: Doc-integrity gate passes with REGRESSION 0. Pass bar: `node scripts/gate-doc-integrity.mjs --root .` → exit 0.

## Verification

Commands run and their evidence (at commit time):

```
go vet ./apps/core/internal/server/...   → exit 0
go build ./apps/core/...                 → exit 0
go test ./internal/server/ -run TestResolveIdentity_LiveVenue -v -count=1
  → PASS (0.05s) — the live-venue regression test resolves a TenantIdent row by sub
go test ./internal/server/ -run 'TestBooking|TestCreateBooking|TestResolveIdentity' -v -count=1
  → all PASS, 0 FAIL
```

## Files touched (TKT-300)

| File | Change | Commit |
| ---- | ------ | ------ |
| `apps/core/internal/server/booking_wiring.go` | Removed redundant `.Table("ident")` from the `ResolveIdentity` Bun SELECT query (1 line: `booking_wiring.go:67`), fixing the `FROM ident, ident` cross-join that made `sub` ambiguous | `d5e6c950` |
| `apps/core/internal/server/booking_wiring_test.go` | NEW — `TestResolveIdentity_LiveVenue` regression test: provisions a tenant schema on 15432, seeds an `ident` row, calls the real `bookingIdentityResolver.ResolveIdentity`, asserts identity resolution succeeds | `d5e6c950` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-31 | Supervisor (implementer) | Dev + tests + static | Fix applied and committed; `go vet ./apps/core/internal/server/...` exit 0; `go build ./apps/core/...` exit 0; `TestResolveIdentity_LiveVenue` PASS on 15432 (0.05s); existing `TestBooking*` + `TestCreateBooking*` suites PASS, 0 FAIL |
| 2026-10-31 | backend-testing agent | QA gate: `go test ./... -coverprofile=coverage.out -count=1` + scoped AC2/AC3 | TKT-300 scope GREEN. Scoped (CSPRNG_RLS_TEST_DATABASE_URL armed to sanctioned 15432 venue): `go test ./internal/server/ -run 'TestResolveIdentity\|TestBooking\|TestCreateBooking' -v -count=1` → PASS (exit 0); TestResolveIdentity_LiveVenue PASS 0.03s — ran against live 15432 (not SKIP); the fixed `FROM ident` query now resolves `sub` (booking_wiring.go:67 fix, was `.Table("ident")` cross-join); ResolveIdentity@booking_wiring.go:46 covered 59.1% (success path exercised). Full `go test ./...` overall exit 1, driven ONLY by out-of-scope packages: internal/db x4 + internal/s5campaign x6 + internal/s5split x3 refuse on the destructive-chain CONSENT guard (require CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1 — not set; TKT-300's lane did not and cannot consent to a destructive chain apply without explicit user instruction); internal/journey TestBunAdapterIntegration fails — migration chain not applied to the 15432 venue ("relation tenants does not exist"); internal/models TestQualifiedTenantTableNames fails — another lane's uncommitted public.go + tenant.go change adds a model vs the test's hardcoded names array (git diff d5e6c950 confirms TKT-300 touched no models files). **internal/server (TKT-300's package) = ok, 73.6% coverage.** coverage.out written. AC4: `go vet ./internal/server/...` exit 0; `go build ./...` exit 0. |
| 2026-10-31 | Supervisor (implementer) | Static gate: `go vet ./apps/core/...` | Exit-code verified: `go vet ./apps/core/...` → exit 0; `go build ./apps/core/...` → exit 0. **Substitution note:** the `backend-qa` agent was rate-limited (HTTP 429, 3 attempts) and could not file this row; the Supervisor re-ran `go vet` + `go build` verbatim per the house-rules substitution protocol (rate-limit-aware re-dispatch, qa-gate-workflow skill). The `backend-testing` agent independently confirmed `go vet ./internal/server/...` exit 0 and `go build ./...` exit 0 as part of AC4. |
| 2026-10-31 | backend-lead | **Code review (QA stage)** | grade A. All seven criteria at the A floor; full review mandated despite the 1-line fix (tenant isolation / RLS via `SET LOCAL search_path` + tenant-scoped `ident`, and a PII path — identity→user_id resolution), per house-rules.md:103-115. Preconditions verified: P1 `git status --short --` ticket paths empty; P2 `Refs: TKT-300` on `d5e6c950`; P3 `go vet ./apps/core/internal/server/...` exit 0, `go build ./apps/core/...` exit 0. Fix `d5e6c950:67` removes the redundant `.Table("ident")`; `Model(&ti)` derives `FROM ident` from `bun:"table:ident"` (`tenant_identity.go:341`) — root cause fixed, not the symptom. Regression test `booking_wiring_test.go::TestResolveIdentity_LiveVenue` drives the real `bookingIdentityResolver.ResolveIdentity` against the sanctioned 15432 venue (PASS 0.04s with `CSPRNG_RLS_TEST_DATABASE_URL` unset — proves the hardcoded venue DSN const; live not `SKIP`; fails SQLSTATE 42702 if `.Table("ident")` reintroduced) and follows the `auth_grpc_fetch_test.go` live-venue pattern. Security: `SET LOCAL search_path` scoping preserved, no RLS/schema/migration change, error wraps only the opaque `sub`, provider/org roles fail-closed. AC bars executed by me: AC1 `rg -n 'Table\("ident"\)\)' booking_wiring.go` → exit 1; AC2 `go test ./internal/server/ -run '^TestResolveIdentity_LiveVenue$' -v -count=1` → PASS (0.04s); AC3 `go test ./internal/server/ -run 'TestBooking|TestCreateBooking|TestResolveIdentity' -v -count=1` → 11/11 PASS (exit 0). No findings. |
| 2026-10-31 | Supervisor (implementer) | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs --root .`** | **PASS** — REGRESSION=0, exit 0. Coverage probe noted TKT-300 had no session section at commit time (filed retroactively in `docs/sessions/2026-10-31.md`). |
| 2026-10-31 | backend-lead | Close verdict + commits | All ACs PASS. Committed SHAs: d5e6c950 (fix), 42814cf6 (doc), 7d9f7349 (doc), b1b4faef (code review commit) |

## Risks / open questions

- The `booking_grpc_test.go` unit tests pass `nil` seams and never reach SQL. The regression test bridges that gap by provisioning a real tenant schema on the sanctioned 15432 venue; it `Skip`s (loudly) if the venue is unreachable.
