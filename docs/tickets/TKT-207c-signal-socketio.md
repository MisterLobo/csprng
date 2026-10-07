# Ticket: Signal runtime — socket.io signaling (socketioxide, ticket auth, offer/answer, ICE)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: unnamed agent (`aff8e427`, its session section names no agent); author/cutter: backend-lead (2026-10-07 reconciliation); implementer: backend-dev (pending, Rust); auth review: backend-auth (pending); security review: security (pending); testing: backend-testing (pending); QA: backend-qa (pending); doc-integrity: devops-qa (pending); closer: backend-lead (pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207a](TKT-207a-precode-gates.md), [TKT-207b](TKT-207b-signal-sfu-core.md)

## Goal

The signal runtime serves a socket.io v5 endpoint on its axum stack. Clients connect with a single-use join ticket in the `auth` payload (never a URL). The server validates the ticket, enforces single-use via a consumed-`jti` cache, fails closed on `Origin` allowlist, and exchanges SDP offer/answer and ICE candidates with ack-based idempotence.

## Background / context

ADR-022 D2 adopts socket.io signaling via `socketioxide =0.18.7` on axum (`ADR-022:128-196`). The join ticket is single-use, short-TTL, bound to `(tenant, room, peer)` with a unique `jti`. Auth is verified locally via cached Core JWKS — no per-connect Core round-trip. This ticket implements the signaling plane. It depends on TKT-207a (pre-code gates, especially `G-SIGNAL-AUTH-PROVENANCE` and `G-INTERIM-RTC-ENFORCEMENT`) and TKT-207b (SFU core — a signaling handler needs a Router to talk to).

**Rust QA constraint (cited from [TKT-207 decision-log row 5](TKT-207-live-session-connect.md#decision-log-reasoning-required), carried 2026-10-07):** this lane's QA gate is `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings` and `cargo fmt -p signal -- --check` — not the Go gate (`go test -coverprofile`, `go vet`) written in `AGENTS.md`, which cannot run against a Rust crate. Coverage is recorded **`verify`-not-run** unless a coverage tool is installed (`cargo-llvm-cov` and `cargo-tarpaulin` were absent as of 2026-10-03); installing one is a license-first adoption decision ([license-policy.md](../architecture/license-policy.md)), never a side effect of this ticket. The doc-integrity gate (`node scripts/gate-doc-integrity.mjs`, devops-qa) stays the final gate.

## Scope

- In scope:
  - `socketioxide = "=0.18.7"` + `socketioxide-redis = "=0.4.3"` in `apps/signal/Cargo.toml`.
  - socket.io v5 endpoint on the signal runtime's axum stack (`apps/signal/src/app.rs` `after_routes` is the seam).
  - Single-use join ticket in `auth` only; no credential in any URL.
  - Consumed-`jti` cache with cross-pod replay denial via the Redis/Valkey adapter.
  - Fail-closed `Origin` allowlist.
  - Ack-based idempotent offer/answer; ICE trickle both directions.
  - D2 logging discipline: no SDP blobs, ICE candidate IPs, SRTP keys, DTLS fingerprints, or TURN credentials in logs.
- Out of scope:
  - SFU core (TKT-207b).
  - `Rtc` gRPC service (TKT-207d).
  - TURN/coturn integration (TKT-207d).
  - Client-side code (TKT-207e).
  - Multi-pod adapter mesh (TKT-207f). _2026-10-07: withdrawn from TKT-207f and deferred to the prod-hardening (H1) follow-up — see [TKT-207 Handoffs](TKT-207-live-session-connect.md#handoffs-named-with-owners--never-inside-an-ac-box) and decision-log row 2 below._

## Plan

1. Add `socketioxide` + `socketioxide-redis` to `apps/signal/Cargo.toml`.
2. Mount socketioxide layer on the axum stack.
3. Implement ticket validation in `auth` (single-use, `jti` cache, `Origin` allowlist).
4. Implement ack-based offer/answer handlers (idempotent).
5. Implement ICE trickle both directions.
6. Enforce D2 logging discipline.
7. QA gate: `cargo build`, `cargo test`, `cargo clippy`, `cargo fmt` (Rust QA constraint above); coverage `verify`-not-run.
8. Lead close-out; append the handoff line to the [parent Handoff log](TKT-207-live-session-connect.md) in the same commit as the last checked box (next: TKT-207e, once TKT-207d is also `done`).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Cut as TKT-207c child of TKT-207 | User directive 2026-10-07. Signaling is a distinct concern from SFU core and gRPC; it has its own auth, ticket, and ICE logic. | Keeping signaling inside TKT-207 Phase C (rejected: not independently landable; depends on SFU core but has its own close bar). |
| 2026-10-07 | **The out-of-scope pointer "multi-pod adapter mesh (TKT-207f)" is re-pointed to the prod-hardening follow-up**; this ticket's scope is unchanged. | Parent decision-log row 11 withdrew the adapter mesh from TKT-207f (its AC7 had an "or" bar and the mesh is H1-class, contradicting the parent Out-of-scope and Risk R5). Leaving the pointer would name a ticket that no longer carries the work. The `socketioxide-redis` crate pin and the consumed-`jti` cache remain in scope here because single-use replay denial (AC3) is a security property needed even at one replica. | Pulling the mesh into this ticket. Rejected: the MVP venue is single-replica, so there is nothing to prove a mesh on (parent row 11). |
| 2026-10-07 | **Ownership filled (backend-auth and security as reviewers) and the Rust QA constraint cited.** | Parent rows 5 and 14. `G-SIGNAL-AUTH-PROVENANCE` is backend-auth accountable and security approving (ADR-022:363), so the ticket-auth code this child admits needs those two lanes named in its lifecycle, not only in the gate. | Naming only backend-lead. Rejected: the auth bounds this code consumes are owned elsewhere; review must be traceable on this ticket. |

## Acceptance criteria

- [ ] **AC1** — socket.io endpoint answers protocol v5 on the signal runtime's axum stack. Pass bar: `cargo test -p signal --test rtc_signaling_endpoint -- --nocapture` exits 0 and its output shows an Engine.IO polling handshake upgrading to WebSocket.
- [ ] **AC2** — Join ticket travels in `auth` only; no credential in any URL. Pass bar: `cargo test -p signal --test rtc_signaling_auth -- --nocapture` exits 0 and its output shows an `auth`-carried ticket accepted; `rg -n '(token|ticket)=%' apps/signal/src/rtc/` exits 1.
- [ ] **AC3** — Ticket is single-use; replayed `jti` refused. Pass bar: `cargo test -p signal --test rtc_ticket_replay -- --nocapture` exits 0 and its output shows the second use refused with `connect_error`.
- [ ] **AC4** — `Origin` allowlist fails closed. Pass bar: `cargo test -p signal --test rtc_origin -- --nocapture` exits 0 and its output shows both missing and non-allowlisted `Origin` dropped.
- [ ] **AC5** — Offer/answer converges by ack-with-timeout; handlers idempotent. Pass bar: `cargo test -p signal --test rtc_offer_answer -- --nocapture` exits 0 and its output shows duplicated offer replacing and duplicated join returning same `router_id`.
- [ ] **AC6** — ICE candidates trickle both directions; no forbidden field logged. Pass bar: `cargo test -p signal --test rtc_ice_trickle -- --nocapture` exits 0 and its captured log sink contains no SDP blob, candidate IP, `ice_ufrag`/password, DTLS fingerprint, or TURN credential.

## Verification

<To be filled by implementer>

## Audit (QA result + close-out)

<To be filled by QA>

## Risks / open questions

- `G-SIGNAL-AUTH-PROVENANCE` must record numeric bounds before this ticket's auth code is admitted.
- Valkey interop for the adapter needs live proof at implementation (`verify` per `ADR-22:186`).
