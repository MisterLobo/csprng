# Ticket: Signal runtime — SFU core (mediasoup Worker/Router/Transport, room→router map)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, architecture
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter (pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207a](TKT-207a-precode-gates.md) — pre-code gates must clear first

## Goal

The signal runtime spawns mediasoup `Worker`s under a bounded count, creates one `Router` per room, maintains the server-authoritative room→router map, and manages `WebRtcTransport` lifecycle with ephemeral DTLS certs. Every publish/consume is authorized against the map; socket.io room membership alone grants nothing.

## Background / context

ADR-022 D1 selects mediasoup-rust as the SFU (`ADR-022:43-60`). D3 establishes one Router per room with the room→router map as the isolation boundary (`ADR-022:197-213`). This ticket implements the SFU core on the signal runtime. It depends on TKT-207a (pre-code gates) clearing first — no RTC code is admitted before `G-RTC-LICENSE-ROWS` and `G-INTERIM-RTC-ENFORCEMENT` are green.

## Scope

- In scope:
  - `mediasoup = "=0.27.0"` pinned in `apps/signal/Cargo.toml` (re-verify 0.28.x at implementation per `ADR-022:60`).
  - `Worker` spawn behind a bounded count with enforcement.
  - One `Router` per room; the room→router map as the only path to a Router handle.
  - `WebRtcTransport` create/close with ephemeral DTLS certs.
  - Codec caps: Opus (audio) + VP8/H.264 (video).
  - Map-scoped authorization on every publish/consume.
- Out of scope:
  - socket.io signaling (TKT-207c).
  - `Rtc` gRPC service (TKT-207d).
  - TURN/coturn integration (TKT-207d).
  - Client-side code (TKT-207e).
  - Proto reconciliation (TKT-207 parent).

## Plan

1. Add `mediasoup = "=0.27.0"` to `apps/signal/Cargo.toml`; verify the pin builds.
2. Implement `Worker` spawn with bounded count.
3. Implement `Router` per room + room→router map.
4. Implement `WebRtcTransport` lifecycle with ephemeral DTLS certs.
5. Implement map-scoped authorization on publish/consume.
6. QA gate: `cargo test`, `cargo clippy`, `cargo fmt`.
7. Lead close-out.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Cut as TKT-207b child of TKT-207 | User directive 2026-10-07: decompose the monolithic TKT-207 into independently-landable children. SFU core is the foundation all other signal-runtime slices build on. | Keeping SFU core inside TKT-207 Phase B (rejected: not independently landable; signaling and gRPC depend on it). |

## Acceptance criteria

- [ ] **AC1** — `mediasoup` crate pinned and signal runtime builds. Pass bar: `cargo build -p signal` exits 0 and `rg -F 'mediasoup = "=0.27.0"' apps/signal/Cargo.toml` exits 0.
- [ ] **AC2** — Static analysis and formatting clean. Pass bar: `cargo clippy -p signal --all-targets -- -D warnings` exits 0 and `cargo fmt -p signal -- --check` exits 0.
- [ ] **AC3** — `Worker`s spawn under a bounded count and the bound is enforced. Pass bar: `cargo test -p signal --test rtc_worker -- --nocapture` exits 0 and its output shows the configured count spawned and an over-cap request refused.
- [ ] **AC4** — One `Router` per room; unmapped `router_id` yields no Router handle. Pass bar: `cargo test -p signal --test rtc_room_map -- --nocapture` exits 0 and its output shows the unmapped-id request refused.
- [ ] **AC5** — `WebRtcTransport`s carry ephemeral DTLS certs that differ across creates. Pass bar: `cargo test -p signal --test rtc_transport -- --nocapture` exits 0 and its output shows two different DTLS fingerprints.
- [ ] **AC6** — Every publish/consume authorized against room→router map; cross-room consume rejected. Pass bar: `cargo test -p signal --test rtc_authorize -- --nocapture` exits 0 and its output shows a cross-room consume rejected.

## Verification

<To be filled by implementer>

## Audit (QA result + close-out)

<To be filled by QA>

## Risks / open questions

- `mediasoup` pulls a C++ toolchain; the base image must be bumped first (TKT-207a AC6).
- MSRV floor is 1.94.0 (socketioxide); local toolchain is 1.94.0 so local builds pass.
