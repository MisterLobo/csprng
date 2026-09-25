# Ticket: CRK rotation ceremony

- **Type:** feature
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead (owner pro tem — confirm at first row)
- **Created:** 2026-09-26
- **Linked sessions:** `docs/sessions/2026-09-26.md`
- **ADR:** `docs/adr/ADR-026-recording-key-hierarchy.md` §11 (ceremony on auth-method change or compromise + per-tenant re-enrollment interaction, verifiers never ported per ADR-025 §5)
- **Related:** TKT-179 (box 3 homes here); TKT-141 (per-tenant re-enrollment); ADR-025 §5 (verifiers never ported)

## Goal

CRK rotation is a defined ceremony: ordered re-wrap within the tenancy only, `kid` versioning, failure atomicity, old-key retirement — interacting with per-tenant re-enrollment without ever porting verifiers.

## Background / context

Homed from ADR-026 §11 by the TKT-179 pass. Rotation re-wraps within the tenancy only; verifiers are never ported across tenants (ADR-025 §5). Resolves the auth-doc tension (re-wrap vs new-CRK) with a stated ceremony.

## Scope

- In scope: ceremony order (new CRK → re-wrap provider privkey, consumer LT key, live escrowed privs), `kid` versioning, atomicity/rollback, retirement, per-tenancy (N ceremonies per human) semantics.
- Out of scope: implementation (follows the ceremony); TKT-125 Phase 5 consumes it.

## Plan

1. Confirm owner at first row; define ceremony with reasoning.
2. Security reviews atomicity/versioning; record back into ADR references.

## Decision log (reasoning required)

| Date       | Decision                                             | Reasoning                                                                                  | Alternatives rejected (and why)                   |
| ---------- | ---------------------------------------------------- | ------------------------------------------------------------------------------------------ | ------------------------------------------------- |
| 2026-09-26 | Cut as TKT-179 box-3 home (proposed owner)           | Ceremony needs a ticket with a named owner or rotation ships ad hoc                        | Leave in §11 homeless (rejected: silent death)    |
| 2026-09-26 | Owner pro tem backend-lead, confirm-or-replace first | Mirrors TKT-180 pattern: ownerlessness is what the ticket ends, not what blocks opening it | Wait for volunteer (rejected: re-creates the gap) |

## Acceptance criteria

- [ ] Ceremony defined (order, versioning, atomicity, retirement, per-tenancy semantics).
- [ ] ADR reference updated; TKT-125 Phase 5 unblocked on ceremony.

## Verification

Not yet run (draft; no edits).

## Risks / open questions

- Re-wrap vs new-CRK tension with key-hierarchy-auth (password → passkey: no key-material change) must be resolved in the ceremony, not deferred.
