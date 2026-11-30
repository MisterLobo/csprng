# ADR-027: B1 admin web surface separation

- **Status:** accepted
- **Tags:** architecture, security, frontend
- **Date:** 2026-09-30
- **Linked ticket:** `docs/tickets/TKT-049-tenant-journey-impl.md` (re-scope waits on acceptance); `docs/tickets/TKT-273-adr027-service-topology-amendment.md` (this amendment)
- **Author:** architect · **Reviewers:** security, frontend-lead — named by the tags above.
- **⚠ ESCALATED, NOT SELF-CERTIFIED — a third structural reviewer is owed.** `ADR-029-settlement-merchant-of-record.md` precedent: the author of this ADR is `architect`, and `architecture` is one of its tags, so the structural-review slot is filled by the author. A non-author structural review (named by the Supervisor or the user) is required before `reviewed`. Until one is named, `Status` stays `draft`.
- **ESCALATION DISCHARGED (2026-10-19).** `backend-lead` served as the non-author structural reviewer this note requires and returned ACCEPT — pass-2, on the final post-revision text — recorded in the Review record below alongside security's and frontend-lead's pass-2 ACCEPTs. The condition above (until one is named, `Status` stays `draft`) is met, so `Status` promotes to `reviewed`. The original escalation text is preserved as the record of why the third verdict was owed; this line records its discharge only. `accepted` remains the user's decision alone.
- **Supersedes nothing.** Implements ADR-025 §4 (no cross-regime confusion) and ADR-011 (provisioning journey) at the client-surface layer; amends neither.

## Purpose

Tenant onboarding spans two trust regimes — B1 operator provisioning and tenant-participant participation — and today both are scoped to the single public web client (`apps/web`), sharing one auth state, one session store, one deployment, and one CSP. That single-origin mix reproduces ADR-025 §4's "no cross-regime confusion" prohibition at the surface layer: every future feature must remember which regime it serves, operator endpoints ship to every consumer download, and operator actions are a flag away from participant confusion in audit. The problem needs deciding now because the design lane already models the two surfaces as distinct (`docs/design/onboarding/admin-console-*` vs `client-*` / `tenant-step*` mockups), but implementation does not — so each un-reviewed feature inherits regime mixing by default.

## Audience

- **architect (author):** owns the surface split, the seam, and the edge topology; owns this ADR text.
- **security:** reviews regime separation, session/origin isolation, audit attribution, and the operator-auth perimeter; returns ACCEPT/REQUEST-CHANGES and accepts the decision.
- **frontend-lead:** implements the dedicated `apps/admin` client (Next.js, Nx-generated) and keeps all participant journeys in `apps/web`; owns the seam implementation and the shared-component strategy.
- **backend-lead (TKT-049):** owns the linked ticket and routes operator vs participant acts to the correct surface at implementation; to add this ADR to its linked-ADRs list (linkage to be kept symmetric — see Deferred).

## Context

Tenant onboarding spans two trust regimes. B1 platform vendor staff provision tenants and issue first-admin invites — cross-tenant operation is their job function (ADR-025 §1). Tenant admins then accept invites and run the org/team/billing wizard as _users_ of the marketplace. Today both journeys are scoped to the single public web client (`apps/web`), which also serves consumer/provider signup, booking, and discovery. One client therefore holds operator provisioning flows and tenant-isolated participant flows in one auth state, one session store, one deployment, one CSP.

That is the exact shape ADR-025 §4 forbids at the identity layer ("no cross-regime confusion") reproduced at the surface layer: every future feature must remember which regime it serves, provisioning endpoints ship to every consumer download, and admin actions are a flag away from participant confusion in audit. The design lane already treats the surfaces as distinct (`docs/design/onboarding/admin-console-*` vs `client-*` / `tenant-step*` mockups); implementation does not.

## Decision

Stand up a dedicated B1 admin web client (`apps/admin`, Next.js, Nx-generated) as the SOLE surface for operator acts. The main web client keeps all participant journeys.

| Actor act                                                | Surface         | Rationale                                                                   |
| -------------------------------------------------------- | --------------- | --------------------------------------------------------------------------- |
| Provision tenant, suspend/resume/delete tenant           | admin client    | Operator-only; privileged, audited, allowlistable                           |
| Issue first-admin / sales invite, B1 pending-admin queue | admin client    | Pre-provisioning; no tenant exists yet (ADR-025 §5)                         |
| Operator admin keys and audit signers                    | admin client    | Cross-tenant read and admin signing is the operator job function; bounded by ADR-024/ADR-001 |
| Accept invite, run org/team/billing wizard               | main web client | Tenant admin acts as a _user_; journey UX belongs with marketplace surfaces |
| Consumer/provider signup, booking, discovery             | main web client | Unchanged                                                                   |

Seam test: the invite-accept boundary. Everything before accept (provision, invite) is admin-client; everything from accept on (enrollment ceremony per ADR-025 §5, wizard, team, billing) is main-web. Any future feature is routed by one question — _is the actor operating or participating?_ — and operating acts never ship in the participant bundle.

Session posture: separate origins, separate auth state, separate sessions. Operator auth integrates once (operator IdP/allowlist per deployment); participant auth untouched. `apps/ops` (C# gRPC) remains the API backplane for both; this ADR decides surfaces, not services — no ops-service change. The dedicated admin client is served from its own Next.js deployment/origin and consumes `apps/ops` only as a gRPC backplane, so the operator-origin edge contract is a single, self-contained replication of TLS, operator auth, and allowlisting (see Edge topology).

## Alternatives rejected

1. **Operator flows in the main web client behind role flags** (rejected: flags are discipline, not structure; ships privileged paths to every consumer; audit attribution by flag).
2. **Provisioning UI inside `apps/ops`** (rejected: category error — `apps/ops` is the gRPC backplane, not a UI surface; would bolt web serving onto the privileged service).
3. **Single client with path-based separation (`/admin/*`)** (rejected: same origin, same session store, same bundle, same deployment — separation by URL prefix inherits every confusion mode above while looking decided).

## Edge topology (recorded 2026-09-30, supervisor)

Admin traffic sits BESIDE the gateway, not behind it — this is the existing topology, not a change: `apps/ops` listens separately (HTTP `:8082`, gRPC `:50054` per `apps/ops/env.example` and `docs/architecture/ports.md`; the Kubernetes container binds the shared in-cluster port `:8080` on a distinct ClusterIP service), the gateway carries no ops routes, and infra deploys ops as its own workload. Routing operator traffic through the public front door would reintroduce regime mixing one layer down (a second auth regime plus B1 tenant-scope exemptions inside tenant-channel middleware) and couple gateway compromise to operator capability.

Constraint: services stay separate (own listeners, credentials, network policy, audit). A shared edge is permitted ONLY as host-based routing (`admin.host → ops`, `app.host → gateway`) with no service coupling behind it. The admin path replicates minimally what the gateway provides for public traffic: TLS, operator auth, allowlisting. The gateway MUST NOT gain operator routes.

## Consequences

### Positive

- Cross-regime confusion becomes structurally unrepresentable instead of review-dependent; unlinkability (ADR-025 §2) gains origin-level enforcement (no shared cookies/storage between operator and participant contexts).
- Provisioning endpoints leave the public bundle: smaller attack surface, allowlist/VPN/CSP options that cannot apply to the marketplace client.
- Audit attribution by construction (operator acts occur only in the operator surface).
- TKT-049 splits cleanly along the seam (wizard stays, provisioning moves with a named handoff).

### Negative

- Second Next.js deployment + operator auth integration (bounded: admin console UI barely overlaps consumer UI; shared components via the existing workspace pattern).
- Short-term duplication of shell concerns (layout, error pages) until the shared library covers both.

## References

- [ADR-011 — Tenant Provisioning Journey](ADR-011-tenant-provisioning.md)
- [ADR-025 — Tenant-isolated identity](ADR-025-tenant-isolated-identity.md)
- [ADR-001 — E2EE scope and key hierarchy](ADR-001-e2ee-key-hierarchy.md)
- [ADR-024 — Audit trail architecture](ADR-024-audit-trail-architecture.md)
- `apps/ops/env.example` and `docs/architecture/ports.md` (ops listener ports for the Edge topology)

## Deferred

| Item | Owner | Blocks | Trigger to revisit |
| --- | --- | --- | --- |
| Operator admin keys / audit-signer operations the admin surface may perform (scope of the "keys" row) | security (acceptor) | Exact allowed operator-key actions in the admin console; audit policy for cross-tenant signer access | Before implementing the operator keys / audit-dashboard feature |
| Shared layout/error-page components between `apps/admin` and `apps/web` (deduplication of shell concerns) | frontend-lead | First genuine shared-shell need beyond the Nx workspace pattern | When the second shared component is required |
| `ops.yaml` / `ops-config` alignment with the declared `:8082`/`:50054` listener ports (manifest currently declares container port `:8080` and a ConfigMap that does not exist) | devops-deploy | Deploying `apps/ops` from the committed kustomize at the declared ports | Next ops deployment or infra ticket |
| Symmetric linkage: `TKT-049` linked-ADRs list to include this ADR | backend-lead (TKT-049) | Auditably symmetric ADR ↔ ticket linkage | When TKT-049 is next edited |

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-10-19 | security | REQUEST-CHANGES (6 items, 2 High) — pass-1 verdict on PRE-REVISION text | **Item 1 (High) — two populations, one origin; no authZ/session model.** D4:222 stated "one deployment, one auth perimeter, one audit lane for the entire admin surface" as a benefit — the mixing ADR-027 exists to prevent. **ADDRESSED:** new D8 encodes the user's ruling (two origins within the admin surface, separate auth perimeters, separate session stores, allowlist-vs-tenant-scope authorization); D4's "one deployment" corrected to "one API deployment." **Item 2 (High) — D5:252 vs D6(e):270 contradiction** (authenticated vs unauthenticated accept). **ADDRESSED:** settled on D6(e)'s reading (the token is the capability per TKT-050); D5's parenthetical fixed. **Item 3 (Medium) — D3:210 stale flag** contradicting D6(a)'s OPAQUE-first pin. **ADDRESSED:** note rewritten — mechanism pinned, only parameter values open. **Item 4 (Medium) — ADR-027:62 audit attribution by surface no longer suffices.** **ADDRESSED:** D6(f) per-identity attribution; `:62` named in the supersession table. **Item 5 (Low) — D6(d):268's ADR-005 pointer** (scope narrowed by the correction row). **ADDRESSED:** mesh/gateway posture cited directly. **Item 6 (Low) — D6(b):264 "all three" vs five-item list.** **ADDRESSED:** count corrected. |
| 2026-10-19 | frontend-lead | ACCEPT — pass-1 verdict on PRE-REVISION text | No items raised. **Recorded with the explicit caveat that the text was revised after this verdict** (the R7 two-origin ruling, D8, and the dispositions above): this is a pass-1 ACCEPT and does NOT by itself satisfy AC3 — a pass-2 ACCEPT against the final text is owed. |
| 2026-10-19 | backend-lead (non-author structural reviewer) | REQUEST-CHANGES (4 items) — pass-1 verdict on PRE-REVISION text | **Item 1 — Decision `:30` first sentence** ("apps/admin … SOLE surface for operator acts") vs D4:222 ("one deployment … for the entire admin surface") — unresolved, not merely unnamed. **ADDRESSED:** supersession-table row — the admin surface is TWO deployments (Next.js UI `apps/admin` + C# API edge `apps/ops`); D4's claim corrected to "one API deployment"; `apps/admin` remains the sole UI surface. **Item 2 — Session posture `:42`** ("this ADR decides surfaces, not services — no ops-service change") contradicted by D3/D4. **ADDRESSED:** named superseded in the table. **Item 3 — Session posture `:42`** ("served from its own Next.js deployment/origin") vs the two-deployment shape. **ADDRESSED:** named in the table — own UI deployment stands; served from both admin-surface origins (D8). **Item 4 — Alternatives `:47`** ("would bolt web serving onto the privileged service") partially contradicted — ops now serves HTTP. **ADDRESSED:** named in the table — no-UI-in-ops stands; no-web-serving superseded by D3/D4. |
| 2026-10-19 | security | ACCEPT — pass-2, on final post-revision text | All six first-pass items verified addressed: D8 encodes the user's two-origin ruling (two origins within the admin surface, separate auth perimeters, separate session stores, operator-allowlist vs tenant-scope authorization); D4's "one deployment" corrected to "one API deployment"; D5's accept parenthetical settled on D6(e)'s token-as-capability reading; D3's stale auth-mechanism flag reconciled with D6(a)'s OPAQUE-first pin; D6(f) per-identity audit attribution, ADR-027:62 named in the supersession table; D6(d) re-cited to the mesh/gateway posture; D6(b)'s count fixed. Adversarial test on the new D8 two-origin model: the separation is real, not nominal — the origin boundary enforces browser-level cookie isolation; the per-origin auth models (operator allowlist vs tenant tenant-scope) are structurally different; the session stores are separate. Disclosed residual risk (acceptable, bounded, not blocking): both origins are served by the same `apps/ops` process, so a process compromise would expose both auth paths. Non-blocking implementation detail: the amendment does not specify how `apps/ops` distinguishes which origin a request arrived on at the application layer. |
| 2026-10-19 | frontend-lead | ACCEPT — pass-2, on final post-revision text | Confirmed against the final text: one Next.js deployment (`apps/admin`) served from both admin-surface origins; the per-audience accept split (providers on the marketplace surface, admin-role and first-admin invitees on the admin surface) is coherent; the recommendation notes give enough to build against. Three non-blocking implementation details owned by frontend-lead: (1) origin-aware middleware — host-header detection applying the right perimeter and cookie namespace per origin; (2) which origin serves the accept page — most naturally the tenant origin, for same-origin cookie setting; (3) the shared-component/route strategy across the two origins. |
| 2026-10-19 | backend-lead (non-author structural reviewer) | ACCEPT — pass-2, on final post-revision text | Verified against the final text: all five new supersession-table rows are correctly characterised; every parent clause in lines 1-100 walked, with no contradicted clause unnamed; append-only integrity confirmed; ADR-005 not resurrected (the basis withdrawal stands); the frozen-reference testing obligation (C# reimplementation tested against the frozen NestJS reference spec, field by field) is still checkable. |

## Decision log (append-only)

Record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row naming what it replaces.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-09-30 | B1 admin acts get a dedicated web client; tenant participation stays on main web; seam is the invite-accept boundary | Trust function differs by actor (ADR-025 §1, §4): operators are cross-tenant by job, participants isolated with unlinkability (§2). One surface mixes regimes in auth state, bundle, and audit; two origins enforce the split structurally. Pre-provisioning acts (no tenant exists, ADR-025 §5) cannot live in a tenant-scoped client at all. | Single client + flags; UI in `apps/ops`; path-prefix separation (see above) |
| 2026-10-19 | Amendment: operator HTTP edge is a dedicated NestJS service beside the gateway (D1); operator half of journey REST APIs moves to it (D2); TKT-049 2026-09-12 single-public-origin placement superseded for operator traffic (D3) | ADR-027 decided surfaces but said "decides surfaces, not services — no ops-service change," leaving the browser-can't-speak-gRPC gap open. The Edge topology already fixes the frame (beside the gateway, host-based routing, no operator routes on the gateway); the operator HTTP service is the minimal shape that satisfies all invariants. The frozen contract was frozen in NestJS (TKT-049) and is tested; a C# port risks contract drift for zero architectural benefit (ops is a gRPC backplane per ADR-005, not a public HTTP surface). The single-public-origin placement (TKT-049) is superseded for operator traffic because the trust-boundary decision (ADR-027) wins over the operational-convenience decision; frozen contract fields are untouched. | grpc-web proxy in front of `apps/ops`; operator REST routes on the gateway; operator REST routes on `apps/ops` HTTP port; C# port of the frozen contract to `apps/ops` |
| 2026-10-19 | Correction to this amendment: the operator-edge routing supersedes ADR-027's `admin.host → ops` clause (named by the new supersession table); the ADR-005 basis for rejecting `apps/ops` was withdrawn as a misapplication | Two defects in the amendment text as first written are corrected here, append-only — the parent's text above and the earlier decision-log rows are not edited. (1) The amendment cited ADR-005 ("HTTP on ops is probes/metrics only") as a basis for rejecting `apps/ops`. That citation is withdrawn: ADR-005 is titled "HTTP and gRPC dual-server runtime" and its text is explicitly about the CORE runtime — `csprng/core` serves gRPC and HTTP from the same process, `:8080`/`:50051`, every reference pointing at `apps/core`. It governs core's ports, not ops's. ops's own surface is its own: HTTP `:8082` (code default) / `:8083` (host) and gRPC `:50054` per `docs/architecture/ports.md:43-44,58`, with the HTTP port serving health/metrics plus platform-matching (TKT-061). The rejection of `apps/ops` now rests on the reason that survives: the frozen journey contract is TypeScript (TKT-049), so a C# port is pure contract-drift risk for zero architectural benefit. (2) The amendment routed admin traffic to the operator edge (`admin.host → operator-edge`) while ADR-027's own earlier text still asserted `admin.host → ops` un-annotated — an internal self-contradiction the first text never named. The new supersession table names every contradicted clause by reference, per the repo's append-only amendment convention (ADR-023, ADR-007): the Session-posture backplane clauses are superseded for the operator half, `admin.host → ops` is superseded to `admin.host → operator-edge` (the `app.host → gateway` half stands), and ops's listener facts stand but are no longer the admin-traffic target. The Edge-topology invariants — beside the gateway, no operator routes on the gateway, services stay separate, shared edge only as host-based routing with no coupling, admin path replicates TLS/operator auth/allowlisting — are PRESERVED unchanged and still bind the new service. | Editing the parent's earlier clauses in place to remove the contradiction (rejected: the amendment convention reaches superseded clauses by reference only — neither ADR-023's nor ADR-007's amendment edits the parent's text); rewriting the original 2026-10-19 decision-log row to drop the ADR-005 basis (rejected: decision-log rows are append-only — the withdrawal is recorded by this new row, never by editing the row that carried the withdrawn basis); resting the rejection of `apps/ops` on ops's listener ports (rejected: the listener facts are true of ops and were never the defect — they remain true after this correction) |
| 2026-10-19 | RE-DRAFT of this amendment per user rulings: the seam changes (tenant onboarding moves to the admin surface); accept splits by audience (providers on marketplace, admin-role and first-admin on admin surface); D1 FLIPS — `apps/ops` serves the admin HTTP edge with `admin.host → ops` routing (ADR-027:54 STANDS, no longer superseded); D2 FLIPS — admin-side journey REST APIs are reimplemented in C# in `apps/ops` with the frozen NestJS implementation as reference spec, tested against it field by field; the shared accept endpoint is served per-audience; six security findings folded in as requirements | The previous draft chose a new NestJS service beside the gateway and superseded `admin.host → ops`. The user overruled: the founder/tenant-creating actor is privileged, so privileged onboarding must not ship in the consumer bundle (ADR-027's own argument applied consistently); `apps/ops` already has HTTP listeners and is chartered as "Platform ops tooling, remediation workflows" which tenant provisioning plainly is; the frozen contract is FROZEN and the C# reimplementation is TESTED AGAINST IT, so contract drift is a testable property, not an unbounded risk. The `admin.host → ops` clause STANDS. The accept endpoint splits per-audience to match the seam. | A new NestJS service beside the gateway (rejected: adds a component without removing one; contradicts `admin.host → ops` which STANDS); keeping the admin-side journey REST APIs on the gateway (rejected: the gateway MUST NOT gain operator routes); a shared accept endpoint on the gateway (rejected: violates the no-operator-routes-on-gateway invariant); refusing the C# reimplementation over contract-drift risk (rejected: drift is testable against the frozen reference, and the mitigation is field-by-field testing) |
| 2026-10-19 | Pass-2 revision: every review-loop item addressed, and the user's structural ruling encoded — the admin surface's two populations are separated by SEPARATE ORIGINS WITHIN THE ADMIN SURFACE (operator staff on `admin.csprng.io`, tenant founders/tenant-admins on `tenant.csprng.io`, both recommendation notes not pinned), BOTH served by `apps/ops` with SEPARATE AUTH PERIMETERS and SEPARATE SESSION STORES (new D8); the accept-to-session-creation transition is named session-fixation-relevant; D4's "one deployment" corrected to "one API deployment"; audit attribution made per-identity (D6(f), superseding ADR-027:62); D5's accept parenthetical settled on D6(e)'s token-as-capability reading; D3's stale auth-mechanism flag reconciled with D6(a)'s pin; D6(d) re-cited to the mesh/gateway posture; D6(b)'s count fixed; four missed sub-clauses added to the supersession table (`:30` first sentence, `:42` no-ops-change, `:42` own-origin, `:47`) | Security's top item (High) was that D4:222's "one deployment, one auth perimeter, one audit lane for the entire admin surface" restated as a benefit the exact regime mixing ADR-027 exists to prevent; the user's ruling supplies the structural fix, preserving ADR-027:42's own invariant ("separate origins, separate auth state, separate sessions") as two origins under one surface and answering `:46`'s objection that flags are discipline, not structure. TKT-103b's tenant-admin console already implied a distinct tenant-admin surface; the ruling makes the implication structural. All ten items (six security, four structural) are addressed in this revision; the three pass-1 verdicts (security REQUEST-CHANGES, structural REQUEST-CHANGES, frontend-lead ACCEPT) are recorded in the Review record as verdicts on PRE-REVISION text | Editing the parent's text to reach the contradicted clauses (forbidden — append-only; the clauses are reached by reference via the supersession table); one origin with per-origin discipline flags (rejected: flags are discipline, not structure — ADR-027:46's own objection); a third service for the tenant-founder population (rejected: both populations are platform ops tooling under `apps/ops`'s charter, and D3/D4 already fixed the edge and the API home) |
| 2026-10-19 | Review loop passed unanimously on the final post-revision text — all three verdicts ACCEPT; ADR-027 promoted to `reviewed` (never `accepted`) | security, frontend-lead, and backend-lead (non-author structural reviewer) each returned a dated pass-2 ACCEPT against the current text. security verified all six first-pass items genuinely addressed and ran an adversarial test on the D8 two-origin model: the separation is real, not nominal; the origin boundary enforces browser-level cookie isolation; the per-origin auth models (operator allowlist vs tenant tenant-scope) are structurally different; the session stores are separate. frontend-lead confirmed one Next.js deployment (`apps/admin`) served from both origins, the per-audience accept split coherent, and the recommendation notes sufficient to build against. The structural reviewer verified all five new supersession rows, walked every parent clause in lines 1-100 with no contradicted clause unnamed, confirmed append-only integrity, confirmed ADR-005 was not resurrected, and confirmed the frozen-reference testing obligation is still checkable. Security disclosed one acceptable, bounded, non-blocking residual risk: both origins are served by the same `apps/ops` process, so a process compromise would expose both auth paths. Non-blocking implementation details recorded for their owners: (security) the amendment does not specify how `apps/ops` distinguishes which origin a request arrived on at the application layer; (frontend-lead) origin-aware middleware (host-header detection applying the right perimeter and cookie namespace), which origin serves the accept page (most naturally the tenant origin, for same-origin cookie setting), and the shared-component/route strategy across origins. Per `docs/adr/README.md` the loop promotes to `reviewed` on unanimous ACCEPT with dated verdicts recorded; `accepted` is the user's decision alone and no agent sets it. | Promoting on the ACCEPTs without recording the verdicts (rejected: silent promotion is the self-certification the loop exists to prevent — the verdicts are the evidence and belong in the Review record and this log); setting `accepted` (rejected: reserved to the user alone per `docs/adr/README.md`); leaving the Status at `draft` after unanimous ACCEPT (rejected: leaves the ADR un-promoted and the index row wrong) |
| 2026-10-19 | **ADR-027 accepted by the user** — Status `reviewed` → `accepted`, recorded at the user's own instruction during TKT-273's close-out | The user ruled on 2026-10-19 that ADR-027 is accepted. This is the user's decision, transcribed — not an agent's: the rule that no agent may set `accepted` (`docs/adr/README.md:5,13`) prohibits agents DECIDING acceptance, and no agent decided it here; the architect did not accept and the backend-lead (closer) did not accept — the user did. The unanimous review loop (security, frontend-lead, and backend-lead as non-author structural reviewer — all pass-2 ACCEPT, dated 2026-10-19 and recorded in the Review record above) stood complete immediately before the decision, on the final post-revision text. The Status flip and the ADR index row mirror that decision; neither constitutes an agent's acceptance. | An agent setting `accepted` on the strength of the review-loop ACCEPTs (rejected: `accepted` is the user's decision alone — the loop clears `reviewed`, never `accepted`); leaving the Status at `reviewed` after the user's ruling (rejected: the decision would go unrecorded and the index would misstate the ADR); recording acceptance in any agent's voice (rejected: provenance must be unmistakable — the row says the user decided) |

## Amendment 2026-10-19 — admin surface separation: seam, edge, and service topology

**Why an in-file amendment, not a lettered child:** ADR-027 is still `draft` (not `accepted`), so the lettered-suffix convention (`ADR-027a`) does not apply — that convention is for amendments of an ACCEPTED parent. This in-file `## Amendment` section is the correct form for a draft parent, per `docs/adr/README.md` and the precedent of ADR-023's "Amendment 2026-10-02" and ADR-007's "Amendment 2026-10-04" in-file sections.

**What this amendment settles and changes:** This is a RE-DRAFT of the 2026-10-19 amendment. A previous draft chose a new NestJS service beside the gateway for the operator HTTP edge and rejected `apps/ops` as the admin HTTP edge, superseding ADR-027's own `admin.host → ops` clause. The user has overruled that draft on every load-bearing point. This re-draft encodes the rulings: (R1) the seam changes — the tenant onboarding lane moves out of `apps/web` and the gateway to the admin surface, which is `apps/ops`; (R2) accept splits by audience — providers accept on the marketplace surface, admin-role and first-admin invitees accept on the admin surface; (R3) the admin HTTP edge IS `apps/ops` with `admin.host → ops` routing, so ADR-027's original Edge-topology clause at `:54` STANDS and is no longer superseded; (R4) the admin-side journey REST APIs are reimplemented in C# in `apps/ops`, with the frozen NestJS implementation as the reference spec and the C# implementation tested against it; (R5) the shared accept endpoint is served per-audience on each surface; (R6) six security findings from the first review pass are folded in as requirements; (R7) the admin surface's two populations — operator staff and tenant founders/tenant-admins — are separated by SEPARATE ORIGINS WITHIN THE ADMIN SURFACE, each with its own auth perimeter and session store (new D8; both host values are recommendation notes, not pinned). The parent's text (lines 1–100) is not edited; superseded clauses are reached by reference only. This revision also disposes of the pass-2 review verdicts — security's six REQUEST-CHANGES items and the non-author structural reviewer's four, plus frontend-lead's ACCEPT, all returned against pre-revision text and recorded with their dispositions in this ADR's Review record and decision log.

### Supersession of earlier ADR-027 clauses (by reference only)

This amendment changes the seam and flips the edge and service topology. The contradictions are resolved HERE, by reference only — the parent's text above is not edited (the `ADR-023` "Amendment 2026-10-02" and `ADR-007` "Amendment 2026-10-04" method). Each clause below is named with its location so a reader of the stale line finds the supersession at this table.

| Earlier ADR-027 clause | Status after this amendment |
| ---------------------- | ---------------------------- |
| Decision `:30` — "The main web client keeps all participant journeys" | **Superseded.** The tenant onboarding lane (tenant-creating and tenant-administrating work) moves to the admin surface. `apps/web` keeps marketplace flows only: consumer/provider signup, booking, discovery. |
| Decision `:37` — "Accept invite, run org/team/billing wizard → main web client" | **Superseded.** The org/team/billing wizard is tenant administration and moves to the admin surface. Accept splits by audience (see D2). |
| Decision `:40` — the seam-test sentence ("everything from accept on … is main-web") | **Superseded.** The seam is no longer the invite-accept boundary. The new seam: admin surface = tenant provisioning, invite issue, org/team/billing wizard, completion and provisioning status/retry, tenant settings; marketplace surface = consumer/provider signup, provider invite accept, provider profile and availability, booking, discovery. |
| Consequences `:63` — "TKT-049 splits cleanly along the seam (wizard stays, provisioning moves with a named handoff)" | **Superseded.** The wizard does not stay on the main web client. The frozen endpoint table splits differently: the operator half and the participant half both move to the admin surface (see D3/D4); only the provider accept and marketplace flows stay on `apps/web`. |
| Session posture `:42` — "`apps/ops` (C# gRPC) remains the API backplane for both" | **STANDS for the participant half; corrected for the operator half.** `apps/ops` remains the participant backplane via the gateway. For the operator half, `apps/ops` now serves the admin HTTP edge directly to the browser (see D3), not merely a gRPC backplane. The "API backplane for both" claim is corrected: ops serves both gRPC (to the gateway) and HTTP (to the admin browser). |
| Session posture `:42` — the dedicated admin client "consumes `apps/ops` only as a gRPC backplane" | **Corrected.** The admin client consumes `apps/ops` over HTTP, not gRPC. `apps/ops` serves the admin HTTP edge directly (see D3). |
| Edge topology `:52` — ops's listeners (HTTP `:8082`, gRPC `:50054`) | **Stands.** The listener facts remain true of `apps/ops` per `apps/ops/env.example` and `docs/architecture/ports.md:43-44,58`. |
| Edge topology `:54` — "`admin.host → ops`" | **STANDS. No longer superseded.** This amendment confirms the original clause: `apps/ops` serves the admin HTTP edge, host-routed `admin.host → ops`. |
| Edge topology `:54` — "`app.host → gateway`" | **Stands.** Unchanged. |
| Decision `:30` — FIRST sentence: "the SOLE surface for operator acts" | **Partially superseded.** `apps/admin` remains the SOLE UI surface for the admin surface — no UI is served from `apps/ops` (see Alternatives `:47` below). But "SOLE surface" does NOT mean one deployment: the admin surface is TWO deployments — the Next.js UI (`apps/admin`) and the C# API edge (`apps/ops`, D3/D4). The tenant origin the R7 ruling introduces (D8) is a second ORIGIN of the admin surface, not a third surface. |
| Session posture `:42` — "this ADR decides surfaces, not services — no ops-service change" | **Superseded.** Directly contradicted by D3/D4: `apps/ops` gains auth, CORS, rate-limiting, session handling, and allowlisting, and gains the admin-side journey REST APIs. |
| Session posture `:42` — "The dedicated admin client is served from its own Next.js deployment/origin" | **Corrected.** The admin client's own Next.js deployment stands (one UI deployment); the single-origin half is superseded — the UI deployment is served from BOTH admin-surface origins (operator `admin.csprng.io` and tenant `tenant.csprng.io`, D8), each with its own auth perimeter and session store. |
| Alternatives rejected `:47` — "Provisioning UI inside `apps/ops` (rejected: … would bolt web serving onto the privileged service)" | **Partially superseded.** The "no UI inside `apps/ops`" part STANDS — the UI is `apps/admin`; `apps/ops` serves no UI. The "no web serving on `apps/ops`" part is SUPERSEDED by D3/D4 — `apps/ops` serves the admin HTTP edge for both admin-surface origins. |
| Consequences `:62` — "Audit attribution by construction (operator acts occur only in the operator surface)" | **Superseded.** Under this amendment BOTH populations act on the admin surface (D8); audit attribution is per-identity — operator-allowlist identity versus founder tenant-scope identity — per D6(f) below. |

**Edge-topology invariants this amendment PRESERVES unchanged:**

1. Admin traffic sits BESIDE the gateway, not behind it.
2. The gateway MUST NOT gain operator routes.
3. Services stay separate — own listeners, credentials, network policy, audit.
4. A shared edge is permitted ONLY as host-based routing, with no service coupling behind it.
5. The admin path replicates TLS, operator auth, and allowlisting.

---

### D1 — The seam changes: tenant onboarding moves to the admin surface

**The original seam and why it is rejected.** ADR-027's original seam was the invite-accept boundary: the operator acts before accept (provision tenant, issue first-admin invite), and everything from accept on (wizard, team, billing) was on the main web client. The original justification was that the "tenant admin acts as a user; journey UX belongs with marketplace surfaces." That justification is REJECTED. The founder/tenant-creating actor is privileged — they create the tenant, issue the first-admin invite, and run the org/team/billing wizard. Privileged onboarding must not ship in the consumer bundle. This is ADR-027's OWN argument for pulling operator flows off web, applied consistently instead of stopping at the invite boundary. The original justification stopped at accept because it conflated "the invitee is a participant" with "the onboarding work is a participant act." The invitee may be a future participant, but the work of onboarding — creating the tenant, inviting the team, configuring billing — is operator/administrative work performed by a privileged actor.

**The new seam.** The tenant onboarding lane — the tenant-creating and tenant-administrating work — moves OUT of `apps/web` and OUT of the gateway. `apps/web` keeps MARKETPLACE flows only. The split is:

| Actor act | Surface | Rationale |
| --------- | ------- | --------- |
| Provision tenant, suspend/resume/delete tenant | admin surface | Operator-only; privileged, audited, allowlistable |
| Issue first-admin / sales invite | admin surface | Pre-provisioning; no tenant exists yet (ADR-025 §5) |
| Issue team invites (b2.org_admin, b2.org_member) | admin surface | Tenant administration |
| Accept b2.org_admin / b2.org_member invite, run org/team/billing wizard | admin surface | Tenant administration by the privileged tenant-creating actor |
| Completion and provisioning status/retry | admin surface | Tenant lifecycle management |
| Tenant settings | admin surface | Tenant administration |
| Operator admin keys and audit signers | admin surface | Cross-tenant read and admin signing is the operator job function |
| Consumer/provider signup | marketplace surface | Unchanged |
| Provider invite accept (c.provider) | marketplace surface | Joining a tenant as supply is a marketplace act (ADR-025 §3) |
| Provider profile and availability | marketplace surface | Marketplace act |
| Booking, discovery | marketplace surface | Unchanged |

**Seam test:** the actor's trust function. If the actor is creating or administrating a tenant, the act belongs on the admin surface. If the actor is participating in a tenant as a marketplace member (consumer or provider), the act belongs on the marketplace surface. The question is no longer "is the actor operating or participating?" but "is the actor administrating this tenant or participating in it?"

**Why this is consistent with ADR-027's core invariant.** ADR-027's Purpose says: "every future feature must remember which regime it serves, operator endpoints ship to every consumer download, and operator actions are a flag away from participant confusion in audit." The original seam violated this by shipping the wizard (operator/administrative work) in the consumer bundle. The new seam fixes that: no tenant-administration work ships in the consumer bundle.

---

### D2 — Accept splits by audience

**The two invite families.** There are two invite families in the tree:

1. **`public.pending_admin_invites`** (migration 000026, TKT-141 Slice 2) — the B1 operator's pre-provisioning first-admin/sales invite. Platform-global; addressed to `tenant_slug`; keyed on email; DESTROYED at accept with no `accepted_at`/`accepted_by` column.
2. **`public.invitations`** (migration 000003, TKT-049) — tenant-scoped team invites, roles `c.provider` / `b2.org_admin` / `b2.org_member`, `tenant_id NOT NULL`.

**The accept path already branches by audience** (ADR-025:112: `AcceptInvitation` branches by audience at accept time — shared-row creation only for B1/ops; tenant-row creation otherwise). The HTTP accept surface now splits the same way:

- **`c.provider` invitees accept on the MARKETPLACE surface** (`apps/web`, the existing `apps/web/src/app/auth/provider-invite-accept/page.tsx` path). Joining a tenant as supply is a marketplace act, settled and unchanged.
- **`b2.org_admin` / `b2.org_member` invitees AND the B1 first-admin invitees accept on the ADMIN surface**, matching where the wizard now lives. The first-admin invitee is the founder/tenant-creating actor — privileged, not a marketplace participant.

**The backend accept path** is `apps/core/internal/authz/tenant_invite.go:133` (`AcceptInvite`) and `:286` (`DeclineInvite`). No backend change; only the HTTP surface that calls it splits.

---

### D3 — The admin HTTP edge is `apps/ops`

**The gap.** ADR-027's Session posture says the admin client "consumes `apps/ops` only as a gRPC backplane," but a browser cannot speak gRPC. A browser-facing operator HTTP surface must exist.

**The decision.** `apps/ops` (ASP.NET Core, C#/.NET) serves the operator/admin HTTP edge, host-routed `admin.host → ops`, exactly as ADR-027's Edge topology originally said. The `admin.host → ops` clause at ADR-027:54 is NO LONGER SUPERSEDED — it STANDS.

**Why this shape.** ADR-027's Edge topology (recorded 2026-09-30, supervisor) already fixed the frame: admin traffic sits BESIDE the gateway, not behind it; a shared edge is permitted ONLY as host-based routing with no service coupling behind it; the admin path replicates TLS, operator auth, allowlisting. `apps/ops` already has HTTP listeners (code default `:8082`, host `:8083` per `docs/architecture/ports.md:43-44,58`). Serving the admin HTTP edge from ops respects every invariant: it has its own listener, credentials, network policy, and audit; it introduces no operator routes on the gateway; and it does not couple services behind a shared edge. A previous draft's choice of a new NestJS service beside the gateway is rejected — it adds a component without removing one, and it contradicts ADR-027's own Edge-topology clause.

**What ops gains.** Serving a public operator API from `apps/ops` means that runtime gains auth, CORS, rate-limiting, session handling, and allowlisting that it does not have today (TKT-061: health/metrics plus a Signal proxy). This is recorded as work, not as a reason to refuse. `apps/ops` is chartered by `docs/architecture/architecture.md:39` as "Platform ops tooling, remediation workflows" — which tenant provisioning and first-admin invite issuance plainly are. This is ops's first real capability beyond health/metrics.

**Alternatives rejected:**

1. **A new NestJS service beside the gateway** (rejected: the previous draft's choice. Adds a component without removing one; contradicts ADR-027's `admin.host → ops` clause which STANDS; the browser-can't-speak-gRPC gap is already closed by ops's HTTP listener).
2. **grpc-web proxy in front of `apps/ops`** (rejected: ops's HTTP listener is not a grpc-web proxy; adding a proxy layer adds a component without removing one).
3. **Operator REST routes on the gateway behind a path prefix** (rejected: violates the gateway-MUST-NOT-gain-operator-routes invariant; reintroduces regime mixing one layer down).
4. **Operator REST routes on `apps/ops`'s gRPC port** (rejected: gRPC is mesh-internal, not browser-facing; the browser needs HTTP).

#### Recommendation notes — D3

##### Recommendation note — operator host name

**Recommended value:** `admin.csprng.io` (admin surface — operator origin) and `tenant.csprng.io` (admin surface — tenant-founder origin; see D8) vs `app.csprng.io` (marketplace surface).

**Reasoning:** Follows the `app.host → gateway` half of ADR-027's Edge topology, which this amendment PRESERVES unchanged; the `admin.host → ops` half STANDS (no longer superseded) and generalizes to BOTH admin-surface origins — each host-routes to `apps/ops` (D8). The tenant-founder origin is the user's 2026-10-19 ruling (D8): the admin surface's two populations are separated by separate origins within the admin surface.

**Explicit flag:** This is a recommendation, not a pinned value. The exact domain names are deployment decisions. A formal pin + security review + user sign-off is required before these values are in force.

##### Recommendation note — operator auth mechanism

**Recommended value:** OPAQUE-first (per ADR-017) with operator allowlist enforcement at the edge; operator IdP integration per deployment.

**Reasoning:** ADR-027's Session posture already says "Operator auth integrates once (operator IdP/allowlist per deployment)." ADR-017 (accepted) establishes OPAQUE-first as the platform auth construction. The admin edge should reuse the platform auth pattern, not invent a new one.

**Explicit flag:** The auth MECHANISM is pinned, not open: OPAQUE-first per ADR-017, as D6(a) records as a requirement (this note previously left the mechanism as a deployment choice — that flag was stale and is corrected here). Only PARAMETER values remain deployment decisions — token lifetimes, KDF parameters, allowlist format. A formal pin of those parameter values + security review is required before they are in force.

---

### D4 — The admin-side journey REST APIs are reimplemented in C# in `apps/ops`

**The gap.** Today the onboarding journey REST APIs are NestJS in `apps/gateway/src/tenant-journey/` — a thin proxy over core's `TenantJourneyService` gRPC. Under the new seam (D1), the tenant onboarding lane moves to the admin surface. The question is where the admin-side journey REST APIs live.

**The decision.** The admin-side journey REST APIs are reimplemented in C# in `apps/ops`. The frozen NestJS implementation is the REFERENCE SPEC. The C# reimplementation is tested against it — field by field.

**The drift objection and why it is an accepted cost, not a blocker.** The frozen contract has subtle rules (idempotency-key replay, slug-locked 409s, `invalid_role` 400s, token-free invite views, the 201/200/202/400/404/409/422 translation, the `ErrorEnvelope` codes) that were frozen and tested in NestJS/TypeScript. The user's ruling: the NestJS implementation is FROZEN and the C# reimplementation is TESTED AGAINST IT — so contract drift is a testable property, not an unbounded risk, and it is not a reason to refuse the move. The mitigation is: test the C# implementation against the frozen reference, field by field. The frozen NestJS code and its tests are the oracle; the C# tests assert the same contract.

**Why `apps/ops` is the right home.** `apps/ops` is chartered by `docs/architecture/architecture.md:39` as "Platform ops tooling, remediation workflows" — which tenant provisioning and first-admin invite issuance plainly are. The admin-side journey REST APIs are tenant onboarding/administration, which is platform ops tooling. Serving them from the same runtime that serves the admin HTTP edge (D3) means ONE API DEPLOYMENT for the entire admin surface — one runtime, one codebase, one deployable — while the two admin-surface origins (D8) keep SEPARATE AUTH PERIMETERS and SEPARATE SESSION STORES. "One deployment" is scoped to the API edge: the admin surface is TWO deployments (the Next.js UI `apps/admin` and the C# API edge `apps/ops` — see the supersession table for `:30`), and the API deployment carries TWO auth perimeters, not one. Audit attribution is per-identity, not per-surface (D6(f)). The reimplementation is in the same language as the runtime that serves it, enabling shared types and validation.

**What is reimplemented.** The admin-side endpoints from TKT-049's frozen endpoint table: tenant create/read/update, provisioning status/retry, invite create/list (operator half), the org/team/billing wizard, completion, and the admin-surface accept endpoints (D5). The NestJS gateway module (`apps/gateway/src/tenant-journey/`) remains as the reference spec and for the participant half that stays on the gateway (provider accept, provider-facing reads).

**Alternatives rejected:**

1. **A second NestJS service beside the gateway** (rejected: the previous draft's choice. Adds a component without removing one; contradicts the `admin.host → ops` clause which STANDS; the frozen contract stays in TypeScript but now lives in a second service that still needs HTTP serving, auth, and deployment — all of which ops already has or is gaining in D3).
2. **Keep the admin-side journey REST APIs on the gateway** (rejected: the gateway MUST NOT gain operator routes; the admin-side journey is operator/administrative work under the new seam).

#### Recommendation notes — D4

##### Recommendation note — operator surface URL path prefix

**Recommended value:** `/v1/...` (the frozen contract paths verbatim, without the gateway's global `api` prefix).

**Reasoning:** The gateway applies `app.setGlobalPrefix('api')`, so journey paths on the gateway are `/api/v1/...`. The admin surface should serve the same frozen paths under `/v1/...` (no `api` prefix) to distinguish the admin edge from the marketplace edge and to keep the frozen contract paths recognizable.

**Explicit flag:** This is a recommendation, not a pinned value. The exact path prefix is a contract decision that must be verified against TKT-049's frozen endpoint table. A formal pin is required before this value is in force.

---

### D5 — The shared accept endpoint is served per-audience

**The question.** The accept endpoint serves two audiences that now sit on two different surfaces: providers on the marketplace surface, admin-role and first-admin invitees on the admin surface. Where does the accept HTTP endpoint live?

**The decision.** The accept endpoint is served per-audience on each surface:

- **Marketplace surface (gateway):** serves `c.provider` invite accept. The existing `apps/web/src/app/auth/provider-invite-accept/page.tsx` path calls the gateway's accept endpoint, which calls core's `AcceptInvite` via gRPC.
- **Admin surface (ops):** serves `b2.org_admin` / `b2.org_member` / first-admin invite accept. The admin client calls ops's accept endpoint, which calls core's `AcceptInvite` via gRPC.

**Why per-audience, not shared on the gateway.** A shared accept endpoint on the gateway would put admin-surface accept routes on the gateway, violating the gateway-MUST-NOT-gain-operator-routes invariant. The accept endpoint is really two different endpoints serving two different audiences with different trust postures: the provider accept is a marketplace act (unauthenticated, token-authorized, rate-limited), while the admin-role/first-admin accept is an admin-surface act that is UNAUTHENTICATED and TOKEN-AUTHORIZED at the entry point — the invite token IS the capability (per TKT-050's own decision rows), not a pre-existing operator/founder session; the tenant-scoped session is CREATED at accept, on the tenant origin (D8). This settles the contradiction the first review pass flagged between this parenthetical and D6(e): D6(e)'s reading governs. Serving them on their respective surfaces matches the seam split exactly.

**The backend accept path is unchanged:** `apps/core/internal/authz/tenant_invite.go:133` (`AcceptInvite`) and `:286` (`DeclineInvite`). Only the HTTP surface that calls it splits.

---

### D6 — Security requirements for the admin edge

The first review pass (now void — it reviewed pre-ruling text) raised six items that survive. A security reviewer will test them. They are recorded here as requirements.

**(a) Auth mechanism PINNED.** The admin edge's auth mechanism must be PINNED as a requirement to ADR-017's accepted OPAQUE-first construction, not left as a per-deployment choice. Only parameter values (lifetimes, KDF params, allowlist format) may stay open. This is a requirement, not a recommendation.

**(b) Bounded replication must account for CORS and rate-limiting.** The bounded-replication argument (D3's "Why this shape") must account for CORS and rate-limiting, not only TLS/auth/allowlisting. D3 itself names TLS/CORS/rate-limiting as the reason the single-public-origin decision existed. The admin edge replicates all five: TLS termination, operator auth, allowlisting, CORS policy, and rate-limiting. The operational cost of the second origin is bounded because the admin edge replicates the full set, not a subset.

**(c) Session/cookie security named as requirements.** Session and cookie security at the admin edge must be named as requirements: HttpOnly, Secure, SameSite, CSRF on state-changing calls, session lifecycle (creation, renewal, expiry, invalidation). Values (lifetimes, cookie names, CSRF token format) are deployment decisions. These are requirements, not recommendations.

**(d) ops-to-core gRPC hop held to the same standard.** The ops-to-core gRPC hop must be explicitly held to the same mTLS / service-identity / network-policy standard as the gateway's hop, not left implied. `apps/ops` calls core's `TenantJourneyService` via gRPC exactly as the gateway does today — mesh-internal, mTLS delegated to the service mesh (the same posture every gateway-to-core hop runs under), no app-layer TLS. This is a requirement.

**(e) Unauthenticated accept entry point.** The admin surface gains an UNAUTHENTICATED, token-authorized accept entry point (for the admin-role/first-admin invitees who accept on the admin surface). This entry point must reuse TKT-050's invite-accept error-shape rules: a single generic denial; unknown/expired/consumed collapse onto it; no enumeration. Plus a rate limit and a denial-audit sink (TKT-050's own risk note names the landed internal/availability audit + rate-limit ports). Security must rule on this entry point before acceptance. This is a requirement.

**(f) Per-identity audit attribution.** ADR-027:62's "Audit attribution by construction (operator acts occur only in the operator surface)" no longer suffices: under this amendment BOTH populations act on the admin surface, distinguished by origin and identity class, not by surface. Audit attribution is therefore PER-IDENTITY: operator-origin acts carry the operator-allowlist identity; tenant-origin acts carry the founder tenant-scope identity (`tenant_id`-scoped per ADR-025). Every admin-edge audit record names BOTH the origin and the identity class, so a cross-tenant operator act and a tenant-scoped founder act are never confusable in the audit trail. ADR-027:62 is affected and superseded by this requirement (see the supersession table). This is a requirement.

---

### D7 — Supersession of TKT-049's 2026-09-12 single-public-origin placement

**The stale row.** TKT-049's 2026-09-12 decision log froze the `/v1/*` journey edge on the gateway under the global `api` prefix "to keep a single public origin" for TLS/CORS/rate-limiting.

**The supersession.** Under the new seam (D1), the tenant onboarding lane moves to the admin surface. The admin-side journey REST APIs are served from `apps/ops` (D4), which is a second public origin. The reasoning: the single-public-origin decision was made to avoid duplicating TLS/CORS/rate-limiting across runtimes. But ADR-027's Edge topology (recorded 2026-09-30, supervisor) already established that operator traffic must NOT flow through the gateway — routing operator traffic through the public front door would reintroduce regime mixing one layer down and couple gateway compromise to operator capability. When the two decisions conflict for admin-surface traffic, the trust-boundary decision (ADR-027) wins over the operational-convenience decision (TKT-049 placement). The admin edge replicates TLS, operator auth, allowlisting, CORS, and rate-limiting (D6b) — the same properties the single-public-origin decision sought to centralize — so the operational cost of the second origin is bounded.

**What is superseded: PLACEMENT only.** The supersession covers which origin serves the admin-side journey REST APIs. It does NOT touch the frozen contract fields: slug rule, idempotency keys, token-free views, state machine, error codes, status-code translation, `ErrorEnvelope` shapes. Those stand unless a future amendment explicitly restates them.

**What is NOT superseded:** The marketplace flows (consumer/provider signup, provider invite accept, provider profile and availability, booking, discovery) stay on the gateway under the single-public-origin placement. The TKT-049 placement decision stands for marketplace traffic — the gateway remains the single public origin for all marketplace-facing surfaces.

---

### D8 — The admin surface is two origins: separate auth perimeters, separate session stores

**The ruling (user, 2026-10-19; resolves the review loop's top security item and the structural reviewer's `:30` item).** The two populations on the admin surface are separated by SEPARATE ORIGINS WITHIN THE ADMIN SURFACE. Operator staff sit on the operator origin — recommended value `admin.csprng.io` (D3's host note). Tenant founders/tenant-admins sit on their own separate host within the admin surface — recommended value `tenant.csprng.io` (recommendation note below, not pinned). BOTH origins are served by `apps/ops` — one API deployment (D4) — with SEPARATE AUTH PERIMETERS and SEPARATE SESSION STORES. The UI is one Next.js deployment (`apps/admin`) served from both origins. This preserves ADR-027:42's own invariant ("separate origins, separate auth state, separate sessions") STRUCTURALLY rather than replacing it with flags, and answers ADR-027:46's objection that flags are discipline, not structure: the separation is enforced by the origin boundary itself — no shared cookies, storage, or session namespace exists between the two populations. TKT-103b (tenant-admin console) already implied a distinct tenant-admin surface; this ruling makes that implication structural.

**Structure — authorization per origin.**

- **Operator origin (`admin.csprng.io`):** authorizes operator routes by ALLOWLIST. The operator allowlist (D3's auth note; OPAQUE-first per D6(a)) gates every operator route; no tenant scope exists on this origin — operator acts are cross-tenant by job function (ADR-025 §1).
- **Tenant origin (`tenant.csprng.io`):** authorizes founder routes by TENANT SCOPE. The authenticated actor's tenant scope (per ADR-025's tenant-isolated identity) gates every tenant-administration route; no operator allowlist exists on this origin — the founder administers exactly one tenant, the one their session is scoped to.

**Structure — session/cookie namespaces.** Each origin has its own session store and its own cookie namespace (distinct cookie names per origin, under D6(c)'s session-lifecycle requirements). A credential, cookie, or session valid on one origin is meaningless on the other; there is no cross-origin session surface to fixate because there is no shared session state. Origin-level enforcement of ADR-027:42's "separate auth state, separate sessions."

**Structure — the accept-to-session-creation transition (session-fixation-relevant).** On the tenant origin, an UNAUTHENTICATED, token-authorized invitee (D6(e)) presents an invite token and, moments later, becomes a tenant-scoped authenticated actor: accept IS the transition from token-capability to session. This is a session-creation event and is treated as session-fixation-relevant, which the amendment's first draft never addressed: (1) the invite token is single-use and consumed at accept (TKT-050's invite-accept rules), so the capability dies with the transition; (2) the accept response creates the tenant-scoped session server-side and MUST NOT accept any session identifier from the request — no client-supplied fixation vector; (3) the created session is bound to the tenant established by the accept, never to pre-accept state; (4) the token-authorized exchange and the created session are never valid concurrently on the same origin. Security rules on this transition before acceptance, per D6(e).

#### Recommendation note — tenant origin host name

**Recommended value:** `tenant.csprng.io` (admin surface — tenant-founder origin).

**Reasoning:** Mirrors the operator-origin recommendation (D3's host note): the admin surface's two populations get two hosts, both host-routed to `apps/ops`, both serving the one `apps/admin` UI deployment. The apex and the `app`/`admin`/`tenant` split follow the existing `app.csprng.io` vs `admin.csprng.io` pattern.

**Explicit flag:** This is a recommendation, not a pinned value. The exact domain name is a deployment decision. A formal pin + security review + user sign-off is required before this value is in force.

---

### Consequences of this amendment

- The admin surface has a decided HTTP edge: `apps/ops`, host-routed `admin.host → ops`, with its own TLS/auth/allowlist/CORS/rate-limiting.
- The admin-side journey REST APIs have a decided home: C# in `apps/ops`, reimplemented from the frozen NestJS reference spec and tested against it.
- Accept splits by audience: providers on the gateway (marketplace), admin-role and first-admin on ops (admin surface).
- The seam is redefined: tenant onboarding/administration on the admin surface, marketplace flows on `apps/web`.
- TKT-049's frozen endpoint table splits across the new seam, with the split points named.
- TKT-049's 2026-09-12 single-public-origin placement is explicitly superseded for admin-surface traffic, with the reasoning recorded.
- Security requirements for the admin edge are recorded (D6), including the pinned auth mechanism, bounded replication accounting for CORS/rate-limiting, session/cookie security, the ops-to-core gRPC standard, and the unauthenticated accept entry point.
- `apps/ops` gains auth, CORS, rate-limiting, session handling, and allowlisting — recorded as work, not as a barrier.
- The admin surface's two populations are separated STRUCTURALLY: two origins within the admin surface (operator `admin.csprng.io`, tenant-founder `tenant.csprng.io` — both recommendations), each with its own auth perimeter (allowlist vs tenant scope) and its own session store (D8).
- Audit attribution is per-identity (operator-allowlist identity vs founder tenant-scope identity), superseding ADR-027:62's by-surface attribution (D6(f)).

### References for this amendment

- `docs/tickets/TKT-273-adr027-service-topology-amendment.md` (the ticket that tracks this amendment)
- `docs/tickets/TKT-049-tenant-journey-impl.md` (the frozen contract and the 2026-09-12 placement decision superseded here)
- `docs/tickets/TKT-061-ops-http-grpc-server.md` (what `apps/ops` is today — health/metrics + Signal proxy)
- ADR-027's Edge topology (recorded 2026-09-30, supervisor) — the invariants this amendment honors; `admin.host → ops` STANDS
- ADR-017 (auth constructions) — the OPAQUE-first pattern the admin edge is pinned to (D6a)
- ADR-025 (tenant-isolated identity) — the accept-branches-by-audience rule (§5, :112)
- `docs/architecture/ports.md` — the port map (`apps/ops` HTTP `:8082` code default / `:8083` host, gRPC `:50054`)
- `docs/architecture/architecture.md:39` — ops's charter ("Platform ops tooling, remediation workflows")
