# Ticket: Recording KDF/AEAD finals

- **Type:** docs
- **Tags:** architecture, security
- **Status:** open (owner pro tem security — confirm at first row; acceptor architect)
- **Responsible agent:** security (owner pro tem — confirm at first row); acceptor: architect (owner reviewing itself is not permitted; mirrors TKT-179 owner-architect/acceptor-security)
- **Created:** 2026-09-26
- **Linked sessions:** `docs/sessions/2026-09-26.md`
- **ADR:** `docs/adr/ADR-026-recording-key-hierarchy.md` §11 (accepted 2026-09-26, content pin `009acef3`; values-open finals beyond §6 baselines, per crypto-layers §8; TKT-004 `done` cannot own finals)
- **Related:** TKT-179 (revision pass box 1 homes here; done)
- **Waited on by:** TKT-125 Phase 1 (wrap + labels for CRK wrap/KDF steps) and Phase 3 (booking-leg labels, pending the first-row reach decision); TKT-183 (needs the `KEK_identity`-reuse-vs-mint answer per ADR-026:116 — flag recorded here, TKT-183 scope edit is its owner's)

## Goal

Final KDF/AEAD primitive selection for recording keys is pinned with versions, so slices stop building on §6 baselines alone.

## Background / context

Homed from ADR-026 §11 by the TKT-179 pass: crypto-layers §8 leaves primitive values open per the ADR-017 properties-now/values-open pattern. TKT-004 is `done` and cannot own finals.

## Scope

- In scope: normative primitive + version pins beyond §6 baselines; KDF info-labels; AEAD/nonce discipline; identity-leg `KEK_identity` construction (KDF-or-wrap — `verify` which — per ADR-026:56,123,181; this ADR explicitly declines it as a §6 baseline, so the extension lives here, not there).
- Out of scope: implementation (slices consume the pins).

## Plan

1. First row: confirm owner (security outright, or keep pro-tem with a named successor) + acceptor (architect) sign-on; decide booking-leg reach (extend this ticket first-row vs separate booking pin — TKT-125:204 stages both options; the ticket cannot close without answering); lay the Verification plan (vectors, registry, negative case, consumption proof per ACs below).
2. security: pin primitives with reasoning; acceptor (architect) review.
3. Pins land via a new `Accepted delta — TKT-181` appendix on ADR-026 (`decision above unchanged`, ADR-001 pattern); ticket + crypto-layers are normative for values; §6 text itself is frozen at `009acef3` — in-place §6 edits are forbidden (they silently invalidate the acceptance pin).

## Decision log (reasoning required)

| Date       | Decision                                                                                              | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | Alternatives rejected (and why)                                                                                          |
| ---------- | ----------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------ |
| 2026-09-26 | Cut as TKT-179 box-1 home (proposed owner)                                                            | §11 values-open finals need a ticket or they die silently; TKT-004 is done and sealed                                                                                                                                                                                                                                                                                                                                                                                                                                          | Leave homeless (rejected: silent death)                                                                                  |
| 2026-09-26 | Promotion-prep review (security + architect): NEEDS-REWORK → fixed in-ticket, promoted `draft`→`open` | Reviewers concurred on 2 blockers (in-place §6 edit of accepted ADR-026 — appendix/delta discipline per ADR-001 precedent; identity-leg extension missing despite ADR-026:56,123,181 mandate) + owner/acceptor gaps (pro-tem pattern per TKT-183; acceptor architect mirroring TKT-179) + untestable ACs + booking-leg first-row guard + header/risks hygiene. All applied here; booking-leg _decision_ rides first row (gates Phase 3, not Phase 1). Status `open` (owner may start); `in-progress` only when pin work starts | Promoting the stub as-cut (rejected: satisfiable without the mandated extension — the silent-death mode homing prevents) |

## Acceptance criteria

- [ ] Recording pins recorded with reasoning + testable proof: per-pin vectors (HKDF RFC-5869-style vectors with exact labels, AEAD round-trip + tamper→generic-error), a label registry (function/salt/info-encoding/output-length per ADR-026:112-113), a cross-purpose confusion negative case, and consumption proof into TKT-125:245.
- [ ] Identity-leg `KEK_identity` construction pinned (KDF-or-wrap resolved with reasoning per ADR-026:181) with the same vector/registry discipline; `KEK_identity`-reuse-vs-mint answer recorded for TKT-183 (ADR-026:116).
- [ ] Booking-leg reach decided first-row (extend vs separate pin) with reasoning; if extended, booking labels join the registry under the same discipline.
- [ ] Pins landed as `Accepted delta — TKT-181` appendix on ADR-026 (in-place §6 edit forbidden); pin record + hash in this ticket's log.

## Verification

Plan-as-first-row (promotion-prep): vectors, registry, negative case, consumption proof per ACs above; no phase gate may be satisfied by a `verify` item. Not yet run (no pin work started).

## Risks / open questions

- Identity-leg scope gap is now owned in-scope (not a risk if worked; relapses only if closed without AC2).
- Frozen-ADR discipline: appendix/delta only — any in-place §6 edit invalidates the `009acef3` acceptance pin.
- TKT-183 ordering: rotation ceremony needs the reuse-vs-mint answer; sequence AC2 before TKT-183 build.
- Booking-leg reach is decided first-row (gates Phase 3 labels); TKT-125:204 stages both options honestly.
- TKT-125 Phase 1 starts on these pins — reviewers may append findings in place.
