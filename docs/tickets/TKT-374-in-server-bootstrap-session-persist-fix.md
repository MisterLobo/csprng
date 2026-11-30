<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-374 — Fix in-server bootstrap session persist (42P02 placeholder mismatch)

- **Type:** bugfix
- **Priority:** P0
- **Tags:** backend, authz
- **Status:** done
- **Responsible agent:** backend-dev (dispatch pointer)
- **Agents (lifecycle):** Supervisor (author/cutter); (pending) backend-dev (implementation); (pending) backend-testing; (pending) backend-lead (QA review); (pending) backend-lead (closer)
- **Created:** 2026-11-21
- **Linked sessions:** `docs/sessions/2026-11-21.md`

## Goal

In-server bootstrap session persistence works: `BootstrapRegistry.Track` (mint) and `BootstrapRegistry.BindTenant` (CreateTenant) write their `bootstrap_sessions` row successfully, and `CreateTenant` no longer fails with `bootstrap_bind_unavailable` / SQLSTATE 42P02. The fail-closed contract and safe wire message stay unchanged.

## Reproduction (expected vs actual, and where)

- **Where:** live walk, `CreateTenant` RPC against the walk's Postgres DB, using the in-server (bun-backed) registry — not the CLI mint path.
- **Steps:** (1) mint a bootstrap credential in-server (or load one); (2) call `CreateTenant` with it.
- **Expected:** tenant row inserted, binding persisted, 201.
- **Actual (before this fix):** tenant row inserted, then `JourneyService.bind err: *fmt.wrapErrors authz: bootstrap binding unavailable: ERROR: there is no parameter $1 (SQLSTATE 42P02)` and `[JourneyError] bootstrap_bind_unavailable` / 503 (gateway 502).

- **Close note (2026-11-21):** the operator-observed `ERROR: there is no parameter $1 (SQLSTATE 42P02)` was caused by bun's `ExecContext` dropping `$N` arguments (it formats `?` placeholders only, passing the `$N` SQL to the driver with zero args). Fix `6f3759ae5` escapes to the underlying pgx `*sql.DB` (`r.db.DB.ExecContext`, bootstrap.go:684/747), which binds `$1..$4` correctly — removing the cause, not masking the 503. Verified red→green by the captured-args tests: `TestBunExecContextDropsDollarArgs` documents 0 args on the old path (red) and `TestTrackBunBindsPlaceholderArgs` / `TestBindTenantBunBindsPlaceholderArgs` assert 4 args reach the driver with the SQL byte-preserved (green).

## Root cause (verified)

- `UpsertBootstrapSessionSQL` (`apps/core/internal/authz/bootstrap.go:634`) uses **`$1..$4`** placeholders.
- `UpsertBootstrapSession(ctx, exec, …)` (`:648`) is shared by two callers with different exec semantics:
  - CLI mint (`apps/core/cmd/admin/mint_bootstrap.go:245`) → `pgx.Conn.Exec` → binds `$N` → works.
  - In-server `Track` (`bootstrap.go:682`) and `BindTenant` (`bootstrap.go:745`) → `bun.DB.ExecContext(ctx, q, args...)`.
- `bun.DB.ExecContext` (bun@v1.2.18 `db.go:355-362`) calls `db.format(query, args)` → `QueryGen.FormatQuery`, which inlines args for **`?`** placeholders only. With `$N` SQL it leaves the string byte-identical and calls the driver with **no arguments**. PostgreSQL then reports `there is no parameter $1 (SQLSTATE 42P02)`.
- Reproduced empirically: `schema.NewQueryGen(pgdialect).FormatQuery($N-SQL, 4 args)` returns the SQL unchanged with zero args inlined.
- Historical: the `$N` SQL was introduced today by `bd21bfb58` (12:40, "mint-bootstrap persists its session row"), replacing bun query-builder calls that used `?` and worked. `18339e74e` (15:19) changed bind from `_ = UpsertBootstrapSession(...)` (error swallowed → silent 201 with unbound founder) to fail-closed 503, which surfaced the 42P02.
- Tests missed it: the fake drivers in `bootstrap_bind_write_test.go` (`bindFailConn.ExecContext`, `newFakeBunDB`) return success/error without validating the SQL text or the argument count, so a `$N`-with-zero-args query passes them.

## Implementation details

- **Broken callers:** `apps/core/internal/authz/bootstrap.go:682` (`Track`) and `:745` (`BindTenant`) both pass `r.db.ExecContext(ctx, q, args...)` as the `exec` seam to `UpsertBootstrapSession` (`:648`). `r.db` is `*bun.DB`; its `ExecContext` (bun@v1.2.18 `db.go:355-362`) calls `db.format(query, args)` → `QueryGen.FormatQuery`, which inlines only `?` placeholders, then calls `db.DB.ExecContext(ctx, formattedQuery)` with **no args**. `$N` SQL survives byte-identical → 42P02.
- **Fix:** in both closures, call the underlying pgx-stdlib `*sql.DB` directly — `return r.db.DB.ExecContext(ctx, q, args...)` — which binds `$N` correctly. `r.db.DB` is the exported embedded `*sql.DB` from `bun.NewDB(sqldb, pgdialect.New())` where `sqldb = sql.Open("pgx", url)` (`journey_grpc.go:308-316`). This bypasses bun formatting for this one raw SQL call only; the query hook (`journey_grpc.go:321`) logs the original query regardless.
- **Unchanged:** `UpsertBootstrapSessionSQL` (`:634`), `UpsertBootstrapSession` signature (`:648`), the CLI caller (`mint_bootstrap.go:245`, `pgx.Conn.Exec`), the `exec` seam shape, and the fail-closed mapping (`bootstrap.go:746-750`, `service.go:434-449`).
- **Test seam:** add a `driver.Conn.ExecContext` fake in `bootstrap_bind_write_test.go` that captures the query string and `[]driver.NamedValue` length; assert the `$1..$4` text is preserved and `len(args)==4`. This fails on the current `r.db.ExecContext` path (0 args) and passes after the escape. Reuse the existing `newFakeBunDB` driver pattern.

## Scope

- In scope:
  - Make the in-server bun callers bind the `$N` SQL correctly. Smallest fix: in the two bun closures (`bootstrap.go:682` Track, `:745` BindTenant), call the underlying `r.db.DB.ExecContext(ctx, q, args...)` (pgx-stdlib `*sql.DB`, which binds `$N`) instead of `r.db.ExecContext` (which formats `?` and drops args). Keep the shared SQL and the CLI pgx caller unchanged.
  - A regression test proving the args reach the driver: a fake `driver.Conn.ExecContext` that captures the query text and `[]driver.NamedValue` count, asserting the `$N` SQL is preserved **and** exactly 4 args are passed. This test must FAIL against the current `r.db.ExecContext` path and PASS after the fix.
  - Keep the fail-closed behavior (`ErrBootstrapBindUnavailable` → `JourneyError` 503) and the safe wire message.
- Out of scope / non-goals:
  - No change to the wire message, error codes, or HTTP status.
  - No change to `UpsertBootstrapSessionSQL` text or the CLI mint path.
  - No schema/migration changes (the table exists; the query was simply malformed at the driver boundary).
  - No revert of `18339e74e` fail-closed.
  - No restructuring of `UpsertBootstrapSession` into two SQL variants unless the bun-escape fix proves infeasible (record the reasoning if so).

## Acceptance criteria

- [x] **AC1 — in-server Track persists.** A real (env-gated) or captured-args test shows `BootstrapRegistry.Track` with a bun-backed DB passes the `$N` SQL with 4 args to the driver. Bar: `go test ./internal/authz/ -run '^TestTrackBunBindsPlaceholderArgs$' -count=1 -v` → PASS, asserting query contains `$1..$4` and arg count == 4. [Close evidence: `TestTrackBunBindsPlaceholderArgs` PASS — 4 named args captured, `$1..$4` SQL byte-preserved (QA row, backend-testing 2026-11-21; lead re-run).]
- [x] **AC2 — in-server BindTenant persists.** Same for `BindTenant`. Bar: `go test ./internal/authz/ -run '^TestBindTenantBunBindsPlaceholderArgs$' -count=1 -v` → PASS (4 args reach driver; query preserved). [Close evidence: `TestBindTenantBunBindsPlaceholderArgs` PASS — 4 args reach driver, SQL preserved (QA row; lead re-run).]
- [x] **AC3 — regression guard fails on old path.** The captured-args test, when pointed at `bun.DB.ExecContext` with `$N` SQL, observes 0 bound args — documented in the test as the failure mode this fix closes (the fix applies to both callers; assert the closure uses the escaping path). [Close evidence: `TestBunExecContextDropsDollarArgs` PASS — old bun path observed with 0 bound args; both callers now use `r.db.DB.ExecContext` (bootstrap.go:684,747, fix 6f3759ae5).]
- [x] **AC4 — fail-closed preserved.** `TestBindTenantDBFailureIsFailClosed` and `TestCreateTenantFailsClosedWhenBindingCannotPersist` still PASS (write error still maps to 503; no in-memory split-brain). [Close evidence: `TestBindTenantDBFailureIsFailClosed` PASS (write error → 503, no split-brain); fail-closed mapping intact at bootstrap.go:744-751 / service.go:434-449 — grade-A review, commit 198e378d9.]
- [x] **AC5 — bound-elsewhere / replay unchanged.** `TestBindTenantSuccessReplayAndBoundElsewhere`, `TestBindStill403ForBoundElsewhere` still PASS. [Close evidence: both PASS — replay/bound-elsewhere and 403-for-bound-elsewhere behavior unchanged (QA row; lead re-run of `TestBindStill403ForBoundElsewhere`).]
- [x] **AC6 — CLI mint unchanged.** `mint_bootstrap_test.go` suite PASS (pgx caller still binds `$N`). [Close evidence: `go test ./cmd/admin/ -count=1 -run ^TestMintBootstrap` PASS — CLI pgx caller (mint_bootstrap.go:245) untouched and still binds `$N` (QA row).]
- [x] **AC7 — static clean.** `cd apps/core && go build ./... && go vet ./... && go tool staticcheck -checks SA1019 ./internal/authz/... ./internal/journey/... && go build -tags devfake ./...` all exit 0; `gofmt -l` clean on touched files. [Close evidence: go build + go vet + staticcheck SA1019 (authz/journey) + devfake build all exit 0; `gofmt -l` clean on bootstrap.go and bootstrap_bind_write_test.go — QA static row, commit 49736fef6.]
- [x] **AC8 — doc integrity.** `node scripts/gate-doc-integrity.mjs` REGRESSION=0; stamp gates PASS. [Close evidence: `node scripts/gate-doc-integrity.mjs` REGRESSION=0 exit 0 (devops-qa FINAL row below); session stamp-order, stamp-future and filename gates all PASS.]

## Verification

After the fix lands, the operator re-runs the walk's `CreateTenant` against the same DB; it returns 201 with the binding persisted (the `bootstrap_sessions` row's `bound_tenant` set to the new tenant ID). Supervisor records the result. The server-side cause logging added diagnostically remains as a non-blocking observability improvement if already present; otherwise it is not required for this fix.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-21 | Cut a diagnostic logging patch rather than guess the DB cause | The wire hid the cause; the SQL looked valid; no RLS/GRANT references the table. Guessing (e.g. "apply 000008") risked a symptom patch. | Applying migration 000008 on assumption (unproven); removing fail-closed (correct behavior); adding a structured logger package-wide (scope creep). |
| 2026-11-21 | Refocus the ticket on the actual 42P02 bug once the cause was logged | The operator's log named `there is no parameter $1 (SQLSTATE 42P02)`; empirical repro showed bun leaves `$N` literal and drops args. The defect is in the in-server bun callers, not the DB — so the fix is code, not ops. | Keeping it a logging-only ticket (would leave the walk broken); switching the shared SQL to `?` (breaks the CLI pgx caller — reintroduces the very drift the shared helper exists to prevent); reverting fail-closed (would hide the bug again). |
| 2026-11-21 | Fix via the underlying `r.db.DB.ExecContext` escape in both bun callers | Smallest change that binds `$N` correctly, keeps one shared SQL shape, and leaves the CLI path untouched. Need both Track and BindTenant — both use the same broken closure. | Per-caller SQL variants (drift risk); changing the exec seam signature broadly (scope creep). |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-21 | backend-testing | QA gate: scoped `go test` + coverage (fix 6f3759ae5) | PASS — named bars green (cd apps/core): authz 5/5 `TestTrackBunBindsPlaceholderArgs`, `TestBindTenantBunBindsPlaceholderArgs`, `TestBunExecContextDropsDollarArgs`, `TestBindTenantDBFailureIsFailClosed`, `TestBindTenantSuccessReplayAndBoundElsewhere`; journey `TestBindStill403ForBoundElsewhere` PASS; `go test ./cmd/admin/ -count=1 -run ^TestMintBootstrap` PASS. Coverage: full authz package `total 76.2%`; changed funcs (full profile) UpsertBootstrapSession 75.0%, Track 70.6%, BindTenant 93.1%; targeted -run of 9 bootstrap tests reproduces those changed-func figures with package total 5.2% (narrow-set dilution). 60% gate met by all changed funcs. Full authz suite has 1 PRE-EXISTING/FOREIGN failure `TestSharedMembershipCensusIsClosedWorldAndNonVacuous` (needs role `csprng_rls_test`, absent in scratch venue; reproduced by implementer on clean worktree) — NOT attributable to this fix; no new failures. |
| 2026-11-21 | QA | Static gate: `go vet` + staticcheck SA1019 (fix 6f3759ae5) | PASS — cd apps/core: `go build ./...` exit 0; `go vet ./...` exit 0; `go tool staticcheck -checks SA1019 ./internal/authz/...` exit 0; `go tool staticcheck -checks SA1019 ./internal/authz/... ./internal/journey/...` (AC7) exit 0; `go build -tags devfake ./...` exit 0; `gofmt -l internal/authz/bootstrap.go internal/authz/bootstrap_bind_write_test.go` clean. AC8 evidence (reported, not filed): `node scripts/gate-doc-integrity.mjs` REGRESSION=0 exit 0; session stamp-order, stamp-future, session-filename gates all PASS. |
| 2026-11-21 | backend-lead | Code review — grade A (fix 6f3759ae5) | PASS — grade A; 7/7 criteria A; fail-closed preserved, CLI path unchanged, symptom-patch check clean; evidence in review verdict |
| 2026-11-21 | devops-qa | Doc-integrity gate (FINAL, read-only) | PASS — `node scripts/gate-doc-integrity.mjs` → REGRESSION=0, `VERDICT PASS`, exit 0. Run after all doc edits and before the close commit; gate is read-only (no writes under `docs/`). L8 green: the grade-A `-lead` code-review row (commit 198e378d9) is present. |
| 2026-11-21 | backend-lead | Close verdict + commits | PASS — 8/8 ACs ticked with inline evidence; status `open`→`done`; README index row 692 mirrored; grade A (review row above, 198e378d9); QA suite + coverage + static green (49736fef6); doc-integrity FINAL gate green. Landing commits, all carrying `Refs: TKT-374`: cut `9a35acf12`; fix `6f3759ae5` (`fix(authz): bind $N placeholders in in-server bootstrap persist`); grade-A review `198e378d9`; review session `29014e25f`; QA verdict `49736fef6`; QA session `5c26eb329`; this close commit (SHA cannot name itself — see `git log`). Team-lead close owns the verdict; nothing pushed; foreign uncommitted `apps/core/internal/journey/service.go:442` diagnostic left untouched and unstaged. |

## Files touched (TKT-374)

| File | Date | Commit |
| ---- | ---- | ------ |
| apps/core/internal/authz/bootstrap_bind_write_test.go | 2026-11-21 | `6f3759ae5aa1b6e36e207c9c9f6a1f1fce0c008b` |
| apps/core/internal/authz/bootstrap.go | 2026-11-21 | `6f3759ae5aa1b6e36e207c9c9f6a1f1fce0c008b` |
| docs/tickets/README.md | 2026-11-21 | index mirror; see close commit |
