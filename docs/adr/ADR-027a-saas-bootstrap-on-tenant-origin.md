<!-- Structure: docs/adr/README.md — read before editing, reviewing, accepting -->

# ADR-027a: SaaS bootstrap on the tenant origin (admin surface)

- **Status:** draft
- **Tags:** architecture, security, backend
- **Date:** 2026-11-19
- **Linked ticket:** cut by addition (this ADR's revision cycle; the implementation ticket is the named follower)
- **Parent ADRs:** [ADR-027](ADR-027-b1-admin-surface-separation.md) (**accepted** 2026-09-30; D8 two-origin pin; D4 admin-side REST API home; D8's own-row ambiguity). This ADR is a **lettered sibling of ADR-027 under ADR-027's parent discipline**: fresh D-numbers (D1, D2, D3, D4, D5), nothing renumbered, the parent cited and never edited in place. In-file amendment to an accepted ADR is reserved for in-file amendment paragraphs per the ADR lifecycle; a sibling is the corrected shape for a single decision narrowed end-to-end.
- **Author:** architect · **Reviewers:** security, backend-lead — named by the tags above. security must review before `reviewed`; backend-lead serves as the non-author structural reviewer (ADR-027 precedent). No other reviewers are binding at this revision. `accepted` remains the user's act.
- **Supersedes nothing.** Amends ADR-027 D8 with five additive clauses (D1 admission, D2 invite-accept pin, D3 end-to-end pin, D4 oracle collapse, D5 audit admission); does not widen scope beyond the own-row set. D8's accept-to-session-creation boundary rides unchanged.

## Purpose

Decide the perimeter question at the admin edge end-to-end: **whether the bootstrap-bearer own-row route set already admitted on the operator origin is admitted on the tenant origin too — and how** — so the SaaS-lane wizard at `apps/admin/:3002/onboarding/*` reaches reachability with a minted-out-of-band credential. The scope of this ADR is exactly that question — never wider.

## Audience

- **architect (author):** owns the surface clarification; this ADR is structure-of-admission, not perimeter policy. Data sovereignty stays inside each task-invoked design review.
- **security:** reviews the boundary claims (no privilege escalation; no oracle; no audit silence) against parent D8's two-origin discipline and returns ACCEPT/REQUEST-CHANGES with a dated ruling.
- **backend-lead:** non-author structural reviewer; verifies in-process perimeter against the boundary it claims; returns ACCEPT/REQUEST-CHANGES with a dated ruling.
- **frontend-lead (not binding at this revision):** information only.

## Context

ADR-027 D8 (accepted) split the admin surface into two origins, each with its own auth perimeter and session store:

- **Operator origin (`admin.csprng.io` by recommendation):** allowlist; the operator acts cross-tenant by job function (ADR-025 §1).
- **Tenant origin (`tenant.csprng.io` by recommendation):** tenant-scope; the founder/admin actor administers exactly one tenant (their own).

The SaaS wizard moves to `apps/admin/src/app/onboarding/*` on 2026-11-19 by user ruling. The user's 2026-11-19 rulings — recorded verbatim in the decision-log rows below — pin (i) the venue shape (localhost:3002 serves both the B1 and B2 lanes), (ii) the perimeter grant (tenant origin admits the bootstrap credential on the own-row/wizard route set), and (iii) the SaaS lane's manual-only founder entry via `admin mint-bootstrap` — no sign-up page for B1 operators.

**What was measured at this HEAD to form this ADR (the two-seam pin):**

1. `apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs` — **seam 1 (edge)**: `IsBootstrapJourneyForOrigin` at `:207` returns true only when `origin == AdminSurfaceOrigin.Operator` today; the own-row route set lives in `IsBootstrapJourneyOperator` at `:217` and is carried by `path.Split('/', StringSplitOptions.RemoveEmptyEntries)` (not a regex). The set admits nine method+path combos and is byte-listed at `:220-272`.
2. `apps/ops/AdminEdge/AdminEdgeMiddleware.cs` — **seam 2 (handler)**: `AdminTenantScope.RequireMatchingTenant` at `:366`, which **does not accept a bootstrap credential** (it reads `SessionOf(context)` and only accepts a session whose `TenantSlug` ordinal-matches the route slug; a sessionless request receives `false`). Every own-row slug-bound handler calls this compare before any domain work (`TenantJourneyEndpoints.cs:339,366,480,513,652,683,793,837, MarketWrapEndpoints.cs:482,543, CatalogAdminEndpoints.cs:549`). Sessionless bootstrap therefore hits the byte-identical unknown-slug 404 (`RejectWithGeneric404Async`, `AdminEdgeMiddleware.cs:378`) at the handler even with seam 1 widened.
3. `apps/ops/Tests/BootstrapOriginScopedTests.cs` — current pinned contract: tenant-origin deny (401, never reaches the stub) on the own-row routes and GET/STATE-CHANGING cases (`:81,95,117`).
4. `apps/ops/AdminEdge/AdminEdgeMiddleware.cs` `SessionOf` at `:359` — reads the entry placed on `context.Items` by the session path at the end of `AdminAuthMiddleware.InvokeAsync` (`:107-122`); the bootstrap path `:76-86` returns early without placing anything on the context. No `AdminSessionEntry` exists on a bootstrap-admission path today — sessionless is a class the handler must recognise.

**Seam 2 finding drove the scope of this ADR.** A one-line OR-Tenant widening of seam 1 alone makes the own-row routes non-functional for a founder credential: six of the nine reach the handler, the handler returns byte-identical 404, the perimeter is an admission stub, and the SaaS lane never works end-to-end. Full seam end-to-end admit is the only shape that delivers the goal.

**On the B2 lane's relationship to this ADR:** B2 (post-signup lifecycle, `/tenant-onboard/*` in `apps/admin`) requires a tenant-scoped session and is unaffected by any admission decision recorded here. B2 lifecycle routes onward of `on invitations/{token}` are admitted by inline feature pins of their own (`TKT-316o` `/v1/passport/refresh`, `TKT-316q` `/v1/tenants/{slug}/market-catalog/save`, `TKT-316g` `/v1/tenants/{slug}/payment/*`) and are not widened or narrowed by this ADR.

## Decision

### D1 — End-to-end admit, seam 1 of 2: the tenant origin admits the bootstrap credential on the own-row/wizard route set; the operator-origin admission is unchanged. No other route set is admitted.

The predicate `IsBootstrapJourneyForOrigin` (`AdminEdgeApplicationBuilderExtensions.cs:207`) is widened by one OR (`origin == AdminSurfaceOrigin.Tenant` in addition to `Operator`) for the existing own-row route set in `IsBootstrapJourneyOperator` (`:217`). No route is removed, no method is changed, no new route is added. The own-row route set — nine method+path combos, byte-listed below as closed at HEAD (`:220-272`) — **stays frozen**:

- `POST /v1/tenants` (exact path Ordinal, `:221`)
- `GET /v1/policy/catalogue` (exact path Ordinal, `:227`)
- `GET|PATCH /v1/tenants/{slug}` (segment length 3, segments 0="v1", 1="tenants", 2!=empty, method GET-or-PATCH, `:245-256`)
- `POST /v1/tenants/{slug}/complete` (length 4, action="complete", `:258`)
- `POST /v1/tenants/{slug}/retry` (length 4, action="retry", `:261`)
- `POST /v1/tenants/{slug}/invitations` (length 4, action="invitations", `:264`)
- `GET /v1/tenants/{slug}/status` (length 4, method=GET, action="status", `:267`)
- `GET /v1/tenants/{slug}/invitations` (length 4, method=GET, action="invitations", `:270`)

**Wrap-up constraints on seam 1:** methods OrdinalIgnoreCase, path segments Ordinal, `Split('/', RemoveEmptyEntries)` — trailing slash and empty-segment collapse are admitted today and remain admitted after widening (frozen byte-for-byte). No regex is interpreted; no new slug semantics; the existing one-line predicate Logic is all the perimeter change.

The admission **never** fires on a route whose own-row boundary is removed by a future amendment without an enabling ADR. New admission widens by a new sibling ADR; never by an implementation's regex drift.

**Alternatives rejected:**

1. **Widen to every request on the tenant origin (rejected).** Every call with a bootstrap bearer would bypass; no gate remains.
2. **Mint a new perimeter class (`AdminSurfaceOrigin.Saas`) just for localhost (rejected).** A perimeter for one host is an allowance that drifts at the first reorganisation.
3. **Switch the venue's admin origin to operator for localhost (rejected).** Contradicts the 2026-11-19 user ruling verbatim ("it is both platform and tenant").
4. **Widen only the auth (session-bypass) leg, not the CSRF (bootstrap-bypass) leg (rejected).** A bootstrap POST on the tenant origin would 400 by token mismatch at the CSRF middleware; the two legs share the predicate — they widen together or not at all.
5. **Widen `TenantAdminRouteFor` rather than `IsBootstrapJourneyForOrigin` (rejected).** `TenantAdminRouteFor` is the post-session allowlist; the SaaS lane is a token-authorized presence, not a session.
6. **Re-express the own-row set as a true regex at `[^/]+` semantics (rejected).** The predicate and the test suite run on the Split carrier today; a regex rewrite is out of scope, out of discipline, and would invalidate the existing tests without need.

### D2 — ADR-025's first-admin invite shape rides unchanged; D8's accept-to-session remains the founder's transition; B1 = operator-managed per 2026-11-19 user's ruling; anonymous signup forbidden.

The SaaS wizard at `apps/admin/src/app/onboarding/*` is founder-facing. The founder presents a bootstrap-nested credential minted out-of-band by `admin b1 mint-bootstrap` (b1 tooling); it never grants tenant scope by itself, and it binds to the founder's chosen tenant at first `POST /v1/tenants` (the JTI→tenants.id binding is recorded to `BootstrapRegistry` at exactly-once). The transition from token-presence to tenant-scope happens **at invite-accept** on the existing tenant-origin accept path (`/v1/invitations/{token}/accept`, TKT-316o boundary), never at create-tenant. This ADR does not widen any admission for the invite-accept path: it is governed by D8 today, byte-frozen here.

**What this rules out:** a b1-only-capped perimeter expanding to tenant-scope without an invite accept; anonymous self-signup at the admin origin; a public signup page. The SaaS lane here serves the privileged founder/sales-tenant flow only.

**Alternatives rejected:**

1. **Widen D8 to admit anonymous self-signup at the admin origin (rejected).** A different audience; against the 2026-11-19 user ruling ("no signup page for b1 operators; it stays manual until further notice").
2. **Widen the admission to tenant authority (rejected).** The bootstrap and the tenant session carry distinct trust classes; D8's accept-to-session-creation transition pins that.
3. **Auto-mint a tenant-scoped session on `POST /v1/tenants` (rejected).** The founder still needs to accept an invite explicitly; the seam D8 pins is the invite-accept ceremony, never a silent session.
4. **Introduce a `b1.editor` audit class (rejected).** ADR-004b D6's closed-world discipline forbids it; the founder rides `b2.org_admin` (the existing bucket for founder-class attribution).

### D3 — Seam 2 of 2 (handler admit): `AdminTenantScope.RequireMatchingTenant` admits a sessionless bootstrap presence on the own-row set when the bound JTI's own-row matches the path slug. No other own-row calls pass sessionless.

`RequireMatchingTenant(context, slug)` (`AdminEdgeMiddleware.cs:366`) gains a third branch, placed after the operator-origin short-circuit and before the session-only fail-closed. The shape:

```
if (origin.Value == AdminSurfaceOrigin.Operator) { return true; }   // unchanged

// D3 admission — sessionless bootstrap on the own-row set
if (AdminEdgeHttp.HasBootstrapBearer(context)
    && AdminEdgeEndpoints.IsBootstrapJourneyForOrigin(method, path, origin))   // D1 widened
    && IsOwnRowMatch(context, slug, out _))                                    // D3 below
{
    return true;
}

// Session-bound tenant pathway — unchanged
…
```

`IsOwnRowMatch` executes, in order:

1. Parse and validate the bearer via `authz.ValidateBootstrapCredential` (the same core call the gRPC journey layer makes; the registry must be wired in the edge) — refuse on any error;
2. Resolve the tenant row by `slug` via the same `Tenants.FindBySlug` surface the journey layer uses — refuse on missing/unknown slug with the pinned byte-identical refusal (`RejectWithGeneric404Async`'s body — never the 403-vs-404 differential for cross-tenant probing);
3. If the validated session is `BoundTenantID != ""`, return `session.BoundTenantID == tenant.ID` (exact if bound) — refuse otherwise with the byte-identical refusal;
4. If the validated session is `BoundTenantID == ""` (the create-path case), return `true` for the one-standing unbound-own-row case (orphan create authorization; `POST /v1/tenants` only) and refuse every other own-row call;
5. The comparison is Ordinal on parsed UUIDs; no string fallthrough/guessing;
6. No session pop-in: under D3 admission the handler runs with `SessionOf(context) == null`; handlers that require session information read `BootstrapSession` off `Items` instead (this ADR mandates the implementation pin the `Items` carrier under a named key and handlers opt-in without changing their existing session-bound path);

The own-row admission in D3 covers exactly the same nine routes D1 admits. If `IsOwnRowMatch` returns true and the own-row call is not in the `IsBootstrapJourneyForOrigin` set, the normal session-bound path runs; if sessionless and outside that set, the existing 404 deny fires unchanged.

**Why two seams.** Neither D1 nor any single-edge change delivers end-to-end reach:

- D1 alone: edge lets the bearer through; handler denies; perimeter is ornamental.
- D3 alone (widening handler only): edge never forwards sessionless bearers on state-changing routes (the CSRF middleware's own bootstrap bypass is dead at D1 before D3; the auth middleware session-bypass dead at D1); the handler would never run.
- Both D1+D3 (and D4, D5): authenticated-founders reach stable reach.

### D4 — Oracle collapse: the sessionless admission never exposes the cross-tenant 403-vs-404 differential of `RetryTenant`; unbound/bound mismatch and unknown-slug are denied with the identical body.

`RetryTenant` currently carries zero slug gate at the edge, and the service returns 404 (tenant not found) vs 403 (not your wizard row) — a cross-tenant existence oracle leak for any frog-tasting adversary. Under D3 admission, the retry path returns **byte-identical** to the existing unknown-slug refusal (`RejectWithGeneric404Async` body) for every negative case. The positive (bound-founders-own-row) retry case returns the existing retry envelope with no body drift from what the session-bound path produces today.

`GetTenant`, `PatchTenant`, `GetTenantStatus`, `CreateInvitation`, `ListInvitations`, `CompleteTenant` carry no semantic change beyond the reach parity they gain under D3; each handler's internal behaviour rides the same `authorizeRow` surface the gRPC layer uses, which already covers `BoundTenantID` and subject-vs-registry bind; nothing bypasses it.

### D5 — Audit emission: an admission or refusal at this boundary emits exactly one row, with the tuple shape pinned to ADR-008a D3 (event id hash, route, result class, decision verdict, `created_at`), scoped to the founder bucket; no new audit class is minted.

`AdminJourneyAudit.cs`'s existing sink emits nothing today for sessionless bootstrap admissions (the session check early-return). This ADR pins the emission at the boundary:

- **Shape:** action `tenant.enrollment_admission` (pinned at the implementation ticket; NOT invented here, NOT re-rolled at the voyage), outcome `accepted|refused`, `tenant_slug=<slug>` carried in the detail pair `<slug>=`, `claimant=b2.org_admin` (founder bucket), scope `tenant_market`;
- **Legs:** one emission per call, never batched, never skipped on the refused path, never fired on error paths that occur before the predicate is known;
- **Pinned name owed at implementation:** `tenant.enrollment_admission` is a proposed pin; if the implementation lane re-verifies that the chosen label does not exist in the D6 vocabulary and introduces it as a new bucket/action/tuple shape, that is a separate user ruling and ADR — never silent. Until the implementation ticket's reviewer verdict lands, the emission shape above is structural pin: an audit row, the shape, the bucket — never a silent pass, never an empty row.
- **Truth discipline:** the emission fires on D3 admission and D3 refusal alike, before the gRPC forward; a gRPC forward failure downstream audits in the existing journey audit path as today, never silence.

**When the emission is impossible** (audit sink nil): the admission fails closed to byte-identical 404; the audit leg never enters the silent-admit path; a missing row means a closed handle, not a missing receipt.

## Alternatives rejected (combined)

1–6 (D1) and 1–4 (D2) as above; plus:

7. **Edge-only admission (D1 without D3/D4/D5) (rejected).** The six slug-scoped handlers still deny; the perimeter is theater.
8. **Handler-only admission without the edge widening (rejected).** The CSRF middleware and the auth middleware's session-bypass both gate on the edge predicate; the handler never runs to check its own bound row.
9. **Unconditional sessionless admit on the own-row set, no bound-JTI check (rejected).** Any holder of a bootstrap credential (whether minted for them, stolen, or mis-pasted) reads any row named by any slug; this defeats the perimeter integration by request shape.
10. **Bound-JTI compare without the create-path allowance (rejected).** A b1 founder minting their first tenant needs the create verb without a tenant-bound JTI yet; requiring binding would block the exact path D2 retains.
11. **Bound via `Subject == founder-of-tenant-row` without touching `BootstrapSession` (rejected).** `authorizeRow` already gates it at the service layer; recomputing at the edge duplicates the authority, invites drift, and doubles the cost.

## Deferred (owner · blocks · trigger)

| Item | Owner | Blocks | Trigger |
|---|---|---|---|
| Implementation ticket cut under TKT-316 (guard) — the ticket carries AC pinning D1+D3+D4+D5 byte-for-byte | ticket owner (PM cut, backend-dev implement, backend-lead review) | everything in this ADR | the dispatch word |
| Three-test re-pin (`TestBootstrapOriginScopedTests` inverted, plus four new subtests pinning D4 404-byte-identical on refuse) | backend-dev | the Done gate | implementation review |
| Audit action name pin — `tenant.enrollment_admission` is proposed-pinned here; implementation lane may rule against and cut a sibling pin; never silent | implementation lane | nothing beyond the name | implementation review |
| `RequireMatchingTenant` refactor for the D3 carrier under `Items[XxxKey]` | implementation lane | nothing beyond the handler change | implementation review |
| Token HTTP surface for the founder to view attachment lineage in their walk (not pinned here; an after-ticket addition if ruled) | — | — | user ruling |
| Any pre-existing carry through the seam (e.g., `/v1/passport/refresh` admits sessionless today — unrelated) | (out of scope) | (nothing) | (never) |

## Exposure

**Admit class explicitly:** sessionless bootstrap bearer + own-row set admission, with a bound-JTI check at the handler gate. Failures fail closed at every seam.

**Fail-closed blockers explicitly named:**
- The bearer fails parse/validate → refuses at D3 step 1 with byte-identical 404.
- The slug names no tenant → refuses at D3 step 2 with byte-identical 404.
- The bearer is unbound; own-row call is not `POST /v1/tenants` → refuses at D3 step 4 with byte-identical 404.
- The bearer is bound; the binding does not match → refuses at D3 step 3 with byte-identical 404.
- The own-row call is outside the D1 set → falls through to the session-bound path, which fails at the existing deny posture (untouched here).

**Residual exposure (stated, not waved through):**
- A pre-bound valid bearer bound to row R issuing calls against R is still a benign own-row read/write with no prior owner pin — but that is exactly the SaaS wizard's founder transition; the founder holds this trust by construction after `admin mint-bootstrap`. The redaction applies: nothing logs the bearer; only the hash/subject is carried; nothing echoes the raw credential.
- A cross-tenant probing attempt (bound to tenant A, calling `PATCH /v1/tenants/B`) returns byte-identical 404 — never 403 — per D4. The journey layer's `authorizeRow` continues to run as the innermost check; D3 is the outermost bound. An adversary with a stolen bearer for row A can send requests at `tenant_a`'s rows from any route shape — but that's exactly what the b1 operator already does on the operator origin today (ADR-025 §1), and the same bearer is the same credential the mint issued to them; this ADR makes no new privileges.
- An un-bound bearer on `POST /v1/tenants` is an orphans-only permission — it creates, it never mutates.

**What a reviewer may rule is too wide here:** nothing — this ADR widens exactly the own-row set, no more. If the implementation detects the same own-row admission admits any class beyond own-row, that is a defect finding and this ADR's outcome is `REJECTED`, not iterated.

## Decision log (reasoning; append-only)

| Date | Decision | Reasoning | Alternatives rejected |
|---|---|---|---|
| 2026-11-19 | **Draft — cut as a lettered sibling of accepted ADR-027; scope is the single predicate question; no other clause moves** | Lettered sibling is the correct form for an additive decision under this parent discipline; a whole-amendment draft risks re-opening budget on already-accepted boundaries. | Editing ADR-027 in place (rejected — accepted ADRs roll back by supersession, never quiet edits); a whole-amendment revision proposal (rejected — same reasons); bundling other SaaS-lane findings (rejected — separate decisions). |
| 2026-11-19 | **User ruling (2026-11-19, verbatim): `the origin has always been localhost: it is both platform and tenant` / `A — tenant origin + bootstrap admitted` — recorded verbatim as the mandate** | The user chose option A from a menu: "A — tenant origin + bootstrap admitted". The SaaS lane at `apps/admin:3002` requires the bootstrap-bearer to reach the SaaS wizard's own-row routes; the paste evidence parity falls out of this ruling. | Re-running the menu at a later date (rejected); interpreting the ruling as a mandate for anonymous SaaS signup (rejected); widening the admission beyond own-row (rejected). |
| 2026-11-19 | **D8's accept-to-session-creation boundary rides unchanged; the founder's transition happens at invite accept — never at create-tenant** | Without this clause, an admission change would drift into granting tenant authority from outside an accepted invite. | Silent gap (rejected); bundling to a single clause leaving founder authority unpinned (rejected); automatic session creation on create-tenant (rejected). |
| 2026-11-19 | **B1 retains b1 manual bootstrap — "no sign-up page for b1 operators; it stays manual until further notice" (verbatim, 2026-11-19)** | The user explicitly pinned the founder entry mechanism as manual `admin b1 mint-bootstrap` out-of-band; no anonymous flow. | Anonymous SaaS flow (rejected); public signup (rejected); an email hint coupling to ticket/claimant (rejected). |

**2026-11-19 — Add-by-addition re-review rows (by addition; ADR never rewritten in place):**

| Date | Decision | Reasoning | Alternatives rejected |
|---|---|---|---|
| 2026-11-19 | **F1 + B2 (the Route D2 six-class finding) folded: D1 (edge-only OR-Tenant) is paired with D3 (handler admit) + D4 (oracle collapse) + D5 (audit emission) — the single-seam widening as originally cut was incomplete and structurally non-functional end-to-end** | Security's finding (verbatim at re-review): only `POST /v1/tenants` and `POST …/retry` would respond on own-row under D1 admission; the other six slug-scoped handlers call `RequireMatchingTenant` at the top of the body — a sessionless bootstrap presence returns false — every own-row slug-scoped route returns the byte-identical 404 regardless. Backend-lead's finding of the own-row predicate's regex characterization (wrong: `Split` semantics, not `[^/]+`) confirmed the existing test suite pins this behavior already (`BootstrapOriginScopedTests.cs:81,95,117`). | Edge-only admit (rejected — the single-seam admit is ornamental; no reach; backend-lead's rejection letter); handler-only admit (rejected — without D1 the CSRF middleware and the auth middleware's session-bypass would never forward sessionless bearers to the handler seam); Sluice approach (rejected — untestable, nondeterministic admits, different at every call); widen TenantAdminRouteFor (rejected — would pre-filter for unauthenticated, contradicts the founder transition). |
| 2026-11-19 | **D4 adds the byte-identical refusal on the negative axis — the sessionless admit is the positive-class admit; the negative axis returns the same bytes as unknown-slug at every step of D3** | Cross-tenant probing under this admission would otherwise leak the 403 vs 404 distinction via `RetryTenant` today; with D4 it cannot. The own-row admission passes safe admits and 404s everything else; the perimeter holds whatever the handler does. | 403 differential (rejected — a cross-tenant oracle); 422 special-case (rejected — same class); "trust the custody seam entirely" (rejected — observers behind the seam may not trust). |
| 2026-11-19 | **D5 pins emission as a precondition of admission — a standalone Audit record is owed; the emission shape rides the D6(f) discipline unchanged** | The audit seam must include this class; otherwise every admission in this class would be invisible to the operator. The shape and bucket follow ADR-008a D3 (hash, route, result class, verdict, created_at), tenant_slug in the detail, founder bucket; the action name is pinned at the implementation ticket owing its existence. | Silent admit (rejected — operator loses visibility); per-route emission alternatives (rejected — not invariant); a new audit class (rejected — ADR-004b D6 closed-world discipline). |
| 2026-11-19 | **F4 commit: existing pin stayed (every claim of own-row reached reachability); the Deferred set now lists every deferred piece with owner, blocks, trigger** | This closes both reviewers' E-bar findings; no Deferred item lists without all three. | Leaving the E-bar deficient (rejected); list-without-owner (rejected); vague triggers (rejected). |

## References

- [ADR-027](./ADR-027-b1-admin-surface-separation.md) — accepted; D8 two-origin separation; D4; D6 six findings folded as requirements.
- [ADR-025](./ADR-025-tenant-isolated-identity.md) — accepted; §3/§4 audience discipline; §5 first-admin invite shape.
- [ADR-041](./ADR-041-tenant-admin-journey-transport.md) — accepted; SaaS transport pin narrative; D10 carrier.
- [ADR-008a](./ADR-008a-connect-adoption-tenant-marketplace.md) — accepted; D3 VerdictOnly audit ceiling.
- [apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs](../../apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs) — `IsBootstrapJourneyForOrigin` (cited), `IsBootstrapJourneyOperator` (frozen), `IsTenantAdminRouteFor` (unchanged).
- [apps/ops/AdminEdge/AdminEdgeMiddleware.cs](../../apps/ops/AdminEdge/AdminEdgeMiddleware.cs) — `AdminTenantScope.RequireMatchingTenant` (D3 home), `SessionOf` (session retrieval), `RejectWithGeneric404Async` (byte-identical refusal pinned at D3, D4), `RecordSlugMismatch` (tenant_audit entry — used for D3 refusals when a comparible session is present).
- [apps/ops/TenantJourney/TenantJourneyEndpoints.cs](../../apps/ops/TenantJourney/TenantJourneyEndpoints.cs) — handler call sites for `RequireMatchingTenant`; `CreateTenant`, `GetTenant`, `PatchTenant`, `GetTenantStatus`, `CreateInvitation`, `ListInvitations`, `RetryTenant`, `CompleteTenant` (admit-critical subset pinned at D3).
- [apps/core/internal/journey/service.go](../../apps/core/internal/journey/service.go) — `authorizeRow` (`:379-394`), `authorizeCreate` (`:352-366`), `bind` (`:396-409`) — the service-layer seam every own-row call hits; the `BoundTenantID` compare + registry lookup are the innermost own-row discipline.
- [apps/core/internal/authz/bootstrap.go](../../apps/core/internal/authz/bootstrap.go) — `ValidateBootstrapCredential` (`:411-510`); `BootstrapSession` (`:386-401`) carries Subject, JTI, BoundTenantID, Expiry, IssuedAt — the carrier the edge can consume for D3.
- [apps/ops/Tests/BootstrapOriginScopedTests.cs](../../apps/ops/Tests/BootstrapOriginScopedTests.cs) — the pinned pre-admission contract; the implementation ticket re-pins the three assertions by addition (inverted to admitting) in that suite's own commit.
- [ADR-008a D3](./ADR-008a-connect-adoption-tenant-marketplace.md#d3) — audit ceiling: event id hash, route, result class, decision verdict, `created_at` — the shape the D5 emission rides.
- [TKT-277](../tickets/TKT-277-adr027-admin-surface-replacement.md) — parent family of the admin-surface work.
- [TKT-316](../tickets/TKT-316-tenant-admin-onboard-mockup-family.md) — SaaS lane family; this ADR's sibling ticket is cut under TKT-316 rather than TKT-277.

## Review record

| Date | Reviewer | Verdict | Notes |
|------|----------|---------|-------|
| 2026-11-19 | security | REQUEST-CHANGES | Findings 1-7 class-ledgered; scope ruled not byte-true; two additional clauses owed (sessionless not reachability beyond own-row; audit absence; 403-vs-404 oracle; D8 tension not named). Addressed at by-addition revision 2026-11-19T09:00+0800. |
| 2026-11-19 | backend-lead | REQUEST-CHANGES | Grade E-C by floor; own-row predicate characterization; missing Deferred shape; dead-end `D8a` cross-reference. Addressed at by-addition revision 2026-11-19T09:00+0800. |

## Acceptance

| Date | Actor | Action |
|------|-------|--------|
| (pending) | user | Acceptance is the user's act (`reviewed` → `accepted` is user-only, per `docs/adr/README.md`). No agent sets `accepted` on this ADR. |
