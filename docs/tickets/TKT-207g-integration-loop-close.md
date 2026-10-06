# Ticket: Integration — end-to-end signaling, multi-pod adapter, loop close

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, devops, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter (pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207b](TKT-207b-signal-sfu-core.md), [TKT-207c](TKT-207c-signal-socketio.md), [TKT-207d](TKT-207d-signal-rtc-grpc-turn.md), [TKT-207e](TKT-207e-web-client.md), [TKT-207f](TKT-207f-temporal-infrastructure.md)

## Goal

A 1-1 live session connects end to end on a real venue: Temporal creates a room, the signal runtime brings up a mediasoup Worker/Router, a browser joins via socket.io with a single-use ticket, WebRtcTransports negotiate over ICE (direct or relayed by coturn), the client encrypts frames with Insertable Streams, media flows both ways, and teardown destroys the room and revokes the TURN credential. The multi-pod adapter mesh is proven with a two-pod signaling test.

## Background / context

ADR-022's acceptance criteria require a working loop (`ADR-022:322-328`). TKT-207 Phase G owns the loop close. This ticket is the integration proof that all slices work together. It depends on all other TKT-207x children closing first.

## Scope

- In scope:
  - End-to-end 1-1 session on a live venue (signal pod, coturn, ingress with affinity).
  - Media flows both ways; SFU-observed payload is ciphertext.
  - Teardown leaves no room, no Router, no TURN credential.
  - Multi-pod adapter mesh: two signal pods, cross-node signaling proven.
  - Reconnect behavior: pod reschedule, client reconnects, re-negotiates.
- Out of scope:
  - Individual slice implementation (TKT-207b–TKT-207f).
  - Production hardening H1–H12.
  - Large-group rooms.

## Plan

1. Provision the dev venue (signal pod, coturn, ingress).
2. Run a 1-1 end-to-end session; verify media flows both ways.
3. Verify SFU-observed payload is ciphertext.
4. Verify teardown leaves nothing behind.
5. Run a two-pod signaling test; verify cross-node adapter mesh.
6. Simulate pod reschedule; verify client reconnect + re-negotiate.
7. QA gate: e2e test suite green.
8. Lead close-out.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Cut as TKT-207g child of TKT-207 | User directive 2026-10-07. Integration is the proof that all slices work together; it has its own e2e test suite and venue requirements. | Keeping integration inside TKT-207 Phase G (rejected: not independently landable; depends on all other children). |

## Acceptance criteria

- [ ] **AC1** — 1-1 session connects on a live venue; media flows both ways. Pass bar: `npx nx run web-e2e:test --testPathPattern='rtc-session' --skip-nx-cache` exits 0 and its output shows two peers connected to one `router_id` with inbound and outbound RTP counters non-zero on both.
- [ ] **AC2** — Teardown leaves nothing behind. Pass bar: the same e2e run exits 0 and its output shows zero rooms in `RoomStatus` for the destroyed room, the TURN credential rejected, and no orphaned `Worker`.
- [ ] **AC3** — Multi-pod adapter mesh: two signal pods, cross-node signaling proven. Pass bar: `cargo test -p signal --test rtc_adapter_mesh -- --nocapture` exits 0 and its output shows a socket on pod A receiving a broadcast from pod B via the adapter.
- [ ] **AC4** — Reconnect behavior: pod reschedule, client reconnects, re-negotiates. Pass bar: `npx nx run web-e2e:test --testPathPattern='rtc-reconnect' --skip-nx-cache` exits 0 and its output shows the client reconnecting to a different pod and re-negotiating media.

## Verification

<To be filled by implementer>

## Audit (QA result + close-out)

<To be filled by QA>

## Risks / open questions

- Venue must be reachable; if not, record not-run with the exact missing path and stop.
- Multi-pod failover is unproven at MVP; this ticket proves it.
- The first multi-pod incident will likely be a signaling/media interaction bug (TKT-170 risk note).
