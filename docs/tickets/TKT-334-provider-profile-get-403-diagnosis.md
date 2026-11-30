<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Provider profile GET 403 diagnosis (TKT-331i follow-up)

- **Type:** bugfix
- **Priority:** P2
- **Tags:** provider-journey, authz, diagnosis
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** backend-dev (implementer); backend-qa (testing); backend-lead (QA code review + close)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

Diagnose the reported profile GET 403 that persists after TKT-331i
(commit `134cd6e90`) threaded `x-enroll-audience: independent`
through the wizard enroll for SaveProviderProfile, and pin the GET
legs with a covering carrier test. Scope is the GET path only:
gateway profile controller → provider-journey service → Core
`GetProviderProfile` → `authorize()` + `jwt_tenant_interceptor`
enforced set + `TestProfileCarrier`. Onboarding, tenant-journey,
and TKT-125 are out of scope and untouched.

## Scope

- In scope: diagnose the GET 403 on the `GetProviderProfile` path; pin the GET legs in `TestProfileCarrier`; record repro + root cause + `file:line` in this ticket.
- Out of scope / non-goals: JWT role derivation at login mint and enrollment replay semantics (onboarding lane's half — the root-cause fix lands there, verifiable against this ticket's covering test); tenant-journey; TKT-125 family (never reopened).

| Interface | This ticket | Owner |
| --------- | ----------- | ----- |
| `GetProviderProfile` gateway→Core path | Diagnose + pin GET legs | this ticket |
| JWT role derivation at login mint (`DeriveTenancy` / login channel) | Does not own | onboarding lane (root-cause fix lives there) |
| Enrollment replay semantics (`ensureTenantIdentityTx`) | Does not own | onboarding lane |

## Implementation details

- New test: `TestProfileCarrier_GetWizardRoleLegs` in
  `apps/core/internal/providerjourney/profile_carrier_test.go`,
  package `providerjourney`, following the sibling
  `TestProfileCarrier_WizardRoleLegs` shape exactly: same
  `carrierSvc` helper, `ctxFor` contexts, `require` assertions.
- Leg 1: `SaveProviderProfile` with
  `ctxFor("tenant-a", "user-1", authz.RoleIndependent)` seeds the
  profile; `GetProviderProfile` with the same context returns the
  seeded `DisplayName`.
- Leg 2: `GetProviderProfile` with
  `ctxFor("tenant-a", "user-2", authz.RoleConsumer)` returns
  `codes.PermissionDenied` with message `"provider role required"`.
- No production code, proto, schema, or gateway change. No new
  interfaces, events, or wire shapes.

## Reproduction

**Live (2026-11-09, dev stack web :3000 / gateway :3001 / Core :50051):**

- `GET http://localhost:3001/api/v1/provider/profile`
  headers `x-request-id: repro-get-403-1`, no `Authorization` →
  `401 {"code":"invalid_or_expired",...}` (gateway `AuthMiddleware`,
  `auth.middleware.ts:202`).
- Same request with `Authorization: Bearer garbage` →
  `401 invalid_or_expired` (same).
- `GET http://localhost:3000/api/provider-journey/provider/profile`
  (web proxy, no session cookie) → `401 invalid_or_expired`
  (`route.ts:151`).
- With the user's session JWT (sub = wizard enrollee):
  `GET /api/v1/provider/profile`,
  `Authorization: Bearer <core JWT>`, no `x-enroll-audience`,
  no tenant headers (tenancy is claim-derived) → HTTP `403`
  `permission_denied` (gateway envelope). The JWT's `roles[]`
  contains no provider-side role (`c.provider` / `c.independent`).

**Carrier-level (exact, hermetic):** `GetProviderProfile` with a
`TenantContext` carrying `roles=[c.consumer]` returns gRPC
`PermissionDenied "provider role required"` — the single code the
gateway maps to 403 (`provider-journey.service.ts:182-187`).
With `roles=[c.independent]` it returns the profile.

## Root cause

The GET path code is correct and symmetric with PUT at every hop:

- Gateway `ProviderProfileController.getProfile`
  (`provider-profile.controller.ts:50-57`) → service
  `getProfile` → `forward('GetProviderProfile', {}, ctx)`
  (`provider-journey.service.ts:381-383`) → backend
  `getProviderProfile` (`backends.ts:712-726`) → Core
  `GetProviderProfile` (`profile_carrier.go:47-64`) →
  `authorize()` (`service.go:164-187`), which denies
  `PermissionDenied "provider role required"` when
  `TenantContext.Roles` has no provider-side role
  (`matrix.go:76-77`).
- `GetProviderProfile` IS in the JWT-claims enforced set
  (`jwt_tenant_interceptor.go:204`, pinned by
  `TestEnforcedSetCoversEachService` len=20 and
  `TestProviderJourneyEnforcedSet`), so the interceptor attaches
  the claim-derived `TenantContext` — it only ever emits
  `Unauthenticated` (→ 401), never 403.
- The gateway `AuthMiddleware` emits 401, never 403.
- Therefore the sole 403 producer on this path is
  `authorize()` — i.e. the presented JWT carries
  consumer-shaped `roles[]`. The enroll-audience fix
  (`134cd6e90`) only affects what ENROLLMENT writes; the JWT the
  GET presents was minted by the login exchange, whose role
  derivation does not surface the independent grant in the
  caller's tenancy (or the account's stored membership still
  replays the pre-fix consumer grant). Either mechanism sits in
  login-mint role derivation / enrollment replay — onboarding-owned,
  explicitly out of this ticket's scope. No relaxation of
  `authorize()` is made here (that would admit any consumer to a
  provider profile).

**Fix (this ticket):** none on production code — none is correct
within scope. The covering test pins both GET legs so the
onboarding-lane fix can be verified against them.

## Plan

1. Add `TestProfileCarrier_GetWizardRoleLegs`
   (`apps/core/internal/providerjourney/profile_carrier_test.go`)
   pinning independent-GET-ok / consumer-GET-denied.
2. Re-run carrier + enforced-set suites and the gateway profile
   forwarder spec.
3. Record repro + root cause here; hand the role-derivation fix
   to the onboarding lane.

## Acceptance criteria

- [x] AC1 `go test ./internal/providerjourney/ -run TestProfileCarrier -v -count=1` → exit 0, `TestProfileCarrier_GetWizardRoleLegs` PASS
- [x] AC2 `go test ./internal/server/ -run 'TestEnforcedSetCoversEachService|TestProviderJourneyEnforcedSet' -count=1` → exit 0
- [x] AC3 `npx jest src/provider-journey/provider-profile.controller.spec.ts` (apps/gateway) → 2 PASS, 0 FAIL
- [x] AC4 `go vet ./apps/core/internal/providerjourney/` → exit 0
- [x] AC5 `node scripts/gate-doc-integrity.mjs --quiet` → REGRESSION=0
- [x] AC6 This ticket records the exact repro (request, status, headers, JWT sub/roles) and root cause with `file:line`

## Decision log

| Date | Decision | Reasoning |
| ---- | -------- | --------- |
| 2026-11-09 | No production code change in this ticket | The GET path is verified correct hop-by-hop (see Root cause); the defect is in JWT role derivation at login mint, owned by the onboarding lane and out of this ticket's scope. Relaxing `authorize()` to admit consumers was rejected: any consumer could then read a provider profile. Threading `x-enroll-audience` to the profile controller was rejected: Core's profile carrier never reads that metadata (only enrollment does, `enrollment_wiring.go:403`), so it would be a dead header. |
| 2026-11-09 | Covering test extends the carrier suite, not the gateway spec | `TestProfileCarrier_WizardRoleLegs` pinned Save only; the GET legs were unpinned, which is how a GET-only regression could ship undetected. The gateway forwarder spec already pins the GET forward shape (2 PASS). |

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | backend-dev | AC1–AC4 executed green (see Verification below); AC5 run before commit | in-progress; testing/QA/closer pending |
| 2026-11-09 | backend-lead | QA-stage code review (test-only slice, 0 production lines — narrow path; review of `TestProfileCarrier_GetWizardRoleLegs` per close brief) + AC1–AC6 re-verified; commit `34122fe92` | grade A — A: follows sibling `TestProfileCarrier_WizardRoleLegs` shape exactly (carrierSvc, ctxFor, require); B: smallest possible change, no production code, no authorize() relaxation, no dead header; C: pins the deny leg (consumer → PermissionDenied "provider role required") so the fix cannot be faked by widening access; D: N/A test-only — no production mode touched, suite runs infra-free; E: deterministic, both legs pinned, behaviour asserted (DisplayName returned / PermissionDenied code); F: diagnosis + pin delivered, scope boundaries honored (onboarding-owned root cause handed to TKT-335, verified by its covering test); G: go vet exit 0, gofmt clean; staticcheck SA1019 single hit is pre-existing in untouched `provider_embeddings_writer.go:187` (follow-up, not this slice). Preconditions: slice committed under `Refs: TKT-334` (34122fe92), toolchain re-run green. Close verdict: ACCEPT, 100% ACs ticked. |

## Verification

- `go test ./internal/providerjourney/ -run TestProfileCarrier -v -count=1` (apps/core) → 5 PASS incl. new `TestProfileCarrier_GetWizardRoleLegs`
- `go test ./internal/providerjourney/ ./internal/server/ -run 'TestProfileCarrier|TestProviderProfile|TestEnforcedSet|TestProviderJourneyEnforcedSet' -count=1` → ok both packages
- `npx jest src/provider-journey/provider-profile.controller.spec.ts` (apps/gateway) → 2 PASS
- `go vet ./internal/providerjourney/` → exit 0; `gofmt -l internal/providerjourney/` → clean

## Files touched (TKT-334)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-334-provider-profile-get-403-diagnosis.md` | This ticket | 34122fe92 |
| `docs/tickets/README.md` | Index row | 34122fe92 |
| `apps/core/internal/providerjourney/profile_carrier_test.go` | `TestProfileCarrier_GetWizardRoleLegs` | 34122fe92 |
| `docs/sessions/2026-11-09.md` | Session section appended | 34122fe92 |
