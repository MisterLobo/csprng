# Ticket: Booking retention matrix

- **Type:** feature
- **Tags:** database, security, design
- **Status:** open (handoff: TKT-142 done)
- **Responsible agent:** database-lead
- **Created:** 2026-09-22
- **Linked sessions:** `docs/sessions/2026-09-22.md`

## Goal

Every booking data class has a named owner, a retention window, and a deletion-attestation
mechanism — so lifecycle deletion (incl. Phase-3 blinding interplay) is specified before it is
needed.

## Background / context

ADR-007 defines no data lifecycle: bookings, PII/blinded columns, Temporal histories, audit
events, and Valkey slot-cache entries accumulate without owners or windows. TKT-125 Phase 5 owns
ephemeral-key destruction on cancel/complete; this ticket is the booking-side analogue following
the ADR-026 retention-owner pattern (named ticket + 24h default-deny interim where applicable).
Related: TKT-125 Phase 5, ADR-007 A4, TKT-139 (blind-index sweep).

## Scope

- In scope — one row each with owner, window, deletion attestation:
  - Booking ciphertext / blinded PII columns (interplay with TKT-125 Phase 5 + TKT-139).
  - Booking metadata (non-PII operational fields).
  - Temporal workflow histories (per ADR-002 retention posture).
  - Booking audit events (TKT-126 trail; retention vs immutability tension stated).
  - Valkey slot-cache entries (TTL + invalidation on override change).
- Out of scope / non-goals:
  - Executing deletions (this ticket specifies matrix + attestation; bulk execution is a follow-up if heavy).
  - Recording retention (ADR-026 §11 follow-ups own that).

## Plan

1. Enumerate data classes with table/cache/history locations.
2. Assign owner + window per row; resolve audit-immutability vs deletion tension explicitly.
3. Define deletion attestation (what record proves deletion, who verifies).
4. Record interim default-deny rule where the owner has not yet acted.

## Decision log (reasoning required)

| Date       | Decision                                                         | Reasoning                                                                                                         | Alternatives rejected (and why)                                                                      |
| ---------- | ---------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as draft; matrix + attestation specified, execution deferred | Deletion without specified owners/windows causes either premature loss (audit trail) or indefinite hoarding (PII) | Immediate bulk-deletion implementation (rejected: windows need owner sign-off first; executes blind) |

## Acceptance criteria

- [ ] Matrix covers all five rows; each has owner, window, attestation.
- [ ] Audit-immutability vs deletion tension resolved in writing.
- [ ] TKT-125 Phase 5 / TKT-139 interfaces referenced (no conflicting destruction rule).
- [ ] Interim default-deny recorded where applicable.

## Verification

Not yet run.

## Risks / open questions

- Legal/regulatory windows (TKT-132 compliance research) may override proposed windows — cross-check before finalizing.
- Temporal history retention is platform-operated; owner may sit outside the booking team.
