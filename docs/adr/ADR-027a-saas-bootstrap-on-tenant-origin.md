<!-- Structure: docs/adr/README.md — read before editing, reviewing, accepting -->

# ADR-027a: Tenant Onboarding Journey (TOJ) — the admin-surface SaaS bootstrap on the tenant origin

- **Status:** draft
- **Tags:** architecture, security, backend
- **Date:** 2026-11-19
- **Linked ticket:** filed by addition of this ADR's revision cycle; the implementation ticket is the named follower
- **Parent ADRs:** [ADR-027](ADR-027-b1-admin-surface-separation.md) (**accepted** 2026-09-30; D8 two-origin pin; D4 admin-side REST API home). This ADR is a **lettered sibling of ADR-027 under ADR-027's parent discipline**: fresh D-numbers (D1..D6), nothing renumbered, the parent cited and never edited in place.
- **Author:** architect · **Reviewers:** security, backend-lead — named by the tags above. security must review before `reviewed`; backend-lead serves as the non-author structural reviewer. No other reviewers are binding at this revision. `accepted` remains the user's act.
- **Supersedes nothing.** Amends ADR-027 D8 with six additive clauses (D1 admission at the edge, D2 invite-accept transition, D3 end-to-end bound-row admit, D4 byte-identical refusal, D5 audit emission, **D6 — the journey-framing pin**); D8's accept-to-session-creation boundary rides unchanged.

## Purpose

Decide the perimeter question at the admin edge end-to-end — and the journey framing underpinning it:

1. **Whether the bootstrap-bearer own-row route set already admitted on the operator origin is admitted on the tenant origin too — and how** — so the SaaS-lane wizard at `apps/admin/:3002/onboarding/*` reaches reachability with a minted-out-of-band credential.
2. **Name the journey as one thing** — the **Tenant Onboarding Journey (TOJ)** — with phase-1 (B1 bootstrap-lane) and phase-2 (first-admin lane) as two operator-of-step classes of one walk, not two separate journeys.

The scope of this ADR is exactly that question — never wider.

## Audience

- **architect (author):** owns the trust-scope vs anonymous boundary; this ADR is structure-of-admission, not perimeter policy. Data sovereignty stays inside each task-invoked design review.
- **security:** reviews the boundary claims (no privilege escalation; no oracle; no audit silence) against parent D8's two-origin discipline and returns ACCEPT/REQUEST-CHANGES with a dated ruling.
- **backend-lead:** non-author structural reviewer; verifies in-process perimeter against the boundary it claims; returns ACCEPT/REQUEST-CHANGES with a dated ruling.
- **frontend-lead** — not binding at this revision.

## Journey framing — both lanes, one journey

`apps/admin` serves **one** customer-facing journey: the **Tenant Onboarding Journey (TOJ)** — the single linear walk in which a tenant's administrative readiness is set up, from the moment the B1 **founder** engages the product to the moment the tenant is operating. The same Next.js deployment serves two audiences at this revision — which are **not two journeys**, but two operator-of-step classes on **one** journey. (2026-11-19 terminology pin, verbatim rulings recorded at `docs/sessions/2026-11-19.md`: **Founder** is the label for the B1 platform admin *only while operating the SaaS lane*; the B1 role itself is not limited to it — elsewhere the actor is **B1A** / `b1.platform_admin`. **First-admin / FA** is the label for the B2 org admin *only while operating the tenant lane*; the first-admin role/admission exists **only** on the `/tenant-onboard` surface — everywhere else fail-closed 401/404 — and elsewhere the actor is **B2A** / `b2.org_admin`. Neither label names an identity class; they name the operator-of-step of a phase; outside the phase, raw class names apply; the two never interchange.)

- **Phase 1 — B1 lane.** Operated by platform staff (`b1` class) acting via `admin mint-bootstrap` out-of-band (no anonymous flow), pre-accept, with `apps/admin/src/app/onboarding/organization` out of the planning flow for this ADR — the B1 lane starts at the wizard itself. The carrier is a bootstrap-nested credential; the goal is the tenants row created; the milestone is the **first-admin** receiving their invitation.
- **Phase 2 — first-admin lane.** Operated by the **first-admin** — the B2 `b2.org_admin` tenant-scope actor, never the founder — post-accept, with `apps/admin/src/app/tenant-onboard/*` as the in-tree carrier. The carrier is the `AdminSessionStore`-bound tenant-scoped session; the goal is the tenant operating (members, plan, catalogue, integrations); the milestone is `/tenant-onboard/complete`.

The lanes' carriers swap; the journey is one. The Tenant Journey module (`apps/core/internal/journey/`, `proto/csprng/tenant/v1/tenant.proto` `TenantJourneyService`, `apps/ops/TenantJourney/`, `apps/gateway/src/tenant-journey/`) is the canonical implementation across both lane phases. The same client `tenantJourneyApi` is the only client in either phase. The journey's audit emissions share the same bucket (`b2.org_admin`) across both phases; no new class is admitted by either. The perimeter admission recorded in **D1** adds a new admission class for the phase-1 actor; no existing emission is altered by this ADR.

**What the framing does NOT authorise.** No rename at HEAD; no refactor; no packaging; no folder movement. Implementation work stays in the implementation ticket cut from this ADR. If a renaming is ever proposed it is a sibling ADR, not this one.

## Context

ADR-027 D8 (accepted) split the admin surface into two origins, each with its own auth perimeter and session store:

- **Operator origin (`admin.csprng.io` by recommendation):** allowlist; the operator acts cross-tenant by job function (ADR-025 §1).
- **Tenant origin (`tenant.csprng.io` by recommendation):** tenant-scope; the B2A (`b2.org_admin`) administers exactly one tenant (their own) — the first-admin/FA when operating the tenant lane of the TOJ — pre-accept, the same origin is operated by the B1A founder on the SaaS lane; the operator-of-step splits by phase, not by host.

The 2026-11-19 user rulings — recorded verbatim in the decision-log rows below — pin (i) the venue shape (localhost:3002 serves both B1 and first-admin routes, split by operator-of-step), (ii) the perimeter grant (tenant origin admits the bootstrap credential on the own-row/wizard route set), and (iii) the SaaS lane's manual-only founder entry via `admin b1 mint-bootstrap`; (iv) the both-lane-as-one TOJ framing above. Two further 2026-11-19 user rulings, cited here so this ADR's scope boundary is unambiguous and recorded verbatim in `docs/sessions/2026-11-19.md`: **(v) `apps/web/src/app/onboarding/*` is frozen** — no change of any kind lands there, regardless of framing; **(vi) the admin surface's `apps/admin/src/app/onboarding/*` must preserve functional parity with the frozen web lane** — same API call sequence, same response handling, same UI state machine, same error classes read from `tenantJourneyApi` (caller-visible behavior parity — never byte-identity, never a revert of the admin tree). This ADR does not pin, verify, or certify that parity and never authorises its implementation; the enforcement homes are **TKT-277g's path-preservation proof** and the implementation ticket cut from this ADR. The freeze ruling is likewise unaffected: no byte of `apps/web/src/app/onboarding/*` is touched by anything this ADR authorises.

**What was measured at this HEAD to form this ADR — the two-seam pin:**

1. **Edge seam** — `IsBootstrapJourneyForOrigin` at `apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs:207` returns `true` today only when `origin == AdminSurfaceOrigin.Operator`; the own-row route set is carried by `IsBootstrapJourneyOperator` at `:217-270` and is implemented by `path.Split('/', StringSplitOptions.RemoveEmptyEntries)`; nine method+path combos (POST `/v1/tenants`; GET `/v1/policy/catalogue`; GET|PATCH `/v1/tenants/{slug}` (path len == 3); POST `/v1/tenants/{slug}/complete`, `…/retry`, `…/invitations`; GET `/v1/tenants/{slug}/status`, `…/invitations`).
2. **Handler seam** — `AdminTenantScope.RequireMatchingTenant` at `apps/ops/AdminEdge/AdminEdgeMiddleware.cs:368` denies sessionless requesters with byte-identical 404 — every own-row slug-bound handler calls this compare before any domain work (`apps/ops/TenantJourney/TenantJourneyEndpoints.cs:339,366,652,683,793,837` for own-row). `RetryTenant` at `:755-776` carries no slug-bound compare (its gate is `authorizeRow` at the core layer). `CreatePaymentSetupIntent`/`SavePaymentMethod` at `:480,513` call this compare (a payment-window guard; not own-row).
3. **Gate seam** — `CompleteStageGate.RequireCompleteStageWindowAsync` at `apps/ops/TenantJourney/CompleteStageGate.cs:46` — session-bound, denies for a null session; called on `CompleteTenant` at `:694`.
4. **Core seam** — `authorizeRow` (`apps/core/internal/journey/service.go:379-394`) and `authorizeCreate` (`:350-358`) gate own-row semantics; bound-create only on the create verb; bound-read only on own-row reads; registry `SubjectForTenant` registration admits continuation own-row (the `adoptContinuation` path at `:438`).
5. **Audit seam** — `AdminJourneyAudit` (`apps/ops/AdminEdge/AdminJourneyAudit.cs:27-69`) — in-process sink; the same sink every journey act uses; per-identity, per-origin, fail-closed on nil-error.

**Seam 2 and seam 3 findings drove the rewrite of this ADR.** The single-seam edit (edge only) does not deliver the goal. The handler admit is the necessary seam that opens reach; the gate seam stays session-bound at every revision — per the 2026-11-19 `/complete` adjudication, a pre-accept founder never passes `RequireCompleteStageWindowAsync` without the post-accept session.

**On the first-admin lane's relationship to this ADR:** the first-admin lifecycle (`/tenant-onboard/*` in `apps/admin`) is reached via the same journey endpoints these own-row routes serve and requires only a tenant-scoped session to execute — it is unaffected by this admission of the own-row set to the tenant origin. The first-admin's own-row journeys ride the session-bound allowlist (`apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs:295` — `IsTenantAdminRouteFor`) with the allowlist scope as recorded at HEAD. The SaaS lane (this ADR's scope) adds a new admission class for pre-accept founders (B1); the first-admin's (B2) session-scoped journey rides the existing class, unchanged. The 2026-11-19 terminology pin scopes the first-admin's existence to the `/tenant-onboard` surface (everywhere else fail-closed 401/404); this ADR records the ruling verbatim and does not compute the allowlist — the allowlist contents and the perimeter enforcement locus of that scope are binding ACs of the implementation ticket cut under TKT-316, not this document.

## Decision

### D1 — Seam 1 of 3: the tenant origin admits the bootstrap credential on the own-row/wizard set; operator-origin admission unchanged; nothing outside the own-row set admitted.

The predicate `IsBootstrapJourneyForOrigin` (`AdminEdgeApplicationBuilderExtensions.cs:207`) is widened by one OR (`origin == AdminSurfaceOrigin.Tenant` in addition to `Operator`) for the existing own-row route set in `IsBootstrapJourneyOperator` (`:217-270`) — the methods OrdinalIgnoreCase, segments Ordinal, `Split('/', RemoveEmptyEntries)` carrier, the empty-segment collapse and trailing-slash behavior preserved exactly as today. No route is removed, no method is changed, no new route is added. The own-row route set — nine method+path combos — stays frozen:

| # | Method | Path | Seam |
|---|--------|------|------|
| 1 | POST | `/v1/tenants` | edge + handler (`authorizeCreate` at `service.go:350`) |
| 2 | GET | `/v1/policy/catalogue` | edge only (no handler seam; edge admits the bearer; call resolves to a 404 at the handler via default-deny) |
| 3 | GET | `/v1/tenants/{slug}` | edge + handler (`RequireMatchingTenant` :339, `authorizeRow` :379) |
| 4 | PATCH | `/v1/tenants/{slug}` | edge + handler (`RequireMatchingTenant` :366, `authorizeRow`) |
| 5 | GET | `/v1/tenants/{slug}/status` | edge + handler (`RequireMatchingTenant` :652, `authorizeRow`) |
| 6 | GET | `/v1/tenants/{slug}/invitations` | edge + handler (`RequireMatchingTenant` :837, `authorizeRow`) |
| 7 | POST | `/v1/tenants/{slug}/invitations` | edge + handler (`RequireMatchingTenant` :793, `authorizeRow`) |
| 8 | POST | `/v1/tenants/{slug}/complete` | edge + handler + `CompleteStageGate` (session-required at HEAD **and remains so** — the sessionless bound founder never passes the gate; see D3 seam-3 adjudication) + `authorizeRow` |
| 9 | POST | `/v1/tenants/{slug}/retry` | edge + handler (no handler seam at HEAD; gate is core's `authorizeRow` per `journey_grpc.go:1006`) |

**Wrap-up constraints at D1:**
- Path and method match at the edge unchanged; segment count and order fixed; slug segment is exactly one path segment (Split carrier collapses double-slashes, kept).
- The set remains frozen by this ADR — any future widening requires a sibling ADR.

**Alternatives rejected (with reasons):**

1. **Widen to every request on the tenant origin (rejected).** Every call with a bootstrap bearer would bypass; no gate remains.
2. **Mint a new perimeter class (`AdminSurfaceOrigin.Saas`) just for localhost (rejected).** A perimeter for one host drifts at the first reorganisation.
3. **Switch the venue's admin origin to operator for localhost (rejected).** Contradicts the 2026-11-19 user ruling verbatim ("it is both platform and tenant").
4. **Widen only the auth (session-bypass) leg, not the CSRF (bootstrap-bypass) leg (rejected).** The two legs share the predicate; leaving one un-widened creates naked bootstraps.
5. **Widen `IsTenantAdminRouteFor` rather than `IsBootstrapJourneyForOrigin` (rejected).** Different carrier discipline; `IsTenantAdminRouteFor` is post-session allowlist for tenant-scope callers.
6. **Re-express the own-row set as a Regex at `[^/]+` (rejected).** Out-of-scope; the Split carrier is the contract; a regex rewrite re-tests nothing it does not need to.

### D2 — First-admin transition rides invite accept; B1 manual-bootstrap stays as ruled; anonymous signup is forbidden.

The SaaS wizard at `apps/admin/src/app/onboarding/*` is founder-facing (operated by the B1 founder); the invitation the wizard dispatches is directed at the first-admin's identity (B2). The founder presents a bootstrap-nested credential minted out-of-band via `admin b1 mint-bootstrap`; it never grants tenant scope by itself, and it binds to the founder's chosen tenant at first `POST /v1/tenants` (the JTI→tenants.id binding is recorded to `BootstrapRegistry` at exactly-once, `bind` at `service.go:399`). The transition from token-presence to tenant-scope happens **at invite-accept** on the existing tenant-origin accept paths (`/v1/invitations/{token}/accept`, `/v1/invitations/{token}/decline`, `/v1/invitations/{token}/enroll/start`) — executed by the **first-admin**, the only actor who ever undergoes it, pinned by TKT-316o, never by this ADR. The founder (B1) never becomes tenant-scope; there is no founder transition to bind.

**What this rules out:**
- A b1-only-capped perimeter expanding to tenant-scope without an invite accept; session scope on `POST /v1/tenants`.
- An anonymous SaaS sign-up lane at this origin; public-facing signup pages.

**Alternatives rejected (with reasons):**

1. **Widen D8 anonymous self-signup (rejected).** A different audience; against the 2026-11-19 user ruling ("no signup page for b1 operators; it stays manual until further notice").
2. **Automatic session creation on createTenant (rejected).** The first-admin's transition is gated by invite-accept — never by create-tenant. Without this clause a tenant scope could enter out-of-band of an obligation.
3. **A `b1.editor` audit class (rejected).** ADR-004b D6 closed-world discipline forbids naming a new class; the first-admin rides `b2.org_admin` — this is the reason the `founder` audit byte stays (identity-class bytes are code identifiers at HEAD; document labels must name the phase; no rename of audit-class bytes rides this ADR — a class split rides a sibling ADR if ever proposed).
4. **Silent registry binding (no ceremony, no audit row) (rejected).** Audit silence defeats the visibility; the binding is recorded at the existing `bind` path — this ADR does not change it.

### D3 — Seam 2 of 3: `AdminTenantScope.RequireMatchingTenant` admits the sessionless founder on the own-row set when (i) the validated credential's bound-JTI-row matches the slug-resolved row, or (ii) the credential is unbound and the path is `POST /v1/tenants` (the only orphan-authorized route). Order: **`SessionOf` first, bound-row fallback** (the recommended order — preserves the fast path when a session is present, and authoritative bound-row check only when bearer present). No other sessionless own-row call passes.

`RequireMatchingTenant(context, slug)` is extended by a third clause after the operator-origin short-circuit and after the existing session check (which runs first — it is already the cheapest, since it touches no gRPC):

```
if (origin.Value == AdminSurfaceOrigin.Operator) { return true; }   // unchanged

var session = SessionOf(context);                                     // unchanged — runs first
if (session is not null
    && session.TenantSlug.Length > 0
    && string.Equals(session.TenantSlug, slug, StringComparison.Ordinal))
{
    return true;
}

// D3 — sessionless bound-row admit.
if (AdminEdgeHttp.HasBootstrapBearer(context)
    && AdminEdgeEndpoints.IsBootstrapJourneyForOrigin(method, path, origin))   // D1 widened
    && IsOwnRowMatch(context, slug))                                           // D3 below
{
    return true;
}

RecordSlugMismatch(context, session);                                  // unchanged
return false;
```

`IsOwnRowMatch` executes, in order (all failures map to the **byte-identical generic 404** — `RejectWithGeneric404Async`'s body — never a discriminating refusal):

1. **Validate the request carries a bearer.** `Authorization` header present; scheme otherwise does not matter — only the presence is checked here; the parse is the gRPC-bound call below.
2. **Validate the bearer via a new core gRPC RPC.** A single new RPC on `TenantJourneyService` (`proto/csprng/tenant/v1/tenant.proto:37`): `rpc ValidateBootstrap(ValidateBootstrapRequest) returns (ValidateBootstrapResponse)`. The credential is **not** a proto message field — it rides `authorization: Bearer <token>` gRPC metadata exactly as every existing RPC carries it (extracted server-side by the same `journeyBearerFromMetadata` seam at `apps/core/internal/server/journey_grpc.go:510`). `ValidateBootstrapRequest` is an empty message. `ValidateBootstrapResponse { string subject = 1; string jti = 2; string bound_tenant_id = 3; int64 expiry_unix = 4; int64 issued_at_unix = 5; }` — never the full claims payload, never the raw credential, never a signature field, never a purpose other than these five. Max 5s deadline, no retries, fail-closed on any error. The RPC is a read-only verify — it calls `authz.ValidateBootstrapCredential` with the registry wired (existing seam at `internal/authz/bootstrap.go:411-507`). The registry and the credential never cross into the edge.
3. **Slug-to-row resolve via core gRPC.** `TenantJourneyService.GetTenant` (`apps/core/internal/server/journey_grpc.go:826`) already resolves `FindBySlug` server-side — reuse that path. Querying `FindBySlug` is a reachability question, not an own-row authorization question. Authorize via the binding/own-row compare next.
4. **Bound-compare.** If `BoundTenantId` is non-empty and the resolved tenant's ID does not equal it — **refuse with byte-identical 404**. If `BoundTenantId` is empty, this is the orphan-authorized case: allowed **only** on the path `POST /v1/tenants`; every other own-row route refuses. If `BoundTenantId` equals the resolved tenant's ID — **admit**.
5. The comparison is Ordinal on parsed UUIDs; no string fallthrough; no guessing; exact byte compare.
6. **Items carrier.** The admitted credential rides on the request under a fresh `Items` key — e.g. `BootstrapSessionItemKey = "admin.bootstrap.session"` — defined next to `AdminSessionItemKey`, distinct from it. Handlers that need claimant identity read the new carrier; handlers that need tenant scope read `SessionOf`. Handlers unchanged by this extension admit own-row over both carriers.
7. **The order is SessionOf-first, bound-row succeeds.** A session-bound caller with a stale/expired Authorization header on own-row is not refused — the bound-row admit simply never reaches that path (the session short-circuit returned true first). A sessionless caller arrives here only via D1's admit; binding decides the rest. **No session may be attributed to a bound row re-pinned by an unrelated bearer.** If the session does not admit (e.g., slug mismatch), the bound-row path falls through, gated by the same byte-identical 404 discipline.

**Seam 3 of 3 (adjudicated 2026-11-19 — supersedes the earlier draft pin):** `CompleteStageGate.RequireCompleteStageWindowAsync` (`apps/ops/TenantJourney/CompleteStageGate.cs:46`) is **not extended**. The gate stays session-bound exactly as at HEAD: it reads `AdminSessionItemKey` (`AdminEdgeApplicationBuilderExtensions.cs:152`), runs the operator-origin short-circuit, and denies a null session with the same byte-identical 404 — it is **never consulted with, nor does it fall back to, `Items[BootstrapSessionItemKey]`**. A sessionless bound founder, even one whose JTI row matches the slug-resolved tenant, **never passes** `POST /v1/tenants/{slug}/complete` on a pre-accept bearer alone. Admission to `/complete` is a post-accept act: riding ADR-027 D8's accept-to-session boundary (TKT-316o), the founder holds the tenant-scoped `b2.org_admin` session the gate admits, with a stage in `{wizard_in_progress, provisioning}`. Reasoning: the gate's authorization precondition is the post-accept session itself — `AdminSessionItemKey` carrying `Role == "b2.org_admin"` — and only then does the gRPC tenant-stage read (`wizard_in_progress` or `provisioning`) of the tenant row admit. A pre-accept founder holds no session at all, so the stage predicate is never consulted; admitting the founder on a spendable bearer alone would authorize `CompleteTenant` before the invite-accept ceremony bound tenant scope to the founder — the exact obligation inversion D2 exists to forbid (tenant scope at invite-accept, never at create-tenant). A narrower, same-binding admit inside the founder's own-row set was considered and rejected: the gate is the one `/complete` protection, and widening it for an audience that by construction already has a per-row session by `/complete` time buys no reach — it only adds a second path to a load-bearing transition. The session-bound path is unchanged at every byte; the sessionless path reaches the gate only to be refused, byte-identically, at the session check, before any gRPC read.

**Why three seams.** Each closes a failure that the others cannot:

| Admitted | Edge D1 | Handler D3 | CompleteStageGate | Outcome |
|---|---|---|---|---|
| operator short-circuit | admits | admits | admits | operator unchanged |
| sessionless + bound + own-row + step (not `/complete`) | D1 admits | D3 admits (bound-compare) | gate not consulted | own-row admit |
| sessionless + bound + `/complete` | D1 admits | D3 admits (bound-compare) | gate denies (null session; session-required at HEAD and remains so) | byte-identical 404 |
| sessionless + unbound + not create | D1 admits | D3 refuses (step 4) | gate not consulted | byte-identical 404 |
| sessionless + bound + wrong-slug | D1 admits | D3 refuses | gate not consulted | byte-identical 404 |
| session-bound own-row | D1 (not checked) | SessionOf first admits | gate admits | unchanged |

### D4 — Byte-identical negative axis: the sessionless admit never exposes any cross-tenant 403-vs-404 differential. The wire shape for every refusal in this perimeter matches the existing `Generic404Body` byte-for-byte at every seam.

The existing `MapError` collapse at `apps/ops/TenantJourney/TenantJourneyService.cs:228-229` collapses `codes.NotFound` and `codes.PermissionDenied` to the one `Generic404()` envelope — declared byte-identical at `TenantJourneyService.cs:151` as `"{\"code\":\"not_found\",\"message\":\"Not found\",\"request_id\":\"\"}"` with the content type pinned at `TenantJourneyService.cs:154` (`"application/json"`). This ADR pins that collapse **as the perimeter discipline, never to be weakened**: every refusal emits that exact byte sequence with that content-type — never a discriminator between "unknown-slug", "bound-but-not-you", "expired-bearer", "own-row miss", "outside-D1-set", or "sink absent".

Positive own-row calls return what their existing handlers return; no byte drift from what the session-bound path produces today.

### D5 — Audit emission: an admission or refusal at this boundary emits exactly one gate row via `IAdminJourneyAuditSink.Record` (timestamp, origin, identity class, identity, action, detail), scoped to the founder bucket (`b2.org_admin` per ADR-004b Bucket refs); no new audit class is minted. Once `Audit()` is extended (binding; see below), each *admitted* request additionally emits exactly one handler row riding `Items[BootstrapSessionItemKey]` — the handler row is a mandatory receipt, never a double-write of the gate row, and it is never optional in an implementation cut from this ADR.

A D3 admission emits exactly one gate row via `IAdminJourneyAuditSink.Record` before the gRPC forward; a D3 refusal emits exactly one gate row before returning the generic 404; identity carries the SHA-256 digest of the bearer (full digest, base64url-no-pad; trailing `=` only trimmed — no prefix, no truncation, no mangling) hash — never the raw bearer, never the JTI normative content; action carries the verb — never a verb not already in the existing D6(f) vocabulary; detail carries `binding=bound|orphan, authorizer=bearer, verdict=admit|deny, slug=<slug>` and **never names a role** — the founder never holds `b2.org_admin`: it is granted to the **first-admin** at invite-accept, never to the founder, and never at first `POST /v1/tenants`, so attributing one would be a false ledger entry and is forbidden at this perimeter. `binding=orphan` appears iff the credential is unbound AND the path is `POST /v1/tenants`. `AdminJourneyAuditIdentity.Founder` (`AdminJourneyAudit.cs`) is the identity bucket for every pre-accept founder admit/deny row; no new class is admitted.

**One authorizer per request (the mixed-credential rule).** At most one credential class authorizes any request, and every audit record for the request must say which. Session admits (D3, `SessionOf` first) → the row is produced by the existing session-bound path exactly as at HEAD, with the session-derived identity — a bearer presented on the same request is never examined, never hashed, never named on any row. Bearer admits (session absent, or session non-admitting after the own-row compare and the bound-row compare passes) → the row(s) produced for the request carry `IdentityClass = founder`, `Identity = <SHA-256 digest>`, `detail.authorizer=bearer` (the gate row before the forward, plus the handler row once `Audit()` is extended — see the handler-row pin below). A request never produces a row naming both an authorizer and any artifact of the non-admitting credential, and never produces a row claiming both. A stale or malformed bearer on a session-admitted request is invisible at every seam — by construction, not by leniency.

**The handler row.** Since the admitted credential is consumed at the handler seam, `Audit()` at `TenantJourneyEndpoints.cs:214` sees `SessionOf(context) == null` and early-returns — handlers *emit* no audit context on the admitted path until `Audit()` is extended to route through the new `Items[BootstrapSessionItemKey]` carrier. **That extension is a binding acceptance criterion of the implementation ticket cut from this ADR:** it carries the claimant identity for every admitted request and makes the perimeter visible in the journey audit log; an implementation that ships the D1/D3 admission without it is not closeable — the perimeter would be open and unattributable in-process, which is the exact silent-admit shape the perimeter discipline exists to forbid. Until shipped, the gate row is the only record permitted for the admit; a request that audits zero rows post-extension is a defect finding against the implementation ticket. Handler rows never double-write the gate row for the same request — one authorizer, one gate row plus one handler row carrying the same `authorizer` and the same `verdict=admit` (the pair is the admission's full receipt).

**When the sink is absent:** the admission fails closed to byte-identical 404. The audit leg never enters the silent admitted path; a missing row enforces structured deny, not a missing receipt.

**Bucket discipline rides ADR-004b's `Founder ≡ b2.org_admin-bucket`;** no `b1.x` class is named at this ADR or anywhere else; the audit emission does not carry tenant-id beyond what the row carries today, never carries the bearer bytes.

### D6 — The journey is one: the Tenant Onboarding Journey (TOJ) covers both the B1 bootstrap phase and the first-admin session phase; they are two phases of one journey, never two journeys.

`apps/admin` is a single Next.js deployment. The two route families split presentation only — not the journey, not the client, not the gRPC service, not the audit class, not the workflow instance, not the identity bucket. The same `tenantJourneyApi` is the only client either lane calls; the same `apps/core/internal/journey` is the only business-logic layer; the same `TenantJourneyService` gRPC contract carries every method either lane uses. A tenant's TOJ is one workflow instance; the actor in step 1 is the B1 **founder** bearer's bound subject (SaaS lane, pre-accept); the actor in step 2..N is the **first-admin** (B2) in tenant-scope after invite-accept (tenant lane) — the operator-of-step changes, the journey does not.

**What this rules out:**
- No new client, no new gRPC service, no new audit bucket, no new OID family for either phase; no copy of any client per lane; no parallel package; no parallel CSP; no second identity namespace; no rename.
- No implementation decision of this ADR extends past the own-row admission class in D1 — the journey pin is framing, not scope.
- No reframing of `/onboarding/*` vs `/tenant-onboard/*`; the trees stay as-is at HEAD; the framing identifies only.
- No commit in this ADR's implementation ticket may rename either route family unless a sibling ADR authorises it; no smart-dispatch of C1 wiring that makes one lane visible to the other out-of-adults that the gate already denies.

**Alternatives rejected (with reasons):**

1. **Rename either route family (rejected).** Tree changes ride an ADR of their own; naming is not a side-effect of perimeter admit.
2. **Collapse the two trees into one (rejected).** The route trees are stable; a new layout is not needed to express one journey; collapse adds risk without adding perimeter discipline.
3. **Two parallel journeys depending on the actor (rejected).** The founder (B1) and the first-admin (B2) are two operator-of-step classes of one journey; splitting the journey multiplies the trust-anchor pin count, complicates audit, and breaks the ADR-027 audit bucket discipline (every audit emission must go to the same bucket).
4. **Rename `apps/core/internal/journey` (rejected).** The module name, the proto name, and the path do not change; the journey name `TOJ` rides the user vocabulary and in-app copy only.

## Alternatives rejected (combined)

D1's 1-6 and D2's 1-4 retained verbatim; D3-D6 add:

7. **Edge-only admit (D1 without D3/D4/D5) (rejected).** Six slug-scoped handlers deny sessionless — the admit is ornamental; the SaaS lane never becomes reachable.
8. **Handler-only admit (D3 without D1 or sibling ADR-027a widening) (rejected).** CSRF bypass at `AdminEdgeMiddleware.cs:193-202` and JWT validation go first through the edge; the handler is never reached.
9. **Sessionless admit everywhere (rejected).** Any holder of any bootstrap credential gets own-row; bound-JTI restricts to own rows.
10. **Bind before admission (rejected).** A founder must create their first tenant before any bound row exists; requiring binding blocks the entire flow's first step.
11. **Re-using `GetTenant` response to bind instead of `TenantJourneyService.GetTenant`'s own binding (rejected).** `GetTenant` is the slug→tenant lookup already authoritative for the binding discipline; introducing a second surface duplicates the authority and silently drifts.
12. **Sessionless admit through `CompleteStageGate` on the own-row `/complete` (rejected — superseded by the 2026-11-19 adjudication).** Every earlier reading of this ADR that let a bound-row pre-accept founder pass `RequireCompleteStageWindowAsync` contradicted D2's obligation inversion analysis and the TOJ phase boundary; the gate stays session-bound. Kept as a combined-list entry so the rejected shape is discoverable from here.

## Deferred (owner · blocks · trigger)

| # | Item | Owner | Blocks | Trigger |
|---|------|-------|--------|---------|
| 1 | Implementation ticket cut under [TKT-316-tenant-admin-onboard-mockup-family](../tickets/TKT-316-tenant-admin-onboard-mockup-family.md) | PM cuts, backend-dev implements, backend-lead closes, frontend-lead carries the fix banner | every AC | dispatch word |
| 2 | Three-test re-pin: `BootstrapOriginScopedTests` `TenantOrigin_BootstrapBypassAbsent_*` three tests inverted to admit (Tenant-only); four subtests pin own-row deny and accept | backend-dev | Done gate | review |
| 3 | `ValidateBootstrap` RPC on `TenantJourneyService` | backend-dev (core) | D3 admission | dispatch |
| 4 | `Items` carrier + `RequireMatchingTenant` extension (seam 2 — SessionOf-first, bound-row admit follows) | backend-dev (ops) | D3 admission | dispatch |
| 5 | `Audit()` extension to read `Items[BootstrapSessionItemKey]` for sessionless admit handler rows — **binding acceptance criterion of the implementation ticket cut from this ADR; it does not close without it** | backend-dev (ops) | D5 handler-row visibility | dispatch |
| 6 | ~~`CompleteStageGate` admit for own-row sessionless founders on `/complete` (seam 3)~~ — **removed by adjudication 2026-11-19**: the gate stays session-bound; the founder reaches `/complete` post-accept on the tenant-scoped session | — | none | never |
| 7 | Token HTTP surface for founder to view JTI-binding state in their walk (not pinned here; if ruled later) | — | none | user ruling |
| 8 | Registry snapshot mirror for bootstrap state (when implementation proves need) | — | none | user ruling |

## Exposure

The admit defines one explicit class at which the perimeter allows through one credential with bounded permissions. Every admission class — never an anonymous link — is structured and auditable.

**Admit class:**
- Token-presence + own-row binding + bound credential, founder identity (b2.org_admin bucket), bounded TTL, binding at first create-tenant;
- `session` variable on the wire is `null` only on a fresh founder call; the handler reads claimant from `Items[BootstrapSessionItemKey]`;
- Bound tenant identity overwritten at every call by the bound-JTI's authoritative row, never the path slug blindly.

**Fail-closed classes explicitly enumerated (`verdict=deny`):**
1. Bearer absent or malformed.
2. Slug names no tenant.
3. Bearer not bound; path is not `POST /v1/tenants`.
4. Bearer bound to slug R, request targets slug S ≠ R.
5. `CompleteStageGate` denies (post-accept session missing; current wizard stage not `{wizard_in_progress, provisioning}`).
6. Sink absent.
7. Context-abort at any step.
8. A request carries **both** a session and a bearer, and the session admits — the bearer is never examined, never hashed, never named on any row; the request is authorized as the session class, exactly as at HEAD. A mismatch between the two credential systems is not an error and not a row; it is invisible by construction (see D5's one-authorizer rule).
9. A request carries both, the session does not admit (missing/mismatched), and the bearer is unbound or bound to another row — the bound-row compare refuses; the outcome is the byte-identical 404. A `binding=bound|orphan` detail on the row is the only disambiguation emitted, and it never names the session.

**Acknowledged residual exposure:**
- A stolen-bound bearer + own-row slug request travels where a session-bound own-row request would — same allow-row surface; the difference is the audience class (founder-phase-1 B1 vs first-admin-phase-2 B2) and the audit identity class — identical trust elevation within each phase class. This is the same threat as an operator holding an operator bearer on the operator origin today (ADR-025 §1).
- A silent admit after a transformation of the wire (future refactor of `BootstrapSession`) — out-of-scope, recorded for the next ADR.
- The audit transaction halves of D5 do not prove the act occurred once; the audit row at the gate surfaces ran, and handler outcome is downstream.
- A founder's phase-1 (pre-accept bearer-digest) rows and phase-2 (post-accept session) rows for the same tenant are **not joinable in this sink**, by design: the registry never crosses into the edge (D3 step 2), and D5 mints no correlation token. If cross-phase forensic correlation is ever wanted, it is a sibling ADR, not a silent addition to this perimeter.
- Mixed-credential visibility: the perimeter admits on two different credential systems; lineage between them exists only in the (core-side) registry, which the edge must not read. Consequence: an operator reconstructing a full founder timeline must go through the registry's own audit trail, never through `AdminJourneyAudit` alone.

**What this ADR does NOT authorise:**
- no anonymous SaaS signup;
- no self-service first-admin provisioning;
- no expansion beyond the own-row set to any public route;
- no expansion to any non-founder / non-first-admin audience class;
- no rename, no tree collapse, no refactor, no new module;
- no change to `apps/web/src/app/onboarding/*` (the frozen lane — no change of any kind, regardless of framing; the admin tree is its own lane and is never edited to mirror web);
- no certification or verification of apps/admin↔apps/web functional parity, and no revert of apps/admin's structural differences (parity is caller-visible behavior; the proof lives in TKT-277g and the implementation ticket cut from this ADR);
- no rename of any audit-class or identifier byte at HEAD — the `AdminJourneyAuditIdentity.Founder` = `"founder"` byte stays (phase-1 rows of this perimeter ride it); document labels must name the phase; a class split or rename rides a sibling ADR;
- no widening of the first-admin's (B2A) admission beyond the `/tenant-onboard` surface (2026-11-19 pin — everywhere else fail-closed 401/404; enforcement locus and allowlist contents are ACs of the implementation ticket cut under TKT-316, not this document).

## Decision log (reasoning; append-only, chronological)

| Date | Decision | Reasoning | Alternatives rejected |
|---|---|---|---|
| 2026-11-19 | **Draft — cut as a lettered sibling of accepted ADR-027 under parent discipline; scope = the own-row question end-to-end** | Lettered sibling is the correct form for an additive decision under this parent discipline; a whole-amendment draft is out-of-scope for the single question being decided.  | Editing ADR-027 in place (rejected — accepted ADRs never edited in place); a whole new ADR (rejected); a "revise it anyway" pass-through (rejected — bundles beyond the single question staying frozen). |
| 2026-11-19 | **User ruling (verbatim): `the origin has always been localhost: it is both platform and tenant` / `A — tenant origin + bootstrap admitted` — recorded verbatim as the mandate** | The user's own words authorise the admitted class on the tenant origin; the SaaS lane at `apps/admin/:3002/onboarding/*` requires the bootstrap-bearer to reach own-row routes. The ruling is admitted as writ. | Wider widening (rejected — out of the scope); anonymous signup (rejected — the ruling says founder/operator work); interpretation as "venue only" (rejected). |
| 2026-11-19 | **The transition between token-presence and tenant scope happens at invite-accept — never at create-tenant** | Per ADR-025 and D8's discipline — the founder becomes tenant-scope only at the invite-accept ceremony; the create-tenant call is the binding event, not the scope-bound event. | Automatic session creation on create-tenant (rejected); bound-JTI auto-lock (rejected — binds at first success exactly as at HEAD). |
| 2026-11-19 | **b1 manual bootstrap — "no signup page for b1 operators; it stays manual until further notice" (verbatim 2026-11-19)** | The user explicitly pinned the founder entry mechanism as manual out-of-band (CLI mint only). The admission encodes the b1 journey; nothing else is admitted. | Anonymous SaaS flow (rejected); public register page (rejected). |

**2026-11-19 — Re-review corrections by addition (never rewritten in place):**

| Date | Decision | Reasoning | Alternatives rejected |
|---|---|---|---|
| 2026-11-19 | **F1 — The single-seam admit pinned originally missed the full chain: only 2 of 9 routes reached reachability sessionless; the handler seam required its own extension. D3 added with order pinned: SessionOf first, bound-row admit second.** | Security reviewer: "The ADR as written does not deliver the own-row/wizard surface end-to-end" — fix by addition: D3 now names the gate ORDER as the implementation pin. Backend-lead reviewer: "SessionOf-first ordering is the obvious ordering to fix" — the recommend lands here. | Bound-row-first ordering (rejected — preserves SessionOf as the parity path for authenticated callers carrying a stray/invalid bearer; the cite is `:103`'s unchanged-and-pre-session curve) ; the made-it-now shortcut absence (`Made-it-now` is in no source — there is nothing to remove, nothing to undo); SessionOf-first without the bound-row fallback (rejected — drops Reach into the SaaS lane admit; the Founder never reaches the wizard). |
| 2026-11-19 | **D4 — pin every refusal to the existing `Generic404Body` literal `{"code":"not_found","message":"Not found","request_id":""}` byte-for-byte; no new flavor introduced; no constant changed.** | A wrong-pinned literal in an ADR would have locked every gate into a different byte sequence under the same label; an implementation ticket written against that text would produce a different product. The ADR pins to what the tree holds at HEAD. |  |
| 2026-11-19 | **D5 — restated: full SHA-256 digest (base64url-no-pad, trailing `=` trimmed), `Identity = HashToken(token)` carried by the admit row; handler rows ride `Items[BootstrapSessionItemKey]` once `Audit()` is extended (Deferred row 5) — until then only the gate row is per-call; the handler row is doubled-out** | Backend-lead flagged the "prefix" wording; security flagged the handler row assumption. | Calling the digest "prefix" (rejected — drift between HEAD and label would propagate everywhere in one sweep). |
| 2026-11-19 | **Deferred rows 8-9 marked `informational — not a binding item`**; the count of "every item carries all three" in the decision log is corrected by addition to match — _every_ binding item (rows 1-6) carries owner·blocks·trigger; rows 7-8 are non-items marked as such. | Backend-lead finding F7 / Deferred shape. | Pretending the two notes were "items" (rejected — honesty). |
| 2026-11-19 | **D6 — the Tenant Onboarding Journey (TOJ) pin added — one journey, two operator-of-step phases; no rename of any code artifact; framing lives at `## Journey framing — both lanes, one journey`** | User ruling (verbatim 2026-11-19): "SaaS + tenant-admin will be one journey referred to as the Tenant Onboarding Journey or Tenant Journey or TOJ; SaaS lane is operated by B1, tenant-lane is operated by first-admin; both lanes are in one journey split by who operates". The framing is the journey pin that pre-dates the operator-aspect detail; the routes stay as HEAD; the framing doesn't change any code, only names the umbrella. | Renaming `apps/core/internal/journey` (rejected — tree change rides an ADR, not a side-around; the journey name in product copy rides this ADR); collapsing two trees (rejected — no operational pressure; the gate-index fix is orthogonal and does not change either tree's role); renaming `/onboarding/*` or `/tenant-onboard/*` (rejected — both are stable paths at HEAD; no reason to invalidate them). |
| 2026-11-19 | **Five review rounds completed-or-folded at the time of writing; two floor-checks still pending (A−F grades not yet completed for this revision) — re-review owed at the resulting HEAD** | ADR keeps the review-loop evidence; no false acceptance claimed; no `reviewed` step taken by author; not `accepted` by author. | Ticking any box prematurely (rejected); omitting the "re-review owed" pin (rejected — dishonest closure). |
| 2026-11-19 | **Freeze + functional-parity rulings cited by addition as scope boundary, never pinned as decisions** | User asked whether this ADR must pin the decided onboarding rulings (web `/onboarding/*` frozen; admin `/onboarding/*` keeps functional parity with the frozen web lane; no reverts — admin lane made functional as web does today). The answer is no for the decision content: parity is a caller-visible UI-behavior obligation whose enforcement homes are TKT-277g's path-preservation proof and the implementation ticket cut from this ADR, and this ADR's binding reviewers (security, backend-lead; frontend-lead non-binding at this revision) must not gate a frontend contract. The answer is yes for scope honesty: the rulings are cited in `## Context` (v)(vi) and named under the "What this ADR does NOT authorise" list, so no reader of this ADR can mistake an own-row perimeter admission for (a) an edit license for the frozen web lane, (b) a parity certification, or (c) a revert license for the admin tree. | Pinning parity as an ADR-027a decision (rejected — widens the ADR past its own "never wider" scope pin and duplicates TKT-277g's proof with the wrong reviewers); omitting the rulings entirely (rejected — the frozen lane is the exact blast-radius this admission de-risks, and silence invites the misreading); re-recording the rulings verbatim again (rejected — they already live in `docs/sessions/2026-11-19.md`; this ADR cites, never restates, per the log-immutability discipline). |
| 2026-11-19 | **F-CTX — anchor drift corrected by addition against HEAD: `IsBootstrapJourneyForOrigin` `:217` → `:207` (the Context admit seam pin); `adoptContinuation` path pin `:406-429` → `:438`; `journey_grpc.go` `Retry` reference `:973` → `:1006` (the `Retry` gRPC handler func); D4 literal cite `:151-154` → `:151` (literal) and `:154` (content type)** | The re-review lanes both returned anchor mismatches; the ADR cannot bind an implementation written against wrong citations, and a drifted pointer is exactly the silent-propagation failure the review rubric's `PROPAGATE` class exists to catch. Every changed citation was re-read at HEAD 85d413ce before commit. | Bumping the ADR to whole new anchor style (rejected — churn, no information); leaving drift for the implementation ticket to discover (rejected — the ticket would inherit an incorrect contract); renumbering other citations without re-verification (rejected — no unverified edit allowed). |
| 2026-11-19 | **F-GOAL — `/complete` adjudicated: `RequireCompleteStageWindowAsync` stays session-bound; a sessionless bound founder never passes `POST /v1/tenants/{slug}/complete`; `Items[BootstrapSessionItemKey]` is not consulted by the gate** — supersedes the earlier D3 seam-3 draft pin that admitted the sessionless founder through the gate | Both review lanes returned REQUEST-CHANGES on the unresolved `/complete` question (backend-lead: goal-class — the gate admit was internally inconsistent with D2 and with the TOJ framing; security: exposure — minting a seed grant pre-accept inverts the obligation the invite-accept boundary exists to bind). Reasoning: the gate's authorization precondition is the post-accept session itself (`AdminSessionItemKey` + `Role == "b2.org_admin"`); only after that does the gRPC tenant-stage read admit. A pre-accept founder holds no session, so the stage predicate is never consulted. Supersedes decision-log row `D3 — Seam 3 of 3` (2026-11-19) for the `/complete` row only; everything else in D3 remains authoritative. | Widening the gate for the bound-row admit (rejected — adds a second path to a load-bearing transition an audience already has a per-row session for by `/complete` time; no reach gained, wider trust bought); reading the stage from gRPC for sessionless callers (rejected — authorizes `CompleteTenant` before invite-accept, the exact D2 inversion; also a bigger read surface nobody pinned); reverting D1 row 8 to session-required silently (rejected — the adjudication must be visible in the log, not smuggled into a cell edit). |
| 2026-11-19 | **F-SUB-RPC — `ValidateBootstrap` RPC carrier pinned: rides `TenantJourneyService` in `proto/csprng/tenant/v1/tenant.proto:37`; the bearer rides `authorization: Bearer` gRPC metadata exactly like every existing RPC (extracted at `journey_grpc.go:510`, `journeyBearerFromMetadata`); `ValidateBootstrapRequest` empty; response `subject, jti, bound_tenant_id, expiry_unix, issued_at_unix` only; max 5s deadline, no retries, fail-closed; registry never crosses into the edge** | Backend-lead substance-class finding: "missing RPC carrier — ValidateBootstrap no carrier named". A named RPC without a wire-carrying pin is a label, not a contract — the implementation would have had to invent the metadata threading, the empty-request rule, and the response fields, i.e., invent missing decisions. | Putting the bearer in a proto message field (rejected — puts credential material into the serialization/REST-transcoding surface and the generated stubs' debug output; metadata is the bearer-shaped carrier every gRPC auth interceptor already understands); a typed custom envelope (rejected — duplicates `BootstrapSession`, drifts silently); fetching claims from the registry at the edge (rejected — registry never crosses into the edge; D3 step 2's whole shape). |
| 2026-11-19 | **F-SUB-D5 — audit detail pins `binding=bound\|orphan, authorizer=bearer, verdict=admit\|deny, slug=<slug>` and never names a role; one authorizer per request (mixed-credential rule); handler-row extension is a binding acceptance criterion of the implementation ticket cut from this ADR; phase-1 bearer-digest rows and phase-2 session rows not joinable in-sink (recorded as residual, never a fix)** | Security findings at the 85d413ce HEAD: (a) the `role=b2.org_admin` detail mis-attributed a role the pre-accept actor never held — unacceptable false ledger; (b) mixed-credential correlation unaddressed — at most one credential authorizes per request and the row must say which; (c) `Audit()` never fires on the admitted path with a null session — the handler-row extension must be a binding AC, not an optional Deferred. The earlier "optional double-write" framing is corrected accordingly: the gate row is the floor for every request; the handler row is the mandatory receipt once the extension ships. | Keeping `role=b2.org_admin` with a disclaimer (rejected — a false-by-construction field in an immutable log, even disclaimed, is a forged attribution at the first denial); minting a correlation token for cross-phase join (rejected — would be a new joinable identity outside every bucket discipline; sibling ADR if ever wanted); keeping the handler row optional (rejected — leaves the admitted path auditable only at the gate with identity carried nowhere else; defeats D5's purpose); refusing any request carrying both credentials (rejected — deliberately restrictive, breaks nothing, but burns an otherwise-valid session call because of a stale/abandoned bearer; the SessionOf-first short-circuit already closes the ambiguity). |
| 2026-11-19 | **F-DEF — Deferred alignment: row 6 adjudicated out (never); binding rows are 1–5; rows 7–8 remain informational non-items; the earlier "rows 8-9 informational / binding rows 1-6" count row in this log is superseded by this row** | Backend-lead deferred-class finding and the stale internal count: row 6 no longer binds after the 2026-11-19 `/complete` adjudication, so "binding rows 1-6" was wrong the moment it landed. | Renumbering rows 7-8 to fill the gap (rejected — renumbering an approved table breaks every existing citation); deleting the stale row (rejected — append-only log; superseded by addition); leaving the count ambiguous (rejected — the gate is only meaningful if the binding set is enumerable). |
| 2026-11-19 | **F-TERM — operator-of-step terminology pinned by user ruling (verbatim): `Founder` = B1 admin, label only as the operator of the TOJ SaaS lane; otherwise the actor is `B1A` / `b1.platform_admin`. `First-admin` / `FA` = B2 admin, label only as the operator of the TOJ tenant lane; otherwise the actor is `B2A` / `b2.org_admin`. The founder's role is NOT limited to the SaaS lane (B1 keeps the general platform-admin remit); the FA role is the opposite — the FA exists only on the `/tenant-onboard` surface, everywhere else fail-closed 401/404** | User rulings verbatim 2026-11-19 (two refinements in one pass: the role/audience asymmetry and the raw-class fallback vocabulary). The ADR interchanged the labels at nearly every actor reference — phase framing, D2 transition clause ("the founder becomes tenant scope"), D6 step-2..N ("the same founder"), combined item 3, D5 role-attribution sentence, D5 bucket framing. The pin settles the vocabulary: phase labels name the operator-of-step of a phase; the raw class names are the only permitted document vocabulary outside the phase; the two actors never interchange; the founder (B1A) never undergoes the invite-accept transition and never holds `b2.org_admin`; the first-admin (B2A) is the only actor who ever does. Superseded by addition (never rewritten): the D2 decision-log row's sentence "the founder becomes tenant scope only at the invite-accept ceremony"; phase-2 actor references in the framing, D6 framing, D5 role-attribution sentence, combined item 3. Audit-class and other identifier bytes stay at HEAD — no rename rides this revision (see "What this ADR does NOT authorise"). Enforcement locus of the FA /tenant-onboard-only scope (allowlist contents, perimeter predicate shape) is not computed here — it is binding on the implementation ticket cut under TKT-316 and carried as an AC there. | Interchange preserved (rejected — makes the audience analysis of every seam vacuous and contradicts ADR-025's audience discipline); renaming `AdminJourneyAuditIdentity.Founder` in this ADR (rejected — code-byte rename is not a framing decision; rides a sibling ADR if ever proposed); computing the FA-scope allowlist inside this ADR (rejected — this ADR decides the founder/B1 seam only; inventing the B2A allowlist here would bind the implementation ticket to an unreviewed enumeration). |
| 2026-11-19 | **Re-review owed at the resulting HEAD; this revision is not `reviewed`, not `accepted`, and the author takes no promotion act** | Both review lanes returned REQUEST-CHANGES at 85d413ce (backend-lead: context-class ×2, goal-class ×1, substance-class ×4, alternatives ×2, deferred ×3, exposure ×4 — Grade C+/floor unmet; security: grade C+ — D4 literal mis-pin, role-misattribution in detail, Audit() null-session, mixed-credential correlation). The fixes are folded by addition above; per the review loop, both lanes must re-review at the new HEAD before this ADR can claim `reviewed`. No matter how complete the fold feels, acceptance here is not the author's to claim. | Declaring the fold sufficient without re-review (rejected — self-attestation is not acceptance); requesting only one lane re-review (rejected — both lanes' floors were unmet); skipping the dated re-review row in the Review record (rejected — the review record is the gate's evidence). |

## References

- [ADR-027](./ADR-027-b1-admin-surface-separation.md) — accepted; D8 two-origin separation; D4 admin-side REST API home.
- [ADR-025](./ADR-025-tenant-isolated-identity.md) — accepted; §3/§4 audience discipline; §5 first-admin invite shape.
- [ADR-041](./ADR-041-tenant-admin-journey-transport.md) — accepted; SaaS transport pins; D10 carrier.
- [ADR-008a](./ADR-008a-connect-adoption-tenant-marketplace.md) — accepted; D3 VerdictOnly audit ceiling.
- [apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs](../../apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs) — `IsBootstrapJourneyForOrigin` `:207`; `IsBootstrapJourneyOperator` `:217-270`; `IsTenantAdminRouteFor` `:295-`.
- [apps/ops/AdminEdge/AdminEdgeMiddleware.cs](../../apps/ops/AdminEdge/AdminEdgeMiddleware.cs) — `AdminTenantScope.RequireMatchingTenant` `:368`; `RejectWithGeneric404Async` `:396`; `SessionOf` `:427`.
- [apps/ops/AdminEdge/AdminJourneyAudit.cs](../../apps/ops/AdminEdge/AdminJourneyAudit.cs) — `AdminJourneyAudit` shape `:1-69`; `InMemoryAdminJourneyAuditSink` `:74-79`.
- [apps/ops/TenantJourney/TenantJourneyEndpoints.cs](../../apps/ops/TenantJourney/TenantJourneyEndpoints.cs) — handler call sites: `GetTenant:339`, `PatchTenant:366`, `GetTenantStatus:652`, `CompleteTenant:683`, `CreateInvitation:793`, `ListInvitations:837`, `RetryTenant:755`; `PaymentRequireStageWindowMiddleware` `:418` is **not** own-row (TKT-316g).
- [apps/ops/TenantJourney/CompleteStageGate.cs](../../apps/ops/TenantJourney/CompleteStageGate.cs) — `CompleteStageGate` `:36`, `RequireCompleteStageWindowAsync` `:46`.
- [apps/core/internal/journey/service.go](../../apps/core/internal/journey/service.go) — `authorizeCreate` `:350-358`, `authorizeRow` `:379-394`, `bind` `:399-408`, `adoptContinuation` `:438`.
- [apps/core/internal/authz/bootstrap.go](../../apps/core/internal/authz/bootstrap.go) — `ValidateBootstrapCredential` `:411-507`; `BootstrapSession` shape `:393-399`.
- [apps/core/internal/server/journey_grpc.go](../../apps/core/internal/server/journey_grpc.go) — `journeySession` `:337-374`; `journeyBearerFromMetadata` `:510`; `CreateTenant` `:776`, `GetTenant` `:826`, `Retry` `:1006`.
- [proto/csprng/tenant/v1/tenant.proto](../../proto/csprng/tenant/v1/tenant.proto) — RPCs.
- [apps/ops/Tests/BootstrapOriginScopedTests.cs](../../apps/ops/Tests/BootstrapOriginScopedTests.cs) — pinned pre-admission contract; the implementation ticket re-pins the three by addition.
- [TKT-316-tenant-admin-onboard-mockup-family](../tickets/TKT-316-tenant-admin-onboard-mockup-family.md) — SaaS lane family; this ADR's implementation ticket is cut here.

## Review record

| Date | Reviewer | Verdict | Notes |
|------|----------|---------|-------|
| 2026-11-19 | security | REQUEST-CHANGES | Findings 1-7 class-ledger; fixes folded this revision; re-review owed at the resulting HEAD. |
| 2026-11-19 | backend-lead | REQUEST-CHANGES | Grade C+ on second pass; anchors drifted, Deferred claims unmet; fixes folded this revision; re-review owed at the resulting HEAD. |
| 2026-11-19 | security | REQUEST-CHANGES | Grade C+ third-pass at HEAD 85d413ce — D4 literal mis-pin (cite drifted vs HEAD `:151`/`:154`); `detail` must never name a role the pre-accept actor does not hold (fix: `binding`/`authorizer`/`verdict`/`slug` pin); `Audit()` null-session early-return on the admitted path (fix: handler-row extension is a binding AC of the implementation ticket); mixed-credential correlation unaddressed (fix: one-authorizer rule + two new fail-closed classes). Fixes folded this revision (see decision-log F-rows 2026-11-19) — re-review owed at the resulting HEAD. |
| 2026-11-19 | backend-lead | REQUEST-CHANGES | Third-pass at HEAD 85d413ce — context-class ×2 (drifted anchors: `IsBootstrapJourneyForOrigin :207 vs :217`, `Retry` cite `:973` vs `:1006`); goal-class ×1 (`/complete` admit ordering unresolved, gate syllabilization inconsistent with D2 — adjudicated: gate stays session-bound); substance-class ×4 (D4 literal cite, D3 SessionOf ordering pin kept by adjudication, `ValidateBootstrap` RPC carrier now pinned incl. proto path `:37`, transport seam `journey_grpc.go:510`, empty-request/5-field response; D5 handler-row carrier now resolved by binding extension); alternatives-class ×2; deferred-class ×3; exposure-class ×4. Fixes folded this revision (see decision-log F-rows 2026-11-19) — re-review owed at the resulting HEAD. |

## Acceptance

| Date | Actor | Action |
|------|-------|--------|
| (pending) | user | Acceptance is the user's act (`reviewed` → `accepted` is user-only, per `docs/adr/README.md`). No agent sets `accepted` on this ADR. |
