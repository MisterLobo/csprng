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


## Acceptance criteria

- [ ] **AC1** — RTC client exists at the specified path with pinned dependencies. Pass bar: `test -d apps/web/src/lib/rtc` exits 0, `rg -F '"mediasoup-client": "=3.21.0"' apps/web/package.json` exits 0, `rg -F '"socket.io-client": "=4.8.3"' apps/web/package.json` exits 0. Note: directory existence alone is green pre-work on DR files — the implementation must also present Device/Transport/E2EE modules under `apps/web/src/lib/rtc/` (expected module paths `apps/web/src/lib/rtc/device.ts`, `apps/web/src/lib/rtc/transport.ts`, `apps/web/src/lib/rtc/e2ee.ts` — inventory only, not a prescribed implementation) before the close.
- [ ] **AC2** — Frames encrypted before SRTP on send, decrypted after SRTP on receive. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='rtc.*e2ee'` exits 0 and its output contains the exact literals `OUTBOUND_APPLIED` (outbound transform applied) and `INBOUND_INVERTED` (inbound inverse applied). _(Command corrected 2026-10-07, decision-log row 3.)_
- [ ] **AC3** — Client keys ephemeral per session; no production L1 key module reachable. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='rtc.*interim'` exits 0 and `rg -F '@csprng/crypto/l1' apps/web/src/lib/rtc/` exits 1. _(Command corrected 2026-10-07.)_
- [ ] **AC4** — SFU relays ciphertext; holds no L1 content key. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='rtc.*sfu-observer'` exits 0 and its output contains the exact literals `SFU_BODY_CIPHERTEXT` (SFU-observed payload body is ciphertext) and `KID_HEADER_READABLE` (cleartext `kid` header remains readable). _(Command corrected 2026-10-07.)_

## Verification

<To be filled by implementer>

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-14 | frontend-lead | Promotion verdict: `Status` draft-to-open on pre-flight pass-3 double ACCEPT | frontend-qa ACCEPT (bars closure on empirical exit-1 evidence: three rtc bars exit 1 `No tests found`, fail-closed, no vacuous pass) plus architect ACCEPT (scope confirm-no-change vs ADR-022a); fix SHAs `d05f11dc` plus `71741602`. Dispatch still gated downstream on [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) accepted plus [TKT-207c](TKT-207c-signal-socketio.md) done (not this ticket's defect). |

## Risks / open questions

- `G-INTERIM-RTC-ENFORCEMENT` must be green before any RTC web source is admitted.
- The interim allowlist governs every RTC-reachable import and env lookup.


