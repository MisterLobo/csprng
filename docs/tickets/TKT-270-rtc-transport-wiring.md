<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: RTC producer/consumer transport wired on signaling path (real mediasoup, not stubs)

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, frontend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: Supervisor; implementer: backend-dev (signal), frontend-dev (web) (both pending); testing: frontend-testing + backend-testing (pending); QA: backend-qa/fronted-qa (pending); doc-integrity: devops-qa (pending); closer: backend-lead (pending)
- **Created:** 2026-10-16
- **Linked sessions:** docs/sessions/2026-10-16.md

## Goal

Wire the actual mediasoup WebRtcTransport produce/consume path between
the Signal runtime and the Web surface, so Joining creates a real producer
and peer remote tracks flow; replace InlineNativeTransport and empty capabilities.

## Background

Surface UI (TKT-207h) only consumes the 207e seam with stubs, and the
signal ends open. The missing contract is transport creation + producer/consumer.

Minimal useful scope now:
1. `create-webrtc-transport`: Signal receives peer/room context; creates
   WebRtcTransport via `room.router.create_webrtc_transport(...)`; returns
   `{transportId, iceParameters, iceCandidates, dtlsParameters,
   sctpParameters}`. Auth-gated and map-scoped.
 2. Server emits `newProducer(consumerId, producerId)` and `consumer`
    event packets.
3. Client `lib/rtc/transport.ts` gets `NativeTransportFactory` producing
   a mediasoup-client `WebRtcTransport` from those params; maps producer emit.
4. Surface route attaches user tracks after connect and stop() on leave.
5. No local stubbing-only acceptance: markers remain green, plus cargo
   clippy/typecheck and tsc.

## Scope

In scope:
- endpoint handlers (new: create-webrtc-transport, produce, consume,
  new-producer)
- web transport factory consumed by surfaces (replace InlineNativeTransport)
- hygiene/lint/static build
- tests for mediasoup transport path with stubbed peerconnection

Out of scope (explicitly):
- Core ticket issuance (still deferred)
- Full TURN production lifecycle (TKT-207a)
- Live venue loop (TKT-207g)

## Plan
- backend-work (backend-dev or backend-lead mapping)
- frontend-work
- gates (clippy/tsc/jest)
- close via this ticket by TL after AC ticks.

## Implementation details

- **Signal server:** new endpoint handlers `create-webrtc-transport`, `produce`, `consume`, `new-producer` on the existing Signal runtime; auth-gated and map-scoped per house-rules.
- **Web client:** `lib/rtc/transport.ts` gains `NativeTransportFactory` producing a mediasoup-client `WebRtcTransport` from server-returned parameters; replaces `InlineNativeTransport`.
- **Surface:** route attaches user tracks after connect and stops on leave; no local stubbing-only acceptance.
- **Tests:** mediasoup transport path with stubbed peerconnection; markers remain green plus cargo clippy/typecheck and tsc.

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
|------|----------|-----------|----------------------|
| 2026-10-16 | Ticket cut and dispatch aimed for a true mediasoup surface, not rename/alias work | Previous patches left media path proof off; user explicitly wants wiring. | Leave as documentation/handoff only (rejected, not truthful). |

## Acceptance criteria

- [ ] **AC1** create-webrtc-transport backend handler compiles and unit-tested against the 207b Sfu core primitives (map-scoped, auth gated).
- [ ] **AC2** transport/connect server handlers accept/emit and web client constructs a mediasoup `WebRtcTransport` from returned parameters (`RtcTransport` states connected; marker emits).
- [ ] **AC3** produce/consume server events handlers registered; client attaches tracks and receives remote track event.
- [ ] **AC4** static gates green: `cargo clippy` report; frontend `npm run tsc` scoped to files touched; jest tests green/no regressions.
- [ ] **AC5** No live venue needed for AC bars; live loop still handled by 207g + producer proving later.

## Verification

- `cargo clippy` clean on touched Rust crates
- `npm run tsc` scoped to touched frontend files, no errors
- Jest tests green / no regressions on touched suites
- All static gates green (doc-integrity, scope-clarity, audit-placeholder)

## Risks / open questions
- The surface cannot get a real peerconnection in jsdom; use guarded factory
- `Sfu` transport creation API availability not verified (see 207b)
- This may balloon; freeze to authz-safe stub-ack if primary API mismatched and document why.

## Audit

| Date | Verdict | Evidence | Commit |
|------|---------|----------|--------|
| 2026-10-16 | — | Ticket cut; no QA run yet | — |
