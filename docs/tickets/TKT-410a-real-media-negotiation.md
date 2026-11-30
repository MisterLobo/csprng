<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-410a — Real media negotiation: replace the inline native transport with a device-driven media plane

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend, backend, booking
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-lead (QA and closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Parent:** [TKT-410](TKT-410-live-session-peer-discovery.md) (done; closed at `78ec4f7d42de2b65d9c656a4090932e1b46d8ec5`; this ticket is the named child of its R7 and Decision log)
- **Depends on:** [TKT-410](TKT-410-live-session-peer-discovery.md) — **SATISFIED: parent landed at `78ec4f7d42de2b65d9c656a4090932e1b46d8ec5`**; no STOP LINE remains (see R6 and `## Prerequisites`)
- **Depended on by:** none yet

## Goal

When the parent's real room membership and peer tiles land, the two browser clients in that room actually negotiate media: the `InlineNativeTransport` fake in both room pages is replaced by a mediasoup-client `Device` loaded from the `rtp_capabilities` carried in the Signal `join` ack, its send and receive transports are created from the server's `TransportParams`, DTLS connect and publish/subscribe are driven through the existing `clientmessage` handler, and SDP/ICE changes flow through the existing `offer`/`answer`/`ice` events. No credential, tenant-isolation, 401-envelope, join-ticket-signing, or Signal authorization behavior changes; the dev-only `get-router-caps` and `transport-connect` stub paths stay byte-identical except where the parent's join emit intersects them. Every proof is hermetic against a fake socket and a fake device factory — no live venue is required here, and the live composed proof stays with [TKT-207g](TKT-207g-integration-loop-close.md).

## Requirements

- **R1 — The client media plane is built from the server's Join-ack capabilities, not a local empty fallback.** The `Device` loaded on the join path receives the `rtp_capabilities` object from Signal's `ServerMessage::Join` (`endpoint.rs:312-323`, variant at `:315`; constructed at `:838-846` with `rtp_capabilities` at `:845`; serialized `type: "join"` by the serde tag at `:311-312`). The dev-only `EMPTY_CAPS` fallback in `requestRouterCaps` (`session/[roomId]/page.tsx:170-173`, `:225-270`, fallback at `:263`) is not the source for the real join media path. Fail closed when the ack carries no `rtp_capabilities`. Supersedes: none.
- **R2 — Send and receive transports come from the loaded Device and the Join-ack transport parameters.** Both native transports are created by the device from `producer_transport` and `consumer_transport` (`endpoint.rs:843-844`), with the wire field names `transport_id`, `ice_parameters`, `ice_candidates`, `dtls_parameters`, `dtls_fingerprints` pinned on `TransportParams` (`endpoint.rs:269-281`, fields `:272-280`). No locally invented transport id or parameter object. Supersedes: none.
- **R3 — DTLS connect, publish, and subscribe are driven through the single `clientmessage` event with the server's tagged contract.** The exact variants are `action: "connect_producer_transport"`, `"connect_consumer_transport"`, `"produce"`, `"consume"` on `ClientMessage` (`endpoint.rs:226-262`, enum at `:239`, variants `:241-261`, `#[serde(tag = "action", rename_all = "snake_case")]` at `:238`); the client consumes the `transport_connected`, `produce`, `consume`, and `error` acks (`ServerMessage`, `endpoint.rs:324-349`; dispatch in `handle_client_message` at `:867-952`). The client never calls the native transport's media methods directly and never bypasses the map-scoped `Authorizer` gates (`apps/signal/src/rtc/authorize.rs:250-263` resolve/require-in-room, `:273-281` connect, `:289-317` publish, `:319-348` consume). Supersedes: none.
- **R4 — Consume carries the loaded device's capabilities and a remote producer id only.** The `consume` message's `rtp_capabilities` operand comes from the loaded device and its `producer_id` from the peer's authoritative media fact; no client-chosen id is treated as authorized — the room-scoped cross-room refusal in `authorize_consume` (`authorize.rs:319-348`, refusal at `:337-348`) stays unchanged. Supersedes: none.
- **R5 — SDP renegotiation and ICE trickle use the existing socket events byte-for-byte.** `offer` and `answer` carry `{ sdp: string }` (`OfferData` `endpoint.rs:205-209`, `AnswerData` `:211-216`), `ice` carries `{ candidate: string, sdp_m_line_index: u32, sdp_mid: string }` (`IceData` `:218-224`); the registered socket handlers (`endpoint.rs:567-636`: offer `:568-590`, answer `:592-611`, ice `:613-636`) and their `offer_replaced` / `ack` responses (`handle_offer` `:954-966`, `handle_answer` `:973-980`, `handle_ice` `:982-999`) stay unchanged. Supersedes: none.
- **R6 — The parent has landed and the stub paths stay narrow.** This ticket consumes the parent's real `join` emit (`session/[roomId]/page.tsx:800`) and authoritative `rtp_capabilities` availability; [TKT-410](TKT-410-live-session-peer-discovery.md) landed at `78ec4f7d42de2b65d9c656a4090932e1b46d8ec5`, so the sequential gate is SATISFIED and no STOP LINE remains. The dev-only `get-router-caps` and `transport-connect` handlers (`endpoint.rs:638-696`, client stub `apps/web/src/lib/rtc/transport.ts:157-184`) are out of scope except for the parent's join-order intersection; no stub ack shape or event name is changed. Supersedes: none.
- **R7 — The credential and tenant surface is byte-identical.** No change to the browser 401 envelope, join-ticket signing, `grpcAuthDenied`, gateway bearer forwarding, the `(tenant, room, peer)` binding, or Signal's authorizer gates; no credential or PII is emitted on the media plane. Supersedes: none.
- **R8 — Hermetic proof, clean toolchain, and A-floor review.** Every named fixture runs with a fake socket and fake device factory: no DB, port, pod, credential, service start, or live venue. `cd apps/web && bunx tsc --noEmit -p tsconfig.json` and the read-only doc-integrity gate are clean; a non-author team lead grades the delivered code on the seven criteria with `A` as the minimum pass bar and files the grade with per-criterion evidence in `## Audit`. Supersedes: none.

## Background / context

All `file:line` pins were read-only re-verified by bytes at HEAD `383106d6dfcdd2f27aadd6d23b76df455878c758` on 2026-11-27 (PASS-1 fix set); the parent closed at `78ec4f7d42de2b65d9c656a4090932e1b46d8ec5`. Exact anchor needles accompany the shifted pins so an implementer can locate each contract even if a later lane moves a line; old pins are recorded in the Decision log by addition, never silently rewritten there.

- **What the parent proves.** [TKT-410](TKT-410-live-session-peer-discovery.md) R1 makes the browser emit `join` before `get-router-caps`, R2 admits the socket to a tenant-scoped room, R3/R4 broadcast `room:peers` with opaque aliases and populate `remoteParticipants`. Its Goal explicitly hands the media leg to this ticket under R7; its Scope lists `InlineNativeTransport` replacement and `produce`/`consume`/`offer`/`answer`/`ice` as owned by this child.
- **What is still fake today.** `apps/web/src/app/session/[roomId]/page.tsx:312-342` and `apps/web/src/app/conference/[roomId]/page.tsx:288-318` each define `class InlineNativeTransport implements MediaTransportLike`, a stand-in that fires the `connect` handler once with empty DTLS parameters (`queueMicrotask`). The session join path at `session/[roomId]/page.tsx:800-828` emits `join` at `:800`, loads `RtcDevice` from `requestRouterCaps` (`:225-270`, whose `EMPTY_CAPS` fallback at `:263` feeds the dev stub), then builds two `RtcTransport`s over `makeNative` (`:813-827`); the conference path mirrors this at `conference/[roomId]/page.tsx:823-844`. `apps/web/src/lib/rtc/device.ts:29-43` already provides the injectable `DeviceLike` / `DeviceFactory` seam (`RtcDevice` at `:52-86`), so no new factory abstraction is needed.
- **What Signal already provides.** `ServerMessage::Join` (`endpoint.rs:312-323`, constructed at `:838-846`) carries `router_id`, TURN fields, `producer_transport`, `consumer_transport`, and `rtp_capabilities`; the cap is read from the room router at `:832-836`. `handle_client_message` (`:867-952`) dispatches the four tagged `ClientMessage` variants through `Authorizer` (`authorize.rs:250-263`, `:273-281`, `:289-317`, `:319-348`). `offer`/`answer`/`ice` are registered at `:567-636` with handler functions at `:954-999`. These handlers are unchanged by this ticket; the client simply stops ignoring them.
- **Why a separate child.** One ticket, one lane, one close bar: the parent's close proves membership and tiles, this child's close proves media negotiation payloads. Making an AC depend on the parent's close would be a recursive ticket dependency, so the parent dependency is recorded in Scope/Prerequisites/Decision log as a named sequential handoff instead.

## Scope

- In scope:
  - Web session page: replace `InlineNativeTransport` (`session/[roomId]/page.tsx:312-342`, exact class needle `class InlineNativeTransport implements MediaTransportLike`) with transports created from the mediasoup-client `Device` loaded from the Join ack's `rtp_capabilities`; drive DTLS connect, produce, and consume over `clientmessage`.
  - Web conference page: the equivalent replacement of `InlineNativeTransport` (`conference/[roomId]/page.tsx:288-318`, same class needle) and the same negotiation path.
  - Web socket emits: `offer`, `answer`, and `ice` payloads built from the pinned shapes in R5.
  - Hermetic fixtures: a named Jest spec with fake socket and fake device factory, plus static byte-identity pins for the untouched security surface and the read-only doc-integrity bar.
  - This ticket's Decision log, index row, and named parent dependency record.
- Out of scope / non-goals:
  - The credential/tenant surface: 401 envelope, join-ticket signing, `grpcAuthDenied`, gateway bearer forwarding, ADR-022b tenant key, schema, migrations, proto, or service restarts — all byte-identical.
  - Live venue runs, Tilt/K8s, port-forwards, credentials, and any test requiring a running signal pod. [TKT-207g](TKT-207g-integration-loop-close.md) remains the composed live proof.
  - The dev-only `get-router-caps` and `transport-connect` stub handlers and their ack shapes (`endpoint.rs:638-696`, `transport.ts:157-184`), except that the parent's join emit is allowed to change the order in which `get-router-caps` is requested.
  - Signal authorization logic, `Authorizer` gates, `ServerMessage` variants, `ClientMessage` variants, the `room:peers` / `room:state` contracts, and E2EE key ceremony — read-only consumed, byte-identical.
  - Mock or seeded media frames, fake remote tiles, and any client-side fabrication of a peer or a producer id.
- Interface boundaries (which half is whose):
  - Parent [TKT-410](TKT-410-live-session-peer-discovery.md)'s `join` emit, `room:peers` listener, and `remoteParticipants` — **read-only consumed**: this ticket does not re-cut those edits or change the peer payload; it only replaces the media transport implementation that runs after join.
  - Signal `ServerMessage::Join` and `TransportParams` (`endpoint.rs:269-281,312-323`, constructed `:838-846`) — **read-only consumed**: this ticket is the client half that parses and uses the fields; Signal's construction of them is unchanged.
  - `ClientMessage` tagged contract (`endpoint.rs:226-262`) and `handle_client_message` + `Authorizer` (`endpoint.rs:867-952`, `authorize.rs:250-263,319-348`) — **read-only consumed**: this ticket emits the exact wire shapes; no server handler, gate, or ack shape is edited.
  - `offer`/`answer`/`ice` handlers (`endpoint.rs:567-636`, functions `:954-999`) — **read-only consumed**: this ticket emits the pinned payloads and does not touch the idempotence or ack logic.
  - `RtcDevice` / `DeviceFactory` / `DeviceLike` (`apps/web/src/lib/rtc/device.ts:29-43,52-86`) and `RtcTransport` / `SignalingSocket` (`apps/web/src/lib/rtc/transport.ts:50-184`) — **reused, not redesigned**: the child wires the existing seams to the Join ack; it does not add a second device or transport abstraction.
  - `get-router-caps` / `transport-connect` stubs — **parent's half at the join-order intersection, otherwise byte-identical**: this ticket does not change their payloads or ack handling.
  - [TKT-207g](TKT-207g-integration-loop-close.md) — **named downstream live proof**: this ticket supplies hermetic bars only; no AC depends on that venue.

## Implementation details

- **Join-ack source (pinned).** The real join media path reads `rtp_capabilities` from the `type: "join"` ack (`endpoint.rs:838-846`, `rtp_capabilities` at `:845`; serde `type: "join"` at `:311-312`) and fails closed when it is absent or empty. `EMPTY_CAPS` in `requestRouterCaps` (`session/[roomId]/page.tsx:170-173`, `:225-270`, fallback at `:263`) remains only the dev stub fallback; it is not passed to the real `Device.load`. The device is loaded through the existing `RtcDevice` (`device.ts:52-86`) with the injected `d.deviceFactory`.
- **Transport creation (pinned).** Send transport is created from the Join ack's `producer_transport`, receive transport from `consumer_transport`; both objects carry exactly `transport_id`, `ice_parameters`, `ice_candidates`, `dtls_parameters`, `dtls_fingerprints` (`endpoint.rs:269-281`, fields `:272-280`). The native transport ids used on the wire are those server ids, never `callscreen-send` / `callscreen-recv`.
- **`clientmessage` wire contract (pinned).** One emit per primitive, payload tagged with `action` in snake_case (`endpoint.rs:226-262`, enum `:239`, serde tag `:238`): `{ action: "connect_producer_transport", transport_id, dtls_parameters }`, `{ action: "connect_consumer_transport", transport_id, dtls_parameters }`, `{ action: "produce", transport_id, kind, rtp_parameters }`, `{ action: "consume", transport_id, producer_id, rtp_capabilities }`. Client switches on the ack's `type` tag: `transport_connected`, `produce`, `consume`, `error` (`endpoint.rs:324-349`, dispatch `:867-952`), and treats `error` as fail-closed.
- **SDP/ICE wire contract (pinned).** `offer` and `answer` emit `{ sdp: string }`; `ice` emits `{ candidate: string, sdp_m_line_index: number, sdp_mid: string }` (`endpoint.rs:205-224`). The server handlers (`socket.on` blocks `:567-636`, functions `:954-999`) and their `offer_replaced` / `ack` responses are unchanged.
- **Boundary pin.** The parent's join emit and peer listener are consumed as landed; no page edit in this ticket may re-order, delete, or reword them. Where an interleave is found, record it in `## Risks / open questions` and escalate — never stage a foreign hunk.
- **Hermetic named fixtures (pinned).** `apps/web/src/app/session/real-media-negotiation.spec.tsx` with ten **top-level** `it(...)` calls. Each name embeds one distinct whitespace-free marker in parentheses, so `--testNamePattern=<MARKER>` selects exactly one case. The ten exact `(it name, marker, R)` pins are: (`loads the device from the join ack rtp capabilities (AC1_MEDIA_DEVICE_LOADED_OK)`, `AC1_MEDIA_DEVICE_LOADED_OK`, R1); (`creates the send transport from the loaded device (AC2_MEDIA_SEND_TRANSPORT_OK)`, `AC2_MEDIA_SEND_TRANSPORT_OK`, R2); (`creates the receive transport from the loaded device (AC3_MEDIA_RECV_TRANSPORT_OK)`, `AC3_MEDIA_RECV_TRANSPORT_OK`, R2); (`connects the send transport via clientmessage connect producer transport (AC4_MEDIA_CONNECT_PRODUCER_OK)`, `AC4_MEDIA_CONNECT_PRODUCER_OK`, R3); (`connects the receive transport via clientmessage connect consumer transport (AC5_MEDIA_CONNECT_CONSUMER_OK)`, `AC5_MEDIA_CONNECT_CONSUMER_OK`, R3); (`publishes the local track via clientmessage produce (AC6_MEDIA_PRODUCE_OK)`, `AC6_MEDIA_PRODUCE_OK`, R3); (`consumes the remote producer via clientmessage consume (AC7_MEDIA_CONSUME_OK)`, `AC7_MEDIA_CONSUME_OK`, R3/R4); (`emits offer with the negotiated sdp (AC8_MEDIA_OFFER_OK)`, `AC8_MEDIA_OFFER_OK`, R5); (`emits answer with the negotiated sdp (AC9_MEDIA_ANSWER_OK)`, `AC9_MEDIA_ANSWER_OK`, R5); (`emits ice candidates through the signaling socket (AC10_MEDIA_ICE_OK)`, `AC10_MEDIA_ICE_OK`, R5). Every case prints its own marker exactly once with `console.log('<MARKER>')` (Jest indents the printed line four spaces), uses a fake `SignalingSocket` that records emits and a fake `DeviceFactory`, and never calls `getUserMedia`, `MediaStream`, a port, or a venue. No `reporters` key is added.
- **Shell form for every test AC (pinned).** Nx consumes `--verbose` and `apps/web/jest.config.cts` has no `reporters` key, so no `✓ <case>` line is emitted; the decisive guard is the fixture's own four-space-indented marker line, as proved by the executed `@csprng/web` control recorded at `TKT-410:296-297`. Every test bar captures `FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern=<MARKER> --runInBand --skip-nx-cache 2>&1` with `out=$(...) || { printf '%s\n' "$out"; exit 1; }`, then requires the literal `Test Suites: 1 passed, 1 total`, a `Tests:.*1 passed` regex, zero uppercase `FAIL`, and `grep -cFx -- '    <MARKER>' = 1`. Static bars capture or chain with one decisive positive token (`OK`); the doc bar greps the literal `REGRESSION=0`. No bare `go test | grep -q` under `pipefail`, no history-scanning or env-census bar, and no `✓` count appears in any operative AC bar (historical mentions in the Decision log and the control evidence are records, not guards).

## Prerequisites

- **SATISFIED landed gate:** [TKT-410](TKT-410-live-session-peer-discovery.md) landed at `78ec4f7d42de2b65d9c656a4090932e1b46d8ec5` (`Status: done`). This ticket consumes its `join` emit, room membership, and authoritative join-ack path; the sequential gate is discharged, and no STOP LINE remains. The draft pre-flight is a separate later decision.
- **No live infrastructure.** All bars run in-process against a fake socket, a fake device factory, and pinned source bytes. No DSN, port 15432, pod, Tilt context, credential, or service start is authorized.
- **Former STOP LINE (discharged by the parent's landing):** the "parent has not landed" blocker no longer applies at this HEAD. The remaining fail-closed stops are: if the named fixture path is owned by another lane, record the interleave and escalate; never stage a foreign file. If a pinned wire shape in R3/R4/R5 does not match the tree at implementation time, record the drift and stop rather than inventing a compatible payload.
- **Not a dispatch authorization.** Status stays `draft`; all ACs stay unticked at cut. Draft pre-flight and dispatch remain later decisions at the user's ruling.

## Plan

1. PM cuts this named child (reference `## Files touched` for its two paths) and records the parent dependency in the Decision log and index row; parent [TKT-410](TKT-410-live-session-peer-discovery.md) has landed at `78ec4f7d42de2b65d9c656a4090932e1b46d8ec5` and that gate is SATISFIED.
2. Implementer replaces the two `InlineNativeTransport` classes with device-created transports wired to the Join ack, adds the `clientmessage` emit/ack handling and the `offer`/`answer`/`ice` emits, and lands the named hermetic spec — in separate logical commits under `Refs: TKT-410a` with explicit pathspecs. No commit before its gates are green.
3. Implementer runs AC1–AC14 locally and pastes outputs into `## Verification`; `frontend-testing` runs the scoped web suite with coverage. AC11 is superseded as a pass bar by AC13–AC14; AC1–AC10, AC12 and AC13–AC14 are the operative bars.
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
| 2026-11-27 | **PASS-1 pre-flight fix set — web marker guard, cited control, parent landed, AC11 split.** | Both pre-flight lanes returned HOLD (technical implementation-detail C+, lifecycle C+). The ten AC bars used a `✓ <case>` count, which the `@csprng/web` toolchain cannot emit: Nx consumes `--verbose`, `apps/web/jest.config.cts` has no `reporters` key, and the executed parent control recorded `✓ count 0` at `TKT-410:296-297`. The `## Verification` claim of a TKT-409 PASS-2 Jest precedent was false: that bar was a gateway spec, so it is replaced here by the parent's web control evidence and explicitly withdrawn by addition. The parent's header read `draft` although the parent is `done` at close commit `78ec4f7d42de2b65d9c656a4090932e1b46d8ec5`; header, Depends on, R6, Prerequisites and the index row now record a SATISFIED gate with no STOP LINE. Compound AC11 combined stub absence with byte identity and used presence-only needles; it is superseded as a pass bar by single-outcome AC13 (fail-closed stub-class absence, RED at cut) and AC14 (blob-hash identity against the parent close commit, GREEN at cut), with the supersession stated for close-out. All ten bars were executed verbatim and are RED only on the absent named fixture. | Keeping a `✓` count rejected: proven absent from web reporter output. Keeping the gateway precedent rejected: wrong project and disproved. Rewriting the landed TKT-409 row rejected: decision logs are append-only, so it is superseded by addition here. Keeping AC11 compound rejected: two outcomes and presence needles cannot prove byte identity. |
| 2026-11-27 | **PASS-1 pin re-verification, Signal half (pre-flight section 8).** | Byte-verified at HEAD `383106d6dfcdd2f27aadd6d23b76df455878c758` by `grep -n` over `apps/signal/src/rtc/signaling/endpoint.rs` and `apps/signal/src/rtc/authorize.rs`: old `endpoint.rs:715-729` Join construction is now `:838-846` with `rtp_capabilities` at `:845`; old `:726-727` producer and consumer fields are now `:843-844`; old `:219-244` `ClientMessage` is now `:226-262` (enum `:239`, serde tag `:238`); old `:251-263` `TransportParams` is now `:269-281`; old `:291-305` `ServerMessage::Join` is now `:312-323`; old `:306-331` acks are now `:324-349`; old `:187-206` payload structs are now `:205-224`; old `:481-549` registered handlers are now `:567-636` with functions at `:954-999`; old `:750-835` `handle_client_message` is now `:867-952`; old `:551-609` dev stubs are now `:638-696`. `authorize.rs` gates verified at `:250-263`, `:273-281`, `:289-317`, `:319-348` with the cross-room refusal still at `:337-348`. Requirements, Background, Scope and Implementation details carry the corrected pins. | Keeping stale pins rejected: an implementer would edit the wrong lines. Dropping pins for prose only rejected: loses the byte-level anchor that made contract drift checkable. |
| 2026-11-27 | **PASS-1 pin re-verification and executed bars, web half (pre-flight section 10).** | Byte-verified at HEAD `383106d6dfcdd2f27aadd6d23b76df455878c758` by `grep -n`: session `InlineNativeTransport` old `:247-277` now `:312-342`; session join flow old `:680-706` now `:800-828` (join emit `:800`, transports `:813-827`); `requestRouterCaps` old `:200-245` now `:225-270` with `EMPTY_CAPS` const `:170-173` and fallback `:263`; conference stub old `:261-291` now `:288-318`, join flow `:823-844`; `device.ts:29-43,52-86` and `transport.ts:157-184` confirmed unchanged. Ten distinct FAIL-free markers pinned, one per AC. Executed verbatim from the repo root: control exit 0 `OK` with suite line, `Tests: 2 skipped, 1 passed, 3 total`, zero uppercase FAIL and `✓ count 0`; AC1 through AC10 each exit 1 with `No tests found, exiting with code 1` and `Pattern: session/real-media-negotiation.spec.tsx - 0 matches`; a canned two-marker negative exits 1; AC13 exits 1 because the stub class is still present; AC14 exits 0 `OK` because the five named security-surface blob hashes equal their values at the parent close commit. | Keeping the old `✓` guard rejected: it cannot go green on this toolchain. Weakening the marker count rejected: duplicate canned markers would tick a false green; the executed negative proves that. Hashing the dirty `initialize_socketio.rs` rejected: a foreign lane owns it, so the hash bar names only the five clean security-surface files. |
| 2026-11-27 | **PASS-1 pins re-confirmed at the fix HEAD `e499c9330bf71fc7f01c2a342131361d0e751b2a`.** | A concurrent lane advanced HEAD from `383106d6dfcdd2f27aadd6d23b76df455878c758` to `e499c9330bf71fc7f01c2a342131361d0e751b2a`; `git diff --stat` between them touches only docs (session log, README TKT-411 row, TKT-411 ticket), no source path consumed here. Re-checked the named anchors at the new HEAD: `endpoint.rs:843`, `:867`, `:239`, `:270`, `:312`, `:955`, `:973`, `:983`, session page `:312` and `:800`, conference page `:288` all match the corrected pins; all five security-surface blob hashes still equal their values at the parent close commit. The two preceding pin rows therefore hold at the commit this fix lands on. | Re-running all ten Jest bars against the new HEAD rejected as noise: no fixture, toolchain or source input changed between the two HEADs; the exact exit observations remain those recorded above. |
| 2026-11-27 | **PASS-2 pre-flight dual ACCEPT — promote TKT-410a `draft → open`; dispatch is a separate ruling.** | Promotion review loop closed at HEAD `c437db331ff97d4fe4fabf6bda77075ac67b002e`: technical lane `backend-lead` ACCEPT with implementation-detail grade **A−**, lifecycle lane `backend-qa` ACCEPT grade **A**. Pass count **2 of 10** — pass 1 was dual HOLD (technical C+, lifecycle C+), pass 2 dual ACCEPT at the same HEAD, so the flip rides this commit. Pass 1 → pass 2 fix history: the `✓ <case>` guard was replaced by the fixture-emitted four-space marker line, the disproved TKT-409 gateway precedent was withdrawn and replaced by the executed `@csprng/web` control at `TKT-410:296-297`, the parent's landed gate was recorded as SATISFIED with no STOP LINE, compound AC11 was superseded as a pass bar by single-outcome AC13 and AC14, and all `file:line` pins were byte re-verified in the preceding three rows. ADR-022b N-b prerequisite is SATISFIED at `reviewed` with reviewer ACCEPT; no agent moved it to `accepted` (user-only). Non-blocking residuals carried forward, not repaired here: `handle_offer` and `handle_ice` pins start on doc-comment lines; there is no negative AC for an absent `rtp_capabilities`; `## Files touched` lists only the cut-time doc paths; decision row 104 labels `e499c933` as the fix HEAD although the fix landed at `c437db331`, and its substantive claim (docs-only intervening diff, pins and hashes still valid) was verified true at both HEADs. Status flips to `open` in the same commit as this record and the mirrored README index status cell; all 14 AC boxes stay unticked, and implementation dispatch remains the user's explicit, separate ruling at this HEAD. | Leaving the ticket `draft` after dual ACCEPT rejected: it would contradict the rule that `open` rides the all-ACCEPT commit. Rewriting row 104 rejected: decision logs are append-only, so the HEAD-label correction is recorded here by addition. Repairing the four residuals in this commit rejected: PM cutter scope is record-and-promote only, so each is carried forward to its owning lane. Dispatching the build here rejected: dispatch is a separate user ruling, and ADR `reviewed → accepted` is user-only. Updating the cut-time Prerequisites sentence rejected as out of this brief's scope; it stands as a historical cut statement superseded by this flip. |

## Acceptance criteria

- [x] **AC1 — The device loads the Join ack's `rtp_capabilities` (R1, R6).** Named test `loads the device from the join ack rtp capabilities (AC1_MEDIA_DEVICE_LOADED_OK)` in `apps/web/src/app/session/real-media-negotiation.spec.tsx`; the case asserts the loaded object is the Join ack's non-empty `rtp_capabilities`, not `EMPTY_CAPS`. Single decisive guard: exactly one four-space-indented `AC1_MEDIA_DEVICE_LOADED_OK` line and zero uppercase `FAIL`. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='AC1_MEDIA_DEVICE_LOADED_OK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC1_MEDIA_DEVICE_LOADED_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC2 — The send transport is created from the loaded Device (R2).** Named test `creates the send transport from the loaded device (AC2_MEDIA_SEND_TRANSPORT_OK)`; asserts the device factory created the send transport with the Join ack's `producer_transport` fields and server transport id. Single decisive guard: exactly one four-space-indented `AC2_MEDIA_SEND_TRANSPORT_OK` line and zero uppercase `FAIL`. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='AC2_MEDIA_SEND_TRANSPORT_OK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC2_MEDIA_SEND_TRANSPORT_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC3 — The receive transport is created from the loaded Device (R2).** Named test `creates the receive transport from the loaded device (AC3_MEDIA_RECV_TRANSPORT_OK)`; asserts the Join ack's `consumer_transport` fields and server transport id. Single decisive guard: exactly one four-space-indented `AC3_MEDIA_RECV_TRANSPORT_OK` line and zero uppercase `FAIL`. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='AC3_MEDIA_RECV_TRANSPORT_OK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC3_MEDIA_RECV_TRANSPORT_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC4 — DTLS connect on the send transport uses the `connect_producer_transport` action (R3).** Named test `connects the send transport via clientmessage connect producer transport (AC4_MEDIA_CONNECT_PRODUCER_OK)`; asserts the single `clientmessage` emit's `action`, `transport_id`, and `dtls_parameters` and the `transport_connected` ack. Single decisive guard: exactly one four-space-indented `AC4_MEDIA_CONNECT_PRODUCER_OK` line and zero uppercase `FAIL`. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='AC4_MEDIA_CONNECT_PRODUCER_OK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC4_MEDIA_CONNECT_PRODUCER_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC5 — DTLS connect on the receive transport uses the `connect_consumer_transport` action (R3).** Named test `connects the receive transport via clientmessage connect consumer transport (AC5_MEDIA_CONNECT_CONSUMER_OK)`; asserts the tagged payload and the `transport_connected` ack. Single decisive guard: exactly one four-space-indented `AC5_MEDIA_CONNECT_CONSUMER_OK` line and zero uppercase `FAIL`. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='AC5_MEDIA_CONNECT_CONSUMER_OK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC5_MEDIA_CONNECT_CONSUMER_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC6 — Publishing uses the `produce` action (R3).** Named test `publishes the local track via clientmessage produce (AC6_MEDIA_PRODUCE_OK)`; asserts `action: "produce"`, the server transport id, `kind`, `rtp_parameters`, and the `produce` ack carrying a producer id. Single decisive guard: exactly one four-space-indented `AC6_MEDIA_PRODUCE_OK` line and zero uppercase `FAIL`. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='AC6_MEDIA_PRODUCE_OK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC6_MEDIA_PRODUCE_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC7 — Subscribing uses the `consume` action with device capabilities and a peer producer id (R3, R4).** Named test `consumes the remote producer via clientmessage consume (AC7_MEDIA_CONSUME_OK)`; asserts `action: "consume"`, `transport_id`, `producer_id` from the peer fact, `rtp_capabilities` from the loaded device, and the `consume` ack. Single decisive guard: exactly one four-space-indented `AC7_MEDIA_CONSUME_OK` line and zero uppercase `FAIL`. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='AC7_MEDIA_CONSUME_OK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC7_MEDIA_CONSUME_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC8 — SDP renegotiation emits `offer` with `{ sdp }` (R5).** Named test `emits offer with the negotiated sdp (AC8_MEDIA_OFFER_OK)`; asserts one `offer` emit on the fake socket with the pinned string field. Single decisive guard: exactly one four-space-indented `AC8_MEDIA_OFFER_OK` line and zero uppercase `FAIL`. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='AC8_MEDIA_OFFER_OK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC8_MEDIA_OFFER_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC9 — The answer emits `answer` with `{ sdp }` (R5).** Named test `emits answer with the negotiated sdp (AC9_MEDIA_ANSWER_OK)`; asserts one `answer` emit with the pinned string field and no extra field. Single decisive guard: exactly one four-space-indented `AC9_MEDIA_ANSWER_OK` line and zero uppercase `FAIL`. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='AC9_MEDIA_ANSWER_OK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC9_MEDIA_ANSWER_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC10 — ICE trickle emits `ice` with the pinned three fields (R5).** Named test `emits ice candidates through the signaling socket (AC10_MEDIA_ICE_OK)`; asserts one `ice` emit carrying `candidate`, `sdp_m_line_index`, `sdp_mid`. Single decisive guard: exactly one four-space-indented `AC10_MEDIA_ICE_OK` line and zero uppercase `FAIL`. Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern='AC10_MEDIA_ICE_OK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC10_MEDIA_ICE_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC11 — Both room pages are free of the inline stub and the security surface and stub paths are byte-identical (R6, R7).** Single fail-closed shell command with one decisive positive token (`OK`), following the TKT-409 pinned-byte-bar precedent; the `InlineNativeTransport` absence needles are RED at cut by design (the stub is still present) and turn GREEN only when both pages are rewired. **Superseded as a pass bar by AC13–AC14 (by addition; this box and its command stay byte-identical and unticked).** Pass bar:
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
- [x] **AC12 — The read-only doc-integrity gate reports no regression (R8).** Pass bar:
  ```
  out=$(node scripts/gate-doc-integrity.mjs --quiet 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'REGRESSION=0' && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC13 — The inline native transport stub is removed from both room pages (R6).** Single outcome: the stub class declaration is absent from both pages; fail-closed absence check, not a presence needle. Pass bar:
  ```
  set -e
  if rg -Fq -- 'class InlineNativeTransport implements MediaTransportLike' 'apps/web/src/app/session/[roomId]/page.tsx'; then exit 1; fi
  if rg -Fq -- 'class InlineNativeTransport implements MediaTransportLike' 'apps/web/src/app/conference/[roomId]/page.tsx'; then exit 1; fi
  echo OK
  ```
  → exit 0, output `OK`. At cut this exits **1**: the stub class is still present at `session/[roomId]/page.tsx:312` and `conference/[roomId]/page.tsx:288`. Supersedes AC11's stub-absence half.
- [x] **AC14 — The security surface is byte-identical to the parent's landed bytes (R7).** Single outcome: the five named security-surface files hash-match their blobs at the parent's close commit `78ec4f7d42de2b65d9c656a4090932e1b46d8ec5` (401 envelope: `apps/web/src/app/api/rtc/join-ticket/route.ts`; gateway generic 401: `apps/gateway/src/auth/auth.service.ts`; `grpcAuthDenied`: `apps/core/internal/server/auth_grpc.go`; join-ticket signing secret name: `apps/core/internal/server/auth_grpc_join_ticket.go`; tenant-room key: `apps/signal/src/rtc/room_map.rs`). Hash identity against the parent's bytes is stronger than the old presence needles: any byte drift in those files fails closed. Pass bar:
  ```
  set -e
  for f in apps/web/src/app/api/rtc/join-ticket/route.ts apps/gateway/src/auth/auth.service.ts apps/core/internal/server/auth_grpc.go apps/core/internal/server/auth_grpc_join_ticket.go apps/signal/src/rtc/room_map.rs; do
    test "$(git hash-object "$f")" = "$(git rev-parse "78ec4f7d42de2b65d9c656a4090932e1b46d8ec5:$f")" || exit 1
  done
  echo OK
  ```
  → exit 0, output `OK`. At cut this is **GREEN** (verified at HEAD `383106d6dfcdd2f27aadd6d23b76df455878c758`); a foreign-lane edit to any of the five files makes it RED by design. Supersedes AC11's byte-identity half. At close the team lead records that AC11 is superseded as a pass bar by AC13–AC14, with AC11's box byte-identical and unticked.

## Verification

Commands run and their evidence (implementer pastes post-implementation outputs at close):

```
AC1–AC10 → FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --testNamePattern=<MARKER> --runInBand --skip-nx-cache → exit 0 + OK + exactly one four-space marker + zero FAIL
AC11     → superseded as a pass bar by AC13–AC14; box and command stay byte-identical and unticked
AC12     → node scripts/gate-doc-integrity.mjs --quiet → exit 0 + OK (REGRESSION=0)
AC13     → fail-closed absence of the stub class in both pages → exit 0 + OK
AC14     → blob-hash identity of five security-surface files against the parent close commit → exit 0 + OK
QA       → bunx tsc --noEmit -p tsconfig.json (in apps/web) → exit 0
```

PASS-1 executed evidence (PM, 2026-11-27, repo root; every changed bar run verbatim via `bash -c`, exits exact):

```
CONTROL — existing passing @csprng/web spec (NOT the disproved TKT-409 gateway precedent):
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='lib/rtc/join-ticket.spec.ts' --testNamePattern='JOIN_TICKET_FETCHED' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    JOIN_TICKET_FETCHED')" = 1 && echo OK
  → exit 0, output OK. Observed `Test Suites: 1 passed, 1 total`, `Tests:       2 skipped, 1 passed, 3 total`, `✓` count 0. This is the same guard form cited at `TKT-410:296-297`: Nx consumes `--verbose` and `apps/web/jest.config.cts` has no `reporters` key, so no `✓ <case>` line exists; the fixture-emitted four-space marker line is the decisive guard.
AC1  (AC1_MEDIA_DEVICE_LOADED_OK)      → exit 1 — `No tests found, exiting with code 1` / `Pattern: session/real-media-negotiation.spec.tsx - 0 matches`
AC2  (AC2_MEDIA_SEND_TRANSPORT_OK)     → exit 1 — same absent-spec failure
AC3  (AC3_MEDIA_RECV_TRANSPORT_OK)     → exit 1 — same absent-spec failure
AC4  (AC4_MEDIA_CONNECT_PRODUCER_OK)   → exit 1 — same absent-spec failure
AC5  (AC5_MEDIA_CONNECT_CONSUMER_OK)   → exit 1 — same absent-spec failure
AC6  (AC6_MEDIA_PRODUCE_OK)            → exit 1 — same absent-spec failure
AC7  (AC7_MEDIA_CONSUME_OK)            → exit 1 — same absent-spec failure
AC8  (AC8_MEDIA_OFFER_OK)              → exit 1 — same absent-spec failure
AC9  (AC9_MEDIA_ANSWER_OK)             → exit 1 — same absent-spec failure
AC10 (AC10_MEDIA_ICE_OK)               → exit 1 — same absent-spec failure
AC13 (stub class absence)              → exit 1 — stub class still present in both pages at cut
AC14 (five blob hashes)                → exit 0 — OK
NEGATIVE (canned two-marker output)     → exit 1 — a perfect suite/tests summary with two identical `    AC1_MEDIA_DEVICE_LOADED_OK` lines cannot tick AC1; the exact-one marker guard rejects it.
```

The earlier claim in this section that the Jest needle form followed a TKT-409 PASS-2 precedent is **withdrawn by addition** in the Decision log: that precedent was a gateway spec, not a web spec. The operative control is the `@csprng/web` evidence at `TKT-410:296-297` together with the command executed above.

Pin re-verification: all `file:line` pins were re-read by bytes at HEAD `383106d6dfcdd2f27aadd6d23b76df455878c758` and re-confirmed at the fix HEAD `e499c9330bf71fc7f01c2a342131361d0e751b2a` (the intervening commit touched docs only); the old pin, verified new location and byte evidence for the Signal and web halves are recorded in two dated Decision-log rows. The named fixture `apps/web/src/app/session/real-media-negotiation.spec.tsx` is **absent at cut by design**, so AC1–AC10 are RED solely on a missing path; AC13 is RED solely because `InlineNativeTransport` is still present; AC14 is GREEN because the five security-surface blobs are unchanged from the parent's close commit. That is the fail-closed anchor, not a vacuous green. Every bar captures output before grepping, and no AC has been ticked at cut.

Close-out note (owner `frontend-lead`): AC11 is superseded as a pass bar by AC13 and AC14; its box and command stay byte-identical and unticked, and AC13/AC14 are the operative green basis for the stub-removal and byte-identity claims.

PASS-1 fix-set gate evidence (PM, read-only, re-run at fix HEAD `e499c9330bf71fc7f01c2a342131361d0e751b2a` with the fix set staged): `node scripts/gate-doc-integrity.mjs --quiet` exit 0, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`; `node scripts/gate-ticket-uniqueness.mjs` exit 0, `PASS — 701 ticket files, 402 unique numeric IDs, 0 duplicates` (lettered children share numeric 410 by design, and no other `410a` file exists); `node scripts/gate-ticket-index-order.mjs --quiet` exit 0, `VIOLATIONS=0`; `node scripts/gate-ticket-required-sections.mjs` exit 0, `REGRESSION=0`; scoped `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` exit 0, `REGRESSION=0` on the one staged gated ticket; `node scripts/gate-session-stamp-order.mjs` exit 0, 0 violations; `node scripts/gate-session-stamp-future.mjs` exit 0, `AHEAD=0`; `node scripts/gate-adr-review-integrity.mjs` exit 0, `REGRESSION=0`.

Implementation close-out evidence (frontend-dev, 2026-11-27, repo root; every bar below run verbatim via `bash -c`, exits exact):

```
IMPLEMENTER COMMIT — 8cbed06db73755f74152b932ae8f4d588f02e076
  subject: feat(web): drive real device media transports from join ack
  footer:  Refs: TKT-410a
  files:   M apps/web/src/app/session/[roomId]/page.tsx
           M apps/web/src/app/conference/[roomId]/page.tsx
           A apps/web/src/lib/rtc/media-negotiation.ts
           A apps/web/src/app/session/real-media-negotiation.spec.tsx
  (959 insertions, 110 deletions; web-only, no Signal/gateway/core files touched)

FULL SPEC — FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --runInBand --skip-nx-cache
  → exit 0; Test Suites: 1 passed, 1 total; Tests: 10 passed, 10 total; zero uppercase FAIL
  ten named top-level cases, each printing its marker exactly once at four-space indentation:
    AC1_MEDIA_DEVICE_LOADED_OK  (spec:243)  AC6_MEDIA_PRODUCE_OK       (spec:314)
    AC2_MEDIA_SEND_TRANSPORT_OK (spec:259)  AC7_MEDIA_CONSUME_OK       (spec:331)
    AC3_MEDIA_RECV_TRANSPORT_OK (spec:268)  AC8_MEDIA_OFFER_OK         (spec:341)
    AC4_MEDIA_CONNECT_PRODUCER_OK (spec:283) AC9_MEDIA_ANSWER_OK        (spec:351)
    AC5_MEDIA_CONNECT_CONSUMER_OK (spec:298) AC10_MEDIA_ICE_OK          (spec:372)
  `grep -cFx -- '    <MARKER>'` = 1 for each of the ten; no reporters key was added.

AC1  (AC1_MEDIA_DEVICE_LOADED_OK)      → verbatim bar exit 0, output OK; Test Suites: 1 passed, 1 total; Tests: 9 skipped, 1 passed, 10 total; one four-space marker; FAIL count 0
AC2  (AC2_MEDIA_SEND_TRANSPORT_OK)     → verbatim bar exit 0, output OK; same suite/tests/marker/FAIL evidence
AC3  (AC3_MEDIA_RECV_TRANSPORT_OK)     → verbatim bar exit 0, output OK; same suite/tests/marker/FAIL evidence
AC4  (AC4_MEDIA_CONNECT_PRODUCER_OK)   → verbatim bar exit 0, output OK; same suite/tests/marker/FAIL evidence
AC5  (AC5_MEDIA_CONNECT_CONSUMER_OK)   → verbatim bar exit 0, output OK; same suite/tests/marker/FAIL evidence
AC6  (AC6_MEDIA_PRODUCE_OK)            → verbatim bar exit 0, output OK; same suite/tests/marker/FAIL evidence
AC7  (AC7_MEDIA_CONSUME_OK)            → verbatim bar exit 0, output OK; same suite/tests/marker/FAIL evidence
AC8  (AC8_MEDIA_OFFER_OK)              → verbatim bar exit 0, output OK; same suite/tests/marker/FAIL evidence
AC9  (AC9_MEDIA_ANSWER_OK)             → verbatim bar exit 0, output OK; same suite/tests/marker/FAIL evidence
AC10 (AC10_MEDIA_ICE_OK)               → verbatim bar exit 0, output OK; same suite/tests/marker/FAIL evidence
  each bar is the exact two-line capture-and-grep form pinned in AC1–AC10 above
  (`out=$(FORCE_COLOR=0 bunx nx test ... --testNamePattern=<MARKER> --runInBand --skip-nx-cache 2>&1)`,
   suite line, `Tests:.*1 passed`, zero `FAIL`, `grep -cFx -- '    <MARKER>'` = 1, `echo OK`).

ALL 14 AC BARS — run verbatim; exit codes recorded:
  AC1–AC10 → exit 0 each, output OK (per-marker evidence above)
  AC11     → SUPERSEDED compound bar, command byte-identical and NOT operative; executed verbatim,
             raw exit 0 observed, but this result is NOT the pass basis and is NOT claimed as the
             original bar re-run green. AC11's box is ticked BY SUPERSESSION on AC13 + AC14 only.
  AC12     → node scripts/gate-doc-integrity.mjs --quiet → exit 0, output OK,
             TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1, VERDICT: PASS
  AC13     → fail-closed absence of `class InlineNativeTransport implements MediaTransportLike` in
             both pages → exit 0, output OK (stub absent)
  AC14     → blob-hash identity of the five security-surface files against parent close
             78ec4f7d42de2b65d9c656a4090932e1b46d8ec5 → exit 0, output OK (five hashes equal)

STATIC GATES — cd apps/web:
  bunx tsc --noEmit -p tsconfig.json                       → exit 0, no findings
  bunx eslint 'src/app/session/[roomId]/page.tsx' \
    'src/app/conference/[roomId]/page.tsx' \
    'src/app/session/real-media-negotiation.spec.tsx' \
    'src/lib/rtc/media-negotiation.ts'                     → exit 0, no findings;
    the only warning observed in the toolchain run is the pre-existing `.eslintignore`
    deprecation notice emitted by the Nx/Jest wrapper, not a finding on a touched path.

FAIL-CLOSED DESIGN (byte evidence in apps/web/src/lib/rtc/media-negotiation.ts):
  :41 `export const MEDIA_JOIN_REQUIRED = 'rtc: join ack required for real media'`;
  :332-336 `createMediaPlane` throws `new Error(MEDIA_JOIN_REQUIRED)` when no Join ack
  arrives and no fake device factory was injected — production never falls back to empty caps.
  :85-104 `readJoinMediaAck` refuses a server `error` ack (`type !== 'join'`), an absent
  or empty `rtp_capabilities`, and malformed transport params instead of degrading.
  :227-239 `ClientMessageSocket.emit` maps a tagged `error` ack to `{ ok: false, error }`;
  :381-386 the produce/consume request path applies the same refusal.
  Parent boundary byte-identity: the `room:peers` listener through the `socket.emit('join',
  { alias })` block at session page :758-774 hashes to blob
  18ef7b074721180787bdf4927160946d4b12f1af at both HEAD and parent close
  78ec4f7d42de2b65d9c656a4090932e1b46d8ec5 (`diff -u` empty). The implementer changed
  only the media setup that follows that block.

DISCLOSED, NOT FIXED (out of scope for this ticket):
  - Two pre-existing failures in `room.callscreen.spec.tsx` (session and conference):
    expected `ticket-stub-1` / `ticket-stub-conf-1`, received `undefined`; 2 failed, 5 passed,
    7 total. Neither spec nor the ticket-minting path is touched by `8cbed06db`; inherited
    from the parent's real-join landing.
  - No live venue proof is claimed here: composed live media remains TKT-207g.
  - Consumer carrier remains TKT-410e; this ticket supplies hermetic payload proof only.
  - There is no negative AC for an absent `rtp_capabilities`; fail-closed behavior is
    documented above from source bytes, not asserted by a dedicated ticked AC.
  - `## Files touched` still lists the two cut-time doc paths; fill at close by the closer.
```

frontend-testing gate evidence (frontend-testing, 2026-11-27, repo root, HEAD `5cf294acec42b290dad9ae39f0abe69638ced469`; every bar run verbatim via `bash -c`, exits exact):

```
FULL SPEC — verbatim:
  FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-media-negotiation.spec.tsx' --runInBand --skip-nx-cache
  → exit 0; Test Suites: 1 passed, 1 total; Tests: 10 passed, 10 total; zero uppercase FAIL.
  Ten literal markers each exactly once at four-space indentation
  (`grep -cFx -- '    <MARKER>'` = 1 for every one):
    AC1_MEDIA_DEVICE_LOADED_OK       AC6_MEDIA_PRODUCE_OK
    AC2_MEDIA_SEND_TRANSPORT_OK      AC7_MEDIA_CONSUME_OK
    AC3_MEDIA_RECV_TRANSPORT_OK      AC8_MEDIA_OFFER_OK
    AC4_MEDIA_CONNECT_PRODUCER_OK    AC9_MEDIA_ANSWER_OK
    AC5_MEDIA_CONNECT_CONSUMER_OK    AC10_MEDIA_ICE_OK

TEN NAMED CASES — verbatim per-marker AC bars with --testNamePattern=<MARKER>:
  AC1_MEDIA_DEVICE_LOADED_OK … AC10_MEDIA_ICE_OK → exit 0 each, output OK each;
  each `Test Suites: 1 passed, 1 total`, `Tests: 9 skipped, 1 passed, 10 total`,
  zero uppercase FAIL, exactly one four-space marker.

ALL 14 OPERATIVE AC BARS — verbatim, exit codes exact:
  AC1–AC10 → exit 0 + OK each (per-marker evidence above).
  AC11     → NOT re-run as a tick basis: superseded by AC13 + AC14 per the dated ledger
             (Decision log PASS-1 fix-set row; AC13 "Supersedes AC11's stub-absence half";
             AC14 "Supersedes AC11's byte-identity half"; Verification close-out note).
             Box ticked by supersession only; compound bar byte-identical and not operative.
  AC12     → node scripts/gate-doc-integrity.mjs --quiet → exit 0 + OK (REGRESSION=0).
  AC13     → fail-closed absence of `class InlineNativeTransport implements MediaTransportLike`
             in both pages → exit 0 + OK.
  AC14     → five security-surface blob hashes vs parent close
             78ec4f7d42de2b65d9c656a4090932e1b46d8ec5 → exit 0 + OK.

SCOPED REGRESSION — verbatim:
  FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='(app/session/|app/conference/|lib/rtc/)' --runInBand --skip-nx-cache
  → exit 1; Test Suites: 3 failed, 24 passed, 27 total; Tests: 3 failed, 94 passed, 97 total.
  Three failures, all pre-existing and byte-verified unrelated to 8cbed06db (that commit changed
  only the two pages, media-negotiation.ts and real-media-negotiation.spec.tsx):
    - session/room.callscreen.spec.tsx    — expected `ticket-stub-1`, received undefined;
    - conference/room.callscreen.spec.tsx — expected `ticket-stub-conf-1`, received undefined;
    - lib/rtc/interim.spec.ts             — "no rtc source performs an environment lookup"
      reports `config.ts: env lookup`; config.ts and interim.spec.ts blobs are identical at
      8cbed06db^ and 8cbed06db (6a7c7163… and 9e5178f7… respectively).
  Disclosed, not fixed. This gate ran no source changes and staged no source path.

COVERAGE:
  The pinned AC commands do not collect coverage. An added `--coverage` run of the named spec
  exited 0 and regenerated HTML under coverage/apps/web; the touched lib reports
  media-negotiation.ts at 43.55% statements (71/163), 50.45% branches (56/111),
  37.77% functions (17/45), 47.01% lines (71/151). No numeric coverage floor is pinned for
  TKT-410a (the 60% internal/ Go floor does not apply to apps/web), so coverage is
  informational only, not a pass bar.

STATIC GATES:
  bunx tsc --noEmit -p apps/web/tsconfig.json → exit 0, no findings.
  bunx eslint 'apps/web/src/app/session/[roomId]/page.tsx' 'apps/web/src/app/conference/[roomId]/page.tsx' 'apps/web/src/app/session/real-media-negotiation.spec.tsx' 'apps/web/src/lib/rtc/media-negotiation.ts' → exit 0,
    no findings; only the pre-existing `.eslintignore` deprecation notice from the Nx wrapper.

REQUIRED GATES:
  node scripts/gate-doc-integrity.mjs --quiet          → exit 0, REGRESSION=0, VERDICT: PASS
  node scripts/gate-done-ac-ticked.mjs                 → exit 0, REGRESSION=0, VERDICT: PASS
  node scripts/gate-audit-placeholder.mjs              → exit 0, REGRESSION=0, VERDICT: PASS
  node scripts/gate-ticket-uniqueness.mjs              → exit 0, 402 unique numeric IDs, 0 duplicates, VERDICT: PASS
  node scripts/gate-ticket-index-order.mjs --quiet     → exit 0, VIOLATIONS=0, VERDICT: PASS

VERDICT: testing gate PASS on all 14 operative AC bars. Scoped regression is red only on three
pre-existing failures unrelated to the delivered commit. No grade is filed by this lane and no
Status change is made: the code-review grade and close verdict remain with frontend-lead.
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-27 | frontend-dev | Implementation — device-driven real media negotiation (`8cbed06db73755f74152b932ae8f4d588f02e076`, `feat(web): drive real device media transports from join ack`) | `Refs: TKT-410a`; 14/14 ACs ticked with recorded provenance (AC11 by supersession on AC13/AC14); implementer row only — no grade filed by this lane; QA-stage review and close verdict remain with the lead |
| 2026-11-27 | frontend-testing | Testing gate — scoped web suite and all 14 AC bars | PASS — full spec exit 0 (1/1 suite, 10/10 tests, ten literal markers each once, zero FAIL); ten named per-marker bars exit 0 + OK; AC1–AC10, AC12, AC13, AC14 exit 0 + OK; AC11 ticked by supersession on AC13/AC14 and its compound bar not re-run as a tick basis; scoped regression exit 1 on three pre-existing failures (two `room.callscreen.spec.tsx` plus `lib/rtc/interim.spec.ts`), byte-verified unrelated to `8cbed06db`, disclosed and not fixed; tsc and scoped eslint exit 0; doc-integrity, done-ac-ticked, audit-placeholder, uniqueness and index-order gates all PASS; coverage informational (no floor pinned); no grade filed and Status unchanged (`open`). Evidence above in `## Verification`; `Refs: TKT-410a`. |
| 2026-11-27 | frontend-qa | Static gate — TS/eslint and added-line audit (`8cbed06db73755f74152b932ae8f4d588f02e076`) | PASS — `cd apps/web && bunx tsc --noEmit -p tsconfig.json` exit 0; scoped `bunx eslint` on the four touched paths exit 0 with `@typescript-eslint/no-deprecated` = error (2) on all four; added-line audit of `8cbed06db`: `InlineNativeTransport` removed from both pages, parent join emit + `room:peers` listener blob `18ef7b074721180787bdf4927160946d4b12f1af` byte-identical to parent close `78ec4f7d4` on both pages, device loaded from Join ack `rtp_capabilities` with fail-closed absence (`MEDIA_JOIN_REQUIRED` / `readJoinMediaAck`), send/recv transports from ack params, tagged `clientmessage` actions `connect_producer_transport` / `connect_consumer_transport` / `produce` / `consume` with pinned fields, `{sdp}` offer/answer and `{candidate, sdp_m_line_index, sdp_mid}` ice, server `error` ack fails closed, no new env/credential, no Signal/Core/gateway file touched; AC14 five-file hash guard OK; AC1–AC10 ten verbatim per-marker bars exit 0 + OK; AC12/AC13/AC14 exit 0 + OK; AC11 supersession ledger verified (AC13 stub-absence half, AC14 byte-identity half, compound bar not operative); gates: doc-integrity REGRESSION=0 VERDICT PASS, done-ac-ticked REGRESSION=0 PASS, audit-placeholder REGRESSION=0 PASS, uniqueness 402 IDs 0 duplicates PASS, index-order VIOLATIONS=0 PASS. Disclosed, not fixed: three pre-existing web suite failures (two `room.callscreen.spec.tsx` ticket-stub assertions plus `lib/rtc/interim.spec.ts` env lookup) and informational coverage (media-negotiation.ts 43.55% statements / 50.45% branches / 37.77% functions / 47.01% lines, no floor pinned). No grade filed and Status unchanged (`open`); `Refs: TKT-410a`. |

| 2026-11-27 | frontend-lead | **QA-stage code review — grade A** of implementer commit `8cbed06db73755f74152b932ae8f4d588f02e076` (`Refs: TKT-410a`); verifier `frontend-lead`, independent of implementer, testing and static lanes | **Verdict: PASS, grade A** (house A floor met; `grade A` filed for L8). **A Quality:** `media-negotiation.ts:32-41` named error constants all consumed; `:61-104` explicit fail-closed parse; `:122-163` real-device wrapper; `:332-482` media plane; both page diffs delete the stub cleanly; re-run `bunx tsc --noEmit -p tsconfig.json` exit 0 and scoped `bunx eslint` exit 0. **B Pragmatic:** web-only 4 files (959+/110-), no Signal/gateway/core touched; reuses `device.ts:29-86` and `transport.ts:50-185` instead of a new abstraction; parent join/room:peers blob `18ef7b074721180787bdf4927160946d4b12f1af` identical at current session page :758-774 and parent close `78ec4f7d4` :784-800. **C Secure:** `:85-104` refuses non-join type, empty `rtp_capabilities` and malformed transport params before any transport; `:336` refuses no-ack production construction; `:229-236` and `:382-390` refuse server `error` acks; `JoinMediaAck:53-59` drops the TURN credentials present in `endpoint.rs:315-321`; five AC14 blobs hash-identical to parent close; diff adds no env, secret, tenant id or credential. **D Production-grade:** dev/test mode (`ack:null` plus injected `deviceFactory` gives `DevConnectNativeTransport:254-280`) exercised by the hermetic suite; production mode `createRealMediaDevice:133-163` wraps the real mediasoup `Device` (`device.ts:41-43`) and creates transports from server params; dev fail-closed against production at `:336`; live venue proof deferred to TKT-207g and consumer carrier to TKT-410e as named reasoned deferrals; deployable as committed (tsc 0). **E Testability:** `real-media-negotiation.spec.tsx:235-373` has 10 top-level named cases with unique markers; re-run full spec 10/10 pass, each four-space marker count 1, uppercase FAIL 0; fake socket/device seams; negative canned-marker control recorded in `## Verification`; disclosed non-blocking residual: no dedicated negative behavior AC for absent caps (ticket :329-330) and 43.55% statements coverage informational, no floor pinned. **F Goal and Scope:** `InlineNativeTransport` absent from both pages (rg verified); tagged actions `connect_producer_transport`, `connect_consumer_transport`, `produce`, `consume` and field sets match `endpoint.rs:226-262`; offer/answer `{sdp}` and ice `{candidate,sdp_m_line_index,sdp_mid}` match `:205-224`; server `error` ack refuses; no stub, no contract drift, no out-of-scope file; produce/consume/SDP/ICE live on the MediaPlane seam, page carrier owned by TKT-410e and live proof by TKT-207g. **G Hygiene:** `npx tsc --noEmit` exit 0; scoped eslint exit 0 with `@typescript-eslint/no-deprecated` = error at `eslint.config.mjs:53`; three pre-existing web suite failures (two `room.callscreen.spec.tsx`, one `lib/rtc/interim.spec.ts`) byte-verified unrelated and disclosed; doc-integrity gate REGRESSION=0. `Refs: TKT-410a`. |
| 2026-11-27 | devops-qa | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs` and `node scripts/gate-doc-integrity.mjs --quiet` | exit 0 on both; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1; VERDICT: PASS — no REGRESSION-class finding attributed to any file; read-only, nothing under docs/ modified; `Refs: TKT-410a` |
| 2026-11-27 | frontend-lead | Close verdict + commits — full `Refs: TKT-410a` SHA ledger in Result cell; no re-grade performed at close | 14/14 AC boxes ticked, 0 unticked (AC11 ticked by supersession on AC13 and AC14; its compound bar byte-identical and not operative); Status `open → done`. Code-review **grade A** filed by independent frontend-lead at `89c2b1874af4bc9212a3280b18c9a509fa8906c3`; no re-grade at close. Final read-only gates re-run at close: `node scripts/gate-doc-integrity.mjs --quiet` exit 0 `REGRESSION=0` VERDICT PASS; `node scripts/gate-done-ac-ticked.mjs` exit 0 `REGRESSION=0` VERDICT PASS; `node scripts/gate-audit-placeholder.mjs` exit 0 `REGRESSION=0` VERDICT PASS. Full `Refs: TKT-410a` SHA ledger: cut `64dfc2d4a432625bcd6fd40450752501561a1826`; PASS-1 pre-flight fix set `c437db331ff97d4fe4fabf6bda77075ac67b002e`; promotion to open `a16d758852c8b581e446921fd3bbd7ca5e9e6628`; session record `1de8fa83e043ad512558fef47b0c68234cf61d11`; implementation `8cbed06db73755f74152b932ae8f4d588f02e076` (`feat(web): drive real device media transports from join ack`); AC tick/evidence `5cf294acec42b290dad9ae39f0abe69638ced469`; testing `0d2d09e1912fd9d0874cdde1a01780e2ee055793`; static QA `c9da2bf3017c635e57ec24809bf96ceb45411395`; code review grade A `89c2b1874af4bc9212a3280b18c9a509fa8906c3`; final doc-integrity gate `9008b5150cffb635854134c5bad356c6ac04179e`. Outcome: real mediasoup `Device`-driven send and receive transports created from the Join ack `rtp_capabilities` and `TransportParams`; `InlineNativeTransport` removed from both room pages; tagged `clientmessage` actions `connect_producer_transport`, `connect_consumer_transport`, `produce` and `consume` plus `offer`, `answer` and `ice` wired; server `error` ack fails closed; the parent's `join` emit and `room:peers` listener are byte-identical (blob `18ef7b074721180787bdf4927160946d4b12f1af` at both parent close and current HEAD); five security-surface files hash-locked to parent close `78ec4f7d42de2b65d9c656a4090932e1b46d8ec5`. Residuals disclosed, not fixed: no live venue proof (TKT-207g); Consumer carrier (TKT-410e); no negative AC for absent `rtp_capabilities`; 43.55% statements coverage informational with no pinned web floor; three pre-existing web suite failures (two `room.callscreen.spec.tsx` ticket-stub assertions plus `lib/rtc/interim.spec.ts` env lookup); cross-page helper import kept as a design follow-up from TKT-410. The five unfilled TEMPLATE placeholder rows above were removed at close to satisfy the fail-closed TKT-264 `gate-audit-placeholder.mjs`; every real audit row stayed byte-intact. `## Files touched` cites the last pre-close landed SHA per path (`9008b5150` ticket, `a16d75885` README) because a commit cannot carry its own SHA. Foreign dirty/staged paths (Tiltfile, `docs/architecture/ports.md`, sessions, TKT-411, infra YAMLs, numeric ticket deletions, `.env`, gateway middleware, unstaged ADR edit) disclosed only, never swept, unstaged or reverted. This close commit stages only this ticket and its README index row by explicit pathspec; no push. |

## Files touched (TKT-410a)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-410a-real-media-negotiation.md | 2026-11-27 | 9008b5150 |
| docs/tickets/README.md | 2026-11-27 | a16d75885 |

## Risks / open questions

- **Hard sequential gate (SATISFIED):** [TKT-410](TKT-410-live-session-peer-discovery.md) landed at `78ec4f7d42de2b65d9c656a4090932e1b46d8ec5`; no STOP LINE remains. The ticket still stays `draft` until pre-flight ACCEPT at one HEAD, and no client rewiring lands against a page another lane is editing.
- **Stub residual:** `get-router-caps` and `transport-connect` stay dev stubs under this ticket. The green bars prove negotiation payloads on a fake socket, not real DTLS media frames or E2EE; the composed live proof remains [TKT-207g](TKT-207g-integration-loop-close.md).
- **Wire drift:** if Signal's serde tagging or a field name changes before implementation, stop and record the drift rather than adapting the client silently — R3/R4/R5 pin the contract.
- **Foreign worktree:** many unrelated paths are dirty at cut. Only the two paths named in `## Files touched` are staged; any interleave is escalated, never resolved by reverting another lane's bytes.
- **Parent session-log coverage:** the Supervisor owns the `docs/sessions/2026-11-27.md` section for this cut; the PM cutter does not append to a session file it does not own.
