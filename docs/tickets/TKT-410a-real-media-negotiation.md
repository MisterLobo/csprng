<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-410a — Real media negotiation: replace the inline native transport with a device-driven media plane

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend, backend, booking
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-lead (QA and closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Parent:** [TKT-410](TKT-410-live-session-peer-discovery.md) (draft; this ticket is the named child of its R7 and Decision log)
- **Depends on:** [TKT-410](TKT-410-live-session-peer-discovery.md) — **must land first** (hard gate; see R6 and the `## Prerequisites` STOP LINE)
- **Depended on by:** none yet

## Goal

When the parent's real room membership and peer tiles land, the two browser clients in that room actually negotiate media: the `InlineNativeTransport` fake in both room pages is replaced by a mediasoup-client `Device` loaded from the `rtp_capabilities` carried in the Signal `join` ack, its send and receive transports are created from the server's `TransportParams`, DTLS connect and publish/subscribe are driven through the existing `clientmessage` handler, and SDP/ICE changes flow through the existing `offer`/`answer`/`ice` events. No credential, tenant-isolation, 401-envelope, join-ticket-signing, or Signal authorization behavior changes; the dev-only `get-router-caps` and `transport-connect` stub paths stay byte-identical except where the parent's join emit intersects them. Every proof is hermetic against a fake socket and a fake device factory — no live venue is required here, and the live composed proof stays with [TKT-207g](TKT-207g-integration-loop-close.md).

## Requirements

- **R1 — The client media plane is built from the server's Join-ack capabilities, not a local empty fallback.** The `Device` loaded on the join path receives the `rtp_capabilities` object from Signal's `ServerMessage::Join` (`endpoint.rs:715-729`, serialized `type: "join"`); the dev-only `EMPTY_CAPS` fallback in `requestRouterCaps` is not the source for the real join media path. Fail closed when the ack carries no `rtp_capabilities`. Supersedes: none.
- **R2 — Send and receive transports come from the loaded Device and the Join-ack transport parameters.** Both native transports are created by the device from `producer_transport` and `consumer_transport` (`endpoint.rs:726-727`), with the wire field names `transport_id`, `ice_parameters`, `ice_candidates`, `dtls_parameters`, `dtls_fingerprints` pinned at `endpoint.rs:251-263`. No locally invented transport id or parameter object. Supersedes: none.
- **R3 — DTLS connect, publish, and subscribe are driven through the single `clientmessage` event with the server's tagged contract.** The exact variants are `action: "connect_producer_transport"`, `"connect_consumer_transport"`, `"produce"`, `"consume"` with snake_case fields (`endpoint.rs:219-244`); the client consumes the `transport_connected`, `produce`, `consume`, and `error` acks (`endpoint.rs:306-331`). The client never calls the native transport's media methods directly and never bypasses the map-scoped `Authorizer` gates at `apps/signal/src/rtc/authorize.rs:252-263,337-348`. Supersedes: none.
- **R4 — Consume carries the loaded device's capabilities and a remote producer id only.** The `consume` message's `rtp_capabilities` operand comes from the loaded device and its `producer_id` from the peer's authoritative media fact; no client-chosen id is treated as authorized — the room-scoped cross-room refusal in `authorize_consume` (`authorize.rs:337-348`) stays unchanged. Supersedes: none.
- **R5 — SDP renegotiation and ICE trickle use the existing socket events byte-for-byte.** `offer` and `answer` carry `{ sdp: string }`, `ice` carries `{ candidate: string, sdp_m_line_index: u32, sdp_mid: string }` (`endpoint.rs:187-206`); the handlers at `endpoint.rs:481-549` and their idempotent/ack responses stay unchanged. Supersedes: none.
- **R6 — The parent lands first and the stub paths stay narrow.** This ticket consumes the parent's real `join` emit and authoritative `rtp_capabilities` availability; no implementation commit lands before [TKT-410](TKT-410-live-session-peer-discovery.md) has landed. The dev-only `get-router-caps` and `transport-connect` handlers (`endpoint.rs:551-609`, `apps/web/src/lib/rtc/transport.ts:157-184`) are out of scope except for the parent's join-order intersection; no stub ack shape or event name is changed. Supersedes: none.
- **R7 — The credential and tenant surface is byte-identical.** No change to the browser 401 envelope, join-ticket signing, `grpcAuthDenied`, gateway bearer forwarding, the `(tenant, room, peer)` binding, or Signal's authorizer gates; no credential or PII is emitted on the media plane. Supersedes: none.
- **R8 — Hermetic proof, clean toolchain, and A-floor review.** Every named fixture runs with a fake socket and fake device factory: no DB, port, pod, credential, service start, or live venue. `cd apps/web && bunx tsc --noEmit -p tsconfig.json` and the read-only doc-integrity gate are clean; a non-author team lead grades the delivered code on the seven criteria with `A` as the minimum pass bar and files the grade with per-criterion evidence in `## Audit`. Supersedes: none.

## Background / context

All `file:line` pins were read-only verified at cut HEAD `3f7796c7a` on 2026-11-27. The parent's pins were verified at `51be889c1` and the two pages, `transport.ts`, `device.ts`, and the Signal endpoint are clean in this tree.

- **What the parent proves.** [TKT-410](TKT-410-live-session-peer-discovery.md) R1 makes the browser emit `join` before `get-router-caps`, R2 admits the socket to a tenant-scoped room, R3/R4 broadcast `room:peers` with opaque aliases and populate `remoteParticipants`. Its Goal explicitly hands the media leg to this ticket under R7; its Scope lists `InlineNativeTransport` replacement and `produce`/`consume`/`offer`/`answer`/`ice` as owned by this child.
- **What is still fake today.** `apps/web/src/app/session/[roomId]/page.tsx:247-277` and `apps/web/src/app/conference/[roomId]/page.tsx:261-291` each define `InlineNativeTransport`, a stand-in that fires the `connect` handler once with empty DTLS parameters (`queueMicrotask`). The join path at `session/[roomId]/page.tsx:680-706` loads `RtcDevice` from `requestRouterCaps` (`:200-245`, whose `EMPTY_CAPS` fallback feeds the dev stub), then builds two `RtcTransport`s over `makeNative` (`:691-704`). `apps/web/src/lib/rtc/device.ts:29-43` already provides the injectable `DeviceLike` / `DeviceFactory` seam, so no new factory abstraction is needed.
- **What Signal already provides.** `ServerMessage::Join` (`endpoint.rs:291-305`) carries `router_id`, TURN fields, `producer_transport`, `consumer_transport`, and `rtp_capabilities`; the cap is read from the room router at `:715-719`. `handle_client_message` (`:750-835`) dispatches the four tagged `ClientMessage` variants through `Authorizer` (`authorize.rs:252-263`, `:273-281`, `:289-317`, `:327-348`). `offer`/`answer`/`ice` are registered at `:481-549`. These handlers are unchanged by this ticket; the client simply stops ignoring them.
- **Why a separate child.** One ticket, one lane, one close bar: the parent's close proves membership and tiles, this child's close proves media negotiation payloads. Making an AC depend on the parent's close would be a recursive ticket dependency, so the parent dependency is recorded in Scope/Prerequisites/Decision log as a named sequential handoff instead.

## Scope

- In scope:
  - Web session page: replace `InlineNativeTransport` (`session/[roomId]/page.tsx:247-277`) with transports created from the mediasoup-client `Device` loaded from the Join ack's `rtp_capabilities`; drive DTLS connect, produce, and consume over `clientmessage`.
  - Web conference page: the equivalent replacement of `InlineNativeTransport` (`conference/[roomId]/page.tsx:261-291`) and the same negotiation path.
  - Web socket emits: `offer`, `answer`, and `ice` payloads built from the pinned shapes in R5.
  - Hermetic fixtures: a named Jest spec with fake socket and fake device factory, plus static byte-identity pins for the untouched security surface and the read-only doc-integrity bar.
  - This ticket's Decision log, index row, and named parent dependency record.
- Out of scope / non-goals:
  - The credential/tenant surface: 401 envelope, join-ticket signing, `grpcAuthDenied`, gateway bearer forwarding, ADR-022b tenant key, schema, migrations, proto, or service restarts — all byte-identical.
  - Live venue runs, Tilt/K8s, port-forwards, credentials, and any test requiring a running signal pod. [TKT-207g](TKT-207g-integration-loop-close.md) remains the composed live proof.
  - The dev-only `get-router-caps` and `transport-connect` stub handlers and their ack shapes (`endpoint.rs:551-609`, `transport.ts:157-184`), except that the parent's join emit is allowed to change the order in which `get-router-caps` is requested.
  - Signal authorization logic, `Authorizer` gates, `ServerMessage` variants, `ClientMessage` variants, the `room:peers` / `room:state` contracts, and E2EE key ceremony — read-only consumed, byte-identical.
  - Mock or seeded media frames, fake remote tiles, and any client-side fabrication of a peer or a producer id.
- Interface boundaries (which half is whose):
  - Parent [TKT-410](TKT-410-live-session-peer-discovery.md)'s `join` emit, `room:peers` listener, and `remoteParticipants` — **read-only consumed**: this ticket does not re-cut those edits or change the peer payload; it only replaces the media transport implementation that runs after join.
  - Signal `ServerMessage::Join` and `TransportParams` (`endpoint.rs:251-263,291-305`) — **read-only consumed**: this ticket is the client half that parses and uses the fields; Signal's construction of them is unchanged.
  - `ClientMessage` tagged contract (`endpoint.rs:219-244`) and `handle_client_message` + `Authorizer` (`endpoint.rs:750-835`, `authorize.rs:252-263,337-348`) — **read-only consumed**: this ticket emits the exact wire shapes; no server handler, gate, or ack shape is edited.
  - `offer`/`answer`/`ice` handlers (`endpoint.rs:481-549`) — **read-only consumed**: this ticket emits the pinned payloads and does not touch the idempotence or ack logic.
  - `RtcDevice` / `DeviceFactory` / `DeviceLike` (`apps/web/src/lib/rtc/device.ts:29-86`) and `RtcTransport` / `SignalingSocket` (`apps/web/src/lib/rtc/transport.ts:50-184`) — **reused, not redesigned**: the child wires the existing seams to the Join ack; it does not add a second device or transport abstraction.
  - `get-router-caps` / `transport-connect` stubs — **parent's half at the join-order intersection, otherwise byte-identical**: this ticket does not change their payloads or ack handling.
  - [TKT-207g](TKT-207g-integration-loop-close.md) — **named downstream live proof**: this ticket supplies hermetic bars only; no AC depends on that venue.

## Implementation details

- **Join-ack source (pinned).** The real join media path reads `rtp_capabilities` from the `type: "join"` ack (`endpoint.rs:721-729`) and fails closed when it is absent or empty. `EMPTY_CAPS` in `requestRouterCaps` (`session/[roomId]/page.tsx:237-239`) remains only the dev stub fallback; it is not passed to the real `Device.load`. The device is loaded through the existing `RtcDevice` (`device.ts:52-86`) with the injected `d.deviceFactory`.
- **Transport creation (pinned).** Send transport is created from the Join ack's `producer_transport`, receive transport from `consumer_transport`; both objects carry exactly `transport_id`, `ice_parameters`, `ice_candidates`, `dtls_parameters`, `dtls_fingerprints` (`endpoint.rs:251-263`). The native transport ids used on the wire are those server ids, never `callscreen-send` / `callscreen-recv`.
- **`clientmessage` wire contract (pinned).** One emit per primitive, payload tagged with `action` in snake_case (`endpoint.rs:219-244`): `{ action: "connect_producer_transport", transport_id, dtls_parameters }`, `{ action: "connect_consumer_transport", transport_id, dtls_parameters }`, `{ action: "produce", transport_id, kind, rtp_parameters }`, `{ action: "consume", transport_id, producer_id, rtp_capabilities }`. Client switches on the ack's `type` tag: `transport_connected`, `produce`, `consume`, `error` (`endpoint.rs:306-331`), and treats `error` as fail-closed.
- **SDP/ICE wire contract (pinned).** `offer` and `answer` emit `{ sdp: string }`; `ice` emits `{ candidate: string, sdp_m_line_index: number, sdp_mid: string }` (`endpoint.rs:187-206`). The server handlers and their `offer_replaced` / `ack` responses are unchanged.
- **Boundary pin.** The parent's join emit and peer listener are consumed as landed; no page edit in this ticket may re-order, delete, or reword them. Where an interleave is found, record it in `## Risks / open questions` and escalate — never stage a foreign hunk.
- **Hermetic named fixtures (pinned).** `apps/web/src/app/session/real-media-negotiation.spec.tsx` with ten **top-level** `it(...)` calls named exactly `loads the device from the join ack rtp capabilities`, `creates the send transport from the loaded device`, `creates the receive transport from the loaded device`, `connects the send transport via clientmessage connect producer transport`, `connects the receive transport via clientmessage connect consumer transport`, `publishes the local track via clientmessage produce`, `consumes the remote producer via clientmessage consume`, `emits offer with the negotiated sdp`, `emits answer with the negotiated sdp`, `emits ice candidates through the signaling socket`. Each test uses a fake `SignalingSocket` that records emits and a fake `DeviceFactory`; no `getUserMedia`, `MediaStream`, port, or venue.
- **Shell form for every test AC (pinned).** Jest captures with `FORCE_COLOR=0`; the guard is the literal `Test Suites: 1 passed, 1 total`, a `Tests:.*1 passed` regex (because `-t` over a ten-case file emits skipped cases too), a `✓ <case>` count of exactly 1, and zero uppercase `FAIL` lines. Static bars capture or chain with one decisive positive token (`OK`); the doc bar greps the literal `REGRESSION=0`. No bare `go test | grep -q` under `pipefail` and no history-scanning or env-census bar appears anywhere in this ticket.

## Prerequisites

- **Hard sequential gate:** [TKT-410](TKT-410-live-session-peer-discovery.md) must land first. This ticket consumes its `join` emit, room membership, and authoritative join-ack path. No implementation commit lands before that parent has landed; the draft pre-flight is a separate later decision.
- **No live infrastructure.** All bars run in-process against a fake socket, a fake device factory, and pinned source bytes. No DSN, port 15432, pod, Tilt context, credential, or service start is authorized.
- **STOP LINE:** if the parent has not landed, record that exact blocker and stop before any implementation commit. If the named fixture path is owned by another lane, record the interleave and escalate; never stage a foreign file. If a pinned wire shape in R3/R4/R5 does not match the tree at implementation time, record the drift and stop rather than inventing a compatible payload.
- **Not a dispatch authorization.** Status stays `draft`; all ACs stay unticked at cut. Draft pre-flight and dispatch remain later decisions at the user's ruling.

## Plan

1. PM cuts this named child (reference `## Files touched` for its two paths) and records the parent dependency in the Decision log and index row; parent [TKT-410](TKT-410-live-session-peer-discovery.md) lands first.
2. Implementer replaces the two `InlineNativeTransport` classes with device-created transports wired to the Join ack, adds the `clientmessage` emit/ack handling and the `offer`/`answer`/`ice` emits, and lands the named hermetic spec — in separate logical commits under `Refs: TKT-410a` with explicit pathspecs. No commit before its gates are green.
3. Implementer runs AC1–AC12 locally and pastes outputs into `## Verification`; `frontend-testing` runs the scoped web suite with coverage.
4. QA gate (owner: testing + QA agents + team lead): run the scoped Jest suite, `cd apps/web && bunx tsc --noEmit -p tsconfig.json`, and the read-only doc-integrity gate; have `frontend-lead` (non-author) perform the QA-stage code review — seven criteria, `A` floor, grade plus per-criterion findings recorded in `## Audit`. `devops-qa` then runs `node scripts/gate-doc-integrity.mjs` as the FINAL read-only gate.
5. Lead close-out (owner: `frontend-lead`): verify 100% ACs ticked, all commits landed with `Refs: TKT-410a`, QA and the `A`/`A+` review row cited from `## Audit`; record the verdict and full commit SHAs and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. Rows are append-only: new dated rows supersede, never rewrite existing rows.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut as named child TKT-410a, `draft`, feature P1, tags `frontend, backend, booking`, not a TKT-207 lettered child | The parent's R7 explicitly names this child as the owner of the real media leg and its Decision log records the split. P1 matches the parent: a live-path correctness defect with no security, data-integrity, or money consequence. A lettered child of TKT-207 would inherit the 207 family map and its proof-ticket gates. | Silent deferral rejected: it is how the media plane went unbuilt under 16 green ACs in TKT-207c. Folding into the parent rejected: one close bar would span two lanes and contradict one-ticket-one-lane. Priority P2 rejected: nothing here risks data loss or an unsound idempotency rule. |
| 2026-11-27 | Parent TKT-410 must land first; sequential handoff, not an AC dependency | Both pages are edited by the parent (join emit, peer listener, `remoteParticipants`); a parallel implementation would interleave the same files. The Join ack's `rtp_capabilities` is the seam this ticket consumes, so it must exist in the tree before the client is rewired. Recording the dependency in Scope and Prerequisites keeps the handoff owned without making a child's close conditional on another ticket's future state. | Making an AC assert the parent's close rejected: recursive ticket dependency and a non-hermetic bar. Parallel dispatch rejected: same-file interleave in a shared tree. |
| 2026-11-27 | Reuse `RtcDevice` / `DeviceFactory` / `RtcTransport` / `SignalingSocket` instead of adding a new media abstraction | Those seams already exist at `device.ts:29-86` and `transport.ts:50-184` with injectable factories, so the hermetic tests need no server and no browser RTC stack. The change is then the smallest one that meets the Goal: replace the fake native transport and drive the already-registered Signal handlers. | New device or transport wrapper rejected: speculative generality and a second contract to keep in sync. Directly calling `mediasoup-client` in the pages rejected: removes the injection seam the suite depends on. |
| 2026-11-27 | Pin the Signal wire contract by source bytes, not by a mirrored client copy | `ClientMessage` uses `#[serde(tag = "action", rename_all = "snake_case")]` and `ServerMessage` uses `#[serde(tag = "type", rename_all = "snake_case")]` (`endpoint.rs:219-244,291-332`); a transcription in the client would silently produce acks the client never recognizes. Pinned shapes make contract drift a review finding rather than a runtime surprise. | Mirroring the enum in TypeScript and inferring names rejected: two sources of truth. Changing the Signal serde tags to camelCase rejected: breaks the server contract and every existing consumer. |
| 2026-11-27 | All bars hermetic; `get-router-caps` / `transport-connect` stubs stay out of scope | Media negotiation payloads are fully observable on a fake socket; a live venue would add a flaky dependency without proving a new property. The dev-only stubs belong to the parent's join-order intersection only, and widening this diff to them would touch another lane's contract. | Live Playwright media loop as an AC rejected: needs a venue and belongs to TKT-207g. Rewriting the stub ack shapes rejected: out of scope and breaks dev fixtures. |
| 2026-11-27 | Ten named top-level Jest cases plus two single-guard static/doc bars | Top-level `it` calls give a deterministic `✓ <case>` count of one, and `FORCE_COLOR=0` makes the Nx/Jest summary literal matchable. Each bar emits exactly one decisive positive token, following the verified TKT-409 PASS-2 precedent, so a missing, renamed, or skipped fixture fails closed. | `describe`-wrapped cases rejected: Nx echoes the pattern and can satisfy a bare case-name needle. Relaxing the needles rejected: vacuous green. A Go-style capture-then-grep `--- PASS:` bar rejected here: no Go fixture is needed for a client payload contract. |

## Acceptance criteria

- [ ] **AC1 — The device loads the Join ack's `rtp_capabilities` (R1, R6).** Named test `loads the device from the join ack rtp capabilities` in `apps/web/src/app/session/real-media-negotiation.spec.tsx`; the case asserts the loaded object is the Join ack's non-empty `rtp_capabilities`, not `EMPTY_CAPS`. Single decisive guard: the green Jest case line. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='^loads the device from the join ack rtp capabilities$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ loads the device from the join ack rtp capabilities')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC2 — The send transport is created from the loaded Device (R2).** Named test `creates the send transport from the loaded device`; asserts the device factory created the send transport with the Join ack's `producer_transport` fields and server transport id. Single decisive guard: the green Jest case line. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='^creates the send transport from the loaded device$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ creates the send transport from the loaded device')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC3 — The receive transport is created from the loaded Device (R2).** Named test `creates the receive transport from the loaded device`; asserts the Join ack's `consumer_transport` fields and server transport id. Single decisive guard: the green Jest case line. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='^creates the receive transport from the loaded device$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ creates the receive transport from the loaded device')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC4 — DTLS connect on the send transport uses the `connect_producer_transport` action (R3).** Named test `connects the send transport via clientmessage connect producer transport`; asserts the single `clientmessage` emit's `action`, `transport_id`, and `dtls_parameters` and the `transport_connected` ack. Single decisive guard: the green Jest case line. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='^connects the send transport via clientmessage connect producer transport$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ connects the send transport via clientmessage connect producer transport')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC5 — DTLS connect on the receive transport uses the `connect_consumer_transport` action (R3).** Named test `connects the receive transport via clientmessage connect consumer transport`; asserts the tagged payload and the `transport_connected` ack. Single decisive guard: the green Jest case line. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='^connects the receive transport via clientmessage connect consumer transport$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ connects the receive transport via clientmessage connect consumer transport')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC6 — Publishing uses the `produce` action (R3).** Named test `publishes the local track via clientmessage produce`; asserts `action: "produce"`, the server transport id, `kind`, `rtp_parameters`, and the `produce` ack carrying a producer id. Single decisive guard: the green Jest case line. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='^publishes the local track via clientmessage produce$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ publishes the local track via clientmessage produce')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC7 — Subscribing uses the `consume` action with device capabilities and a peer producer id (R3, R4).** Named test `consumes the remote producer via clientmessage consume`; asserts `action: "consume"`, `transport_id`, `producer_id` from the peer fact, `rtp_capabilities` from the loaded device, and the `consume` ack. Single decisive guard: the green Jest case line. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='^consumes the remote producer via clientmessage consume$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ consumes the remote producer via clientmessage consume')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC8 — SDP renegotiation emits `offer` with `{ sdp }` (R5).** Named test `emits offer with the negotiated sdp`; asserts one `offer` emit on the fake socket with the pinned string field. Single decisive guard: the green Jest case line. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='^emits offer with the negotiated sdp$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ emits offer with the negotiated sdp')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC9 — The answer emits `answer` with `{ sdp }` (R5).** Named test `emits answer with the negotiated sdp`; asserts one `answer` emit with the pinned string field and no extra field. Single decisive guard: the green Jest case line. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='^emits answer with the negotiated sdp$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ emits answer with the negotiated sdp')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC10 — ICE trickle emits `ice` with the pinned three fields (R5).** Named test `emits ice candidates through the signaling socket`; asserts one `ice` emit carrying `candidate`, `sdp_m_line_index`, `sdp_mid`. Single decisive guard: the green Jest case line. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='^emits ice candidates through the signaling socket$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ emits ice candidates through the signaling socket')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC11 — Both room pages are free of the inline stub and the security surface and stub paths are byte-identical (R6, R7).** Single fail-closed shell command with one decisive positive token (`OK`), following the TKT-409 pinned-byte-bar precedent; the `InlineNativeTransport` absence needles are RED at cut by design (the stub is still present) and turn GREEN only when both pages are rewired. Pass bar:
  ```
  set -e
  if rg -Fq -- 'InlineNativeTransport' 'apps/web/src/app/session/[roomId]/page.tsx'; then exit 1; fi
  if rg -Fq -- 'InlineNativeTransport' 'apps/web/src/app/conference/[roomId]/page.tsx'; then exit 1; fi
  rg -Fq -- 'get-router-caps' 'apps/web/src/app/session/[roomId]/page.tsx'
  rg -Fq -- 'get-router-caps' 'apps/web/src/app/conference/[roomId]/page.tsx'
  rg -Fq -- 'transport-connect' apps/web/src/lib/rtc/transport.ts
  rg -Fq -- 'Session expired or invalid. Please sign in again.' apps/web/src/app/api/rtc/join-ticket/route.ts
  rg -Fq -- 'invalid_or_expired' apps/gateway/src/auth/auth.service.ts
  rg -Fq -- 'status.Error(codes.Unauthenticated, "invalid or expired token")' apps/core/internal/server/auth_grpc.go
  rg -Fq -- 'tenant_id.to_string(), room_id.to_string()' apps/signal/src/rtc/room_map.rs
  echo OK
  ```
  → exit 0, output `OK`. (The conference page is pinned here by source bytes; its media wiring is verified by the same device-factory seam exercised in AC1–AC10.)
- [ ] **AC12 — The read-only doc-integrity gate reports no regression (R8).** Pass bar:
  ```
  out=$(node scripts/gate-doc-integrity.mjs --quiet 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'REGRESSION=0' && echo OK
  ```
  → exit 0, output `OK`.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1–AC10 → FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern=<case> --verbose --runInBand --skip-nx-cache → exit 0 + OK
AC11     → pinned absence + byte needles over both room pages and the security surface → exit 0 + OK
AC12     → node scripts/gate-doc-integrity.mjs --quiet → exit 0 + OK (REGRESSION=0)
QA       → bunx tsc --noEmit -p tsconfig.json (in apps/web) → exit 0
```

Cut-time baseline (PM, read-only, all green at cut): `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with `REGRESSION=0`; `node scripts/gate-ticket-uniqueness.mjs` reports `PASS — 695 ticket files, 401 unique numeric IDs, 0 duplicates` (lettered children share numeric 410 by design, and no other `410a` file exists); `node scripts/gate-ticket-index-order.mjs --quiet` reports `VIOLATIONS=0`; `node scripts/gate-ticket-required-sections.mjs` reports `REGRESSION=0`; scoped `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` reports `REGRESSION=0`; `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs` both report `PASS`. The named fixture `apps/web/src/app/session/real-media-negotiation.spec.tsx` is **absent at cut by design**, so AC1–AC10 are necessarily RED on a missing path until the implementer creates it; AC11's two absence needles are also RED at cut because `InlineNativeTransport` is still present in both pages. That is the fail-closed anchor, not a vacuous green. The Jest needle form follows the verified TKT-409 PASS-2 precedent (`FORCE_COLOR=0`, literal suite line, `Tests:.*1 passed`, `✓ <case>` count, zero `FAIL`); every bar captures output before grepping, and no AC has been ticked at cut.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: scoped web Jest suite with coverage | <exit 0 + summary> |
| <YYYY-MM-DD> | <QA agent> | Static gate: `bunx tsc --noEmit -p tsconfig.json` | <exit 0, no findings> |
| <YYYY-MM-DD> | <frontend-lead> | **Code review (QA stage) — grade A or A+** | <per-criterion findings with evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <frontend-lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, Status → done> |

## Files touched (TKT-410a)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-410a-real-media-negotiation.md | 2026-11-27 | <short SHA at landing> |
| docs/tickets/README.md | 2026-11-27 | <short SHA at landing> |

## Risks / open questions

- **Hard sequential gate:** [TKT-410](TKT-410-live-session-peer-discovery.md) must land first. If it does not, this ticket stays `draft` and records the blocker; no client rewiring lands against a page the parent is still editing.
- **Stub residual:** `get-router-caps` and `transport-connect` stay dev stubs under this ticket. The green bars prove negotiation payloads on a fake socket, not real DTLS media frames or E2EE; the composed live proof remains [TKT-207g](TKT-207g-integration-loop-close.md).
- **Wire drift:** if Signal's serde tagging or a field name changes before implementation, stop and record the drift rather than adapting the client silently — R3/R4/R5 pin the contract.
- **Foreign worktree:** many unrelated paths are dirty at cut. Only the two paths named in `## Files touched` are staged; any interleave is escalated, never resolved by reverting another lane's bytes.
- **Parent session-log coverage:** the Supervisor owns the `docs/sessions/2026-11-27.md` section for this cut; the PM cutter does not append to a session file it does not own.
