# Ticket: Signal DH transport — ticket-channel exchange plus resync

- **Type:** feature
- **Priority:** P4
- **Tags:** crypto, backend, security
- **Status:** done — closed 2026-10-08 by backend-lead; commits 0a8fb90 (code) + 39fd143/75fb95af (evidence); c59bc80a (TKT-207a) unblocked AC4. Slice green; full-crate red attributed to foreign auth lane WIP.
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
| 2026-10-08 | Pre-code worktree inspection: `app.rs after_routes` seam and `lib.rs` clean of 207c hunks; other lanes dirty in `env.example`, `dev.sh`, `auth/service.rs`, `token.rs` | The ticket requires building on doubles without disturbing 207c hunks. Inspection (git status and git diff on the exact paths) showed no 207c hunks in the seam files, so hermetic doubles were safe to add and the seam was left untouched. The dirty auth files belong to another lane and were not read for design, only diffed to attribute later red gates | Proceeding without inspection (rejected: would risk absorbing or breaking interleaved 207c work) |
| 2026-10-08 | Slice implemented as new `src/dh_transport.rs` doubles plus four `tests/rtc_dh_*.rs` integration suites; `app.rs` untouched; `lib.rs` gains one `pub mod` line | Precedent is the signal crate's existing test layout: plain `tests/*.rs` integration files with no `[[test]]` section in `Cargo.toml` (mirrors `rtc_interim_deny.rs`), so no new harness shape was invented. Hermetic doubles keep the close independent of the unbuilt 207c seam per the ticket | Wiring into `app.rs after_routes` now (rejected: shared seam with unbuilt 207c work — interleaves by construction); inventing a custom harness (rejected: diverges from crate precedent) |
| 2026-10-08 | Interleaved red gates attributed, not absorbed: full-crate `cargo test` red on two `auth::service` tests owned by another lane's dirty `service.rs` and `token.rs`; crate-wide `cargo fmt --check` red on out-of-scope files; slice commits on its own green gates via explicit pathspec | The two failing tests (`registration_login_round_trip_through_rpc_issues_assertion`, `replayed_finish_rejected_generically`) fail inside the other lane's WIP (`for_tests` now uses `from_signal_assertion`, which returns `None` without live OpenBao, so issuance fails) and touch no slice file. Crate-wide fmt drift sits in `opaque.rs`, `service.rs`, `token.rs`, `rtc_interim_deny.rs` — none in slice scope, so whole-crate `cargo fmt` write was refused as cross-lane. Slice files are clippy-clean and rustfmt-clean individually, which is the most AC4 can honestly claim before the lanes land | Reformatting or fixing other lanes' files (rejected: never another lane's scope); holding a complete green slice uncommitted in a shared tree (rejected: the concurrent-commit duty — uncommitted work is the hazard) |

## Acceptance criteria

- [x] **AC1** — DH payloads travel the ticket channel only. Pass bar: `cargo test -p signal --test rtc_dh_transport -- --nocapture` exits 0 and its output shows a full handshake payload relayed over the ticket channel plus a fixture attempting SCTP carriage refused with no bytes forwarded. (Evidence: implementer run 2026-10-08, 3 passed — see Verification.)
- [x] **AC2** — reconnect emits epoch-0 resync. Pass bar: `cargo test -p signal --test rtc_dh_resync -- --nocapture` exits 0 and its output shows a reconnect emitting a resync signal carrying a fresh DH pub with epoch 0, consumable by the 248a payload contract. (Evidence: implementer run 2026-10-08, 3 passed — see Verification.)
- [x] **AC3** — tickets validate closed. Pass bar: `cargo test -p signal --test rtc_dh_ticket -- --nocapture` exits 0 and its output shows a valid ticket accepted plus forged, expired, and replayed-jti tickets each rejected with no room join. (Evidence: implementer run 2026-10-08, 5 passed — see Verification.)
- [x] **AC4** — static gates clean. Pass bar: `cargo clippy -p signal --all-targets -- -D warnings` exits 0 and `cargo fmt -p signal -- --check` exits 0, both pasted. (Closed 2026-10-08: clippy exit 0; crate-wide fmt check unblocked to exit 0 by `c59bc80a`, TKT-207a's rustfmt-only fix on `apps/signal/tests/rtc_interim_deny.rs` — see Verification.)
- [x] **AC5** — retry exhaustion terminates with no half-open session. Pass bar: `cargo test -p signal --test rtc_dh_retry -- --nocapture` exits 0 and its output shows the pinned retry budget exhausted then the session torn down with zero half-open state (asserted, not inferred). (Evidence: implementer run 2026-10-08, 3 passed — see Verification.)

## Verification

### Implementer evidence (backend-dev, 2026-10-08 — closer pastes close evidence below at close)

- `cargo test -p signal --test rtc_dh_transport --test rtc_dh_resync --test rtc_dh_ticket --test rtc_dh_retry` → exit 0; 14 passed total (transport 3, resync 3, ticket 5, retry 3), 0 failed.
  - AC1 output: `ticket-channel relay: dh_pub=32 sign_pub=32 nonce=16 ts=1700000000017 sig=64 forwarded=1`; `SCTP refusal: err=DH carriage over SCTP data channel refused forwarded=0 sctp_bytes=0`; post-refusal ticket still relays.
  - AC2 output: `resync emission: epoch=0 dh_pub_len=32 ...`; `resync apply: epoch=0 frame_counter=0 peer_dh_adopted=true`; resync pub differs from pre-disconnect pub.
  - AC3 output: `valid ticket: accepted tenant=tenant-a room=room-1 peer=peer-x members=1`; forged, expired, replayed-jti each `rejected (room ticket invalid)` with members 1, 0, 1 respectively (replay: no second join); wrong-aud plus blank-tenant rejected with members 0.
  - AC5 output: backoff `1s 2s 4s 8s 16s cap 32s`; attempts 1-4 retrying, attempt 5 `budget exhausted, session terminated`; `teardown: reaped=1 half_open=0 table_len=0`; `dh_priv` zeroized; terminal state sticky.
- `cargo clippy -p signal --all-targets -- -D warnings` (after `cargo clean -p signal`) → exit 0, zero warnings, zero errors.
- `rustfmt --edition 2024 --check` on the six slice files (`src/dh_transport.rs`, `src/lib.rs`, four `tests/rtc_dh_*.rs`) → clean. Crate-wide `cargo fmt -p signal -- --check` → still red, diffs only in out-of-scope files (`src/auth/opaque.rs`, `src/auth/service.rs`, `src/token.rs`, `tests/rtc_interim_deny.rs`); whole-crate `cargo fmt` write refused as cross-lane.
- Full-crate `cargo test -p signal` → 48 passed, 2 failed; both failures are `auth::service::tests` (`registration_login_round_trip_through_rpc_issues_assertion`, `replayed_finish_rejected_generically`) owned by another lane's dirty `service.rs` and `token.rs` — no slice file in those paths. Owned by backend-testing at the QA gate.
- `node scripts/gate-doc-integrity.mjs` (implementer probe, pre-commit) → exit 1 with TOTALS REGRESSION=2 HISTORICAL-DISCLOSED=233, both REGRESSIONs the pre-existing baseline (`TKT-141:162`, `README:171`); grep for TKT-248c and ADR-033 → 0 findings. Final gate owned by devops-qa.

_(closer fills close evidence here — commands and outputs pasted here and in `## Audit`)_

### QA-gate evidence (backend-testing + backend-qa, 2026-10-08 close)

- Slice suites: `cargo test -p signal` on the four `rtc_dh_*` files → **14/14 passed, exit 0** (transport 3, resync 3, ticket 5, retry 3).
- Full-crate `cargo test -p signal` → 48 passed / 2 failed; the 2 failures are the pre-existing FOREIGN tests `auth::service::tests::{registration_login_round_trip_through_rpc_issues_assertion, replayed_finish_rejected_generically}` panicking in `apps/signal/src/auth/service.rs` (another lane's uncommitted `service.rs`/`token.rs`); NO slice file in any failure path. Red attributed to the foreign auth lane WIP, not TKT-248c.
- AC4 static evidence: `cargo clippy -p signal --all-targets -- -D warnings` → **exit 0**; `cargo fmt -p signal -- --check` → **exit 0** crate-wide, unblocked by `c59bc80a` (TKT-207a, rustfmt-only on `apps/signal/tests/rtc_interim_deny.rs`); slice files rustfmt-clean.
- Doc-integrity gate (devops-qa): `node scripts/gate-doc-integrity.mjs` → **exit 1**, TOTALS REGRESSION=2 HISTORICAL-DISCLOSED=233 PLACEHOLDER=1 UNDATED=0; both REGRESSIONs are the pre-existing baseline (`TKT-141:162` D2, `README:171` L2/C13 TKT-106k); ZERO findings name TKT-248c/248/ADR-033 → GREEN-for-close.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-08 | backend-testing | QA gate: `cargo test -p signal` | PASS — slice 14/14, full-crate red only on foreign auth::service tests (attributed, not 248c) |
| 2026-10-08 | backend-qa | Static gate: clippy + fmt clean | PASS — clippy exit 0, crate-wide fmt exit 0 (unblocked by c59bc80a) |
| 2026-10-08 | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | GREEN — exit 1, both REGRESSIONs pre-existing baseline, zero 248c findings |
| 2026-10-08 | backend-lead | Close verdict + commits | CLOSED — AC1–AC5 ticked; gates green cited; commits 0a8fb90 (code), 39fd143 + 75fb95af (evidence), c59bc80a (TKT-207a fmt unblock); Status flipped to done |
| 2026-10-08 | backend-dev | Implementer suites (AC1, AC2, AC3, AC5) | green 14 of 14, exit 0 — see Verification |
| 2026-10-08 | backend-dev | Implementer static probe (AC4 partial) | clippy exit 0 from clean rebuild; rustfmt clean on six slice files; crate-wide fmt check red on out-of-scope files only — see Verification |
| 2026-10-08 | backend-dev | Implementer doc-integrity probe (pre-commit, not the final gate) | exit 1 with REGRESSION equal to 2, both pre-existing baseline; zero TKT-248c findings — see Verification |
| 2026-10-08 | backend-dev | Slice commits | 0a8fb90 code (six files under apps/signal), 39fd143 ticket evidence — explicit pathspec, no push |

## Risks / open questions

- **Payload contract drift.** If the ADR pins move, the closing lane appends the change line to the parent Handoff log per SUBTICKET EXECUTION rule 4, and this lane reconciles before its own close.
- **Shared seam with unbuilt TKT-207c.** This ticket builds ticket-channel carriage on doubles of the signal app route layer while TKT-207c (draft) will shape that same seam for real. Hermetic doubles insulate this close; any drift reconciles at TKT-248d before the composed proof.
- **No live infra.** By design; the live proof is parent AC5 via TKT-248d.
