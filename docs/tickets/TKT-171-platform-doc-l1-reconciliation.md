# Ticket: Reconcile L1 key-custody and signaling claims across platform docs

- **Type:** patch
- **Tags:** architecture, security, docs
- **Status:** draft
- **Responsible agent:** architect
- **Created:** 2026-09-25
- **Related:** ADR-022 (accepted 2026-09-25; source of the corrected model), ADR-001 (L1 hierarchy — owner of the custody model), TKT-170 (surfaced the drift at acceptance)
- **Linked sessions:** `docs/sessions/2026-09-25.md`

## Goal

Platform-wide architecture docs state the same guarantees ADR-022 now states precisely — L1 custody scoped to the SFU boundary with Temporal's key-management role explicit, and socket.io (not raw WebSocket) as the signaling transport — so no doc contradicts an accepted ADR.

## Background / context

Surfaced by the architect's final acceptance review of ADR-022 (`docs/sessions/2026-09-25.md`): the ADR is sound and accepted, but surrounding docs still carry the pre-amendment or unscoped model. ADR-001 already scopes its L1 sentence to "pure ephemeral media/session keys" (`:120-123`), so the tension is narrower than "endpoint-only vs Temporal" — it is that `crypto-layers.md`, `security.md`, and `operations.md` state the _unscoped_ version, and the signaling/tech-stack docs predate the socket.io amendment.

## Scope

- In scope:
  - `crypto-layers.md:25,42`, `security.md:40,59`, `operations.md:56` — align L1 custody wording with ADR-022 D4: zero L1 content-frame keys on the SFU/Gateway; transport keying (DTLS-SRTP/ICE) and the TURN L3 platform key necessarily held; Temporal derives `session_seed`/`K_room`/`K_peer` in key-management activities. Cross-reference ADR-001's existing scoping rather than restating it.
  - `tech-stacks.md:48,93,119` — pre-amendment WS/NATS signaling → socket.io; and the "ISC C++ / MIT Rust" mediasoup claim → ISC (matches the corrected registry row).
  - `architecture.md:37`, `overview.md:156`, `roadmap-mvp-v1.md:185,216` — stale WS labels → socket.io.
  - `webrtc-sfu.md:620` — remove the SRTP-only fallback, which contradicts ADR-022 `:213,295`.
- Out of scope / non-goals:
  - Any change to ADR-001's key hierarchy or the non-unwrap rule (that rule is unchanged; only the surrounding prose is aligned).
  - Any code, proto, or RTC implementation.
  - Re-litigating ADR-022's accepted text.

## Plan

1. Reconcile the L1-custody wording across the four platform docs against ADR-022 D4 + ADR-001's scoping.
2. Update signaling labels in the stack/overview/roadmap docs; fix the mediasoup license claim and the SRTP-only fallback.
3. Re-run the acceptance reviewers' mirror-consistency check (security + architect) as the verification gate.

## Decision log (reasoning required)

| Date       | Decision                                                         | Reasoning                                                                                                                                                                                                                                                                                                                                                                                       | Alternatives rejected (and why)                                                                                                                                                      |
| ---------- | ---------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 2026-09-25 | Cut as a follow-on ticket rather than holding ADR-022 acceptance | The architect's final review returned CONDITIONAL on cross-document drift in docs outside this ADR's scope. ADR-022 is sound on its own terms (security ACCEPT, research ACCEPT, architect abstaining on its own authored text), and the drift is in docs that were never in the RTC slice. Making the RTC ADR wait on platform-wide doc reconciliation would deadlock it behind unrelated work | Accepting without recording the drift (rejected: leaves known-contradictory docs untracked) / holding ADR-022 open indefinitely (rejected: a sound ADR blocked by out-of-scope docs) |

## Acceptance criteria

- [ ] L1 custody wording in `crypto-layers.md`, `security.md`, `operations.md` matches ADR-022 D4 and references ADR-001's scoping; no whole-server key-blindness claim remains.
- [ ] Signaling labels in `tech-stacks.md`, `architecture.md`, `overview.md`, `roadmap-mvp-v1.md` say socket.io; mediasoup license reads ISC; `webrtc-sfu.md:620` SRTP-only fallback removed.
- [ ] Independent consistency check by security + architect passes; docs-only diff, no code/proto/ADR-001 changes.

## Verification

Not yet run.

## Risks / open questions

- `roadmap-mvp-v1.md` may be owned by a planning slice — coordinate rather than overwrite if another slice holds it.
- If any of these docs is intentionally scoped differently (e.g. a product-facing summary), align by reference instead of duplicating the technical wording.
