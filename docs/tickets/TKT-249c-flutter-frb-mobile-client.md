<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Flutter + flutter_rust_bridge mobile client over the native DR core

- **Type:** feature
- **Priority:** P4
- **Tags:** crypto, backend, architecture
- **Status:** draft — cut 2026-10-08; depends on [TKT-249a](TKT-249a-native-dr-core.md) (`crates/dr`).
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: Supervisor (cut 2026-10-08); implementer: backend-dev (pending, Rust/FRB); implementer: frontend-dev (pending, Flutter/Dart); testing: backend-testing (pending); QA: backend-qa (pending); doc-integrity: devops-qa (pending); closer: backend-lead (pending)
- **Created:** 2026-10-08
- **Linked sessions:** `docs/sessions/2026-10-08.md`
- **Parent:** [TKT-249](TKT-249-native-dr-clients.md)
- **Depends:** [TKT-249a](TKT-249a-native-dr-core.md) (`crates/dr` — the native DR core; this ticket consumes it); [TKT-248a](TKT-248a-client-one-to-one-chain.md) + [TKT-248b](TKT-248b-small-group-chain.md) (`done` — the web/TS reference the mobile client must interop with)

## Goal

A Flutter mobile client that imports `crates/dr` via flutter_rust_bridge, exposing the native Double-Ratchet to Dart — a real mobile client that exercises the Rust DR, with ARM build verification, interoperable with the web client.

## Background / context

[TKT-249a](TKT-249a-native-dr-core.md) creates the native Rust DR core in `crates/dr`. This ticket builds the mobile client on top of it. flutter_rust_bridge (FRB) generates Dart bindings over the Rust DR: the stateful `DrSession` is an `#[frb(opaque)]` type Dart holds by handle, and its `Drop` finalizer zeroizes. The mobile client must derive identical keys and produce identical frames to the web client (same DR, same wire format), so the two interoperate in one session. ARM build verification is in scope (the crate's portability purpose is the reason this client exists).

## Scope

- In scope:
  - Scaffold a Flutter app with flutter_rust_bridge.
  - The Rust side imports `crates/dr` (and `crates/crypto`); expose the DR via `#[frb]` bindings (opaque `DrSession`).
  - FRB codegen produces the Dart bindings.
  - ARM cross-compilation verification: `aarch64-linux-android`, `aarch64-apple-ios`, and `armv7-unknown-linux-gnueabihf` build.
  - Mobile ↔ web interop: the mobile DR reproduces the committed TS fixture byte-exact (via the [TKT-249a](TKT-249a-native-dr-core.md) vector suite).
- Out of scope / non-goals:
  - The full media/signaling stack (WebRTC, SFU, signaling) — product integration is a later ticket.
  - The DR core itself ([TKT-249a](TKT-249a-native-dr-core.md)).
  - Desktop ([TKT-249b](TKT-249b-tauri-desktop-client.md)).
  - SFrame migration (ADR-033 D6 deferred).

## Plan

1. Scaffold the Flutter app and flutter_rust_bridge.
2. Import `crates/dr`; wire the `#[frb]` bindings over the DR (opaque `DrSession`).
3. Run FRB codegen; confirm the Dart bindings compile.
4. ARM cross-compilation verification (aarch64 + armv7).
5. Interop verification: run the [TKT-249a](TKT-249a-native-dr-core.md) vector suite against the mobile DR.
6. QA gate (owners: backend-testing + backend-qa): `cargo build` (Rust side), FRB codegen, clippy + fmt; record in `## Audit`.
7. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-08 | Flutter + flutter_rust_bridge for the mobile client | FRB's opaque-type model maps onto the stateful `DrSession` (Dart holds a handle, Rust `Drop` zeroizes), and its codegen replaces a hand-written C FFI. The Rust side imports the same `crates/dr` core as the desktop client, so the DR has one implementation across native targets | A hand-written C FFI (rejected: FRB codegen is the lower-maintenance mechanism for the same boundary); a React Native client (rejected: the user's stack is Flutter; a second mobile framework is a second frontend to maintain) |
| 2026-10-08 | ARM cross-compilation verification is in scope | The crate's purpose is portability to mobile, and ARM is the mobile target. aarch64 is well-supported by `ring`; armv7 is less mature — verifying both now catches a portability gap before it ships, rather than at release | Deferring ARM verification to release (rejected: a portability failure discovered at release is far costlier than a cross-compile check now) |
| 2026-10-08 | Priority P4 | Same band as the DR family: forward-looking client for an accepted crypto core, no live exposure, no data at risk. Priority orders selection only and never overrides ACs or gates | Higher bands (rejected: nothing broken, nothing exposed, no live deployment) |
| 2026-11-10 | UI mockups live in `docs/design/mobile-dr/` (overview + one file per screen), not in this ticket's Scope | TKT-249c Scope covers scaffold/FRB/codegen/ARM/interop and explicitly excludes UI; the design slice follows the `docs/design/provider-join/` overview+per-screen precedent (390–430px single column, system fonts, no external assets) so each screen is independently reviewable. No AC, Scope, or `crates/dr` API change — design only | A single monolith HTML file (rejected: provider-join precedent is per-screen; one file per screen keeps diffs and reviews scoped) |
| 2026-11-10 | Chat surface shows DR status generically (epoch/verified/rekeying/failed); ADR-033 Amendment 1 media-leg parameters are NOT copied onto chat | ADR-033's own scope table puts the chat leg under a separate ADR ("may use DR with different parameters") and pins Amendment 1 to the live media leg only; inventing chat KDF/frame parameters here would contradict the ADR boundary and TKT-249a's ownership of the core | Copying media-leg HKDF/frame details onto chat (rejected: wrong leg, unowned parameters) |
| 2026-11-10 | Verification = pinned per-session `sign_pub` (TOFU); fingerprint display format left TBD by TKT-249a | ADR-033 Revised D1 pins `sign_pub` per `(session_id, sender_peer_id)` over the OPAQUE-authenticated channel; no fingerprint encoding is pinned anywhere in the repo, so the mock shows a labeled placeholder instead of inventing an encoding | Inventing a fingerprint format (rejected: unowned contract decision, would drift from TKT-249a) |

## Acceptance criteria

- [ ] **AC1** — The Flutter app builds with the DR wired in. Pass bar: FRB codegen succeeds and `cargo build` (Rust side) exits 0.
- [ ] **AC2** — The DR works through the FRB binding layer. Pass bar: a test (Rust or Dart) exits 0, covering establish, advance epoch, DH rotation, and frame seal/open via the bindings.
- [ ] **AC3** — ARM cross-compilation. Pass bar: `cargo build --target aarch64-linux-android` exits 0, and `cargo build --target armv7-unknown-linux-gnueabihf` exits 0.
- [ ] **AC4** — Mobile ↔ web interop. Pass bar: the cross-implementation vector suite (from [TKT-249a](TKT-249a-native-dr-core.md)) exits 0 against the mobile DR, showing it reproduces `apps/web/src/lib/rtc/fixtures/dr-kdf-vectors.json` byte-exact.

## Verification

_(filled at close — commands and outputs pasted here and in `## Audit`)_

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| pending | backend-testing | QA gate: `cargo build` + FRB codegen + binding test | pending |
| pending | backend-qa | Static gate: `cargo clippy -- -D warnings` + `cargo fmt -- --check` | pending |
| pending | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | pending |
| pending | backend-lead | Close verdict + commits | pending — verify AC1–AC4 ticked, QA + doc integrity cited, Status to done |

## Risks / open questions

- **armv7 ring support.** `ring`'s armv7 support is less mature than aarch64. AC3 gates on it; if a specific operation (AES-GCM/HKDF) misbehaves on armv7, that is a real portability finding to resolve, not waive.
- **FRB codegen in the build.** The generated Dart/Rust glue must be produced and kept in sync; the codegen step is part of the build.
- **Mobile toolchain.** Flutter + Android SDK + Xcode are heavier than the web toolchain; the first build is the slow part.
- **Interop depends on [TKT-249a](TKT-249a-native-dr-core.md).** The vector suite and the `crates/dr` API must be stable before AC4 is runnable.
