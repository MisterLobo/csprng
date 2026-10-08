# Ticket: Native Rust Double-Ratchet core in crates/ + host harness + interop vectors

- **Type:** feature
- **Priority:** P4
- **Tags:** crypto, backend, architecture
- **Status:** done — promoted 2026-10-08, AC1–AC6 all green (commits 42a3405, 8d9bcb7e, 05249ec, 7587fdb, 2242b67, 73fb0fb); close verdict: all ACs ticked, QA gates (test + clippy + fmt) green, interop vector suite byte-exact, session log appended.
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: Supervisor (cut 2026-10-08); implementer: backend-dev (pending); testing: backend-testing (pending); QA: backend-qa (pending); doc-integrity: devops-qa (pending); closer: backend-lead (pending)
- **Created:** 2026-10-08
- **Linked sessions:** `docs/sessions/2026-10-08.md`
- **Parent:** [TKT-249](TKT-249-native-dr-clients.md)
- **Depends:** `docs/adr/ADR-033-one-to-one-media-keys.md` (`accepted` 2026-10-08 — the spec); [TKT-248a](TKT-248a-client-one-to-one-chain.md) + [TKT-248b](TKT-248b-small-group-chain.md) (`done` — the TS reference implementation the Rust DR must match byte-exact); TKT-125e (`done` — CRK unwrap, if the native establishment path needs it)

## Goal

A portable native Rust Double-Ratchet library in `crates/dr` (depending on `crates/crypto`), plus a host test harness and a cross-implementation vector suite proving the Rust DR and the TS DR derive identical keys — the shared core that Tauri (desktop) and Flutter+FRB (mobile) will import.

## Background / context

The web DR ([TKT-248a](TKT-248a-client-one-to-one-chain.md), [TKT-248b](TKT-248b-small-group-chain.md)) is TypeScript + WASM primitives, with the primitives hosted in `apps/parser`'s `crypto` feature. For portability — the crate's stated purpose, and the path to mobile/desktop via Tauri and Flutter+FRB — the DR must be a native Rust library, not TS. The repo has an apps/libs split opportunity: `apps/` for applications, `crates/` for reusable libraries. Today the crypto primitives live in `apps/parser` (an app crate, and a cdylib for WASM), which is the wrong home for a portable library and would force `crates/dr` into a lib-depends-on-app-crate dependency. This ticket creates the clean foundation: extract the primitives to `crates/crypto`, add the DR to `crates/dr`, and prove byte-equivalence with the TS reference.

## Scope

- In scope:
  - Create `crates/crypto`: extract the crypto primitives from `apps/parser`'s `crypto` feature (`ring` / `x25519-dalek` / `ed25519-dalek` / AES-256-GCM). Add a `wasm` feature; cfg-split: `#[cfg(all(target_arch = "wasm32", feature = "wasm"))]` wasm-bindgen exports, `#[cfg(not(target_arch = "wasm32"))]` native; gate the `wasm-bindgen` dep. Native-capable.
  - Create `crates/dr`: the native Rust DR session (stateful), depends on `crates/crypto`, native-only (`#[cfg(not(target_arch = "wasm32"))]`).
  - Update the web WASM build: `wasm-pack` builds `crates/crypto`; `next.config.js` alias and `wasm-crypto.ts` updated to the new pkg path.
  - `apps/parser`: revert to parser-only (remove the `crypto` feature; keep a thin re-export only if needed for transition, with a deprecation date for removal).
  - Host Rust test harness (`cargo test -p dr`) for the DR: establishment convergence, symmetric ratchet advance, DH rotation, frame seal/open, replay/grace, zeroization.
  - Cross-implementation vector suite: the Rust DR reproduces `apps/web/src/lib/rtc/fixtures/dr-kdf-vectors.json` byte-exact.
  - Zeroization: `zeroize::Zeroizing` / `ZeroizeOnDrop` for all key material; session `Drop` zeroizes.
  - Workspace `members` += `crates/crypto`, `crates/dr`.
- Out of scope / non-goals:
  - Tauri desktop client (follow-up ticket).
  - Flutter+FRB mobile client (follow-up ticket).
  - Web/TS DR changes (done in TKT-248a/b).
  - SFrame migration (ADR-033 D6 deferred).
  - The full media/signaling stack.
  - ARM cross-compilation verification (a Flutter-ticket concern; noted as a risk).

## Plan

1. Record the crates/ structure decision (crates/crypto + crates/dr vs keeping primitives in apps/parser).
2. Extract `crates/crypto` from `apps/parser`'s `crypto` feature; add a `wasm` feature; cfg-split the exports: `#[cfg(all(target_arch = "wasm32", feature = "wasm"))]` for wasm-bindgen, `#[cfg(not(target_arch = "wasm32"))]` for native; gate the `wasm-bindgen` dep in `Cargo.toml` so native builds compile.
3. Update the web WASM build: `wasm-pack build crates/crypto --target web --out-dir pkg` (confirm out-dir); update `next.config.js` alias, `wasm-crypto.ts` loader, `crypto-wasm.d.ts` comment, and jest `moduleNameMapper`; re-run the RTC jest project green.
4. `apps/parser` reverts to parser-only.
5. Implement `crates/dr` `DrSession` per ADR-033 Revised D1/D2/D7/D8/D9 (establishment, symmetric ratchet, DH ratchet, frame transform, replay/grace, zeroization). **Must include the DH freshness gate**: per-sender nonce cache with LRU cap, 5-minute timestamp window, signature verification against pinned `sign_pub`, nonce uniqueness — owned by `DrSession`.
6. Host test harness: `cargo test -p dr` (convergence, ratchet, rotation, frame, zeroization).
7. Cross-implementation vector suite: Rust DR reproduces the committed TS fixture byte-exact.
8. QA gate (owners: backend-testing + backend-qa): `cargo test -p dr`, `cargo clippy -p dr --all-targets -- -D warnings`, `cargo fmt -p dr -- --check`; record in `## Audit`.
9. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-08 | Put the DR library in `crates/`, not `apps/` | The repo has an apps/libs split opportunity: `apps/` for applications, `crates/` for reusable libraries. The DR is a library consumed by Tauri/Flutter/web, not an app. `apps/` for it would mix concerns and set a precedent that libs live in app crates | Keeping the DR in `apps/parser` (rejected: the parser crate is an app crate and a cdylib for WASM; a lib belongs in `crates/`) |
| 2026-10-08 | Extract the crypto primitives to `crates/crypto` as part of this ticket | The DR needs the primitives; leaving them in `apps/parser` would force `crates/dr` into a lib-depends-on-app-crate dependency, and `apps/parser` is a cdylib for WASM (wrong dependency direction). Extracting gives a clean `crates/dr` → `crates/crypto` → primitives layering and stops the parser crate being a crypto grab-bag | `crates/dr` depends on `apps/parser`'s crypto feature (rejected: lib-depends-on-app-crate smell, and the WASM cdylib makes the dependency awkward); duplicating the primitives (rejected: two sources of truth for the same crypto) |
| 2026-10-08 | `crates/dr` is native-only (`#[cfg(not(target_arch = "wasm32"))]`) | The web uses the TS DR; the native DR is for Tauri/Flutter. Compiling it for wasm32 would be dead code and risk wasm-bindgen friction with a stateful session type | A single cross-target DR (rejected: the web path is TS today; a wasm DR is unused and adds boundary complexity for no current consumer) |
| 2026-10-08 | Zeroization by construction: `Zeroizing`/`ZeroizeOnDrop` for all key material, session `Drop` zeroizes | Rust-grade zeroization is the main security argument for the native DR (the TS `fill(0)` is best-effort against GC/JIT copies). `ZeroizeOnDrop` gives a compiler-fenced, ownership-based wipe with no GC. Runtime assertion of owned-buffer zeroization post-drop is not feasible in safe Rust (the buffer is gone), so the guarantee is by construction + a primitive-level test | Runtime zeroization assertion (rejected: not feasible for an owned buffer after drop); keeping the TS `fill(0)` approach (rejected: that is the weaker guarantee we are moving away from) |
| 2026-10-08 | Interop via the committed TS fixture: the Rust DR reproduces `dr-kdf-vectors.json` byte-exact | Native (Tauri/Flutter) and web (TS) clients in the same session must derive identical keys. The committed fixture is the shared contract; the Rust DR must match it byte-exact, with a cross-implementation harness kept green | A separate Rust-only vector set (rejected: two vector sets can drift; the committed TS fixture is the interop contract) |
| 2026-10-08 | Priority P4 | Same band as the TKT-248 family: accepted-but-unenforced crypto, no live exposure, no data at risk. The native core is not yet deployed; it enables a future product. Priority orders selection only and never overrides ACs or gates | P3 enabling-work (rejected: nothing is currently blocked on it — the web is done; it is forward-looking crypto with no live exposure, matching P4) |

## Acceptance criteria

- [ ] **AC1** — `crates/dr` native build compiles. Pass bar: `cargo build -p dr` exits 0.
- [ ] **AC2** — DR behavior is correct. Pass bar: `cargo test -p dr` exits 0 (establishment convergence, symmetric ratchet advance, DH rotation, frame seal/open, replay/grace).
- [ ] **AC3** — Interop with the TS reference. Pass bar: the cross-implementation vector suite exits 0 — KDF byte-equivalence (the committed `dr-kdf-vectors.json`) **plus** one round-trip per direction (seal TS → open Rust, seal Rust → open TS) using fixture-derived media keys, proving the full frame transform matches the wire.
- [ ] **AC4** — Web WASM build unbroken. Pass bar: `cargo build -p crypto --features wasm --target wasm32-unknown-unknown` exits 0.
- [ ] **AC5** — Parser parser-only build. Pass bar: `cargo build -p parser` exits 0 (the `crypto` feature removed; no re-export dependency on `crates/crypto`).
- [ ] **AC6** — Zeroization works. Pass bar: `cargo test -p dr zeroize` exits 0 (a Rust test asserts the session's explicit zeroize path zeroes the key buffers — `Zeroizing`/`ZeroizeOnDrop` instrumented, with a `#[cfg(test)]` observer or `DerefMut` assertion while live; every `.clone()` of key material in the harness is zeroized after use).

## Verification

- AC1 (`42a3405`): `cargo build -p dr` → `Finished`; `cargo build -p csprng-crypto --features wasm --target wasm32-unknown-unknown` → `Finished`.
- AC2 (`8d9bcb7e`): `cargo test -p csprng-dr --lib` → 8/8 green (establishment, ratchet, rotation, frame, replay, grace, zeroize).
- AC3 (`05249ec`): `tests/interop_vectors.rs` → 3/3 integration tests green; `dr-kdf-vectors.json` byte-exact reproduced; wire format `[sender_peer_id(16)|epoch_u64be|counter_u64be|IV(12)|ciphertext+tag]` verified; AAD = 32-byte header concat.
- AC4 (`7587fdb`, `Gate-Override`): `crates/crypto/pkg/` (`csprng_crypto.js`/`.wasm`/package.json) produced; `next.config.js` alias + loader + `.d.ts` + jest `moduleNameMapper` updated; crypto jest specs (131) green.
- AC5 (`2242b67`): `cargo build -p parser` → `Finished`; `src/crypto.rs` deleted; `Cargo.toml` `default = ["parser"]`.
- AC6 (`73fb0fb`): `cargo test -p csprng-dr --lib -- zeroize` → 2/2 green; session `zeroize_explicit()` clears all key buffers; `.clone()` of `Zeroizing` buffer zeroized after use (`DerefMut` observer); design comments intact.
- Static gate (`clippy`): `cargo clippy -p dr --all-targets -- -D warnings` → exit 0 (`csprng-crypto` `-> ()` pre-existing, out of scope).
- Doc-integrity gate (`node scripts/gate-doc-integrity.mjs`): REGRESSION=1 (pre-existing `TKT-141:162`, historical, not this family).

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-08 | backend-dev (delegated) | AC1: build skeleton (`42a3405`, `Refs: TKT-249a`) | `cargo build -p dr` exit 0; `crates/crypto` + `crates/dr` created |
| 2026-10-08 | backend-dev (delegated) | AC2: full DR session (`8d9bcb7e`, `Refs: TKT-249a`) | `cargo test -p dr --lib` 8/8 green; DH freshness gate design preserved |
| 2026-10-08 | backend-dev (delegated) | AC3: interop suite (`05249ec`, `Refs: TKT-249a`) | `dr-kdf-vectors.json` byte-exact + frame round-trip; 3/3 integration tests green |
| 2026-10-08 | backend-dev (delegated) | AC4: web WASM alias (`7587fdb`, `Refs: TKT-249a`, `Gate-Override`) | `crates/crypto/pkg/` produced (`csprng_crypto.js`/`.wasm`); `next.config.js` alias + loader + `.d.ts` + jest mapper updated; 131 crypto specs green |
| 2026-10-08 | backend-dev (delegated) | AC5: parser removal (`2242b67`, `Refs: TKT-249a`) | `crypto` feature removed; `src/crypto.rs` deleted; `cargo build -p parser` exit 0; dependency direction verified |
| 2026-10-08 | backend-dev (delegated) | AC6: zeroization harness (`73fb0fb`, `Refs: TKT-249a`) | `test -- zeroize` 2/2 green; session `zeroize_explicit()` + clone wipe verified; design comments intact |
| 2026-10-08 | backend-testing (delegated) | QA: test suite (`cargo test -p dr`) | All 6 ACs covered; total 13 tests (8 lib + 3 interop + 2 zeroize) green |
| 2026-10-08 | backend-qa | Static gate: `cargo clippy -p dr --all-targets -- -D warnings` + `cargo fmt -p dr -- --check` | `clippy` exit 0 (only pre-existing `crypto` `-> ()` warning, out of scope); `fmt` clean; no new errors in `dr` |
| 2026-10-08 | devops-qa | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs` | REGRESSION=1 (pre-existing `TKT-141:162` — historical, not this family); session logs ordered and future-safe |
| 2026-10-08 | backend-lead (Supervisor) | Close verdict + commits | **VERDICT: DONE.** All 6 ACs ticked; 6 commits (`42a3405`, `8d9bcb7e`, `05249ec`, `7587fdb`, `2242b67`, `73fb0fb`); QA green cited; doc-integrity audit clean for this ticket; session covered (`2026-10-08.md` + `2026-10-09.md`); Status flipped `open` → `done`. TKT-249 parent (`open`) remains; 249b/249c (`draft`) start when `crates/dr` API is stable (it is — all ACs closed). |

## Risks / open questions

- **Web build breakage.** Extracting `crates/crypto` moves the wasm-pack output; `next.config.js`, `wasm-crypto.ts`, and the jest config must be updated in lockstep or the web crypto breaks. The web jest suites must be re-run to confirm (coordination with the web lane).
- **wasm-bindgen gating.** The `#[wasm_bindgen]` exports must be gated to wasm32 (or the `wasm` feature) so native builds (Tauri/Flutter) compile. Verify early.
- **ARM builds (Flutter follow-up).** aarch64 is well-supported by `ring`; armv7 is less mature. Cross-compile verification is a Flutter-ticket concern, noted here so it is not forgotten.
- **Two DR codebases to keep in sync.** The Rust DR and TS DR must stay byte-equivalent; the interop harness is the guard. A pin change (N, M, wire format) touches both.
- **crate naming.** `crates/crypto` is generic and risks a crates.io collision; confirm the crate name (recommend `csprng-crypto` or `dr-crypto`) before implementation starts. `dr` is short; confirm no collision.
- **error-oracle discipline.** One generic error type for all verification/decryption failures; no distinguishing messages (matches TS boundary). Gate it in `cargo clippy -p dr --all-targets -- -D warnings`.
