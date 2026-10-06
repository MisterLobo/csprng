# Ticket: Signal runtime — Rtc gRPC service + TURN integration (CreateRoom/DestroyRoom, coturn credentials)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter (pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207a](TKT-207a-precode-gates.md), [TKT-207b](TKT-207b-signal-sfu-core.md)

## Goal

The signal runtime serves the `Rtc` gRPC service (`CreateRoom`, `DestroyRoom`, `RoomStatus`, `HealthCheck`) on its tonic server. `CreateRoom` returns a `router_id` and TURN tuple; `DestroyRoom` revokes the TURN credential. Room state is stored in Valkey with TTL. TURN credentials are minted per-session via HMAC from the room JWT `jti` + L3 platform key.

## Background / context

ADR-022 D5 selects coturn with per-session HMAC credentials (`ADR-022:238-263`). D6 establishes Temporal driving lifecycle via the `Rtc` gRPC service (`ADR-022:264-279`). D7 defines the proto contract (`ADR-022:280-297`). This ticket implements the gRPC service and TURN credential minting. It depends on TKT-207a (pre-code gates, especially `G-TURN-LIFECYCLE` and `G-COTURN-IMAGE`) and TKT-207b (SFU core — `CreateRoom` creates a Router).

## Scope

- In scope:
  - `Rtc` tonic service registered beside existing services (`apps/signal/src/grpc.rs` `build_grpc_services` is the seam).
  - `CreateRoom` returns `router_id` + TURN tuple (`turn_username`, `turn_credential`, `turn_ttl_seconds`).
  - `DestroyRoom` performs TURN revocation (not just map deletion).
  - `RoomStatus` and `HealthCheck` RPCs.
  - Room state in Valkey with TTL = room lifetime + grace.
  - TURN credential minting: HMAC-SHA256 from room JWT `jti` + L3 platform key, with `use-auth-secret` / `static-auth-secret` compatibility.
  - `rtc.proto` wired into `apps/signal/build.rs`.
- Out of scope:
  - SFU core (TKT-207b).
  - socket.io signaling (TKT-207c).
  - Client-side code (TKT-207e).
  - Temporal workflow code (TKT-207f).
  - coturn k8s manifest (TKT-207f).

## Plan

1. Wire `rtc.proto` into `apps/signal/build.rs`.
2. Implement `CreateRoom` RPC (returns `router_id` + TURN tuple).
3. Implement `DestroyRoom` RPC (revokes TURN credential).
4. Implement `RoomStatus` + `HealthCheck` RPCs.
5. Store room state in Valkey with TTL.
6. Implement TURN credential minting (HMAC-SHA256).
7. QA gate: `cargo test`, `cargo clippy`, `cargo fmt`.
8. Lead close-out.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Cut as TKT-207d child of TKT-207 | User directive 2026-10-07. The gRPC service and TURN integration are distinct from SFU core and signaling; they have their own proto, state, and credential logic. | Keeping gRPC+TURN inside TKT-207 Phase D (rejected: not independently landable; depends on SFU core but has its own close bar). |

## Acceptance criteria

- [ ] **AC1** — `rtc.proto` compiled by the signal runtime's canonical build. Pass bar: `rg -F 'rtc/v1/rtc.proto' apps/signal/build.rs` exits 0 and `rg -F 'rerun-if-changed' apps/signal/build.rs | rg -F 'rtc'` exits 0.
- [ ] **AC2** — All four RPCs served. Pass bar: `cargo test -p signal --test rtc_grpc -- --nocapture` exits 0 and its output shows `CreateRoom`, `DestroyRoom`, `RoomStatus`, `HealthCheck` each returning a response.
- [ ] **AC3** — `CreateRoom` returns `router_id` + TURN tuple; no PII beyond opaque ids. Pass bar: `cargo test -p signal --test rtc_grpc -- --nocapture` exits 0 and its output shows populated `router_id`/`turn_username`/`turn_credential`/`turn_ttl_seconds` plus a negative assertion on consumer email/display name.
- [ ] **AC4** — Room state in Valkey with TTL = room lifetime + grace. Pass bar: `CSPRNG_LIVE_VALKEY=1 VALKEY_TLS_CA=infrastructure/certs/dev-ca.crt cargo test -p signal --test rtc_room_state --features livevalkey -- --nocapture` exits 0 and its output shows a positive TTL.
- [ ] **AC5** — `DestroyRoom` performs TURN revocation, not just map deletion. Pass bar: `cargo test -p signal --test rtc_destroy_room -- --nocapture` exits 0 and its output shows a post-`DestroyRoom` TURN credential rejected.
- [ ] **AC6** — TURN credential minting uses HMAC-SHA256 with `use-auth-secret` compatibility. Pass bar: `cargo test -p signal --test rtc_turn_cred -- --nocapture` exits 0 and its output shows the minted username and credential accepted by coturn `turnutils_uclient`.

## Verification

<To be filled by implementer>

## Audit (QA result + close-out)

<To be filled by QA>

## Risks / open questions

- `G-TURN-LIFECYCLE` must record all five values before this ticket's TURN code is admitted.
- `G-COTURN-IMAGE` must resolve the digest before the coturn manifest exists.
- Valkey live interop needs a running venue; hermetic tests must be pasted if venue is unreachable.
