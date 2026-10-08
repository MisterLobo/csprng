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

<Filled by the QA gate at close.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- **Bootstrap-credential tenant-binding timing**: the credential binds at first `POST /v1/tenants` success (TKT-080); if enrollment precedes tenant creation, the store either runs after the wizard's tenant step or the binding moves to enrollment — verify against TKT-049/TKT-080 and record the ruling here.
- **Signal-side wiring**: the enroll-finish response extension may require a Signal (`apps/signal/src/auth`) change if the tenant identity materializes there — the implementer confirms the flow and records it.
- **Venue dependency**: the happy-path test needs port 15432 up; per the Prerequisites stop line, an unreachable venue is recorded and the lane stops, never improvising access.
