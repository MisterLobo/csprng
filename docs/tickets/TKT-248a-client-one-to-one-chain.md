# Ticket: Client 1-1 DR chain — establishment, ratchet, frame crypto, pins

- **Type:** feature
- **Priority:** P4
- **Tags:** crypto, frontend, security
- **Status:** open — scope agreed at promotion review 2026-10-08 (HOLD defects fixed); work may land.
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** author/cutter: Supervisor (cut 2026-10-08); implementer: frontend-dev (pending); E2EE review: security (pending); testing: frontend-testing (pending); QA: frontend-qa (pending); doc-integrity: devops-qa (pending); closer: frontend-lead (pending)
- **Created:** 2026-10-08
- **Linked sessions:** `docs/sessions/2026-10-08.md`
- **Parent:** [TKT-248](TKT-248-dr-media-keys-implementation.md)
- **Depends:** `docs/adr/ADR-033-one-to-one-media-keys.md` (`accepted` 2026-10-08 — Revised D1, D2, D7, D9 operative); TKT-125e (`done` — consumes its `loginUnwrap` ceremony API; API drift is a handoff to backend-auth, never an AC here)

## Goal

The web client performs the full 1-1 Double Ratchet lifecycle from accepted ADR-033: OPAQUE-unwrap-driven establishment with session-bound Ed25519 keys and TOFU pinning, N-frame symmetric epochs with zeroization, verifiable DH rotation, frame encryption with the pinned 32-byte AAD header, replay rejection, and 1-epoch grace — with every consumed `verify` IOU (M, N, LRU cap, backoff constants, wire encodings) redeemed as a recorded pin, and the KDF map proven against independent vectors accepted by security.

## Background / context

Amendment 1 (Revised D1, D2, D9) is the operative construction; base D1, D2, D7, D8, D9 are superseded history. The client owns every transform in Insertable Streams plus all key handling (ADR-033 Audience). This ticket deliberately inverts TKT-207e's interim posture: where 207e forbids L1 reachability, this ticket REQUIRES CRK-unwrap consumption — the two tickets build different constructions and must never share source (see out-of-scope). The `loginUnwrap` ceremony exists and is done (TKT-125e); this lane consumes its API, it does not rebuild it.

## Scope

- In scope:
  - Establishment per Revised D1 steps 1–9 (signing seed, DH exchange payload, TOFU pin, freshness checks, shared-secret convergence).
  - Symmetric ratchet (N-frame epochs, chain advance, per-epoch zeroization) and DH ratchet (event-driven plus periodic M fallback, failure backoff and termination).
  - Frame transform: 16-byte UUIDv4 sender, 8-byte big-endian u64 epoch and counter, 12-byte random IV, ciphertext plus GCM tag, fixed 32-byte AAD concat in order.
  - Replay protection (reject counter at or below last seen per sender and epoch) and 1-epoch grace cache with drop after.
  - D9 zeroization lists (per-epoch, post-ratchet, disconnect, session end — including the per-session signing key and nonce-cache eviction).
  - Pins recorded with reasoning for M, N, LRU cap, backoff schedule, and wire encodings (the ADR's `verify` IOUs redeemed here).
  - Deterministic KDF fixture plus independent cross-check with a dated security ACCEPT on the vectors.
   - R1 rule recorded: deterministic re-derivation only within a session lifetime; any signing-key rotation requires a new `session_id`.
   - Ed25519 backend micro-slice: extend the parser `crypto` feature with sign and verify fns, rebuild the WASM targets, and extend the TS `CryptoBackend` binding — the primitive AC1 and AC4 test against, executed by the ticket implementer with `cargo clippy` plus `cargo fmt --check` on the parser feature pasted at close (reassign via dated row at open if Rust coverage is missing).
- Out of scope / non-goals:
  - Small-group chain (TKT-248b).
   - Signal-side transport (TKT-248c — the payload both tickets carry conforms to ADR-033 pins; neither ticket authors the contract, see decision log).
  - Any change to TKT-207e interim source (different construction, different files; no shared imports).
  - SFrame, OOB fingerprints, LT-key delegation, session_id key-confirmation (all future work, named in Risks).
  - CRK unwrap ceremony itself (TKT-125e owns it; drift is a handoff).

## Plan

1. Implement establishment (steps 1–9) behind the `loginUnwrap` ceremony API; fixture DH vectors prove convergence.
2. Implement the symmetric ratchet with a small fixture N; assert epoch advance and old-key zeroization.
3. Implement the frame transform, AAD order, replay cache, and grace cache against out-of-order and late fixtures.
4. Implement the DH ratchet (event path, periodic path, backoff and termination path) with R1 recorded first.
5. Record M, N, LRU cap, backoff, and wire pins in this ticket's decision log; commit the deterministic KDF fixture and run the independent cross-check for security ACCEPT.
6. QA gate (owners: frontend-testing + frontend-qa): run the ticket's scoped jest suites with coverage plus the web static gate (typecheck and lint per `apps/web` config); record results in `## Audit`.
7. Lead close-out (owner: frontend-lead): verify 100 percent ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict plus commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-08 | Cut as the 1-1 client lane of TKT-248 (frontend, seven ACs, hermetic suites) with small-group and transport split out | The 1-1 chain is independently testable with fixtures (no venue, no peers, no group coordination), while small-group needs the 1-1 chain done first and transport lives in a Rust crate with a different QA gate — one ticket one lane one close bar (Refs: TKT-248) | One client ticket covering 1-1 plus small-group (rejected: group rotation and join and leave semantics need 248a green first; combined scope has two close bars) |
| 2026-10-08 | Priority P4 | Same band reasoning as the parent: accepted-but-unenforced crypto, no live exposure; orders behind live-path and data-integrity work, never overrides gates (see parent row) | Higher bands (rejected: nothing broken, nothing exposed) |
| 2026-10-08 | M, N, LRU cap, backoff, and wire encodings are pinned HERE (not in the parent, not in transport) | The consuming lane owns the number: value, test, and reasoning stay in one file so a future measurement re-opens exactly one box; the ADR's proposed values are the starting point, confirmed or corrected with evidence | Parent-level pins (rejected: splits numbers from their proofs); leaving them verify-tagged through implementation (rejected: an unpinned constant in committed crypto is exactly the invented-value class the fast-lane minimums forbid) |
| 2026-10-08 | KDF vectors require an independent cross-check plus dated security ACCEPT (not author-verified only) | Fast-lane minimums: generator-independence for committed constants and a non-author acceptor for every normative value — the author is never acceptor (TKT-228 rule). Fixture uses test-only seeds, never real key material | Single-implementation self-check (rejected: a bug shared by implementation and expectation passes silently) |
| 2026-10-08 | R1 (deterministic re-derivation only; rotation needs a new session_id) recorded as an AC, not deferred | The ambiguity sits exactly on the reconnect path this ticket implements — deferring it leaves the reconnect suite with two passing behaviors. Recording it first makes the suite decisive | Deferring R1 to hardening (rejected: the reconnect code cannot be written correctly while both readings pass) |
| 2026-10-08 | Hermetic suites only; no live infra in this ticket | Every behavior here (derivation, ratchet, transform, replay, grace, zeroization) is provable with fixtures and fakes. A venue would add flakiness without adding evidence; the live proof belongs to the parent AC5 via TKT-248d | Live-venue ACs here (rejected: unproducible bars stall the close on cluster weather) |
| 2026-10-08 | Ed25519 capability as an in-scope micro-slice (extend parser crypto feature, rebuild WASM targets, extend TS binding) with the Rust half under stated cargo gates; license-first row OWED to research-lead before any new dependency lands | AC1 and AC4 assert signatures passing, so the primitive must exist inside this ticket's close bar — a handoff would make AC1 satisfiable only by another ticket (AC STANDARD rule 3). License-first is non-negotiable for a new crypto dependency; the dalek-family GREEN precedent suggests fast clearance but assumes nothing (Refs: promotion review 2026-10-08) | Handoff to a parser-owning ticket (rejected: recursive dependency — AC1 and AC4 would wait on another ticket); recording the license decision here without research (rejected: license rulings need the license flow, so this row owes the decision with owner and start-gate instead of making it) |
| 2026-10-08 | Contract authorship call (promotion review D2): ADR-033 pins own the payload contract; neither TKT-248a nor TKT-248c authors it | The accepted ADR pins the full payload (layout, freshness, channel) so both lanes implement one shared source — making 248a the author would serialize wave 1 for no technical reason and contradict the hermetic-double design both tickets share (Refs: promotion review 2026-10-08) | 248a-defines-contract with a 248c start-gate (rejected: pure serialization delay; re-sequences the parent waves for zero technical gain) |
| 2026-10-08 | License-first Ed25519 provider (research-lead): extend parser crypto feature with ed25519-dalek =2.2.0, default features only (fast, std, zeroize), BSD-3-Clause GREEN no waiver — UNBLOCK: frontend-dev may land the dependency | License verified 2026-10-08 against crates.io metadata (License: BSD-3-Clause) for ed25519-dalek 2.2.0 (2025-07-09, latest stable 2.x) plus docs.rs 2.2.0 Cargo.toml.orig (curve25519-dalek v4, zeroize default-on); same curve v4 major as pinned x25519-dalek =2.0.1 per its CHANGELOG (all 2.x in sync with curve25519-dalek 4.x), so one curve backend with no version split; pure-Rust wasm-compatible with no getrandom or rand_core needed because RFC 8032 signing is deterministic and key bytes come from the existing ring CSPRNG via crypto_random_32, preserving the single-RNG discipline; constant-time signing plus ZeroizeOnDrop by default serves D9, and verify_strict covers the TOFU pin path; client-side keys never leave the WASM boundary; no registry row owed (Rust-crate precedent: ring and x25519-dalek carry no registry rows, licenses live in the Cargo.toml comment plus the ticket row — implementer extends the lines 43-51 comment at land time) | ed25519-dalek 3.0.0 (rejected: curve25519-dalek v5 splits the curve backend against pinned x25519-dalek 2.0.1 v4, MSRV jumps to 1.85, 2026-07-06 release too young at single-digit millions vs 2.2.0 near-100M downloads); ring Ed25519 (rejected: splits stored-key curve math across two implementations and weakens the D9 zeroization story already served by dalek ZeroizeOnDrop); JS noble-curves fallback (rejected: wasm-crypto.ts forbids JS fallbacks); libsodium C dep (rejected: heavy native dep for the crypto WASM bundle with no precedent in the parser feature) |

## Acceptance criteria

- [ ] **AC1** — establishment converges and authenticates. Pass bar: `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-establish' --skip-nx-cache` exits 0 and its output shows two fixtures deriving byte-identical root and chain keys from the fixture DH exchange, plus TOFU pin, signature, timestamp-window, and nonce-uniqueness asserts all passing.
- [ ] **AC2** — symmetric ratchet advances with forward secrecy. Pass bar: `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-ratchet' --skip-nx-cache` exits 0 and its output shows an epoch advance every N(fixture) frames, distinct epoch and media keys per epoch, and old chain, epoch, and media keys zeroized (asserted, not inferred).
- [ ] **AC3** — frames encrypt, authenticate, and handle disorder. Pass bar: `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-frame' --skip-nx-cache` exits 0 and its output shows the AAD header order accepted, a replayed counter rejected, and a previous-epoch late frame decrypted inside grace then dropped after.
- [ ] **AC4** — DH rotation heals and fails closed. Pass bar: `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-rotation' --skip-nx-cache` exits 0 and its output shows an event-driven rotation converging on a fresh chain, a periodic rotation converging, and five consecutive exchange failures terminating the session after backoff.
- [ ] **AC5** — pins recorded. Pass bar: this ticket's decision log carries dated rows pinning M, N, LRU cap, backoff schedule, and wire encodings with values and reasoning; `rg -F 'DR_EPOCH_FRAMES' apps/web/src/lib/rtc/` exits 0 (named constants consumed — the lane may rename with a row).
- [ ] **AC6** — vectors committed and accepted. Pass bar: the deterministic KDF fixture is committed with test-only seeds; `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-vectors' --skip-nx-cache` exits 0; and the ticket carries a dated security ACCEPT on the vectors with the independent cross-check output pasted.
- [ ] **AC7** — R1 recorded and reconnect re-derives. Pass bar: the R1 decision-log row dated 2026-10-08 in this file IS the cited row (deterministic re-derivation only; rotation requires a new `session_id`); `npx nx run @csprng/web:test --testPathPatterns='rtc.*dr-reconnect' --skip-nx-cache` exits 0 showing a reconnected fixture re-deriving the identical signing key and chain under the same session id, and a rotated-key fixture rejected under that scope.

## Verification

_(filled at close — commands and outputs pasted here and in `## Audit`)_

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| pending | frontend-testing | QA gate: scoped jest suites with coverage | pending |
| pending | frontend-qa | Static gate: web typecheck + lint | pending |
| pending | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | pending |
| pending | frontend-lead | Close verdict + commits | pending — verify AC1–AC7 ticked, QA + doc integrity cited, Status to done |

## Risks / open questions

- **OPAQUE-unwrap API drift.** If TKT-125e's ceremony API changes shape, establishment step 1 breaks silently — owner backend-auth routes the change here as a handoff; this ticket never reimplements the ceremony.
- **Fixture N vs production N.** Suites run a small fixture N for speed; the production N pin is proven by construction identity (same code path, different constant), stated in the pin row.
- **OOB confirmation and session_id key-confirmation stay future.** Accepted LOW residuals in the ADR; no ticket until a hardening lane names one.
- **No live infra.** By design (see decision log); the live proof is parent AC5 via TKT-248d.
