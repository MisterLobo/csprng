# ADR-027: B1 admin web surface separation

- **Status:** draft (awaiting review: security, frontend-lead, and one non-author structural reviewer)
- **Tags:** architecture, security, frontend
- **Date:** 2026-09-30
- **Linked ticket:** `docs/tickets/TKT-049-tenant-journey-impl.md` (re-scope waits on acceptance); `docs/tickets/TKT-273-adr027-service-topology-amendment.md` (this amendment)
- **Author:** architect · **Reviewers:** security, frontend-lead — named by the tags above.
- **⚠ ESCALATED, NOT SELF-CERTIFIED — a third structural reviewer is owed.** `ADR-029-settlement-merchant-of-record.md` precedent: the author of this ADR is `architect`, and `architecture` is one of its tags, so the structural-review slot is filled by the author. A non-author structural review (named by the Supervisor or the user) is required before `reviewed`. Until one is named, `Status` stays `draft`.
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

## Decision log (append-only)

Record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row naming what it replaces.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-09-30 | B1 admin acts get a dedicated web client; tenant participation stays on main web; seam is the invite-accept boundary | Trust function differs by actor (ADR-025 §1, §4): operators are cross-tenant by job, participants isolated with unlinkability (§2). One surface mixes regimes in auth state, bundle, and audit; two origins enforce the split structurally. Pre-provisioning acts (no tenant exists, ADR-025 §5) cannot live in a tenant-scoped client at all. | Single client + flags; UI in `apps/ops`; path-prefix separation (see above) |
| 2026-10-19 | Amendment: operator HTTP edge is a dedicated NestJS service beside the gateway (D1); operator half of journey REST APIs moves to it (D2); TKT-049 2026-09-12 single-public-origin placement superseded for operator traffic (D3) | ADR-027 decided surfaces but said "decides surfaces, not services — no ops-service change," leaving the browser-can't-speak-gRPC gap open. The Edge topology already fixes the frame (beside the gateway, host-based routing, no operator routes on the gateway); the operator HTTP service is the minimal shape that satisfies all invariants. The frozen contract was frozen in NestJS (TKT-049) and is tested; a C# port risks contract drift for zero architectural benefit (ops is a gRPC backplane per ADR-005, not a public HTTP surface). The single-public-origin placement (TKT-049) is superseded for operator traffic because the trust-boundary decision (ADR-027) wins over the operational-convenience decision; frozen contract fields are untouched. | grpc-web proxy in front of `apps/ops`; operator REST routes on the gateway; operator REST routes on `apps/ops` HTTP port; C# port of the frozen contract to `apps/ops` |
| 2026-10-19 | Correction to this amendment: the operator-edge routing supersedes ADR-027's `admin.host → ops` clause (named by the new supersession table); the ADR-005 basis for rejecting `apps/ops` was withdrawn as a misapplication | Two defects in the amendment text as first written are corrected here, append-only — the parent's text above and the earlier decision-log rows are not edited. (1) The amendment cited ADR-005 ("HTTP on ops is probes/metrics only") as a basis for rejecting `apps/ops`. That citation is withdrawn: ADR-005 is titled "HTTP and gRPC dual-server runtime" and its text is explicitly about the CORE runtime — `csprng/core` serves gRPC and HTTP from the same process, `:8080`/`:50051`, every reference pointing at `apps/core`. It governs core's ports, not ops's. ops's own surface is its own: HTTP `:8082` (code default) / `:8083` (host) and gRPC `:50054` per `docs/architecture/ports.md:43-44,58`, with the HTTP port serving health/metrics plus platform-matching (TKT-061). The rejection of `apps/ops` now rests on the reason that survives: the frozen journey contract is TypeScript (TKT-049), so a C# port is pure contract-drift risk for zero architectural benefit. (2) The amendment routed admin traffic to the operator edge (`admin.host → operator-edge`) while ADR-027's own earlier text still asserted `admin.host → ops` un-annotated — an internal self-contradiction the first text never named. The new supersession table names every contradicted clause by reference, per the repo's append-only amendment convention (ADR-023, ADR-007): the Session-posture backplane clauses are superseded for the operator half, `admin.host → ops` is superseded to `admin.host → operator-edge` (the `app.host → gateway` half stands), and ops's listener facts stand but are no longer the admin-traffic target. The Edge-topology invariants — beside the gateway, no operator routes on the gateway, services stay separate, shared edge only as host-based routing with no coupling, admin path replicates TLS/operator auth/allowlisting — are PRESERVED unchanged and still bind the new service. | Editing the parent's earlier clauses in place to remove the contradiction (rejected: the amendment convention reaches superseded clauses by reference only — neither ADR-023's nor ADR-007's amendment edits the parent's text); rewriting the original 2026-10-19 decision-log row to drop the ADR-005 basis (rejected: decision-log rows are append-only — the withdrawal is recorded by this new row, never by editing the row that carried the withdrawn basis); resting the rejection of `apps/ops` on ops's listener ports (rejected: the listener facts are true of ops and were never the defect — they remain true after this correction) |

## Amendment 2026-10-19 — operator HTTP edge and service topology

**Why an in-file amendment, not a lettered child:** ADR-027 is still `draft` (not `accepted`), so the lettered-suffix convention (`ADR-027a`) does not apply — that convention is for amendments of an ACCEPTED parent. This in-file `## Amendment` section is the correct form for a draft parent, per `docs/adr/README.md` and the precedent of ADR-023's "Amendment 2026-10-02" and ADR-007's "Amendment 2026-10-04" in-file sections.

**What this amendment settles:** ADR-027 decided the SURFACES (operator acts get `apps/admin`; participant journeys stay on `apps/web`; seam = the invite-accept boundary) but explicitly said "this ADR decides surfaces, not services — no ops-service change." That left three things open; this amendment closes them without moving the seam.

### Supersession of earlier ADR-027 clauses (by reference only)

This amendment routes admin traffic to the operator edge while ADR-027's own earlier text still records the opposite, un-annotated. The contradiction is resolved HERE, by reference only — the parent's text above is not edited (the `ADR-023` "Amendment 2026-10-02" and `ADR-007` "Amendment 2026-10-04" method). Each clause below is named with its location so a reader of the stale line finds the supersession at this table.

| Earlier ADR-027 clause | Status after this amendment |
| ---------------------- | ---------------------------- |
| Session posture `:42` — "`apps/ops` (C# gRPC) remains the API backplane for both" | **Superseded for the operator half.** The operator edge is a dedicated NestJS service that calls core's `TenantJourneyService` via gRPC; `apps/ops` is not the operator backplane. The participant half is untouched — participant traffic stays on the gateway, which reaches core exactly as it does today. |
| Session posture `:42` — the dedicated admin client "consumes `apps/ops` only as a gRPC backplane" | **Superseded.** The admin client consumes the operator edge over HTTP; the operator edge in turn calls core's `TenantJourneyService` via gRPC. (A browser cannot speak gRPC — the gap D1 closes.) |
| Edge topology `:54` — "`admin.host → ops`" | **Superseded to "`admin.host → operator-edge`".** The `app.host → gateway` half STANDS and is not superseded. |
| Edge topology `:52` — ops's listeners (HTTP `:8082`, gRPC `:50054`) described as the admin-traffic target | **The listener facts stand; the targeting does not.** The `:8082`/`:50054` listener facts remain true of `apps/ops` (per `apps/ops/env.example` and `docs/architecture/ports.md:43-44,58`), but admin traffic no longer lands on `apps/ops` — it lands on the operator edge (D1). |

**Edge-topology invariants this amendment PRESERVES unchanged** — they still bind the new service:

1. Admin traffic sits BESIDE the gateway, not behind it.
2. The gateway MUST NOT gain operator routes.
3. Services stay separate — own listeners, credentials, network policy, audit.
4. A shared edge is permitted ONLY as host-based routing, with no service coupling behind it.
5. The admin path replicates TLS, operator auth, and allowlisting.

### D1 — The admin HTTP edge

**The gap.** ADR-027's Session posture says the admin client "consumes `apps/ops` only as a gRPC backplane," but a browser cannot speak gRPC. A browser-facing operator HTTP surface must exist beside the gRPC backplane.

**The decision.** A dedicated operator-facing HTTP service — the same NestJS service that gains the operator half of the journey REST APIs (see D2) — serves HTTP to the admin browser. It is deployed beside the gateway, host-routed (`admin.host → operator-edge`, `app.host → gateway`), and calls core's `TenantJourneyService` via gRPC (the same pattern the gateway uses today). The gateway MUST NOT gain operator routes. The operator edge replicates minimally what the gateway provides for public traffic: TLS termination, operator auth, and allowlisting.

**Why this shape.** ADR-027's Edge topology (recorded 2026-09-30, supervisor) already fixes the frame: admin traffic sits BESIDE the gateway, not behind it; a shared edge is permitted ONLY as host-based routing with no service coupling behind it; the admin path replicates TLS, operator auth, allowlisting. The browser-can't-speak-gRPC gap is real, but the edge fix respects these constraints — they are why ADR-027 rejected routing operator traffic through the public front door. A dedicated operator HTTP service is the minimal shape that satisfies all of them: it has its own listener, credentials, network policy, and audit; it introduces no operator routes on the gateway; and it does not couple services behind a shared edge.

**Alternatives rejected:**

1. **grpc-web proxy in front of `apps/ops`** (rejected: ADR-027's own text calls `apps/ops` "a gRPC backplane," and its HTTP surface today is health/metrics plus platform-matching (TKT-061; `docs/architecture/ports.md:43-44,58`). A grpc-web proxy would either put a public HTTP surface in front of that backplane or be a separate component anyway — and the separate component is the operator HTTP service this amendment decides on).
2. **Operator REST routes on the gateway behind a path prefix** (rejected: violates the gateway-MUST-NOT-gain-operator-routes invariant; reintroduces regime mixing one layer down).
3. **Operator REST routes on `apps/ops`'s HTTP port** (rejected: ops's HTTP port (code default `:8082`, host `:8083`) serves health/metrics only (TKT-061; `docs/architecture/ports.md:43-44`); adding public API routes would mix a public surface into the backplane's HTTP listener — and the separate HTTP adapter this route would need is the very service this amendment decides on).

#### Recommendation notes — D1

##### Recommendation note — operator host name

**Recommended value:** `admin.csprng.io` (operator surface) vs `app.csprng.io` (marketplace surface).

**Reasoning:** Follows the `app.host → gateway` half of ADR-027's Edge topology, which this amendment PRESERVES unchanged; the `admin.host → ops` half is SUPERSEDED to `admin.host → operator-edge` (see the supersession table at the top of this amendment). The marketplace client (`apps/web`) and the admin client (`apps/admin`) already have separate origins per ADR-027's Session posture.

**Explicit flag:** This is a recommendation, not a pinned value. The exact domain names are a deployment decision. A formal pin + security review + user sign-off is required before this value is in force.

##### Recommendation note — operator edge listener port

**Recommended value:** HTTP on `:3002` (in-cluster; host port-forward TBD per Tiltfile), gRPC on a mesh-internal port.

**Reasoning:** `docs/architecture/ports.md` shows `:3000` (gateway in-cluster), `:3001` (gateway native-dev only). `:3002` is the next free port in the NestJS HTTP range. The gRPC port follows the mesh-internal pattern (like the gateway's `:55005`).

**Explicit flag:** This is a recommendation, not a pinned value. The exact port must be verified against `docs/architecture/ports.md` and the Tiltfile before deployment. A formal pin is required before this value is in force.

##### Recommendation note — operator auth mechanism

**Recommended value:** OPAQUE-first (per ADR-017) with operator allowlist enforcement at the edge; operator IdP integration per deployment.

**Reasoning:** ADR-027's Session posture already says "Operator auth integrates once (operator IdP/allowlist per deployment)." ADR-017 (accepted) establishes OPAQUE-first as the platform auth construction. The operator edge should reuse the platform auth pattern, not invent a new one.

**Explicit flag:** This is a recommendation, not a pinned value. The exact auth mechanism (OPAQUE vs passkey vs IdP-federated) and the allowlist format are deployment decisions. A formal pin + security review is required before this value is in force.

### D2 — Service topology for the onboarding journey REST APIs

**The gap.** Today the onboarding journey REST APIs are NestJS in `apps/gateway/src/tenant-journey/` — a thin proxy over core's `TenantJourneyService` gRPC. ADR-027's seam splits this surface: the operator half (provision tenant, issue first-admin invite) belongs to the admin surface; the participant half (accept invite, org/team/billing wizard) stays on `apps/web` via the gateway. The question is where the operator half's REST APIs live.

**The two candidates.**

**(a) `apps/ops` (C#/.NET) — a PORT of the frozen contract.** This is NOT a move but a reimplementation of TKT-049's frozen endpoint table (idempotency-key replay, slug-locked 409s, `invalid_role` 400s, token-free invite views, the 201/200/202/400/404/409/422 translation, the `ErrorEnvelope` codes) in C#/.NET.

- **Cost:** The frozen contract has many subtle rules that were frozen and tested in NestJS/TypeScript. Reimplementing them in C# is error-prone: any drift in status-code translation, error-code strings, idempotency replay semantics, or slug-rule enforcement is a contract violation. The port must be verified against the frozen contract field-by-field.
- **Cost:** `apps/ops` is a gRPC backplane per ADR-027's own text, and its HTTP port is health/metrics only (TKT-061; `docs/architecture/ports.md:43-44`). Serving the operator REST APIs from it would mix a public API into the backplane's HTTP listener (probes + public API on the same port). A separate HTTP adapter would still be needed — adding a component rather than removing one.
- **Cost:** The gateway's journey module contains the working, tested translation logic. Porting it discards that investment and re-tests it.
- **Benefit:** The admin client would have one backplane (ops) for all operator acts, simplifying its backend topology.
- **Benefit:** The journey REST logic and the ops gRPC service share the same codebase (C#), enabling shared types and validation.

**(b) A second NestJS service beside the gateway — a MOVE within the same runtime.** The operator half of `apps/gateway/src/tenant-journey/` moves to a new NestJS service (see D1). The frozen contract stays in TypeScript/NestJS where it was frozen and tested. The new service calls core's `TenantJourneyService` via gRPC (the same pattern the gateway uses).

- **Cost:** A new NestJS deployment to operate (but the repo already runs multiple Next.js and NestJS services — this is not unusual).
- **Cost:** The operator half of the journey module must be extracted from the gateway into the new service. This is a move (same language, same runtime), so the frozen contract is preserved — but the extraction must be verified to preserve every frozen field.
- **Benefit:** No language rewrite — the frozen contract stays where it was frozen and tested. Zero port risk.
- **Benefit:** The NestJS service serves HTTP directly (no adapter, no grpc-web proxy).
- **Benefit:** Lane separation — operator APIs are on a separate service from the gateway, respecting the seam ADR-027 drew.
- **Benefit:** The new service calls core via gRPC (same pattern as the gateway), so no gRPC surface change to core.

**The decision: (b) — a second NestJS service.** The port risk in (a) is decisive. The frozen contract was frozen in NestJS/TypeScript on 2026-09-12 (TKT-049) and is covered by tests. Reimplementing it in C#/.NET introduces contract-drift risk for zero architectural benefit: the contract's subtle rules (status-code translation, error codes, idempotency replay, slug rules) exist only as TypeScript today, and `apps/ops` — a gRPC backplane whose HTTP port is health/metrics (TKT-061; `docs/architecture/ports.md:43-44`) — is not where a public API surface belongs. A move within the same runtime preserves the frozen contract byte-for-byte, requires no new service adapter, and keeps the lane separation ADR-027 requires. The cost — one more NestJS deployment to operate — is real but bounded and consistent with the repo's existing multi-service topology.

**The seam is reaffirmed, not widened.** The invite-accept boundary is unchanged: provision tenant and issue first-admin invite are operator acts (admin surface); accept invite and the org/team/billing wizard are participant acts (main-web). The amendment routes no act across the seam. Two consequences:

1. **TKT-049's frozen endpoint table SPLITS across two edges** rather than moving as a unit. The operator half (tenant create/read/update, provisioning status/retry, invite create/list) serves from the operator edge; the participant half (slug availability for the wizard, wizard plan persistence, invite accept) stays on the gateway. The split follows the seam exactly — no endpoint moves across it.

2. **ADR-027 reorders the journey** — provisioning becomes an operator pre-step rather than something the founder's wizard completion triggers. Under ADR-027, the operator provisions the tenant and issues the first-admin invite; the invited admin then accepts and runs the wizard. This is why ADR-027 already lists TKT-049 as "re-scope waits on acceptance" (Deferred table). The frozen contract fields (slug rule, idempotency keys, token-free views, state machine, error codes) are untouched by this amendment; the re-scoping of which actor triggers which transition is a TKT-049 implementation concern that waits on ADR-027's acceptance.

**If the seam should change:** if a future decision moves the wizard (or any participant act) to `apps/admin`, that would break ADR-027's core invariant — the seam test that routes by "is the actor operating or participating?" Such a change must be recorded as an explicit decision point naming what it would break, not made silently. This amendment does not change the seam.

#### Recommendation notes — D2

##### Recommendation note — operator surface URL path prefix

**Recommended value:** `/v1/...` (the frozen contract paths verbatim, without the gateway's global `api` prefix).

**Reasoning:** The gateway applies `app.setGlobalPrefix('api')`, so journey paths on the gateway are `/api/v1/...`. The operator surface should serve the same frozen paths under `/v1/...` (no `api` prefix) to distinguish the operator edge from the participant edge and to keep the frozen contract paths recognizable.

**Explicit flag:** This is a recommendation, not a pinned value. The exact path prefix is a contract decision that must be verified against TKT-049's frozen endpoint table. A formal pin is required before this value is in force.

### D3 — Supersession of TKT-049's 2026-09-12 single-public-origin placement

**The stale row.** TKT-049's 2026-09-12 decision log froze the `/v1/*` journey edge on the gateway under the global `api` prefix "to keep a single public origin" for TLS/CORS/rate-limiting.

**The supersession.** ADR-027's beside-the-gateway topology partially reverses that placement for OPERATOR traffic. The operator half of the journey REST APIs moves to the operator edge (D1/D2), which is a second public origin. The reasoning: the single-public-origin decision was made to avoid duplicating TLS/CORS/rate-limiting across runtimes. But ADR-027's Edge topology (recorded 2026-09-30, supervisor) already established that operator traffic must NOT flow through the gateway — routing operator traffic through the public front door would reintroduce regime mixing one layer down and couple gateway compromise to operator capability. When the two decisions conflict for operator traffic, the trust-boundary decision (ADR-027) wins over the operational-convenience decision (TKT-049 placement). The operator edge replicates TLS, operator auth, and allowlisting — the same properties the single-public-origin decision sought to centralize — so the operational cost of the second origin is bounded.

**What is superseded: PLACEMENT only.** The supersession covers which origin serves the operator half of the journey REST APIs. It does NOT touch the frozen contract fields: slug rule, idempotency keys, token-free views, state machine, error codes, status-code translation, `ErrorEnvelope` shapes. Those stand unless a future amendment explicitly restates them. A reader of the stale TKT-049 rows finds this supersession here, in D3, and in the amendment's decision-log row.

**What is NOT superseded:** The participant half of the journey (accept invite, wizard, team, billing) stays on the gateway under the single-public-origin placement. The TKT-049 placement decision stands for participant traffic — the gateway remains the single public origin for all participant-facing surfaces.

### Consequences of this amendment

- The admin client (`apps/admin`) has a decided HTTP edge: the operator NestJS service, deployed beside the gateway, host-routed, with its own TLS/auth/allowlist.
- The operator half of the journey REST APIs has a decided home: the operator NestJS service, not `apps/ops`.
- TKT-049's frozen endpoint table is now explicitly split across the seam, with the split points named.
- TKT-049's 2026-09-12 single-public-origin placement is explicitly superseded for operator traffic, with the reasoning recorded.
- ADR-027's review loop can now complete: the three open questions (admin HTTP edge, service topology, supersession) are settled, and the ADR can be promoted to `reviewed` once the reviewers return ACCEPT.

### References for this amendment

- `docs/tickets/TKT-273-adr027-service-topology-amendment.md` (the ticket that tracks this amendment)
- `docs/tickets/TKT-049-tenant-journey-impl.md` (the frozen contract and the 2026-09-12 placement decision superseded here)
- ADR-027's Edge topology (recorded 2026-09-30, supervisor) — the invariants this amendment honors
- ADR-005 (HTTP/gRPC dual-server runtime) — scope-checked and NOT applicable: it governs the CORE runtime's `:8080`/`:50051` ports, not `apps/ops`'s surface; it is not a basis for this amendment (see the correction row in the decision log below)
- ADR-017 (auth constructions) — the OPAQUE-first pattern the operator edge reuses
- `docs/architecture/ports.md` — the port map the operator edge's listener port is drawn from
