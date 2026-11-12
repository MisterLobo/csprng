<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-352b — Core-side tenant-assertion authorization path (D3 item 3) — membership check

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); backend-lead (implementer, with core owner); (pending) backend-testing (testing); (pending) security (QA static); (pending) backend-lead (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-352](TKT-352-tenant-admin-enforcement-carrier-build.md).
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) (`accepted` 2026-11-12).

## Goal

Core journey RPCs — `GetTenant`/`PatchTenant`/`GetTenantStatus`/`CompleteTenant`/`RetryTenant`/`ListInvitations`/`CreateInvitation` — authorize on a scoped assertion mint (session-bound), never on a bootstrap credential presented as a workaround, and confirm membership in the tenant addressed by the slug before any domain operation runs. The verifier is `authz.ValidateTenantSession` (this ticket), alongside `ValidateBootstrapCredential`; the assertion rides gRPC metadata (`authorization`).

## Background / context

ADR-041 pins core-half: "core must independently confirm that the authenticated identity belongs to the tenant addressed by the request". Today the same RPCs validate `ValidateBootstrapCredential` only — the assertion is therefore either falls back denied (`ValidateBootstrapCredential`'s happy path is `tenant-bootstrap` audience; anything else fails) or the accepted path must widen. This ticket widens the verifier to the tenant-assertion path with a membership check; the hop mint happens at the ops seam (TKT-352a) and rides ops→core gRPC.

`journeySession()` on the core side reads `authorization` from incoming gRPC metadata (`journey_grpc.go:270-288`) — this ticket replaces its internal flavor selection (principal shape of the trusted assertion) with the tenant-assertion validator; the `BootstrapSession` return type stays the same shape (reusing purpose/roles would be ambiguous; this ticket introduces `authz.TenantSession`).

## Scope

- In scope:
  - `apps/core/internal/authz/tenant_session.go` (new): `ValidateTenantSession(tok string, cfg TenantSessionConfig, reg *BootstrapRegistry) (*TenantSession, error)` — purpose pin `csprng.tenant-admin`; audience `tenant-admin-journey`; issuer allowlist (env, defaults logged); claims:
    - `tid` — the asserted tenant id;
    - `sub` — the anchor UUID;
    - `tenant_slug` — the asserted slug (bound at mint, readable but only via the assertion, never from the slug path);
    - `role` — bound role (`b2.org_admin`/`b2.org_member`);
    - `exp` — minutes-lived (operator overridable via env, default 5 minutes).
  - The `BootstrapRegistry` registry gains `MarkTenantSessionUsed(jti string, exp int64)`-style TTL-bound entries (in-memory) for hot verification; the DB-backed registry seed (`public.bootstrap_sessions`) is touched **only** through the existing mint path in `cmd/admin mint-bootstrap` / `MintBootstrapCredential`.
    - Rationale: the mint for tenant assertions does not persist across restarts at HEAD; cores must verify short assertions even after restart. The registry in the mint path (in-memory) is sufficient; the DB-backed table is not consulted on every validate when the token is unforgeable (HS256/RS256 verifier, short TTL).
    - The implementer chooses: reuse `BootstrapRegistry` or a parallel `TenantSessionRegistry`; both choices recorded in `## Decision log` (trade-off: a shared registry needs a second purpose space or per-entry purpose blind-tag check; a parallel registry wastes no code paths but adds a table).
  - `apps/core/internal/server/journey_grpc.go`:
    - `journeySession(ctx)` becomes dispatch: try `authz.ValidateTenantSession` when present; on failure fall back to `ValidateBootstrapCredential` (the B1 wizard stays working). On fallback failure: `codes.Unauthenticated` (unchanged).
    - The journey RPCs `GetTenant`, `PatchTenant`, `GetTenantStatus`, `CompleteTenant`, `RetryTenant`, `ListInvitations`, `CreateInvitation` now assert `(tenant_slug == asserted tenant_slug)` post-decode before calling `s.Svc.*`; mismatch → `PermissionDenied` (`codes.PermissionDenied`) — the ops seam maps that to the generic 404 already.
  - `GetTenant` shape change: fetch tenant by slug, read `tenant_id`, then verify `TenantSession.TenantID == row tenant_id` AND membership row for `(anchor_user_id, tenant_id)` with `role` in `{b2.org_admin, b2.org_member}`; fail closed on any lookup error.
  - Tests: xunit-compatible table in `apps/core/internal/server/tenant_session_test.go` — fresh assertion accepted; wrong `tid`, wrong slug, wrong role, expired, revoked (registry), mis-purpose → denial each mapped to `PermissionDenied`/`codes.Unauthenticated` per-channel.
- Out of scope / non-goals:
  - ops-side integration — `TKT-352a`.
  - Any change to the bootstrap path's semantics for operator wizard callers.
  - `apps/web` — never.
  - Persisting tenant sessions beyond mint/TTL (registry is hot + in-memory; persistence is out-of-scope → exactly one kind of state).

## Reproduction

At HEAD — ADR-041 Context: the accepted tenant session in `auth` context resolves `tenant_slug` at the OPS edge correctly, but `journeySession` verifies only `BootstrapCredential`; the same 200 path against core denies with `Unauthenticated`. This ticket is the core half the ADR pins.

## Acceptance criteria

- [ ] AC1 — `ValidateTenantSession` accepted on a freshly-minted tag; wrong `tid` denies. Pass bar: new test `TenantSessionVerifier_FreshAccepted_MismatchDenied` (or the shipped tag) green.
- [ ] AC2 — Revoked session (registry revocation) denies subsequent calls (beyond TTL). Pass bar: `TenantSessionVerifier_RevokedDenied` test green.
- [ ] AC3 — Expired session denies. Pass bar: same suite case with exp in the past green.
- [ ] AC4 — Assertion for tenant `ggwp` does not authorize `GET /v1/tenants/other`. Pass bar: `Test_GetTenant_OtherTenantSlug_Denied` green.
- [ ] AC5 — Bootstrap fall-through unchanged: existing `Bootstrap_PostTenants_Not401` suite green — no expected-output edits, renamed cases count stays 11. Pass bar: `dotnet test --filter "FullyQualifiedName~Bootstrap"` green.
- [ ] AC6 — Membership lookup fail-closed: a mocked lookup error produces `codes.Unavailable` → ops `MapError` → `502`; a missing membership row produces `PermissionDenied` → `404`. Pass bar: two test cases green.

## Implementation details

- The mint: at the ops seam (TKT-352a), mint `opaque_tokens`-style bytes? — no: a JWT signed with `MintBootstrapCredential`'s own config family (subject = `AnchorID`, purpose `"csprng.tenant-admin"`, aud = `"tenant-admin-journey"`), iss from env `CSPRNG_TENANT_ADMIN_ISSUER` (allowlist on core: exactly one issuer, defaults the same env value on both sides).
- `ValidateTenantSession` placement: `apps/core/internal/authz/tenant_session.go`, package `authz`, public API; reuses `mintBootstrapVerifier`/`bootstrapTransitKeyFamily` where shapes permit.
- Expiry: `AuthSessionTTL` config family; default 5 minutes; core and ops env `CSPRNG_TENANT_ADMIN_TTL_SECONDS` read from both; either mismatched → `UNAUTHENTICATED` at validate (fail closed).
- 45-char test substrate: `TenantSessionTestConfig` fixture in `internal/authz/testdata` — purpose config, key material, fixture clock fixed to a deterministic time.
- Enable the exact same `s5split_test`/`Table` style; do not invent a new harness.

## Plan

1. Cut this child; promotion pre-flight (backend-lead + security read-only lanes).
2. Implement min validator + dispatch; tests green.
3. Promote to done; template minute.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Tenant assertion family reuses the bootstrap-verifier family with re-pinned purpose/aud | Already proven at HEAD; one key family to rotate; the task pins the class, not the mechanism; lowest novelty on the critical path | A second key family (rejected: splits rotation decisions between two pretend-untouched libraries for no gain) |
| 2026-11-12 | Fall back to `ValidateBootstrapCredential` on absent tenant assertion | The B1 wizard depends on this exact path during its lifetime; removal breaks it with no benefit; preserving it keeps the posture untouched | Strip bootstrap fallback (rejected: destroys the operator path; scope explosion) |
| 2026-11-12 | Membership rows store role as b2.org_admin/b2.org_member | The AcceptInvitation store records these; tie the verifier to what core itself wrote (single authority, single row check) | Trusting issuer-asserted role without a row read (rejected: a revoked b2.org_admin would still pass; the row is the authority) |

## Files touched

(filled on landing: `apps/core/internal/authz/{tenant_session.go, bootstrap.go}` , `apps/core/internal/server/{journey_grpc.go, tenant_session_test.go}` (if in scope) …)

## Verification

To be filled on landing. Minimum: detector promotion (verifier rejects stale calls), suite exit 0.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | Child of TKT-352; dispatch after TKT-352a lands its session-binding spec. |
