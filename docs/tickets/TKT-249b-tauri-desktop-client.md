# Ticket: Tauri desktop client over the native DR core

- **Type:** feature
- **Priority:** P4
- **Tags:** crypto, backend, architecture
- **Status:** draft — cut 2026-10-08; depends on [TKT-249a](TKT-249a-native-dr-core.md) (`crates/dr`).
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: Supervisor (cut 2026-10-08); implementer: backend-dev (pending); implementer: frontend-dev (pending, Tauri frontend); testing: backend-testing (pending); QA: backend-qa (pending); doc-integrity: devops-qa (pending); closer: backend-lead (pending)
- **Created:** 2026-10-08
- **Linked sessions:** `docs/sessions/2026-10-08.md`
- **Parent:** [TKT-249](TKT-249-native-dr-clients.md)
- **Depends:** [TKT-249a](TKT-249a-native-dr-core.md) (`crates/dr` — the native DR core; this ticket consumes it); [TKT-248a](TKT-248a-client-one-to-one-chain.md) + [TKT-248b](TKT-248b-small-group-chain.md) (`done` — the web/TS reference the desktop client must interop with)

## Goal

A Tauri desktop client whose Rust backend imports `crates/dr` and exposes the native Double-Ratchet to a web frontend via Tauri commands — a real desktop client that exercises the Rust DR (and a desktop test vehicle for it), interoperable with the web client.

## Background / context

[TKT-249a](TKT-249a-native-dr-core.md) creates the native Rust DR core in `crates/dr`. This ticket builds the desktop client on top of it. Tauri's backend is Rust, so the DR runs natively — no WASM, no Node addon. The Tauri frontend is web/TS (its UI can be shared with the web app), calling the DR through Tauri commands. The desktop client must derive identical keys and produce identical frames to the web client (same DR, same wire format), so the two interoperate in one session.

## Scope

- In scope:
  - Scaffold a Tauri app (Rust backend + web/TS frontend).
  - The Rust backend imports `crates/dr` (and `crates/crypto`).
  - Expose the DR via Tauri commands (`#[tauri::command]`): establish, advance epoch, DH ratchet, seal/open frame, session lifecycle.
  - The stateful `DrSession` lives in Tauri's managed state; Rust `Drop` zeroizes on session end (inherited from `crates/dr`).
  - The frontend calls the commands (thin binding; UI shareable with the web app).
  - Desktop ↔ web interop: the desktop DR reproduces the committed TS fixture byte-exact (via the [TKT-249a](TKT-249a-native-dr-core.md) vector suite).
- Out of scope / non-goals:
  - The full media/signaling stack (WebRTC, SFU, signaling) — product integration is a later ticket.
  - The DR core itself ([TKT-249a](TKT-249a-native-dr-core.md)).
  - Mobile ([TKT-249c](TKT-249c-flutter-frb-mobile-client.md)).
  - SFrame migration (ADR-033 D6 deferred).

## Plan

1. Scaffold the Tauri app (Rust backend + web/TS frontend).
2. Import `crates/dr`; wire Tauri commands over the DR (session in managed state).
3. Frontend binding: `invoke` the commands; share UI with the web app where possible.
4. Interop verification: run the [TKT-249a](TKT-249a-native-dr-core.md) vector suite against the desktop DR.
5. QA gate (owners: backend-testing + backend-qa): `cargo build`, `cargo test` (command layer), clippy + fmt; record in `## Audit`.
6. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-08 | Tauri (not Electron) for the desktop client | Tauri's backend is Rust, so the DR runs natively — no WASM, no Node addon, no bundled Chromium. The desktop client genuinely exercises the native Rust DR (and is a real test vehicle for it), which an Electron wrap of the web client would not | Electron wrap of the web client (rejected: tests the TS/WASM path, not the native DR; bundles Chromium); a from-scratch native GUI (rejected: reinvents the frontend the web app already has) |
| 2026-10-08 | The DR is exposed via Tauri commands over managed state | Tauri commands are async, return serde-serializable bytes, and the stateful `DrSession` fits Tauri's managed `State` with a Rust `Drop` finalizer for zeroization. This is the idiomatic Tauri pattern for a stateful Rust core | A C FFI to the frontend (rejected: Tauri commands are the native mechanism; a C FFI adds a binding layer for no gain); running the DR in the frontend via WASM (rejected: that is the web path, not the native DR this client is meant to exercise) |
| 2026-10-08 | Priority P4 | Same band as the DR family: forward-looking client for an accepted crypto core, no live exposure, no data at risk. Priority orders selection only and never overrides ACs or gates | Higher bands (rejected: nothing broken, nothing exposed, no live deployment) |

## Acceptance criteria

- [ ] **AC1** — The Tauri app builds with the DR wired in. Pass bar: `cargo build` (in the Tauri app) exits 0.
- [ ] **AC2** — The DR works through the Tauri command layer. Pass bar: `cargo test` (in the Tauri app) exits 0, covering establish, advance epoch, DH rotation, and frame seal/open via the commands.
- [ ] **AC3** — Desktop ↔ web interop. Pass bar: the cross-implementation vector suite (from [TKT-249a](TKT-249a-native-dr-core.md)) exits 0 against the desktop DR, showing it reproduces `apps/web/src/lib/rtc/fixtures/dr-kdf-vectors.json` byte-exact.

## Verification

_(filled at close — commands and outputs pasted here and in `## Audit`)_

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| pending | backend-testing | QA gate: `cargo test` (Tauri app) | pending |
| pending | backend-qa | Static gate: `cargo clippy -- -D warnings` + `cargo fmt -- --check` | pending |
| pending | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | pending |
| pending | backend-lead | Close verdict + commits | pending — verify AC1–AC3 ticked, QA + doc integrity cited, Status to done |

## Risks / open questions

- **Headless testing.** Tauri commands are testable in Rust without a GUI, but the full app needs a display. The ACs target the command layer (headless); a GUI smoke test is a manual follow-up.
- **UI sharing with the web app.** The Tauri frontend is web/TS, so UI can be shared — but the crypto binding differs (Tauri commands vs WASM). Keep the UI/crypto boundary clean.
- **Interop depends on [TKT-249a](TKT-249a-native-dr-core.md).** The vector suite and the `crates/dr` API must be stable before this ticket's AC3 is runnable.
