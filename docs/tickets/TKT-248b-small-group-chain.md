# Ticket: Small-group DR chain — group key, rotation, tie-break

- **Type:** feature
- **Priority:** P4
- **Tags:** crypto, frontend, security
- **Status:** open — scope agreed at promotion review 2026-10-08; starts only after TKT-248a is `done`; work may land.
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** author/cutter: Supervisor (cut 2026-10-08); implementer: frontend-dev (pending); E2EE review: security (pending); testing: frontend-testing (pending); QA: frontend-qa (pending); doc-integrity: devops-qa (pending); closer: frontend-lead (pending)
- **Created:** 2026-10-08
- **Linked sessions:** `docs/sessions/2026-10-08.md`
- **Parent:** [TKT-248](TKT-248-dr-media-keys-implementation.md)
- **Depends:** [TKT-248a](TKT-248a-client-one-to-one-chain.md) (requires 248a `done` as start-gate — the group chain extends its pairwise derivation and rotation machinery); `docs/adr/ADR-033-one-to-one-media-keys.md` (`accepted` — Revised D8 operative, plus Revised D7 resync behavior via 248a machinery for the BL-3 fixture)

## Goal

The small-group model (up to 8 peers) derives one shared group chain from all pairwise DH secrets ordered by peer id, rotates it simultaneously every M epochs and on every membership change with departed-cutoff and joined-blindness, resolves concurrent initiations by a pinned tie-break, and carries the R3 group-HKDF parity pin plus the BL-3 reconnect-before-rotation ordering — all hermetically proven, with the accepted per-pair-isolation tradeoff stated, not hidden.

## Background / context

Revised D8 keeps the pairwise-DH-then-combine construction with a shared `group_chain_key` (O(1) encryption, O(N-squared) agreement — correct at N up to 8, out of scope beyond). This ticket depends on TKT-248a because group rotation reuses its ratchet steps, freshness checks, and zeroization lists; it changes only what is group-specific. The accepted tradeoff is explicit: small-group buys efficiency with a shared chain and no per-peer isolation (ADR security table, 1-1-only row).

## Scope

- In scope:
  - Group derivation: pairwise DH per peer, shared secrets ordered lexicographically by peer id, `group_root_key` then `group_chain_key` per the R3 parity pin.
  - Simultaneous rotation every M epochs and rotation on join and on leave (departed peer decrypts no future frames; joined peer decrypts no past frames).
  - R2 tie-break rule for concurrent rotation initiations, recorded then tested.
  - BL-3 ordering: reconnect-resync completes first, rotation-on-membership-change runs second over the resulting roster.
  - R3 parity pin: group map restated in the same ikm, salt, info, 32-byte discipline as the 1-1 map.
- Out of scope / non-goals:
  - 1-1 chain internals (TKT-248a owns them; drift is a handoff).
  - Signal-side relay (TKT-248c carries the rotation payloads; the wire contract is defined here).
  - Beyond-8 scaling, broadcast regimes, MLS (different ADRs, different tickets).
  - OOB confirmation (future hardening, named in Risks).

## Plan

1. Implement group derivation over pairwise DH with peer-id ordering; three-fixture suite proves one shared group key.
2. Implement simultaneous rotation and join and leave rotation with cutoff and blindness asserts.
3. Record the R2 tie-break and R3 parity rows first, then test them (rule before code, suite decisive).
4. Implement the BL-3 ordering against a coincident reconnect-plus-membership fixture.
5. QA gate (owners: frontend-testing + frontend-qa): run the ticket's scoped jest suites with coverage plus the web static gate (typecheck and lint per `apps/web` config); record results in `## Audit`.
6. Lead close-out (owner: frontend-lead): verify 100 percent ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict plus commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-08 | Cut as its own child behind TKT-248a (frontend, four ACs, hermetic) instead of folding into 248a | Group rotation, join and leave semantics, and the tie-break are independently testable with three-plus fixtures and need 248a green first (ratchet steps, freshness, zeroization reused, not rebuilt) — one ticket one lane one close bar (Refs: TKT-248) | Folding into 248a (rejected: two close bars — pairwise convergence plus group coordination — in one ticket) |
| 2026-10-08 | Priority P4 | Same band as the family: accepted-but-unenforced crypto, no live exposure (see parent row) | Higher bands (rejected: nothing broken, nothing exposed) |
| 2026-10-08 | R2 tie-break and R3 parity are recorded rows first, tests second | Both were LOW follow-ups precisely because the behavior was unspecified — specifying them in prose first makes the suites decisive instead of exploratory | Implementing then documenting (rejected: a test written against unspecified behavior proves only that code runs) |
| 2026-10-08 | Hermetic suites only; up-to-8 scope enforced by fixture, not by a gate | Every group behavior is provable with three to eight fixtures. Beyond-8 is a different regime with a different ADR, so no AC spends scope defending a boundary the ADR already sets; fixtures simply never exceed it | Live multi-peer venue ACs (rejected: flaky, unproducible bars for deterministic key math) |
| 2026-10-08 | R2 tie-break and R3 parity rows require dated security ACCEPT (added to AC3 and AC4 bars) | Fast-lane non-author-acceptor rule applied symmetrically with 248a AC6 vectors: consensus values with split-brain consequences must not close on author-verified only (Refs: promotion review 2026-10-08) | No acceptor (rejected: author-only close on normative consensus values); product acceptor (rejected: crypto-correctness bar — security is the owning reviewer) |

## Acceptance criteria

- [ ] **AC1** — group derivation converges with canonical ordering. Pass bar: `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-group' --skip-nx-cache` exits 0 and its output shows three fixtures deriving byte-identical group root and chain keys regardless of DH-payload arrival order, with peer-id lexicographic ordering asserted.
- [ ] **AC2** — rotation converges and membership changes cut cleanly. Pass bar: `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-group-rotation' --skip-nx-cache` exits 0 and its output shows a simultaneous rotation converging on all remaining fixtures, a departed fixture failing to decrypt post-rotation frames, and a joined fixture failing to decrypt pre-join frames.
- [ ] **AC3** — R2 tie-break recorded and decisive. Pass bar: this ticket's decision log carries the R2 row (the concurrent-initiation winner rule); `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-group-tiebreak' --skip-nx-cache` exits 0 showing two simultaneous initiations resolving to one chain under the recorded rule with no split-brain frames accepted; and the ticket carries a dated security ACCEPT on the R2 row.
- [ ] **AC4** — R3 parity and BL-3 ordering recorded and tested. Pass bar: this ticket's decision log carries the R3 row (group map in ikm, salt, info, 32-byte discipline) and the BL-3 row (resync-then-rotate); `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-group-order' --skip-nx-cache` exits 0 showing a coincident reconnect-plus-membership fixture resyncing first and rotating second over the resulting roster; and the ticket carries a dated security ACCEPT on the R3 and BL-3 rows.

## Verification

_(filled at close — commands and outputs pasted here and in `## Audit`)_

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| pending | frontend-testing | QA gate: scoped jest suites with coverage | pending |
| pending | frontend-qa | Static gate: web typecheck + lint | pending |
| pending | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | pending |
| pending | frontend-lead | Close verdict + commits | pending — verify AC1–AC4 ticked, QA + doc integrity cited, Status to done |

## Risks / open questions

- **248a drift.** Group code reuses 248a's ratchet, freshness, and zeroization — a 248a change after this ticket starts is routed here as a handoff from frontend-dev, never absorbed silently.
- **Churn storms.** Join and leave rotation is correct per-frame but expensive under churn; acceptable at up-to-8 scope, and a broadcast-regime ADR owns anything beyond.
- **No live infra.** By design; the live proof is parent AC5 via TKT-248d.
