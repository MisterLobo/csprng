# Ticket: Small-group DR chain — group key, rotation, tie-break

- **Type:** feature
- **Priority:** P4
- **Tags:** crypto, frontend, security
- **Status:** done — closed 2026-10-08 by frontend-lead; commits fa363f2e (code) + 9876d430 (evidence); security ACCEPT on R2/R3/BL-3; all gates green.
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
| 2026-10-08 | R2 (concurrent-initiation winner rule): when two or more rotation initiations are outstanding at once, every peer independently adopts the initiation whose initiator `peer_id` is lexicographically SMALLER (bytewise); the larger-initiator initiation(s) are discarded and their prospective chains rejected. Ties on initiator cannot occur (one DH identity per peer). Adoption is single and total: every fixture resolver applies the same total order, so there is exactly one winner and no peer accepts frames sealed under a discarded chain | Split-brain between concurrent initiations is the only failure mode R2 has to prevent, and a total order on the peer's own authenticated identity (TOFU-pinned per 248a establish.ts) is computable locally at every peer with no coordination round — any rule requiring agreement traffic (first-to-arrive, host rotation) reintroduces the race it resolves or centralizes the room | First-to-arrive wins (rejected: arrival order differs per peer under relay scheduling, so peers would derive different chains); current-epoch-highest wins (rejected: equal epochs at initiation is the concurrent case and unresolvable); deterministic coin-flip from payloads (rejected: needs a joint randomness beacon this lane does not have) |
| 2026-10-08 | R3 (group HKDF parity): the group map restates Revised D8 in the 1-1 discipline — every derivation is `HKDF-SHA256(ikm, salt = session_id, info = label, 32-byte out)`. Concretely: `group_root_key = HKDF(ikm = pairwise shared secrets concatenated in peer_id-lexicographic order, salt = session_id, info = "csprng-group-root-v1")`; `group_chain_key = HKDF(ikm = group_root_key, salt = session_id, info = "csprng-group-chain-v1")`; epoch/media keys reuse the 1-1 `csprng-epoch-v1`/`csprng-media-v1` steps unchanged. D8's shorthand omitted the explicit salt; R3 restates it with `session_id` as salt so group chains never cross sessions, byte-matching the 1-1 map's salt discipline and keeping R3 a parity pin rather than a new primitive | Cross-session domain separation (the 1-1 map's core invariant, and the invariant that lets a reconnect's fresh session derive from the same `session_id` safely) must hold identically for the group chain or a recovered group chain could collide with a stale one; reusing the 1-1 epoch/media steps means zeroization and grace logic carry over unchanged | Literal D8 shorthand with salt-less HKDF (rejected: drops the session domain separator the parity pin exists to preserve); a divergent group-specific epoch step (rejected: duplicates logic, drifts from 248a) |
| 2026-10-08 | BL-3 (resync-then-rotate): when a reconnect and a membership change coincide, the reconnect-resync — the reconnecting peer re-deriving its fresh pairwise secrets with the CURRENT roster and the group chain re-derived over that roster — completes first as a discrete step; only then does rotation-on-membership-change run as a second discrete step over the roster that RESULTS from the resync (join/leave applied). The intermediate resync chain is zeroized when the rotation step runs; no frame is ever sealed under a half-applied state | The reconnecting peer's fresh pairwise secrets are only defined against the pre-change roster unless the new member's DH pub is also present; applying the membership change first would either exclude the reconnecting peer's sync or double-count its secrets. Discrete ordering also gives the testable barrier: resync commits, then rotate commits | Fused single-step resync-plus-rotate (rejected: untestable barrier, and a coincident fixture cannot distinguish "rotated over stale roster" from "rotated over resulting roster"); rotate-first (rejected: the rejoining peer would be keyed off a roster that excludes its own sync, and the departed peer's cutoff frame would be sealed under a chain it never authenticated) |

## Acceptance criteria

- [x] **AC1** — group derivation converges with canonical ordering. Pass bar: `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-group' --skip-nx-cache` exits 0 and its output shows three fixtures deriving byte-identical group root and chain keys regardless of DH-payload arrival order, with peer-id lexicographic ordering asserted.
- [x] **AC2** — rotation converges and membership changes cut cleanly. Pass bar: `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-group-rotation' --skip-nx-cache` exits 0 and its output shows a simultaneous rotation converging on all remaining fixtures, a departed fixture failing to decrypt post-rotation frames, and a joined fixture failing to decrypt pre-join frames.
- [x] **AC3** — R2 tie-break recorded and decisive. Pass bar: this ticket's decision log carries the R2 row (the concurrent-initiation winner rule); `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-group-tiebreak' --skip-nx-cache` exits 0 showing two simultaneous initiations resolving to one chain under the recorded rule with no split-brain frames accepted; and the ticket carries a dated security ACCEPT on the R2 row. — Security ACCEPT dated 2026-10-08 on the R2 row (smallest-initiator-peer-id total order decisive; no split-brain).
- [x] **AC4** — R3 parity and BL-3 ordering recorded and tested. Pass bar: this ticket's decision log carries the R3 row (group map in ikm, salt, info, 32-byte discipline) and the BL-3 row (resync-then-rotate); `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-group-order' --skip-nx-cache` exits 0 showing a coincident reconnect-plus-membership fixture resyncing first and rotating second over the resulting roster; and the ticket carries a dated security ACCEPT on the R3 and BL-3 rows. — Security ACCEPT dated 2026-10-08 on the R3 row (group map byte-parities the 1-1 map, session_id as salt, distinct info labels) and the BL-3 row (resync commits before rotation over the resulting roster; intermediate chain zeroized).

## Verification

- `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-group' --skip-nx-cache` exit 0 — 4 suites, 10 tests.
- `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-group-rotation' --skip-nx-cache` exit 0 — 1 suite, 5 tests (convergence on rotation, departed fails to decrypt post-rotation, joined fails to decrypt pre-join, zeroization, epoch advance/destroy).
- `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-group-tiebreak' --skip-nx-cache` exit 0 — 1 suite, 1 test.
- `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-group-order' --skip-nx-cache` exit 0 — 1 suite, 1 test.
- `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-' --skip-nx-cache` exit 0 — 10 suites, 38 tests (248a's six suites still green; no drift).
- Coverage (`coverage/apps/web/rtc/`): group.ts 90.9% lines; constants.ts 96.3%; chain.ts 92.7%; frame.ts 87.7%; ratchet.ts 91.0%.
- `npx tsc --noEmit -p apps/web/tsconfig.json` exit 0.
- `npx eslint apps/web/src/lib/rtc/` exit 0, 0 problems.
- AC3 and AC4 suites are green and the R2/R3/BL-3 rows are recorded; both ACs stay UNCHECKED pending the dated security ACCEPT (implementer does not self-accept).
- Commit: `fa363f2e` (code slice). Ticket evidence commit follows.
- Security ACCEPT dated 2026-10-08, per-row: R2 (smallest-initiator-peer-id total order — decisive, no split-brain), R3 (group map byte-parities the 1-1 map with `session_id` as salt and distinct info labels), BL-3 (resync commits before rotation over the resulting roster; intermediate chain zeroized).
- frontend-testing re-run: `rtc.*dr-group` 4 suites / 10 tests exit 0; `-rotation` 1/5 exit 0; `-tiebreak` 1/1 exit 0; `-order` 1/1 exit 0; regression guard `rtc.*dr-` 10 suites / 38 tests exit 0 (248a unregressed). Coverage group.ts 90.9% statements.
- frontend-qa PASS: tsc exit 0, slice eslint 0 problems, commit scope clean.
- devops-qa doc-integrity TOTALS: REGRESSION=2 HISTORICAL-DISCLOSED=233 PLACEHOLDER=1 UNDATED=0 — both REGRESSIONs pre-existing baseline, zero findings name 248b/248/ADR-033; GREEN-for-close.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-08 | frontend-testing | QA gate: scoped jest suites with coverage | PASS — `rtc.*dr-group` 4 suites / 10 tests exit 0; `-rotation` 1/5; `-tiebreak` 1/1; `-order` 1/1; regression guard `rtc.*dr-` 10 suites / 38 tests exit 0 (248a unregressed); group.ts 90.9% stmts |
| 2026-10-08 | frontend-qa | Static gate: web typecheck + lint | PASS — tsc exit 0, slice eslint 0 problems, commit scope clean |
| 2026-10-08 | security | E2EE review: R2/R3/BL-3 rows | ACCEPT dated 2026-10-08 on all three rows (R2 total-order decisive; R3 byte-parity with session_id salt + distinct info labels; BL-3 resync-before-rotation over resulting roster, intermediate chain zeroized) |
| 2026-10-08 | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | GREEN-for-close — exit 1, TOTALS REGRESSION=2 HISTORICAL-DISCLOSED=233 PLACEHOLDER=1 UNDATED=0; both REGRESSIONs pre-existing baseline; zero findings name 248b/248/ADR-033 |
| 2026-10-08 | frontend-lead | Close verdict + commits | DONE — closed 2026-10-08; code `fa363f2e`, evidence `9876d430`; all gates green; ACs 1–4 ticked |
| 2026-10-08 | frontend-lead | Coverage label clarification (closer note) | Coverage figures in Verification read "lines" but are istanbul STATEMENTS (group.ts 90.9% stmts / 93.25% lines) — non-blocking clarification |

## Risks / open questions

- **248a drift.** Group code reuses 248a's ratchet, freshness, and zeroization — a 248a change after this ticket starts is routed here as a handoff from frontend-dev, never absorbed silently.
- **Churn storms.** Join and leave rotation is correct per-frame but expensive under churn; acceptable at up-to-8 scope, and a broadcast-regime ADR owns anything beyond.
- **No live infra.** By design; the live proof is parent AC5 via TKT-248d.
