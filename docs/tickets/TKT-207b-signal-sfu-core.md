# Ticket: Signal runtime — SFU core (mediasoup Worker/Router/Transport, room→router map)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, architecture
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: unnamed agent (`aff8e427`, its session section names no agent); author/cutter: backend-lead (2026-10-07 reconciliation); implementer: backend-dev (pending, Rust); testing: backend-testing (pending); QA: backend-qa (pending); doc-integrity: devops-qa (pending); closer: backend-lead (pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207a](TKT-207a-precode-gates.md) — pre-code gates must clear first

## Goal

The signal runtime spawns mediasoup `Worker`s under a bounded count, creates one `Router` per room, maintains the server-authoritative room→router map, and manages `WebRtcTransport` lifecycle with ephemeral DTLS certs. Every publish/consume is authorized against the map; socket.io room membership alone grants nothing.

## Background / context

ADR-022 D1 selects mediasoup-rust as the SFU (`ADR-022:43-60`). D3 establishes one Router per room with the room→router map as the isolation boundary (`ADR-022:197-213`). This ticket implements the SFU core on the signal runtime. It depends on TKT-207a (pre-code gates) clearing first — no RTC code is admitted before `G-RTC-LICENSE-ROWS` and `G-INTERIM-RTC-ENFORCEMENT` are green.

**Rust QA constraint (cited from [TKT-207 decision-log row 5](TKT-207-live-session-connect.md#decision-log-reasoning-required), carried 2026-10-07):** this lane's QA gate is `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings` and `cargo fmt -p signal -- --check` — not the Go gate (`go test -coverprofile`, `go vet`) written in `AGENTS.md`, which cannot run against a Rust crate. Coverage is recorded **`verify`-not-run** unless a coverage tool is installed (`cargo-llvm-cov` and `cargo-tarpaulin` were absent as of 2026-10-03); installing one is a license-first adoption decision ([license-policy.md](../architecture/license-policy.md)), never a side effect of this ticket. The doc-integrity gate (`node scripts/gate-doc-integrity.mjs`, devops-qa) stays the final gate.

## Scope

- In scope:
  - `mediasoup` as an exact `=` pin in `apps/signal/Cargo.toml`. `=0.27.0` is the ADR default ([ADR-022:70](../adr/ADR-022-webrtc-sfu-signaling.md#L70)); the `0.28.x` line **must be re-verified at implementation** ([ADR-022:70](../adr/ADR-022-webrtc-sfu-signaling.md#L70), version policy at [ADR-022:60](../adr/ADR-022-webrtc-sfu-signaling.md#L60)) and the chosen pin recorded with its evidence in a decision-log row whose decision cell begins `PIN(mediasoup): =<version>` (AC8). _(Restored 2026-10-07 — decision-log row 2.)_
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
  - Proto reconciliation (TKT-207 parent). _2026-10-07: now [TKT-207d](TKT-207d-signal-rtc-grpc-turn.md) AC7–AC16 (parent decision-log row 12)._

## Plan

1. Re-verify the `0.28.x` mediasoup line against `=0.27.0` (crates.io versions, license metadata, C++ toolchain needs); append the `PIN(mediasoup):` decision row with evidence; add that exact pin to `apps/signal/Cargo.toml`; verify the pin builds.
2. Implement `Worker` spawn with bounded count.
3. Implement `Router` per room + room→router map.
4. Implement `WebRtcTransport` lifecycle with ephemeral DTLS certs.
5. Implement map-scoped authorization on publish/consume.
6. QA gate: `cargo build`, `cargo test`, `cargo clippy`, `cargo fmt` (Rust QA constraint above); coverage `verify`-not-run.
7. Lead close-out; append the handoff line(s) to the [parent Handoff log](TKT-207-live-session-connect.md) in the same commit as the last checked box (next: TKT-207c ∥ TKT-207d).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Cut as TKT-207b child of TKT-207 | User directive 2026-10-07: decompose the monolithic TKT-207 into independently-landable children. SFU core is the foundation all other signal-runtime slices build on. | Keeping SFU core inside TKT-207 Phase B (rejected: not independently landable; signaling and gRPC depend on it). |
| 2026-10-07 | **Restore the mediasoup `0.28.x` re-verification branch** (parent old AC13): AC1 is amended from a hard `=0.27.0` grep to "an exact `=` pin exists", the build moves to its own AC7, and new AC8 requires the Cargo pin to equal the version named in a `PIN(mediasoup):` decision row carrying the re-verification evidence. | The decomposition dropped the ADR's own instruction to re-verify against 0.28.x (ADR-022:70; the parent cited the version policy at :60). A hard `=0.27.0` bar would make the ADR-sanctioned outcome (choosing 0.28.x) fail the AC. The parent's old wording expressed the branch with an "or", which breaks AC STANDARD rule 1; a pin-equals-recorded-row check expresses both branches as one outcome and cannot pass vacuously (empty pin aborts on `test -n`; the row regex needs a literal row prefix that no other line in this file carries). | (a) Keep `=0.27.0` hard-coded. Rejected: forbids the re-verification outcome the ADR requires. (b) Restore the parent's "or" bar verbatim. Rejected: compound pass bar. (c) Drop the pin check and rely on `cargo build`. Rejected: an unpinned or caret dependency builds fine and violates the ADR exact-pin policy (ADR-022:123). |
| 2026-10-07 | **Ownership filled; Rust QA constraint cited; Risks re-pointed to gate names.** | Parent decision-log rows 5 and 14: the lifecycle list was `(pending)` for every role, and nothing told the QA lane that the Go gate does not apply here. Risks cited `TKT-207a AC6`; TKT-207a is being edited concurrently by the security lane and its numbering may move, so the gate name is the stable reference. | Leaving the Go QA gate implied. Rejected: `go vet` against a Rust crate is not a bar. |

## Acceptance criteria

- [ ] **AC1** — `mediasoup` is an exact `=` pin in the signal crate. Pass bar: `rg 'mediasoup = "=[0-9]+\.[0-9]+\.[0-9]+"' apps/signal/Cargo.toml` exits 0. _(Amended 2026-10-07, decision-log row 2: was a hard `=0.27.0` grep plus `cargo build`; the build is now AC7.)_
- [ ] **AC2** — Static analysis and formatting clean. Pass bar: `cargo clippy -p signal --all-targets -- -D warnings` exits 0 and `cargo fmt -p signal -- --check` exits 0.
- [ ] **AC3** — `Worker`s spawn under a bounded count and the bound is enforced. Pass bar: `cargo test -p signal --test rtc_worker -- --nocapture` exits 0 and its output shows the configured count spawned and an over-cap request refused.
- [ ] **AC4** — One `Router` per room; unmapped `router_id` yields no Router handle. Pass bar: `cargo test -p signal --test rtc_room_map -- --nocapture` exits 0 and its output shows the unmapped-id request refused.
- [ ] **AC5** — `WebRtcTransport`s carry ephemeral DTLS certs that differ across creates. Pass bar: `cargo test -p signal --test rtc_transport -- --nocapture` exits 0 and its output shows two different DTLS fingerprints.
- [ ] **AC6** — Every publish/consume authorized against room→router map; cross-room consume rejected. Pass bar: `cargo test -p signal --test rtc_authorize -- --nocapture` exits 0 and its output shows a cross-room consume rejected.
- [ ] **AC7** — The signal runtime builds with the pinned crate. Pass bar: `cargo build -p signal` exits 0.
- [ ] **AC8** — The Cargo pin equals the version recorded, with its `0.28.x` re-verification evidence, in this ticket's `PIN(mediasoup):` decision row. Pass bar: `v=$(rg -o -m1 -r '$1' 'mediasoup = "=([0-9]+\.[0-9]+\.[0-9]+)"' apps/signal/Cargo.toml) && test -n "$v" && rg -F "| PIN(mediasoup): =$v " docs/tickets/TKT-207b-signal-sfu-core.md` exits 0 (run in `bash`; exits 1 while no pin or no matching row exists).

## Verification

<To be filled by implementer>

## Audit (QA result + close-out)

<To be filled by QA>

## Risks / open questions

- `mediasoup` pulls a C++ toolchain; the base image must be bumped first (TKT-207a `G-SIGNAL-BASE-IMAGE`).
- MSRV floor is 1.94.0 (socketioxide); local toolchain is 1.94.0 so local builds pass.
