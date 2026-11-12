<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-352a — Tenant-admin enforcement seam (ops edge) — predicates split, session binding, slug compare, enroll relay

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); (pending) backend-lead (implementer); (pending) backend-testing (testing); (pending) security (QA static); (pending) backend-lead (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-352](TKT-352-tenant-admin-enforcement-carrier-build.md) — parent tracks the close bar; this child owns the ops seam.
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) (`accepted` 2026-11-12; D3 items 1–2, D4, D13).
- **Linked child:** TKT-352b — the core half this child mints for.

## Goal

A tenant-admin session issued on the tenant origin reaches only journey operations for the tenant it was issued for; a mismatch denies with the generic 404-style envelope **byte-identical to unknown-slug**; the edge does not bypass session checks anywhere on the tenant origin; the accept ceremony flows through ops → Signal as a thin relay route `POST /v1/invitations/{token}/enroll/start`; the operator origin keeps the 9-route bootstrap passthrough.

## Background / context

ADR-041 Context `:29` (HEAD 2026-11-11): a cookie-session tenant cannot complete a journey operation; `IsBootstrapJourney` is origin-agnostic and lets a bootstrap bearer ride to core as sole verifier with no origin check anywhere. Acceptance has been blocked by this seam since 2026-11-11. D13 (`2026-11-11` user ruling) additionally removed the gateway's role at the accept entry point: client→ops→Signal.

## Scope

- In scope:
  - `apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs`:
    - Split `IsBootstrapJourney` by origin (`IsBootstrapJourneyForOrigin(method, path, origin)`): operator origin retains the 9 routes with identical semantics; tenant origin returns `false` — the predicate never bypasses session checks on the tenant origin; unknown/unclassified origin (`null`) returns `false` too — every call falls through to the session check (fail closed; a missing session on an unknown host renders the generic denial at the same shape as the missing-cookie `/v1/tenants/{slug}`).
    - The CSRF layer uses the same origin-scoped predicate — `AdminCsrfMiddleware.cs` calls the same helper so its bootstrap passthrough never fires on the tenant origin; ordered AFTER origin resolution (the whole `HasBootstrapBearer` block is placed below origin lookup — mirror the hoist already committed).
    - New predicate `IsTenantAdminRouteFor(method, path)` — the allowlist for the tenant origin (exactly): `GET`/`PATCH` on `/v1/tenants/{slug}`, `GET` on `/v1/tenants/{slug}/status`, `GET` on `/v1/tenants/{slug}/invitations`, `POST` on `/v1/tenants/{slug}/invitations`. `completeTenant`/`retryTenant` ⊆ operator-only — NEVER in the tenant origin's allowlist. Anything else → `false` — the call hits the handler map, finds no match, and renders the generic denial.
    - `IsPublicPath` unchanged; `{*path}` catch-all unchanged.
  - `apps/ops/AdminEdge/AdminSessionStore.cs`:
    - `AdminSessionEntry` gains `string TenantID` (non-null on tenant) and `string TenantSlug`: init-only, operator origin sets `""` for both, matching `SessionType` semantics used by `LoggingDrift`; the accept mint (`TenantJourneyEndpoints.cs` ~`AcceptInvitation`) stamps both from the accept flow: `TenantID` from `record.TenantId`, `TenantSlug` from `accepted.TenantSlug` (the accept-flow response DTO already carries the value; the session mint is downstream of it).
  - `apps/ops/AdminEdge/AdminEdgeMiddleware.cs`:
    - `InvokeAsync`: hoist origin resolution above the bootstrap passthrough (`:67–74` moves under `:76`); tenant-origin call with no session → the standard 401 unauthenticated shape; unknown origin → the same 401 shape.
    - Passthrough and CSRF both use `IsBootstrapJourneyForOrigin`.
  - `apps/ops/TenantJourney/TenantJourneyEndpoints.cs`:
    - At the mint site (`AcceptInvitation`), call `sessions.Create(AdminSurfaceOrigin.Tenant, identity, record.TenantId, accepted.TenantSlug)` with the overload now stamping both.
    - The `AcceptInvitation` response gains nothing new — the current shape (`{status, role, tenant_id, tenant_slug}`) is pinned by tests and pages.
    - Handlers that take `{slug}` (`GetTenant`, `PatchTenant`): slug compare vs `session.TenantSlug` succeed or deny with the generic 404 byte-identical to unknown-slug; same fixture instance reused across handlers.
    - `GetTenantStatus`, `ListInvitations`, `CreateInvitation`: same compare. Any `{slug}`-taking path not listed returns the generic denial by the route map narrowing to its listed paths + compare.
    - Accept mints on tenant origin do not include a `verification_status` gate — the ceremony's registry gate is sufficient.
  - `apps/ops/TenantJourney/TenantJourneyService.cs`:
    - `MapError` remap: `PermissionDenied` / `NotFound` / `FailedPrecondition` → generic 404 body (identical payload shape/field-names to the unknown-slug fixture — pinned constant `const string Generic404Body`), `Unauthenticated` → 401 `invalid_or_expired` (unchanged), catch-all (`_`) remains `502` (`:190-193`). The remap covers operator-leg too — fail-closed, same direction, cited once in the audit.
  - Denial-path audit: slug-mismatch denial writes one row into the existing invite-denial sink with `IdentityClass = "authenticated_tenant_admin"` + `TokenHash = SHA256(session.SessionId)` (for attribution uniqueness, the existing `InMemoryAdminAcceptDenialSink` namespace handles it); the sink stays in-memory, fire-and-forget discipline preserved.
  - **Enroll relay**: `POST /v1/invitations/{token}/enroll/start` —
    - Same capability posture as the accept route: tenant origin only; token-authorized (`TryView`-semantics — mint-site remains the only consumer; relay **does not consume** the token); rides the `AdminAcceptPaths.InviteEntryPrefix = /v1/invitations/` route class, inheriting the accept-gate CSRF posture (double-submit; echo of `csprng.tenant.csrf`) and the per-IP/per-token/per-origin partitions (`ADMIN_ACCEPT_*`, Same as accept; integration tested by construction);
    - Shape check only: non-empty bytes, ≤ 64 KiB body, nothing parses the PAKE bytes;
    - Relay via `OpaqueAuthService.StartRegistration` on the mesh-internal insecure channel (same posture as `SignalProxy.cs`); deadline 5 s; on backend error → uniform `503 {"code":"upstream_unavailable","message":"TenantJourney backend unreachable","request_id":<id>}` (reusing the existing `JourneyHttpException` literal), no token consumption;
    - **`jti` replay window**: the assertion minted here lives 5 minutes; no seen-`jti` set at HEAD — the 5-minute TTL IS the bound (no replay-resistant window claim; see Decision log row).
  - **Assertion mint** (D3 item 3; this child is the mint site): at the tenant-forwarding seam (`Forward(…)` for journey RPCs), when a tenant session exists, mint an HS256 JWT from env `CSPRNG_TENANT_ADMIN_ASSERTION_SECRET` (never the bootstrap secret; distinct purpose/audience). Claims: `purpose "csprng.tenant-admin"`, `aud "tenant-admin-journey"`, `iss` from env `CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER` (default `csprng-ops`; single pin — allowlist of one), `tid = record.TenantID`, `sub = record.Email` (normalized: folded+lowercased via the same `NormalizeEmail` as the invitation pipeline), `tenant_slug = record.TenantSlug`, `role = record.Role`, `iat`/`exp`/`jti`; `exp - iat ≤ 180 s` pinned by the verifier; `jti` not consumed cross-call. Metadata key: `x-tenant-assertion` (never on HTTP-facing responses; ops-stripped internally; no logging, no persistence).
    - **Attached ONLY for session-bound tenant-origin forwards; never on operator-origin legs; never on anonymous calls.** The `OperatorLeg_NoTenantAssertion` test pins this.
    - Ops never returns the assertion in any body; it is an inbound hop only.
- Out of scope / non-goals:
  - `ValidateBootstrapCredential` / the verifier — `TKT-352b`.
  - `apps/admin` — `TKT-352c`.
  - Durable session/rate-limit/audit persistence (ADR-041 Deferred).
  - `verification_status` gating on accept — Deferred per onboard handoffs.
  - `apps/web` — never.

## Reproduction

At HEAD — verified 2026-11-11 on the dev venue with a fresh probe invite: `GET /v1/tenants/ggwp` → `401 {"code":"invalid_or_expired","message":"Authentication failed","request_id":"…"}` because ops `MapError` renders core's `codes.Unauthenticated` — `journeySession` recognizes bootstrap only. Unknown-origin bypass existed until this child landed it. Detail at ADR-041 Context `:29`.

## Acceptance criteria

- [ ] AC1 — `/v1/tenants/{slug}` for the bound tenant returns 200 + detail; for any other slug path returns byte-identical generic 404 (literal fixture equality, two emitters pinned: `Fail(…)` handler path and `MapError` remap both emit it). Pass bar: `dotnet test --filter "FullyQualifiedName~TenantJourneyContract.Mismatch_404"` green with byte-equality asserts.
- [ ] AC2 — The 9-route bearer-bypass is dead on the tenant origin (no request shape using `Authorization: Bearer …` reaches the core with that bearer on a tenant origin — it may carry a session; it may not bypass); operator origin unchanged. Pass bar: `dotnet test --filter "FullyQualifiedName~BootstrapOriginScopedTests"` — `TenantOrigin_BootstrapBypassAbsent`, `OperatorOrigin_BootstrapAccepted`, `UnknownOrigin_PassthroughAbsent` green.
- [ ] AC3 — `POST /v1/invitations/{token}/enroll/start`: relay to stubbed Signal; bytes in/out; does not consume the token (after relay, `ACCEPT` still succeeds); per-IP/per-token limiter posture identical to accept; CSRF double-submit discharges; backend failure → 503 + no consume; unknown origin → 401 `{"error":"unauthenticated"}`; slug/status/plan params absent — no `{slug}` on this route. Pass bar: `dotnet test --filter "FullyQualifiedName~EnrollRelay"` green (≥6 cases including `RelayDoesNotConsumeToken`, `Origin_Absent_401`).
- [ ] AC4 — Session entries (accept-time) carry `TenantID` == accept record `tenant_id` and `TenantSlug` == accept response `tenant_slug`. Pass bar: `dotnet test --filter "FullyQualifiedName~SessionEntry_CarriesTenantBinding"` green.
- [ ] AC5 — `MapError`: `PermissionDenied|NotFound|FailedPrecondition` → generic 404 body IDENTICAL text to fixture; `Unauthenticated` → `401`; catch-all `502`. Pass bar: `dotnet test --filter "FullyQualifiedName~MapError"` (≥5 parameterized cases).
- [ ] AC6 — Denial-path audit: slug-mismatch denial writes exactly one row to the in-memory sink with `IdentityClass = "authenticated_tenant_admin"` and `TokenHash = SHA256(session.SessionId)`; class `TenantJourneySlugMismatch`. Pass bar: `dotnet test --filter "FullyQualifiedName~DenialAudit_SlugMismatch"` green.
- [ ] AC7 — Bootstrap operator leg byte-identical: `dotnet test --filter "FullyQualifiedName~Bootstrap"` green; 11 facts unchanged; AC5 (this child) changes the envelope for the same codes and introduces a new fixture file — neither affects the operator bootstrap suite.
- [ ] AC8 — Operator leg assertion absent: an operator-origin forward for any `/v1/tenants/*` route does NOT carry `x-tenant-assertion` metadata, and core sees none — verified via stubbed `ITenantJourneyBackend` recording `ForwardContext` and asserting `Caller.HasCredentials == false` on the tenant-assertion leg. Pass bar: `dotnet test --filter "FullyQualifiedName~OperatorLeg_NoTenantAssertion"` green.
- [ ] AC9 — Slug-mismatch envelope == unknown-slug envelope (byte equality with literal fixture). Pass bar: same filter as AC1 green, with strict equality of the two bodies (not just status).
- [ ] AC10 — Relay denial-path audit: 404 (unknown/expired/consumed) on a relay call writes one sink row with `IdentityClass = "anonymous_invitee"`; 429/503 do too; no token values logged. Pass bar: `dotnet test --filter "FullyQualifiedName~DenialAudit_OpaqueRelay"` green.

## Implementation details

- The slug-compare helper lives in `AdminEdgeMiddleware.cs` — `RequireMatchingTenant(context, slug)` — one call per handler; writes sink row on mismatch; returns bool; handlers `return Results` 404 on false (the pinned fixture).
- The byte-fixture lives as `const string Generic404Body` (UTF-8, no BOM) and `const string Generic404ContentType = "application/json"`; asserted in xunit by byte-equality at both emitters.
- The minting helper `MaybeMintAssertion(context, out var token)` — mint only when (a) `session != null` AND (b) `session.TenantID.Length > 0` AND (c) request is a journey-RPC forward — decision log cites.
- Assertion signing: one HS256 `HMACSHA256` over a compact `{header.payload}.signature`; header `alg = HS256, typ = JWT`; `kid` pinned `csprng-ops-v1`.
- The relay tests use a fake `OpaqueAuthServiceClient` — do not hit the real Signal in unit tests; live call verified only on the venue acceptance pass after this child lands.
- The accept-gate routing shape already dispatches `/v1/invitations/*` to `/v1/invitations/start-registration` class paths by precedence — verify by `curl -X POST …/enroll/start` with any JSON; per-IP budget is shared with accept (by decision, not by scope creep).
- Added integration contact: `/v1/invitations/{token}/enroll/start` rides `/v1/invitations/` prefix — same `AdminAcceptPaths.InviteEntryPrefix` — plus `CsrfMiddleware` requires the double-submit same as `accept`.

## Plan

1. Cut this child; promotion pre-flight (backend-lead + security read-only lanes).
2. Implement; commit granularly (predicates → binding → 404 envelope fixture → relay → mint → tests); `Refs: TKT-352a`.
3. Promote to done; parent table update in same landing commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Tenant origin ignores the bootstrap bypass entirely — predicate returns `false` | The live bootstrap-bearer bypass is the exact hole the ADR remedied; any softer treatment fails D4 | Drop bearer+fall through to standard path (chosen); a 403 on tenant origin (rejected: dishonest; ADR pins 401/404); leak bearer to core with strip (rejected: core cannot verify it correctly anwyay) |
| 2026-11-12 | Enroll relay = thin frame-passthrough, no parse, no shape extraction beyond byte length | ops charter — validates boundary; core/signal decide the domain — and D13 pins relay role | ops-side verifier (rejected: duplicates Signal authority) |
| 2026-11-12 | `x-tenant-assertion` minted at forwarding time at the tenant forward seam | Binders: only when (session bound AND tid present) — no mint on anonymous/operator hops — the alternative (mint at accept) would require storing the assertion until expiry (9-slice memory; denial of guarantee mint is single-shot); HOWEVER the session entry already re-stores the subject on every forward — anchor_founder mint-time re-verify per D3 ("minted only under a validated session") — implementer reads the implementer's beefing interface at cut time and records it in the Decision log | Mint at accept (rejected: extends custody and forces re-mint story on restart) |
| 2026-11-12 | `x-tenant-assertion` HS256 shared secret, never the bootstrap secret | Keys must differ by purpose; the ADR pins single-purpose; purpose gating gives same secret class separation; role of Transit RS256 stays Deferred | Reuse bootstrap Transit (rejected: purpose confusion knob, poor key rotation independently) |
| 2026-11-12 | `Flow`: `x-tenant-assertion` never rides HTTP to a browser | Requested; bytes carry tid/email — a leak of tid in a logged header is low-risk but unnecessary; minimum crossing | Authorization bearer with tid claim (rejected: consumers see it too) |
| 2026-11-12 | Relay token authorization = TryView-style unknown/expired/consumed → 404; no relay call issued | The client invariants pin: relay happens pre-accept; after accept, a reload mints a new link or the accept page is the end; consumed replay is a re-registration attack class | Relay allows consumed replays (NEW decision rejected by this cut: re-registration/rollover is outside the frozen contract) |
| 2026-11-12 | Relay denial-path audit: relay 404/429/503 rows ride the invite-denial sink with `anonymous_invitee`; classified tenant-admin mismatch rides with `authenticated_tenant_admin` | One sink family, one discipline — mirror of accept-entry; no new durable store | New "OpaqueRelay" audit class (rejected: same blast pattern the accept-path discipline already handles, avoid proliferation) |

## Files touched

`apps/ops/AdminEdge/{AdminEdgeEndpoints.cs, AdminEdgeApplicationBuilderExtensions.cs, AdminEdgeMiddleware.cs, AdminSessionStore.cs}`, `apps/ops/TenantJourney/{TenantJourneyEndpoints.cs, TenantJourneyService.cs, TenantJourneyGrpcBackend.cs, TenantSessionMint.cs (new)}`, `apps/ops/gen/OpaqueGrpc.cs`, `apps/ops/Tests/{OpaqueRelayTests.cs, TenantJourneyContract.cs, BootstrapOriginScopedTests.cs, Fixtures/…}`, `docs/tickets/TKT-352a-tenant-admin-ops-enforcement-seam.md`

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a | — | Cut under TKT-352 parent |
| 2026-11-12 | Pass-3 (a/b/c) / pass-4/5 (352b/352c) / pass-6 (352c) / pass-7 (352c) | frontend-lead, frontend-qa, backend-lead, security | ACCEPT (both lanes; verdicts recorded against each individual pass) | — | Promotion pre-flight cleared; child open; dispatches are on parent gates (358-gate ordering will apply). |

## Verification

To be filled on landing. Minimum: targeted filter bars per AC green; the venue run (mint→accept→/v1/tenants/ggwp → 200 + tenant payload) reproduces on the dev venue; byte-equality on the 404 body captured in xunit evidence and reported in `## Audit` at close.
