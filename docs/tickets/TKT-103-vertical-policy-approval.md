# Ticket: Vertical-keyed entry policy + provider approval workflow

- **Type:** feature
- **Tags:** backend, frontend
- **Status:** open (spec frozen 2026-09-15; implement after TKT-102 — approval states attach to memberships TKT-102 creates)
- **Responsible agent:** unassigned (slices: backend-auth policy engine, frontend-dev console inbox, backend-qa gates)
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Related tickets:** TKT-102 (enrollment — creates the memberships this governs), TKT-050 (provider journey), TKT-049 (T2 surface), TKT-092 (admin console), TKT-051 (discovery must honor approval), TKT-098 (glossary for copy), ADR-004 (audit)

## Goal

Provider entry and bookability are governed by vertical-keyed policy: industry resolves safe defaults (entry mode, verification, approval), tenant admin reviews/overrides during onboarding, B1 can preset at provisioning — and no provider becomes bookable supply without passing its required gates.

## Background / context

Session design 2026-09-15 (user-steered, recorded here as frozen spec):

- Entry matrix: consumers self-serve in both columns; Independents self-serve (unregulated) vs B2-org-invited (regulated — no solo practice: the independent operates under the inviting tenant's umbrella); org-managed providers invite-only always; org admins via wizard/sales. Invites are issued by the tenant (B2) admin, never B1.
- Approval as state: `invited → profile_complete → availability_set → pending_approval → active` (or `rejected`); bookable flag derived from approval, never self-asserted. Approver is always the tenant (B2) admin of the scope the provider joins — org tenant, or umbrella tenant for regulated independents (certification packet attached). Never B1; auto-approval only where policy explicitly allows it.
- Defaults are platform assumptions: auto-resolved from T1 industry, shown as such ("we assumed X because you're a Y practice"), overridable, never required. Precedence: B1-set at provisioning → tenant (B2) admin override (T2/console) → industry default; who-set-it audited (ADR-004). Actor guard: tenant admin = B2 admin (`b2.org_admin`), never B1 (`b1.platform_admin`) — see glossary. Whether B1-set is overridable by the tenant admin or a compliance lock is an open product call (see Risks).
- T2 gets a "join policy" review section next to invites; full management in admin console settings (TKT-092 area).
- Out: plan-tier gating of safety features (open product question, default available-on-all-tiers).

## Scope

- In scope (when implemented):
  - Policy engine: industry → defaults table; override storage (who/when); precedence resolution; audit events.
  - Invite tokens are always tenant-attaching, issued by the tenant (B2) admin — one capability system, no platform-issued entitlements (corrected 2026-09-15 per user steer).
  - Approval workflow: pending/rejected states, tenant-admin inbox (console team table), reason on reject, certification packet for regulated, discovery gating on approval (TKT-051 query honors it).
  - B1 provisioning override input; T2 join-policy review section (frontend, plain language per glossary).
  - Tests + QA gates per repo rules.
- Out of scope / non-goals:
  - Enrollment writes themselves (TKT-102).
  - Changing the audience table or the slug/tid and membership-authority rules (settled).
  - Real SMTP/vendor email.

## Plan

1. TKT-102 lands first (memberships exist to govern).
2. backend-auth: policy engine + tenant-attach invite validation + approval transitions.
3. frontend-dev: T2 join-policy section + console inbox; backend-qa/testing gates.
4. Supervisor: verify, owner commits, session.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                       | Reasoning                                                                                                                                                                        | Alternatives rejected (and why)                                                       |
| ---------- | -------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- |
| 2026-09-15 | (Supervisor) Policy + approval as second ticket behind TKT-102 | Approval governs memberships; governing what doesn't exist yet couples the unblocker to the engine + inbox and delays logins. TKT-102 records the seam (status/visibility hook). | Bundling into TKT-102 (rejected: delays the login unblocker on console + policy work) |

## Acceptance criteria

- [ ] Industry resolves defaults with no admin action; UI labels them assumptions with override affordance.
- [ ] T2 join-policy review + console management + B1 preset all write through one precedence engine with audit.
- [ ] Unapproved providers excluded from bookable supply (discovery query test).
- [ ] Regulated Independent path: platform invite → ind\_ + certification → approval → bookable.
- [ ] `go test` green + `go vet` clean on touched packages; frontend checks per team norms.

## Verification

<TBD — implement after TKT-102.>

## Risks / open questions

- B1-set vs tenant-admin sovereignty (open product call 2026-09-15): can the B2 admin override platform-set policy, or is B1-set a compliance lock (e.g. regulated verticals stay invite-only + approval regardless of tenant preference)? Tenant admin = B2 admin, never B1 — the precedence chain must name the actor precisely either way.

- Plan-tier gating of safety features (open product question; default all-tiers).
- Auto vs B2-admin approval for regulated Independents (resolved 2026-09-15: B2 admin of the umbrella tenant approves; platform never human-approves — user steer "approval and invites is done by b2 admin not b1").
- Auto-approval criteria for unregulated (instant vs delayed?) — spec explicitly.
- Workspace is dirty with other slices' work; stage only owned files.
