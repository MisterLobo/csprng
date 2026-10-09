# Ticket: TKT-125k — Server wrapped-key store (RPC + writer + gateway route)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, crypto, security
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-09
- **Linked sessions:** `docs/sessions/2026-10-09.md`
- **Parent:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md)

## Goal

`POST /api/v1/auth/wrapped-keys` with `kind: 'store'` persists the enrollment ceremony's five wrapped-key positions onto the caller's `tenant_{id}.users` row, authenticated by the registration bootstrap credential, with every byte treated as opaque — the server surface the login-side `FetchWrappedKeys` read path already expects to read from.

## Background / context

- Only the read surface exists today: `FetchWrappedKeys` (TKT-125f) in `proto/csprng/auth/v1/auth.proto`, handler at `apps/core/internal/server/auth_grpc.go:354`, gateway proxy at `apps/gateway/src/auth/auth.controller.ts:249` (`parseWrappedKeysBody` already multiplexes on `kind`).
- The enrollment writer `insertTenantUserSQL` (`apps/core/internal/authz/tenant_identity_bun.go:102-104`) writes only `(id, display_name, created_at, updated_at)` — none of the wrapped-key columns. The parent's Risks section (`TKT-125:322-323`) records "no writer populates `wrapped_crk` yet" — this ticket discharges that.
- All five target columns exist: `wrapped_crk` (000025), `wrapped_crk_nonce` (000031 — the parent's "deliberately not created" clause at `TKT-125:323` is SUPERSEDED: 000031 added it once ADR-026 was accepted and TKT-181 done), `wrapped_rootKEK` + `wrapped_rootKEK_nonce` + `rootKEK_wrap_salt` (000033). `FetchBundle` (`apps/core/internal/models/tenant_identity.go`) reads exactly these five.
- Auth: enrollment issues no JWT. The call presents the TKT-080 bootstrap credential (purpose `tenant-bootstrap`), validated on `ValidateBootstrapCredential` (`apps/core/internal/authz/bootstrap.go`), never `ValidateClaims`/`DeriveTenancy`. The tenant comes from the credential's tenant binding — never from the request.
- Server discipline (normative, from `handoff.ts:9-15`): every field is OPAQUE — BYTEA stored verbatim, no server path unwraps, derives from, or interprets the bytes (ADR-001 non-unwrap rule, ADR-026 §3).
- Enrollment finish returns `{ enrolled: true }` today (`auth.controller.ts:110-148`); this ticket extends it with `tenantId` + `sub` + the bootstrap credential.

## Scope

- In scope:
  - `StoreWrappedKeys` message + `rpc` in `proto/csprng/auth/v1/auth.proto`
  - Core handler: bootstrap-credential validation (denylist before crypto, then `ValidateBootstrapCredential`, issuer allowlist where applicable), tenant resolution from the credential's binding, opaque UPDATE of the five positions
  - Denial shapes: unauthenticated/forged/non-bootstrap/JWT-only calls read identically (no oracle); malformed blob args are `INVALID_ARGUMENT` (transport shape, not a verdict); unusable tenant/DB is `UNAVAILABLE`, never a denial
  - Gateway: `kind: 'store'` branch in `parseWrappedKeysBody` + the `wrappedKeys` route forwarding the blobs verbatim, boundary validation (400), upstream-down → generic 503 `upstream_unavailable`
  - Enroll-finish response extension: `tenantId` + `sub` + bootstrap credential returned to the client (gateway + Signal-side wiring as required by the flow)
  - Go tests: happy path (five positions land on the users row), denial matrix, opaque discipline (no server-path token for any column name)
- Out of scope / non-goals:
  - A new token type — the TKT-080 bootstrap credential is the enrollment credential (parent decision log)
  - Provider-side positions and the wrapped-`KEK_identity` blob (no column target — `handoff.ts:20-22` placement `verify`)
  - Any migration — all five columns exist
  - Pinning `rootKEK` derivation (TKT-070 / ADR-017) — named handoff

## Prerequisites

The handler tests run against the dedicated scratch venue (never 5432):

- WHAT: `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` (Tilt resource `pgtest`, port-forward 15432; env var `CSPRNG_RLS_TEST_DATABASE_URL`)
- HOW: probe port 15432 first — a closed port means the pod is not scheduled, not that the venue is gone
- WHO: platform lane provisions it; this lane asserts, never creates its own venue/role/database
- STOP LINE: unreachable after probing → record the missing path in `## Audit` and stop; never improvise access, never touch the durable cluster

## Plan

1. Proto: add `StoreWrappedKeysRequest`/`Response` + `rpc StoreWrappedKeys` to `AuthService`, mirroring the read surface's message discipline (opaque `bytes` fields; the request carries no tenancy).
2. Core handler in `auth_grpc.go`: validate the bootstrap credential (denylist → `ValidateBootstrapCredential` → issuer allowlist), resolve the tenant from the credential's binding, open the tenant DB (`TenantDBOpener`, nil → UNAVAILABLE), UPDATE the five positions on the caller's `users` row. Generic denial for every credential failure; `INVALID_ARGUMENT` for malformed ids; UNAVAILABLE for infra.
3. Enrollment writer: an UPDATE alongside `insertTenantUserSQL` in `tenant_identity_bun.go` (or the handler's own scoped update), writing exactly the five read-path positions.
4. Gateway: extend `parseWrappedKeysBody` with the `kind: 'store'` branch + route forwarding (blobs verbatim, 400 on boundary failure, 503 `upstream_unavailable` on Core down), mirroring the TKT-125g proxy discipline.
5. Enroll-finish response: return `tenantId` + `sub` + the bootstrap credential alongside `{ enrolled: true }` (gateway + Signal-side wiring).
6. Tests: happy path against the venue (five positions non-empty on read-back via `FetchBundle`), denial matrix (no bearer / forged / Core JWT only / non-bootstrap purpose), opaque discipline (grep the handler + writer for column-name tokens = 0, same assertion shape as `auth_grpc_fetch_test.go:10-11`).
7. QA gate (owner: testing + QA agents): `go test ./... -coverprofile=coverage.out` + `go tool cover -func=coverage.out` + `go vet ./...`; record results in `## Audit`.
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-09 | Auth via TKT-080 bootstrap credential, `ValidateBootstrapCredential` path only | Enrollment issues no JWT; the bootstrap credential is the purpose-bound registration-session credential for exactly this window, with its own dedicated validation path — reusing it keeps one credential per window and keeps Core-JWT semantics out of the registration flow. | (1) New enrollment-purpose token — dual-authority duplication of TKT-080. (2) OPAQUE keys as auth — user ruling. (3) JWT at enrollment — out of scope and contradicts the flow. |
| 2026-10-09 | Write exactly the five `FetchBundle` positions | The read path (TKT-125f/g) returns exactly these five; the write closes that loop and nothing more. | (1) Also writing the wrapped-`KEK_identity` blob — no column exists; inventing one is an unaccepted schema change. (2) Provider positions — the enrollment ceremony produces none. |
| 2026-10-09 | Gateway route reuses `POST /auth/wrapped-keys` with `kind: 'store'` | `parseWrappedKeysBody` already multiplexes on `kind`; one endpoint, two directions, identical boundary/opaque/503 discipline — no new public surface to audit. | (1) A separate `/auth/store-wrapped-keys` route — two surfaces where one multiplexed one suffices. |
| 2026-10-09 | Enroll-finish response carries `tenantId` + `sub` + credential | The client needs server-assigned context for the ceremony AAD and the credential to authenticate the store; both exist server-side at finish time. | (1) Separate whoami call — extra round-trip for data already in hand. (2) Client-derived tenantId — opaque, server-assigned (ADR-026 §6). |
| 2026-10-09 | RISK-1 RESOLVED — the store runs after the wizard's tenant step; the binding does NOT move (backend-dev) | Verified against code: the binding is `jti→tenants.id` written at first `POST /v1/tenants` success (`apps/core/internal/journey/service.go:226,271` via `Registry.BindTenant`; TKT-080 D3/D4 single-use-create invariant). Registration (Signal OPAQUE enroll) precedes the wizard — `register/page.tsx` has no tenant step — so at enroll-finish no tenant exists and nothing exists to bind to; moving the binding to enrollment is incoherent, not merely undesirable. Consequences, all implemented: (a) enroll-finish mints an UNBOUND credential and returns `tenant_id: ""` (truthful — any non-empty value would be a lie); the client sources the real tenantId from the `CreateTenant` response. (b) A store on an unbound credential reads as the generic denial (binding state never disclosed — no binding oracle). (c) The row must already exist (UPDATE-only; the enrollment ceremony owns the insert) — a missing row reads as the generic denial, so the store also waits on tenant-identity materialization, not just the wizard. | (1) Moving the binding to enrollment — rejected: no `tenants.id` exists yet, and it would fork TKT-080's one-token-one-row invariant. (2) Blocking registration on the store — rejected: turns key-ceremony ordering into a signup outage (TKT-125l already degrades every store failure to `deferred`). |
| 2026-10-09 | RISK-2 RESOLVED — no Signal change (backend-dev) | Verified against code: Signal's `FinishRegistration` stores the OPAQUE record keyed by `sub` and returns an empty response (`proto/csprng/signal/v1/opaque.proto:82`; `apps/signal/src/auth/service.rs:247-270`), and Signal has no tenant concept (TKT-125h pins no Signal changes). The extension is gateway-composed from existing surfaces — Signal finish (unchanged) + Core `MintBootstrapCredential` (existing TKT-080 RPC; this slice wires its first production dial) + gateway-composed response — so no proto change and no Rust change is needed. | (1) Extending `FinishRegistrationResponse` with tenant material — rejected: Signal cannot know tenants; would fork tenant authority into the OPAQUE service. (2) Gateway deriving `tenantId` locally — rejected: thin-proxy violation; the gateway validates nothing and mints nothing. |
| 2026-10-09 | Store request carries `user_id`; no sub↔row binding in v1 (backend-dev) | The server cannot resolve the caller's row from the credential sub: the tenant user id is a v5 derivation over (anchor id, tenant scope) (`DeriveTenantUserID`, `tenant_identity.go:414`), never equal to the bootstrap UUID sub — so a sub-keyed write would invent an identity mapping. The request therefore names the row (`user_id`, INVALID_ARGUMENT when malformed) inside the credential-bound tenant, mirroring the TKT-125f v1 contract (decision row 91: tenant boundary plus opaque positions, no sub equality check — JWT/bootstrap subs are heterogeneous and no pin binds sub to `users.id`). Downstream note for TKT-125l: its step-2 body must include `user_id` alongside the blobs; "the server decides placement" means the tenant (bound server-side), not the row. | (1) Resolving the row from the credential sub — rejected: no such mapping exists server-side; inventing one breaks heterogeneous subs. (2) Client addressing columns — rejected: leaks schema into the browser (TKT-125l already rules this out). |
| 2026-10-09 | Denial-shape split + anti-clobber + quoted identifiers (backend-dev) | Shapes, implemented in `auth_grpc.go` (`StoreWrappedKeys`): every credential failure (absent/forged/Core-JWT-only/foreign-purpose/unbound/revoked/missing-row) reads as the single generic denial (no oracle at any layer — the ticket's taxonomy has no `NotFound` shape, and a miss code would let a bound holder probe row existence); malformed `user_id` and any empty position are INVALID_ARGUMENT (transport shape, checked before any I/O — a shape failure cannot be a connect failure in disguise); directory/schema/opener/write failures are UNAVAILABLE (ticket-literal split from the fetch surface's tenant-denial: the caller is already tenant-bound-authenticated, and a surface that cannot reach its tenant must fail loud). Empty positions deny rather than write, so a store can never clobber a sealed position with an empty one. Missing-row uses the UPDATE count as its only signal (no read-then-write, which would fork absent vs present). Quoted identifiers in the writer SQL (`"wrapped_rootKEK"` etc.): the reviewed chain is case-sensitive and unquoted references fold to lowercase — caught by the venue proof (`column "wrapped_rootkek" ... does not exist`), fixed, re-green. Column vocabulary stays in `models` + the `authz` SQL const (TKT-125f scoping precedent); the transport names bundles only. | (1) `NotFound` for missing rows (fetch-miss mirror) — rejected: the ticket lists three shapes only, and a miss would oracle-ize row existence to bound holders. (2) Tenant misses as denials (fetch mirror) — rejected: the ticket explicitly orders UNAVAILABLE-never-denial for unusable tenant/DB. (3) Unquoted identifiers — rejected: proven to miss on the venue. |
| 2026-10-09 | Enroll-finish composition: sub echo + server-assigned UUID mint subject (backend-dev) | The gateway cannot mint from the enroll sub: Core's mint demands a UUID sub while the enroll sub is an opaque login identifier (email-shaped today — never a UUID). The gateway therefore assigns a fresh UUID per finish and mints with it; the response echoes the request sub (what the client knows; what ceremony AAD needs) while the credential subject is the server-assigned UUID. Sound under TKT-080 D3 (mint is shape-only; confinement comes from purpose/aud/TTL/jti + single-use binding + seed revocation, never from sub provenance); audit attribution links via the `jti→tenant` binding, and founder resolution keys on the credential's own sub consistently. | (1) Client-supplied UUID field — rejected: new unauthenticated client-controlled identity field plus contract churn, for no gain. (2) No mint (credential from elsewhere) — rejected: contradicts the ticket's explicit scope; nothing dials the mint in production today (TKT-080 D6 follow-up), so this slice wires the first dial. |

## Acceptance criteria

- [ ] AC1: `rpc StoreWrappedKeys` exists exactly once in `proto/csprng/auth/v1/auth.proto` — pass bar: `grep -c "rpc StoreWrappedKeys" proto/csprng/auth/v1/auth.proto` returns `1`.
- [ ] AC2: `go test ./apps/core/internal/server/...` passes, including a store test that reads back all five positions non-empty via `FetchBundle` after a store call — pass bar: exit 0, output pasted in `## Audit`.
- [ ] AC3: the denial matrix passes — no bearer, forged bearer, Core-JWT-only, and non-bootstrap-purpose credentials all return the generic denial with identical code+message (no oracle) — pass bar: the suite above covers it and exits 0.
- [ ] AC4: opaque discipline holds — no server-path file names any wrapped-key column token — pass bar: `grep -rn "wrapped_crk\|wrapped_rootKEK" apps/core/internal/server/*.go | grep -v _test.go` returns only bundle-getter/setter references in `internal/models`, zero matches in the handler.
- [ ] AC5: the gateway `kind: 'store'` branch forwards verbatim and maps failures per the proxy discipline — pass bar: the gateway test suite (`npx nx run @csprng/gateway:test` or the scoped jest run) exits 0 with the 400/503 cases covered.
- [ ] AC6: enroll-finish returns `tenantId` + `sub` + the bootstrap credential — pass bar: a test asserting the response shape (non-empty `tenantId`, `sub`, credential) exits 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Implementer evidence (backend-dev, 2026-10-09). QA re-run owns the `## Audit` rows at close; no AC box is ticked here (lead close-out).

- Venue probe (binding Prerequisites): `timeout 5 bash -c '</dev/tcp/127.0.0.1/15432 && echo OPEN || echo CLOSED'` → `OPEN`. All DB tests ran ONLY against `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest` — no 5432, no self-made venue/role/db.
- AC1: `grep -c "rpc StoreWrappedKeys" proto/csprng/auth/v1/auth.proto` → `1`. Proto lint: `buf lint --path csprng/auth/v1/auth.proto` (cwd `proto/`) → clean. Codegen: repo's own `buf generate` (core scoped `--path ../../proto/csprng/auth/v1/auth.proto`; gateway `npm run proto:generate` full-module, exit 0) — Go stubs `auth.pb.go` (30 `StoreWrappedKeys` hits) + `auth_grpc.pb.go` (15 hits); gateway `auth.ts` carries `storeWrappedKeys` + `mintBootstrapCredential` + `StoreWrappedKeysRequest/Response`.
- AC2/AC3: `go test ./internal/server/ ./internal/authz/ -count=1` (cwd `apps/core`) → both `ok` (server 11.4s, authz 5.9s). New `auth_grpc_store_test.go`: 11 tests green — denial matrix (no bearer / forged / Core-JWT-only / foreign-purpose / unbound / revoked — all byte-identical `Unauthenticated "invalid or expired token"`), `UnresolvableTenant` + `NoOpener` → `Unavailable`, `MalformedShape` (bad UUID + empty position, lazy-handle proof) → `InvalidArgument`, `UnknownRowDenied` (live empty schema) → generic denial, `LiveVenue` (bound credential stores all five positions; read-back via `FetchBundle` byte-equal; `display_name` preserved — UPDATE is exactly the five; re-store idempotent `stored:true`).
- Coverage: server 77.4%, authz 78.3% (both ≥60% gate). `go vet ./internal/server/ ./internal/authz/` → exit 0, zero output. `gofmt -l` on the three touched Go files → clean (other flagged files are pre-existing, untouched).
- AC4: `grep -rn "wrapped_crk\|wrapped_rootKEK" apps/core/internal/server/*.go | grep -v _test.go` → zero matches (exit 1). Wider 5-token grep: handler + test files zero; the only hits are the `authz` writer SQL identifiers + comment (required column vocabulary — TKT-125f scoping precedent; recorded in the Decision log).
- AC5/AC6: gateway full suite `npx jest --config jest.config.ts --runInBand` (cwd `apps/gateway`) → 8 suites / 130 tests pass (119 baseline + 11 new: 8 store-leg — verbatim forward, 401, 3×400, 2×503, never-log — plus 3 enroll-finish — extended shape incl. `tenant_id:""`, 503, never-log credential). `tsc --noEmit -p tsconfig.app.json` + `-p tsconfig.spec.json` → exit 0. `eslint` on the 5 touched files → exit 0. `prettier --check` on the 5 files → clean (2 files reformatted, suite re-run green).
- Migration-policy §0 posture: no schema change — no `models/` edit, no migration files, no DDL. The writer is a SQL const + function in `authz` (outside the Go-first trigger paths); all five columns exist (000025/000031/000033). License-first: no new dependencies (stdlib + existing `uuid`/`bun`/`jwt`; gateway `node:crypto` built-in; local codegen plugins only).
- Noted fixes during implementation: (1) writer SQL identifiers must be double-quoted (mixed-case columns; unquoted folds to lowercase — venue proof caught `column "wrapped_rootkek" ... does not exist`); (2) gateway regen side effect (environmental, not a code change): the TKT-125g temp-stub fetch adapter now resolves a real `fetchWrappedKeys` and would call Core with `{}` → Core `INVALID_ARGUMENT` (previously fail-closed `UNIMPLEMENTED` → 502). Left byte-identical per scope (forwarding fetch ids is the recorded TKT-125g live-Core follow-up); follow-up flagged for that lane.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- **Bootstrap-credential tenant-binding timing**: the credential binds at first `POST /v1/tenants` success (TKT-080); if enrollment precedes tenant creation, the store either runs after the wizard's tenant step or the binding moves to enrollment — verify against TKT-049/TKT-080 and record the ruling here.
- **Signal-side wiring**: the enroll-finish response extension may require a Signal (`apps/signal/src/auth`) change if the tenant identity materializes there — the implementer confirms the flow and records it.
- **Venue dependency**: the happy-path test needs port 15432 up; per the Prerequisites stop line, an unreachable venue is recorded and the lane stops, never improvising access.
