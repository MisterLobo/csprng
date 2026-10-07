# ADR-027: B1 admin web surface separation

- **Status:** draft (awaiting review: security, frontend-lead, and one non-author structural reviewer)
- **Tags:** architecture, security, frontend
- **Date:** 2026-09-30
- **Linked ticket:** `docs/tickets/TKT-049-tenant-journey-impl.md` (re-scope waits on acceptance)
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
