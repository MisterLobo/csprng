# Ticket: Recording KDF/AEAD finals

- **Type:** docs
- **Tags:** architecture, security
- **Status:** draft
- **Responsible agent:** security
- **Created:** 2026-09-26
- **Linked sessions:** `docs/sessions/2026-09-26.md`
- **ADR:** `docs/adr/ADR-026-recording-key-hierarchy.md` §11 (values-open finals beyond §6 baselines, per crypto-layers §7; TKT-004 `done` cannot own finals)
- **Related:** TKT-179 (revision pass box 1 homes here)

## Goal

Final KDF/AEAD primitive selection for recording keys is pinned with versions, so slices stop building on §6 baselines alone.

## Background / context

Homed from ADR-026 §11 by the TKT-179 pass: crypto-layers §7 leaves primitive values open per the ADR-017 properties-now/values-open pattern. TKT-004 is `done` and cannot own finals.

## Scope

- In scope: normative primitive + version pins beyond §6 baselines; KDF info-labels; AEAD/nonce discipline.
- Out of scope: implementation (slices consume the pins).

## Plan

1. security: pin primitives with reasoning; acceptor review.
2. Record pins back into ADR-026 §6/baselines reference.

## Decision log (reasoning required)

| Date       | Decision                                   | Reasoning                                                                             | Alternatives rejected (and why)         |
| ---------- | ------------------------------------------ | ------------------------------------------------------------------------------------- | --------------------------------------- |
| 2026-09-26 | Cut as TKT-179 box-1 home (proposed owner) | §11 values-open finals need a ticket or they die silently; TKT-004 is done and sealed | Leave homeless (rejected: silent death) |

## Acceptance criteria

- [ ] KDF/AEAD/version pins recorded with reasoning.
- [ ] ADR-026 §6 reference updated to the pins.

## Verification

Not yet run (draft; no edits).

## Risks / open questions

- None yet; reviewers may append findings in place.
