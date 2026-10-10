# Ticket: TKT-253 — Wire TenantDBOpener into AuthGRPCServer composition root

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend
- **Status:** in-progress
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, pending)
- **Created:** 2026-10-10
- **Linked sessions:** `docs/sessions/2026-10-10.md`
- **Parent:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) — closes the production-enablement Risk recorded in TKT-125n and TKT-125k.

## Goal

Wire `TenantDBOpener` into the `AuthGRPCServer` composition root (`apps/core/internal/server/server.go:808`) so the production fetch/store legs can open the tenant-schema handle. Today production fails closed `UNAVAILABLE` ("no tenant opener wired") while venue tests pass because they inject the opener directly.

## Background / context

- The fetch leg (`FetchWrappedKeys`, `auth_grpc.go:354`) and the store leg (`StoreWrappedKeys`, `auth_grpc.go:~484`) resolve the tenant channel, then open the tenant-schema handle via `TenantDBOpener` (`auth_grpc.go:608` store, `:746` fetch). Without the opener, both fail closed `UNAVAILABLE`.
- Venue tests pass because they inject the opener directly (the `auth_grpc_store_test.go` / `auth_grpc_fetch_test.go` pattern: `srv.TenantDBOpener = ...`).
- Production `RunWithDeps` constructs `AuthGRPCServer` WITHOUT the opener: `authv1.RegisterAuthServiceServer(grpcServer, &AuthGRPCServer{Svc: authSvc, Tenants: tenantDir, DefaultAppSlug: enrollmentDefaultSlug()})` (`server.go:808`).
- The semantic-retrieval server wires it correctly two hundred lines below (`server.go:867-871`):
  ```go
  searchv1.RegisterSemanticRetrievalServer(grpcServer, &SemanticRetrievalGRPCServer{
      TenantDBOpener: func(tenantID string) (*bun.DB, error) {
          return models.NewTenantDB(cfg.DatabaseURL, tenantID)
      },
  })
  ```
- Live test 2026-10-10 confirmed: `auth grpc fetch: no tenant opener wired` → `UNAVAILABLE` → 503. This is the last production blocker for the C-side fetch/store flow (the token double-encoding was the previous blocker; it is now resolved — the login exchange minted and the JWT validates).

## Scope

- `apps/core/internal/server/server.go:808` — add `TenantDBOpener` to the `AuthGRPCServer` literal, mirroring the semantic-retrieval wiring at `:867-871`.
- A test asserting the production composition root wires the opener (or that fetch/store work end-to-end with the wired opener).

## Plan

1. At `server.go:808`, add `TenantDBOpener: func(tenantID string) (*bun.DB, error) { return models.NewTenantDB(cfg.DatabaseURL, tenantID) }` to the `AuthGRPCServer` literal. Verify `cfg` and `models` are in scope in `RunWithDeps`.
2. Add a test that the production composition wires the opener — e.g. assert the `AuthGRPCServer` built by `RunWithDeps` has a non-nil `TenantDBOpener`, or an end-to-end fetch/store test against the venue with the production wiring.
3. QA gates (user-authorized): `go vet ./...` exit 0; `go test ./internal/server/ -count=1` exit 0; `node scripts/gate-doc-integrity.mjs --quiet` exit 0 before the evidence commit.
4. Record evidence in `## Audit`; tick ACs; commit (`Refs: TKT-253`); leave Status open for the lead close (the index mirror is the Supervisor's/PM's).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-10 | Cut TKT-253 for the composition fix | The Risk is recorded in TKT-125n ("TenantDBOpener is not yet wired in RunWithDeps... the handler fails closed UNAVAILABLE until the server composition root sets it") and TKT-125k; the live test confirms production fails closed. This is the last production blocker for the C-side fetch/store flow. | Leave it unwired (rejected: production fetch/store stay broken; only venue tests pass). Wire it in the handler instead (rejected: the composition root is the correct seam; the handler should not construct its own DB handles). |
| 2026-10-11 | Extract the AuthGRPCServer literal into `newAuthGRPCServer(cfg, authSvc, tenantDir)` (server.go:497) and have RunWithDeps register its return value; the composition test calls the same constructor | A test that hand-copies the opener closure cannot fail when the root drops it — it asserts its own literal, not the root's. Calling one constructor from both the root and the test makes the wiring a single source of truth, so any future edit (renaming the DSN field, swapping the opener, dropping the field) breaks the build or the test instead of drifting silently. The nil-cfg guard also keeps the helper callable from a channel-less caller without a config. | Keep the inline literal in RunWithDeps and have the test re-declare it (rejected: this is the defect — the previous test copy passed while production was unwired). Assert non-nil-ness via reflection over the grpcServer registry (rejected: grpc.ServiceDesc gives no access to the unexported handler fields, and it is more machinery for less signal). End-to-end fetch/store against the venue (rejected: needs a live tenant, a wrapped key, and a valid JWT — the venue path already exists in auth_grpc_fetch_test.go, so the composition test's job is the wiring itself, which NewTenantDB's pure validation paths prove with zero I/O). |

## Acceptance criteria

- [ ] **AC1** — `server.go:808` `AuthGRPCServer` literal includes `TenantDBOpener` using `models.NewTenantDB(cfg.DatabaseURL, tenantID)`. Pass bar: `grep -n "TenantDBOpener" apps/core/internal/server/server.go` → 2 hits (the auth server + the semantic-retrieval server).
- [ ] **AC2** — a test asserts the production composition wires the opener. Pass bar: `go test ./internal/server/ -run 'TestAuthGRPCServerComposition' -count=1` (or the chosen test name) exit 0; the test asserts the `AuthGRPCServer` built by `RunWithDeps` has a non-nil `TenantDBOpener`.
- [ ] **AC3** — the fetch/store legs work with the wired opener. Pass bar: the existing venue tests stay green (`go test ./internal/server/ -count=1` exit 0), confirming the wiring change does not regress the injected-opener tests.
- [ ] **AC4** — `go vet ./...` exit 0; `node scripts/gate-doc-integrity.mjs --quiet` exit 0 (read-only final gate).

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

<Commands run and their evidence.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <backend-dev> | Implementer pass | <evidence> |
| <YYYY-MM-DD> | <testing> | Testing gate | <exit 0 + coverage> |
| <YYYY-MM-DD> | <qa> | Static gate: `go vet ./...` | <exit 0> |
| 2026-10-11 | backend-testing | Testing gate (commit 48fac99): `go test ./internal/server/ -count=1 -coverprofile=…/tkt253-coverage.out`; vacuous bar `go test ./internal/server/ -run '^TestAuthGRPCServerComposition$' -count=1 -v \| grep -c '^=== RUN'`; `go tool cover -func=…/tkt253-coverage.out`; `go test ./... -count=1` | exit 0 (11.9s). internal/server coverage **77.2%** of statements (60% internal/ minimum — clears by 17.2pp); `newAuthGRPCServer` 100.0%, `RunWithDeps` 82.0%. Vacuous bar: matched-test count **1**, not 0 — `TestAuthGRPCServerComposition` PASS (calls `newAuthGRPCServer`, asserts `TenantDBOpener` non-nil + routes through `models.NewTenantDB` via `invalid tenant id` / `parse dsn` legs). Module-wide `go test ./... -count=1` exit 1, all failures in **pre-existing venue drift this ticket never touched**: `internal/db`, `internal/s5campaign`, `internal/s5split` (RLS suites — unset `CSPRNG_RLS_TEST_DATABASE_URL`; with the 15432 venue set they fail on `permission denied to create extension "vector"`, i.e. the role is NOSUPERUSER per house rules), and `internal/graph` (`TestProbeLive`, foreign untracked `zz_probe_test.go` / `zz_bunparam_test.go` — not owned by this lane). 24 ok packages, 11 no-test-files. Refs: TKT-253 |
| 2026-10-11 | devops-qa | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs` against HEAD b426419a | exit 0. TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=241 PLACEHOLDER=1 UNDATED=0 — VERDICT: PASS, no REGRESSION-class finding. Per-check REGRESSION column is 0 across S1-S3 and D1-D3, L1-L7 (322 tickets scanned); no finding in either the REGRESSION or the HISTORICAL-DISCLOSED list names TKT-253, so this gate raises no defect attributable to this ticket. Gate is read-only and never writes under docs/; this row is the lane's only doc edit. Refs: TKT-253 |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits | <ACs x/y, Status → done> |
| 2026-10-11 | Fix the QA finding (audit row 2026-10-11): newAuthGRPCServer wires `models.NewSchemaScopedDB(dsn, schema)` instead of `models.NewTenantDB(dsn, tenantID)`; the closure parameter is renamed to `schema` and the composition test asserts the `tenant_<slug>` shape | DEFECT: `NewTenantDB` double-encodes — all three auth call sites (`auth_grpc.go:415` fetch, `:633` store, `:754` identity) pass the tenant directory row's `res.SchemaName` (`tenant_<slug>`), which `NewTenantDB` re-derives through `SchemaName→ValidateTenantID`, whose charset rejects the underscore — so production still failed closed UNAVAILABLE ("tenant handle failed"), proven by the QA probe. FIX: open by schema name. REASONING: `AuthGRPCServer.TenantDBOpener`'s own doc (`auth_grpc.go:67-75`) defines the parameter as a schema name ("opens a tenant-schema-scoped *bun.DB for the given schema name (models.NewSchemaScopedDB shape)"), and `NewSchemaScopedDB` (`internal/models/tenant.go:458`) exists precisely for "the one caller that already holds a resolved schema name instead of a tenant id". The semantic-retrieval parallel (`server.go:~870`) passes `req.GetTenantId()`, an already-validated tenant id, so it is NOT the same contract and keeps `NewTenantDB`. ALTERNATIVES REJECTED: (a) normalize inside the closure by stripping/validating a `tenant_` prefix — two encodings of one mapping is exactly the drift house rules bar; (b) change the `auth_grpc.go` call sites to pass tenant ids — `auth_grpc.go` carries another lane's uncommitted hunk, and the directory row's `SchemaName` is the field the fetch test (`auth_grpc_fetch_test.go:288-291`) already asserts the opener receives. The composition test now proves the exact handler-passed shape: leg 1 (`tenant_acme` + malformed DSN → `parse dsn`) and leg 2 (`tenant_acme` + valid DSN → success) both fail with `invalid tenant id "tenant_acme"` against the old wiring (RED verified) and pass against the fix (GREEN verified); leg 3 pins `NewSchemaScopedDB`'s empty-schema guard. | `go vet ./...` exit 0, silent; `gofmt -l server.go auth_grpc_composition_test.go` clean; no hardcoded secrets / shell-out / eval / pickle / string-formatted SQL on the added lines. **FINDING (blocks AC1/AC3):** `server.go:511-513` wires `models.NewTenantDB(dsn, tenantID)`, but all three auth opener call sites pass `res.SchemaName` — the directory row's `tenant_<slug>` (`auth_grpc.go:415`, `:633`, `:754`) — which `ValidateTenantID` rejects on the `_`, so production still fails closed UNAVAILABLE, only with a new message ("tenant handle failed" instead of "no tenant opener wired"). Verified empirically: `newAuthGRPCServer(...).TenantDBOpener("tenant_acme")` → `invalid tenant id "tenant_acme"`. The semantic-retrieval wiring is NOT the same contract — it passes `req.GetTenantId()`, an already-validated tenant id (`semantic_retrieval_grpc.go:66-70`). Correct closure is `models.NewSchemaScopedDB(dsn, schema)`; `auth_grpc_fetch_test.go:288-291` already asserts the row's schema is what the opener receives, and the composition test passes only because it calls the closure with tenant-ID-shaped literals and never with what the handler passes. |
| 2026-10-11 | backend-testing | Testing gate RE-RUN against 3cf158e2 (supersedes the 2026-10-11 row above, which ran against the defective 48fac992): `go test ./internal/server/ -count=1 -coverprofile=<scratch>/tkt253-rerun-coverage.out`; `go tool cover -func=<same>`; vacuous bar `go test ./internal/server/ -run '^TestAuthGRPCServerComposition$' -count=1 -v \| grep -c '^=== RUN'`; `go test ./... -count=1` (cwd apps/core) | exit 0 (11.7s). internal/server coverage **77.2%** of statements (60% internal/ minimum — clears by 17.2pp); `newAuthGRPCServer` 100.0%, `RunWithDeps` 82.0%. Vacuous bar: matched-test count **1** — `TestAuthGRPCServerComposition` PASS on the schema-name wiring (legs: `parse dsn` / success+closed / `schema name is empty`). Module-wide `go test ./...` exit 1, **all failures pre-existing venue drift this ticket never touched**: `internal/booking`, `internal/db`, `internal/s5campaign`, `internal/s5split` (RLS/booking suites — `permission denied to create extension "vector"` against the 15432 venue's NOSUPERUSER role per house rules) and `internal/graph` (`TestProbeLive`, foreign untracked `zz_probe_test.go` / `zz_bunparam_test.go` — not owned by this lane). Counts: 23 ok packages, 11 no-test-files, 5 failing packages — vs the prior row's 24 ok/11/4: `internal/booking` is newly red on the same venue-posture cause (`EnsureTenantSchema` → `create extension "vector"` denied), environmental drift, not attributable to 3cf158e2 which touches only `internal/server` + this ticket. Refs: TKT-253 |
| 2026-10-11 | qa | Static gate RE-RUN against 3cf158e2: `go vet ./...`; `gofmt -l apps/core/internal/server/server.go apps/core/internal/server/auth_grpc_composition_test.go`; secrets / shell-out / eval / exec / pickle / string-formatted SQL / unsafe scan over the added (`^+`) lines of BOTH 48fac992 (167 lines) and 3cf158e2 (63 lines) (cwd apps/core) | `go vet ./...` exit 0, silent. `gofmt -l` on both named files: clean, no output, exit 0. Scan: **0 matches** on the code lines of both commits (48fac992: 167 added lines, 0 matches; 3cf158e2: 63 added lines, 0 matches in `server.go` / `auth_grpc_composition_test.go` — its only `pickle` hit is the word inside the ticket Audit prose quoted above, i.e. documentation, not code). Refs: TKT-253 |

## Risks / open questions

- `cfg.DatabaseURL` must be in scope in `RunWithDeps` — verify; if the composition root uses a different config field, use the one the semantic-retrieval server uses (`:869`).
- This is production-enablement only; the C-side token double-encoding fix (the previous blocker) is already resolved.
