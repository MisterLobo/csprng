# Ticket: ADR-011 subdomain provisioning design update

- **Type:** docs
- **Tags:** architecture, backend, docs
- **Status:** open
- **Responsible agent:** architect
- **Created:** 2026-09-07
- **Linked sessions:** (none yet)

## Goal

Update ADR-011 to specify the complete subdomain provisioning design, covering wizard flow, resource creation on completion, uniqueness validation, provisioning UX, cleanup of abandoned sessions, and the tenant state machine.

## Background / context

Subdomain provisioning is a cross-cutting concern spanning the onboarding wizard (frontend), tenant state management (backend), and infrastructure provisioning (Temporal, Postgres, OpenBao, Valkey). ADR-011 currently does not capture these details. This design ticket (TKT-047) will update ADR-011 and gate the implementation ticket (TKT-048) which implements the CLI tool that creates the actual infrastructure resources.

Related tickets:

- **TKT-048** — Implementation: CLI subdomain provisioning (implementation ticket, depends on this design)

## Scope

- In scope:
  - Update ADR-011 with full subdomain provisioning design
  - Wizard step 1 slug selection (Phase 1, before provisioning)
  - Provisioning fires on wizard completion only
  - Subdomain → infrastructure mapping: Temporal namespace, Postgres schema, OpenBao/Valkey prefixes
  - Subdomain uniqueness validated at step 1
  - Provisioning progress UX on "Complete" page
  - Cleanup job for abandoned wizard sessions (orphaned resources)
  - Tenant state machine: `wizard_in_progress → provisioning → active`
- Out of scope / non-goals:
  - Frontend component implementation (TKT-048 covers the CLI only) -具体 API route handler implementation (separate future ticket)
  - Multi-tenant isolation deep-dive (separate ADR)

## Plan

1. Draft updated ADR-011 section for subdomain provisioning
2. Review with backend-lead and frontend-lead for API/UX alignment
3. Finalize and record decision log
4. Gate TKT-048 to start after this design is accepted

## Decision log (reasoning required)

| Date       | Decision                                                         | Reasoning                                                                                         | Alternatives rejected (and why)                                           |
| ---------- | ---------------------------------------------------------------- | ------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------- |
| 2026-09-07 | Slug chosen in wizard step 1, not at registration                | Slug is a user-facing choice that should be validated before any provisioning cost is incurred    | Late slug selection wastes infra resources on abandoned tenants           |
| 2026-09-07 | Provisioning fires on wizard completion, not step 1              | Avoids partial provisioning if user abandons mid-wizard; aligns with pay-as-you-go infra model    | Immediate provisioning on step 1 risks orphaned resources                 |
| 2026-09-07 | Subdomain uniqueness validated at step 1                         | Fails fast with clear UX; avoids wasting user time entering data for an unavailable slug          | Validating at completion is too late and creates confusing error flows    |
| 2026-09-07 | Provisioning progress UX on "Complete" page                      | User sees tangible progress; prevents double-submits; sets expectation for async operation        | Silent background provisioning creates confusion about status             |
| 2026-09-07 | Cleanup job for abandoned sessions                               | Wizard sessions that never complete should not leave dangling infra resources                     | Leaving orphaned resources bloats infra cost and creates security surface |
| 2026-09-07 | Tenant state machine: wizard_in_progress → provisioning → active | Explicit states prevent invalid transitions (e.g., provisioning twice, using tenant before ready) | Simpler boolean "active" flag loses auditability and transition clarity   |

## Acceptance criteria

- [ ] ADR-011 updated with subdomain provisioning section
- [ ] Slug selection timing documented (wizard step 1)
- [ ] Provisioning trigger documented (wizard completion only)
- [ ] Subdomain → infra mapping documented (Temporal namespace, Postgres schema, OpenBao path, Valkey prefix)
- [ ] Uniqueness validation point documented (step 1)
- [ ] Provisioning progress UX documented ("Complete" page)
- [ ] Cleanup job for abandoned sessions documented
- [ ] Tenant state machine documented with all three states
- [ ] Cross-reference to TKT-048 present in both tickets

## Verification

<In-scope design review — no code verification applicable. Review sign-off from architect + backend-lead + frontend-lead required before closing.>

## Risks / open questions

- **Risk:** Temporal namespace creation is async — if the wizard "Complete" page polls for status, what is the failure/retry UX if Temporal is slow?
- **Risk:** OpenBao and Valkey must be network-accessible from the provisioning service — dependency injection pattern needed to avoid hardcoded addresses.
- **Open question:** Should the cleanup job run on a schedule, or be event-driven (e.g., fire N minutes after wizard session last activity)?
- **Open question:** Is there a maximum slug length enforced at the UI layer, or only at the infrastructure layer?
