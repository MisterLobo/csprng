<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: gRPC tenant context — resolve `tenant_id` from the bearer JWT, not the slug env

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, security, architecture
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending); preflight reviewer lanes (two read-only, per [TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md)): (pending)
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`
- **Parent ticket:** [TKT-106](TKT-106-search-pipeline-implementation.md) (full search pipeline implementation); scoped to the **live `Search` path landed by [TKT-106p](TKT-106p-search-pipeline-production-wiring.md) and [TKT-106j](TKT-106j-semantic-retrieval-grpc-server.md)** — the missing link [TKT-106g](TKT-106g-e2e-integration.md)'s AC5 live-run proof depends on. Re-cut as a lettered child from a standalone top-level ticket (`TKT-273`, same day, same content) by user directive 2026-10-19: **"should be under 106"**, on the [TKT-106q](TKT-106q-ai-grpc-error-passthrough.md) precedent. Letters **a–r are taken**; `s` is the next free letter and no `TKT-106s`–`z` existed at the cut.

## Goal

`search.v1.SemanticRetrieval/Search` returns `codes.Unauthenticated` to every real caller, because on the gRPC path nothing ever populates the **authz** tenant-context key that the handler reads, while the only gRPC tenant interceptor populates the **db/RLS** key instead. When this ticket is done, a caller presenting a valid Core bearer JWT reaches `Search` with BOTH keys populated from the JWT claims — authz identity for the handler, parsed UUID for RLS — with no gateway tenant resolver wired and no `CSPRNG_DEFAULT_APP_SLUG` set, and a caller with no valid JWT is still denied.

## Background / context

`discovery.ranked` returns `UNAUTHENTICATED` in ~28 ms. The bearer token is **not** the problem; the tenant is never resolved on the gRPC path. Verified evidence chain:

1. Gateway `apps/gateway/src/main.ts:35` — `new TenantContextMiddleware(undefined)`: the resolver is passed as a literal `undefined`.
2. `apps/gateway/src/tenant-context.middleware.ts:112-119` — no resolver means "slug-forwarding mode": `tenantId = undefined`, logs `tenant context: slug=localhost (forwarding, unresolved)`.
3. `apps/gateway/src/tenant-context.middleware.ts:78-86` — `tenantMetadataFor()` returns `{}`, so `x-tenant-id` is omitted entirely from the gRPC metadata.
4. `apps/core/internal/server/pipeline_wiring.go:91-93` — the `Search` handler reads `authz.TenantContextFrom(ctx)`, documented as "the ONLY tenant source", and returns `status.Error(codes.Unauthenticated, "tenant context required")` when absent.
5. [TKT-106q](TKT-106q-ai-grpc-error-passthrough.md)'s error pass-through relays `UNAUTHENTICATED` verbatim — that half is working correctly and is not the bug.

### Root cause — two context mechanisms whose keys never meet

- `apps/core/internal/db/rls.go:37` `db.WithTenantContext(ctx, tenantID, isB1Admin)` writes keys `rlsContextTenantID` / `rlsContextIsB1Admin`.
- `apps/core/internal/authz/context.go:74` `authz.WithTenantContext(ctx, tc)` writes a private `ctxKey{}` (type defined at `context.go:64`).
- `authz.TenantContextFrom(ctx)` (`context.go:86-92`) reads ONLY `ctxKey{}`.

The gRPC unary chain (`apps/core/internal/server/server.go:825-827`) is exactly `UnaryRecoveryInterceptor()` + `NewTenantContextInterceptor(tenantDir)`. That interceptor (`apps/core/internal/server/tenant_interceptor.go:24-48`) resolves `CSPRNG_DEFAULT_APP_SLUG` and calls ONLY `db.WithTenantContext` (`tenant_interceptor.go:46`) — the RLS key — so `Search`, which reads the authz key, always sees nothing.

### The reference implementation already exists, on the HTTP side

`apps/core/internal/server/middleware.go:320-350` builds `&authz.TenantContext{UserID: claims.Subject, TenantID: claims.TenantID, Roles: roles}`, parses `claims.TenantID` into a UUID for RLS, and calls `authz.WithTenantContext(ctx, tc)` THEN `db.WithTenantContext(newCtx, rlsTenantID, isB1Admin)` (`middleware.go:349-350`). It is a Fiber HTTP middleware (`c *fiber.Ctx`, `c.Next()`), so it never runs on gRPC.

### Asymmetry worth recording

`SemanticRetrieval/Retrieve` at `apps/core/internal/server/semantic_retrieval_grpc.go:270` sets its own authz context inline (`authz.WithTenantContext(ctx, &authz.TenantContext{TenantID: tenantID})`) and therefore works. `Search` does not. Two RPCs in one service, two different tenant-context contracts — the shape that let the third RPC drift further. This ticket makes the interceptor the single contract for the enforced methods; the inline set at `semantic_retrieval_grpc.go:270` is recorded as a follow-up cleanup (out of scope here, see below).

### Two facts about the tree that shape this ticket

- **The gateway half of the evidence chain is untracked.** `apps/gateway/src/tenant-context.middleware.ts` is currently an **untracked** file and `apps/gateway/src/main.ts` is modified in the shared working tree — another lane's in-flight slice (TKT-129 Gateway B). A reviewer running at HEAD will not find evidence-chain items 2 and 3. The core-side chain (items 4, 5 and the whole root cause) is committed and clean.
- **The bearer forward from the AI hop to Core is uncommitted too.** `apps/ai/src/semantic_retrieval_proxy.py:74-78, 206-219` forwards `authorization` verbatim to Core in the working tree, but `git show HEAD:apps/ai/src/semantic_retrieval_proxy.py` contains no `authorization` at all — the forward is that same foreign slice. Consequence: the gateway→Core bearer arrival asserted at `apps/gateway/src/discovery/backends.ts:83-90` (committed, clean) covers the gateway→AI hop; the AI→Core hop depends on a slice that has not landed. This does not block the Go-level work (the interceptor is exercised at the Core boundary), but it constrains the end-to-end AC — see AC10.

### One more concrete instance of the blast radius

A single gRPC server on `:50051` hosts five services — `grpc.health.v1.Health` (`server.go:831`), `csprng.auth.v1.AuthService` (`server.go:853`), `csprng.signal.v1.OpaqueRecordService` (`server.go:907`, the OPAQUE enrollment path), `csprng.tenant.v1.TenantJourneyService` (`server.go:921`), and `search.v1.SemanticRetrieval` (`server.go:930`) — behind ONE unary interceptor chain. Mesh liveness probes and the opaque enrollment RPCs are therefore in the same blast radius as `Search`. Any "every unary RPC requires a JWT" rule breaks both, not just enrollment.

## Scope

### In scope

- A NEW gRPC unary interceptor, in `apps/core/internal/server/`, that on the **enforced** method set: extracts the bearer from incoming gRPC metadata, validates it with the existing `authz.ValidateClaims`, resolves roles, parses `claims.TenantID` into a UUID, and attaches BOTH `authz.WithTenantContext` and `db.WithTenantContext` before the handler runs. Within that set, a missing / malformed / invalid / expired token returns `codes.Unauthenticated` **without invoking the handler**.
- Its wiring into the chain at `apps/core/internal/server/server.go:825-827`, plus the constructor call site inside `RunWithDeps` where the `AuthService` is already in scope.
- The enforced-method-set definition and a test that asserts the set covers every method of the `search.v1.SemanticRetrieval` service descriptor (mechanical fail-closed coverage, not a hand-typed list).
- Tests: success path, negative paths, both-context-keys assertion, enrollment regression guard, `go vet`, coverage.

### Out of scope / non-goals

- **Changing `NewTenantContextInterceptor` semantics** (`apps/core/internal/server/tenant_interceptor.go`). It stays exactly as it is — enrollment-scoped, slug-driven, RLS-only. Its doc comment (`tenant_interceptor.go:14-18`) already scopes it to "dev-only RLS tenant resolution for the OPAQUE login path (Signal → Core GetRecord RPC)" and the user directive below forbids repurposing it.
- **Wiring the gateway's `TENANT_RESOLVER`** (`apps/gateway/src/main.ts:35`). It is a real, separate production gap — it is why `x-tenant-id` never reaches the gRPC metadata at all — but fixing it here would mask the Core-side defect this ticket exists to fix, and it is the gateway lane's slice. **Follow-up: wire `TENANT_RESOLVER` (owner: gateway lane; it removes the slug-forwarding mode at `tenant-context.middleware.ts:112-119`, but is NOT a substitute for this ticket — `Search` must not depend on a gateway-provided tenant header).**
- Any [TKT-106](TKT-106-search-pipeline-implementation.md)-family code (`pipeline_wiring.go` handler logic, the orchestrator, `semantic_retrieval_grpc.go` RPC bodies). The inline `authz.WithTenantContext` at `semantic_retrieval_grpc.go:270` is left alone. **Follow-up: once the interceptor covers the service, remove the inline set so there is one contract (owner: backend).**
- The client-side PII / envelope contract; anything in `apps/web`.
- Any change to the authz or db packages' public contracts. `authz.TenantContext`, `db.WithTenantContext` and `authz.ValidateClaims` are consumed as they stand.
- Revoking or reconfiguring `grpc.health.v1` probing, the denylist, the issuer allowlist, or `CSPRNG_DEFAULT_APP_SLUG` — all consumed as they stand.

### Boundary — what this ticket owns vs. what it consumes

- **This ticket OWNS**: the new gRPC interceptor's construction, its enforced-method set and its coverage test, the both-keys attachment logic on the gRPC path, the chain wiring call site, and the gRPC-side tests.
- **This ticket CONSUMES, and does not reimplement**: `authz.ValidateClaims(raw string, cfg ValidateConfig) (*Claims, error)` (`apps/core/internal/authz/claims.go:229`) and its `ValidateConfig` struct (`claims.go:179-205`) — owned by the claims/RBAC work in [TKT-070](TKT-070-OPAUTH-full-layer.md) and its successors; `authz.IssuerAllowed` (`claims.go:418`); `authz.TenantContext{UserID, TenantID, Roles}` (`apps/core/internal/authz/context.go:17-41`) and `authz.WithTenantContext` / `TenantContextFrom` (`context.go:74-92`) — owned by the authz package; `db.WithTenantContext(ctx, uuid.UUID, isB1Admin)` (`apps/core/internal/db/rls.go:37`) and `db.TenantIDFromContext` / `db.IsB1AdminFromContext` (`rls.go:47-59`) — owned by the db/RLS lane ([TKT-129](TKT-129-rls-enforcement.md)); `claimsToRoles(rs []string) ([]authz.Role, error)` (`apps/core/internal/server/middleware.go:120`), a package-private helper in the SAME package `server` — reused, not copied; and the `AuthService.Validate` / `AuthService.CoreIssuers` / `AuthService.IsDenied` / `AuthService.Repo` values built by `newAuthService` (`apps/core/internal/server/server.go:400-467`) — owned by the auth service builder.
- **The seam this ticket adds**: one `grpc.UnaryServerInterceptor` value plus the enforced-method set. No other package's contract moves.

## Implementation details

<!-- IMPL-DETAILS RULE: the details below are committed TO by this ticket. A detail not fixed here is a detail free to drift from the ACs. -->

### Where it lives and how it is named

- New file `apps/core/internal/server/jwt_tenant_interceptor.go`, package `server` (same package as `server.go`, `middleware.go`, `tenant_interceptor.go` — required so `claimsToRoles` at `middleware.go:120` is reusable without duplication).
- Constructor: `NewJWTClaimsTenantInterceptor(cfg JWTClaimsInterceptorConfig) grpc.UnaryServerInterceptor`, mirroring the existing `NewTenantContextInterceptor(...) grpc.UnaryServerInterceptor` signature shape at `tenant_interceptor.go:24` so the two read as siblings in the chain.
- Config struct `JWTClaimsInterceptorConfig` with fields:
  - `Validate authz.ValidateConfig` — the JWT validator config (see the open question on sourcing below).
  - `AllowedIssuers []string` — the issuer allowlist, consumed via `authz.IssuerAllowed` (`claims.go:418`), matching `middleware.go:239`.
  - `Denied func(string) bool` — the denylist fast path, consumed the way `middleware.go:212` consumes it. Nil is permitted and means "no denylist configured" (same nil-tolerance as the Fiber path).
  - `Enforced map[string]struct{}` — the enforced method set, keyed by the FULL gRPC method name as it appears in `grpc.UnaryServerInfo.FullMethod` (`/search.v1.SemanticRetrieval/Search`). Nil or empty is a **wiring error**: the constructor must return an interceptor that refuses every call with `codes.Internal` — an empty enforced set that silently passes everything through is the fail-open this ticket exists to remove.
  - `Repo authz.MembershipRepository` — optional; used only if the role-resolution open question is decided in favour of the membership-repo lookup. Nil is permitted.

### Chain semantics (the contract)

For a call whose `info.FullMethod` is **not** in `Enforced`: call `handler(ctx, req)` with the context untouched. This is what leaves `csprng.signal.v1.OpaqueRecordService` (enrollment), `grpc.health.v1.Health` (mesh probes) and `csprng.auth.v1.AuthService` alone.

For a call whose `info.FullMethod` **is** in `Enforced`, in order:

1. Read the bearer from the incoming gRPC metadata key `authorization` (lowercase; gRPC metadata keys are lowercased by the transport). Accept `Bearer <token>` case-insensitively on the scheme, mirroring `extractBearerToken` (`middleware.go:150-157`). Missing / malformed / empty → `codes.Unauthenticated`, **handler not invoked**.
2. `Denied(token)` if configured and true → `codes.Unauthenticated`, handler not invoked. (Denylist before crypto, exactly as `middleware.go:207-218`.)
3. `authz.ValidateClaims(token, cfg.Validate)` → on any error `codes.Unauthenticated`, handler not invoked.
4. `authz.IssuerAllowed(claims.Issuer, cfg.AllowedIssuers)` when the allowlist is non-empty → false is `codes.Unauthenticated`, handler not invoked. (When the allowlist is empty this check is skipped, matching `middleware.go:239`.)
5. `claimsToRoles(claims.Roles)` → on error `codes.Unauthenticated`, handler not invoked.
6. Build `tc := &authz.TenantContext{UserID: claims.Subject, TenantID: claims.TenantID, Roles: roles}`.
7. `isB1Admin := hasRole(roles, authz.RoleB1PlatformAdmin)` (`middleware.go:358-365`, same package).
8. RLS UUID: if `claims.TenantID != ""`, `uuid.Parse(claims.TenantID)`; a parse error is `codes.Unauthenticated` (mirrors `middleware.go:332-341`). If `claims.TenantID == ""` and `!isB1Admin` → `codes.Unauthenticated` (mirrors `middleware.go:342-348`; the "missing tenant_id for non-B1 role" condition is already rejected inside `ValidateClaims` at `claims.go:161` via `errMissingTenantID`, so this is the second, fail-closed layer the HTTP path also has). If `claims.TenantID == ""` and `isB1Admin` → `rlsTenantID = uuid.Nil`, which the RLS policies treat as matching no tenant (`db/rls.go:65-70`).
9. `ctx = authz.WithTenantContext(ctx, tc)` THEN `ctx = db.WithTenantContext(ctx, rlsTenantID, isB1Admin)` — the same order as `middleware.go:349-350`, and the order is load-bearing only for readability (the keys are distinct), but matching it keeps the two paths diffable.
10. `return handler(ctx, req)`.

Error surface: every denial is `status.Error(codes.Unauthenticated, "unauthenticated")` with a **generic** message — the Fiber path returns a generic body for exactly this reason (`middleware.go:180-184`: "generic 401 body — never 500"), and a typed reason in the gRPC message would let a caller probe the validator. Detailed reasons go to `authLogWarn` only, and must not echo the token.

### The enforced set

- Built from the service descriptor, not hand-typed: iterate `searchv1.SemanticRetrieval_ServiceDesc.Methods` and key each method as `/search.v1.SemanticRetrieval/<MethodName>`. This is what makes the coverage guarantee mechanical — a new RPC on the service cannot silently escape the set.
- The test `TestEnforcedSetCoversSearchService` enumerates the same descriptor and fails if any method is missing from the set the wiring supplies. If the implementer chooses to enforce `csprng.tenant.v1.TenantJourneyService` methods too, the same test pattern extends; that is a recorded open question, not a default.
- **Not enforced here**: `grpc.health.v1.Health` (mesh liveness probes carry no bearer — a blanket rule breaks the probes), `csprng.signal.v1.OpaqueRecordService` (enrollment authenticates with opaque credentials, not a JWT), `csprng.auth.v1.AuthService` (it is the thing that MINTS and validates tokens).

### Wiring

- Chain order in `grpc.NewServer` at `apps/core/internal/server/server.go:825-827` becomes: `UnaryRecoveryInterceptor()`, `NewTenantContextInterceptor(tenantDir)` (unchanged), `NewJWTClaimsTenantInterceptor(cfg)`. Recovery stays first so a panic in the new interceptor is still converted to `codes.Internal` rather than killing the connection; the slug interceptor stays where it is so enrollment resolution is untouched.
- The constructor call lives inside `RunWithDeps` (`server.go:534`), which is the same function that builds `jwtConfig` at `server.go:769-774` and the gRPC server at `server.go:821-830` — so `authSvc` and `repo` are already in scope at the wiring point, and no new plumbing is required to reach them.

### Configuration is injected, never read from the environment in tests

- The interceptor receives its config by construction; it must NOT call `config.GetEnv` itself. Reason: `pnpm nx run core:test` runs `go test ./...` under `env -i` with an explicit allowlist (`apps/core/scripts/test.sh:114-134`) that does not include `CSPRNG_JWT_*` or `CSPRNG_DEFAULT_APP_SLUG`, so an env-reading implementation is untestable under the project's own gate. Tests inject the same values they would configure in production.
- Tests that need `CSPRNG_DEFAULT_APP_SLUG` absent use `t.Setenv("CSPRNG_DEFAULT_APP_SLUG", "")`, which is the "unset" state `tenant_interceptor.go:26-29` tests for.

## Prerequisites

- **Hermetic ACs (AC1–AC9) need NO live infra** — no database, no cluster, no ports, no credentials. They run in-process against the interceptor chain and a `bufconn` / direct-interceptor gRPC server.
- **AC10 (end-to-end) DOES need the live dev stack** and is gated on it:
  - WHAT: gateway (HTTP, `apps/gateway`), AI/P (gRPC `:50053`, `apps/ai`), Core (gRPC `:50051`, `apps/core`), and whatever backing services the search path touches. If a DB is needed, the sanctioned venue is the scratch Postgres at `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` (`CSPRNG_RLS_TEST_DATABASE_URL`) — port 15432, never 5432 (`docs/house-rules.md` → "Test database venues").
  - HOW: the project's Tilt/K8s dev workflow; `pnpm nx run core:test` provisions the RLS venue itself when `CSPRNG_RLS_TEST_DATABASE_URL` is unset.
  - WHO provisions: the devops lane owns the stack; this ticket's lane does not provision it.
  - STOP LINE: if the stack is not reachable, record the unreachable path, mark AC10 `DEFERRED` with the reason naming the missing path, in an `## AC waivers` row with approver and date, and close on AC1–AC9. **Never improvise access, never point the test at 5432, never substitute a hand-rolled tenant header for a real JWT.**

## Plan

1. Promotion review (draft-ticket pre-flight, two read-only lanes, max 10 passes) per [TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md) and `.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md` — every AC pass bar below executed, ticket graded on implementation-detail quality (B− floor). Status flips `draft` → `open` only on ACCEPT from both lanes.
2. Pin the three open questions below (ValidateConfig sourcing, role resolution, scope of the enforced set) with evidence from the tree, as dated decision-log rows, BEFORE writing interceptor code.
3. Implement `jwt_tenant_interceptor.go` per the contract above.
4. Wire it into `server.go:825-827` and the constructor call site in `RunWithDeps`.
5. Tests: `TestEnforcedSetCoversSearchService`, the `Search` success/negative pair, the both-context-keys test, the enrollment regression guard.
6. Run the scoped suite, `go vet`, and `pnpm nx run core:test`; paste outputs in `## Verification`.
7. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-19 | Priority P1, not P0 | The path is live and returns a wrong answer (a hard `UNAUTHENTICATED`) to every real caller, which is the README's P1 band verbatim. It is NOT the P0 band because P0 requires data exposed or an auth path failing **with no mitigating control standing between it and a real party** — here the failure is **fail-closed**: nothing is disclosed, no cross-tenant read is possible, and the denial is the control working. A ticket whose whole purpose is to add a control, on a path that currently denies everyone, cannot itself be the active breach. | P0 (rejected: the system denies rather than grants; no exposure, no data at risk, no real party is harmed by a denial); P2 (rejected: this is not a data-integrity risk in landed code, it is a correctness defect on a live path) |
| 2026-10-19 | USER DIRECTIVE (verbatim): "let the interceptor resolve tenant_id from jwt claims" | The user's own ruling on the mechanism. The JWT already carries an authoritative, per-request, signed `tenant_id` (`apps/core/internal/authz/claims.go:37`), so deriving the tenant from it is correct by construction and needs no out-of-band gateway resolution. | Deriving the tenant from the gateway's `x-tenant-id` metadata (rejected: it is attacker-adjacent input with no signature, and it is absent today anyway per evidence items 1–3); deriving it from the slug env (rejected — see the next row) |
| 2026-10-19 | USER DIRECTIVE CORRECTION (verbatim): "the slug env is only for the enrollment/auth flow" | The user explicitly corrected the Supervisor on this point. It is independently correct against the code: `NewTenantContextInterceptor`'s own doc comment scopes it to "dev-only RLS tenant resolution for the OPAQUE login path (Signal → Core GetRecord RPC)" (`tenant_interceptor.go:14-18`), and the Signal→Core enrollment call carries an opaque credential, not a JWT. Overloading it would give one interceptor two unrelated auth contracts on the same chain. | **Overloading the slug interceptor to also set the authz key (REJECTED — the recorded alternative this ticket is required to name): it is enrollment-scoped by its own contract, and conflating two auth flows IS the failure mode, not the fix. The same conflation is what produced this bug — one interceptor, one key, one auth flow assumed; adding a second flow to it reproduces the shape of the defect.** Setting `CSPRNG_DEFAULT_APP_SLUG` as a "temporary" fix so the search path resolves (rejected: it would make search work only in dev, with a tenant that is the same for every caller — a cross-tenant read waiting to happen) |
| 2026-10-19 | Scoping mechanism: an ENFORCED-method set, built from the service descriptor, with coverage asserted by test | Fail-closed has to be argued, not assumed, so it is made mechanical in two places. (1) Within the enforced set, a bad token never reaches the handler — the interceptor returns before `handler` is called. (2) The set is derived from `searchv1.SemanticRetrieval_ServiceDesc.Methods` and a test asserts coverage, so a NEW RPC on the service cannot silently escape enforcement. (3) An empty/nil set passed to the constructor is itself a refusal (`codes.Internal`), so a wiring typo cannot fail open. This is the only option of the three that keeps the blast radius bounded to what it names AND has a mechanical completeness proof. | **Blanket "every unary RPC requires a JWT" (rejected: it breaks the OPAQUE enrollment RPCs AND `grpc.health.v1.Health`, which is registered on the same server at `server.go:831` and is the mesh liveness probe — an enforced JWT there stops the pod being probed alive, which is a production outage, not a fix).** **Method-name SKIP-list of the enrollment RPCs (rejected: the default becomes "enforce", so every future opaque RPC — including a new health or debug method someone registers by habit — breaks at runtime in production rather than in review; the skip-list is a permanent liability that must be maintained in the exact direction that is hardest to notice when it grows).** **Attach-only-when-a-bearer-is-present (rejected as the scoping mechanism: it cannot distinguish "this method requires auth and the caller sent none" from "this method is unauthenticated by design". It leaves every JWT-protected method relying on its own handler guard, so a handler that forgets or drops its `TenantContextFrom` guard fails OPEN — and `semantic_retrieval_grpc.go:270` shows a handler in this very service that sets its own context inline, i.e. the guards here are hand-maintained, not structural).** **A separate gRPC server per auth boundary (rejected for THIS ticket, not on principle: it changes the `:50051` surface and its mesh/ADR-005 trust boundary, which is an architectural change a bugfix should not smuggle in. Recorded as a follow-up if the enforced set ever needs to grow beyond one service)** |
| 2026-10-19 | A NEW interceptor, not a change to `NewTenantContextInterceptor` | Forced by the user directive above, and independently correct: the two flows have different credentials (JWT vs opaque), different lifetimes, and different failure semantics. Keeping them separate means the enrollment path's behaviour is byte-identical before and after this change, which is what makes the AC4 regression guard meaningful. | Adding the JWT branch inside `NewTenantContextInterceptor` (rejected: two auth flows in one interceptor — the conflation named above); replacing the slug interceptor entirely (rejected: enrollment would lose its tenant resolution, breaking Signal → Core GetRecord) |
| 2026-10-19 | Gateway `TENANT_RESOLVER` wiring is OUT, recorded as a follow-up | It is a real production gap (`apps/gateway/src/main.ts:35` passes `undefined`), but it is the gateway lane's slice and it is not this defect. More importantly, if this ticket fixed it, `Search` would appear to work while still depending on an unsigned gateway header for its tenant — the exact class of defect under repair. Fixing Core first means the JWT is the tenant source of record, and the gateway resolver becomes an optimisation rather than a security dependency. | Fixing the gateway resolver in the same ticket (rejected: cross-lane, and it lets a signature-free tenant header stand in for a signed claim); leaving it unrecorded (rejected: an unrecorded production gap is how it becomes a second silent failure) |
| 2026-10-19 | Hermetic tests are the close bar; the end-to-end check is a separate, prerequisites-gated AC | AC1–AC9 run in-process with no database, cluster, port or credential, so they are runnable by any agent at any time and cannot be green for a reason nobody can show. The one AC that needs the whole stack is isolated behind `## Prerequisites` with an explicit STOP LINE, so a lane without the stack records a `DEFERRED` waiver instead of skipping it silently. | A single end-to-end AC covering the whole path (rejected: it would make the ticket's close bar hostage to infrastructure another lane owns, and `docs/house-rules.md` requires the stop line to be written down, not improvised); asserting the behaviour by reading code (rejected: an AC that cannot fail is not an AC) |
| 2026-10-19 | The interceptor takes its config by construction and never reads the environment | `pnpm nx run core:test` executes `go test ./...` under `env -i` with an explicit allowlist (`apps/core/scripts/test.sh:114-134`) that carries none of `CSPRNG_JWT_*` or `CSPRNG_DEFAULT_APP_SLUG`. An env-reading implementation is therefore untestable under the project's own gate — it would be green in a developer shell and red in CI, which is the worst of both. | Reading `CSPRNG_JWT_SECRET` inside the interceptor (rejected: untestable under the hermetic gate, and it splits one config across two places); adding the vars to the `GATE_ENV` allowlist (rejected: the allowlist is documented as configuration-free on purpose — `test.sh:96-110` — and widening it for one interceptor re-opens the leak the allowlist exists to prevent) |
| 2026-10-19 | Filed as `draft`; implementation is NOT dispatched until the promotion loop returns ACCEPT | `AGENTS.md` → "Draft-ticket pre-flight" (user directive 2026-10-11, [TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md)) requires two read-only lanes to execute every AC pass bar before any draft is picked up, and this is a bugfix whose scoping decision has real security weight (the fail-closed argument above is the whole ticket). Cutting it `open` would skip the gate that checks exactly the claim most likely to be wrong here. | Filing `open` and letting the implementer discover the scoping question (rejected: pre-flight exists precisely to catch contract decisions the implementer would otherwise invent); filing `draft` and dispatching review in parallel with implementation (rejected: the loop gates dispatch, not the other way round) |
| 2026-10-19 | USER DIRECTIVE (verbatim): "should be under 106" — this ticket is RE-CUT as the lettered child **TKT-106s** of [TKT-106](TKT-106-search-pipeline-implementation.md), not a standalone top-level ticket (it was cut earlier the same day as `TKT-273`, identical content, commit `c71328eee8642459fc10c2f4117784414d16b90e`; renamed with `git mv` so history follows the file). Letters a–r were verified taken and no `TKT-106s`–`z` existed, so `s` is the next free letter. **The Priority row above is NOT superseded by this row and is not rewritten: P1 stands, and its reasoning is unchanged.** | The defect is not a standalone defect — it blocks the TKT-106 search pipeline's live path. `search.v1.SemanticRetrieval/Search` is the RPC [TKT-106p](TKT-106p-search-pipeline-production-wiring.md) put into production readiness and [TKT-106j](TKT-106j-semantic-retrieval-grpc-server.md) built, and this is the **missing link [TKT-106g](TKT-106g-e2e-integration.md)'s AC5 live-run proof depends on**: g's live-run evidence cannot be produced while every live `Search` call is denied for want of a tenant context. A slice that gates a parent's close bar belongs in the parent's family, where the family's continuity, sequencing and handoff lines already carry it — not in a top-level row that reads as unrelated work. | **Keeping it standalone as TKT-273 (REJECTED — the same reasoning the TKT-106q precedent gives): the repo convention places a scoped child of a multi-lane effort directly under its parent, and this is one such slice. TKT-106q was cut the same way on 2026-10-18 by the same directive wording, so keeping a second, later-discovered 106-family defect at top level would split one family across two index regions and hide the dependency from anyone reading the family block.** Renumbering to the next free top-level id instead (rejected: the number was never the issue — placement is); a bare reference row to TKT-273 without a file (rejected: "Link, don't just cite" — README requires a resolving file link, and there is no TKT-273 after the rename). Mechanical consequence, recorded so it is not mistaken for new drift: as a lettered child of a pre-200 parent, `gate-doc-integrity.mjs` classifies this ticket's `Priority:` line as `L6/C11c` HISTORICAL-DISCLOSED (report-only, never blocks) — the identical class already reported for [TKT-106p](TKT-106p-search-pipeline-production-wiring.md), [TKT-106q](TKT-106q-ai-grpc-error-passthrough.md) and [TKT-106r](TKT-106r-ai-proto-gencode-runtime-align.md), so the family is consistent |

## Acceptance criteria

- [ ] AC1: `go test ./internal/server/ -run TestJWTClaimsTenantInterceptorSearchSucceeds -count=1 -v` (run from `apps/core`) exits 0, and the test asserts that `search.v1.SemanticRetrieval/Search`, called through the production unary chain with a valid HS256 bearer whose claims carry `tenant_id`, returns a gRPC status code that is **NOT** `codes.Unauthenticated`. The test sets `CSPRNG_DEFAULT_APP_SLUG` to empty (so the slug interceptor is a no-op) and wires no gateway tenant header.
- [ ] AC2: `go test ./internal/server/ -run TestJWTClaimsTenantInterceptorDenies -count=1 -v` (from `apps/core`) exits 0, and the test asserts, for each of absent / malformed / bad-signature / expired token, that the returned code **IS** `codes.Unauthenticated` **and** that the probe handler was never invoked (an invocation counter asserted to be zero). The counter is what makes this bar non-vacuous: a green result that merely echoes an error while still calling the handler fails.
- [ ] AC3: `go test ./internal/server/ -run TestJWTClaimsTenantInterceptorMissingTenantID -count=1 -v` (from `apps/core`) exits 0, and the test asserts that a valid token carrying a non-B1 role and NO `tenant_id` is denied with `codes.Unauthenticated`, while `go test ./internal/authz/ -run TestValidateClaimsMissingTenantIDForNonB1 -count=1` (from `apps/core`) still passes — i.e. the existing `errMissingTenantID` path (`apps/core/internal/authz/claims.go:161`) is the one doing the denying, unchanged.
- [ ] AC4: `go test ./internal/server/ -run 'TestGetRecord|TestExchangeAssertion|TestChannelLess|TestPresentedChannel' -count=1` (from `apps/core`) exits 0 — the OPAQUE enrollment regression guard. `TestGetRecordChannelLessIsUnchanged` (`apps/core/internal/server/tenant_channel_wire_test.go:424`) and `TestGetRecordFoundServesB1Operator` (`apps/core/internal/server/record_grpc_test.go:144`) are the two that must not regress.
- [ ] AC5: `go test ./internal/server/ -run TestJWTClaimsTenantInterceptorSetsBothContextKeys -count=1 -v` (from `apps/core`) exits 0, and the test asserts inside the probe handler that on the success path BOTH `authz.TenantContextFrom(ctx)` returns a context whose `TenantID` equals the claim's `tenant_id` AND `db.TenantIDFromContext(ctx)` returns the same value parsed as a `uuid.UUID`; and on the no-token path that NEITHER key is present.
- [ ] AC6: `go test ./internal/server/ -run TestEnforcedSetCoversSearchService -count=1 -v` (from `apps/core`) exits 0, and the test enumerates `searchv1.SemanticRetrieval_ServiceDesc.Methods` and fails if any method is absent from the enforced set the wiring supplies. Run with the enforced set deliberately emptied by a sub-case and asserted to refuse (not pass through).
- [ ] AC7: `go vet ./...` (from `apps/core`) exits 0 with no findings.
- [ ] AC8: `go test ./internal/... -coverprofile=coverage.out` (from `apps/core`) exits 0, and `go tool cover -func=coverage.out` reports non-zero coverage for `jwt_tenant_interceptor.go` with every function in it above 60%.
- [ ] AC9: `pnpm nx run core:test` (from the repository root) exits 0 — the full hermetic Go suite, which is the bar that catches an interceptor change breaking something outside `internal/server`.
- [ ] AC10: End-to-end — with the live dev stack up per `## Prerequisites`, a `GET /api/v1/discovery/ranked` through the gateway with a valid Core bearer returns a non-`UNAUTHENTICATED` outcome, and the same request without a bearer still returns `UNAUTHENTICATED`. Paste the request, the status, and the Core-side log line showing the tenant. If the stack is unreachable, this AC is recorded `DEFERRED` with an `## AC waivers` row naming the missing path (see the STOP LINE).

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
(pending — AC1..AC9 are the executable bars; paste each command's exit code and output summary here)
```

## Files touched (TKT-106s)

| File | Description | Commit SHA |
| --- | --- | --- |
| `docs/tickets/TKT-273-grpc-jwt-claims-tenant-interceptor.md` | This ticket — cut as `draft` | (cut — pending) |
| `docs/tickets/README.md` | Index row opened for TKT-273 | (cut — pending) |
| `apps/core/internal/server/jwt_tenant_interceptor.go` | NEW — the gRPC JWT tenant interceptor (planned) | (pending) |
| `apps/core/internal/server/jwt_tenant_interceptor_test.go` | NEW — its tests (planned) | (pending) |
| `apps/core/internal/server/server.go` | Chain wiring at `server.go:825-827` + constructor call site in `RunWithDeps` (planned) | (pending) |
| `docs/tickets/TKT-106s-grpc-jwt-claims-tenant-interceptor.md` | **Supersedes the TKT-273 row above** (append-only: that row is left standing as the record of the cut, not edited). Same file, renamed via `git mv` on the user directive "should be under 106"; content unchanged except the `Parent ticket:` header line, the decision-log row recording the re-cut, and this table's heading | content `c71328eee8642459fc10c2f4117784414d16b90e`; rename (pending — lands with this row) |
| `docs/tickets/README.md` | **Supersedes the TKT-273 index row above.** The row was removed from the bottom of the index and re-created inside the TKT-106 family block, immediately after the TKT-106r row, with id `TKT-106s` and the new filename | cut `c71328eee8642459fc10c2f4117784414d16b90e`; relocation (pending — lands with this row) |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | project-manager | Ticket cut + index row opened (PM lane, no code gates run) | `docs/tickets/TKT-273-grpc-jwt-claims-tenant-interceptor.md` created `draft`; evidence chain re-verified against the tree at cut time |
| 2026-10-19 | project-manager | RE-CUT as TKT-106s on user directive "should be under 106" (PM lane, no code gates run; supersedes the cut row above for id/placement only — status stays `draft`, content unchanged) | `git mv` to `docs/tickets/TKT-106s-grpc-jwt-claims-tenant-interceptor.md`; `Parent ticket:` header line added; index row relocated from the index tail into the TKT-106 family block immediately after TKT-106r; decision-log row appended recording the directive, its reasoning, and the rejected standalone-TKT-273 alternative |
| (pending) | (pending) | QA gate: `<scoped suite command>` | (pending) |
| (pending) | (pending) | Static gate: `go vet ./...` | (pending) |
| (pending) | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | (pending) |
| (pending) | (team lead) | Close verdict + commits: `<full SHA> <subject>` | (pending) |

## Risks / open questions

1. **Enrollment-path regression is the central risk, and it is larger than it first looks.** A blanket "every unary RPC requires a JWT" interceptor breaks the OPAQUE enrollment calls (Signal → Core `GetRecord` / `PutRecord`, registered at `server.go:907`), which authenticate with opaque credentials, not a JWT — **and** `grpc.health.v1.Health` (`server.go:831`), which is the mesh liveness probe on the same server and carries no bearer at all. The ticket's chosen mechanism (Decision log, row 4) is an enforced-method set with descriptor-derived coverage; the implementer must not widen it to a blanket rule, and AC4 is the regression bar that catches it.
2. **`ValidateConfig` sourcing on the gRPC side is unpinned — open, for the implementer to decide with evidence.** Verified so far: `newAuthService` (`apps/core/internal/server/server.go:400-467`) builds `Validate` from `CSPRNG_JWT_AUDIENCE` + `CSPRNG_JWT_SECRET` via `authz.KeyFuncForSecrets`, deliberately leaves `ExpectedIssuer` EMPTY because the issuer allowlist is "the single enforcement point" (`server.go:414-418`), and the Fiber path consumes exactly four values — `authSvc.Validate`, `authSvc.CoreIssuers`, `authSvc.IsDenied`, `repo` (`server.go:769-774`). Both the `jwtConfig` (`:769`) and the gRPC server (`:821`) are inside the same `RunWithDeps` function, so those values are already in scope. **Open question: which of the four does the gRPC interceptor consume — in particular, is the denylist fast path and the issuer allowlist part of the gRPC contract, or is `Validate` alone sufficient?** The implementer records the answer as a dated decision-log row with the reasoning; it is not pre-decided here.
3. **Role resolution differs by side — open, and it has security weight.** The Fiber path applies a two-source rule (JWT claim OR membership-repo lookup) with B1-admin as ground truth (`middleware.go:261-306`), and the comment is explicit that the B1 flag handed to RLS is "never the raw JWT claim alone" (`middleware.go:317-320`). The gRPC interceptor CAN do the repo lookup — `tenantDir` is already built from `bunDBHandle` at `server.go:817-820`, and `repo` is in scope in `RunWithDeps`. **Open question: claim-only, or claim + repo lookup?** Claim-only is simpler and matches what `ValidateClaims` already enforces; the repo lookup is stronger but adds a DB round-trip to every search call and a failure mode (repo down → what?). Whichever is chosen, the reasoning must be recorded, and the `isB1Admin` value handed to `db.WithTenantContext` must not become weaker than the HTTP path's.
4. **The Retrieve/Search contract asymmetry should be recorded so a third RPC does not repeat it.** `SemanticRetrieval/Retrieve` sets its own authz context inline (`semantic_retrieval_grpc.go:270`) and works; `Search` does not and does not. Once this ticket's interceptor covers the service, that inline set becomes redundant — recorded as a follow-up (backend lane), deliberately OUT of scope here so this bugfix does not also change `Retrieve`'s behaviour.
5. **The bearer forward from the AI hop to Core is uncommitted.** `apps/ai/src/semantic_retrieval_proxy.py:74-78, 206-219` carries the forward in the working tree, but HEAD has no `authorization` handling at all — it is another lane's in-flight slice. AC10 depends on it landing. If it has not landed by the time AC10 runs, that is the recorded reason for a `DEFERRED` waiver; it is not a reason to widen this ticket's scope.
6. **The gateway half of the evidence chain is untracked.** `apps/gateway/src/tenant-context.middleware.ts` is an untracked file and `apps/gateway/src/main.ts` is modified — TKT-129 Gateway B's slice. A reviewer at HEAD cannot see evidence items 2–3. The core-side chain (item 4 onward) is committed and is what this ticket actually fixes.
7. **Enforced-set breadth beyond `SemanticRetrieval` is open.** `csprng.tenant.v1.TenantJourneyService` (`server.go:921`) is a plausible second candidate, but whether it authenticates with a Core JWT is not established here. Out of scope unless the implementer pins it with evidence; widening it is a separate decision with its own regression surface.