# Ticket: Web client — socket.io-client, mediasoup-client, Insertable Streams E2EE

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, security
- **Status:** draft
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** author/cutter (pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207a](TKT-207a-precode-gates.md), [TKT-207c](TKT-207c-signal-socketio.md), [TKT-207d](TKT-207d-signal-rtc-grpc-turn.md)

## Goal

The web client connects to the signal runtime's socket.io endpoint, negotiates media via mediasoup-client, and encrypts frames with Insertable Streams before SRTP so the SFU relays ciphertext and holds no L1 content key. Keys are ephemeral per session; no production L1 key module is reachable from RTC web source.

## Background / context

ADR-022 D4 establishes Insertable Streams for MVP E2EE (`ADR-022:215-237`). The client uses `socket.io-client =4.8.3` for signaling and `mediasoup-client =3.21.0` for media. This ticket implements the client-side RTC stack. It depends on TKT-207a (pre-code gates, especially `G-INTERIM-RTC-ENFORCEMENT`), TKT-207c (signaling server), and TKT-207d (gRPC service for room creation).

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
  - Server-side gRPC (TKT-207d).
  - SFrame migration (future).
  - Production L1 key provenance (out of MVP by construction).

## Plan

1. Add `mediasoup-client` + `socket.io-client` to `apps/web/package.json`.
2. Implement `apps/web/src/lib/rtc/` with Device/Transport lifecycle.
3. Implement Insertable Streams E2EE on send and receive.
4. Enforce ephemeral per-session keys; no production L1 key-module import.
5. QA gate: `npx nx run web:test`.
6. Lead close-out.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Cut as TKT-207e child of TKT-207 | User directive 2026-10-07. The web client is a distinct runtime (TypeScript) with its own dependencies, E2EE logic, and test suite. | Keeping client inside TKT-207 Phase F (rejected: not independently landable; different runtime, different lane). |

## Acceptance criteria

- [ ] **AC1** — RTC client exists at the specified path with pinned dependencies. Pass bar: `test -d apps/web/src/lib/rtc` exits 0, `rg -F '"mediasoup-client": "=3.21.0"' apps/web/package.json` exits 0, `rg -F '"socket.io-client": "=4.8.3"' apps/web/package.json` exits 0.
- [ ] **AC2** — Frames encrypted before SRTP on send, decrypted after SRTP on receive. Pass bar: `npx nx run web:test --testPathPattern='rtc.*e2ee' --skip-nx-cache` exits 0 and its output shows the transform applied on outbound and inverse on inbound.
- [ ] **AC3** — Client keys ephemeral per session; no production L1 key module reachable. Pass bar: `npx nx run web:test --testPathPattern='rtc.*interim' --skip-nx-cache` exits 0 and `rg -F '@csprng/crypto/l1' apps/web/src/lib/rtc/` exits 1.
- [ ] **AC4** — SFU relays ciphertext; holds no L1 content key. Pass bar: `npx nx run web:test --testPathPattern='rtc.*sfu-observer' --skip-nx-cache` exits 0 and its output shows the SFU-observed payload body is ciphertext while the cleartext `kid` header remains readable.

## Verification

<To be filled by implementer>

## Audit (QA result + close-out)

<To be filled by QA>

## Risks / open questions

- `G-INTERIM-RTC-ENFORCEMENT` must be green before any RTC web source is admitted.
- The interim allowlist governs every RTC-reachable import and env lookup.
