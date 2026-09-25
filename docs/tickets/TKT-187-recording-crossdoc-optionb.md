# Ticket: Recording cross-doc contradictions + Option B decision

- **Type:** docs
- **Tags:** architecture, security, docs
- **Status:** draft
- **Responsible agent:** architect (owner; security as acceptor)
- **Created:** 2026-09-26
- **Linked sessions:** `docs/sessions/2026-09-26.md`
- **ADR:** `docs/adr/ADR-026-recording-key-hierarchy.md` §8 (Option B revisit MANDATORY), §9 (per-recipient-wrap rejection scoped to v1)
- **Related:** TKT-179 (condition C6), TKT-182 (group direction; does not yet carry Option B), docs/architecture/session-recording.md (residual contradictions)

## Goal

The committed `session-recording.md` stops contradicting ADR-026, and Option B's inter-party-confidentiality decision is recorded on a ticket before any premium-POV or group construction ships.

## Background / context

ADR-026:156 requires the `session-recording.md` contradiction fixes "in the same round", but they were never executed — security verified the residuals still stand (bare `HKDF(CRK,"label")` at `:245,249,300,418,455`; `DHKE-Combine` at `:254`; raw-DH at `:129`; "Temporal may derive and hold L1 key material" at `:19,:36` against the ADR's Zero-PLAINTEXT headline; two stale SeaweedFS prefixes). Separately, ADR-026 §8 scopes v1 to Option A and makes the revisit MANDATORY, but no ticket carries the decision and TKT-182's scope covers only the group direction.

## Scope

- In scope:
  - Fix the named `session-recording.md` contradictions against the accepted ADR (bare HKDF, `DHKE-Combine`, raw-DH, the Temporal-holds-L1 claim, stale object prefixes).
  - Option B decision: per-recipient wrap vs scope permanently to host-only POV, with the inter-party-confidentiality reasoning recorded.
  - TKT-182 scope reconciliation: state whether the group direction ticket absorbs the Option B decision or a sibling carries it.
- Out of scope: group construction (TKT-182); any L1 crypto change (ADR-026 owns the constructions).

## Plan

1. Architect: reconcile `session-recording.md` with accepted ADR-026 (doc-only, cite line deltas).
2. Architect + security: record the Option B decision; align TKT-182 or cut the sibling.
3. Close: no premium-POV or group construction may ship before this decision is on the record.

## Decision log (reasoning required)

| Date       | Decision                                                 | Reasoning                                                                           | Alternatives rejected (and why)                                     |
| ---------- | -------------------------------------------------------- | ----------------------------------------------------------------------------------- | ------------------------------------------------------------------- |
| 2026-09-26 | Cut from ADR-026 C6 (cross-doc + Option B had no ticket) | Two required outcomes with no home; the ADR mandates both but cannot execute either | Leave in the ADR (rejected: mandate without a home is silent death) |

## Acceptance criteria

- [ ] Named `session-recording.md` contradictions reconciled (each cited line fixed or the ADR amended with reasoning).
- [ ] Option B decision recorded (per-recipient wrap vs permanent host-only) with inter-party-confidentiality reasoning.
- [ ] TKT-182 scope reconciled (absorbs or sibling named).
- [ ] No premium-POV/group construction started before this ticket closes (recorded in ADR-026 §8 already).

## Verification

Not yet run (draft; no edits).

## Risks / open questions

- Editing `session-recording.md` may require re-citing ADR-026 line pins (they point into that file) — re-verify every pin after the edit and re-hash the ADR if it moves.
