# Ticket: Signal DH transport — ticket-channel exchange plus resync

- **Type:** feature
- **Priority:** P4
- **Tags:** crypto, backend, security
- **Status:** open — scope agreed at promotion review 2026-10-08 (HOLD defects fixed); runs wave 1 beside TKT-248a; work may land.
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: Supervisor (cut 2026-10-08); implementer: backend-dev (pending, Rust); testing: backend-testing (pending); QA: backend-qa (pending); doc-integrity: devops-qa (pending); closer: backend-lead (pending)
- **Created:** 2026-10-08
- **Linked sessions:** `docs/sessions/2026-10-08.md`
- **Parent:** [TKT-248](TKT-248-dr-media-keys-implementation.md)
- **Depends:** `docs/adr/ADR-033-one-to-one-media-keys.md` (`accepted` — channel pin, resync, ticket validation; consumes ADR pins directly, so no TKT-248a start-gate — see decision log)

## Goal

The signal runtime carries every DR handshake payload (DH pubs, `sign_pub`, nonces, timestamps, signatures, resync signals) over the authenticated room-ticket channel and never over SCTP data channels, emits epoch-0 resync on reconnect, validates tickets per the ticket claim set with forged tickets rejected, and terminates cleanly on retry exhaustion — so the client chain (TKT-248a) has a transport that cannot silently downgrade it.

## Background / context

The Amendment 1 channel pin exists because the security argument assumes DH material travels a ticket-validated path: signatures bind to pinned session keys, freshness rides nonces and timestamps, and none of it is exposed to the verbatim-relay data channel. This ticket is the server side of that assumption (Rust signal crate). It runs wave 1 with TKT-248a because payload format and transport are designed together from the same ADR pins — neither waits on the other, and their suites meet at TKT-248d.

**Rust QA constraint (cited from TKT-207 decision-log row 5, carried):** this lane's gates are `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings`, and `cargo fmt -p signal -- --check` — not the Go gate in `AGENTS.md`, which cannot run against a Rust crate. Coverage is recorded `verify`-not-run unless a coverage tool is installed (installing one is a license-first adoption decision, never a side effect here). The doc-integrity gate (`node scripts/gate-doc-integrity.mjs`, devops-qa) stays the final gate.

## Scope

- In scope:
  - Relay and validation of DH handshake payloads over the ticket channel (seam: the signal app route layer); hard refusal to carry DH material on any SCTP data-channel path, with a negative test proving it.
  - Epoch-0 resync signal emission on reconnect (carrying the new DH pub so peers derive the same fresh chain).
  - Ticket validation per the claim set (tenant, room, peer, audience, expiry, unique jti) with forged, expired, and replayed tickets rejected.
  - Retry-exhaustion termination behavior on the server-visible side (no half-open sessions after the client terminates).
- Out of scope / non-goals:
   - Client key derivation and ratchet internals (TKT-248a/b own them; the payload both tickets carry conforms to ADR-033 pins — neither ticket authors the contract, see decision log).
  - SFU media path changes (none — relay is untouched by handshake transport).
  - TURN and coturn (TKT-207f owns the deployment; handshake transport is independent of it).
  - Coverage tooling adoption (license-first, separate decision).

## Plan

1. Implement ticket-channel carriage for DH payloads with the SCTP refusal and the negative fixtures.
2. Implement epoch-0 resync emission on reconnect carrying the fresh DH pub.
3. Implement ticket validation (claim set plus negatives) and retry-exhaustion termination behavior.
4. QA gate (owners: backend-testing + backend-qa): `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings`, `cargo fmt -p signal -- --check`; record results in `## Audit`.
5. Lead close-out (owner: backend-lead): verify 100 percent ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict plus commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-08 | Cut as the signal-transport lane of TKT-248 (backend Rust, five ACs, hermetic) running wave 1 with TKT-248a and no 248a start-gate | Payload format (248a) and transport (here) are both fully specified in accepted ADR-033, so neither lane waits on the other — sequencing them would serialize two independent builds for no reason. Their suites meet at TKT-248d, which is the single integration point (Refs: TKT-248) | Gating 248c on 248a done (rejected: pure serialization delay with no technical dependency); folding transport into 248a (rejected: Rust crate with a different QA gate inside a frontend ticket) |
| 2026-10-08 | Priority P4 | Same band as the family: accepted-but-unenforced crypto, no live exposure (see parent row) | Higher bands (rejected: nothing broken, nothing exposed) |
| 2026-10-08 | SCTP refusal is a negative-test AC, not a prose assertion | The channel pin is load-bearing for the whole security argument (freshness and pinning assume the ticket path) — only a failing fixture proves the negative. A prose "we do not send DH over SCTP" would be exactly the eyeball-test class the AC standard forbids | Asserting the negative in prose (rejected: unverifiable and unreviewable) |
| 2026-10-08 | Rust QA constraint carried from TKT-207 row 5 (cargo gates, coverage verify-not-run, doc-integrity final) | The Go QA gate cannot run against a Rust crate and asserting a coverage number with no tool is a fabricated bar. Stating the real gates keeps every box runnable on day one | Forcing go test and coverage numbers here (rejected: unproducible bars stall the close on tooling that was never adopted) |
| 2026-10-08 | Hermetic suites only (doubles for channel and ticket store); no live infra | Handshake transport is provable without a cluster. The live proof belongs to the parent AC5 via TKT-248d | Live-cluster ACs here (rejected: venue weather as a close gate for deterministic relay logic) |
| 2026-10-08 | Contract authorship call (promotion review D2): ADR-033 pins own the payload contract; wave-1 parallel stands | Same reasoning as the 248a-side row: one shared accepted source, no technical dependency between format and transport, hermetic doubles on both sides; re-sequencing would serialize two independent builds (Refs: promotion review 2026-10-08) | 248a-defines-contract (rejected: same reason — serialization without dependency) |
| 2026-10-08 | Retry-exhaustion termination gets AC5 (was scoped behavior with no box) | Goal, Scope, and Plan all promised server-visible termination — a promised behavior with no pass bar is unclosable-or-unproven at close. New AC5 pins the rtc_dh_retry bar; audit and cut-row counts updated four to five (Refs: promotion review 2026-10-08) | Moving termination out of scope (rejected: the no-half-open-session property is the server half of the backoff contract, with no other owner) |

## Acceptance criteria

- [ ] **AC1** — DH payloads travel the ticket channel only. Pass bar: `cargo test -p signal --test rtc_dh_transport -- --nocapture` exits 0 and its output shows a full handshake payload relayed over the ticket channel plus a fixture attempting SCTP carriage refused with no bytes forwarded.
- [ ] **AC2** — reconnect emits epoch-0 resync. Pass bar: `cargo test -p signal --test rtc_dh_resync -- --nocapture` exits 0 and its output shows a reconnect emitting a resync signal carrying a fresh DH pub with epoch 0, consumable by the 248a payload contract.
- [ ] **AC3** — tickets validate closed. Pass bar: `cargo test -p signal --test rtc_dh_ticket -- --nocapture` exits 0 and its output shows a valid ticket accepted plus forged, expired, and replayed-jti tickets each rejected with no room join.
- [ ] **AC4** — static gates clean. Pass bar: `cargo clippy -p signal --all-targets -- -D warnings` exits 0 and `cargo fmt -p signal -- --check` exits 0, both pasted.
- [ ] **AC5** — retry exhaustion terminates with no half-open session. Pass bar: `cargo test -p signal --test rtc_dh_retry -- --nocapture` exits 0 and its output shows the pinned retry budget exhausted then the session torn down with zero half-open state (asserted, not inferred).

## Verification

_(filled at close — commands and outputs pasted here and in `## Audit`)_

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| pending | backend-testing | QA gate: `cargo test -p signal` | pending |
| pending | backend-qa | Static gate: clippy + fmt clean | pending |
| pending | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | pending |
| pending | backend-lead | Close verdict + commits | pending — verify AC1–AC5 ticked, QA + doc integrity cited, Status to done |

## Risks / open questions

- **Payload contract drift.** If the ADR pins move, the closing lane appends the change line to the parent Handoff log per SUBTICKET EXECUTION rule 4, and this lane reconciles before its own close.
- **Shared seam with unbuilt TKT-207c.** This ticket builds ticket-channel carriage on doubles of the signal app route layer while TKT-207c (draft) will shape that same seam for real. Hermetic doubles insulate this close; any drift reconciles at TKT-248d before the composed proof.
- **No live infra.** By design; the live proof is parent AC5 via TKT-248d.
