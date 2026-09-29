# ADR-027: B1 admin web surface separation

- **Status:** draft (author: architect; acceptor: security; implementer: frontend-lead)
- **Tags:** architecture, security, frontend
- **Date:** 2026-09-30
- **Linked ticket:** `docs/tickets/TKT-049-tenant-journey-impl.md` (re-scope waits on acceptance)
- **Supersedes nothing.** Implements ADR-025 §4 (no cross-regime confusion) and ADR-011 (provisioning journey) at the client-surface layer; amends neither.

## Context

Tenant onboarding spans two trust regimes. B1 platform vendor staff provision tenants and issue first-admin invites — cross-tenant operation is their job function (ADR-025 §1). Tenant admins then accept invites and run the org/team/billing wizard as _users_ of the marketplace. Today both journeys are scoped to the single public web client (`apps/web`), which also serves consumer/provider signup, booking, and discovery. One client therefore holds operator provisioning flows and tenant-isolated participant flows in one auth state, one session store, one deployment, one CSP.

That is the exact shape ADR-025 §4 forbids at the identity layer ("no cross-regime confusion") reproduced at the surface layer: every future feature must remember which regime it serves, provisioning endpoints ship to every consumer download, and admin actions are a flag away from participant confusion in audit. The design lane already treats the surfaces as distinct (`docs/design/onboarding/admin-console-*` vs `client-*` / `tenant-step*` mockups); implementation does not.

## Decision

Stand up a dedicated B1 admin web client (`apps/admin`, Next.js, Nx-generated) as the SOLE surface for operator acts. The main web client keeps all participant journeys.

| Actor act                                                | Surface         | Rationale                                                                   |
| -------------------------------------------------------- | --------------- | --------------------------------------------------------------------------- |
| Provision tenant, suspend/resume/delete tenant           | admin client    | Operator-only; privileged, audited, allowlistable                           |
| Issue first-admin / sales invite, B1 pending-admin queue | admin client    | Pre-provisioning; no tenant exists yet (ADR-025 §5)                         |
| Operator keys / audit dashboards                         | admin client    | Cross-tenant read is the job function                                       |
| Accept invite, run org/team/billing wizard               | main web client | Tenant admin acts as a _user_; journey UX belongs with marketplace surfaces |
| Consumer/provider signup, booking, discovery             | main web client | Unchanged                                                                   |

Seam test: the invite-accept boundary. Everything before accept (provision, invite) is admin-client; everything from accept on (enrollment ceremony per ADR-025 §5, wizard, team, billing) is main-web. Any future feature is routed by one question — _is the actor operating or participating?_ — and operating acts never ship in the participant bundle.

Session posture: separate origins, separate auth state, separate sessions. Operator auth integrates once (operator IdP/allowlist per deployment); participant auth untouched. `apps/ops` (C# gRPC) remains the API backplane for both; this ADR decides surfaces, not services — no ops-service change.

## Edge topology (recorded 2026-09-30, supervisor)

Admin traffic sits BESIDE the gateway, not behind it — this is the
existing topology, not a change: `apps/ops` listens separately (HTTP
`:8082`, gRPC `:50054`), the gateway carries no ops routes, and infra
deploys ops as its own workload. Routing operator traffic through the
public front door would reintroduce regime mixing one layer down (a
second auth regime plus B1 tenant-scope exemptions inside tenant-channel
middleware) and couple gateway compromise to operator capability.

Constraint: services stay separate (own listeners, credentials, network
policy, audit). A shared edge is permitted ONLY as host-based routing
(`admin.host → ops`, `app.host → gateway`) with no service coupling
behind it. The admin path replicates minimally what the gateway provides
for public traffic: TLS, operator auth, allowlisting. The gateway MUST
NOT gain operator routes.

## Consequences

### Positive

- Cross-regime confusion becomes structurally unrepresentable instead of review-dependent; unlinkability (ADR-025 §2) gains origin-level enforcement (no shared cookies/storage between operator and participant contexts).
- Provisioning endpoints leave the public bundle: smaller attack surface, allowlist/VPN/CSP options that cannot apply to the marketplace client.
- Audit attribution by construction (operator acts occur only in the operator surface).
- TKT-049 splits cleanly along the seam (wizard stays, provisioning moves with a named handoff).

### Negative

- Second Next.js deployment + operator auth integration (bounded: admin console UI barely overlaps consumer UI; shared components via the existing workspace pattern).
- Short-term duplication of shell concerns (layout, error pages) until the shared library covers both.

## Alternatives Rejected

1. **Operator flows in the main web client behind role flags** (rejected: flags are discipline, not structure; ships privileged paths to every consumer; audit attribution by flag).
2. **Provisioning UI inside `apps/ops`** (rejected: category error — `apps/ops` is the gRPC backplane, not a UI surface; would bolt web serving onto the privileged service).
3. **Single client with path-based separation (`/admin/*`)** (rejected: same origin, same session store, same bundle, same deployment — separation by URL prefix inherits every confusion mode above while looking decided).

## Decision Log

| Date       | Decision                                                                                                             | Reasoning                                                                                                                                                                                                                                                                                                                                      | Alternatives Rejected                                                       |
| ---------- | -------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------- |
| 2026-09-30 | B1 admin acts get a dedicated web client; tenant participation stays on main web; seam is the invite-accept boundary | Trust function differs by actor (ADR-025 §1, §4): operators are cross-tenant by job, participants isolated with unlinkability (§2). One surface mixes regimes in auth state, bundle, and audit; two origins enforce the split structurally. Pre-provisioning acts (no tenant exists, ADR-025 §5) cannot live in a tenant-scoped client at all. | Single client + flags; UI in `apps/ops`; path-prefix separation (see above) |
