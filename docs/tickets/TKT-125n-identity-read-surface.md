# Ticket: TKT-125n — Caller identity-read surface (Core RPC + gateway route)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, crypto
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-10
- **Linked sessions:** `docs/sessions/2026-10-10.md`
- **Parent:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) (`in-progress`). This is `TKT-125n`, a lettered slice of that parent — cut from the store-call gap TKT-125k recorded for TKT-125l.
- **Depends on:** [TKT-125f](TKT-125f-core-wrapped-key-fetch-endpoint.md) (`done` — the wrapped-key fetch endpoint, the structural precedent: Core RPC + gateway route + deny-shape discipline); [TKT-125k](TKT-125k-server-wrapped-key-store.md) (`done` — the store route this surface feeds).

## Goal

A Core RPC plus a gateway route — the identity-read surface — that returns the caller's own tenant users-row UUID (`users.id`) under the tenant-bound bootstrap credential, so TKT-125l's store call can send a valid `user_id` in its POST body. The response is exactly one opaque UUID; no key material, no other identity fields, no tenancy in the request.

## Background / context

- TKT-125l's store POST body requires `user_id` — the tenant users-row UUID. The request field is `StoreWrappedKeysRequest.user_id` (`proto/csprng/auth/v1/auth.proto:252`, field 1); the gateway rejects a non-UUID with 400 at the DTO boundary (`apps/gateway/src/auth/dto.ts:479-491`, the store-leg `UUID_RE` check); Core re-validates with `uuid.Parse` in the store handler (`apps/core/internal/server/auth_grpc.go:484`).
- The client cannot derive or know that UUID. `DeriveTenantUserID(anchorID, ch)` (`apps/core/internal/authz/tenant_identity.go:414`) is a server-side v5 derivation over the ANCHOR id plus the tenant channel scope key — both server-side values; the anchor id never reaches the browser. Verified absent from every client surface: `CreateTenantResponse` is `{id, slug, name, status}` (`proto/csprng/tenant/v1/tenant.proto:155-160`); the enroll-finish response is `{enrolled, sub, tenant_id: "", bootstrap_credential, expires_in}`; the fetch leg returns blobs only; `apps/web/src` contains zero `user_id`/`userId` references.
- Structural precedent (TKT-125f/125g, done): `rpc FetchWrappedKeys` (`auth.proto:72`) + Core handler at `apps/core/internal/server/auth_grpc.go:354` + gateway proxy at `apps/gateway/src/auth/auth.controller.ts` (the `wrappedKeys` method, route `@Post('wrapped-keys')`). TKT-125k then reused the same `/auth/wrapped-keys` multiplex (`parseWrappedKeysBody` already branches on `kind`, `dto.ts:458-475`) for the store leg. Both legs carry one discipline: bootstrap-credential auth (`ValidateBootstrapCredential`, `apps/core/internal/authz/bootstrap.go:315` — never `ValidateClaims`), tenant resolution strictly from the credential's binding (`sess.BoundTenantID`, `auth_grpc.go:514-520` — never from the request), generic denial for every credential failure (no oracle), `INVALID_ARGUMENT` only for transport shape, `UNAVAILABLE` for infra — never a denial.
- Where the id comes from server-side: the credential's subject is resolved to its tenant-local identity row by `authz.TenantIdentityInChannel(ctx, ch, sub, repo)` (`apps/core/internal/authz/mint.go:552`) — the exported dual-shape seam that handles email-shaped subjects through the blind-index path (`TenantIdentityForEmailInChannel`, `apps/core/internal/authz/tenant_identity_email.go:79`) and login-id subjects through `TenantIdentityStore.LookupIdentity` (interface `apps/core/internal/authz/tenant_identity.go:158`; Bun impl `apps/core/internal/authz/tenant_identity_bun.go:349`). It returns `TenantIdentity{UserID, LoginID, TenantID, Roles}` (`tenant_identity.go:76-81`); the handler returns only `UserID`. The by-id direction (`LookupIdentityByUserID`, `tenant_identity_bun.go:390`) is entered by a derived user id — the value this surface produces, never an input it holds.
- Consumer: TKT-125l (frontend) adds the client method + call-site wiring in its own slice. THIS ticket is only the backend surface; its ACs must not depend on TKT-125l.

## Scope

- In scope:
  - `ReadCallerIdentityRequest`/`Response` + `rpc ReadCallerIdentity` in `proto/csprng/auth/v1/auth.proto` — request carries no tenancy and no identity fields; response is one field, `user_id`, an opaque users-row UUID.
  - Core handler in `apps/core/internal/server/auth_grpc.go`: bootstrap-credential validation (denylist → `ValidateBootstrapCredential` → issuer allowlist), tenant channel resolution from the credential's binding (`sess.BoundTenantID` via the tenant directory), identity-row resolution through `TenantIdentityInChannel`, return `ident.UserID`.
  - Deny-shape discipline: every credential failure (absent / forged / Core-JWT-only / non-bootstrap-purpose / unbound / revoked) AND an unresolvable identity read as the one generic denial `grpcAuthDenied` (`Unauthenticated "invalid or expired token"`, `auth_grpc.go:80`) — never `NotFound`, no row-existence oracle; malformed transport shape is `INVALID_ARGUMENT`; infra (no directory, no opener, `ErrTenancyUnavailable`) is `UNAVAILABLE`, never a denial.
  - Gateway: sibling route `@Post('identity')` on the auth controller, an empty-body DTO (identity is the credential, not the body), and service forwarding of the bearer to Core, returning `{user_id}`; 400 on boundary failure, generic 503 `upstream_unavailable` on Core down.
  - Go tests: live-venue happy path (bound credential receives its own seeded users-row UUID byte-equal), the full denial matrix, and the opaque-discipline greps.
  - Codegen: scoped `buf generate` for `auth.proto` + gateway `npm run proto:generate`, per the TKT-125f/125k mechanics.
- Out of scope / non-goals:
  - **The client method and call-site wiring** — TKT-125l's own slice. This ticket's ACs never depend on it.
  - **Any new credential type** — the TKT-080 bootstrap credential is the auth (parent decision log).
  - **Any migration / schema change** — no DDL, no `models/` edit. This surface reads existing rows (migration-policy §0: outside the Go-first trigger paths).
  - **A new `kind` on the `/auth/wrapped-keys` multiplex** — decided against; see decision-log row 1.
  - **Provider-side identity, session keys, or any non-UUID response field.**

## Prerequisites

The handler tests run against the dedicated scratch venue (never 5432):

- WHAT: `postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable` (Tilt resource `pgtest`, port-forward 15432; env var `CSPRNG_RLS_TEST_DATABASE_URL`)
- HOW: probe port 15432 first — a closed port means the pod is not scheduled, not that the venue is gone
- WHO: platform lane provisions it; this lane asserts, never creates its own venue/role/database
- STOP LINE: unreachable after probing → record the missing path in `## Audit` and stop; never improvise access, never touch the durable cluster

## Plan

1. Proto: add `ReadCallerIdentityRequest`/`Response` + `rpc ReadCallerIdentity` to `AuthService` as a sibling of `FetchWrappedKeys`/`StoreWrappedKeys` — request carries no tenancy and no identity fields (identity is the credential); response is exactly `string user_id = 1`.
2. Core handler in `auth_grpc.go`: validate the bootstrap credential (denylist → `ValidateBootstrapCredential` → issuer allowlist), resolve the tenant channel from `sess.BoundTenantID` through the tenant directory (nil → UNAVAILABLE), resolve the identity row via `TenantIdentityInChannel(ctx, ch, sess.Subject, repo)`, return `ident.UserID`. Generic denial for every credential failure and for an unresolvable identity; `INVALID_ARGUMENT` for transport shape; UNAVAILABLE for infra.
3. Gateway: `@Post('identity')` route + empty-body DTO + service forwarding the bearer verbatim to Core and returning `{user_id}`; 400 on boundary failure, 503 `upstream_unavailable` on Core down, never log the credential.
4. Tests: live-venue happy path (seed the ident row, mint a bound bootstrap credential, assert the response `user_id` is byte-equal to the seeded row's `UserID`); the denial matrix (no bearer / forged / Core-JWT-only / non-bootstrap-purpose / unbound / revoked / unresolvable-identity — all byte-identical generic denial); opaque-discipline greps over the handler range.
5. Codegen: scoped `buf generate --path ../../proto/csprng/auth/v1/auth.proto` (cwd `apps/core`, per the TKT-125f scoped-regen decision) + `npm run proto:generate` (cwd `apps/gateway`).
6. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-10 | Sibling route `POST /api/v1/auth/identity` with its own Core RPC `ReadCallerIdentity` — NOT a new `kind` on the `/auth/wrapped-keys` multiplex | The multiplex earns its keep when both legs are the SAME resource in opposite directions: fetch and store are the read/write pair over the users row's five wrapped positions, sharing one auth posture, one opaque-bytes discipline, and one 503 shape (TKT-125k's own rationale). The identity read is a different resource — its response is a single opaque row id, not key material — and its miss semantics differ: an unresolvable identity reads as the generic denial (the store precedent), not the fetch's `NotFound "not found"`. Folding it in would give one route two contracts and force the wrapped-keys DTO's `kind` union (`dto.ts:467-475`) plus its pinned 125f/g/k test surface to carry a third, semantically unrelated leg. The audit boundary that actually matters — bootstrap-credential auth, tenant-from-binding, generic denial — is shared either way, because it lives in the handler and the proxy discipline, not in the route path. | A new `kind: 'identity'` on the multiplex (rejected: one route, two contracts; the wrapped-keys DTO union and its pinned test surface churn for a leg whose response shape AND miss semantics differ from both existing legs). |
| 2026-10-10 | Resolve the caller's identity row through `authz.TenantIdentityInChannel(ctx, ch, sess.Subject, repo)` (`authz/mint.go:552`) and return `ident.UserID`; the by-id direction (`LookupIdentityByUserID`, `tenant_identity_bun.go:390`) is not this surface's path | Verified against live code: `TenantIdentityInChannel` is the exported, dual-shape resolution the mint path already uses to map a presented subject to its tenant-local identity — an email-shaped subject resolves through the blind-index path (`TenantIdentityForEmailInChannel`, `tenant_identity_email.go:79`), a login-id subject through `TenantIdentityStore.LookupIdentity` (interface `tenant_identity.go:158`; Bun impl `tenant_identity_bun.go:349`). It is the same call `MintForAssertion` makes (`authz/signal_envelope.go:308`) before stamping `sub = ident.UserID.String()` into the Core JWT, so the value this surface returns is definitionally the same users-row id a minted session carries. Calling `LookupIdentity` directly would re-fork the exact bug TKT-202 fixed: an email-shaped subject resolved for one purpose and missed the second read. `LookupIdentityByUserID` is entered by a derived user id — the value this surface RETURNS, never an input it holds — so it cannot be the entry. | Direct `TenantIdentityStore.LookupIdentity` (rejected: misses email-shaped subjects — the TKT-202 two-reads bug this seam exists to prevent). `LookupIdentityByUserID` (rejected: the by-id direction takes the users-row UUID as INPUT; this surface exists to PRODUCE it). Deriving the id inline from the anchor (rejected: the anchor + scope key are server-side ceremony values the handler has no reason to re-plumb when the resolution seam already returns the row). |
| 2026-10-10 | An unresolvable identity reads as the single generic denial `grpcAuthDenied` — never `NotFound` | This surface is credential-bound like the store, not JWT-bound like the fetch. A bound credential holder is exactly the party a row-existence oracle would serve, and TKT-125k's decision log already closed that hole for the store's missing-row case ("a miss code would let a bound holder probe row existence"). The fetch's `NotFound "not found"` shape belongs to the JWT surface, where the caller is already tenant-authenticated and the miss is a legitimate client-visible empty state; here an unresolvable identity under a bound credential is a denial, not a client state. Malformed transport shape stays `INVALID_ARGUMENT`; infra (no tenant directory, no opener, `ErrTenancyUnavailable`) stays `UNAVAILABLE` — never a denial. | Mirroring the fetch's `NotFound` miss shape (rejected: oracle-izes row existence to bound holders — the TKT-125k ruling). One denial for every layer including infra (rejected: a surface that cannot reach its tenant must fail loud, per the fetch/store discipline). |
| 2026-10-10 | The request carries no tenancy and no identity fields; the response is exactly one field, `user_id` | The tenant comes strictly from the credential's binding (`sess.BoundTenantID`), never from the request — the 125f/125k discipline, where a request field would let the caller name the isolation boundary. The users-row UUID is an opaque row id: a log-safe reference, never key material, and no more PII than the JWT sub already carries. A one-field response keeps the negative-proof greps (no key-material token on any server path) trivially satisfiable and makes the contract checkable by construction. | A request `tenant_id`/`user_id` field (rejected: client-named isolation boundary — the 125f/125k ruling). Returning the full `TenantIdentity` (rejected: leaks `LoginID`/`Roles` for no consumer need — TKT-125l needs exactly the row id). |
| 2026-10-10 | No migration, no DDL, no new credential type — a read surface over existing rows | The users row and ident row already exist, written by the enrollment ceremony (`authz/tenant_identity_bun.go:774-796`: `insertTenantUserSQL` + `insertTenantIdentSQL` + `insertTenantMembershipSQL`); the surface derives nothing new — it reads the row id the store request needs. Migration-policy §0: no schema touch means no Go-first migration trigger. The TKT-080 bootstrap credential remains the auth; a new credential type would duplicate its purpose-bound registration credential for no gain. | A migration adding a client-visible id column (rejected: the row id already exists server-side; a migration for a read is scope inflation). A new identity credential (rejected: dual-authority duplication of TKT-080). |
| 2026-10-10 | Status `draft` at cut; the Supervisor mirrors the README index row | The brief authorizes authoring only — no implementation has started, so `open` would be untruthful. The index mirrors ticket status (the 125c/d/f/k precedent), so a file flip without the index row would manufacture an L2 mirror gap; the PM owns the index, so this lane leaves the cell for the Supervisor. | Flipping to `open` (rejected: no implementation has begun). Editing the README index (rejected: PM ownership; the Supervisor mirrors it). |

## Acceptance criteria

- [ ] **AC1** — the Core RPC `ReadCallerIdentity` exists exactly once in the auth proto and has a handler implementation. Pass bar: `grep -c "rpc ReadCallerIdentity" proto/csprng/auth/v1/auth.proto` → `1`; `grep -c "func (a \*AuthGRPCServer) ReadCallerIdentity" apps/core/internal/server/auth_grpc.go` → `1`.
- [ ] **AC2** — the handler authenticates on the bootstrap credential and resolves tenancy strictly from the credential's binding. Pass bar (workdir `apps/core`): `sed -n '/func (a \*AuthGRPCServer) ReadCallerIdentity/,/^}/p' apps/core/internal/server/auth_grpc.go | grep -c "ValidateBootstrapCredential"` → ≥ `1`; the same range `| grep -c "sess.BoundTenantID"` → ≥ `1`; the same range `| grep -c "ValidateClaims\|DeriveTenancy"` → `0`.
- [ ] **AC3** — a bound bootstrap credential receives its own users-row UUID. Pass bar: `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable go test ./internal/server/ -run 'TestReadCallerIdentityLiveVenue' -count=1 -v` (workdir `apps/core`) → exit 0; the test asserts the response `user_id` is byte-equal to the seeded identity row's `UserID`.
- [ ] **AC4** — every credential failure and an unresolvable identity read as the one generic denial, never `NotFound`. Pass bar: `go test ./internal/server/ -run 'TestReadCallerIdentityDenied' -count=1 -v` (workdir `apps/core`) → exit 0; the suite covers no-bearer, forged bearer, Core-JWT-only, non-bootstrap-purpose, unbound, revoked, and unresolvable-identity cases, each returning `Unauthenticated "invalid or expired token"` byte-identically.
- [ ] **AC5** — the response returns ONLY the opaque users-row UUID — one field, no key material. Pass bar: `sed -n '/message ReadCallerIdentityResponse {/,/^}/p' proto/csprng/auth/v1/auth.proto | grep -c "= [0-9];"` → `1`; `sed -n '/func (a \*AuthGRPCServer) ReadCallerIdentity/,/^}/p' apps/core/internal/server/auth_grpc.go | grep -ci "wrapped_\|rootkek\|privkey\|crk"` → `0`.
- [ ] **AC6** — the gateway sibling route forwards the credential and maps failures per the proxy discipline. Pass bar: `grep -c "@Post('identity')" apps/gateway/src/auth/auth.controller.ts` → `1`; `npx jest --config jest.config.ts --runInBand` (workdir `apps/gateway`) → exit 0, with the new identity-route cases covering the 200 `{user_id}` forward, 401, 400 boundary, and 503 `upstream_unavailable`.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

<Commands run and their evidence.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- **Credential subject shape across the two issuing flows (named handoff: backend-dev, before implementation).** The founder mint presents the freshly-registered user UUID as subject (`MintBootstrapCredentialRequest.user_id`, `proto/csprng/auth/v1/auth.proto:178`), while TKT-125k's enroll-finish composition assigns a fresh UUID per finish because the enroll sub is email-shaped. `TenantIdentityInChannel` resolves both shapes, but the implementer must pin which subject shape each flow presents and seed the happy-path test's ident row to match. If a flow's subject proves to be the users-row id itself, `LookupIdentityByUserID` becomes the entry and decision-log row 2 is superseded by a new dated row (append-only).
- **TKT-125l is the consumer (named handoff: frontend-dev).** 125l adds the client method and call-site wiring in its own slice; this ticket is the backend surface only, and none of its ACs depends on 125l. 125l's store POST body must carry the `user_id` this surface returns.
- **Venue dependency.** The happy-path proof needs port 15432 up (env `CSPRNG_RLS_TEST_DATABASE_URL`); per the Prerequisites stop line, an unreachable venue is recorded in `## Audit` and the lane stops — never 5432, never a self-made venue.
- **Composition-root wiring.** `TenantDBOpener` is not yet wired in `RunWithDeps` (TKT-125f risk, still open); the handler fails closed `UNAVAILABLE` until the server composition root sets it. Owner: server-composition lane. This does not block the hermetic tests.
