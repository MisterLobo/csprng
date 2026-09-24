# Ticket: ADR-022 amendment — socket.io signaling adoption

- **Type:** docs
- **Tags:** architecture, backend
- **Status:** draft
- **Responsible agent:** architect
- **Created:** 2026-09-24
- **Related:** ADR-022 (draft, under amendment — decisional authority stays with the ADR reviewers, not this ticket), TKT-070 (auth foundation), TKT-057 (signal runtime), TKT-058 (proto pipeline)
- **Linked sessions:** `docs/sessions/2026-09-24.md`

## Goal

ADR-022 is amended to adopt socket.io signaling (Rust server ecosystem + `socket.io-client`) on connectivity-robustness grounds, with the five adoption conditions below written into the ADR as normative text — so the protocol change lands with its coupling costs designed, not discovered.

## Background / context

Supervisor decision 2026-09-24 (recorded in session log): adopt socket.io for edge-network reach (polling fallback + reconnect for users behind WS-hostile networks, where a failed join is a failed appointment) — conditionally. Raw WS loses on robustness; socket.io costs sticky-session coupling with the `pipeTransport` media-scaling story plus extra surface. This ticket writes the amendment; ADR-022 acceptance (currently revise-and-resubmit per three reviews) is a separate gate owned by the ADR reviewers.

## Scope

- In scope (each becomes normative ADR text):
  1. **Sticky-session design:** ingress affinity mechanism, in-flight signaling behavior on reschedule, HPA interaction, and how affinity constrains `pipeTransport` multi-pod scaling. If this section cannot be written crisply, the amendment is not ready (stated in-ADR).
  2. **Rooms ≠ isolation:** socket.io rooms recorded as a convenience primitive; the server-authoritative room→router map retained as the isolation boundary (answers the D3 restatement in the same edit).
  3. **Auth unchanged:** ticket-in-first-payload (socket.io-`auth`-equivalent) at connect; no reusable credential in any URL — the JWT-in-query blocker is fixed in this rewrite, not carried over.
  4. **License-first:** pinned versions + primary-source licenses + registry rows for the Rust server crate and `socket.io-client` before any code (same gate TKT-166 ran; expectation MIT-family is not clearance).
  5. **Ecosystem verification:** server-implementation maturity/currency, multi-node room-state story (adapter existence, failure semantics), client↔server protocol version alignment — written down, not assumed.
  6. **D2 rewrite + table updates:** framing/polling/ack-based offer-answer; rejected-alternatives gains an honest raw-WS row (simplicity, no stickiness — what is traded away, stated plainly); deployment impact gains ingress affinity + adapter state; version table pins exact versions with protocol compatibility asserted; D4 E2EE explicitly untouched (signaling transport moves no frame plaintext).
- Out of scope / non-goals:
  - ADR-022 acceptance itself (separate gate; the revise-and-resubmit findings beyond the intersecting items above stay with the reviewers).
  - TURN lifecycle, interim-build gate hardening, `group.proto` import repair (review findings — separate edits unless the author folds them in passing).
  - Any implementation code (no signaling code lands until ADR-022 is accepted).

## Plan

1. Verify ecosystem + licenses; record evidence with source URLs.
2. Draft the amendment addressing conditions 1–6; route to architect/security/research reviewers against the prior findings.
3. Land ADR-022 diff only (no code, no proto, no index-status change — acceptance stays a reviewer act).

## Decision log (reasoning required)

| Date       | Decision                                                      | Reasoning                                                                                                                                                                                     | Alternatives rejected (and why)                                                               |
| ---------- | ------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- |
| 2026-09-24 | Adopt socket.io, conditionally, on robustness grounds         | Edge-network reach (polling fallback + reconnect) outweighs transport simplicity for appointment-based sessions; auth is transport-independent so it does not enter the ledger on either side | Raw WS (rejected: single transport, self-built fallback; kept as honest rejected alternative) |
| 2026-09-24 | Cut as docs amendment ticket, not an implementation ticket    | The protocol decision must exist as accepted architecture before any signaling code; implementation without acceptance repeats the unapproved-build pattern the ADR workflow exists to stop   | Implement-then-ratify (rejected: acceptance must precede code per ADR workflow)               |
| 2026-09-24 | Sticky-session design is the amendment's load-bearing section | Affinity couples signaling topology to media scaling — the one cost that can invalidate the decision; an amendment that cannot write this section crisply is not ready, stated normatively    | Deferring affinity to implementation (rejected: discovers coupling in production incidents)   |

## Acceptance criteria

- [ ] Sticky-session design written (mechanism, reschedule, HPA, media-scaling interaction) or amendment explicitly not-ready.
- [ ] Rooms-vs-map boundary, ticket auth (no URL tokens), license rows + versions, ecosystem verification all present as normative text.
- [ ] D2 rewritten; raw-WS rejected row honest; deployment impact + version pins updated; E2EE-untouched stated.
- [ ] ADR-022 diff only; reviewers sign against prior findings; no code/proto/index changes in this slice.

## Verification

Not yet run.

## Risks / open questions

- First multi-pod incident will likely be a signaling/media interaction bug — on-call must hold both planes (staffing assumption, not an ADR line).
- If ecosystem verification fails (unmaintained server crate, no sound multi-node story), the decision reverts to raw WS — this ticket then closes with that record instead of an amendment.
