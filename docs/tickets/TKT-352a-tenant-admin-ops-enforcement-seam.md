<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-352a — Tenant-admin enforcement seam (ops edge) — predicates split, session binding, slug compare, enroll relay

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); backend-lead (implementer — ops); (pending) backend-testing (testing); (pending) security (QA static); (pending) backend-lead (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-352](TKT-352-tenant-admin-enforcement-carrier-build.md) — parent tracks the close bar; this child owns the ops seam.
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) (`accepted` 2026-11-12).

## Goal

A tenant-admin session issued on the tenant origin can only reach journey operations for its own tenant: `/v1/tenants/{slug}` (and the sibling invitations/status/`/complete` routes) authorize under the D3 session-binding rule; a mismatch — or a bearer that is not the session's tenant — denies with the generic 404-style envelope (byte-identical to unknown-slug, by construction); the accept ceremony is served by ops (thin relay of Signal `StartRegistration`), never the gateway. All changes are internal to `apps/ops/AdminEdge/` + `apps/ops/TenantJourney/` and their xunit suites.

## Background / context

ADR-041 pins at Context line 29: the ops edge for `/v1/tenants/{slug}` at HEAD authorizes a live session for any tenant but carries no tenant binding to core; core consequently denies at `journeySession()`. The three rows this child closes: (1) the origin/operation-family predicates split (`IsBootstrapJourney` → origin-scoped), (2) structured `tenant_id` on the session entry + ops slug↔tenant compare with the generic denial when the compare fails, (3) the `MapError` generic-404 envelope (paired with the predicates-split ticket in Deferred — this child is it). TKT-277d/277e shipped the rest; the splice is invasive but additive.

The enroll-relay is required by ADR-041's D13 (2026-11-11 ruling) — the admin-accept page must reach a same-origin ceremony route under `/v1/invitations/{token}/enroll/start` rather than the deleted `/api/v1/auth/enroll`; this child wires that route on ops.

## Scope

- In scope:
  - `apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs`:
    - Origin-tag the 9-route `IsBootstrapJourney` split (e.g. `IsBootstrapJourneyForOrigin(method, path, origin)`); the tenant origin denies EVERY bootstrap-journey-shaped request without executing a session check beyond the standard "no session ⇒ generic denial" semantics; the operator origin keeps the current 9-route passthrough verbatim.
    - Registration of the new relay route: `POST /v1/invitations/{token}/enroll/start` — token-authorized (token IS the capability) per the accept entry discipline, origin-scoped (tenant origin only), frame-opaque (no parsing of the request body beyond shape checks), rate-limited by the same family as the accept gate (per-IP, `ADMIN_ACCEPT_*` partition shape), inheriting the accept gate's CSRF posture (no session required; the client echoes `X-CSRF-Token`).
  - `apps/ops/AdminEdge/AdminSessionStore.cs`:
    - `AdminSessionEntry` gains structured `TenantID` + `TenantSlug` (may be empty for the operator origin — unknown slugs authorized fail-closed for tenant-origin journey calls).
  - `apps/ops/AdminEdge/AdminEdgeMiddleware.cs`:
    - `AdminAuthMiddleware`: tenant-origin journey requests with a session must call through to slug compare (see next item) BEFORE delegating to `_next`; on ANY mismatch reject with the generic 404 envelope identical to unknown-slug bytes (status, content-type, body, reason).
    - `AdminCsrfMiddleware`: same compare applies to state-changing calls (first-wins — a mismatch denies pre-domain).
  - `apps/ops/TenantJourney/TenantJourneyEndpoints.cs`:
    - Session mint site (`TenantJourneyEndpoints.cs` ~`AcceptInvitation`): stamp `TenantID` + `TenantSlug` onto the entry via `sessions.Create(...)` overload change; existing calls updated accordingly.
    - `GetTenant` / `PatchTenant` / `GetTenantStatus` / `CompleteTenant` / `RetryTenant` / `ListInvitations` / `CreateInvitation` handlers: after `Context(context)` resolve, enforce the `TenantSlug == session.TenantSlug` compare; mismatch → the same generic 404 envelope (byte-identical; the same `Fail(...)` helper instance).
    - `AcceptInvitation` response carries `tenant_id`/`tenant_slug` (additive JSON members; existing members unchanged its contract with the accept page).
  - The `opaque`-enroll relay action: sub-relayed through ops to Signal `OpaqueAuthService.StartRegistration` using `GrpcChannel.ForAddress("http://<SIGNAL_GRPC_URL>")` (same posture as `SignalProxy`); deadline 5 s; nothing in ops inspects the PAKE bytes beyond byte presence; response passthrough; any backend error collapses to one generic denial — never leaks upstream into the client.
  - `apps/ops/TenantJourney/TenantJourneyService.cs`:
    - Extend `MapError` (`:179-193`): core `PermissionDenied` / `NotFound` / `FailedPrecondition` map to the generic 404 envelope (replacing the `502 upstream_error` catch-all), `Unauthenticated` keeps `401 {"code":"invalid_or_expired","message":"Authentication failed","request_id":…}`.
  - Tests: xunit in `apps/ops/Tests/`.
- Out of scope / non-goals:
  - `ValidateBootstrapCredential`/core authorization — owned by `TKT-352b`.
  - `apps/admin/*` — owned by `TKT-352c`.
  - `apps/web` — never.
  - Durability & rate-limit persistence, the D10/D11 lane family, settings/plan ops on the contract — unchanged.

## Reproduction

At HEAD, verified 2026-11-11 (details at ADR-041 Context): accepting the invite mints the session; `GET /v1/tenants/ggwp` returns `401 {"code":"invalid_or_expired",...}` through `handleTenantJourneyError` to the browser; with a fresh ops session bound to `ggwp`, `GET /v1/tenants/OTHER_SLUG` still authorizes at the edge pre-domain and fails downstream of a Core that does not know the tenant-session → mashed error to the client. This child delivers the outcome ADR-041 pins under D3 items 1–2.

## Acceptance criteria

- [ ] AC1 — Ops `Get`/`PATCH`/`status`/`complete`/`retry`/`invitations` on a session-bound tenant whose `slug` differs from the path slug return byte-identical generic 404 (verified by at least the `GET /v1/tenants/{other}` happy path in xunit — compare to fixture bytes, not status code alone). Pass bar: `dotnet test --filter "FullyQualifiedName~TenantJourneyContract"` green with the `Mismatch_404` case(s) asserting byte equality.
- [ ] AC2 — The new origin-tagged predicate: tenant origin denies bootstrap-shaped calls (all 9 routes) with `403` (or pinned constant), operator origin allows them as at HEAD. Pass bar: two xunit cases; `BootstrapOriginScopedTests.TenantOrigin_BootstrapDenied` + `BootstrapOriginScopedTests.OperatorOrigin_BootstrapAccepted` green.
- [ ] AC3 — The accept-time session entry carries `TenantID` + `TenantSlug` (xunit asserts; also verifies existing cookie shape unchanged). Pass bar: `dotnet test --filter "FullyQualifiedName~AcceptInvitation_SeesBoundSession"` green.
- [ ] AC4 — `EnrollRelay`: `POST /v1/invitations/{token}/enroll/start` relays the start frame to Signal; the response is passthrough; backend-error → 503-shaped generic denial (not 4xx); tokenless path never exists; rate-limit reached → 429 (or the accept-gate's chosen semantics — same bytes). Pass bar: new `OpaqueRelayTests.*` cases green (≥3 cases: happy relay, backend-unavailable, wrong origin).
- [ ] AC5 — `MapError` remap: enumeration of `PermissionDenied`|`NotFound`|`FailedPrecondition` produces the generic 404 body (byte comparison with the unknown-slug fixture). Pass bar: `dotnet test --filter "FullyQualifiedName~MapError_Remap"` green (≥4 cases).
- [ ] AC6 — Denial-path audit: the slug-mismatch denial writes one row to the in-memory denial sink; verified once via `FakeDenialSink`. Pass bar: `dotnet test --filter "FullyQualifiedName~DenialAudit_SlugMismatch"` green.
- [ ] AC7 — Bootstrap operator path byte-identical: no regression in the 9-route passthrough; `Bootstrap_PostTenants_Not401`/`Bootstrap_*` stay green as-is. Pass bar: `dotnet test --filter "FullyQualifiedName~Bootstrap"` green with no renamed cases and no expected-output edits.

## Implementation details

- The slug compare anchor: session records `TenantSlug` at mint; the slug must be the `*journey-allocated*` value — same string as `AcceptInvitationResponse.TenantSlug` —never re-derived (the contract says the accept record asserts it).
- Byte-identical 404: use the same `status-name/code/envelope` fixture used for unknown-slug throughout `TenantJourneyContract.cs` — compare via `JsonSerializer.Serialize` of the derived status envelope with `JsonSerializerOptions(Default)` (UTF-8, no BOM) or pin the body literally; add a `==` string assert.
- Enrollment relay: returns `200` with the Signal response verbatim; on exception → `503` same-shape as the current `upstream_unavailable` envelope (reuse the same `JourneyHttpException` path and `ToEnvelope("upstream_unavailable", …)`, preserving `request_id`).
- CSRF: the relay is CSRF-governed (no pre-auth exemption); the accept page already carries `X-CSRF-Token` from `csprng.tenant.csrf` on the `POST /accept` — the same pattern binds here (client changes in `TKT-352c`).
- `IsBootstrapJourney`: delete nothing; add an origin-segmented overload; the origin-scope needs the `AdminSurfaceOrigin?` already resolved at `InvokeAsync`/`AdminAuthMiddleware` and at CSRF — thread it through the predicate signature.

## Plan

1. Cut this child; promotion pre-flight (2 read-only lanes: backend-lead + security, every AC pass bar mechanically run).
2. Implement; child-lane commit under `Refs: TKT-352a`.
3. Promote to `done` after ACs green; parent table updated in the same commit.
4. Venue soak: token-acceptance path run (mint fresh invite, accept, expect 200 from `/v1/tenants/ggwp` — full per-per-ticket bond to `TKT-352`).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Tenant-session binding carries the slug (not re-resolved per request) | One trusted read at mint is simpler than any re-resolution path and matches the invariant that the accept response carries the slug; the alternative adds a second RPC the ADR explicitly avoids | Re-resolve slug every call (rejected: double cost per call, new failure class) |
| 2026-11-12 | Byte-identical 404 body as the mismatch answer | The no-oracle rule is pinned in ADR-041 for exactly this shape; byte equality is the only assertion that proves it mechanically | Status-code-only assert (rejected: leaks timing/format differences) |
| 2026-11-12 | `IsBootstrapJourney` split by origin, not by dropping the operator passthrough | The operator origin is the operator perimeter and carries its own authorized credential flow; the tenant origin has no business honoring a bootstrap bearer — the split preserves operator behavior at total fidelity while sealing the tenant perimeter | Dropping the passthrough everywhere (rejected: breaks the B1 wizard's blessed path) |
| 2026-11-12 | Enroll relay = thin ops passthrough, no body parsing beyond byte length | Opaque discipline mirrors the rest of the accept surface; ops's charter is boundary validation, never PAKE | ops owns OPAQUE verifier code (rejected: duplicated/misplaced authority; core-side never needs to see PAKE bytes either) |

## Files touched

(filled on landing: `apps/ops/AdminEdge/{AdminEdgeApplicationBuilderExtensions.cs, AdminEdgeMiddleware.cs, AdminSessionStore.cs, …}`, `apps/ops/TenantJourney/{TenantJourneyEndpoints.cs, TenantJourneyService.cs}`, `apps/ops/Tests/{OpaqueRelayTests.cs, TenantJourneyContract.cs, BootstrapOriginScopedTests.cs, …}`, `docs/tickets/TKT-352a-tenant-admin-ops-enforcement-seam.md`)

## Verification

To be filled on landing. Minimum: targeted run bars per AC; full suite exit 0.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | Promotion pre-flight owed before dispatch; child of TKT-352. |
