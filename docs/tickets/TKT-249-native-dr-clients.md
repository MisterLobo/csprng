# Ticket: Native DR + clients (parent)

- **Type:** feature
- **Priority:** P4
- **Tags:** crypto, backend, architecture
- **Status:** draft — cut 2026-10-08; umbrella for the native DR family (249a core, 249b Tauri, 249c Flutter).
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: Supervisor (cut 2026-10-08); implementer: n/a — parent carries no build scope (proof via children); testing: (pending); QA: (pending); doc-integrity: devops-qa (pending); closer: backend-lead (pending)
- **Created:** 2026-10-08
- **Linked sessions:** `docs/sessions/2026-10-08.md`
- **Depends:** `docs/adr/ADR-033-one-to-one-media-keys.md` (`accepted` 2026-10-08 — the spec); [TKT-248a](TKT-248a-client-one-to-one-chain.md) + [TKT-248b](TKT-248b-small-group-chain.md) (`done` — the web/TS reference every native client must interop with)

## Goal

A portable native Rust Double-Ratchet core plus a desktop (Tauri) and a mobile (Flutter+FRB) client, all deriving identical keys and producing identical frames to the web client — so the DR has one Rust implementation across native targets and a TS adaptation on the web, with the crate's portability purpose realized.

## Background / context

The web DR ([TKT-248a](TKT-248a-client-one-to-one-chain.md), [TKT-248b](TKT-248b-small-group-chain.md)) is TypeScript + WASM primitives. For portability — the crate's stated purpose, and the path to mobile/desktop — the DR must be a native Rust library. This family is that effort: a shared `crates/dr` core ([TKT-249a](TKT-249a-native-dr-core.md)) and two native clients over it ([TKT-249b](TKT-249b-tauri-desktop-client.md) Tauri, [TKT-249c](TKT-249c-flutter-frb-mobile-client.md) Flutter+FRB). The parent carries no build scope; it coordinates the children and owns the cross-client portability proof.

## Scope

- In scope:
  - [TKT-249a](TKT-249a-native-dr-core.md) — native Rust DR core in `crates/` (`crates/crypto` + `crates/dr`) + host harness + interop vectors.
  - [TKT-249b](TKT-249b-tauri-desktop-client.md) — Tauri desktop client over `crates/dr`.
  - [TKT-249c](TKT-249c-flutter-frb-mobile-client.md) — Flutter+FRB mobile client over `crates/dr` (ARM verification).
  - The cross-client portability proof (parent AC4): the vector suite passes for web (TS), desktop (Tauri), and mobile (Flutter).
- Out of scope / non-goals:
  - The full media/signaling stack (WebRTC, SFU) — product integration is a later ticket.
  - Web/TS DR changes (done in TKT-248a/b).
  - SFrame migration (ADR-033 D6 deferred).

## Subticket map

| Child | Scope | Depends | Status | Landing commit |
| ----- | ----- | ------- | ------ | -------------- |
| [TKT-249a](TKT-249a-native-dr-core.md) | Native Rust DR core + harness + interop vectors | ADR-033 accepted | draft | pending |
| [TKT-249b](TKT-249b-tauri-desktop-client.md) | Tauri desktop client | TKT-249a | draft | pending |
| [TKT-249c](TKT-249c-flutter-frb-mobile-client.md) | Flutter+FRB mobile client (ARM) | TKT-249a | draft | pending |

**Sequencing (order constrains START, never CLOSE):**

| Wave | Children | Gate into the wave |
| ---- | -------- | ------------------ |
| 1 | TKT-249a | none — consumes ADR-033 directly |
| 2 | TKT-249b ∥ TKT-249c | TKT-249a `done` (the `crates/dr` API is stable) |
| close | parent AC4 + backend-lead DRI verdict | all three children `done`; children-closed never auto-closes the parent |

## Plan

1. Dispatch wave 1 (TKT-249a) once TKT-249 opens; collect one handoff line per close in the Handoff log.
2. Dispatch wave 2 (TKT-249b + TKT-249c) on TKT-249a `done`.
3. Execute the parent-owned cross-client portability proof (AC4) — the vector suite passes for web, desktop, and mobile.
4. QA gate (owners: testing + QA agents): the children's green runs are the evidence, re-run green at close and pasted in `## Verification`; run `node scripts/gate-doc-integrity.mjs` and paste exit + REGRESSION count into `## Audit`.
5. Lead close-out (owner: backend-lead): verify 100 percent ACs ticked, all commits landed with SHAs in the subticket map, QA green cited from `## Audit`; record the close verdict plus commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-08 | Cut as a parent with three scoped children (249a core, 249b Tauri, 249c Flutter) instead of three top-level tickets | The repo convention for a multi-lane effort is a parent umbrella with lettered lane children (TKT-248→248a-d, TKT-106→106a-h, TKT-125→125a-j): the parent keeps the goal + subticket map, each child is one independently landable lane with its own close bar. The native DR + its two clients is exactly that shape (one core lane + two consumer lanes) | Three top-level tickets (rejected: no umbrella tying them together; the repo reserves top-level numbers for standalone efforts, and this is one effort with a shared core); making 249 the core and 249a/249b the clients (rejected: the parent should be a pure umbrella with no build scope, but the core is a build lane — TKT-248's parent carries no build scope) |
| 2026-10-08 | Priority P4 | Same band as the TKT-248 family: accepted-but-unenforced crypto, no live exposure, no data at risk. Priority orders selection only and never overrides ACs or gates | Higher bands (rejected: nothing broken, nothing exposed, no live deployment) |

## Acceptance criteria

- [ ] **AC1** — [TKT-249a](TKT-249a-native-dr-core.md) is `done`. Pass bar: `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-249a-native-dr-core.md` exits 0.
- [ ] **AC2** — [TKT-249b](TKT-249b-tauri-desktop-client.md) is `done`. Pass bar: `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-249b-tauri-desktop-client.md` exits 0.
- [ ] **AC3** — [TKT-249c](TKT-249c-flutter-frb-mobile-client.md) is `done`. Pass bar: `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-249c-flutter-frb-mobile-client.md` exits 0.
- [ ] **AC4** — **parent-owned cross-client portability proof:** the cross-implementation vector suite (from [TKT-249a](TKT-249a-native-dr-core.md)) passes for all three clients — web (TS), desktop (Tauri), and mobile (Flutter) — showing each reproduces `apps/web/src/lib/rtc/fixtures/dr-kdf-vectors.json` byte-exact. Pass bar: the vector-suite run output (pasted in `## Verification`) shows byte-exact reproduction for the web, desktop, and mobile DR.

## Handoff log (the closing lane appends one line per next ticket, in the same commit as its last checked box)

_(no child has closed yet)_

## Verification

_(filled at close — commands and outputs pasted here and in `## Audit`)_

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| pending | testing + QA agents | QA gate: child suites re-run green at close | pending — parent carries no suite of its own; children's green runs are the evidence |
| pending | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | pending |
| pending | backend-lead | Close verdict + commits | pending — verify AC1–AC4 ticked, SHAs in the subticket map, QA + doc integrity cited, Status to done |

## Risks / open questions

- **Two DR codebases to keep in sync.** The Rust DR (249a) and TS DR (248a/b) must stay byte-equivalent; the interop harness is the guard. A pin change touches both.
- **Client start-gate.** TKT-249b/249c start only when TKT-249a's `crates/dr` API is stable; the core must land first.
- **ARM builds (249c).** aarch64 is well-supported by `ring`; armv7 is less mature — gated in TKT-249c.
