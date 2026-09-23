# Ticket: Booking retention matrix

- **Type:** feature
- **Tags:** database, security, design
- **Status:** open (handoff: TKT-142 done)
- **Responsible agent:** database-lead
- **Created:** 2026-09-22
- **Linked sessions:** `docs/sessions/2026-09-22.md`

## Goal

Design-only: every Phase-0 booking data class has a named owner, a retention window, and a
deletion-attestation mechanism — so lifecycle deletion is specified before it is needed.
Part of TKT-125 Phase 0 (plaintext booking flow); Phase-3 blinding interplay is a
forward-compat note only, owned by TKT-125 Phase 3/5.

## Background / context

ADR-007 defines no data lifecycle: bookings, PII/plaintext columns, Temporal histories, audit
events, and Valkey slot-cache entries accumulate without owners or windows. This is a
Phase-0 design ticket (TKT-125 Phase 0: booking flow works with plaintext PII; encryption
layered on in Phase 3). TKT-125 Phase 5 (ephemeral-key destruction on cancel/complete) and
blinded-column work are future interfaces noted for forward-compat only — this matrix must
not conflict with them when they land. It follows
the ADR-026 retention-owner pattern (named ticket + 24h default-deny interim where applicable).
Related: TKT-125 Phase 0 (parent scope) / Phase 5 (future), ADR-007 A4.

## Scope

- In scope — one row each with owner, window, deletion attestation:
  - Booking PII fields (plaintext in Phase 0; forward-compat note for Phase-3
    ciphertext / blinded columns owned by TKT-125 Phase 3/5).
  - Booking metadata (non-PII operational fields).
  - Temporal workflow histories (per ADR-002 retention posture).
  - Booking audit events (TKT-126 trail; retention vs immutability tension stated).
  - Valkey slot-cache entries (TTL + invalidation on override change).
- Out of scope / non-goals:
  - Executing deletions (design-only ticket: specifies matrix + attestation; bulk execution is a follow-up if heavy).
  - Phase-3 blinding / ephemeral-DHKE construction (owned by TKT-125 Phase 3/5).
  - Recording retention (ADR-026 §11 follow-ups own that).

## Plan

1. Enumerate data classes with table/cache/history locations.
2. Assign owner + window per row; resolve audit-immutability vs deletion tension explicitly.
3. Define deletion attestation (what record proves deletion, who verifies).
4. Record interim default-deny rule where the owner has not yet acted.

## Decision log (reasoning required)

| Date       | Decision                                                         | Reasoning                                                                                                                                                                                                                   | Alternatives rejected (and why)                                                                                           |
| ---------- | ---------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as draft; matrix + attestation specified, execution deferred | Deletion without specified owners/windows causes either premature loss (audit trail) or indefinite hoarding (PII)                                                                                                           | Immediate bulk-deletion implementation (rejected: windows need owner sign-off first; executes blind)                      |
| 2026-09-23 | Scope to Phase-0 design-only; Phase-3/5 as forward-compat        | User correction: 146 is a design ticket in TKT-125 Phase 0 (plaintext flow), not Phase 3 — ciphertext/blinded columns do not exist yet, so the matrix rows cover Phase-0 classes plus a non-conflicting forward-compat note | Keep Phase-3 scope now (rejected: specifies retention for columns with no schema; conflicts with future Phase 3/5 owners) |

## Acceptance criteria

- [ ] Matrix covers all five rows; each has owner, window, attestation.
- [ ] Audit-immutability vs deletion tension resolved in writing.
- [ ] TKT-125 Phase 0 interfaces referenced; forward-compat note for Phase 3/5 records no conflicting destruction rule.
- [ ] Interim default-deny recorded where applicable.

## Verification

Not yet run.

## Risks / open questions

- Legal/regulatory windows (TKT-132 compliance research) may override proposed windows — cross-check before finalizing.
- Temporal history retention is platform-operated; owner may sit outside the booking team.
