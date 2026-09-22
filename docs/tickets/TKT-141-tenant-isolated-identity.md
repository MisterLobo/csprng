# Ticket: Tenant-isolated identity — enroll per tenant, no shared users

- **Type:** feature
- **Tags:** architecture, security, backend
- **Status:** draft
- **Responsible agent:** architect (ADR prerequisite); implementation owner TBD
- **Created:** 2026-09-22
- **Linked sessions:** `docs/sessions/2026-09-22.md`
- **ADR:** `docs/adr/ADR-025-tenant-isolated-identity.md` (draft, `3c913dc` — acceptance pending; implementation HELD until accepted, then record hash here)

## Goal

Alice (one human) can join multiple tenants. **Scope of isolation: C-side marketplace participants (providers, consumers, independents) get per-tenant isolated identity** — each tenancy a separate enrollment: no shared `users` rows, no shared credential, no shared `sub` across tenants, even when it is the same person. Registration succeeds in every tenant she joins; there is no cross-tenant "user already exists" state. **B1 platform admins and B2 org staff retain shared identity** — cross-tenant (B1) or org-internal (B2) operation is their job function; isolating operator logins per tenant would be pure cost with no threat-model gain.

Core property — **observational unlinkability:** Alice herself cannot observe any linkage between her tenancies. Separate credentials, sessions, and recovery per tenant; no surface (login, signup, password reset, error messages, emails, tenant switcher) reveals that the same human holds both. Behavioral tests must assert the negative: exercising TenantA surfaces reveals nothing about TenantB membership and vice versa.

## Background / context

The current model shares identity platform-wide (one `public.users` row, one credential, one `sub`, N membership rows — `membership.go:44-58`, `rbac-rls.md` §2.2, TKT-070 workspace switcher, TKT-052 same-user tests). Session analysis 2026-09-22 proved the consumer second-tenant join is not merely awkward but **unrepresentable**:

| Join path                                                 | First tenant                   | Second tenant, same human                                    |
| --------------------------------------------------------- | ------------------------------ | ------------------------------------------------------------ |
| Registration form (self-serve)                            | ✅ enrollment triple (TKT-102) | ❌ cross-attach deny ("user already exists")                 |
| Invitation accept (`AcceptInvitation`, `bun_repo.go:619`) | ✅                             | ❌ by design for consumers — see invitation-scope rule below |

Per user direction 2026-09-22, **invitations are designed for L2 and L3, and within L1 for org-managed providers only — never consumers/clients.** Consumer flows must never depend on an invite step (no product flow issues consumer invites; none may be added as a workaround for second-tenant join). The consumer's sole door is therefore the registration form, which the cross-attach deny currently bolts shut for the second tenant.

Conjunction of three individually-sensible rules (cross-attach deny + invite-only org + self-serve consumer) seals the only consumer door. The consumer browsing across tenants is the core marketplace motion (TKT-051 client journey) — the flagship journey fails on the second attempt. Email-gated routing cannot fix it (login leads to no join path). Remaining options were a third door (authenticated self-join, keeps shared identity) or this ticket (per-tenant identity); user direction selected this ticket.

## Scope

- In scope:
  - ADR deciding the per-tenant identity model (identity rows tenant-scoped or per-(person,tenant); credential-per-tenant ceremony; login disambiguation for reused emails; blind-index/O​PAQUE-record/audit scoping; migration of existing shared rows; B1 cross-tenant access)
  - Enrollment/login/`DeriveTenancy` redesign per the ADR
  - Rewrites owned by the change: TKT-052 same-user tests, TKT-070 workspace switcher, TKT-102 cross-attach rule, TKT-125 CRK per-(person,tenant) resolution, TKT-051 second-tenant booking
- Out of scope / non-goals:
  - Any implementation before the ADR is accepted (gate, not sequencing preference)
  - Third-door authenticated self-join under shared identity (recorded rejected alternative)
  - B1/B2 identity redesign: operator shared identity stays as-is (one B1 login spans tenants; B2 staff keep org-scoped shared identity); login must route by audience (operator vs participant) to the correct regime

## Plan

1. architect: draft ADR (or amendment), security as acceptor; acceptance recorded here with hash.
2. backend-lead: slice implementation per ADR (enrollment, login/tenancy, repo/RLS, migration).
3. backend-testing/backend-qa: `go test ./...` + `go vet` + coverage ≥60% internal; rewritten isolation tests green.
4. Supervisor: verify gates, owner commits, index, session.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                           | Reasoning                                                                                                                                                                                                                                                                                                                            | Alternatives rejected (and why)                                                                                                                              |
| ---------- | ------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 2026-09-22 | (User directive) Tenants must not share users even when it is the same person; Alice enrolls per tenant she joins  | Per-tenant compromise containment (one password rules all tenancies under sharing — phishing TenantA's login yields TenantB) and per-tenant authentication ceremony (attach path is the only gate under sharing, and consumer self-serve has none); session-of-record 2026-09-22                                                     | Shared identity (rejected: cannot provide per-tenant containment or ceremony at any price; second-tenant consumer join unrepresentable, not just awkward)    |
| 2026-09-22 | (User directive) Alice must be able to join multiple tenants (acceptance bar)                                      | Marketplace motion requires consumers browsing/booking across tenants; a model where the flagship journey dead-ends on the second attempt is incoherent                                                                                                                                                                              | Single-tenancy users (rejected: contradicts product motion, never proposed)                                                                                  |
| 2026-09-22 | (Supervisor) Third door (authenticated self-join) recorded rejected, not built                                     | Keeps shared identity (single credential) so it cannot satisfy the containment/ceremony directives above; building both doors forks the model                                                                                                                                                                                        | Build third door instead (rejected: preserves the properties this ticket removes by directive)                                                               |
| 2026-09-22 | (Supervisor) ADR gate before implementation                                                                        | Change reverses accepted design (`rbac-rls.md` §2.2, TKT-070 switcher, TKT-052 tests, TKT-102 triple); ticket rules require ADR review + acceptance first                                                                                                                                                                            | Implement directly (rejected: would fork canonical docs silently)                                                                                            |
| 2026-09-22 | (User directive) Hybrid scope: shared identity for B1/B2 operators only, isolated identity for C-side participants | Identity scope follows trust function: operators administer across tenants (B1) or inside their org (B2) — sharing is their job requirement; marketplace participants transact within tenants that distrust each other — sharing is pure exposure. Isolating B1 per tenant would multiply operator logins for zero threat-model gain | Isolate everyone incl. B1/B2 (rejected: operator cost without gain) / share everyone incl. C-side (rejected: restores the status quo this ticket dismantles) |
| 2026-09-22 | (User directive) B2 staff invite-only, including second-org attach                                                 | B2 onboarding is admin-mediated by design (invitations serve L2/L3 + org-managed providers); the existing `AcceptInvitation` door already binds a second-org membership to the shared B2 identity with no new enrollment, so no new path is needed and shared B2 identity is sufficient                                              | Per-org B2 enrollment like C-side (rejected: multiplies operator credentials for a population whose cross-org moves are admin-mediated anyway)               |

## Acceptance criteria

- [ ] ADR accepted + linked here with hash; implementation matches it
- [ ] Alice enrolls TenantA as Provider → success, isolated identity A
- [ ] Alice enrolls TenantB as Consumer with the same email → success, isolated identity B (no "user already exists" across tenants)
- [ ] Per-tenant credentials: compromise/rotation/recovery in one tenant does not affect the other
- [ ] TenantA session cannot reach TenantB data and vice versa (isolation tests per tenant, rewritten TKT-052 cases)
- [ ] Per-tenant offboard/erasure: removing Alice from B leaves A intact
- [ ] B1 operator: single login still spans tenants (no per-tenant admin credentials); B2 staff keep org-scoped shared identity
- [ ] Login routes by audience to the correct regime (operator shared vs participant isolated); no cross-regime confusion
- [ ] TKT-052 same-user tests, TKT-070 switcher, TKT-102 cross-attach rule, TKT-125 CRK scope, TKT-051 journey updated to the new model (no stale shared-identity references)
- [ ] `go test ./...` green, `go vet` clean, internal coverage ≥60%

## Verification

Draft — no gates run. Gates (`go test ./...`, `go vet`, coverage) run at implementation slices per plan.

## Risks / open questions

- N credentials UX: password management, per-tenant recovery kits, per-tenant password reset (support burden vs containment gain)
- Same email in N tenants: login disambiguation (channel/slug-scoped login? which tenant does a bare login land in?)
- Blind-index scope per tenant (000013 already moved the unique index per-tenant — aligns, confirm tag semantics)
- OPAQUE verifiers, `opaque_records.user_id`, audit actor identity, invitations: all currently shared-identity-linked; ADR must re-scope each
- Migration: any existing multi-tenant memberships in dev/prod data; split procedure for shared rows
- B1 admin cross-tenant access model under isolated identity (break-glass vs mirrored admin identities)
- Support/debugging without a cross-tenant correlator (reintroducing one reintroduces linkage — ADR must rule)
- TKT-103 approval/vertical-policy interplay per tenant
