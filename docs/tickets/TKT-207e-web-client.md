<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Web client — socket.io-client, mediasoup-client, Insertable Streams E2EE

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, security
- **Status:** open
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** author/cutter: unnamed agent (`aff8e427`, its session section names no agent); author/cutter: backend-lead (2026-10-07 reconciliation); implementer: frontend-dev (pending); E2EE security review: security (pending); testing: frontend-testing (pending); QA: frontend-qa (pending); doc-integrity: devops-qa (pending); closer: frontend-lead (pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207a](TKT-207a-precode-gates.md), [TKT-207c](TKT-207c-signal-socketio.md), ~~[TKT-207d](TKT-207d-signal-rtc-grpc-turn.md)~~

## Goal

The web client connects to the signal runtime's socket.io endpoint, negotiates media via mediasoup-client, and encrypts frames with Insertable Streams before SRTP so the SFU relays ciphertext and holds no L1 content key. Keys are ephemeral per session; no production L1 key module is reachable from RTC web source.

## Background / context

ADR-022 D4 establishes Insertable Streams for MVP E2EE (`ADR-022:215-237`). The client uses `socket.io-client =4.8.3` for signaling and `mediasoup-client =3.21.0` for media. This ticket implements the client-side RTC stack. It depends on TKT-207a (pre-code gates, especially `G-INTERIM-RTC-ENFORCEMENT`), TKT-207c (signaling server incl. room lifecycle + TURN minting per ADR-022a D1 — room create-or-get at first join).

_Added 2026-10-07:_ the ratchet/KDF primitives behind the ephemeral keys stay open as detail and are a `security`-owned crypto-layers decision ([TKT-207 decision-log row 6](TKT-207-live-session-connect.md#decision-log-reasoning-required)); this ticket fixes only the stance (ephemeral per-session keys, no production L1 provenance). security reviews the E2EE transform before the close.

## Scope

- In scope:
  - `apps/web/src/lib/rtc/` with `mediasoup-client = "=3.21.0"` + `socket.io-client = "=4.8.3"`.
  - Device/Transport lifecycle (send + recv transports).
  - Insertable Streams E2EE: frames encrypted before SRTP on send, decrypted after SRTP on receive.
  - Ephemeral per-session keys only; no production L1 key-module import reachable from RTC source.
  - SFU relays ciphertext; cleartext `kid` header remains readable.
- Out of scope:
  - Server-side SFU (TKT-207b).
  - Server-side signaling (TKT-207c).
  - Server-side signaling incl. room lifecycle + TURN minting (TKT-207c).
  - SFrame migration (future).
  - Production L1 key provenance (out of MVP by construction).

## Implementation details

- **Module layout** (`apps/web/src/lib/rtc/` — inventory per AC1 note; no other
  RTC client modules in this ticket):
  - `device.ts` — `RtcDevice`: loads a mediasoup `Device` against the router
    RTP capabilities supplied by the signal server, exposes `loaded`, guards
    every use on loaded-and-not-closed (`DEVICE_NOT_LOADED` /
    `DEVICE_CLOSED`), and hands the loaded native device to the transport
    layer. The concrete `Device` constructor is injectable (defaults to
    `mediasoup-client`); tests inject a fake so no browser RTC stack is
    needed.
  - `transport.ts` — `RtcTransport` + signaling + relay envelope: send/recv
    transport lifecycle (`new → connecting → connected → closed`), DTLS
    connect and produce/consume driven through an injected `SignalingSocket`
    (defaults to `socket.io-client` `io(url)`), and the relay-packet envelope
    `{ kid: string (cleartext header), body: Uint8Array (ciphertext) }` with
    `buildRelayPacket` / `observeRelayedPacket`.
  - `e2ee.ts` — `EphemeralSession`: per-session media key from
    `backend.random32()` (32 B, never stored, never derived from any
    production key module), `protectFrame` (outbound, AES-256-GCM via the
    existing `frame.ts` `sealFrame`) returning `{ kid, body, applied:
    'OUTBOUND_APPLIED' }`, `unprotectFrame` (inbound, via `openFrame`)
    returning `{ plaintext, inverted: 'INBOUND_INVERTED' }`, and `dispose`
    which zeroizes the key in place. No new KDF/ratchet doctrine is invented
    here — the ratchet/KDF choice stays OPEN per Background (security-owned).
- **Send/receive transform wiring:** `OUTBOUND_APPLIED` fires as the
  `applied` marker on the `protectFrame` return (frame sealed before SRTP on
  send); `INBOUND_INVERTED` fires as the `inverted` marker on the
  `unprotectFrame` return (frame opened after SRTP on receive). Both literals
  are asserted by the `rtc.*e2ee` suite and printed to its output, which is
  what the AC2 bar greps.
- **Ephemeral-key stance and forbidden imports:** every session key is fresh
  `random32` output owned by its session and zeroized on `dispose`/rotate;
  no RTC web source imports, reaches, or names any production L1 key module
  (canonical, grouped, alias, re-export, or member-access forms — the
  `rtc-interim-deny.sh` checks 1–5), and no file under `apps/web/src/**/rtc/`
  performs a `process.env.*` lookup (the interim env allowlist is empty, so
  any lookup fails) — the signaling URL and router capabilities arrive as
  constructor/call arguments. The AC3 bar (`rg` exit 1) plus the
  `rtc.*interim` suite (source-hygiene + distinct-keys + dispose-zeroizes
  asserts) prove the stance.
- **SFU-observer contract:** the SFU sees only the relay envelope: `body`
  must differ from the plaintext (`SFU_BODY_CIPHERTEXT`) while `kid` stays a
  readable string header (`KID_HEADER_READABLE`). `observeRelayedPacket`
  reports both; the `rtc.*sfu-observer` suite asserts and prints the literals
  the AC4 bar greps.
- **Boundary vs TKT-207b / TKT-207c:** this ticket owns the CLIENT half only
  (Device/Transport/E2EE above). Server-side SFU (Router, server Transports,
  relaying) stays TKT-207b; server-side signaling (socket.io endpoint, room
  lifecycle incl. create-or-get at first join, TURN minting, join tickets)
  stays TKT-207c. This ticket CONSUMES two opaque inputs across those
  boundaries — the signaling endpoint URL (207c) and the router RTP
  capabilities (207b via 207c) — and owns everything from the socket/`Device`
  inward. No server code, no proto, no gateway change here.

## Plan

1. Add `mediasoup-client` + `socket.io-client` to `apps/web/package.json`.
2. Implement `apps/web/src/lib/rtc/` with Device/Transport lifecycle.
3. Implement Insertable Streams E2EE on send and receive.
4. Enforce ephemeral per-session keys; no production L1 key-module import.
5. QA gate: `npx nx run @csprng/web:test` (Jest), `npx nx run @csprng/web:lint`; security E2EE review recorded in `## Audit`.
6. Lead close-out; append the handoff line to the [parent Handoff log](TKT-207-live-session-connect.md) in the same commit as the last checked box (next: TKT-207g, once TKT-207f is also `done`).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Cut as TKT-207e child of TKT-207 | User directive 2026-10-07. The web client is a distinct runtime (TypeScript) with its own dependencies, E2EE logic, and test suite. | Keeping client inside TKT-207 Phase F (rejected: not independently landable; different runtime, different lane). |
| 2026-10-07 | **Responsible agent changes from frontend-dev to frontend-lead; frontend-dev is the implementer and security is a named E2EE reviewer.** | Parent decision-log row 14 and the Supervisor ruling: the web client is the frontend lane with security review of the E2EE. `Responsible agent` is the dispatch pointer and the lead owns ticket close (house rules, Team Leads), so the lead is the accountable pointer while the dev implements. The parent's original Phase F named backend-lead with security review; the frontend lane owns `apps/web` UI-side code and its test runners. | (a) Keep frontend-dev as Responsible. Rejected: the implementer would also be the closer, collapsing role separation. (b) Keep backend-lead (parent Phase F). Rejected: Supervisor assigned the frontend lane. |
| 2026-10-07 | **Test commands corrected:** `web:test --testPathPattern=…` becomes `@csprng/web:test --testPathPatterns=…`. | `apps/web/package.json:2` names the nx project `@csprng/web`, and the installed Jest is 30.3.0, which renamed `--testPathPattern` to `--testPathPatterns`; the cut commands could not run, so the boxes were not agent-verifiable (AC STANDARD rule 2). The test-path regexes and expected outputs are unchanged. Nx forwards the unrecognised flag to the inferred Jest target; the first run pastes the full output so the form is verified on use. | Leave the commands as cut. Rejected: unrunnable bar. |
| 2026-10-14 | Pass-1 pre-flight fix: strike TKT-207d from Depends, reword Background to TKT-207c lifecycle per ADR-022a D1, repoint Scope to TKT-207c, exact-string AC2/AC4 literals, AC1 file-inventory note. | Pass-1 bars lane found AC2/AC4 prose tails unmechanically checkable and AC1 test-d green pre-work on DR files; architect scope lane found Depends plus Background plus Scope stale versus ADR-022a D3 with Deferred row 4 owning the header fix and the parent map at TKT-207:96 already struck. | Keep the TKT-207d dependency and the prose output assertions (rejected: contradicts ADR-022a D3 removal of the Rtc gRPC contract and leaves AC2/AC4 tails ungreppable). Supersedes the provisional wording struck above. |
| 2026-10-16 | **G-INTERIM-RTC-ENFORCEMENT verified GREEN before admitting RTC web source; proceed.** | TKT-207a `Status: done` (closed 2026-10-14, all 82 ACs) with security `APPROVAL(G-INTERIM-RTC-ENFORCEMENT): ACCEPT @ 31d17ce8` on vectors+allowlists+scanner (exit 0 clean tree, exit exactly 1 on deny fixtures). The interim allowlists govern this slice: import allowlist carries no RTC identities and the env allowlist is empty, so the new modules take zero `process.env` lookups (URL/caps injected as arguments) and name no production key module in any denied form. | Proceed without the check (rejected: ticket Risks make the gate a precondition of any RTC web source; skipping it would admit code the ADR forbids). |
| 2026-10-16 | **Implement on direct user instruction ("begin 207e") while ADR-022a is `reviewed`, not user-`accepted`.** | ADR-022a header `Status: reviewed` (2026-10-14; reviewers backend-lead, security) — the user acceptance gate is still open. The dispatch explicitly names this as a noted-but-not-blocking condition, so code proceeds now; whether close is gated on acceptance is the closer's ruling, not the implementer's. | Hold implementation until user-acceptance (rejected: direct user dispatch orders the start; the gate is recorded here and in Risks for the closer instead of blocking the slice). |
| 2026-10-16 | **Ticket compliance fixes before the first implementation commit: line-1 template reference + `## Implementation details`.** | House-rules ticket-first requires the `TEMPLATE.md` reference on every ticket; this ticket predates the directive and never gained it. QA grades implementation-detail quality (B− floor): the ticket had no `## Implementation details`, so the section is added fixing module layout, transform-marker wiring, ephemeral stance + forbidden imports, SFU-observer contract, and the 207b/207c boundary — all consistent with the AC pass bars. | Leave the ticket as-cut and implement from AC prose alone (rejected: missing reference is a ticket defect the picking-up lane must fix, and AC-only implementation leaves the marker/contract decisions to drift). |
| 2026-10-16 | **e2ee.ts reuses `frame.ts` seal/openFrame (AES-256-GCM) — no new KDF/ratchet doctrine.** | The DR frame path is already reviewed, tested, and runs the shipped WASM primitive; reusing it keeps this slice to stance (ephemeral, no L1 provenance) and leaves the OPEN ratchet/KDF detail to the security-owned crypto-layers decision (Background) and the security E2EE review. A bespoke cipher or invented KDF here would pre-empt that decision. | New XOR/stream transform in e2ee.ts (rejected: invents crypto doctrine outside the security lane). Route E2EE through the DR chain ratchet (rejected: couples the media path to 1-1 session semantics this ticket does not own). |
| 2026-10-16 | **`package-lock.json` left at HEAD — pins live in `package.json` + installed `node_modules` only.** | The HEAD lock is already stale for 9 pre-existing web deps (its `apps/web` manifest lists only next/react/react-dom), so absent entries are the established pattern, not a new defect. A full regen churns 5k lines under npm 11 (10k under npm 10) — scope explosion plus interleave hazard in a shared tree — and hand-building the closure (npm-alias `events-alias`, a nested `supports-color`) is unverifiable by any non-destructive check (`npm ci` would wipe the shared `node_modules`). The durable record is the two pin lines (what AC1 greps) plus the installed 3.21.0/4.8.3 in `node_modules`; the next `npm install` by any lane regenerates the lock including them. | Commit the 5k-line regen (rejected: swamps the slice, entangles concurrent dep lanes). Hand-edit closure entries (rejected: no non-destructive verifier). |


## Acceptance criteria

- [ ] **AC1** — RTC client exists at the specified path with pinned dependencies. Pass bar: `test -d apps/web/src/lib/rtc` exits 0, `rg -F '"mediasoup-client": "=3.21.0"' apps/web/package.json` exits 0, `rg -F '"socket.io-client": "=4.8.3"' apps/web/package.json` exits 0. Note: directory existence alone is green pre-work on DR files — the implementation must also present Device/Transport/E2EE modules under `apps/web/src/lib/rtc/` (expected module paths `apps/web/src/lib/rtc/device.ts`, `apps/web/src/lib/rtc/transport.ts`, `apps/web/src/lib/rtc/e2ee.ts` — inventory only, not a prescribed implementation) before the close.
- [ ] **AC2** — Frames encrypted before SRTP on send, decrypted after SRTP on receive. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='rtc.*e2ee'` exits 0 and its output contains the exact literals `OUTBOUND_APPLIED` (outbound transform applied) and `INBOUND_INVERTED` (inbound inverse applied). _(Command corrected 2026-10-07, decision-log row 3.)_
- [ ] **AC3** — Client keys ephemeral per session; no production L1 key module reachable. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='rtc.*interim'` exits 0 and `rg -F '@csprng/crypto/l1' apps/web/src/lib/rtc/` exits 1. _(Command corrected 2026-10-07.)_
- [ ] **AC4** — SFU relays ciphertext; holds no L1 content key. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='rtc.*sfu-observer'` exits 0 and its output contains the exact literals `SFU_BODY_CIPHERTEXT` (SFU-observed payload body is ciphertext) and `KID_HEADER_READABLE` (cleartext `kid` header remains readable). _(Command corrected 2026-10-07.)_

## Verification

Implementer (frontend-dev, 2026-10-16) — RED pre-work then GREEN slice:

RED (fail-closed, before any implementation change):
- `test -d apps/web/src/lib/rtc` → exit 0 (DR files pre-exist; inventory note
  applies — `device.ts`/`transport.ts`/`e2ee.ts` absent).
- `rg -F '"mediasoup-client": "=3.21.0"' apps/web/package.json` → exit 1.
- `rg -F '"socket.io-client": "=4.8.3"' apps/web/package.json` → exit 1.
- `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='rtc.*e2ee'`
  → exit 1 (`No tests found`); same for `rtc.*interim` and
  `rtc.*sfu-observer` (all exit 1, `No tests found` — no vacuous pass).
- `rg -F '@csprng/crypto/l1' apps/web/src/lib/rtc/` → exit 1 (green
  pre-work, fail-closed anchor for AC3).

GREEN (after the slice):
- `rg -F '"mediasoup-client": "=3.21.0"' apps/web/package.json` → exit 0;
  `rg -F '"socket.io-client": "=4.8.3"' apps/web/package.json` → exit 0
  (installed: mediasoup-client 3.21.0 ISC, socket.io-client 4.8.3 MIT;
  `npm install` exit 0; `package-lock.json` deliberately left at HEAD per
  the 2026-10-16 decision-log row — HEAD lock is already stale for 9
  pre-existing web deps and any regen churns 5k+ lines).
- `rtc.*e2ee` → exit 0, 3/3 pass, output contains `OUTBOUND_APPLIED` +
  `INBOUND_INVERTED`.
- `rtc.*interim` → exit 0, 4/4 pass (source-hygiene + distinct-keys +
  dispose-zeroizes).
- `rtc.*sfu-observer` → exit 0, 3/3 pass, output contains
  `SFU_BODY_CIPHERTEXT` + `KID_HEADER_READABLE`.
- Full `rtc.*` gate → exit 0, 15/15 suites, 58/58 tests (10 pre-existing DR
  suites untouched and green + 5 new suites).
- `rg -F '@csprng/crypto/l1' apps/web/src/lib/rtc/` → exit 1 (still clean).
- `bash scripts/ci/rtc-interim-deny.sh` → exit 0 (`RESULT: clean`).
- `npx eslint` on the 8 new files → clean. Full `nx run @csprng/web:lint`
  exits 1 on FOREIGN pre-existing findings only (28 errors in gitignored /
  untracked wasm-bindgen output `apps/web/pkg/*`, `apps/web/public/pkg/*`
  plus warnings in other lanes' specs); zero findings in this slice's files.
  Untouched per explicit-pathspec rule; disclosed for QA.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-14 | frontend-lead | Promotion verdict: `Status` draft-to-open on pre-flight pass-3 double ACCEPT | frontend-qa ACCEPT (bars closure on empirical exit-1 evidence: three rtc bars exit 1 `No tests found`, fail-closed, no vacuous pass) plus architect ACCEPT (scope confirm-no-change vs ADR-022a); fix SHAs `d05f11dc` plus `71741602`. Dispatch still gated downstream on [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) accepted plus [TKT-207c](TKT-207c-signal-socketio.md) done (not this ticket's defect). |

## Risks / open questions

- `G-INTERIM-RTC-ENFORCEMENT` must be green before any RTC web source is admitted.
- The interim allowlist governs every RTC-reachable import and env lookup.


