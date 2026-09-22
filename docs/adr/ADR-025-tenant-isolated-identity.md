# ADR-025: Tenant-isolated identity for C-side participants

- **Status:** draft
- **Tags:** architecture, security, backend
- **Date:** 2026-09-22
- **Linked ticket:** `docs/tickets/TKT-141-tenant-isolated-identity.md` (requires this ADR reviewed + accepted before implementation starts)

## Context

The current model shares identity platform-wide: one `public.users` row, one credential, one `sub`, N membership rows (`membership.go:44-58`, `docs/architecture/rbac-rls.md` §2.2, TKT-070 workspace switcher, TKT-052 same-user tests). Session analysis 2026-09-22 (recorded in TKT-141) proved the consumer second-tenant join is not merely awkward but **unrepresentable** under that model:

| Join path                              | First tenant                | Second tenant, same human                                             |
| -------------------------------------- | --------------------------- | --------------------------------------------------------------------- |
| Registration form (self-serve)         | enrollment triple (TKT-102) | cross-attach deny ("user already exists")                             |
| Invitation accept (`AcceptInvitation`) | succeeds                    | by design unavailable for consumers — see invitation-scope rule below |

The conjunction of three individually-sensible rules — cross-attach deny plus invite-only org plus self-serve consumer — seals the only consumer door. The consumer browsing and booking across tenants is the core marketplace motion (TKT-051 client journey); the flagship journey fails on the second attempt.

Email-gated routing variants were considered as context and do not repair the join: login routing leads to no join path, so the denial stands regardless of where login lands. A membership-link variant — a system-issued email-ownership-gated self-attach, a distinct primitive from admin grants — remains OPEN for future proposal and is not decided here.

This ADR is consistent with ADR-001 (E2EE scope, L1–L4 hierarchy, non-unwrap rule) and amends nothing in it: per-tenant identity changes which identity rows credentials and wrapped material attach to, not the layering, custody, or the rule that the server never requests unwrap of L1 key material.

## Decision

### 1. Hybrid identity scope

Shared identity is retained for B1 platform admins and B2 org staff. Cross-tenant operation (B1) and org-internal operation (B2) are their job functions; isolating operator logins per tenant would multiply credentials for zero threat-model gain. B2 staff joining a second org do so invite-only: the existing `AcceptInvitation` door binds the second-org membership to the shared B2 identity (decided 2026-09-22) — no per-org enrollment, no new credential.

Per-tenant isolated identity applies to C-side marketplace participants (providers, consumers, independents). Each tenancy is a separate enrollment with its own identity row, its own credential, and its own `sub`. No `users` rows are shared across tenants for C-side participants.

Reasoning: identity scope follows trust function. Operators administer across tenants (B1) or inside their org (B2), so sharing is their job requirement. Marketplace participants transact within tenants that distrust each other, so sharing is pure exposure: one compromised credential rules all tenancies, and the attach path — the only authentication ceremony under sharing — has no gate on the consumer self-serve door.

### 2. Observational unlinkability (C-side property)

A human holding tenancies in N tenants cannot observe any linkage between them. Credentials, sessions, and recovery are per tenant. No surface — login, signup, password reset, error messages, emails, tenant switcher — reveals that the same human holds another tenancy. Behavioral tests assert the negative: exercising TenantA surfaces reveals nothing about TenantB membership and vice versa.

Reasoning: per-tenant containment without unlinkability leaks the tenancy graph through the authentication surface itself (enumeration via "already exists", reset emails, switcher contents). The property is stated behaviorally so slices can test it without pinning message strings, token shapes, or timing values here.

### 3. Invitation scope

Invitations are designed for L2 and L3 (org membership, platform grants) and within L1 for org-managed providers only — never consumers or clients. Consumer flows must never depend on an invite step: no product flow issues consumer invites, and none may be added as a workaround for second-tenant join.

Reasoning: the invitation primitive is an admin grant (someone with authority admits someone else). Consumer self-serve join is the opposite direction (the joiner admits themselves). Routing consumer join through an admin-grant primitive would couple the flagship marketplace motion to an operator action that by design never exists for consumers.

### 4. Enrollment rule (consequence of the above)

Registration succeeds in every tenant the participant joins. There is no cross-tenant "user already exists" state for C-side identity. Reuse of the same email across tenants yields distinct isolated identities, each with its own credential lifecycle (compromise, rotation, recovery in one tenant does not affect the other) and its own offboard/erasure (removing the participant from one tenant leaves the others intact). Login routes by audience to the correct regime (operator shared vs participant isolated) with no cross-regime confusion.

## Alternatives Rejected

| Alternative                                                         | Reason Rejected                                                                                                                                                                      |
| ------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Share-everyone status quo (one identity row, N memberships for all) | Provides no per-tenant compromise containment, no per-tenant ceremony on the consumer door, and no unlinkability; leaves the consumer second-tenant join unrepresentable.            |
| Isolate-everyone including B1/B2 operators                          | Multiplies operator logins per tenant for zero threat-model gain, since cross-tenant/org operation is the operator job function.                                                     |
| Third-door authenticated self-join under shared identity            | Keeps the single shared credential so it cannot satisfy the containment and ceremony properties above, and repairs only the join cell while preserving the shared-identity exposure. |

## Consequences

What this decision requires (slices owned by implementation tickets after acceptance):

- TKT-052 same-user tests rewritten from shared-identity assertions to per-tenant isolation assertions (including the unlinkability negative cases).
- TKT-070 workspace switcher redesigned: no shared session spanning C-side tenancies, no surface revealing cross-tenant linkage.
- TKT-102 cross-attach rule re-scoped: the deny no longer applies across tenants for C-side enrollment; each tenant enrolls independently.
- TKT-125 client key material (CRK) resolved per (person, tenant) for C-side, consistent with ADR-001 layering and the non-unwrap rule.
- TKT-051 second-tenant booking journey becomes representable via the registration door in each tenant.
- Login audience routing: operator regime (shared) vs participant regime (isolated), with no cross-regime confusion.
- Per-tenant re-scoping of OPAQUE verifier records, blind-index records, and audit actor identity (all currently shared-identity-linked).
- Migration of existing shared identity rows into per-(person, tenant) identities, including any existing multi-tenant memberships in dev/prod data.

What is forbidden by this decision: reintroducing a cross-tenant "user already exists" denial for C-side enrollment; adding a consumer-invite step as a join workaround; reusing one credential or `sub` across C-side tenancies; any login, reset, error, email, or switcher surface that reveals cross-tenant linkage.

## Deferred / OPEN (not decided here)

- Login disambiguation for reused emails across tenants (which tenancy a bare login lands in).
- N-credential UX: password management, per-tenant recovery kits, per-tenant reset burden vs containment gain.
- Support and debugging correlator ruling: operating without a cross-tenant correlator, since reintroducing one reintroduces linkage.
- Blind-index tag semantics under per-tenant scoping (per-tenant unique index move already aligns; confirmation owned by slices).
- Membership-link self-attach primitive (system-issued, email-ownership-gated; distinct from admin grants): OPEN for future proposal, not decided here.
- Single-tenant-deployment portability: recorded as expected benefit of per-tenant identity; design TBD in slices.

## References

- `docs/tickets/TKT-141-tenant-isolated-identity.md` (Goal, Background incl. join-path matrix + invitation-scope rule, Scope, Decision log, ACs, Risks — deciding ticket; acceptance recorded there, not here)
- `docs/architecture/rbac-rls.md` (shared-identity §2.2 reversed by this ADR for C-side)
- `docs/tickets/TKT-102-cross-attach.md` (cross-attach rule re-scoped)
- `docs/tickets/TKT-052-same-user-tests.md` (isolation tests rewritten)
- `docs/tickets/TKT-070-OPAUTH-full-layer.md` (switcher + OPAQUE layer re-scoped)
- `docs/tickets/TKT-125-*.md` (CRK per-(person, tenant) resolution)
- `docs/tickets/TKT-051-*.md` (client journey second-tenant booking)
- ADR-001 (E2EE key hierarchy + non-unwrap rule; consistency reference, not amended)
- ADR-004 (RBAC + RLS enforcement model)
- ADR-017 (properties-over-primitives tone followed here: properties ratified, values left to slices)
- `docs/adr/README.md` (lifecycle: draft → pending → in-review → accepted)
