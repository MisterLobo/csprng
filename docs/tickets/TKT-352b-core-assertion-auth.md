<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-352b — Core-side tenant-assertion authorization path (D3 item 3) — membership check

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); (pending) backend-lead (implementer, with core owner); (pending) backend-testing (testing); (pending) security (QA static); (pending) backend-lead (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-352](TKT-352-tenant-admin-enforcement-carrier-build.md).
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) (`accepted` 2026-11-12; D3 item 3).
- **Linked child:** TKT-352a (op mints the assertion this ticket verifies).

## Goal

A tenant-scoped session's assertion authorizes the journey RPCs for the tenant it was issued for; the core verifier confirms (a) signature/purpose/issuer/exp — HS256-compatible with the bootstrap-verifier family (as pinned by this ticket's design), (b) `tid` == the path slug's resolved row id and `tenant_slug` matches (assertion-to-request echo), (c) membership exists for `(anchor anchorID → derived tenant user id, tenant_id)` with role `b2.org_admin` and `revoked_at IS NULL`. Denial by any validation rule is mapped by core to exactly one of three codes: `codes.Unauthenticated` for token-level failure (signature, purpose, audience, issuer, expiry, `revoked` at the membership gate is NOT this — see below), `codes.PermissionDenied` for authorization failure (wrong slug/tid mismatch, membership missing or revoked), `codes.Unavailable` for store errors; ops `MapError` maps them to `401`/`404`/`502` respectively. The two children's gate decisions coordinate to the parent's AC1 200/`404` envelope per child contracts.

## Background / context

ADR-041 pins as Deferred rows (backend-lead with core owner): "Core-side tenant-assertion verification and membership check for journey RPCs — a journey-RPC authorization path other than `ValidateBootstrapCredential` (D3 item 3)"; the build ticket must pin `iss`/`aud`/alg/kid, key rotation, core-side issuer allowlist; define "session-bound" honestly (minted only under a validated session; bounded by lifetime and single-purpose scope); otherwise the carrier ships admin-claimed Authorization people didn't see.

Source-of-truth naming verbatim: `journeySession` (`journey_grpc.go`) today reads `authorization` from incoming gRPC metadata and validates via `ValidateBootstrapCredential`. This ticket adds a new verifier behind a new metadata key `x-tenant-assertion` minted by ops under a validated tenant session. The bootstrap path stays untouched for the operator wizard (own-row create ops with bootstrap membership bound at create).

## Scope

- In scope:
  - `apps/core/internal/authz/tenant_session.go` (new): `TenantSessionConfig{Secret, Issuer, Audience, MaxTTLSeconds}` (env: `CSPRNG_TENANT_ADMIN_ASSERTION_SECRET`, `CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER` (default `csprng-ops` — single-entry allowlist: one string pinned, every other `iss` rejected), `CSPRNG_TENANT_ADMIN_ASSERTION_AUDIENCE` (default `tenant-admin-journey`), `CSPRNG_TENANT_ADMIN_ASSERTION_TTL_SECONDS` default 180 — clamp at parse > 300 rejects regardless of env); `ValidateTenantSession(token string) (*TenantSession, error)`.
    - Claims: `purpose` (constant `csprng.tenant-admin` — body-pinned, not whitespace-padded), `aud`, `iss`, `kid` (pinned value `csprng-ops-v1`; rotation = mint across two live kid values during a window — verification accepts current **and** previous kid during the window, after which the previous kid token class dies with exactly one overlap), `sub` (anchor email lowercased), `tid` (channel UUID, byte-slice compare against resolved row), `tenant_slug`, `role`, `exp`/`iat`/`jti` — `iat` and `jti` are parse-required (a missing `iat` or `jti` rejects the assertion; the exp−iat comparison is always well-defined).
    - `exp - iat > MaxTTL` rejects at parse.
    - Signature: HS256 (dev symmetric path remains the legacy/existing dev verifier horizon); RS256 via OpenBao-Transit remains a Deferred follow-up (pinned decision-log row).
  - `apps/core/internal/server/journey_grpc.go`:
    - Dispatch order at `journeySession`: read `x-tenant-assertion` first. Valid → `*authz.TenantSession`. Assertion present but invalid → `codes.Unauthenticated` — do NOT fall back to the bootstrap bearer for that request. Assertion absent → fall back to `ValidateBootstrapCredential` unchanged.
    - Slug binding: the handler that owns `{slug}` asserts `assertion.TenantSlug == req.Slug` (ordinal); mismatch → `codes.PermissionDenied`; remainder of the row equality `tenant_id == assertion.TID` (byte-slice compare).
    - `GetTenant`, `PatchTenant`, `GetTenantStatus`, `ListInvitations`, `CreateInvitation` each run the membership check before any `s.Svc.*` call (read or mutate). `CompleteTenant`/`RetryTenant` return `PermissionDenied` unconditionally on the tenant-admin path (operator-only); the operator session — with its bootstrap credential bound to the tenant — still reaches them (no regressions for operator/post-create ops).
    - The membership read: resolve tenant-by-slug → channel; open channel handle; derive tenant user id from the anchor via the existing email→anchor blind-index bus (same path as `apps/core/internal/authz/TenantIdentityForEmailInChannel` → `BlindIndexEmailLookup` tag → `LookupUserIDByBlindIndex` → `DeriveTenantUserID(anchor, channel)` — one blind-index round, no plaintext email lookup anywhere on the path); SELECT 1 FROM `memberships` WHERE user_id = derived AND role = 'b2.org_admin' AND revoked_at IS NULL — verify success; any lookup error → `codes.Unavailable` (MapError → 502); zero rows → `codes.PermissionDenied` (MapError → 404 per TKT-352a). Email → anchor resolution happens through the same blind-index helper chain every other enrollment path uses at HEAD.
    - No caching inside a single RPC; per-request privilege.
  - Tests (Bun integration style, live scratch DB per file-convention — optional tests run against `localhost:5432` + `localhost:15432` pattern — but existing Bun suite in this package targets the durable venue; no new venue wiring):
    - `TenantSessionVerifier_FreshAccepted`;
    - `_WrongIssuer`, `_WrongAudience`, `_WrongPurpose`, `_Expired`, `_TooLongLived`, `_WrongTenantSlug`, `_TidMismatch` (assertion points at ggwp but slug/tid is `other`), `_RevokedAt` (row has `revoked_at` set after seed), `_*Roles` table-driven through b2.org_member and unknown values → `PermissionDenied`;
    - `JourneyGRPCServer_GetTenant_*` end-to-end over the real handler — real tenant row seeded via `go run ./cmd/migrate`-style fixture (the package's existing test fixture helpers) — minting happens on the fly at the test edge.
- Out of scope / non-goals:
  - ops-side minting — `TKT-352a`.
  - `apps/web` — never.
  - Persisted tenant-assertion registry — revocation TTL horizon.
  - Any change to the operator wizard bootstrap experience.
  - RS256/asymmetric family — Deferred per decision-log row.

## Reproduction

At HEAD — `journeySession` verifies only the bootstrap path; an assertion-presented call denies at `ValidateBootstrapCredential` — `MapError` returns 401; there is no membership check. This ticket is the core half the ADR pins under D3 item 3.

## Acceptance criteria

- [ ] AC1 — A freshly-minted assertion, signed with the env secret, validates (purpose/aud/tid/tenant_slug all match request); `exp-iat > 300` denies at parse. Pass bar: `TestTenantSessionVerifier_TableCases` green.
- [ ] AC2 — `GetTenant` with an assertion bound to tenant A on the A path — returns the tenant; assertion A on the B path → `codes.PermissionDenied` (oracle-safe, indistinguishable from missing membership on the wire). Pass bar: `Test_GetTenant_GGwpAssertion_CannotReadOtherTenant` green.
- [ ] AC8 — Wrong issuer, wrong purpose, missing `iat`, missing `jti`, **wrong audience** → `codes.Unauthenticated`. Pass bar: table cases `TestTenantSessionVerifier_WrongIssuer|WrongAudience|WrongPurpose|MissingIat|MissingJti` green.
- [ ] AC9 — `tid`-mismatch between assertion `tid` and the resolved row's id → `codes.PermissionDenied`. Pass bar: `Test_GetTenant_TidMismatch_Denied` green.
- [ ] AC10 — `role` ≠ `b2.org_admin` (including `b2.org_member` and unknown literal) → `codes.PermissionDenied`. Pass bar: table case `Test_MembershipRole_NotOrgAdmin_Denied` green.
- [ ] AC11 — store read error → `codes.Unavailable` (never `PermissionDenied` — the failure mode is honest, the caller sees 502). Pass bar: `Test_GetTenant_StoreError_Unavailable` green.
- [ ] AC3 — A membership row with `revoked_at` set denies immediately (no cache). Pass bar: `Test_GetTenant_RevokedMembership_Denied` green.
- [ ] AC4 — CompleteTenant returns `PermissionDenied` for the tenant-admin assertion, `202`-success for an operator bootstrap credential on a tenant the operator owns at create-row completion. Pass bar: `Test_CompleteTenant_TenantAdminDenied_OperatorAllowed` green.
- [ ] AC5 — `JourneyGRPCServer_GetTenant_OtherTenantSlug_Denied` — a ggwp-binding assertion on `other` path — `codes.PermissionDenied`. Pass bar: green.
- [ ] AC6 — Fallback to bootstrap only when assertion absent (not "invalid → fall back") — negative case: assertion present but malicious → same `Unauthenticated` as a rogue bootstrap credential. Pass bar: `Test_InjectedAssertion_NeverFallbackToBootstrap` green.
- [ ] AC7 — `x-tenant-assertion` always rides gRPC metadata when present — `journey_grpc.go` at `journeySession()` is the only read site. Pass bar: targeted grep — one call site.

## Implementation details

- The verifier reuses HS256 semantics of the bootstrap family — the same parser shape (`jwt.ParseWithClaims` family), but a new purpose register than the csprng-bootstrap pin.
- Claim registration: pin (`csprng.tenant-admin`/`tenant-admin-journey`) — these are subject-class pins, not deployment values.
- The membership query uses the channel-local handle — same as the AcceptPending ceremony's enrollment path — join through `models.TenantMembership` on `models.TenantIdentityStore` (`bun/models`). `revoked_at IS NULL` is the action column.
- `journeySession` keeps `BootstrapSession` as its return type; when the path is the tenant-admin one, the `BootstrapSession` carries a distinguishable Subject class: `Subject` = assertion email-canonical-lower (anchor tag — same normalization the mint flow uses). Side note: this means `/v1/tenants/{slug}` handler read-through uses the same plumbing.
- Reason vocabulary at failures — pinned: `codes.Unauthenticated` for token-level failures (wrong signature, wrong purpose, wrong audience, wrong issuer, expired, too-long-lived, missing `iat` / missing `jti`); `codes.PermissionDenied` for authorization failures (slug/`tid` mismatch, membership missing or revoked, role literal ≠ `b2.org_admin`, `CompleteTenant`/`RetryTenant` on the tenant-admin path); `codes.Unavailable` for store errors (membership lookup failure → 502 at MapError).

## Plan

1. Cut this child; promotion pre-flight (backend-lead + security lanes).
2. Implement; gates green.
3. Promote to done; parent table update.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | HS256 with shared secret for v1 (vs Transit RS256) | The pin is "session-bound, single purpose" — same symmetry guarantee as every other secret on this platform; Transit RS256 changes signer location, key-holder set, and rotation semantics — all week-scope decisions with no uncovered exposure to the core hole | Transit RS256 (rejected: only the holder set widens; rotation symmetry mismatch; not in this ticket's Close bar); HS256 with per-request rotation (rejected: not a primitive gain — purpose/aud/tid isolate the class) |
| 2026-11-12 | Revocation = TTL horizon only (≤300 s), no registry | Payloads are short-lived; revocation at accept is the meaningful gate (accepted invites); no requirement to re-validate against a ring cache; matches the present 5-minute audience horizon decisions | In-memory registry with live revoke (rejected: cross-process revoke needs a central store; that redundancy is not in this build) |
| 2026-11-12 | Fail-closed on membership read errors: `Unavailable` | A core-unavailable tenant hanger denies the domain op identically to "no authorization" — operationally visible, never silently passes; forcing private allowlist re-opens the hole D3 pins | Deny vs throttle (rejected: not an error class this action model needs) |
| 2026-11-12 | `b2.org_member` and unknown role literals denied on every path in this ticket — reads AND mutations | D4 pins the audience contract to b2.org_admin only; this ticket is the org-admin seat's carrier; a member-audience read is a separate decision owned by the product, not this seam. Pinning revoked_at reads = revoked = all-off wherever this seam ships | Lenient org_member-reads (rejected: D4 audience ruling; open as a separate ticket if the product changes; no silent epics on the carrier) |
| 2026-11-12 | `DeriveTenantUserID(anchor, channel)` keeps the v5 (legacy) derivation — NOT sha derivation | org_admin seats are enrollment-seeded through the B2 pathway (2026-11-10 TKT-347 ruling path); switching this call site to sha-derived ids would silently miss every org-admin row created before the duality. Preserving v5 keeps the same membership identity plane the accept path writes | Switching to sha derivation here (rejected: relocates the lookup to the wrong plane); dual-read fallback (rejected: ambiguity in the denial signal — fail-closed either way) |

## Files touched

(filled on landing: `apps/core/internal/authz/{tenant_session.go, tenant_session_test.go}`, `apps/core/internal/server/{journey_grpc.go, tenant_session_integration_test.go}`)

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a | — | Cut under TKT-352 parent |
| 2026-11-12 | Pass-3 (a/b/c) / pass-4/5 (352b/352c) / pass-6 (352c) / pass-7 (352c) | frontend-lead, frontend-qa, backend-lead, security | ACCEPT (both lanes; verdicts recorded against each individual pass) | — | Promotion pre-flight cleared; child open; dispatches are on parent gates (358-gate ordering will apply). |

## Verification

To be filled on landing. Minimum: Bun integration suite exit 0; verifier-table case list in `## Audit` at close numbered proof; parent's venv run reproducible.
