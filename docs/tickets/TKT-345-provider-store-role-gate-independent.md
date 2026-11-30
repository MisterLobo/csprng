<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: TKT-345 — Provider long-term keypair store refuses `c.independent` callers (wizard POST /provider-wrapped-keys → 502)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, crypto, bugfix
- **Status:** done
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** backend-dev (author/cutter); backend-dev (implementer); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`

## Goal

`POST /api/v1/auth/provider-wrapped-keys` returns `200` with the four lengths for a provider-side caller holding `c.independent` (`RoleIndependent`) — the grant the provider-join wizard population actually carries — instead of the current `502 upstream_error`, while a consumer-only caller is still refused with `PermissionDenied` and never writes.

## Background / context

- **Symptom (commissioning brief):** after TKT-343 wired `provisionProviderKeys` into the wizard, `POST /api/v1/auth/provider-wrapped-keys` returned `502` for wizard-enrolled providers. TKT-343's own diff is minimal and correct (opt-in provider leg in `apps/web/src/lib/auth/post-join-ceremony.ts`, `provisionProviderKeys: true` at the wizard call-site); the defect is upstream of it, in the Core store path that TKT-343 newly exercises.
- **Hop trace (web → gateway → Core):** the web helper sends a bearer (`getCachedToken()`, cached at `provider-join-wizard-component.tsx:460` before the fire-and-forget call at `:482`); the gateway route (`apps/gateway/src/auth/auth.controller.ts`, `@Post('provider-wrapped-keys')`) is registered and its spec is green (`apps/gateway/src/auth/auth.controller.spec.ts:1104-1178`); the gateway backend is wired (`CORE_AUTH_BACKEND` → `CoreAuthGrpcBackend.storeProviderWrappedKeys`, `apps/gateway/src/auth/backends.ts:879`); Core's handler is registered (`apps/core/internal/server/server.go:1322`). No hop is missing a route, a nil dependency, or an unimplemented handler.
- **The failing hop is the Core authz seam.** `authz.ResolveProviderRowForStore` (`apps/core/internal/authz/provider_keypair.go:71`) required the literal `RoleProvider` (`c.provider`). The handler converts the forwarded `roles[]` claim through `authz.ParseRole` (`apps/core/internal/server/auth_grpc.go:1043-1048`), so a `c.independent` caller yields `roles = [RoleIndependent]` → `ErrProviderRoleRequired` → `codes.PermissionDenied` → gateway `translate()` default branch → **HTTP 502 `upstream_error`** (`apps/gateway/src/auth/auth.service.ts:163-168`). The gateway maps `UNAVAILABLE`/`DEADLINE_EXCEEDED` to 503 `upstream_unavailable`; every other Core code, including `PermissionDenied`, is 502 `upstream_error` — the brief's "502 (upstream_unavailable)" is the 502's meaning, not the literal envelope code.
- **The wizard population holds `c.independent`, not `c.provider`.** `ExchangeAssertion` re-mints a provider-side token for a derived channel whose first mint is consumer-only (`apps/core/internal/server/auth_grpc.go:223-243`, citing `tenant_ggwp.memberships: c.independent`). Measured on the dev venue (2026-11-10): every `tenant_ggwp.providers.user_id` matches a `tenant_ggwp.memberships` row whose role is `c.independent`, and every one of those provider rows still carries the `'[]'` seed default (2 bytes) in `pubkey`/`wrapped_privkey` — i.e. never provisioned.
- **The literal gate is the outlier, not the rule.** `Role.IsProviderSide()` is defined as `c.provider` OR `c.independent` (`apps/core/internal/authz/matrix.go:71-78`); the fetch surface uses it for the provider leg (`apps/core/internal/server/auth_grpc.go:534-540`); the enrollment party-row writer creates a provider row for both roles (`apps/core/internal/authz/tenant_identity_bun.go:1147`); the booking role mapper folds both into one provider role (`apps/core/internal/bookingconfig/config.go:42-43`). Only the store seam read the literal.
- **Why the fetch surface did not catch it:** `FetchWrappedKeys` selects the leg from the same claim but never gates on the role for the provider leg's *write*; the store is the first surface that requires a provider role, and it was cut against a population assumed to hold `c.provider`.

## Scope

- In scope:
  - `apps/core/internal/authz/provider_keypair.go` — `ResolveProviderRowForStore`: the role gate accepts a provider-SIDE grant (`Role.IsProviderSide()`) instead of the literal `RoleProvider`; the doc-comment semantics line updated to match. One production line changed.
  - Covering tests: `apps/core/internal/authz/provider_keypair_test.go` (seam-level role table) and `apps/core/internal/server/auth_grpc_provider_store_test.go` (handler-level `c.independent` write + consumer-only refusal).
- Out of scope / non-goals:
  - TKT-343's web helper and wizard call-site — landed and correct; not reopened.
  - The gateway route, backend, and `translate()` mapping — unchanged; the 502 shape they produce for a non-`UNAVAILABLE` Core code is the intended fail-closed envelope and is already pinned by `apps/gateway/src/auth/auth.controller.spec.ts:1023-1045`.
  - TKT-125 family (row-ownership linkage, `providers.user_id`) — untouched; this ticket changes no schema, no migration, no model.
  - Onboarding (`apps/web/src/app/onboarding/`) and the tenant-journey surfaces — untouched.
  - Backfilling already-enrolled providers whose key columns still hold the seed default — a data-repair decision, not a code fix; recorded in Risks.

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| `ResolveProviderRowForStore` (`apps/core/internal/authz/provider_keypair.go:71`) | The role predicate only (provider-side vs literal); the row-shape and linkage semantics are unchanged | TKT-051o/051r own the seam's contract (subject-only resolution, nil lookup = linkage-absent, generic miss on 0/>1 rows); this ticket narrows nothing else |
| `StoreProviderWrappedKeys` handler (`apps/core/internal/server/auth_grpc.go:1008`) | Consumes the seam unchanged; its role conversion (`ParseRole`, tolerate-unknown) is untouched | TKT-051r owns the handler's fail-closed codes, idempotency guard, and writer seam |
| Gateway `translate()` (`apps/gateway/src/auth/auth.service.ts:112`) | Reads as-is; no change | TKT-051o owns the auth envelope mapping |

## Reproduction

**Steps to reproduce**

1. Enroll a provider through the join wizard (`/provider/join?token=…`) so the login mint yields the derived-channel `c.independent` grant (the shape `ExchangeAssertion` produces at `apps/core/internal/server/auth_grpc.go:223-243`).
2. With that session, `POST /api/v1/auth/provider-wrapped-keys` with the four blobs (`pubkey` 32 B, `wrapped_privkey` 48 B, `wrapped_privkey_nonce` 12 B, `kek_salt` 32 B) and the Core JWT as bearer.

**Expected:** `200` with `{pubkey_len: 32, wrapped_privkey_len: 48, wrapped_privkey_nonce_len: 12, kek_salt_len: 32}` and the four blobs written to the caller's own `providers` row.

**Actual (pre-fix, at `bffe0f15f`):** `502` with `{code: "upstream_error", message: "Auth backend error"}`. Core answers `PermissionDenied` because the caller's `roles[]` is `["c.independent"]` and the seam required the literal `c.provider`.

**Reproduces on:** commit `bffe0f15f` (TKT-343) and at `HEAD`; Core seam reproduced by `cd apps/core && go test ./internal/authz/ -run TestResolveProviderRowForStore -count=1` — pre-fix output:

```
--- FAIL: TestResolveProviderRowForStoreRoles/IndependentRoleResolves
    provider_keypair_test.go:132: ResolveProviderRowForStore() unexpected error = provider role required
--- FAIL: TestResolveProviderRowForStoreRoles/ConsumerAndIndependentResolves
    provider_keypair_test.go:132: ResolveProviderRowForStore() unexpected error = provider role required
--- FAIL: TestResolveProviderRowForStoreRoles/NilLookupIsLinkageAbsent
    provider_keypair_test.go:124: ResolveProviderRowForStore() error = provider role required, want provider row ownership linkage not deployed
--- FAIL: TestResolveProviderRowForStoreRowShape
    provider_keypair_test.go:149: zero ids: error = provider role required, want not found
```

**The fix** — `apps/core/internal/authz/provider_keypair.go:74`, one production line:

```go
-		if r == RoleProvider {
+		if r.IsProviderSide() {
```

plus the semantics doc line at `apps/core/internal/authz/provider_keypair.go:59` (`no provider-side role in roles → ErrProviderRoleRequired`). Post-fix: the same command is `ok github.com/csprng/core/internal/authz`.

## Implementation details

- **Role predicate:** `ResolveProviderRowForStore` accepts a role when `r.IsProviderSide()` is true — i.e. `RoleProvider` (`c.provider`) or `RoleIndependent` (`c.independent`). This is the same predicate the fetch surface (`auth_grpc.go:536`) and the enrollment party-row writer (`tenant_identity_bun.go:1147`) already use; the store seam now matches them. Unknown role strings are still skipped by the handler's `ParseRole` loop and still never grant provider side.
- **Unchanged semantics (pinned, not re-decided):** the row is resolved from `claims.Subject` only (no request field selects a row); a nil lookup is still `ErrProviderLinkageAbsent`; zero ids and more than one id are still the same generic `ErrProviderRowNotFound`; the executing write and the idempotency guard are untouched.
- **Boundary:** the gateway's `translate()` default branch (502 `upstream_error`) is the pre-existing envelope for a non-`UNAVAILABLE` Core code and is NOT changed here — the fix removes the reason Core answers `PermissionDenied` for this population, it does not teach the gateway a new mapping.
- **No schema, migration, model, proto, or wire-format change.** The `roles[]` claim shape and the four blob lengths are unchanged.

## Plan

1. Cut TKT-345 from `docs/tickets/TEMPLATE.md`; mirror the index row.
2. Add the covering tests (authz seam role table; handler `c.independent` write + consumer-only refusal) and confirm the RED state at `bffe0f15f` (done — see Reproduction).
3. Apply the one-line role-predicate fix and confirm GREEN.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage, run static analysis (`go vet`), and have the team lead perform the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
|---|---|---|---|
| 2026-11-10 | Cut TKT-345 as a standalone bugfix, not a TKT-343 amendment | TKT-343's diff is minimal and correct; the defect is in the Core store seam TKT-343 newly exercises. Reopening TKT-343 would attribute another lane's file to the wrong ticket and break its landed close bar. | Amend TKT-343 (rejected — the defect is not in its paths); reopen TKT-051o/051r (rejected — those are `done` and own the seam contract, not this role population; a fresh bugfix records the new evidence). |
| 2026-11-10 | Accept a provider-SIDE grant (`IsProviderSide()`), not the literal `RoleProvider` | The wizard population holds `c.independent` (DB + `auth_grpc.go:223-243`); the fetch surface, the enrollment party-row writer, and the booking role mapper already treat the two as one provider side. The literal gate is the single outlier and the sole cause of the 502. | Keep the literal and enroll the wizard as `c.provider` (rejected — the wizard grant is produced by the ADR-040 auto-release derivation and the TKT-335/TKT-331i mint path; changing the enrollment role is a journey change outside this ticket's path and would move the defect rather than fix it); teach the gateway a 403 mapping (rejected — the caller IS authorized, so a 403 would be a symptom patch that leaves the cause in place). |
| 2026-11-10 | Supersede TKT-051o's "literal RoleProvider" decision row | That row's premise — the wizard population holds `c.provider` — is false in the tree (measured: `tenant_ggwp.memberships` shows `c.independent` for every `providers.user_id`). The row's own escape hatch named broadening as the follow-up call; this is that call, with the population evidence. | Leave the row and add a contradicting one (rejected — append-only means the false premise must be named as superseded, not silently outvoted). |

## Acceptance criteria

- [x] AC1 — `cd apps/core && go test ./internal/authz/ -run 'TestResolveProviderRowForStore' -count=1` → exit 0; `IndependentRoleResolves`, `ConsumerAndIndependentResolves`, `ConsumerOnlyRefused`, `OrgAdminOnlyRefused`, `UnknownRoleOnlyRefused`, `NilLookupIsLinkageAbsent` all PASS.
- [x] AC2 — `cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeysProviderSideRoles' -count=1 -v` → exit 0; `IndependentRoleWrites` PASS (one write, four lengths) and `ConsumerOnlyRefused` PASS (`PermissionDenied`, zero writes).
- [x] AC3 — `cd apps/core && go vet ./internal/authz/ ./internal/server/` → exit 0, no findings.
- [x] AC4 — `node scripts/gate-doc-integrity.mjs` → exit 0, `REGRESSION=0`.
- [x] AC5 — `cd apps/gateway && npx jest src/auth/auth.controller.spec.ts -t 'provider-wrapped-keys store leg'` → exit 0 (the gateway hop is unchanged and still green: route registered, blobs forwarded, 503-with-no-backend pinned).

## Verification

```
# RED at bffe0f15f (pre-fix), the defect reproduced at the seam:
cd apps/core && go test ./internal/authz/ -run 'TestResolveProviderRowForStore' -count=1
  → exit 1 — IndependentRoleResolves / ConsumerAndIndependentResolves /
    NilLookupIsLinkageAbsent / TestResolveProviderRowForStoreRowShape FAIL
    with "provider role required"

# GREEN after the fix (AC1):
cd apps/core && go test ./internal/authz/ -run 'TestResolveProviderRowForStore' -count=1
  → ok  github.com/csprng/core/internal/authz  0.017s   (exit 0)

# Handler hop (AC2):
cd apps/core && go test ./internal/server/ -run 'TestStoreProviderWrappedKeys' -count=1 -v
  → PASS: TestStoreProviderWrappedKeysProviderSideRoles/IndependentRoleWrites
  → PASS: TestStoreProviderWrappedKeysProviderSideRoles/ConsumerOnlyRefused
  → ok  github.com/csprng/core/internal/server  0.343s   (exit 0)

# Scoped suite with coverage:
cd apps/core && go test ./internal/authz/ -count=1 -skip 'LiveVenue|Census' -coverprofile=coverage.out
  → ok  github.com/csprng/core/internal/authz  15.292s  coverage: 75.8% of statements
  → go tool cover -func=coverage.out | grep ResolveProviderRowForStore
    → provider_keypair.go:71: ResolveProviderRowForStore  100.0%
cd apps/core && go test ./internal/server/ -count=1 -skip 'LiveVenue' \
    -run 'TestStoreProviderWrappedKeys|TestFetchWrappedKeys|TestStoreWrappedKeys' -coverprofile=coverage.out
  → ok  github.com/csprng/core/internal/server  1.114s  coverage: 5.3% of statements (filtered run)

# Static (AC3):
cd apps/core && go vet ./internal/authz/ ./internal/server/
  → exit 0, no findings
cd apps/core && gofmt -l internal/authz/provider_keypair.go internal/authz/provider_keypair_test.go \
    internal/server/auth_grpc_provider_store_test.go
  → (no output)

# Gateway hop unchanged and green (AC5):
cd apps/gateway && npx jest src/auth/auth.controller.spec.ts -t 'provider-wrapped-keys store leg'
  → Tests: 77 skipped, 3 passed, 80 total   (exit 0)

# Doc integrity (AC4):
node scripts/gate-doc-integrity.mjs
  → TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=290  PLACEHOLDER=1  UNDATED=0
  → VERDICT: PASS   (exit 0)

# Pre-existing, NOT this ticket's regression (proved at HEAD in a throwaway worktree):
#   TestSharedMembershipCensusIsClosedWorldAndNonVacuous fails identically with and
#   without this change — `role "csprng_rls_test" does not exist` (the RLS venue is not
#   provisioned outside `nx run core:test`). This test never calls the changed seam.
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | backend-dev | Repro (RED) at `bffe0f15f`: `go test ./internal/authz/ -run TestResolveProviderRowForStore -count=1` | exit 1 — `IndependentRoleResolves` / `ConsumerAndIndependentResolves` / `NilLookupIsLinkageAbsent` / `TestResolveProviderRowForStoreRowShape` FAIL with `provider role required` |
| 2026-11-10 | backend-dev | Fix applied: `apps/core/internal/authz/provider_keypair.go:74` | `if r == RoleProvider` → `if r.IsProviderSide()`; doc line :59 updated |
| 2026-11-10 | backend-dev | Landing commit: `4dcbc0c9925a93a9d251929202ade4661d28183a` — `fix(core): accept provider-side roles in the provider keypair store` | 5 files changed, 368 insertions(+), 3 deletions(-); atomic-commit gate PASS (`roots=apps/core\|docs/tickets`); doc-integrity REGRESSION=0; required-sections PASS |
| 2026-11-10 | backend-testing | QA gate: `go test ./internal/authz/ -count=1 -skip 'LiveVenue|Census' -coverprofile=coverage.out`; `go test ./internal/server/ -count=1 -skip 'LiveVenue' -run 'TestStoreProviderWrappedKeys\|TestFetchWrappedKeys\|TestStoreWrappedKeys' -coverprofile=coverage.out` | exit 0 — authz `ok 15.292s coverage: 75.8%` (`ResolveProviderRowForStore` 100.0%); server `ok 1.114s coverage: 5.3%` (filtered run); the only failures in either full package are the live-venue tests, proved pre-existing at HEAD |
| 2026-11-10 | backend-qa | Static gate: `go vet ./internal/authz/ ./internal/server/`; `gofmt -l` on the three touched Go files | exit 0 — no vet findings; gofmt clean |
| 2026-11-10 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | exit 0 — `REGRESSION=0  HISTORICAL-DISCLOSED=290  PLACEHOLDER=1  UNDATED=0`; VERDICT: PASS |
| 2026-11-10 | backend-lead | **Code review (QA stage) — grade A** (seven criteria, A floor; authz/key-handling risk class → full review regardless of the one-line size) | Preconditions verified: `git status --short` over the ticket's paths empty; `4dcbc0c99` and `00e930826` both carry `Refs: TKT-345`; toolchain re-run clean on the touched paths. **A — Quality:** one production line `apps/core/internal/authz/provider_keypair.go:74` (`r == RoleProvider` → `r.IsProviderSide()`) + its doc line `:59`; the predicate is the one the fetch surface (`auth_grpc.go:536`), the enrollment party-row writer (`tenant_identity_bun.go:1147`) and the booking mapper (`bookingconfig/config.go:42-43`) already use; `gofmt -l` clean, `go vet` exit 0. **B — Pragmatic:** numstat `2/2` on the production file; the 5-file commit is exactly the ticket's Scope; no drive-by edits, no speculative generality. **C — Secure:** fail-closed preserved — consumer-only / org-admin-only / unknown-role / no-roles still `ErrProviderRoleRequired`, nil lookup still `ErrProviderLinkageAbsent`, 0/>1 ids still the generic `ErrProviderRowNotFound`, row still resolved from `claims.Subject` only; the broadened predicate is the repo's own provider-side definition (`matrix.go:76-78`), not a new grant, and unknown role strings are still skipped by `ParseRole`. **D — Production-grade:** dev/test mode = injected `ProviderRowLookup`/`ProviderKeysWriter` fakes behind the seam (suite runs infra-free); prod mode = `BunProviderRowLookup` + `BunProviderKeysWriter` on the tenant handle; a nil handle fails closed to `Unimplemented` with no write. **E — Testability:** RED reproduced at `bffe0f15f` (seam: `IndependentRoleResolves` / `ConsumerAndIndependentResolves` / `NilLookupIsLinkageAbsent` / `RowShape` FAIL `provider role required`; handler: `IndependentRoleWrites` FAIL `PermissionDenied`) and GREEN at HEAD (seam `ok 0.007s`; handler `IndependentRoleWrites` + `ConsumerOnlyRefused` PASS with `updateCallCount` 1 vs 0); `ResolveProviderRowForStore` coverage 100.0%. **F — Goal & Scope:** Goal met (c.independent → 200 + four lengths; consumer-only → `PermissionDenied`, zero writes); 5 files, all in Scope; no stub; no contract drift. **G — Hygiene:** `go vet` exit 0; `gofmt` clean; the single `staticcheck SA1019` hit (`internal/server/provider_embeddings_writer.go:187`, `bun.In` deprecated) is an untouched file → recorded follow-up, not this ticket's. **Grade A, not A+:** a bar-clearing one-line fix with exemplary ticket hygiene, but no delivery beyond the bar. |
| 2026-11-10 | backend-lead | Follow-up (non-blocking): TKT-051o pointer row | TKT-345's Decision log records the supersession of TKT-051o's 2026-11-04 "literal `RoleProvider`" row (`TKT-051o-provider-lt-keypair-provisioning.md:109`) with reasoning + the population evidence, and that row's premise is false in the tree (verified: `ExchangeAssertion` re-mints `c.independent` at `auth_grpc.go:223-243`; the enrollment writer creates a provider row for both roles at `tenant_identity_bun.go:1147`). TKT-051o's own decision log carries no pointer row; the repo's cross-ticket supersession precedent is a pointer row appended by the superseding lane (TKT-049's 2026-10-19 row, appended by TKT-277's cut `373d07dbb`). Owner: TKT-051o's lane (backend-dev) — outside this ticket's Scope; recorded here so the owner can file it. |
| 2026-11-10 | backend-lead | **Close verdict — ACCEPT; Status qa → done** | 100% ACs ticked (AC1–AC5) with re-executed evidence; landing `4dcbc0c9925a93a9d251929202ade4661d28183a` (`fix(core): accept provider-side roles in the provider keypair store`) + evidence `00e930826c135bba2a5843af70377a92e439ded4`; code-review grade A (≥ the A floor) filed above; doc-integrity gate re-run exit 0 `REGRESSION=0`; README index row mirrored qa → done. Never pushed. |

## Files touched (TKT-345)

| File | Change | Commit |
|---|---|---|
| `apps/core/internal/authz/provider_keypair.go` | Role predicate `r == RoleProvider` → `r.IsProviderSide()` (:74); semantics doc line (:59) | `4dcbc0c9925a93a9d251929202ade4661d28183a` |
| `apps/core/internal/authz/provider_keypair_test.go` | `TestResolveProviderRowForStoreRoles` + `TestResolveProviderRowForStoreRowShape` | `4dcbc0c9925a93a9d251929202ade4661d28183a` |
| `apps/core/internal/server/auth_grpc_provider_store_test.go` | `TestStoreProviderWrappedKeysProviderSideRoles` (independent writes; consumer-only refused, no write) | `4dcbc0c9925a93a9d251929202ade4661d28183a` |
| `docs/tickets/TKT-345-provider-store-role-gate-independent.md` | This ticket | `4dcbc0c9925a93a9d251929202ade4661d28183a` |
| `docs/tickets/README.md` | Index row for TKT-345 | `4dcbc0c9925a93a9d251929202ade4661d28183a` |

## Risks / open questions

- **Backfill of already-enrolled providers.** Providers enrolled before this fix still hold the `'[]'` seed default in the four key columns. They are not repaired by this code change; a re-run of the wizard's post-accept provisioning (or a data-repair decision) is required. Owner: TKT-343's lane / product — not this ticket.
- **The 502 envelope is generic by design.** The gateway's `translate()` maps every non-`UNAVAILABLE` Core code to 502 `upstream_error` (no oracle). This ticket removes the reason Core answers `PermissionDenied` for the wizard population; it does not add a provider-store-specific status. A future ticket could give the store a typed 403/404 envelope, but that is a contract change outside this narrow fix.
- **Role-population drift.** If a later journey change moves the wizard grant to `c.provider`, this fix still holds (both roles are provider-side). If a new provider-side role is added to the matrix, `IsProviderSide()` is the single predicate to extend — the store seam follows it automatically.
