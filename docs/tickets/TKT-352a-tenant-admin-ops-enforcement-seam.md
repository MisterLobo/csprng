<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-352a — Tenant-admin enforcement seam (ops edge) — predicates split, session binding, slug compare, enroll relay

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); (pending) backend-lead (implementer); (pending) backend-testing (testing); (pending) security (QA static); (pending) backend-lead (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-352](TKT-352-tenant-admin-enforcement-carrier-build.md) — parent tracks the close bar; this child owns the ops seam.
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) (`accepted` 2026-11-12; D3 items 1–2, D4, D13).
- **Linked child:** TKT-352b — the core half this child mints for.

## Goal

A tenant-admin session issued on the tenant origin reaches only journey operations for the tenant it was issued for. Origin-scoped predicates at the edge strip the bootstrap-passthrough on the tenant origin, the session entry carries `tenant_id`, `tenant_slug`, and the mask; a slug mismatch denies with the generic 404-style envelope **byte-identical to unknown-slug**; the MapError remap ships; the enroll ceremony relays through ops → Signal (thin route) per D13.

## Background / context

ADR-041 (Context `:29`, D3, D4, D13): at HEAD, a cookie-session tenant cannot complete any journey operation — core's `journeySession` verifies only bootstrap credentials; bootstrap-bearer bypass on the tenant origin is live (`IsBootstrapJourney` at `AdminEdgeApplicationBuilderExtensions.cs:197-250` is origin-agnostic); slug binding on the ops session entry does not exist (`AdminSessionEntry` has no `TenantID`/`TenantSlug`). TKT-277g/TKT-277e shipped the pages; the acceptance has been blocked by exactly this seam since 2026-11-11.

The ADR's Enforcement surfaces bullet and D4 pin: `IsBootstrapJourney` must not match on the tenant origin for tenant-admin operations; allowlist violations (`completeTenant`/`retryTenant`) must deny; `tenant-admin-calls-never-send-authorization` will be enforced client-side (TKT-352c); the 404 mismatch body must be byte-identical to unknown-slug (D3 item 3, no-oracle).

The D13 ruling retired the gateway carrier entirely: the accept ceremony moves client→ops→signal, ops is relay-only. This ticket lands the relay.

## Scope

- In scope:
  - `apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs`:
    - Split `IsBootstrapJourney` by origin (`IsBootstrapJourneyForOrigin(method, path, origin)`); origin `Tenant` ⇒ always `false` (no bootstrap bypass at all on tenant origin; the predicate's Post/PATCH/GET logic dies there — call falls through to the session check). Operator origin: predicate unchanged (all 9 routes, unchanged semantics).
    - New public predicate: `IsTenantAdminRouteFor(method, path)` — the allowlist for the tenant origin (exactly): `getTenant`, `patchTenant` (`GET`/`PATCH` on `/v1/tenants/{slug}`), `getStatus`, `getTenantStatus` (`GET /v1/tenants/{slug}/status`), `listInvitations` (`GET/invitations`), `createInvitation` (`POST/invitations`). `completeTenant`/`retryTenant` ⊆ operator-only — NOT in the tenant origin's allowlist. Anything outside → `false`.
    - Tenant-origin handling: journey calls on the tenant origin pass the session check; bootstrap-bearer present with no session → generic denial (not 401, not a 4xx-distinct-code — the same HTTP shape as unknown calls on missing cookie matches; pin: `StatusCodes.Status401Unauthorized`, `{"error":"unauthenticated"}` per `AdminEdgeMiddleware.cs:76`). Unknown/unclassified origin ⇒ passthrough NEVER applies (the call carries no identity; the session check fires for it — a missing session renders the same generic denial).
  - `apps/ops/AdminEdge/AdminSessionStore.cs`:
    - `AdminSessionEntry` gains **structured** `TenantID` (string, non-null on tenant) and `TenantSlug` (string); operator sessions leave them empty; the mint site (`TenantJourneyEndpoints.AcceptInvitation`) stamps them from the accept record (record already carries `TenantID` + `TenantSlug` — see `AdminInviteTokenStoreAdapter.cs:111`, `AcceptInvitationResponse` at the accept site echo at HEAD).
  - `apps/ops/AdminEdge/AdminEdgeMiddleware.cs`:
    - `InvokeAsync`: origin resolved `:76` earlier than the passthrough ordering — hoist the origin resolution above the bootstrap passthrough哖; tenant origin: passthrough is dead code (predicate returns false); CSRF `ResolveSession` unchanged; session-bound slug-compare step (see next) gates the request after presence is established.
  - `apps/ops/TenantJourney/TenantJourneyEndpoints.cs`:
    - Add slug-vs-session-tenant compare before any forwarding: for every handler that reads the `{slug}` route param, denial when `session.TenantSlug != slug` (ordinal). Denial body: byte-identical to unknown-slug — the fixture is defined once in `TenantJourneyContract.cs` as literal bytes; same fixture used everywhere.
    - `AcceptInvitation` response gains nothing new; eye-of-`record.TenantSlug` used at the mint site.
  - `apps/ops/TenantJourney/TenantJourneyService.cs`:
    - `MapError` remap: `PermissionDenied` / `NotFound` / `FailedPrecondition` → generic 404 envelope (replacing `502` for those codes), `Unauthenticated` stays pinned `401`, catch-all remains `502`. The operator leg's envelope flips for the same codes (fail closed identically, cited in the ticket's Audit).
  - Denial-path audit: slug-mismatch denial writes one row to the existing in-memory denial sink (extend `AdminAcceptDenialSink`'s type union with one new class: `TenantJourneySlugMismatch`) — same recording shape, same reasoning-class discipline, no new durable sink; durable audit is out of scope.
  - `paths` to relay: `POST /v1/invitations/{token}/enroll/start` —
    - origin-scoped to tenant origin; token-authorized (same posture as `accept`); announce in the same `/v1/invitations/` namespace under the accept gate (same limiter partition, per-IP; CSRF double-submit exactly like the accept POST — `X-CSRF-Token` echoes `csprng.tenant.csrf`);
    - shape check only: body length ≤ 64 KiB (matches webhook-lane budget discipline), non-empty bytes, roundtrip passthrough — **nothing parses the PAKE bytes**;
    - frame-relay via `OpaqueAuthService.StartRegistration` on the mesh-internal insecure channel; backend error → uniform `503 {"code":"upstream_unavailable",...}` generic denial (no token consumption, no shape leak);
    - the relay **does not consume** the invite token (only the accept does — verified by `OpaqueRelayTests.RelayDoesNotConsumeToken`).
  - Session minting at accept sends nothing new to the client (no new response member; the session entry only).
- Out of scope / non-goals:
  - `ValidateBootstrapCredential`, journey-RPC verifier — `TKT-352b`.
  - `apps/admin` — `TKT-352c`.
  - Rate-limit persistence, durable audit, durable session store (ADR-041 Deferred; separate tickets).
  - `completeTenant`/`retryTenant` allowlist denials for the First-Admin-Audience-only `payment` step: unchanged (payment pair already absent from the mint record's `role === b2.org_admin` gate and remains operator-only at this seam).
  - `apps/web` — never.

## Reproduction

At HEAD — verified on the dev venue 2026-11-11 by headless probe (clean profile): `GET /v1/tenants/ggwp` → `401 {"code":"invalid_or_expired",…}`, cause: ops `MapError` of core's `codes.Unauthenticated` against bootstrap-only journeySession; cookie-less callers likewise 401 at the edge; `AdminSession` entries at HEAD carry no `TenantID`/`TenantSlug` (the ops session cookie is a stranger to its own tenant). Full details in ADR-041 Context `:29` (2026-11-11-placed).

## Acceptance criteria

- [ ] AC1 — `/v1/tenants/{slug}` GET by a session bound to `ggwp` returns 200 and the tenant detail; by a binding-`other`-tenant session with path `ggwp` — or any `{slug}` not equal to session tenant — returns byte-identical generic 404 (same envelope constant in every path that emits it). Pin: `dotnet test --filter "FullyQualifiedName~TenantJourneyContract.Mismatch_404"` asserts strict byte equality.
- [ ] AC2 — `IsTenantAdminRouteFor` + origin-split predicates: on the tenant origin, every bootstrap-journey-shaped call falls through to the session check (no bearer bypass of any kind); on operator origin, the predicate verbatim-matches the 9 routes before change. Pass bar: `dotnet test --filter "FullyQualifiedName~BootstrapOriginScopedTests"` — `TenantOrigin_BootstrapBypassAbsent`, `OperatorOrigin_BootstrapAccepted`, `UnknownOrigin_PassthroughAbsent` green.
- [ ] AC3 — Session entries minted on accept carry `TenantID`/`TenantSlug` — xunit asserts on `AdminSessionEntry.TenantID == record.TenantID` (via a `MintSessionAfterAccept` shim). Pass bar: `dotnet test --filter "FullyQualifiedName~SessionEntry_CarriesTenantBinding"`.
- [ ] AC4 — MapError remap: parameterized case over `PermissionDenied`/`NotFound`/`FailedPrecondition` → generic 404 body equal to fixture; `Unauthenticated` → 401 preserved. Pass bar: `dotnet test --filter "FullyQualifiedName~MapError"` green.
- [ ] AC5 — Enrollment relay: `POST /v1/invitations/{token}/enroll/start`:
  - happy relay to stubbed Signal (mock channel): bytes-in/bytes-out; duration in ms; response content-type passthrough as `application/json`;
  - backend-unavailable → `503 {"code":"upstream_unavailable", …}` with zero relay side effects;
  - slug present on the route but tenant origin absent → the response is `404` without touching Signal;
  - consumed token (by accept) does NOT block subsequent enroll calls (enroll is pre-accept per the page contract);
  - per-IP partition budget reached → accept-gate's 429 semantics.
  Pass bar: `dotnet test --filter "FullyQualifiedName~EnrollRelay"` (≥5 cases) identical-to-gateway behavior.
- [ ] AC6 — Denial-path audit: slug mismatch on a journey mutation writes exactly one row to the `InMemoryAdminAcceptDenialSink` with class `TenantJourneySlugMismatch`; xunit asserts via fake.
- [ ] AC7 — Bootstrap operator leg unbroken: `Bootstrap_*` suite stays green as-is, count 11, no renames, no expected-value edits.

## Implementation details

- The session binding: `AdminSessionEntry` record sized `TenantID`, `TenantSlug` (first-class members; read-only init; operator origin sets `""`).
- The slug compare helper: `AssertSlugMatchesSession(context, slug)` — identical byte fixture for all journey handlers that take `{slug}`; the denial writes one denial-sink row and returns 404-identical body.
- The enroll relay lives at `AdminEdgeEndpoints` new handler `HandleEnrollRelay(...)`; `{*path}` catch-all already yields the shape since the relay route is declared before it in the same mapping tree (same pattern as the accept gate's route-under-`/v1/invitations/`); enforcement of `/v1/invitations/` prefix does all origin scoping between the accept gate and the relay (the two ride one Upstream/tenant gate family).
- Wire SHA: the relay mints its own opaque bytes from Signal only — never generates, never mutates, never stores.
- The ticket carries the ops-side mint of the **assertion** to `TKT-352b`? No — the mint lives here (D3 "ops mints"). Mint via `authz.MintBootstrapCredential`-family? No — a second mint in ops would fork keys. Decision: ops `HS256` key from new env `CSPRNG_TENANT_ADMIN_ASSERTION_SECRET` (the ops secret feed); if unset, in `CSPRNG_*_INSECURE_DEV=1` the mint yields a constant `dev-admin-assertion-insecure-dev` (logged, never production).
  - Ops attaches `x-tenant-assertion: <assertion>` on its outbound hop to core — never on any browser-facing call (ops strips it).
  - The assertion carries: `purpose:"csprng.tenant-admin"`, `aud:"tenant-admin-journey"`, `iss`: env allowlist single-pin (`CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER`, default `csprng-ops`), `tid`: record.TenantID, `sub`: record.Email (normalized), `tenant_slug`: record.TenantSlug, `role`: record.Role, `exp`/`iat`/`jti` (jti TTL 5 min; no cross-call replay).
  - The slug-binding compare cited above uses session fields (authoritative), not the assertion (assurance redundancy; no second parse on the hot path).
- CSRF: the relay rides the same double-submit rule as the accept POST (every non-safe method except health) — this child lands the route; the admin splice (TKT-352c) adds the echo header.

## Plan

1. Cut this child; promotion pre-flight (backend-lead + security read-only lanes).
2. Implement; commit granularly (predicates → binding → relay → tests); `Refs: TKT-352a`.
3. Promote to done; update parent table in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Tenant predicate returns `false` on the tenant origin (never bypass) | D4/D13 pin this; sibling class of bug (the live bootstrap-bearer bypass at HEAD) blocked by the ruling; fallback-to-passthrough on unknown origin is the exact hole behind the live incident | `403 forbidden` on tenant origin (rejected: over-introduces a new denial class; ADR pins 401/404); letting bearer through but stripping it inside the handler (rejected: relays untrusted bytes to core (defense in depth at the wrong layer) |
| 2026-11-12 | Slug compare is a session-vs-path match, ordinal | The mint records the slug from the accept response — immutable routing truth; the ask covers only the invitation's destination tenant | Validate slug by re-resolving at each call (rejected: new failure class); skip compare for operator origin (rejected: operator paths have no slug semantics in this ticket) |
| 2026-11-12 | Byte-identical 404 for mismatch | D3 no-oracle invariant is literally byte equality at the envelope level; any laxer assert re-opens the leak | Status-code-only (rejected: leaks timing/text differences); 403 mismatch (rejected: D3 pins 404 shape) |
| 2026-11-12 | Enroll relay = thin frame-passthrough, no parse, no consume | "Validates the boundary; core decides the domain" (ADR-027) — ops proves no custody; D13 pins a relay role; a parse adds blind bytes to the edge and a new attack class | ops-side full PAKE verification (rejected: duplicates Signal; custody split) |
| 2026-11-12 | `x-tenant-assertion` is attached at ops outbound and never forwarded to clients | Mesh-internal capability; binding under D3 pin; no browser-cookie, no log, no persist | Reuse of `authorization` header slot (rejected: confuses with bootstrap/consumer push; operator wizard path must not regress) |

## Files touched

`apps/ops/AdminEdge/{AdminEdgeApplicationBuilderExtensions.cs, AdminEdgeMiddleware.cs, AdminSessionStore.cs}` (split `AdminEdgeEndpoints` into `AdminEdgeEndpoints.cs` when file held > ~400 lines), `apps/ops/TenantJourney/{TenantJourneyEndpoints.cs, TenantJourneyService.cs}`, `apps/ops/{gen/*OpaqueGrpc.cs, TenantJourney/OpaqueRelay.cs}`, `apps/ops/Tests/{OpaqueRelayTests.cs, TenantJourneyContract.cs, BootstrapOriginScopedTests.cs}`, `docs/tickets/TKT-352a-tenant-admin-ops-enforcement-seam.md`.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | Child of TKT-352; dispatch after promotion pre-flight (two read-only lanes). |

## Verification

To be filled on landing. Minimum: targeted filter bars per AC green; a byte-equality assert recorded; venue run (token+accept+journey GET) reproducible with the reported request id and trace files.
