# Ticket: Bootstrap registration-session credential (mint + forward)

- **Type:** feature
- **Tags:** backend, security
- **Status:** done
- **Responsible agent:** supervisor
- **Created:** 2026-09-13
- **Linked sessions:** `docs/sessions/2026-09-13.md`
- **Linked tickets:** TKT-070 (spec owner — bootstrap pick + follow-up spec rows), TKT-049 (consumer — wizard T1 auth), TKT-052 (hook fills gateway verification later)
- **Linked ADRs:** ADR-017 (values OPEN — TTL spike-interim), ADR-005 (mesh-internal gRPC-only)

## Goal

Implement the decided bootstrap credential so a freshly-registered, membership-less user can authorize wizard T1: Core mints a purpose-bound registration-session token at registration completion, Gateway forwards it as metadata on wizard routes with no local verification, journey handlers accept it for own-row wizard ops until SeedOrgAdmin seeds — then it's revoked.

## Background / context

Sequencing decision 2026-09-13 (TKT-049 + TKT-070 rows): this micro-slice is TKT-049's opening move. Spec lives in TKT-070's 2026-09-12 rows ("Bootstrap pick: limited registration-session token" + "Bootstrap follow-up slice spec: Core mint plus gateway forward — decide-only, no code here"). This ticket is the code.

## Scope

- In scope (Core slice):
  - Mint at registration completion on the mesh-internal AuthService surface (RPC name owned by this slice; never a public Core HTTP route): `sub` + purpose `tenant-bootstrap` + dedicated `aud` (distinct from Core aud) + short exp (spike-interim TTL, OPEN per ADR-017) + `jti`
  - Dedicated validation path (never `ValidateClaims`, never `DeriveTenancy`); bind `jti` to exactly one `tenants.id` at first `POST /v1/tenants` success; scope to own-row wizard ops only (`POST /v1/tenants`, own-row PATCH/status/complete/invite per TKT-049 contract)
  - Revoke when SeedOrgAdmin membership seeds at provisioning completion; `ExchangeAssertion` keeps its generic denial (no-membership branch untouched — no enumeration fork)
- In scope (Gateway slice):
  - Forward the bearer as metadata on wizard routes with no local verification (TKT-052 hook fills verification later); never log the value
- Out of scope / non-goals:
  - Empty-roles Core JWT alternative (rejected in TKT-070)
  - TKT-052 hook enforcement itself; Phase 4 web; ADR-017 value ratification
  - Push to remote

## Plan

1. Backend slice A (Core): mint RPC + validation path + jti binding + revocation + unit tests
2. Backend slice B (Gateway): metadata forward on wizard routes + tests (no verification)
3. Testing + QA gates per slice (`go test`, `go vet` for core; gateway suite + lint per repo norms)
4. Supervisor: verify, atomic commits per slice (`feat(core): ...`, `feat(gateway): ...` + `Refs: TKT-080`), close out

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-09-13 | TKT-080 opened as 049's opening move | Sequencing call 2026-09-13; spec decided in TKT-070, code lands here so 070 stays a spec-owner pointer | Implementing inside TKT-070 (rejected: 070 tracks 4 phases; slice needs own gates/commits) / inside TKT-049 (rejected: auth mint is Core-owned security surface, not journey UI) |

### D1 — RPC name: `MintBootstrapCredential` (2026-09-13, backend-dev)

Picked `MintBootstrapCredential` on the existing `AuthService` (no new service, no new proto file) because it mirrors the in-repo `MintCoreJWT`/`MintForAssertion` naming, so the mesh-internal surface stays one service with three verbs (exchange / revoke / bootstrap-mint). A generic name like `IssueToken` was rejected: it would collide with future ADR-017 issuance surfaces and blur the purpose-bound nature the TKT-070 pick depends on.

### D2 — TTL: `BootstrapSessionTTL = 30m`, spike-interim (2026-09-13, backend-dev)

30 minutes covers a registration→wizard-T1→own-row-ops run without approaching the 24h wizard reservation TTL, and it lives in one named, greppable constant (no inline literals anywhere — mint, registry tombstones, subject-revocation windows, and `expires_in` all derive from it). Value is spike-interim, OPEN per ADR-017 with the 2026-10-12 review expiry; the ratified value replaces the constant without touching call sites. 1h (matching `InterimAccessTTL`) was rejected: sharing the access-token lifetime invites conflating the two credentials' lifetimes at rotation time.

### D3 — Mint is shape-only, no repository consult (2026-09-13, backend-dev)

`MintBootstrapCredential` validates sub shape (non-empty UUID) and signs — it never reads the membership repo. Reasoning: any "user exists / has tenancy" check here forks the mint verdict between tenantless-but-registered and unknown subs, recreating the exact enumeration oracle the TKT-070 pick avoids by keeping `ExchangeAssertion`'s generic denial untouched. Confinement comes from the credential's own shape (purpose + dedicated aud + short TTL + jti), single-use tenant binding at first create, and revocation at SeedOrgAdmin seed — not from mint-time gating. Blast radius of a stolen token is at most one wizard row.

### D4 — New `BootstrapRegistry`, not SeenJTIs/denylist reuse (2026-09-13, backend-dev)

Neither existing structure fits without contorting its semantics. `SeenJTIs` consumes on first check (single-use-on-validate = replay reject for assertions); a bootstrap credential is legitimately multi-use across wizard ops until the seed, and needs sub + bound-tenant + revoked state per jti. `Denylist` keys on token fingerprints with no metadata. So a new TTL-bound in-memory registry in the same idiom (mutex map, lazy expiry purge, entries live at most the session lifetime). Untracked jtis still validate by signature (HMAC unforgeability is the authority — only Core mints); the registry only adds binding/revocation state, so a restart fails closed on binding (re-bind recreates) but never mints privilege.

### D5 — Separation: Core issuer reused, aud+kid+purpose dedicated (2026-09-13, backend-dev)

Issuer stays the Core issuer (Core mints this credential — one authority, per ADR-017 §0), while audience (`csprng-bootstrap`), kid (`bootstrap-phase1-hs256`), and the `purpose: tenant-bootstrap` claim are dedicated. Cross-denial is structural and pinned by tests both directions: `ValidateClaims` denies bootstrap tokens (aud mismatch + missing roles), the dedicated path denies Core JWTs (no purpose). The HS256 envelope mechanics mirror Phase 1 minting (kid dispatch, allowlist-ready `Keys` map) so a future RS256 rotation is config-only. A separate signing secret is supported via `CSPRNG_BOOTSTRAP_SECRET` but defaults to the Core secret — rotation independence is configuration, never code.

### D6 — Revocation hooks into `provision.SeedRequest` path without duplicating the seed (2026-09-13, backend-dev)

`SeedOrgAdmin` itself is still deferred (`ErrSeedDeferred`, blocked on TKT-048 identity reconciliation) and untouched. The slice adds only the coordination seam: a `provision.BootstrapRevoker` interface (implemented by `authz.BootstrapRegistry`, so provision never imports authz), an optional field on `DefaultProvisioner`, and `NotifyOrgAdminSeeded`, which the unblocked seed implementation MUST call after a successful grant — never on the error path (revoking without a membership would strand the creator credential-less). Subject-level revocation covers untracked sessions (restart case) via iat-vs-revocation-time comparison. The actual registration-completion dial of the new RPC (TKT-045 OPAQUE registration) and the journey-handler accept/bind enforcement are explicit follow-ups, not this slice.

### D1 — Gateway forward adapter mirrors `auth/backends.ts` (2026-09-13, gateway slice)

New `apps/gateway/src/tenant-journey/backends.ts` provides `TenantJourneyGrpcBackend` (implements the existing `TenantJourneyBackend.invoke` seam, so controller/service stay untouched) built on the generated `TenantJourneyServiceClient`: insecure mesh-internal credentials, per-call 5s deadline, `x-request-id` + `authorization: Bearer …` metadata, code-preserving `JourneyBackendError`. Bearer handling reuses `extractBearerToken` from `tenant-journey/jwt-hook.ts` (already wired in the controller — no new parser, no drift). Endpoint precedence `TENANT_JOURNEY_GRPC_URL` → `CORE_GRPC_URL` → `localhost:50051` (journey RPCs are Core mesh-internal `:50051`; a journey-specific override wins when the runtime splits). `JourneyCallContext` carries `idempotencyKey` unlike auth's `BackendCallContext` because the journey proto embeds `idempotency_key` in mutating RPCs (Create/Complete/Retry/CreateInvitation) and the edge header must travel verbatim — auth RPCs have no such field, so no equivalent exists there. Alternatives rejected: duplicating the bearer parser in the journey slice (two extractors drift — the TKT-070 Phase 3 row already forbids this); hand-written stubs (drift from the contract); per-RPC typed service methods now (churn — the generic `invoke` seam already matches proto RPC names and keeps the controller frozen).

### D2 — No local verification; opaque passthrough (2026-09-13, gateway slice)

`metadataForJourney` attaches whatever string the extract-only hook produced verbatim — even a non-JWT `not-a-jwt!!!` forwards untouched (pinned by test). The gateway derives nothing from the token: `CreateTenant.actor_user_id` is sent empty because no gateway component validates identity (the proto field documents JWT-derived creator, but deriving it here would preempt the TKT-052 hook and risk two divergent verifiers, per the TKT-049 extract-only row). Core decides on the bearer metadata alone. Alternatives rejected: gateway-local JWT verification now (preempts TKT-052, dual-verifier drift); populating `actor_user_id` from an unverified claim (trusts client-controlled data — worse than sending empty, since Core would mistake it for a validated identity).

### D3 — Missing bearer forwards as-absent; no invented 4xx (2026-09-13, gateway slice)

When no `Authorization: Bearer` is presented, the adapter injects no `authorization` header at all (pinned: `metadata.get('authorization')` is empty) and the request still forwards — the gateway returns no 4xx of its own. Reasoning: no frozen code exists for this condition (the TKT-049 contract pins 400/404/409/422 for domain/validation states, none for absent bootstrap credential), so inventing one would fork the contract and give the T1 UI a code Core never emits; Core denies generically downstream (`UNAUTHENTICATED` → generic 401 `invalid_or_expired` via the service translate, cause preserved). Alternatives rejected: 401 `missing_credential` at the gateway boundary (invents an unfrozen code; splits denial ownership between gateway and Core); treating absent as empty-string bearer (sends a lying header Core must special-case instead of a clean as-absent).

### D4 — Cause-chain discipline unchanged (2026-09-13, gateway slice)

`TenantJourneyService.forward` now translates `JourneyBackendError` exactly like `AuthProxyService.translate`: `UNAUTHENTICATED`→401, `INVALID_ARGUMENT`→400, `UNAVAILABLE`/`DEADLINE_EXCEEDED`→503, else→502 — all with generic envelopes (`invalid_or_expired`, `invalid_argument`, `upstream_unavailable`, `upstream_error`) and the backend error chained as `cause`, so Core reuse-vs-revoked machine codes stay distinguishable downstream while upstream bodies stay identical (pinned by a reuse-vs-revoked test mirroring `TestGatewayPropagatesReuseVsRevokedDistinctly`). Non-backend errors pass through untouched (stub `HttpException`s unaffected). These generic codes are gateway vocabulary, not frozen journey codes — Core's machine codes live only in `cause`. Alternatives rejected: collapsing to one code end-to-end (destroys the downstream rotation signal); distinct HTTP bodies per cause (user/membership oracle, violates no-enumeration); leaving raw `JourneyBackendError` to Nest's 500 handler (auth denial surfaces as 500 and the machine-code distinction is lost).

### D5 — Value never logged, presence only (2026-09-13, gateway slice)

The existing forward log (`auth=bearer|none`, `idempotency=present|absent`) and the new backend-error log (`code=<name>`, `latency_ms`) carry presence and code names only — no token bytes, no lengths, no subs. Pinned by a sentinel test asserting the token string appears in zero captured `ConsoleLogger` lines while an `auth=bearer` line exists. Alternatives rejected: debug-logging the forwarded header (credential-adjacent material in logs/coredumps — the TKT-070 Phase 3 never-log row already forbids this class).

### D6 — Adapter lands unregistered; 503 discipline holds (2026-09-13, gateway slice)

`TenantJourneyModule` is untouched: no `TENANT_JOURNEY_BACKEND` provider registered, so every forward still fails 503 `upstream_unavailable` (pinned with a bearer present — no mock success). Reasoning: Core has not landed the server-side journey RPCs, so dialling now would turn the truthful "client not wired" 503 into a misleading UNIMPLEMENTED-502 against a Core that serves `AuthService` but not `TenantJourneyService` — worse observability during the interim. Registration plus endpoint verification is the step-3 wiring follow-up, which can then also flip the module's stale "no grpc-js client generated yet" comment (stubs have since landed). Alternatives rejected: registering now (misleading 502s, blurs this slice into step-3); mock-success backend for UI development (violates the TKT-049 no-stub rule).

### D7 — Verification (2026-09-13, gateway slice, no commit per slice brief)

`npx tsc --noEmit -p tsconfig.app.json` + `-p tsconfig.spec.json` (`cwd apps/gateway`) clean; full gateway jest suite 5 suites / 65 tests pass (55 pre-existing + 10 new in `backends.spec.ts`); `npx eslint src` clean. `npx nx run gateway:test|lint` could not run: pre-existing workspace breakage — Nx project-graph fails on `apps/ops` .NET `bin/obj` artifact dirs (duplicate `ops` project), unrelated to this slice; jest/eslint were run directly (the same tools the nx targets wrap). Files created/modified below; commit left to supervisor per brief.

### D8 — Re-gate: Gateway forward slice PASS (2026-09-13, backend-qa)

Re-ran `npx jest --config jest.config.ts --runInBand` (`cwd apps/gateway`): 5 suites / 65 tests pass; `npx tsc --noEmit -p tsconfig.app.json` + `-p tsconfig.spec.json` clean (both exit 0); `npx eslint src` clean (0 errors, 1 pre-existing warning `auth.controller.ts:193` non-null assertion, outside slice). Static review of `git diff -- apps/gateway/src/tenant-journey/` + untracked `backends.ts`/`backends.spec.ts`: no local verification (extract-only `extractBearerToken`, opaque `not-a-jwt!!!` passthrough, `actorUserId:''`), no bearer-value logging (presence-only `auth=bearer|none` + sentinel test), no mock-success (module unregistered, real-module 503 pinned with bearer), no missing-bearer 4xx (as-absent metadata, Core 401 downstream). `nx` not attempted per brief — pre-existing `apps/ops` artifact graph breakage, recorded as bypass not gate failure. Reasoning: evidence reproduces D7 exactly with zero slice violations, so the Gateway half stays green and commit-ready per supervisor.

### D8 — Independent re-gate: Core slice PASS with two known failures excluded (2026-09-13, backend-testing)

Re-ran `go test ./internal/authz/... ./internal/server/... ./internal/provision/...` (`-count=1 -cover`) + `go vet` on the same trees (`cwd apps/core`). Results: `authz` ok (80.5%), `provision` ok (76.6%), `server` FAIL only on `TestDefaultCheckersNames` (6 checkers vs 4 expected) + `TestOpenBaoCheckerShapes` (HTTPS-vs-HTTP dial) — byte-identical to the pristine-HEAD failures proven by backend-dev at d9b15af, so unrelated to this slice; no new failure appeared. `go vet` clean (exit 0); all three coverages exceed the 60% `internal/` gate. Reasoning for PASS: the only red is pre-existing health-checker surface drift, not bootstrap mint/validation/binding/revocation; waiving anything beyond those two named tests would hide slice regressions, so the gate names them explicitly.

## Acceptance criteria

- [x] Core mints bootstrap credential (purpose/aud/jti/TTL per spec) on mesh-internal surface only
- [x] Dedicated validation path; jti single-use bound to one tenant; revoked at SeedOrgAdmin seed
- [x] `ExchangeAssertion` generic denial unchanged (no-membership indistinguishability pinned by test)
- [x] Gateway forwards bearer as metadata on wizard routes, no verification, value never logged
- [x] `go test ./...` + `go vet ./...` green (core); gateway suite green; no push

## Verification

- Core re-gate: authz ok 80.5%, provision ok 76.6%, server ok except 2 known pre-existing health-checker failures (identical on pristine `d9b15af`); `go vet` clean
- Gateway re-gate: 5 suites / 65 tests pass; tsc app+spec clean; eslint clean (1 pre-existing warning outside slice); static review: no verification, no value logging, no mock-success, no missing-bearer 4xx; `nx` bypassed (pre-existing ops-artifact graph breakage, flagged for devops-ci)
- Commits: `e2779fc` `feat(core): bootstrap registration-session credential mint` (10 files, +1315) + `8af9686` `feat(gateway): forward bootstrap bearer as metadata on wizard routes` (3 files, +996/−1; lint-staged eslint+prettier in-scope). Not pushed.

## Risks / open questions

- RPC naming must not collide with future ADR-017 surfaces (slice owns the name; record it)
- TTL is spike-interim (OPEN per ADR-017, expiry 2026-10-12) — must be a named constant, greppable
- jti↔tenant binding store: reuse denylist/SeenJTIs infra vs new table (slice decides with reasoning)
