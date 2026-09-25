# Ticket: Tenant-isolated identity — enroll per tenant, no shared users

- **Type:** feature
- **Tags:** architecture, security, backend
- **Status:** open (ADR-025 accepted 2026-09-25; implementation slices un-HELD, implementation owner TBD)
- **Responsible agent:** architect (ADR prerequisite); implementation owner TBD
- **Created:** 2026-09-22
- **Linked sessions:** `docs/sessions/2026-09-22.md`, `docs/sessions/2026-09-25.md`
- **ADR:** `docs/adr/ADR-025-tenant-isolated-identity.md` (accepted 2026-09-25, blob `9ee9657787bd6dc9b0cd0b7a61311194c5b99586`, acceptor security; supersedes stale `3c913dc` pin)

## Goal

Alice (one human) can join multiple tenants. **Scope of isolation: C-side marketplace participants (providers, consumers, independents) get per-tenant isolated identity** — each tenancy a separate enrollment: no shared `users` rows, no shared credential, no shared `sub` across tenants, even when it is the same person. Registration succeeds in every tenant she joins; there is no cross-tenant "user already exists" state. **B1 platform vendor staff retain shared identity** — cross-tenant operation is their job function. **B2 is the tenant (the customer business): tenant admins enroll per tenant** — first admin via B1 provisioning/sales invite, subsequent admins via tenant-admin invite, never self-serve registration. **Providers are C-side like consumers in two kinds**: org-member providers (tutoring schools, institutions — onboarded by their org via tenant/org-issued invites) and independent/solo providers (self-serve like consumers). No B2 or C-side identity is shared across tenants; the shared space holds only the email anchor (routing + SMTP, ADR-025 §6).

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
  - B1/ops identity redesign: operator shared identity stays as-is (one B1 login spans tenants); B2 enrolls per tenant via the invite door (see Goal); login routes by audience and door (operator shared, B2 invite-anchored, C-side channel-scoped) to the correct regime
  - Provisioning lifecycle: email-only invitees during the journey (no `users` row required); tenant born with identity tables; accept materializes in-regime identity (no migration step); shared anchor doctrine (`public.users` routing + SMTP only, exact-match reads, never accretes — schema test)

## Plan

1. architect: draft ADR (or amendment), security as acceptor; acceptance recorded here with hash.
2. backend-lead: slice implementation per ADR (enrollment, login/tenancy, repo/RLS, migration).
3. backend-testing/backend-qa: `go test ./...` + `go vet` + coverage ≥60% internal; rewritten isolation tests green.
4. Supervisor: verify gates, owner commits, index, session.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                          | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | Alternatives rejected (and why)                                                                                                                                             |
| ---------- | ----------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-22 | (User directive) Tenants must not share users even when it is the same person; Alice enrolls per tenant she joins | Per-tenant compromise containment (one password rules all tenancies under sharing — phishing TenantA's login yields TenantB) and per-tenant authentication ceremony (attach path is the only gate under sharing, and consumer self-serve has none); session-of-record 2026-09-22                                                                                                                                                                                                                                                           | Shared identity (rejected: cannot provide per-tenant containment or ceremony at any price; second-tenant consumer join unrepresentable, not just awkward)                   |
| 2026-09-22 | (User directive) Alice must be able to join multiple tenants (acceptance bar)                                     | Marketplace motion requires consumers browsing/booking across tenants; a model where the flagship journey dead-ends on the second attempt is incoherent                                                                                                                                                                                                                                                                                                                                                                                    | Single-tenancy users (rejected: contradicts product motion, never proposed)                                                                                                 |
| 2026-09-22 | (Supervisor) Third door (authenticated self-join) recorded rejected, not built                                    | Keeps shared identity (single credential) so it cannot satisfy the containment/ceremony directives above; building both doors forks the model                                                                                                                                                                                                                                                                                                                                                                                              | Build third door instead (rejected: preserves the properties this ticket removes by directive)                                                                              |
| 2026-09-22 | (Supervisor) ADR gate before implementation                                                                       | Change reverses accepted design (`rbac-rls.md` §2.2, TKT-070 switcher, TKT-052 tests, TKT-102 triple); ticket rules require ADR review + acceptance first                                                                                                                                                                                                                                                                                                                                                                                  | Implement directly (rejected: would fork canonical docs silently)                                                                                                           |
| 2026-09-22 | (User directive) Hybrid scope: shared identity for B1 vendor only; B2 tenant admins + C-side enroll per tenant    | Identity scope follows trust function plus entry scope: B1 vendor staff administer across tenants (sharing is the job requirement); B2 is the tenant business — its admins enroll per tenant (first via B1 provisioning/sales, subsequent via tenant-admin invite; email-only until accept); providers are C-side, onboarded per tenant by their tenant (tenant-issued invites) or self-serve (consumers). Directory need follows entry scope: platform-originated invites need the global email anchor, tenant-channeled entry never does | Isolate B1 too (rejected: operator cost without gain) / share B2/C-side identity across tenants (rejected: correlatable cross-tenant identity; anchor suffices for routing) |
| 2026-09-22 | (User directive, refined) B2/tenant-admin and provider doors; shared space holds email anchor only                | B2 tenant admins: first via B1 provisioning/sales invite, subsequent via tenant-admin invite (no self-serve B2 registration). Providers: tenant-issued invites (org-managed) or self-serve per-tenant registration alongside consumers. Identity lands tenant-scoped at accept/enroll in all cases; the global email anchor (routing + SMTP) is the sole shared artifact                                                                                                                                                                   | Shared B2/C-side identity across tenants (rejected: correlatable cross-tenant identity; anchor suffices)                                                                    |
| 2026-09-25 | (Security acceptor) ADR-025 revision R1–R11 + B1/B2 verified in-text; ADR accepted, TKT-178 boxes closable        | Checked every box against primary text with line cites (architect's hunks + own reads): supersession append-only, inventory decided, B1-invite home, migration split owned, Decision §7, OPEN-only Deferred, A-narrow sentence, link constraints, crypto DRI, normative §8, five-element audit-actor paragraph. Properties preserved or strengthened by every hunk; no trust boundary widened, no correlator added. Residuals carried (N-credential UX, blind-index tag proof, shared-row scan, timing uniformity)                         | Accept-on-stale-hash (rejected: re-pinned to frozen blob); partial acceptance (rejected: all boxes evidenced)                                                               |
| 2026-09-25 | (User directive) B2 enrolls per tenant — supersedes the 2026-09-22 B2-shared-identity row (`a386f54`)             | A shared B2 identity correlates tenancies at rest (backups included) and contradicts the containment/unlinkability directives; second-org join via invite-accept enrolls a second tenant-scoped identity, so the `a386f54` shared-identity attach is reversed by directive                                                                                                                                                                                                                                                                 | Shared B2 identity via `AcceptInvitation` attach (rejected: cross-tenant correlatable credential; the silent reversal without a supersession row is what this row repairs)  |
| 2026-09-25 | Provisional entry decided in ADR §7, not Deferred (ephemeral store class; TKT-051 precedence)                     | TKT-051 already builds on provisional entry and the read-only ceiling is a security property, so deferral would leave a built surface undecided; ADR states the permissive superset (anonymous where TKT-103's vertical dial allows, OTP-gated where it requires) with TKT-051's OTP-gated entry as a conforming instance; ephemeral = memory/Valkey TTL, excluded from the anchor schema test                                                                                                                                             | Deferred-OPEN with DRI/acceptor (rejected: the surface is already under construction in TKT-051; deferring the ceiling defers its negative test)                            |
| 2026-09-25 | Support correlator ruled normatively in ADR §8 (no persisted/logged cross-tenant correlator)                      | Operating support per tenant with dual-control + self-logged cross-tenant investigation preserves unlinkability while keeping incident response possible; tooling only stays deferred; this row is the shared evidence closing TKT-178 R10 and B2 jointly                                                                                                                                                                                                                                                                                  | Leaning-only Deferred ruling (rejected: a leaning satisfies no gate) / persisted cross-tenant correlator (rejected: reintroduces linkage)                                   |

## Acceptance criteria

- [x] ADR accepted + linked here with hash; implementation matches it (accepted 2026-09-25, blob `9ee96577`, acceptor security; implementation slices un-HELD, conformance gates at slice time)
- [ ] Alice enrolls TenantA as Provider → success, isolated identity A
- [ ] Alice enrolls TenantB as Consumer with the same email → success, isolated identity B (no "user already exists" across tenants)
- [ ] Per-tenant credentials: compromise/rotation/recovery in one tenant does not affect the other
- [ ] TenantA session cannot reach TenantB data and vice versa (isolation tests per tenant, rewritten TKT-052 cases)
- [ ] Per-tenant offboard/erasure: removing Alice from B leaves A intact
- [ ] B1/ops: single login still spans tenants (no per-tenant operator credentials); B2 second-org join via invite enrolls a second tenant-scoped identity (no shared B2 identity)
- [ ] Login routes by audience and door to the correct regime (operator shared, B2 invite-anchored, C-side channel-scoped); no cross-regime confusion
- [ ] TKT-052 same-user tests, TKT-070 switcher, TKT-102 cross-attach rule, TKT-125 CRK scope, TKT-051 journey updated to the new model (no stale shared-identity references)
- [ ] `go test ./...` green, `go vet` clean, internal coverage ≥60%

## Verification

Draft — no gates run. Gates (`go test ./...`, `go vet`, coverage) run at implementation slices per plan.

## Risks / open questions

- N credentials UX: password management, per-tenant recovery kits, per-tenant password reset (support burden vs containment gain)
- Same email in N tenants: login start points decided per audience (B2 global anchor-routed; C-side tenant-channel); bare-login landing TBD in slices
- Operator-visible linkage residual: B1/ops with anchor access can map email→tenancies (trust assumption of the operator role; unlinkability binds product surfaces + holder observability)
- Password reuse across tenancies is holder behavior (no shared-password oracle; UX nudge permitted, enforcement forbidden)
- Anchor accretion guard: schema test fails if `public.users` gains profile/verifier/`sub` columns
- Blind-index scope per tenant (000013 already moved the unique index per-tenant — aligns, confirm tag semantics)
- OPAQUE verifiers, `opaque_records.user_id`, audit actor identity, invitations: all currently shared-identity-linked; ADR must re-scope each
- Migration: any existing multi-tenant memberships in dev/prod data; split procedure for shared rows
- B1 admin cross-tenant access model under isolated identity (break-glass vs mirrored admin identities)
- Support/debugging without a cross-tenant correlator (reintroducing one reintroduces linkage — ADR must rule)
- TKT-103 approval/vertical-policy interplay per tenant
- TKT-050 provider journey must branch by kind (org-member invite-accept vs solo self-serve)
