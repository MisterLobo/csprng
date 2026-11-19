<!-- Structure: docs/adr/README.md — read before editing, reviewing, accepting -->

# ADR-027a: SaaS bootstrap on the tenant origin (admin surface)

- **Status:** draft
- **Tags:** architecture, security, backend
- **Date:** 2026-11-19
- **Linked ticket:** filed by addition of this ADR's revision cycle; the implementation ticket is the named follower
- **Parent ADRs:** [ADR-027](ADR-027-b1-admin-surface-separation.md) (**accepted** 2026-09-30; D8 two-origin pin; D4 admin-side REST API home). This ADR is a **lettered sibling of ADR-027 under ADR-027's parent discipline**: fresh D-numbers (D1..D5), nothing renumbered, the parent cited and never edited in place.
- **Author:** architect · **Reviewers:** security, backend-lead — named by the tags above. security must review before `reviewed`; backend-lead serves as the non-author structural reviewer. No other reviewers are binding at this revision. `accepted` remains the user's act.
- **Supersedes nothing.** Amends ADR-027 D8 with five additive clauses (D1 admission, D2 invite-accept pin, D3 end-to-end bound-row admit, D4 byte-identical negative axis, D5 audit emission); D8's accept-to-session-creation boundary rides unchanged.

## Purpose

Decide the perimeter question at the admin edge end-to-end: **whether the bootstrap-bearer own-row route set already admitted on the operator origin is admitted on the tenant origin too — and how** — so the SaaS-lane wizard at `apps/admin/:3002/onboarding/*` reaches reachability with a minted-out-of-band credential. The scope of this ADR is exactly that question — never wider.

## Audience

- **architect (author):** owns the tenant-scope vs anonymous boundary; this ADR is structure-of-admission, not perimeter policy. Data sovereignty stays inside each task-invoked design review.
- **security:** reviews the boundary claims (no privilege escalation; no oracle; no audit silence) against parent D8's two-origin discipline and returns ACCEPT/REQUEST-CHANGES with a dated ruling.
- **backend-lead:** non-author structural reviewer; verifies in-process perimeter against the boundary it claims; returns ACCEPT/REQUEST-CHANGES with a dated ruling.
- **frontend-lead (information only)** — not binding at this revision.

## Context

ADR-027 D8 (accepted) split the admin surface into two origins, each with its own auth perimeter and session store:

- **Operator origin (`admin.csprng.io` by recommendation):** allowlist; the operator acts cross-tenant by job function (ADR-025 §1).
- **Tenant origin (`tenant.csprng.io` by recommendation):** tenant-scope; the founder/admin actor administers exactly one tenant (their own).

The SaaS wizard moves to `apps/admin/src/app/onboarding/*` on 2026-11-19 by user ruling. The 2026-11-19 user rulings — recorded verbatim in the decision-log rows below — pin (i) the venue shape (localhost:3002 serves both B1 and B2), (ii) the perimeter grant (tenant origin admits the bootstrap credential on the own-row/wizard route set), and (iii) the SaaS lane's manual-only founder entry via `admin b1 mint-bootstrap`.

**What was measured at this HEAD to form this ADR (the two-seam pin):**

1. **Edge seam** — `IsBootstrapJourneyForOrigin` at `apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs:217` returns `true` today only when `origin == AdminSurfaceOrigin.Operator`; the own-row set lives inside `IsBootstrapJourneyOperator` at `:221` and is carried by `path.Split('/', StringSplitOptions.RemoveEmptyEntries)`; nine method+path combos admit at HEAD.
2. **Handler seam** — `AdminTenantScope.RequireMatchingTenant` at `apps/ops/AdminEdge/AdminEdgeMiddleware.cs:368` denies sessionless requesters with byte-identical 404 — every own-row slug-bound handler calls this compare before any domain work (`apps/ops/TenantJourney/TenantJourneyEndpoints.cs:339,366,480,513,652,683,793,837` — of which `:480,513` belong to TKT-316g payment handlers, not own-row; the own-row six are `GetTenant`, `PatchTenant`, `GetTenantStatus`, `CompleteTenant`, `CreateInvitation`, `ListInvitations`). `RetryTenant` at `:755-776` naturally has no slug-bound compare (its gate is `authorizeRow` in core).
3. **Gator seam** — `CompleteStageGate.RequireCompleteStageWindowAsync` (`apps/ops/TenantJourney/CompleteStageGate.cs:46`), session-bound, reads `AdminSessionItemKey`, denies for a null session (the sessionless path). Called by `CompleteTenant` at `:694` — admit under D3 admits the founder's completion on own-row.
4. **Core seam** — `authorizeRow` (`apps/core/internal/journey/service.go:379-394`) and `authorizeCreate` (`apps/core/internal/journey/service.go:352-358`) gate own-row semantics: bound owner-of-row passes; registry `SubjectForTenant` bind never leaves the row; create requires unbound (bind on first success). The edge delivers a credential to the backend; core is the inner authoritative seam.
5. **Existing RPC seam** — the `ReportingGap` between admin edge and core journey RPC does not need to widen: every gRPC handler in `apps/core/internal/server/journey_grpc.go` already calls `journeySession` for the method-bound own-row check before any domain work. Sessionless-own-row admission does not bypass any service-layer discipline; it only admits the digestion and refuses what core would refuse anyway.

**Seam 2 and seam 3 findings drove the rewrite of this ADR.** The single-seam edit (edge only) does not deliver the goal. The handler admit is the necessary seam that opens reach.

**On the B2 lane's relationship to this ADR:** B2 (post-signup lifecycle, `/tenant-onboard/*` in `apps/admin/addition) requires a tenant-scoped session and is unaffected by any admission decisions recorded here. B2 lifecycle routes continue to admit by their own pins (`TKT-316o` refresh, `TKT-316q` market-catalog, `TKT-316g` payment routes) — this ADR does not widen or narrow any of them.

## Decision

### D1 — Seam 1 of 3: the tenant origin admits the bootstrap credential on the own-row/wizard set; operator-origin admission unchanged; nothing outside the own-row set admitted.

The predicate `IsBootstrapJourneyForOrigin` (`apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs:217`) is widened by one OR (`origin == AdminSurfaceOrigin.Tenant` in addition to `Operator`) for the existing own-row route set in `IsBootstrapJourneyOperator`. No route is removed, no method is changed, no new route is added. The own-row route set — nine method+path combos, byte-listed below — **stays frozen**:

| # | Method | Path | Seam |
|---|--------|------|------|
| 1 | POST | `/v1/tenants` | edge + handler (`authorizeCreate`) |
| 2 | GET | `/v1/policy/catalogue` | edge only (no handler gate at HEAD — AdminEdge returns 404 by default) |
| 3 | GET | `/v1/tenants/{slug}` | edge + handler (`RequireMatchingTenant` + `authorizeRow`) |
| 4 | PATCH | `/v1/tenants/{slug}` | edge + handler (`RequireMatchingTenant` + `authorizeRow`) |
| 5 | GET | `/v1/tenants/{slug}/status` | edge + handler (`RequireMatchingTenant` + `authorizeRow`) |
| 6 | GET | `/v1/tenants/{slug}/invitations` | edge + handler (`RequireMatchingTenant` + `authorizeRow`) |
| 7 | POST | `/v1/tenants/{slug}/invitations` | edge + handler (`RequireMatchingTenant` + `authorizeRow`) |
| 8 | POST | `/v1/tenants/{slug}/complete` | edge + handler + `CompleteStageGate` (session-bound at HEAD — D3 admits the gate for own-row) + `authorizeRow` |
| 9 | POST | `/v1/tenants/{slug}/retry` | edge + handler (no slug-bound at HEAD; admits recognition through core's `authorizeRow`) |

**Wrap-up constraints at D1:**
- methods OrdinalIgnoreCase at the edge; segments Ordinal-stripped; `Split('/', RemoveEmptyEntries)`.
- trailing slash / empty segment collapse behaviour preserved exactly as Split carries it today.
- Set remains frozen by this ADR — any future widening requires a sibling ADR.

**Alternatives rejected (with reasons):**

1. **Widen to every request on the tenant origin (rejected).** Every call with a bootstrap bearer would bypass; no gate remains.
2. **Mint a new perimeter class (`AdminSurfaceOrigin.Saas`) just for localhost (rejected).** A perimeter for one host drifts at the first reorganisation.
3. **Switch the venue's admin origin to operator for localhost (rejected).** Contradicts the 2026-11-19 user ruling verbatim; the founder is neither operator-allowlisted nor an operator.
4. **Widen only the auth (session-bypass) leg, not the CSRF (bootstrap-bypass) leg (rejected).** The two legs share the predicate; leaving one un-widened creates naked bootstraps.
5. **Widen `IsTenantAdminRouteFor` rather than `IsBootstrapJourneyForOrigin` (rejected).** Different carrier discipline; `IsTenantAdminRouteFor` is post-session allowlist for tenant-scope callers.
6. **Re-express the own-row set as a Regex with `[^/]+` (rejected).** Out-of-scope; the Split carrier is the contract; a regex rewrite re-tests nothing it does not need to.

### D2 — Founder transition rides invite accept; B1 manual-bootstrap stays as ruled; anonymous signup is forbidden.

The SaaS wizard at `apps/admin/src/app/onboarding/*` is founder-facing. The founder presents a bootstrap-nested credential minted out-of-band via `admin b1 mint-bootstrap` (hidden; no URL invoke required); it never grants tenant scope by itself, and it binds to the founder's chosen tenant at first `POST /v1/tenants` (the JTI→tenants.id binding is recorded at exactly-once in `BootstrapRegistry`). The transition from token-presence to tenant-scope happens **at invite-accept** on the existing tenant-origin accept paths (`/v1/invitations/{token}/accept`, `/v1/invitations/{token}/decline`, `/v1/invitations/{token}/enroll/start`) — pinned by TKT-316o, never by this ADR.

**What this rules out:**
- A b1-only-capped perimeter expanding to tenant-scope without an invite accept; granting session scope on `POST /v1/tenants`.
- An anonymous SaaS sign-up lane at this origin.
- A public-facing signup page; a `Sign Up` button at this origin.

**Alternatives rejected (with reasons):**

1. **Widen D8 anonymous self-signup (rejected).** A different audience; against the 2026-11-19 user ruling.
2. **Automatic session creation on createTenant (rejected).** The founder transition is gated by invite-accept — never by create-tenant. Without this clause a tenant scope could enter out-of-band of an obligation.
3. **A `b1.editor` audit class (rejected).** ADR-004b D6 closed-world discipline forbids naming a new class; the founder rides `b2.org_admin` bucket (the existing bucket for founder-class attribution).
4. **Silent registry binding (no ceremony, no audit row) (rejected).** Audit silence defeats the founder verification trail; the binding is recorded (the existing `bind` path at `service.go:399-408` already does this — this ADR does not change it).

### D3 — Seam 2 of 3: `AdminTenantScope.RequireMatchingTenant` admits the sessionless founder on the own-row set when (i) the validated credential's bound JTI row matches the slug-resolved row, or (ii) the credential is unbound and the path is `POST /v1/tenants` (the only orphan-authorized route). No other sessionless own-row call passes.

`RequireMatchingTenant(context, slug)` is extended by a third clause after the operator-origin short-circuit and before the session-only fail-closed:

```
if (origin.Value == AdminSurfaceOrigin.Operator) { return true; }   // unchanged

var scope = RequireBoundRowForBootstrap(context, slug);               // D3 below
if (scope.Admitted) { return true; }

var session = SessionOf(context);                                     // unchanged
if (session is not null && session.TenantSlug == slug) { return true; }

RecordSlugMismatch(context, session);                                  // unchanged
return false;
```

`RequireBoundRowForBootstrap` executes, in order (all failures map to the **byte-identical generic 404** — `RejectWithGeneric404Async`'s body — never a discriminating refusal):

1. **Validate the request is bear-transmitted.** `Authorization` header present; scheme is an accepted bearer form; never echoing its value.
2. **Validate the bearer via the existing core gRPC path.** A single new RPC `TenantJourneyService.ValidateBootstrap` (or the equivalent on `CatalogAdminService`) returning `{ Subject, Jti, BoundTenantId, ExpiryUnix, IssuedAtUnix }`, deliberately without the full claims payload. The ticket pins: max 5s deadline, no retries, fail-closed on any error. The RPC is a read-only verify — it calls `authz.ValidateBootstrapCredential` with the registry wired (existing seam at `internal/authz/bootstrap.go:411-507`). The registry and the credential never cross into the edge.
3. **Slug-to-row resolve via core gRPC.** `TenantJourneyService.GetTenant` already resolves `Tenants.FindBySlug` server-side — reuse that path; do not add a second lookup. The edge forwards the same `slug`; core rejects unknown slug as `404 NotFound` via the same seam as today (`authorizeRow` handles this).
4. **Bound-compare.** If the returned `BoundTenantId` is non-empty and the resolved tenant's ID does not equal it — **refuse with byte-identical 404** (same bytes as unknown-slug). If `BoundTenantId` is empty, this is the orphan-authorized case: allowed only on the path `POST /v1/tenants` (the create verb); every other own-row route refuses. If `BoundTenantId` equals the resolved tenant's ID — **admit**.
5. **Refusal never distinguishes known-slug from unknown-slug.** D4 holds across every route in this ADR.
6. **Items carrier.** The admitted credential rides on the request under a fresh `Items` key — e.g. `BootstrapSessionItemKey = "admin.bootstrap.session"` — defined next to `AdminSessionItemKey`, distinct from it. Handlers that need claimant identity (for audit emission) read the new carrier; handlers that need tenant scope (regular session path) keep reading `SessionOf`.

**Seam 3 of 3:** `CompleteStageGate.RequireCompleteStageWindowAsync` admits the sessionless bounded founder on the own-row route `POST /v1/tenants/{slug}/complete`; read the founder's session stage from the gRPC-correct tenant stage rather than from a session row. (For `/complete` specifically, the post-accept session exists; the sessionless admit is only the same-row-own-row admit the founder has while in their wizard session — the gate consults the same stage predicate.)

**Why three seams.** Each closes a failure that the others cannot:

- D1 alone: edge admits bearer; handler refuses on sessionless — every own-row request returns 404 byte-identically (perimeter theatre).
- D1+D3 (without seam 3): `/complete` fails at `CompleteStageGate` for any pre-session founder — workflow stuck.
- D1+D3+seam 3: end-to-end reachability delivered; core's `authorizeRow` remains the innermost own-row discipline at every layer.

### D4 — Byte-identical negative axis: the sessionless admit never exposes the cross-tenant 403-vs-404 differential of `RetryTenant`; unbound/bound mismatch, unknown-slug, revoked "your wizard row" are byte-identical refusals; positive own-row matches are indistinguishable from session-bound outcomes.

The existing `MapError` path (`TenantJourneyService.cs:228-229`) already collapses `codes.NotFound` and `codes.PermissionDenied` to the one `Generic404()` envelope — no own-row reachability from a foreign founder. This ADR pins that collapse **as the perimeter discipline, never to be weakened**: every refusal emits the literal `{"error":"not_found"}` body with status 404 and `application/json` content-type — the same byte sequence at every entry point, every predicate, every handler-side refusal path.

Positive own-row calls return what their existing handlers return; no byte drift from what the session-bound path produces today.

### D5 — Audit emission: an admission or refusal at this boundary emits an `AdminJourneyAuditRecord` with Origin=Tenant, IdentityClass=Founder, canonical Identity (`HashToken(token)`), Action=method, Detail=`role=b2.org_admin, verdict=admit|deny, slug=<slug>`. No new audit class; no new bucket.

A D3 admission emits exactly one row via `IAdminJourneyAuditSink.Record` before the gRPC forward, carrying the founder-claimant shape. Identity carries `HashToken(token)` (SHA-256 prefix, base64url-no-pad) — never the raw bearer, never the JTI normative content, never fields beyond the pin. Action carries the method name (e.g., `GetTenant`, `CreateTenant`) — never an action not already in the D6(f) vocabulary at this revision (action naming owed the implementation ticket; this ADR does not invent a class). Detail carries the three pins (`role=`, `verdict=`, `slug=`), never a token.

**When admission fails at D3 or at `TestCompleteStageWindow`:** the same sink emits one row with `verdict=deny` before the response is returned. The denial fires at the gate, not on every handler path — handlers may emit their own audit rows for additional outcome detail; they do not pass through a redundant row through for the same admission. Documented caveat: handlers may emit a downstream row for durable act outcomes (that path rides the existing `Audit()` at `TenantJourneyEndpoints.cs:1282` etc.) and the bound admission is audited twice, as is correct — the admission gate and the durable act are different events.

**When the sink is null:** D3 admit refuses as a fail-closed 404; D3 refuses does not emit. This is the existing fire-and-forget discipline at `AdminJourneyAuditSink` — sink failure never un-gates a request.

**Three timings × two outcomes = six classes:**

| # | Class | Emission shape |
|---|---|---|
| D5a | Admitted, RPC succeeds | gate row + handler row |
| D5b | Admitted, RPC fails | gate row + handler row (failure) |
| D5c | Refused at D3 step 1-5 | gate row (`verdict=deny`) |
| D5d | Refused at CompleteStageGate | gate row (`verdict=deny`) |
| D5e | Emission sink absent | silent deny (fail closed 404) |
| D5f | **Never-silence invariant** | admission alone never invisible on healthy infra |

## Alternatives rejected (combined)

D1's 1-6 and D2's 1-4 retained verbatim; D3-D5 add:

7. **Edge-only admission without D3 or seam 3 (rejected).** The six slug-scoped own-row handlers all deny sessionless — the admit is ornamental; SaaS wizard never reaches reachability.
8. **Handler-only admit without D1's edge widening (rejected).** `CSRF` bypasss at `AdminEdgeMiddleware.cs:194-203` and Go-boundary `auth.middleware.ts:237` analogue would not let through the bearer before the handler executes; the handler never runs.
9. **Bound-JTI gate resolved at the handler from only the body (no RPC call) (rejected).** Binding information lives in core's registry; the edge cannot read it directly without duplicating the query — out-of-vocabulary ties between two runtimes without explicit authority.
10. **Sample of own-row admit (some methods admitted, others refused; same perimeter) (rejected).** Permit-by-method admits subsets; the boundary cannot be reviewed cleanly; an unscoped admit passes sponsors.
11. **Bind-`:slug`-before-bound admission (read row only, no JTI) (rejected).** A founder minting their first tenant needs `POST /v1/tenants` to go through before any bound row exists.

## Deferred (owner · blocks · trigger)

| Item | Owner | Blocks | Trigger |
|---|---|---|---|
| Implementation ticket — cut under [TKT-316-tenant-admin-onboard-mockup-family](../tickets/TKT-316-tenant-admin-onboard-mockup-family.md) | PM cuts, backend-dev implements, backend-lead closes, frontend-lead carries the fix banner | every AC | dispatch word |
| Three-test re-pin: `TestBootstrapOriginScopedTests.Origin` inverted to admit (Tenant-only); four subtests pin own-row deny and accept | backend-dev | Done gate | review |
| `ValidateBootstrap` RPC on `TenantJourneyService` (and `CatalogAdminService`) | backend-dev (core) | D3 admission | dispatch |
| `Items` carrier + `RequireMatchingTenant` extension (seam 2) | backend-dev (ops) | D3 admission | dispatch |
| `CompleteStageGate` admits the sessionless bound founder (seam 3) | backend-dev (ops) | `/complete` reach | dispatch |
| `RetryTenant` oracle law: edge admits it bound-bound; byte-identical 404 for not-bound (already enforced at gRPC) | backend-dev (ops) | D3 admitted | dispatch |
| `AdminJourneyAuditSink` for sessionless admission + handler-row split | backend-dev (ops) | audit invariant | dispatch |
| B1 founder token surfaces (reading the JTI-binding state for UX) — post-ticket scope | — | — | user ruling |
| Registry snapshot mirror for bootstrap state (no-broker accounting) — post-ticket scope | — | — | user ruling |

## Exposure

The admit defines an explicit class at which the perimeter allows through one credential with bounded permissions. Every admission class — never an anonymous link — is structured and auditable.

**Admit class in this ADR:**
- Token-presence + own-row binding + bound credential, founder identity (b2.org_admin bucket), bounded TTL, binding at first create-tenant;
- `session` variable on the wire is `null` (handlers read claimant from `Items[BootstrapSessionItemKey]`);
- Bound tenant identity overwritten at every call by the bound JTI's authoritative row, never the path slug blindly.

**Fail-closed classes explicitly enumerated (`verdict=deny`):**
1. Bearer absent or malformed.
2. Slug names no tenant.
3. Bearer not bound; path is not `POST /v1/tenants`.
4. Bearer bound to slug R, request targets slug S ≠ R.
5. `CompleteStageGate` denies (post-accept session missing; current wizard stage not `{wizard_in_progress, provisioning}`).
6. Sink absent.
7. Interruption via context-abort at any step.

**Acknowledged residual exposure:**
- A stolen-bound bearer + own-row slug request travels where a session-bound own-row request would travel — same allow-row surface; the difference is the audience (founder-root vs tenant-admin) and the audit identity class (bucket founder vs tenant-admin) — identical trust elevation at both.
- A delighted-ad hoc attach at gRPC via perimeter collapse (future refactor of `BootstrapSession`) — out-of-scope, recorded for the next ADR.
- The Audit transaction halves of D5 ("admit then fail" combinations) do not prove the act occurred; the audit row at the gate surfaces ran, and handler outcome is downstream.

**What this ADR does NOT authorise:**
- no anonymous SaaS signup,
- no self-service first-admin provisioning,
- no extension beyond the own-row set to any public route,
- no expansion to any non-founder audience class.

## Decision log (reasoning; append-only, chronological)

| Date | Decision | Reasoning | Alternatives rejected |
|---|---|---|---|
| 2026-11-19 | **Draft — cut as a lettered sibling of accepted ADR-027 under parent discipline; scope = the own-row question end-to-end** | Lettered sibling is the correct form for an additive decision under this parent discipline; a whole-amendment draft is out-of-scope for the single question being decided. | Editing ADR-027 in place (rejected — accepted ADRs never edited in place); a whole new ADR proposing a revision (rejected — bundles beyond the single question); because the user's 2026-11-19 ruling names exactly one question the scope is exactly this question. |
| 2026-11-19 | **User ruling (verbatim): `the origin has always been localhost: it is both platform and tenant` / `A — tenant origin + bootstrap admitted` — recorded verbatim as the mandate** | The user's own words authorise the admitted class on the tenant origin; the SaaS lane's home is `apps/admin/:3002/onboarding/*`. The ruling is admitted as writ. | Wider widening (rejected — out of the scope; the ruling pins one question); anonymous signup (rejected — the ruling says founder/operator work); interpretation as "a routing question for the venue only" (rejected — the perimeter is the perimeter regardless of venue). |
| 2026-11-19 | **The transition between token-presence and tenant scope happens at invite-accept — never at create-tenant** | Per ADR-025 + D8 discipline the founder becomes tenant-scope only at the invite-accept ceremony; the create-tenant call is the binding event, not the scope-bound event. | Automatic session creation on create-tenant (rejected); bound-JTI auto-lock (rejected — binds at first success exactly as at HEAD); anonymous self-signup (rejected). |
| 2026-11-19 | **b1 manual bootstrap — "no signup page for b1 operators; it stays manual until further notice" (verbatim 2026-11-19)** | The user explicitly pinned the founder entry mechanism as manual out-of-band (CLI mint only). The admission encodes the b1 journey; nothing else is admitted. | Anonymous SaaS flow (rejected); public register page (rejected). |

**2026-11-19 — Re-review corrections by addition (never rewritten in place):**

| Date | Decision | Reasoning | Alternatives rejected |
|---|---|---|---|
| 2026-11-19 | **F1 — The single-seam admit pinned originally missed the full chain: only 2 of 9 routes reached reachability sessionless; the handler seam required its own extension. REWRITTEN to admit end-to-end. Also closes the oracle, the audit shape, and the byte-fence discipline.** | Security reviewer: "the ADR as written does not deliver the own-row/wizard surface end-to-end"; "the one change that would actually deliver the stated Goal — a bootstrap-aware compare on the tenant leg — is neither authorized nor bounded nor even named by this ADR." Backend-lead reviewer: "D3 is not expressible across the language seam" (Go↔C# split — resolved by the admission RPC pin), "D4 manufactured a defect that does not exist at HEAD" (already collapsed at MapError — restated as conformance pin only). | Edge-only admit (rejected — reachability); handler-only admit (rejected — edge refuses forward); a clean admit without oracle discipline (rejected — cross-tenant slug metering would leak); silent audit admit (rejected — the operator becomes blind). |
| 2026-11-19 | **D3 — The handler seam admits sessionless bound rows only; unbound forbidden except `POST /v1/tenants`** | A founder minting their first tenant has `BoundTenantID == ""`; every other own-row call must carry a bound row. The admit rule encodes both halves and exactly mirrors `authorizeRow`/`authorizeCreate` at core. | Unbound admit everywhere (rejected — collapses the perimeter); bound admit everywhere (rejected — blocks the founder's first call); mint-on-first-POST without ceremony (rejected — ceremony = the whole point). |
| 2026-11-19 | **D4 — Byte-identical negative axis pinned as conformance, not as a defect** | `MapError` at `TenantJourneyService.cs:228-229` collapses the 403-vs-404 differential at the ops edge; `authorizeRow` at `service.go:379-394` already enforces bound-row semantics; the wire never sees the differential. The ADR pins conformance — a byte-pinned regression test now; never a remediation. | Reporting the collapse as a defect to remediate (rejected — no such defect exists at HEAD); introducing a new status code for own-row admits (rejected — no new behaviour is admitted beyond branches). |
| 2026-11-19 | **D5 — Quality of emission pinned; existing sink shape deferred to audit shape; new class never minted** | The founder rides `b2.org_admin`; `Identity = HashToken(token)`; one row per admit/deny; no new bucket; `action` name owed the implementation ticket — never invented at this ADR. | Adding `claimant=b2.org_admin, verdict=admit|deny` as a new class tuple (rejected — no new vocabulary allowed under closed-world discipline); a new `b1` bucket (rejected — ADR-004b D6). |
| 2026-11-19 | **Exposure section added — pins every fail-closed class, barriers every silent path, names every residual actually present** | Security review requested this; previous draft omitted it; the field is required. | No exposure section (rejected); list-as-promise (rejected); vague "fail-closed everywhere" (rejected). |
| 2026-11-19 | **Deferred restructured — every item has owner·blocks·trigger** | Backend-lead's E-bar; security's F-bar both require this shape. Every item now carries all three. | Itemized list without owner/block/trigger (rejected — outline, not a plan). |

## References

- [ADR-027](./ADR-027-b1-admin-surface-separation.md) — accepted; D8 two-origin separation; D4 admin-side REST API home.
- [ADR-025](./ADR-025-tenant-isolated-identity.md) — accepted; §3/§4 audience discipline; §5 first-admin invite shape.
- [ADR-041](./ADR-041-tenant-admin-journey-transport.md) — accepted; SaaS transport pins; D10 carrier `tenant.proto:93,170,346`.
- [ADR-008a](./ADR-008a-connect-adoption-tenant-marketplace.md) — accepted; D3 VerdictOnly audit ceiling.
- [apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs](../../apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs) — `IsBootstrapJourneyForOrigin` `:217`, `IsBootstrapJourneyOperator` `:221-272`, `IsTenantAdminRouteFor` `:281-389`.
- [apps/ops/AdminEdge/AdminEdgeMiddleware.cs](../../apps/ops/AdminEdge/AdminEdgeMiddleware.cs) — `AdminTenantScope.RequireMatchingTenant` `:368`, `RejectWithGeneric404Async` `:396`, `SessionOf` `:427`, `RecordSlugMismatch` `:403`.
- [apps/ops/TenantJourney/TenantJourneyEndpoints.cs](../../apps/ops/TenantJourney/TenantJourneyEndpoints.cs) — handler call sites: `GetTenant:339`, `PatchTenant:366`, `GetTenantStatus:652`, `CompleteTenant:683`, `CreateInvitation:793`, `ListInvitations:837`, `RetryTenant:755`; `RequirePaymentStageWindowAsync:418`, `RequireCompleteStageWindowAsync:694` (via `CompleteStageGate.cs:46`).
- [apps/ops/TenantJourney/CompleteStageGate.cs](../../apps/ops/TenantJourney/CompleteStageGate.cs) — `CompleteStageGate` `:36`, `RequireCompleteStageWindowAsync` `:46`.
- [apps/core/internal/journey/service.go](../../apps/core/internal/journey/service.go) — `authorizeCreate` `:352-358`, `authorizeRow` `:379-394`, `bind` `:399-408`.
- [apps/core/internal/authz/bootstrap.go](../../apps/core/internal/authz/bootstrap.go) — `ValidateBootstrapCredential` `:411-507`; `BootstrapSession` shape `:393-399`.
- [apps/core/internal/server/journey_grpc.go](../../apps/core/internal/server/journey_grpc.go) — `journeySession` `:337-374`; `CreateTenant` `:571-593`; `GetTenant` `:595-604`.
- [proto/csprng/tenant/v1/tenant.proto](../../proto/csprng/tenant/v1/tenant.proto) — RPCs (`:39,42,45,48,51,54,57,60,63`), scope pins (`:93,170,346`).
- [apps/ops/Tests/BootstrapOriginScopedTests.cs](../../apps/ops/Tests/BootstrapOriginScopedTests.cs) — pinned pre-admission contract; the implementation ticket re-pins the three by addition.
- [TKT-316-tenant-admin-onboard-mockup-family](../tickets/TKT-316-tenant-admin-onboard-mockup-family.md) — SaaS lane family; this ADR's implementation ticket is cut here.

## Review record

| Date | Reviewer | Verdict | Notes |
|------|----------|---------|-------|
| 2026-11-19 | security | REQUEST-CHANGES | Findings 1-7 class-ledgered; boundary pinned this round satisfies each. Re-review owed at the resulting HEAD. |
| 2026-11-19 | backend-lead | REQUEST-CHANGES | Grade C; own-row predicate characterization (`Split` semantics not `[^/]+`), `RequireMatchingTenant` and `CompleteStageGate` cited this round; anchor drifts re-verified. Re-review owed at the resulting HEAD. |

## Acceptance

| Date | Actor | Action |
|------|-------|--------|
| (pending) | user | Acceptance is the user's act (`reviewed` → `accepted` is user-only, per `docs/adr/README.md`). No agent sets `accepted` on this ADR. |
