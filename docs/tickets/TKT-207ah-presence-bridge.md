<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Presence bridge — Signal room join/leave → Core → `SessionJoined`/`SessionLeft` on the running `LiveSessionWorkflow`

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, security, booking
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); security (review, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Depends on:** TKT-207 (parent), TKT-207c (Signal room lifecycle join/leave hooks), TKT-207r (JetStream durable room state / `SessionState.peers`), TKT-207ab (Core JetStream consumer + tenant context), TKT-207z (`LiveSessionWorkflow` signal channels and grace timer). ADR-052 is `accepted`; no dependency on its implementation slices beyond those named.
- **Depended on by:** none yet.
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Governing ADR:** [ADR-052](../adr/ADR-052-live-session-ownership.md) D7 (Temporal is lifecycle hardening, media stays Temporal-free) and D10 (money/saga timers stay in Temporal; triggers ride JetStream); [ADR-051](../adr/ADR-051-live-session-workflow.md) D6 (closed signal set plus exactly one re-verified opaque participant id); [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) is observed as the live roster owner (ADR-022a D1) and is not amended here.

## Goal

A real Signal room join or leave becomes a verified `SessionJoined` or `SessionLeft` signal on the already-running `LiveSessionWorkflow`, so the workflow's grace timer follows real peers: a last verified leave arms it and a verified rejoin cancels it. The carrier crosses from Signal to Core over the existing JetStream `LIVE_SESSION` stream with an opaque participant id only; Core re-verifies tenant context, the recorded job and the participant against the authoritative booking row before forwarding, and no event that cannot be verified changes workflow state. No fourth Temporal signal, no new transport, no new credential, no PII and no mint predicate are introduced.

## Requirements

- **R1 — Display-safe presence carrier from existing hooks.** Signal publishes a presence event only from its existing successful join and leave paths. The carrier contains one opaque participant id, the tenant scope, the booking/session reference and an event kind; it carries no name, email, role, ticket, token, peer count used as a predicate, or any other PII. It rides an existing JetStream subject under the existing `LIVE_SESSION` stream with no new transport and no new credential. Supersedes: none.
- **R2 — Verified Core forwarding.** Core forwards a presence carrier only after the fixed tenant-context verification and a successful lookup of the recorded `(tenant_id, booking_id)` job, and only after re-verifying the opaque participant id against the authoritative tenant-scoped booking row. A missing tenant context, missing job, missing signaller, missing verifier or unverified participant yields no signal. Supersedes: none.
- **R3 — Closed signal set.** Forwarding uses only the existing `SessionJoined` / `SessionLeft` signals with the existing closed `LiveSessionSignal` payload (including exactly one opaque participant id). No fourth signal name, no new payload field, no workflow start from a presence event and no mint change. Supersedes: none.
- **R4 — Fail-closed replay and forgery handling.** A duplicate, replayed, forged or leave-without-join carrier changes no workflow state and records no presence; every missing required atom refuses before any signal is sent. Supersedes: none.
- **R5 — Hermetic end-to-end grace proof.** In one in-process test with no live venue, a verified leave from the last present participant arms the workflow's existing `:grace` timer and a verified rejoin cancels it, using the workflow's own `present` map and existing timer behavior. Supersedes: none.

## Background / context

The two halves exist and are not connected:

- `apps/core/internal/session/workflow.go:54-56` declares the closed signal names `SessionJoined`, `SessionLeft`, `SessionEnded`; `:317-318` and `:402-403` receive the first two; `:488` and `:515` handle them; `:517-526` arms the `:grace` timer when `present` becomes empty and `:511-514` cancels it on a join. The workflow already re-verifies `sig.ParticipantID` against the row's participant pair at `:477-481` before acting.
- `apps/signal/src/rtc/signaling/jetstream_lifecycle.rs:93-119` pins `SessionState.peers: Vec<String>` and `peer_count()`; Signal owns the room lifecycle (`handle_join` / `leave` / `on_disconnect` in `apps/signal/src/rtc/signaling/endpoint.rs`) and the verified peer identity (`peer_id = claims.sub`, `tenant = claims.tenant`, `room = claims.aud`, `endpoint.rs:411-413`). `apps/core/internal/server/auth_grpc_join_ticket.go:162-169` shows the opaque `sub` carried into the join ticket.
- There is **no production emitter** for `SessionJoined` / `SessionLeft`: the only `SessionEnded` carrier is the TKT-207ab consumer's cancel branch (`apps/core/internal/server/live_session_trigger.go:468-520`), and `session.ReconciliationSignalForEvent` (`workflow.go:65-70`) maps only `BookingCancelled`. The workflow-side grace timer therefore never follows real peers; only `tenant.sessions` writer, no-show and slot-end timers are live.
- The existing carrier lane is `LIVE_SESSION` (`live_session_trigger.go:62,91,99-123`): subjects `live.session.>`, explicit ack, `Nats-Msg-Id` dedup, durable `live-session-trigger-core`, event type read from the `event_type` header at `:833`, payload `liveSessionPayload { booking_id, tenant_id }` at `:418-421`. The relay publishes to `live.session.<tenant>` at `:126-128,701-709`. A narrower subject under the same prefix is consistent and needs no new stream or consumer.
- Signal already has the NATS/JetStream client at HEAD (`apps/signal/src/rtc/signaling/jetstream_lifecycle.rs:76-86`, `connect_jetstream` with existing `NATS_TLS_CA`; `apps/signal/Cargo.toml:42` pins `async-nats 0.50.0` with `jetstream`/`kv`). There is no Temporal dependency in `apps/signal`, and none is added here.
- [TKT-207af](TKT-207af-signal-room-presence-event.md) is a **different** presence fact: a display-only socket event `room:state` with `{ room_id, peer_count }` for the web session card. This ticket does not reuse, widen or rename that event; it publishes a separate JetStream carrier for workflow lifecycle. Room state remains Signal's; Core remains the tenant verifier and Temporal forwarder; the workflow remains the session-state and grace-timer owner.

## Scope

- In scope:
  - Signal emits a join/leave presence carrier from the existing `handle_join` and `leave` paths through a narrow publisher seam on the existing JetStream context (in-memory fake in tests, real context in production).
  - Core's TKT-207ab tenant-scoped consumer maps the two carrier kinds through the existing closed-signal mapper and forwards `SessionJoined` / `SessionLeft` to the already-running workflow via the recorded job's workflow id, after participant re-verification.
  - A fail-closed process-local join/leave gate for duplicates, replayed leaves and leave-without-join; no signal on any missing atom.
  - Hermetic Rust and Go tests plus the scoped static gates; ticket Decision log, parent map, index row and session record.
- Out of scope / non-goals:
  - A new wire/proto field, `rtc.proto` resurrection, public API, Gateway/BFF route, schema, migration, new JetStream stream, new consumer, new credential or new environment variable.
  - Session binding or mint predicate (ADR-052 D5 / ADR-051 Deferred row 3), ADR edits, ADR-022b changes, no-show attribution changes, room teardown grace semantics (TKT-207q) and the display-only socket event (TKT-207af / TKT-207ag).
  - Changes to the booking-detail Join button (TKT-207ad) or to the workflow's own state machine and timer logic (TKT-207z owns both; this lane only sends its existing signals).
  - Live-venue proof; every bar here is hermetic.

### Boundary table

| Interface consumed | This ticket's half | Owning ticket's half |
| ------------------ | ------------------ | -------------------- |
| `RoomLifecyclePort` join/leave paths (`apps/signal/src/rtc/signaling/endpoint.rs`) | Publish the presence carrier after a successful mutation; never change join/leave semantics | TKT-207c / TKT-207r own the lifecycle and its JetStream state; unchanged here |
| `connect_jetstream` / `NATS_TLS_CA` (`jetstream_lifecycle.rs:76-86`) | Reuse the existing context and CA for the publish; add a fake publisher behind the seam for tests | TKT-207s owns the CA loader; unchanged here |
| `LIVE_SESSION` stream `live.session.>` (`live_session_trigger.go:62,91`) | Publish one narrow subject under the existing prefix; add no stream, consumer or credential | TKT-207ab owns the stream/consumer configuration; unchanged here |
| `session.ReconciliationSignalForEvent` (`workflow.go:65-70`) | Extend it with exactly two presence carrier kinds mapping to the two existing signals | TKT-207z owns the closed signal set and the workflow body; no new signal is added |
| `scope.Lookup` / `signalLiveSessionEnded` (`live_session_trigger.go:485,468`) | Add the sibling presence forwarder using the same verified tenant context and job lookup | TKT-207ab owns the tenant-context and job carriers; unchanged here |
| `session.LiveSessionService.LoadBooking` / `BookingSnapshot` (`internal/session/service.go:452`, `:73`) | Call the existing tenant-scoped read through a narrow deps function to verify the participant id | TKT-207z owns the booking-read activity; no new read path or schema |
| `SessionJoined` / `SessionLeft` channels and grace timer (`workflow.go:317-318,488-526`) | Send only these existing signals with the closed payload | TKT-207z owns the workflow state machine; no workflow edit under this footer |

## Implementation details

- **Subject** — the literal prefix `live.session.presence.` plus `<tenant_id>` plus `.` plus `<booking_id>`, e.g. `live.session.presence.<tenant-uuid>.<booking-uuid>`. This is under the already-configured `LIVE_SESSION` subject `live.session.>` (`live_session_trigger.go:91`); the Core consumer's existing `PullSubscribe` on that subject sees it without any new stream, consumer or subscription. The id in the last token is the booking id, which ADR-052 D8 pins as the room id; Core's `scope.Lookup` is the only place that resolves it to the recorded `session_id` and workflow id. Signal never learns or invents a `session_id`.
- **Payload** — one closed JSON object with exactly four fields: `tenant_id` (string UUID from the verified ticket tenant), `booking_id` (string UUID, the ticket room id), `participant_id` (opaque string, the ticket `sub`), `kind` (string literal `join` or `leave`). No other field is serialized; no name, email, role, count, timestamp, token or ticket. `liveSessionPayload` at `live_session_trigger.go:418-421` ignores the extra fields; the presence branch reads only these four.
- **Headers** — `tenant_id` (same UUID), `event_type` = `SessionPresenceJoined` or `SessionPresenceLeft`, and `Nats-Msg-Id` = `presence:<booking_id>:<participant_id>:<kind>`. The two event-type names are new **JetStream carrier kinds**, not Temporal signals; the three Temporal signal names stay byte-identical.
- **Signal publisher seam** — add a narrow publisher port on the signaling state (for example `PresencePublisher::publish(kind, tenant_id, booking_id, participant_id)`) next to `RoomLifecyclePort` in `apps/signal/src/rtc/signaling/mod.rs`. The no-infra dev/test implementation records the published message in memory; the production implementation uses the existing `connect_jetstream` context and the pinned subject/headers above. A nil or unavailable publisher fails closed (no publish, no lifecycle change) and the fake is refused in production by construction (only the production composition wires the real publisher). Publish only after `room_lifecycle.join` succeeds in `handle_join`, and after the existing dispose/`leave` path completes in the `leave` handler; do not add an `on_disconnect` emit here.
- **Core mapper seam** — in `apps/core/internal/session/workflow.go` add carrier constants `EventSessionPresenceJoined = "SessionPresenceJoined"` and `EventSessionPresenceLeft = "SessionPresenceLeft"`, extend `ReconciliationSignalForEvent` with exactly those two cases returning `SignalSessionJoined` / `SignalSessionLeft`, and add `IsPresenceEvent(eventType string) bool` so the consumer classifies the carrier without duplicating literals. The confirm case still maps to no signal and the cancel case still maps to `SessionEnded`; the Temporal signal-name set remains `{SessionJoined, SessionLeft, SessionEnded}`.
- **Core forwarder seam** — add `signalLiveSessionPresence(ctx, deps, tenantID, bookingID, participantID, eventType)` beside `signalLiveSessionEnded` in `apps/core/internal/server/live_session_trigger.go`, and a presence branch in `processLiveSessionMessage` using `session.IsPresenceEvent`. The forwarder reuses `resolveLiveSessionTenant`, `deps.openScope` and `scope.Lookup` in the same order as the `SessionEnded` branch; a missing signaller, tenant context, scope opener or job is a refusal or a no-op, never a workflow start.
- **Participant verification seam** — add one narrow deps function (for example `verifyPresenceParticipant func(ctx context.Context, tenantScope string, bookingID, participantID uuid.UUID) (bool, error)`) backed by `session.LiveSessionService.LoadBooking` and `BookingSnapshot.ProviderID` / `ConsumerID` from the authoritative tenant-scoped row. It returns true only for an exact match of one of those two opaque ids. A nil verifier, a read error or a non-match sends no signal. No new SQL, no new column, no public endpoint; the workflow's own `:477-481` re-check remains the second line of defense.
- **Duplicate / replay gate** — keep a process-local map in the consumer keyed by `(tenant_scope, booking_id, participant_id)`. A `join` is accepted only when the key is absent and is recorded only after a successful `SignalWorkflow`; a `leave` is accepted only when the key is present and is removed only after a successful signal. A repeated join, a leave without a recorded join and a replayed leave are dropped before any signal. The JetStream `Nats-Msg-Id` dedup window is the first layer; this gate is the second and its process-local nature is recorded as a risk, not hidden.
- **Signal → Core immutability** — Signal never imports a Temporal SDK, never resolves a workflow id and never calls Temporal directly; Core resolves the workflow id only from the recorded job and owns every `SignalWorkflow` call. The presence carrier is a lifecycle trigger only (ADR-052 D7/D10): it never gates join admission, minting, no-show attribution or session-row writes.
- **Tests** — `apps/signal/tests/rtc_presence_bridge.rs` (in-memory publisher, exact subject/keys/headers, join and leave emit, no PII), `apps/core/internal/server/live_session_presence_test.go` (verified forward, fail-closed replay/forgery/leave-without-join, fakes for tenant context, job lookup, booking read and signaller), and a new `TestLiveSessionWorkflowPresenceGrace` in `apps/core/internal/session/live_session_test.go` using the existing deterministic Temporal test harness. No live NATS, Postgres, Temporal server, port or venue.
- **Boundary** — every consumed-interface split is in the boundary table above; no contract decision is left to the implementer.
- **Participant-id carrier contract (added; AC12)** — extend `liveSessionPayload` (`apps/core/internal/server/live_session_trigger.go:418-421`) with an `opaque string` `participant_id` field; `consumeLiveSessionMessage` (`:819-834`) passes that string to a new narrow mapper signature, and `processLiveSessionMessage` (`:513`) — or its presence-specific sibling — forwards it to `signalLiveSessionPresence` on the verified TenantContext. No `uuid.UUID` appears on the participant-id path: the id stays byte-exact `string` from Signal `peer_id` to `LiveSessionSignal.ParticipantID`, and the sole `uuid.Parse` at `:828` is the pre-existing `booking_id` parse and must never be applied to `participant_id`. The earlier `uuid.UUID` verifier-signature example above is SUPERSEDED at close by the string contract in the next bullet (TKT-155g precedent); the original line stays as landed history.
- **Opaque string verifier contract (added; AC13)** — `BookingSnapshot.ProviderID` / `ConsumerID` are `string` (`apps/core/internal/session/service.go:76-77`), `LiveSessionSignal.ParticipantID` is `string` (`apps/core/internal/session/workflow.go:103`) and Signal `peer_id` is `String` set from `claims.sub` (`apps/signal/src/rtc/signaling/endpoint.rs:150,411`). The verifier compares opaque strings byte-exactly with no parse step and no UUID typed value; any non-matching id is refused before a signal is sent. A nil verifier, a read error or a non-match still sends nothing.
- **Exact publish points (added; AC14)** — Signal emits a presence carrier only on the successful `ServerMessage::Join` return (`endpoint.rs:712-720`, after room join, TURN mint and both transport creations succeed); every `handle_join` error branch at `endpoint.rs:662,668-678,682-697` MUST NOT emit. On leave, it emits only on `Ok(LeaveResult::…)` from `handle_leave` (`:926,:933,:938`); the `Err(PeerNotInRoom)` branch at `:943-945` MUST NOT emit. `on_disconnect` (`:634`, sharing `dispose_peer` at `:887-909`) is a real leave path in Signal but is excluded from this ticket's presence publish; see the added Decision row and Risk R6 for the disclosed grace gap.
- **Environment allowlist (added; AC15)** — the pinned allowlist under this footer is exactly `NATS_TLS_CA`; no other `NATS_*` name and no newly added `env::var("…")` or `os.Getenv("…")` literal may land in `apps/signal` or the Core presence paths. The original AC8 probe is landed byte-identical text: its case-insensitive `rg -i` match paired with a case-sensitive `rg -v 'NATS_TLS_CA'` is a case-sensitivity asymmetry that stands as landed history and is not edited here; AC15 is the added symmetric probe.

- **Presence publisher selection (added; AC16)** — by addition: the in-memory publisher remains the hermetic-test implementation only; the real dev runtime uses the already-selected JetStream path when `SIGNAL_JETSTREAM_URL` is set, through `create_signaling_state_jetstream` over the same JetStream context the lifecycle uses. No change to the `SIGNAL_JETSTREAM_URL` gating in `apps/signal/src/initializers/initialize_socketio.rs` is in scope — that selector is owned by TKT-207r and is consumed as-is here. Unset or empty selects the in-memory publisher; a set-but-unreachable URL fails closed, with no silent downgrade. This note supplements the publisher-seam bullet above and AC1/AC2; no original bullet, AC or decision row is edited.
- **Room lifecycle and publisher share one selector (added; AC17)** — by addition, correcting the presence-only note above: `SIGNAL_JETSTREAM_URL` selects the live-session ROOM LIFECYCLE and the presence publisher together, not the publisher alone. `apps/signal/src/rtc/signaling/endpoint.rs:1016-1037` builds `JetStreamRoomLifecycle::connect(...)` and `JetStreamPresencePublisher::new(context)` from one cloned JetStream context; `initialize_socketio.rs:122-148` routes a non-empty URL there and refuses to serve on a connect error. Unset or empty keeps the in-memory lifecycle/publisher pair for hermetic boots and tests; the in-memory publisher remains test-only. Precision for the test: `room_lifecycle.is_jetstream()` (`signaling/mod.rs:94`, `jetstream_lifecycle.rs:879`) identifies the adapter CLASS and is true in both compositions, so the live-vs-in-memory discriminator must also assert `is_live_kv()` (`jetstream_lifecycle.rs:626`) and the publisher's concrete Debug name. No selector code change is in scope; only the dev venue URL value is corrected, outside this file.

- **Boolean store-default flag (added; AC18–AC22; final ruling, supersedes the URL-only selector notes above at close)** — by addition: the tri-state `ROOM_LIFECYCLE_STORE` draft was superseded by the user before any byte landed, and the operative selector is `USE_JETSTREAM_STORE_DEFAULT`, read at the Signal composition seam immediately beside `std::env::var("SIGNAL_JETSTREAM_URL")` in `apps/signal/src/initializers/initialize_socketio.rs:128` (byte-verified at HEAD via `git show HEAD:<path>`; no working-tree copy of that file is read, staged or edited by this lane). ONE value selects BOTH the room lifecycle and the presence publisher: `create_signaling_state_jetstream` builds `JetStreamRoomLifecycle` plus `JetStreamPresencePublisher` over one cloned JetStream context (`endpoint.rs:1016-1037`); there is no independent publisher override. Closed vocabulary: byte-exact lowercase `true` and `false` only — `TRUE`, `1`, `yes` and every other value refuse to serve (fail-closed, no defaulting); unset or empty is `false`. `true` at the non-production seam selects live KV plus the JetStream publisher using the existing `SIGNAL_JETSTREAM_URL` carrier; a missing URL or a connect failure is FATAL / refuse-to-serve, never a silent in-memory downgrade. Byte check on the URL carrier: `NATS_URL` appears only in `apps/signal/env.example:14` and `apps/signal/scripts/dev.sh:33,66,74` at HEAD and is read by NO `env::var` anywhere in `apps/signal/src`, so there is no in-code NATS_URL-derived carrier and none is invented here. `false` / unset keeps the existing in-memory lifecycle + `InMemoryPresencePublisher` pair. Production is byte-identical: a non-empty `SIGNAL_JETSTREAM_URL` continues to select JetStream in every venue regardless of the flag, so `USE_JETSTREAM_STORE_DEFAULT=false` never forces in-memory in production. Grep at HEAD found no production discriminator in `apps/signal/src` (`is_production`, `prod_mode`, `CSPRNG_ENV`, `APP_ENV`, `RUN_ENV`, `NODE_ENV`, `cfg!(debug_assertions)` → no matches), so NO production discriminator is used in this slice; the earlier `default`/in-memory posture is unchanged and the production guarantee rests on the URL-authoritative rule plus AC21. This note supplements AC16/AC17; no original bullet, AC, decision row or verification line is edited.

- **Production posture refinement — the flag is INERT in prod (added; AC23; supersedes the blanket invalid-value fail-closed rule for prod only)** — by addition: user ruling 2026-11-27: "the flag should be ignored in prod since jetstream is default". In production `USE_JETSTREAM_STORE_DEFAULT` is NOT a decision input for ANY value — `true`, `false`, unset, `TRUE`, `1`, `yes` or any other value — the existing JetStream-by-default composition is unchanged; no fatal, no refuse-to-serve, no warning and no in-memory downgrade may be caused by this flag. The blanket "any other value refuses to serve" statement in the preceding flag note and in AC20 is SUPERSEDED FOR PROD ONLY; it stays fully in force in non-prod dev/test (AC18–AC20). Non-prod semantics: `true` → live JetStream lifecycle plus `JetStreamPresencePublisher` via the existing NATS carrier (`SIGNAL_JETSTREAM_URL` read at `initialize_socketio.rs:128`; no new URL path), connect failure refuses; `false`/unset → in-memory pair; any other value refuses. One flag selects both halves; no independent override. Production seam bytes: `git grep -n SIGNAL_JETSTREAM_URL HEAD -- infrastructure` → no matches; `infrastructure/kustomize/base/signal.yaml:27-36` lists only `PORT` (`28-30`) and `CSPRNG_JOIN_TICKET_SECRET` (`33-36`) in the Signal env block; the overlays are `overlays/dev/kustomization.yaml:21` and `overlays/staging/kustomization.yaml:32` (no prod overlay); Signal has no production discriminator in code (`is_production`, `NODE_ENV`, `APP_ENV`, `CSPRNG_ENV`, `cfg!(debug_assertions)` → no matches). DISCLOSED GAP: no in-tree manifest or in-code branch makes prod JetStream selection explicit; the "prod is JetStream by default" posture is an invariant maintained by deployment composition, asserted by the user, NOT a verified mechanism at these bytes. This slice therefore SKIPS the flag read at the composition seam in prod because the prod deployment never sets it, and AC23 drives that posture through an injected production fake; no prod URL path is invented. Original notes, ACs and rows stay byte-identical.

- **False is an active override; unset follows the ambient selector (added; AC24–AC25; supersedes the earlier false/unset equivalence at close)** — by addition: the user asked "wait the flag if false will override the default what do you think" and the answer is YES. Pin: `USE_JETSTREAM_STORE_DEFAULT=true` forces the live JetStream lifecycle + `JetStreamPresencePublisher` via the existing NATS carrier; `USE_JETSTREAM_STORE_DEFAULT=false` ACTIVELY forces the in-memory lifecycle + `InMemoryPresencePublisher` even when `SIGNAL_JETSTREAM_URL` is set — this is the explicit opt-out. UNSET (or empty) applies NO override and falls through to the existing ambient selector at `initialize_socketio.rs:128-148` (non-empty `SIGNAL_JETSTREAM_URL` → `create_signaling_state_jetstream`, unset → `create_signaling_state`), so every existing deployment keeps byte-identical behavior unless the flag is deliberately set: least surprise, zero migration surface. Any earlier phrasing that conflated `false` with `unset` ("keeps the existing in-memory/dev default") in prior decision rows, Implementation-details notes and AC19 is SUPERSEDED at close by AC24 (`false`) and AC25 (unset); those bytes stay byte-identical. Non-prod invalid values still refuse to serve; PROD remains inert for EVERY value including invalid (earlier prod-inert row + AC23). Byte-verified ordering at HEAD: `git grep -n create_signaling_state HEAD -- apps/signal/src` shows exactly two composition call sites, `initialize_socketio.rs:130` and `:145`, both inside the single `match std::env::var("SIGNAL_JETSTREAM_URL")` at `:128-148`, and `:128` is the only URL read. The flag must therefore be read FIRST, BEFORE that match: a non-empty canonical value (`true`/`false`) decides; only unset/empty falls through to the ambient match; prod short-circuits before any flag read. One flag selects both lifecycle and presence publisher; no independent override; no new URL path.

- **False is an active override; unset follows the ambient selector (added; AC24–AC25; supersedes the earlier false/unset equivalence at close)** — by addition: the user asked "wait the flag if false will override the default what do you think" and the answer is YES. Pin: `USE_JETSTREAM_STORE_DEFAULT=true` forces the live JetStream lifecycle + `JetStreamPresencePublisher` via the existing NATS carrier; `USE_JETSTREAM_STORE_DEFAULT=false` ACTIVELY forces the in-memory lifecycle + `InMemoryPresencePublisher` even when `SIGNAL_JETSTREAM_URL` is set — this is the explicit opt-out. UNSET (or empty) applies NO override and falls through to the existing ambient selector at `initialize_socketio.rs:128-148` (non-empty `SIGNAL_JETSTREAM_URL` → `create_signaling_state_jetstream`, unset → `create_signaling_state`), so every existing deployment keeps byte-identical behavior unless the flag is deliberately set: least surprise, zero migration surface. Any earlier phrasing that conflated `false` with `unset` ("keeps the existing in-memory/dev default") in prior decision rows, Implementation-details notes and AC19 is SUPERSEDED at close by AC24 (`false`) and AC25 (unset); those bytes stay byte-identical. Non-prod invalid values still refuse to serve; PROD remains inert for EVERY value including invalid (earlier prod-inert row + AC23). Byte-verified ordering at HEAD: `git grep -n create_signaling_state HEAD -- apps/signal/src` shows exactly two composition call sites, `initialize_socketio.rs:130` and `:145`, both inside the single `match std::env::var("SIGNAL_JETSTREAM_URL")` at `:128-148`, and `:128` is the only URL read. The flag must therefore be read FIRST, BEFORE that match: a non-empty canonical value (`true`/`false`) decides; only unset/empty falls through to the ambient match; prod short-circuits before any flag read. One flag selects both lifecycle and presence publisher; no independent override; no new URL path.

- **Uniform store selector — final semantics (added; AC26–AC29; supersedes the venue-scoped and prod-inert pins at close)** — by addition: user ruling 2026-11-27: "wait no the flag will override if false in any deployment. so in dev/test the flag should be set to false to use in mem. js default." `USE_JETSTREAM_STORE_DEFAULT` is a STORE selector, not a venue-aware branch: exact lowercase `true` selects the live JetStream room lifecycle + `JetStreamPresencePublisher` in ANY deployment; exact lowercase `false` ACTIVELY overrides to the in-memory lifecycle + `InMemoryPresencePublisher` in ANY deployment where it is set, even with `SIGNAL_JETSTREAM_URL` set (dev/test set `false` for in-mem — that is the intended config); unset/empty applies NO override and falls through to the existing ambient selector at `apps/signal/src/initializers/initialize_socketio.rs:128-148` (non-empty URL → `create_signaling_state_jetstream`, unset → `create_signaling_state`), keeping existing deployments byte-identical; any other value (`TRUE`, `1`, `yes`, …) refuses to serve wherever the flag is set. One flag selects BOTH halves; no independent override. Ordering pinned: read the flag FIRST; a canonical value decides in any venue; only unset/empty falls through to the ambient match; no venue check short-circuits the read. Staging/deployment bytes verified: `infrastructure/kustomize/overlays/staging/kustomization.yaml:22-25` adds only label `environment: staging` and `:27-37` only `newTag: staging` image values — NO Signal env patch; base `infrastructure/kustomize/base/signal.yaml:28-38` sets only `PORT` (`:28-32`) and `CSPRNG_JOIN_TICKET_SECRET` (`:33-37`); `git grep -n SIGNAL_JETSTREAM_URL HEAD -- infrastructure/kustomize` → no matches; the URL appears only at `apps/signal/src/initializers/initialize_socketio.rs:122,128`, `apps/signal/.env:14` (`SIGNAL_JETSTREAM_URL=${NATS_URL}`) and `apps/signal/scripts/dev.sh:80,85` (last two are working-tree bytes). Therefore k8s dev AND staging currently select the in-memory room lifecycle; native dev selects live JetStream via `dev.sh`. There is NO prod overlay in-tree (overlays = dev, infra, staging): DISCLOSED GAP — prod JetStream-by-default is a deployment invariant NOT representable from this repo; no in-tree mechanism is asserted and no prod URL path is invented. AC22's census (allow exactly `USE_JETSTREAM_STORE_DEFAULT` and `NATS_TLS_CA`, plus pre-existing NATS names) stays operative; AC15 remains byte-identical and is superseded at close by AC22. Earlier prod-inert rows are withdrawn by the row below. The duplicate false-override blocks landed in commit `08fdd73c` are a verbatim additive-merge artifact; the FIRST occurrence of each is operative and the second is not a separate criterion — no landed byte is deleted here.

- **NATS-unavailable degradation (added; AC36–AC37; supersedes the connect-failure-refuse pins above at close)** — by addition: a JetStream connect attempt that fails because NATS is unavailable selects the in-memory room lifecycle + `InMemoryPresencePublisher` and CONTINUES serving; the listener binds and the task does not `return` or panic before it. The current committed `initialize_socketio.rs:137-143` prints a misleading warning and bare-`return`s from the spawned task, producing a total signaling outage; the contract requires a LOUD warning distinct from that string. This is NARROW: it applies only to the NATS-unavailable connect-failure branch — invalid `USE_JETSTREAM_STORE_DEFAULT` values still refuse (AC37), and no other fail-closed path is relaxed. The missing-context error at `endpoint.rs:1027-1030` is a separate internal invariant after a successful connect (`JetStreamRoomLifecycle::connect(...).await?` at `:1024-1025`) and stays fail-closed; a later implementation must classify the `async_nats::Error` by class rather than degrading on every `Err` from `create_signaling_state_jetstream`. This note supplements the earlier selector notes; all earlier bytes stay byte-identical and are withdrawn at close by the decision rows, not edited.

## Prerequisites

- **No live infra.** The carrier is proved against an in-memory publisher, the existing Core fakes and the existing Temporal test environment. All ACs are greps or scoped Rust/Go commands run from the repo root.
- **Five named tickets + ADR status:** TKT-207 (family), TKT-207c (lifecycle hooks), TKT-207r (durable `peers`), TKT-207ab (consumer + tenant context), TKT-207z (signal channels + grace timer), and ADR-052 `accepted`. They are named as dependencies, not as AC boxes (AC STANDARD rule 3).
- **STOP LINE:** if any named path, test harness or toolchain is missing, record the exact missing path/command and stop; never improvise a venue, never point a test at the durable cluster and never substitute a live NATS/Temporal service for the fakes.
- **Not a dispatch authorization:** all ACs stay unticked at cut. Draft pre-flight, promotion and dispatch are later decisions; this cut runs none of them.

## Plan

1. Land the Signal publisher seam and the two emit points with the hermetic Rust test; keep `room:state` (TKT-207af) and `ServerMessage` byte-identical.
2. Extend the session mapper with the two carrier kinds; add the Core presence forwarder, participant verifier and dedup gate with the two named Go tests; add the hermetic grace proof through the existing workflow harness.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suites with coverage, run the scoped static analysis, and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut under TKT-207 as lettered child `207ah`, `draft`, feature P2, tags `backend, security, booking`, PM as author/cutter only | The bridge crosses the family's own Signaling → Core → Temporal chain, and TKT-207's map is where that chain is tracked. Double-letter suffixes are accepted by `gate-ticket-uniqueness.mjs` and used by `207aa`–`207ag`. P2 matches the sibling presence pair. No pre-flight, promotion, dispatch or implementation is performed by this cut. | Standalone ticket rejected: the family map and close bar are where live-session chain work is tracked. `open` at cut rejected: pre-flight has not run and dispatch is the user's ruling. |
| 2026-11-27 | Publish on a narrow `live.session.presence.<tenant>.<booking>` subject under the existing `LIVE_SESSION` stream | Measured at HEAD: stream subjects are `live.session.>` (`live_session_trigger.go:91`) and the relay publishes `live.session.<tenant>` (`:126-128`), so the narrow subject fits the configured prefix and the existing consumer; the booking id is the room id by ADR-052 D8 and Core's `scope.Lookup` is the only mapping to `session_id`. | A new stream or new consumer rejected: no new transport or credential is allowed and the existing durable already subscribes to the prefix. Publishing on the bare `live.session.<tenant>` subject rejected: it would mix lifecycle triggers with presence and blur event routing. A brand-new env name for the publisher rejected: the existing `NATS_TLS_CA` and JetStream context are reused. |
| 2026-11-27 | Extend `session.ReconciliationSignalForEvent` with two presence carrier kinds and add `IsPresenceEvent`; keep the three Temporal signal names byte-identical | The mapper is the single-sourced event → signal seam already consumed by `internal/server` and by the hermetic session tests (`:65-70`); adding two cases preserves the closed signal set and avoids a second mapper that could drift. The carrier kinds are JetStream event types, not Temporal signals. | A new `SignalSessionPresence` rejected: ADR-051 D6 closes the signal set and the workflow has no channel for it. A separate unmapped string literal in the consumer rejected: two sources of truth for routing. A workflow edit rejected: TKT-207z owns its state machine. |
| 2026-11-27 | Re-verify the participant id in Core via `LiveSessionService.LoadBooking` / `BookingSnapshot` before forwarding | Signal's `peer_id` is the opaque ticket `sub`, not a booking row fact; ADR-051 D6 requires exactly one opaque participant id re-verified against the authoritative booking row, and the workflow's `:477-481` check is a second line of defense, not a substitute for a verified sender. | Trusting the carrier participant id rejected: a forged carrier could attribute a join or arm grace. Adding a role/name to the carrier rejected: no authoritative carrier exists and it would put PII on a stream. A new booking read path rejected: the tenant-scoped service already exists. |
| 2026-11-27 | Add a process-local join/leave gate keyed by `(tenant_scope, booking_id, participant_id)` after JetStream dedup | The stream's dedup window is two minutes (`:109`), so replay after that window is otherwise possible; a leave with no recorded join must not arm grace. A small in-memory gate drops both before any signal without a schema or new surface, and its limitation is disclosed in Risks. | A new durable presence table rejected: schema/migration change, out of scope and it would make transient presence authoritative. Letting the workflow tolerate stray leaves rejected: it changes TKT-207z's owned state machine. Trusting `Nats-Msg-Id` alone rejected: bounded dedup window. |
| 2026-11-27 | Signal publishes only through a narrow port on the existing JetStream context; Signal never calls Temporal | Signal owns room state and already has `connect_jetstream` plus `NATS_TLS_CA` (`jetstream_lifecycle.rs:76-86`); Core owns tenant verification and job lookup, and the workflow owns session state. Keeping the Temporal boundary in Core preserves ADR-052 D7/D10 and makes the fake publisher the test seam. | Direct Signal → Temporal call rejected: new SDK, new credential, no workflow id in Signal and a broken tenant-verification boundary. New HTTP/gRPC surface rejected: new service contract for a fact Core already owns. A Socket.IO-only relay rejected: TKT-207af's `room:state` is display-only and carries no booking identity. |
| 2026-11-27 | Observe ADR-052 D5 and ADR-051 Deferred row 3 without amending them | Presence is a lifecycle trigger, not an admission input; D5 keeps mint STANDING-only and Deferred row 3 owns binding. A carrier with only opaque ids cannot become a mint predicate, and no ADR edit is part of this slice. | Gating mint on presence rejected: silently supersedes D5. A role field or "provider online" claim rejected: no role exists in Signal's state (same finding as TKT-207af). An ADR-052 amendment in this cut rejected: design work belongs to the architect lane with its own review loop. |
| 2026-11-27 | All bars hermetic; no live venue or composed loop proof in this child | The seams already run in process (in-memory publisher, Core fakes, Temporal test environment); a live venue would add flakiness without proving a new property. | Live e2e rejected: composed loop proof belongs to the 207 loop family, not this draft contract child. |
| 2026-11-27 | AC3, AC4 and AC5 are SUPERSEDED at close by AC9, AC10 and AC11 respectively (TKT-155g precedent), appended with no in-place edit | AC3–AC5 are byte-identical landed text and the `-v` omission makes their positive `--- PASS:` guards unsatisfiable: the executed control shows a passing Go test emits `--- PASS:` only with `-v` (grep count 0 without, 1 with). The replacement bars keep the same named tests and positive guards and add `-v`; close evidence cites AC9–AC11 while the old rows remain as landed history. | Editing AC3–AC5 in place rejected: rewrites landed bytes and destroys the review trail. Leaving them operative rejected: three bars can never go green. Relaxing the guards to plain exit-0 rejected: a test that does not run would pass. |
| 2026-11-27 | Pin the participant-id carrier and verifier as opaque strings on the exact Core seam; the earlier `uuid.UUID` verifier-signature example in Implementation details is SUPERSEDED at close by the string contract added above | Measured at HEAD: `BookingSnapshot.ProviderID`/`ConsumerID` are `string` (`service.go:76-77`), `LiveSessionSignal.ParticipantID` is `string` (`workflow.go:103`) and Signal `peer_id` is `String` from `claims.sub` (`endpoint.rs:150,411`). Extending `liveSessionPayload` with an opaque `participant_id string`, passing it through `consumeLiveSessionMessage` into a new narrow mapper signature and forwarding it from `processLiveSessionMessage` (or its presence-specific sibling) to `signalLiveSessionPresence` on the verified TenantContext preserves one byte-exact id end-to-end; no `uuid.UUID` conversion on that id. | Keeping the `uuid.UUID` example rejected: it cannot compare to the string fields without a parse step no caller owns. Parsing at a Core boundary rejected: converts an opaque id into a typed value and drifts from ADR-051 D6. A new workflow payload field rejected: the signal set is closed. |
| 2026-11-27 | Publish presence only on the successful `ServerMessage::Join` return and on `Ok(LeaveResult::…)` from `handle_leave`; exclude `on_disconnect` and disclose the gap | HEAD shows `handle_join` returns `ServerMessage::Error` at `endpoint.rs:662,668-678,682-697` before the successful `ServerMessage::Join` at `:712-720`, and `handle_leave` returns `ServerMessage::Error` for `Err(PeerNotInRoom)` at `:943-945` while the three `Ok(LeaveResult::…)` variants are at `:926,:933,:938`. `on_disconnect` is a real leave path sharing `dispose_peer` (`:634`, `:887-909`) but has no client ack and no presence publish under this ticket; a peer vanishing without `leave` will not arm workflow grace. The limitation is recorded in Risks as disclosed, never claimed as full grace coverage. | Publishing from error branches rejected: would arm grace on a failed join or refused leave. Publishing from `on_disconnect` rejected in this slice: needs its own ack-less emitter contract, not a silent widening. Claiming grace follows all real peers rejected: false for abrupt disconnects. |
| 2026-11-27 | PASS-1 FIX SET (five blockers) landed by addition only: AC9–AC15 appended, carrier and verifier string pins added, publish points pinned, `on_disconnect` gap disclosed, AC8 asymmetry left as landed history; Status stays `draft`, no pre-flight, promotion or dispatch run | Technical lane pass 1 held the draft at C+ on five blockers; each is repaired with an appended, mechanically checkable bar or contract so the append-only decision log and byte-identical landed AC text stay intact. Promotion stays the user's ruling and the pre-flight gate. | Edit AC3–AC5 in place rejected: rewrite of landed text. Leave the participant/UUID type conflict rejected: implementation details would contradict the tree and the verifier signature could not be implemented. Publish from error paths rejected: forges presence. Promote without re-flight rejected: PM cutter only was ruled and pre-flight is the promotion gate. |
| 2026-11-27 | Promote TKT-207ah from draft to open on dual pre-flight ACCEPT (PM cutter only); no dispatch, QA, code review, close, AC tick or push performed | Dual pre-flight returned ACCEPT on both halves at HEAD `c29e10edc44b6b2b897d2f5fa2794db3c674f343`, both lanes unprimed there: technical `backend-lead` ACCEPT grade A− (15 AC bars executable and non-vacuous, implementation-detail A−, no blockers) and lifecycle `backend-qa` ACCEPT grade A− (structure, R-citations, metadata, gates green). Pass count 2 of 10 - pass 1 HOLD technical C+ on five blockers, pass 2 dual ACCEPT. The pass-1 fix landed by addition only: AC9–AC15 appended with `-v` positive guards, the opaque string participant-id carrier and verifier contract pinned, presence publish restricted to the successful `ServerMessage::Join` return and the `Ok(LeaveResult::…)` leave branches, and the `on_disconnect` exclusion disclosed in a Decision row and Risk R6; no landed byte was rewritten. Non-blocking residuals recorded, not repaired: AC3/AC4/AC5 remain UNSATISFIABLE as written (their positive `--- PASS:` guards lack `-v`) and are SUPERSEDED at close by AC9/AC10/AC11 - the closer MUST tick AC3, AC4 and AC5 by this recorded supersession and MUST NOT re-run their original bars; AC15 is GREEN by design as a negative probe over added lines and is not by itself evidence of a delivered behavior; AC8 case-insensitive `rg -i` versus case-sensitive `rg -v 'NATS_TLS_CA'` asymmetry stands as landed history and is superseded by AC15; `on_disconnect` is a disclosed exclusion from presence publish, not a claim that grace follows all real peers; stale HEAD labels in Verification (`b29b0846b`, `0fd35caf7`) are historical records, not a claim about the current HEAD. All AC boxes stay unticked; this flip does not dispatch the build. | Keeping the ticket draft rejected: the promotion pre-flight gate cleared at one HEAD on both halves. Re-running AC3/AC4/AC5 at close rejected: their guards cannot go green and the replacement bars are authoritative. Editing landed AC or Verification bytes rejected: append-only. Dispatching the build rejected: dispatch remains the user's explicit ruling at that HEAD. ADR acceptance or amendment rejected: user-only and outside this slice. |
| 2026-11-27 | Use the EXISTING `SIGNAL_JETSTREAM_URL` flag — already the Signal lifecycle selector — as the presence publisher selector: non-empty selects `JetStreamPresencePublisher` over the same JetStream context, unset or empty selects the in-memory publisher, and a set-but-unreachable URL fails closed with no silent downgrade | User ruling 2026-11-27: "allow JetStream to be used in dev via env flag" / "or signal". Measured at HEAD: `apps/signal/src/initializers/initialize_socketio.rs:122-142` already selects `create_signaling_state_jetstream` on a non-empty `SIGNAL_JETSTREAM_URL` and refuses to serve on connect failure; `apps/signal/src/rtc/signaling/endpoint.rs:995-1037` wires `InMemoryPresencePublisher` in `create_signaling_state` and `JetStreamPresencePublisher::new(context)` in `create_signaling_state_jetstream` from the already-open lifecycle context; the dev `apps/signal/.env` carries the `SIGNAL_JETSTREAM_URL` key (name only inspected). No new env name is needed and dev/prod stay on the same seam; AC15's env-name allowlist is unchanged because no new `env::var` or `Getenv` literal is introduced under this footer. | A new dedicated presence flag rejected: it adds a second config surface for a selector that already exists. An always-in-memory dev publisher rejected: it would hide the real carrier in dev and let the hermetic seam silently become the dev runtime. A new transport rejected: out of scope, and the existing JetStream context already carries the stream. |
| 2026-11-27 | SUMMARY of this addition-only amendment: pin dev/prod presence publication to the existing `SIGNAL_JETSTREAM_URL` selector, add AC16 with an executed RED bar, and leave Status `open` with all AC boxes unticked and no dispatch, promotion, QA, code review, close or push by this lane | The row above records the selector decision; this row summarizes the amendment for the closer: by addition only, no existing byte rewritten. Two decision rows, one implementation-details note, one acceptance criterion and one verification subsection are appended; AC16 supplements AC1/AC2 and does not change AC15's env allowlist. PM cutter only was ruled, so no build is authorized by this edit. | Rewriting any existing AC or decision row rejected: append-only rule. A new env name or new transport rejected: no new config surface and the existing JetStream context is the carrier. Dispatch, promotion or close in this lane rejected: pre-flight and dispatch remain separate rulings at their own HEAD. |
| 2026-11-27 | CORRECTED SCOPE (room lifecycle, not the publisher alone): the dev/prod selector for the live-session ROOM LIFECYCLE is the EXISTING `SIGNAL_JETSTREAM_URL` — no new env name. Non-empty and reachable selects `JetStreamRoomLifecycle` together with `JetStreamPresencePublisher` over ONE JetStream context (`endpoint.rs:1016-1037`); unset or empty selects the in-memory lifecycle/publisher pair; set-but-unreachable FAILS CLOSED (the initializer refuses to serve, `initialize_socketio.rs:122-148`), never a silent downgrade to in-memory. The dev venue must set a VALID NATS URL — `nats://localhost:4222` per `apps/signal/env.example:14` and the Tiltfile 4222 port-forward (`Tiltfile:192`) — because the current dev `SIGNAL_JETSTREAM_URL` value is malformed (length 11, no `://` scheme; value never printed), so async-nats rejects it and dev Signal fails closed. This is a VENUE CONFIG correction recorded in the ticket, not a code change to the selector; the earlier presence-publisher-only decision row and its AC16 stay as landed supplementary text and are SUPERSEDED at close by this row and AC17. | User ruling 2026-11-27: "no i mean allow using JetStream for room lifecycle of live sessions in dev ... instead of default in-mem". Measured at HEAD: the initializer selects `create_signaling_state_jetstream` on a non-empty URL and returns without serving on connect error; the JetStream composition builds lifecycle plus publisher over one cloned context; no new `env::var` is added under this footer, so AC15's allowlist is unchanged. | A new dedicated presence flag rejected: second config surface, and it targets the wrong object after the user's correction. A silent in-memory fallback rejected: it hides an unreachable dev venue and breaks fail-closed boot. Always-JetStream in dev rejected: the hermetic in-memory pair must remain for tests and unset boots. A selector code change rejected: the selector already exists and is owned by TKT-207r; only the dev venue value is wrong. |
| 2026-11-27 | SUMMARY of the corrected room-lifecycle amendment: append AC17 with an executed RED bar, pin the one-flag lifecycle-plus-publisher composition, and record the malformed dev URL as a venue config correction; Status stays `open`, all AC boxes unticked, no dispatch, promotion, QA, close or push by this lane | By addition only: the presence-publisher AC16 is retained as supplementary proof of the publisher half; AC17 is the corrected room-lifecycle proof and supersedes AC16 at close, and the corrected decision row above supersedes the publisher-only row above it. No source file is edited by this amendment; AC15's env-name allowlist is untouched because no new env-read literal lands. | Rewriting or reverting AC16 or its decision row rejected: append-only rule and no commit has landed to rewrite. A new env name or a selector code change rejected: the existing flag and composition already implement the behavior. Dispatch, promotion or close in this lane rejected: PM cutter only; those are separate rulings at their own HEAD. |
| 2026-11-27 | FINAL FLAG RULING (supersedes both URL-only selector rows above and the unlanded tri-state draft): `USE_JETSTREAM_STORE_DEFAULT` is the sole dev-default selector, closed values byte-exact lowercase `true\|false` (unset/empty = `false`, any other value refuses to serve), read at the Signal composition seam beside `std::env::var("SIGNAL_JETSTREAM_URL")` at `initialize_socketio.rs:128`. `true` selects live KV + `JetStreamPresencePublisher` over one cloned context at the non-production seam; `false`/unset keeps the in-memory pair; a non-empty `SIGNAL_JETSTREAM_URL` remains authoritative in every venue, so production is never downgraded | User ruling 2026-11-27: "OR USE_JETSTREAM_STORE_DEFAULT=true\|false". Byte check at HEAD `0cf29b462d546f99892b52b42280fbfefb4972af`: `initialize_socketio.rs:128` is the only in-code URL read; `:137-141` already refuses to serve on connect error; `endpoint.rs:1016-1037` builds lifecycle and publisher from one context; `NATS_URL` appears only in `env.example:14` and `scripts/dev.sh:33,66,74`, never in an `env::var` under `apps/signal/src`, so no NATS_URL-derived URL path is invented. No production discriminator exists in Signal at HEAD, so none is used here; the URL-authoritative rule preserves prod byte-for-byte. | Tri-state `ROOM_LIFECYCLE_STORE=jetstream\|inmem\|default` rejected: the user replaced it with the boolean form before any tri-state byte landed. URL-only inference rejected: the URL is presumed valid absent console errors and shape is not evidence. Silent in-memory fallback rejected: connect failure and invalid values must fail closed. Production downgrade rejected: `false` never overrides a set URL. A new `NATS_URL` read rejected: no in-code seam and no other new `env::var` is authorized. |
| 2026-11-27 | WITHDRAWAL of the "malformed dev `SIGNAL_JETSTREAM_URL`" / "no scheme" claim AND its NATS-target correction, at the places where they stand: the "CORRECTED SCOPE" decision row and its SUMMARY row (decision-log lines 122–123 as landed), the "Room-lifecycle selector correction verification" subsection (the `11 False` Python probe and the `sed -n 14p apps/signal/env.example` / `Tiltfile` line), and the "only the dev venue URL value is corrected" clause in the Implementation details note above. Those bytes stay byte-identical as landed history; the claims are WITHDRAWN by this row | User ruled that `SIGNAL_JETSTREAM_URL` should be presumed valid absent console errors. The earlier claim inferred invalidity from a length-and-scheme shape probe with no console error and no emitted diagnostic; an inference from shape is not evidence and must not remain authoritative. No console error is recorded in this ticket or by the user. | Silent deletion or in-place rewrite of the earlier rows rejected: append-only rule and landed history is immutable. Keeping the claim as authoritative rejected: it is withdrawn by the user's ruling. Re-probing or printing the `.env` value rejected: shape inspection is not evidence of validity, and no URL value is printed here. |
| 2026-11-27 | SUMMARY of the final boolean-flag amendment (addition only): one flag decision row, one URL-claim withdrawal row, one Implementation-details pin, AC18–AC22 appended with executed RED-at-HEAD evidence; Status stays `open`, every AC box unticked, no dispatch, pre-flight, promotion, QA, code review, close, ADR edit or push by this lane | AC18–AC21 (`TestUseJetstreamStoreDefault*`) supersede AC16/AC17 at close by addition; AC22 supersedes AC15's `NATS_TLS_CA`-only census at close by addition. No tri-state AC18–AC21 ever landed — that draft was superseded before any byte was written, so AC18–AC21 below are the first landed bars under those numbers; had tri-state AC18–AC21 landed, these rows would supersede them at close too. AC15, AC16, AC17 and all earlier decision rows and verification lines stay byte-identical. The malformed-URL claim is withdrawn, not repaired. PM cutter only was ruled: no build is authorized by this edit. | Rewriting or reverting any earlier AC or decision row rejected: append-only rule. Landing the tri-state flag rejected: final user ruling. Dispatch, promotion or close in this lane rejected: separate rulings at their own HEAD. |
| 2026-11-27 | PRODUCTION IS INERT: `USE_JETSTREAM_STORE_DEFAULT` is not read as a decision input in prod; for `true`, `false`, unset and every invalid value (`TRUE`, `1`, `yes`, and others) production keeps its existing JetStream-by-default composition with no fatal, refuse, warning or in-memory downgrade caused by the flag. Non-prod keeps the byte-exact `true`/`false`/unset/fail-closed split and one flag selects lifecycle + publisher | User ruling 2026-11-27: "the flag should be ignored in prod since jetstream is default". Byte checks: `git grep -n SIGNAL_JETSTREAM_URL HEAD -- infrastructure` → no matches; base `signal.yaml:27-36` env block has only `PORT` (`:28-30`) and `CSPRNG_JOIN_TICKET_SECRET` (`:33-36`); overlays are dev (`overlays/dev/kustomization.yaml:21`) and staging (`overlays/staging/kustomization.yaml:32`), no prod overlay; no `is_production`/`NODE_ENV`/`APP_ENV`/`CSPRNG_ENV`/`cfg!(debug_assertions)` in `apps/signal/src`. Prod JetStream-by-default is therefore a deployment-composition invariant, not an in-code branch — disclosed gap, not an asserted mechanism. The blanket invalid-value fail-closed rule from the preceding rows is SUPERSEDED FOR PROD ONLY; AC23 supersedes AC21 at close by addition. | Blanket fail-closed in prod rejected: an invalid dev flag would break a prod boot. A prod in-code flag branch rejected: no production discriminator exists. Inventing a prod URL path rejected: no in-tree seam; gap disclosed instead. Prod downgrade rejected: JetStream-by-default stays. |
| 2026-11-27 | SUMMARY of the prod-inert refinement (addition only): prod-inert decision + Implementation-details note + AC23 with executed RED-at-HEAD evidence; no earlier byte rewritten; Status stays `open`, added AC boxes unticked, no dispatch, pre-flight, promotion, QA, close or push | AC23 supersedes AC21 at close by addition; AC18/AC20 are explicitly non-prod scoped by the added note; the blanket invalid-value fail-closed rule is superseded FOR PROD ONLY and unchanged in dev/test. The prod URL assignment is not in-tree; the gap is disclosed at `infrastructure/kustomize/base/signal.yaml:27-36` and the overlay files, with no invented mechanism. | Editing AC18–AC22 or earlier decision rows rejected: append-only rule. Asserting an unverified prod URL path rejected: the bytes do not show one. Landing the flag in prod rejected: the user ruled it inert. |
| 2026-11-27 | FALSE IS AN ACTIVE OPT-OUT, UNSET IS AMBIENT: `USE_JETSTREAM_STORE_DEFAULT=true` forces live JetStream lifecycle + `JetStreamPresencePublisher`; `false` actively forces in-memory lifecycle + `InMemoryPresencePublisher` EVEN WITH `SIGNAL_JETSTREAM_URL` set; unset/empty applies no override and falls through to the existing ambient selector at `initialize_socketio.rs:128-148`; invalid values refuse in non-prod and are inert in prod | User asked "wait the flag if false will override the default what do you think" — answered YES: without an active `false` the flag cannot turn JetStream off and is indistinguishable from unset. Byte check at HEAD: `create_signaling_state` has exactly two call sites, `:130` (JetStream) and `:145` (in-memory), inside one `match std::env::var("SIGNAL_JETSTREAM_URL")` at `:128-148`; only `:128` reads the URL. Ordering pinned: read flag first; prod short-circuits before any read; non-empty canonical value decides; only unset/empty falls through. Unset fall-through keeps existing deployments byte-identical (least surprise, zero migration surface). Earlier "false/unset keeps the default" phrasing and AC19's conflation are SUPERSEDED at close by AC24/AC25 by addition. | Treating `false` as unset rejected: no way to disable an ambient set URL. Evaluating the flag after the ambient match rejected: an ambient URL would already have decided. Reading the flag in prod rejected: prod is inert for all values. Inventing a new URL path rejected: no in-tree seam; the existing carrier is reused. |
| 2026-11-27 | SUMMARY of the false-override refinement (addition only): active-opt-out decision + Implementation-details ordering note + AC24/AC25 with executed RED-at-HEAD evidence; no earlier byte rewritten; Status stays `open`, added AC boxes unticked, no dispatch, pre-flight, promotion, QA, close or push | AC24 supersedes AC19's `false` half at close and AC25 pins the unset half that AC19 conflated; AC19 stays byte-identical. Earlier false/unset-equivalence rows and notes are superseded at close by addition only. Prod-inert AC23, non-prod true AC18 and invalid AC20 are untouched and stay in force. | Editing AC19 or earlier decision rows rejected: append-only rule. Ambient-first ordering rejected: a set URL would mask `false`. Prod flag branch rejected: user ruled prod inert. |
| 2026-11-27 | FALSE IS AN ACTIVE OPT-OUT, UNSET IS AMBIENT: `USE_JETSTREAM_STORE_DEFAULT=true` forces live JetStream lifecycle + `JetStreamPresencePublisher`; `false` actively forces in-memory lifecycle + `InMemoryPresencePublisher` EVEN WITH `SIGNAL_JETSTREAM_URL` set; unset/empty applies no override and falls through to the existing ambient selector at `initialize_socketio.rs:128-148`; invalid values refuse in non-prod and are inert in prod | User asked "wait the flag if false will override the default what do you think" — answered YES: without an active `false` the flag cannot turn JetStream off and is indistinguishable from unset. Byte check at HEAD: `create_signaling_state` has exactly two call sites, `:130` (JetStream) and `:145` (in-memory), inside one `match std::env::var("SIGNAL_JETSTREAM_URL")` at `:128-148`; only `:128` reads the URL. Ordering pinned: read flag first; prod short-circuits before any read; non-empty canonical value decides; only unset/empty falls through. Unset fall-through keeps existing deployments byte-identical (least surprise, zero migration surface). Earlier "false/unset keeps the default" phrasing and AC19's conflation are SUPERSEDED at close by AC24/AC25 by addition. | Treating `false` as unset rejected: no way to disable an ambient set URL. Evaluating the flag after the ambient match rejected: an ambient URL would already have decided. Reading the flag in prod rejected: prod is inert for all values. Inventing a new URL path rejected: no in-tree seam; the existing carrier is reused. |
| 2026-11-27 | SUMMARY of the false-override refinement (addition only): active-opt-out decision + Implementation-details ordering note + AC24/AC25 with executed RED-at-HEAD evidence; no earlier byte rewritten; Status stays `open`, added AC boxes unticked, no dispatch, pre-flight, promotion, QA, close or push | AC24 supersedes AC19's `false` half at close and AC25 pins the unset half that AC19 conflated; AC19 stays byte-identical. Earlier false/unset-equivalence rows and notes are superseded at close by addition only. Prod-inert AC23, non-prod true AC18 and invalid AC20 are untouched and stay in force. | Editing AC19 or earlier decision rows rejected: append-only rule. Ambient-first ordering rejected: a set URL would mask `false`. Prod flag branch rejected: user ruled prod inert. |
| 2026-11-27 | FINAL UNIFORM SELECTOR: `USE_JETSTREAM_STORE_DEFAULT` selects the store in ANY deployment — exact lowercase `true` → live JetStream lifecycle + `JetStreamPresencePublisher`; `false` → ACTIVE in-memory override even with `SIGNAL_JETSTREAM_URL` set; unset/empty → no override, ambient `initialize_socketio.rs:128-148`; invalid → refuse wherever set. One flag selects both halves | User ruling 2026-11-27: "wait no the flag will override if false in any deployment. so in dev/test the flag should be set to false to use in mem. js default." Prod does not need to set the flag — that is a config fact, not a code branch. Uniform semantics make `false` a genuine opt-out and leave unset deployments byte-identical (least surprise, zero migration surface). Verified staging facts are recorded in the Implementation-details note; prod-by-default JetStream is a disclosed deployment invariant, not an asserted in-tree mechanism. | Venue-aware branch rejected: `false` in prod must work. Prod-inert skip rejected: withdrawn below. Keeping `false` equal to unset rejected: cannot turn JetStream off. Inventing a prod URL path rejected: kustomize has none. |
| 2026-11-27 | WITHDRAWAL by addition of the earlier "prod ignores the flag / inert for all values" pins: the PRODUCTION IS INERT decision row, its prod-inert summary row, the prod-inert Implementation-details note, AC23 (`TestUseJetstreamStoreDefaultIgnoredInProdForAllValues`) and the "Production-inert flag refinement verification" subsection are WITHDRAWN at their lines; all those bytes stay byte-identical as landed history | The user clarified that prod simply does not need to SET the flag, not that the code SKIPS the flag. A venue-aware skip was an over-reading of "ignored in prod" and must not remain authoritative. AC26–AC29 supersede AC23 at close by addition. | Rewriting or deleting the earlier rows rejected: append-only and landed history. Keeping the prod-inert pin authoritative rejected: user withdrew it. |
| 2026-11-27 | SUMMARY of the final uniform-selector addition (addition only): uniform decision + prod-inert withdrawal + staging facts + AC26–AC29 + Risk R7 + verification; no earlier byte rewritten; Status stays `open`, added AC boxes unticked, no dispatch, pre-flight, promotion, QA, close or push by this lane | AC26–AC29 supersede AC16/AC17 and the earlier venue-scoped/prod-inert AC18–AC24 at close by addition; AC25's unset ambient pin stays in force and is re-pinned by AC28; originals byte-identical. AC22's env census stays operative (allow exactly `USE_JETSTREAM_STORE_DEFAULT` and `NATS_TLS_CA`, plus pre-existing NATS names). The duplicate false-override blocks in landed commit `08fdd73c` are disclosed, not deleted: first occurrences operative, second copies are artifacts, not separate criteria. | Deleting duplicate landed bytes rejected: by-addition rule. Asserting a prod URL path or in-tree prod mechanism rejected: staging/base bytes show neither. Adding a prod guard rejected: user ruled the flag uniform with a disclosed operational hazard (R7). |
| 2026-11-27 | CORRECTED RE-BARS (defect 1): AC9–AC13 stay byte-identical landed history and are SUPERSEDED AT CLOSE by the added AC30–AC34; the supersession chain ends at AC30–AC34 (AC3/AC4/AC5 → AC9/AC10/AC11 → AC30/AC31/AC32), with AC12→AC33 and AC13→AC34 re-barred on the same form, and the closer must tick by that chain, never re-running the 141 bars | Executed at HEAD `1b22b189b398f8fb2e09a8eb8eff22f7a38926bf`: each verbatim piped bar (go test -v with its output piped into `grep -q -- '--- PASS: …'`) under `set -o pipefail` exits 141 — SIGPIPE when `grep -q` closes the pipe on the first match — while the identical capture-then-grep form (capture into `out=$(go test …)`, then `printf` piped into `grep -Fq -- '--- PASS: …'`) exits 0 with the named PASS line and prints `OK`. All five added captures (AC30–AC34) exited 0 + `OK`; the two re-probed original bars (AC9, AC11) both exited 141. Same defect class as TKT-408's AC1–AC10; each replacement is one new single-outcome bar for the same named test, not a repair of landed bytes. | Editing AC9–AC13 in place rejected: append-only rule and landed history. Ignoring the 141 exits rejected: a green test behind a broken close bar would be misreported as a green bar. Closing with the broken bars rejected: the closer needs an executable non-vacuous green bar; supersession by addition preserves both the history and a usable bar. |
| 2026-11-27 | CORRECTED RE-BAR (defect 2): AC8 stays byte-identical landed history and is SUPERSEDED AT CLOSE by the added AC35; historical explanatory prose in a landed commit is not a contract violation | AC8's bar scans `git log` added lines with a case-insensitive `temporal` needle and therefore matches explanatory comments in `a4d305313`: `git show --format= --unified=0 a4d305313 -- apps/signal/src/rtc/signaling/mod.rs` lines 16/22/119 of that diff (all-`apps/signal` lines 129/135/232/359 including the endpoint and test comments). Current code bytes are clean: `rg -n -i 'temporal' apps/signal/src apps/signal/Cargo.toml apps/signal/tests` → no matches, exit 1; the only current `temporal` text is pre-existing `apps/signal/env.example:23-24` config, which is not an added line under this footer and not a prohibited code construct. AC35 therefore checks current bytes and this footer's added lines for code constructs only — Temporal SDK import, `temporalio` crate, workflow-id literal, Signal→workflow-SDK call, new credential — and exits 0 + `OK` verbatim at this HEAD (AC8 verbatim re-run exits 1). | Rewriting `a4d305313` rejected: it would rewrite a concurrent foreign commit above it and rewrite history. Ignoring the RED bar rejected: AC8 cannot go green as written. Broadening a waiver to code changes rejected: it would permit the very contract AC8 pins; the re-bar is narrow and makes a waiver unnecessary. |
| 2026-11-27 | WITHDRAWAL BY ADDITION — every earlier "JetStream connect failure refuses to serve / fails closed / never downgrades to in-memory" pin is WITHDRAWN at its line and SUPERSEDED AT CLOSE by AC36/AC37 and these rows; all such bytes stay byte-identical as landed history | Named without rewriting: the initializer-pinning Implementation-details notes that a set-but-unreachable URL "fails closed, with no silent downgrade", the FINAL FLAG RULING note's "a missing URL or a connect failure is FATAL / refuse-to-serve, never a silent in-memory downgrade", the decision rows pinning "set-but-unreachable FAILS CLOSED (the initializer refuses to serve)", and the connect-failure-refuse clauses in AC17, AC18 and AC27 (AC26 has no connect-failure clause at its bytes and is named only by the ruling). User ruling 2026-11-27: "degrade to inmem not panic only when nats is unavailable." None of those clauses is deleted or edited; the closer ticks by the new bars, never by the withdrawn ones. | Silent in-place rewrite rejected: append-only rule and landed history. Leaving the refuse pins authoritative rejected: the user reversed them. Extending the degradation to invalid flag values or other fail-closed paths rejected: the ruling is narrow and AC37 pins it. |
| 2026-11-27 | NEW POSTURE (NATS-unavailable degradation, narrow): when the JetStream connect attempt fails because NATS is unavailable, Signal selects the in-memory room lifecycle + `InMemoryPresencePublisher` and CONTINUES serving — no `return` before the listener binds and no panic; every other fail-closed path, including an invalid `USE_JETSTREAM_STORE_DEFAULT` value, still refuses | Byte-verified at HEAD `42a2cb5bc0fd558bb2d0c2226d865cdbb9933332` with `git show HEAD:<path>` (no working-tree copy read, staged or edited): `initialize_socketio.rs:128` reads `SIGNAL_JETSTREAM_URL`; `:131-136` calls `create_signaling_state_jetstream(...).await`; `:137-143` is the connect-error arm, which prints "signal jetstream connect failed ({e}); refusing to serve with in-memory lifecycle" and then bare `return;` inside the `tokio::spawn` task — the listener never binds, a total signaling outage. That string is also misleading: it claims a refusal "with in-memory lifecycle" while the code returns instead of serving. The new contract requires a LOUD warning distinct from that string, the in-memory pair, and a serving listener. Narrowness: confined to the NATS-unavailable connect-failure branch; invalid values still refuse (AC37) and no other fail-closed path is relaxed. | Panic or refuse on NATS-unavailable rejected: total signaling outage, and the user reversed the earlier pin. Broad "degrade on any error" rejected: it would also downgrade the separate missing-context invariant error and invalid flag values. Reusing the existing warning string rejected: it is misleading about what happens. Working-tree edit of the initializer rejected: PM cutter only; this is a contract pin for a later implementation lane. |
| 2026-11-27 | MISSING JETSTREAM CONTEXT STAYS FAIL-CLOSED — `endpoint.rs:1027-1030` is a SEPARATE internal invariant error, not the NATS-unavailable connect case; no byte evidence makes them the same condition | Byte-verified at the same HEAD with `git show HEAD:apps/signal/src/rtc/signaling/endpoint.rs`: `create_signaling_state_jetstream` first calls `JetStreamRoomLifecycle::connect(nats_server, ...).await?` at `:1024-1025`; only after that succeeds does `:1027-1030` run `lifecycle.context().cloned().ok_or_else(|| async_nats::Error::from("jetstream context missing for presence publisher"))?`. The failures are distinct branches with distinct messages — connect transport failure versus a connected lifecycle missing its own context. Both surface as `async_nats::Error` from the same function, so a future implementation MUST classify the error by class (NATS-unavailable connect vs internal invariant) and MUST NOT degrade on the context-missing error; it stays fatal/fail-closed. | Treating the missing context as NATS-unavailable rejected: the bytes place it after a successful connect. Degrading on every `Err` from that function rejected: it would silently downgrade an internal invariant violation. Verified from committed bytes only; no working-tree copy of `initialize_socketio.rs` or `endpoint.rs` was read, staged or edited by this lane. |
| 2026-11-27 | SUMMARY of the NATS-unavailable degradation amendment (addition only): withdrawal + new-posture + missing-context rows, one Implementation-details pin, AC36/AC37 with RED-at-HEAD evidence, one Risk and one Verification subsection; no earlier byte rewritten; Status stays `open`, every AC box unticked, no dispatch, pre-flight, promotion, QA, code review, close or push by this lane | AC36 and AC37 SUPERSEDE AT CLOSE any earlier connect-failure-refuse row or clause named in the withdrawal row; originals stay byte-identical and are never re-run as close bars. R8 records the consequence honestly: in degraded mode the in-memory publisher is hermetic/test-only, presence does not reach Core and workflow grace stops following real peers until NATS recovers — a functional degradation, not merely a durability one; R7's `false`-in-prod durability hazard stands separately. | Rewriting originals rejected: append-only rule. Claiming grace still works in degraded mode rejected: the in-memory publisher does not publish to Core. Deleting or waiving the RED AC36/AC37 bars rejected: they are pinned for the later implementation lane. |
| 2026-11-27 | CORRECTED ENV-READ CENSUS: the `NATS_*` census clauses of AC15, AC22 and AC35 are SUPERSEDED AT CLOSE by the added AC38 and AC39; all three originals stay byte-identical as landed history and their census clauses are never re-run by the closer | Executed at HEAD `9cc8467430a20021bab187eb214562ae07e9815a` (source bytes unchanged from the flag commit `eaf503331c6d6d75b3863d961a41cb90849e162e`, which is where the tokens landed; the close commit edits only this ticket file). The old bare-token needles matched `NATS_URL` x17 (a hermetic test venue literal in `rtc_presence_bridge.rs`), `NATS_UNAVAILABLE` x2 (a substring of the `ROOM_LIFECYCLE_DEGRADES_TO_INMEM_WHEN_NATS_UNAVAILABLE` marker) and one re-added `env::var("SIGNAL_JETSTREAM_URL")` line (the pre-existing TKT-207r carrier), so AC15, AC22 and AC35 clause 3 all exit 1. Those tokens are test fixture strings or pre-existing names, not environment reads, and are therefore not a new credential surface; no NEW env name is read under this footer beyond `USE_JETSTREAM_STORE_DEFAULT`. AC38/AC39 use a call-syntax needle matching `env::var("NAME")`, `std::env::var("NAME")`, `env::var(CONSTANT)`, `Getenv("NAME")` and `GetEnv("NAME", …)`, which ignores literals, markers and bare `NATS_*` tokens; both bars execute verbatim to exit 0 + `OK` at this HEAD, with positive and negative needle controls recorded in Verification. | Editing the original clauses in place rejected: append-only rule and landed history. Ignoring the RED bars rejected: a broken mechanical bar would be misreported as green. Renaming the test fixtures to dodge the bar rejected: it rewrites landed code to satisfy a defective probe instead of fixing the probe. Closing with RED mechanical bars rejected: the closer needs an executable non-vacuous green bar; supersession by addition preserves both the history and a usable bar. |

## Acceptance criteria

- [x] **AC1 — Signal emits the presence carrier from the successful join and leave paths (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge -- --nocapture 2>&1 | grep -q 'PRESENCE_EMIT_JOIN_LEAVE' && echo OK; }` → exit 0, output `OK` (marker is printed only by the assertions that both hooks publish once and a failed join or a failed leave publishes nothing).
- [x] **AC2 — The published carrier has the pinned subject, closed payload and headers (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge -- --nocapture 2>&1 | grep -q 'PRESENCE_SUBJECT_AND_PAYLOAD_CLOSED' && echo OK; }` → exit 0, output `OK` (asserts literal `live.session.presence.<tenant>.<booking>`, exactly the four JSON keys `tenant_id`/`booking_id`/`participant_id`/`kind`, `event_type` and `Nats-Msg-Id` headers, and no PII key).
- [x] **AC3 — Presence carrier kinds map only to the existing closed signals (R3).** Pass bar: `{ set -o pipefail; cd apps/core && go test ./internal/session -run '^TestPresenceSignalMapping$' -count=1 2>&1 | grep -q -- '--- PASS: TestPresenceSignalMapping' && echo OK; }` → exit 0, output `OK` (the named test asserts both presence kinds map to `SessionJoined`/`SessionLeft`, confirm maps to none, cancel still maps to `SessionEnded`, and `IsPresenceEvent` is true only for the two new kinds).
- [x] **AC4 — Core forwards only after tenant, job and participant verification (R2).** Pass bar: `{ set -o pipefail; cd apps/core && go test ./internal/server -run '^TestSignalPresenceVerifiedForward$' -count=1 2>&1 | grep -q -- '--- PASS: TestSignalPresenceVerifiedForward' && echo OK; }` → exit 0, output `OK` (the named test drives the fake tenant context, the recorded job and the authoritative booking-row verifier and asserts one `SignalWorkflow` call carrying `session.LiveSessionSignal` with a verified participant id and the recorded workflow id).
- [x] **AC5 — Duplicate, replayed, forged and leave-without-join carriers change nothing (R4).** Pass bar: `{ set -o pipefail; cd apps/core && go test ./internal/server -run '^TestPresenceFailClosed$' -count=1 2>&1 | grep -q -- '--- PASS: TestPresenceFailClosed' && echo OK; }` → exit 0, output `OK` (the named test asserts zero signals for a repeated join, a replayed leave, a leave without a recorded join, a non-party participant id, a missing tenant context, a missing job, a nil signaller and a nil verifier).
- [x] **AC6 — A verified leave arms the workflow grace timer and a rejoin cancels it (R5).** Pass bar: `{ set -o pipefail; cd apps/core && out="$(go test ./internal/session -run '^TestLiveSessionWorkflowPresenceGrace$' -count=1 -v 2>&1)" && printf '%s\n' "$out" | grep -q 'GRACE_ARMED_ON_LAST_LEAVE' && printf '%s\n' "$out" | grep -q 'GRACE_CANCELLED_ON_REJOIN' && echo OK; }` → exit 0, output `OK` (both markers come from one hermetic Temporal test run with no live venue).
- [x] **AC7 — No fourth Temporal signal is introduced (R3).** Pass bar: `set -o pipefail; test -n "$(git log --format='%H' --grep='Refs: TKT-207ah')" && ! { git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git show --format= --unified=0 {} -- apps/core/internal/session/workflow.go | rg -q '^\+\s*Signal[A-Z][A-Za-z]+\s*='; } && echo OK` → exit 0, output `OK` (the `test -n` guard prevents an empty-history vacuous green).
- [x] **AC8 — No new proto, transport, credential or Signal→Temporal call lands under this footer (R1).** Pass bar: `set -o pipefail; test -n "$(git log --format='%H' --grep='Refs: TKT-207ah')" && git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git diff --name-only {}^! -- proto apps/gateway apps/web | wc -l | grep -qx '0' && ! { git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git show --format= --unified=0 {} -- apps/signal | rg -i '^\+.*(temporal|nats_[a-z_]+|rtc\.proto)' | rg -v 'NATS_TLS_CA' | grep -q .; } && echo OK` → exit 0, output `OK` (reuse of the existing `NATS_TLS_CA` line is allowed; any new env name, proto field or Temporal reference is rejected).
- [x] **AC9 — Presence carrier kinds map only to the existing closed signals (R3; corrected re-bar of AC3).** Pass bar: `{ set -o pipefail; cd apps/core && go test ./internal/session -run '^TestPresenceSignalMapping$' -count=1 -v 2>&1 | grep -q -- '--- PASS: TestPresenceSignalMapping' && echo OK; }` → exit 0, output `OK` (single outcome: the named test passes and emits `--- PASS:`; `-v` is required — executed control in Verification). SUPERSEDES AC3 at close; AC3 stays as landed history.
- [x] **AC10 — Core forwards only after tenant, job and participant verification (R2; corrected re-bar of AC4).** Pass bar: `{ set -o pipefail; cd apps/core && go test ./internal/server -run '^TestSignalPresenceVerifiedForward$' -count=1 -v 2>&1 | grep -q -- '--- PASS: TestSignalPresenceVerifiedForward' && echo OK; }` → exit 0, output `OK` (single outcome: the named test passes and emits `--- PASS:`; same fake tenant context, recorded job and booking-row verifier assertions as AC4). SUPERSEDES AC4 at close; AC4 stays as landed history.
- [x] **AC11 — Duplicate, replayed, forged and leave-without-join carriers change nothing (R4; corrected re-bar of AC5).** Pass bar: `{ set -o pipefail; cd apps/core && go test ./internal/server -run '^TestPresenceFailClosed$' -count=1 -v 2>&1 | grep -q -- '--- PASS: TestPresenceFailClosed' && echo OK; }` → exit 0, output `OK` (single outcome: the named test passes and emits `--- PASS:`; same eight refusal cases as AC5). SUPERSEDES AC5 at close; AC5 stays as landed history.
- [x] **AC12 — The opaque participant id survives Signal → Core → workflow as a string (R2).** Pass bar: `{ set -o pipefail; cd apps/core && go test ./internal/server -run '^TestPresenceParticipantIDSurvivesCarrier$' -count=1 -v 2>&1 | grep -q -- '--- PASS: TestPresenceParticipantIDSurvivesCarrier' && echo OK; }` → exit 0, output `OK` (single outcome: the named test drives an opaque `participant_id` string through `liveSessionPayload`, `consumeLiveSessionMessage`, the new narrow mapper signature and the presence forwarder on the verified TenantContext, and asserts no `uuid.UUID` conversion touches that id).
- [x] **AC13 — The opaque participant id is verified byte-exactly with no parse (R2).** Pass bar: `{ set -o pipefail; cd apps/core && go test ./internal/server -run '^TestPresenceOpaqueParticipantIDVerifiedWithoutParse$' -count=1 -v 2>&1 | grep -q -- '--- PASS: TestPresenceOpaqueParticipantIDVerifiedWithoutParse' && echo OK; }` → exit 0, output `OK` (single outcome: the named test asserts byte-exact string comparison against `BookingSnapshot.ProviderID`/`ConsumerID` for a string `LiveSessionSignal.ParticipantID` and string Signal `peer_id`, zero parse calls, and refusal of every non-matching id).
- [x] **AC14 — No presence carrier is published from a failed join or a refused leave (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestPresenceNoEmitOnFailedJoinOrRefusedLeave -- --nocapture 2>&1 | grep -q 'PRESENCE_NO_EMIT_ON_FAILED_JOIN_OR_REFUSED_LEAVE' && echo OK; }` → exit 0, output `OK` (single outcome: the named test drives every `handle_join` error branch at `endpoint.rs:662,668-678,682-697` and the `Err(PeerNotInRoom)` leave branch at `:943-945` and asserts zero publishes from each; `on_disconnect` is excluded per the added Decision row and Risk R6).
- [x] **AC15 — Every new environment name under this footer is in the pinned `NATS_*` allowlist (R1).** Pass bar: `set -o pipefail; test -n "$(git log --format='%H' --grep='Refs: TKT-207ah')" && { git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git show --format= --unified=0 {} -- apps/signal apps/core/internal/server apps/core/internal/session | rg '^\+' | rg -o 'NATS_[A-Z0-9_]+|env::var\("[A-Z0-9_]+"\)|Getenv\("[A-Z0-9_]+"\)' | sort -u || true; } | { rg -v 'NATS_TLS_CA' || true; } | wc -l | grep -qx '0' && echo OK` → exit 0, output `OK` (allowlist is exactly `NATS_TLS_CA`; any other `NATS_*` name or added env-read literal is refused; the AC8 case-sensitivity asymmetry stands as landed history).

- [x] **AC16 — The presence publisher is selected by the existing `SIGNAL_JETSTREAM_URL` flag (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestPresencePublisherSelectedBySignalJetstreamUrl -- --nocapture 2>&1 | grep -q 'PRESENCE_PUBLISHER_SELECTED_BY_SIGNAL_JETSTREAM_URL' && echo OK; }` → exit 0, output `OK` (single outcome: the named test prints the positive literal marker only when both composition branches are asserted — non-empty `SIGNAL_JETSTREAM_URL` selects `JetStreamPresencePublisher` over an injected fake context, and unset selects `InMemoryPresencePublisher`). If the integration test cannot observe composition, the same named test and marker may live in an in-crate test under `apps/signal`; the command above is the naming contract either way. This AC supplements AC1/AC2; no original AC is edited.
- [x] **AC17 — The live-session room lifecycle selects JetStream via the existing `SIGNAL_JETSTREAM_URL` (R1; corrected scope, supersedes AC16 at close).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestRoomLifecycleJetStreamSelectedBySignalJetstreamUrl -- --nocapture 2>&1 | grep -q 'ROOM_LIFECYCLE_JETSTREAM_SELECTED_BY_SIGNAL_JETSTREAM_URL' && echo OK; }` → exit 0, output `OK` (single outcome: the named test prints the positive literal marker only after all three assertions hold — a non-empty reachable URL yields `room_lifecycle.is_jetstream() == true`, `is_live_kv() == true` and a `JetStreamPresencePublisher`; an unset URL yields the in-memory lifecycle/publisher pair; a set-but-unreachable URL refuses the composition rather than falling back). An injected fake connect seam may be used for the reachable and unreachable branches; if the integration test cannot observe composition, the same named test and marker may live in an in-crate test under `apps/signal`. AC16 stays as supplementary evidence of the publisher half only; no original AC is edited.

The bars below are appended by addition. AC18–AC21 supersede AC16/AC17 at close by addition; AC22 supersedes AC15's env-name allowlist at close by addition. No tri-state `ROOM_LIFECYCLE_STORE` AC18–AC21 landed — that draft was superseded by the user's final boolean ruling before any byte was written, so AC18–AC21 below are the first landed bars under those numbers; had tri-state AC18–AC21 landed, these rows would supersede them at close too. AC15, AC16 and AC17 stay byte-identical as landed history. Needles are deliberately long and distinct so one named test can carry several markers without colliding with the superseded shorter ones.

- [x] **AC18 — `USE_JETSTREAM_STORE_DEFAULT=true` selects live KV and the JetStream publisher at the non-production seam (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestUseJetstreamStoreDefaultTrueSelectsLive -- --nocapture 2>&1 | grep -q 'USE_JETSTREAM_STORE_DEFAULT_TRUE_SELECTS_LIVE_KV_AND_PUBLISHER' && echo OK; }` → exit 0, output `OK` (single positive outcome: the named test prints the long marker only after asserting that a byte-exact `true` on a non-production seam selects `is_live_kv() == true` and a `JetStreamPresencePublisher` over one cloned context, and that a connect failure refuses the composition with no in-memory downgrade; an injected fake connect seam may drive both branches; if the integration test cannot observe composition, the same named test and marker may live in an in-crate test under `apps/signal`).
- [x] **AC19 — `USE_JETSTREAM_STORE_DEFAULT=false` or unset keeps the in-memory pair (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestUseJetstreamStoreDefaultFalseKeepsInmem -- --nocapture 2>&1 | grep -q 'USE_JETSTREAM_STORE_DEFAULT_FALSE_KEEPS_INMEM_PAIR' && echo OK; }` → exit 0, output `OK` (single positive outcome: the named test prints the long marker only after asserting that byte-exact `false` and an unset flag each select the existing in-memory lifecycle and `InMemoryPresencePublisher` pair at the non-production seam; if the integration test cannot observe composition, the same named test and marker may live in an in-crate test under `apps/signal`).
- [x] **AC20 — Every value other than byte-exact `true`/`false` refuses to serve (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestUseJetstreamStoreDefaultInvalidRefuses -- --nocapture 2>&1 | grep -q 'USE_JETSTREAM_STORE_DEFAULT_INVALID_REFUSES_TO_SERVE' && echo OK; }` → exit 0, output `OK` (single positive outcome: the named test prints the long marker only after asserting that `TRUE`, `1`, `yes` and at least one other non-empty non-canonical value each refuse the composition — no defaulting and no in-memory fallback; unset/empty remains `false` per AC19; an in-crate test under `apps/signal` may carry the same name and marker if the integration test cannot drive the seam).
- [x] **AC21 — `USE_JETSTREAM_STORE_DEFAULT=false` never downgrades a production JetStream venue (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestUseJetstreamStoreDefaultProdNoDowngrade -- --nocapture 2>&1 | grep -q 'USE_JETSTREAM_STORE_DEFAULT_FALSE_PROD_KEEPS_JETSTREAM' && echo OK; }` → exit 0, output `OK` (single positive outcome: the named test prints the long marker only after asserting that in a production-configured venue with a non-empty `SIGNAL_JETSTREAM_URL`, `USE_JETSTREAM_STORE_DEFAULT=false` leaves the existing live `create_signaling_state_jetstream` composition byte-identical; no production discriminator exists in Signal at HEAD, so the test drives the URL-authoritative seam through an injected fake; an in-crate test under `apps/signal` may carry the same name and marker).
- [x] **AC22 — The only new environment name under this footer is `USE_JETSTREAM_STORE_DEFAULT` (R1; corrected census, supersedes AC15 at close).** Pass bar: `set -o pipefail; test -n "$(git log --format='%H' --grep='Refs: TKT-207ah')" && { { git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git show --format= --unified=0 {} -- apps/signal apps/core/internal/server apps/core/internal/session | rg '^\+' | rg -o '(env::var|Getenv)\("[A-Z0-9_]+"\)|NATS_[A-Z0-9_]+|USE_JETSTREAM_STORE_DEFAULT' || true; } | sed -E 's/.*\("([A-Z0-9_]+)"\)/\1/' | sort -u | { rg -v '^(NATS_TLS_CA|USE_JETSTREAM_STORE_DEFAULT)$' || true; } | wc -l | grep -qx '0'; } && echo OK` → exit 0, output `OK` (single outcome: the count of disallowed env names in added lines is exactly 0; the `test -n` guard prevents an empty-history vacuous green. Allowed set is exactly `USE_JETSTREAM_STORE_DEFAULT` and `NATS_TLS_CA`; pre-existing `NATS_*` names outside this footer are unaffected and no other new `env::var` or `Getenv` literal is admitted. AC15 stays byte-identical as landed history.)

The bar below is appended by addition. AC23 supersedes AC21 at close by addition; AC18 and AC20 are explicitly non-prod scoped by the added Implementation-details note above, while their original text stays byte-identical. Its needle is long and distinct so it cannot collide with the shorter superseded markers.

- [x] **AC23 — In production the flag is inert for every value (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestUseJetstreamStoreDefaultIgnoredInProdForAllValues -- --nocapture 2>&1 | grep -q 'USE_JETSTREAM_STORE_DEFAULT_IGNORED_IN_PROD_FOR_ALL_VALUES' && echo OK; }` → exit 0, output `OK` (single positive outcome: the named test prints the long marker only after asserting, for `true`, `false`, unset and at least one invalid value (`TRUE`/`1`/`yes`), that a production-configured venue keeps the JetStream composition byte-identical and that the flag caused no fatal, no refuse-to-serve, no warning and no in-memory downgrade; no production discriminator exists in Signal, so the test drives an injected production composition seam and must not invent a prod URL path; an in-crate test under `apps/signal` may carry the same name and marker).


The two bars below are appended by addition. AC24 supersedes AC19's `false` half at close by addition; AC25 pins the unset half that AC19 conflated with `false`; AC19 stays byte-identical. The prod-inert AC23 and the non-prod true/invalid bars AC18/AC20 stay in force. Needles are long and distinct so they cannot collide with superseded shorter markers.

- [x] **AC24 — `false` overrides a set `SIGNAL_JETSTREAM_URL` and forces the in-memory pair (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestUseJetstreamStoreDefaultFalseOverridesSetUrl -- --nocapture 2>&1 | grep -q 'USE_JETSTREAM_STORE_DEFAULT_FALSE_OVERRIDES_SET_URL' && echo OK; }` → exit 0, output `OK` (single positive outcome: the named test prints the long marker only after asserting that at a non-production seam with a non-empty `SIGNAL_JETSTREAM_URL`, byte-exact `false` selects the in-memory lifecycle and `InMemoryPresencePublisher`, and that no `JetStreamPresencePublisher` is selected; an injected fake carrier may drive the branch; an in-crate test under `apps/signal` may carry the same name and marker).
- [x] **AC25 — Unset flag falls through to the ambient URL selector unchanged (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestUseJetstreamStoreDefaultUnsetFollowsAmbient -- --nocapture 2>&1 | grep -q 'USE_JETSTREAM_STORE_DEFAULT_UNSET_FOLLOWS_AMBIENT' && echo OK; }` → exit 0, output `OK` (single positive outcome: the named test prints the long marker only after asserting both ambient branches with the flag unset — a non-empty `SIGNAL_JETSTREAM_URL` selects the live KV lifecycle + `JetStreamPresencePublisher`, and an unset URL selects the in-memory lifecycle + `InMemoryPresencePublisher` — with no override applied in either case; an injected fake carrier may drive the branches; an in-crate test under `apps/signal` may carry the same name and marker).

The two bars below are appended by addition. AC24 supersedes AC19's `false` half at close by addition; AC25 pins the unset half that AC19 conflated with `false`; AC19 stays byte-identical. The prod-inert AC23 and the non-prod true/invalid bars AC18/AC20 stay in force. Needles are long and distinct so they cannot collide with superseded shorter markers.

- [x] **AC24 — `false` overrides a set `SIGNAL_JETSTREAM_URL` and forces the in-memory pair (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestUseJetstreamStoreDefaultFalseOverridesSetUrl -- --nocapture 2>&1 | grep -q 'USE_JETSTREAM_STORE_DEFAULT_FALSE_OVERRIDES_SET_URL' && echo OK; }` → exit 0, output `OK` (single positive outcome: the named test prints the long marker only after asserting that at a non-production seam with a non-empty `SIGNAL_JETSTREAM_URL`, byte-exact `false` selects the in-memory lifecycle and `InMemoryPresencePublisher`, and that no `JetStreamPresencePublisher` is selected; an injected fake carrier may drive the branch; an in-crate test under `apps/signal` may carry the same name and marker).
- [x] **AC25 — Unset flag falls through to the ambient URL selector unchanged (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestUseJetstreamStoreDefaultUnsetFollowsAmbient -- --nocapture 2>&1 | grep -q 'USE_JETSTREAM_STORE_DEFAULT_UNSET_FOLLOWS_AMBIENT' && echo OK; }` → exit 0, output `OK` (single positive outcome: the named test prints the long marker only after asserting both ambient branches with the flag unset — a non-empty `SIGNAL_JETSTREAM_URL` selects the live KV lifecycle + `JetStreamPresencePublisher`, and an unset URL selects the in-memory lifecycle + `InMemoryPresencePublisher` — with no override applied in either case; an injected fake carrier may drive the branches; an in-crate test under `apps/signal` may carry the same name and marker).

The bars below are appended by addition. AC26–AC29 supersede AC16/AC17 and the earlier venue-scoped / prod-inert AC18–AC24 at close by addition; AC25's unset-ambient pin stays in force and is re-pinned by AC28. All originals stay byte-identical. These are venue-uniform: no venue check may short-circuit the flag read. Needles are long and distinct so they cannot collide with superseded shorter markers.

- [x] **AC26 — `false` overrides a set URL in any venue (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestUseJetstreamStoreDefaultFalseOverridesInAnyVenue -- --nocapture 2>&1 | grep -q 'USE_JETSTREAM_STORE_DEFAULT_FALSE_OVERRIDES_IN_ANY_VENUE' && echo OK; }` → exit 0, output `OK` (single positive outcome: the named test prints the long marker only after asserting, in both a dev-marked and a prod-marked composition with a non-empty `SIGNAL_JETSTREAM_URL`, that exact `false` selects the in-memory lifecycle + `InMemoryPresencePublisher` and that no `JetStreamPresencePublisher` is selected; injected fakes may drive the compositions; an in-crate test under `apps/signal` may carry the same name and marker).
- [x] **AC27 — `true` selects live KV plus the JetStream publisher in any venue (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestUseJetstreamStoreDefaultTrueSelectsLiveInAnyVenue -- --nocapture 2>&1 | grep -q 'USE_JETSTREAM_STORE_DEFAULT_TRUE_SELECTS_LIVE_IN_ANY_VENUE' && echo OK; }` → exit 0, output `OK` (single positive outcome: the named test prints the long marker only after asserting that exact `true` yields `is_live_kv() == true` and a `JetStreamPresencePublisher` over one cloned context in both a dev-marked and a prod-marked composition, with a connect failure refusing rather than downgrading; injected fakes may drive the branches; an in-crate test under `apps/signal` may carry the same name and marker).
- [x] **AC28 — Unset flag follows the ambient URL selector (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestUseJetstreamStoreDefaultUnsetFollowsAmbient -- --nocapture 2>&1 | grep -q 'USE_JETSTREAM_STORE_DEFAULT_UNSET_FOLLOWS_AMBIENT' && echo OK; }` → exit 0, output `OK` (single positive outcome: the named test prints the long marker only after asserting both ambient branches with the flag unset — a non-empty `SIGNAL_JETSTREAM_URL` selects live KV + `JetStreamPresencePublisher`, and an unset URL selects the in-memory pair — with no override applied in either case; an in-crate test under `apps/signal` may carry the same name and marker).
- [x] **AC29 — Invalid values refuse wherever the flag is set (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge TestUseJetstreamStoreDefaultInvalidRefuses -- --nocapture 2>&1 | grep -q 'USE_JETSTREAM_STORE_DEFAULT_INVALID_REFUSES' && echo OK; }` → exit 0, output `OK` (single positive outcome: the named test prints the long marker only after asserting that `TRUE`, `1`, `yes` and at least one other non-canonical value refuse the composition in both a dev-marked and a prod-marked venue — no venue-aware exemption, no defaulting, no in-memory fallback; unset/empty remains ambient per AC28; an in-crate test under `apps/signal` may carry the same name and marker).

The six bars below are appended by addition. AC30–AC34 are the exact captured-output form of the five named Go tests from AC9–AC13, whose byte-identical piped `grep -q` text exits 141 verbatim under `set -o pipefail` (SIGPIPE); AC35 re-bars AC8 against current bytes and this footer's added lines for the prose-free prohibited contract. All originals stay byte-identical and are SUPERSEDED AT CLOSE by these bars per the two decision rows above. No box is ticked by this amendment and `Status` stays `open`.

- [x] **AC30 — Presence carrier kinds map only to the existing closed signals (corrected re-bar of AC9; AC9 stays byte-identical). (R3)** Pass bar: `cd apps/core && out=$(go test ./internal/session -run '^TestPresenceSignalMapping$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestPresenceSignalMapping' && echo OK` → exit 0, output `OK` (single outcome: the named test passes and its captured output carries the literal `--- PASS: TestPresenceSignalMapping` line; executed green 2026-11-27 in Verification). SUPERSEDES AC9 at close; AC9's 141 bar is never re-run by the closer.
- [x] **AC31 — Core forwards only after tenant, job and participant verification (corrected re-bar of AC10; AC10 stays byte-identical). (R2)** Pass bar: `cd apps/core && out=$(go test ./internal/server -run '^TestSignalPresenceVerifiedForward$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestSignalPresenceVerifiedForward' && echo OK` → exit 0, output `OK` (single outcome, same fake tenant context, recorded job and booking-row verifier assertions as AC10). SUPERSEDES AC10 at close; AC10's 141 bar is never re-run by the closer.
- [x] **AC32 — Duplicate, replayed, forged and leave-without-join carriers change nothing (corrected re-bar of AC11; AC11 stays byte-identical). (R4)** Pass bar: `cd apps/core && out=$(go test ./internal/server -run '^TestPresenceFailClosed$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestPresenceFailClosed' && echo OK` → exit 0, output `OK` (single outcome, same eight refusal cases as AC11). SUPERSEDES AC11 at close; AC11's 141 bar is never re-run by the closer.
- [x] **AC33 — The opaque participant id survives Signal → Core → workflow as a string (corrected re-bar of AC12; AC12 stays byte-identical). (R2)** Pass bar: `cd apps/core && out=$(go test ./internal/server -run '^TestPresenceParticipantIDSurvivesCarrier$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestPresenceParticipantIDSurvivesCarrier' && echo OK` → exit 0, output `OK` (single outcome, opaque string through the pinned carrier/mapper/forwarder seam, no UUID conversion). SUPERSEDES AC12 at close; AC12's 141 bar is never re-run by the closer.
- [x] **AC34 — The opaque participant id is verified byte-exactly with no parse (corrected re-bar of AC13; AC13 stays byte-identical). (R2)** Pass bar: `cd apps/core && out=$(go test ./internal/server -run '^TestPresenceOpaqueParticipantIDVerifiedWithoutParse$' -count=1 -v 2>&1) && printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestPresenceOpaqueParticipantIDVerifiedWithoutParse' && echo OK` → exit 0, output `OK` (single outcome, byte-exact string comparison, zero parse calls, refusal of every non-match). SUPERSEDES AC13 at close; AC13's 141 bar is never re-run by the closer.
- [x] **AC35 — No Temporal SDK import, `temporalio` crate, workflow-id literal, Signal→workflow-SDK call or new credential lands under this footer (corrected re-bar of AC8; AC8 stays byte-identical). (R1)** Pass bar: `set -o pipefail; test -n "$(git log --format='%H' --grep='Refs: TKT-207ah')" && ! rg -n 'temporalio|temporal_sdk|temporal-sdk|signal_workflow|SignalWorkflow|signalWithStartWorkflow|workflow_id|workflow-id|WorkflowID|TEMPORAL_[A-Z0-9_]*(KEY|TOKEN|SECRET|PASSWORD|CREDENTIAL)' apps/signal && ! { git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git show --format= --unified=0 {} -- apps/signal | rg '^\+' | rg 'temporalio|temporal_sdk|temporal-sdk|signal_workflow|SignalWorkflow|signalWithStartWorkflow|workflow_id|workflow-id|WorkflowID|TEMPORAL_[A-Z0-9_]*(KEY|TOKEN|SECRET|PASSWORD|CREDENTIAL)'; } && ! { git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git show --format= --unified=0 {} -- apps/signal | rg '^\+' | rg -o 'NATS_[A-Z0-9_]+' | rg -v '^NATS_TLS_CA$'; } && echo OK` → exit 0, output `OK` (single outcome: zero prohibited code-construct needles in current `apps/signal` bytes and in this footer's added lines; the `test -n` guard prevents an empty-history vacuous green; case-insensitive prose such as the explanatory comments in `a4d305313` and the pre-existing `env.example:23-24` config does not match the code-construct needles). SUPERSEDES AC8 at close; AC8 is never re-run by the closer.

The two bars below are appended by addition under the 2026-11-27 NATS-unavailable ruling. AC36 and AC37 SUPERSEDE AT CLOSE any earlier connect-failure-refuse row or clause named in the withdrawal decision row above; those originals stay byte-identical and are never re-run as close bars. Both bars are RED at HEAD — the named tests and markers do not exist yet — so they are executable contracts for the later implementation lane, not claims of a delivered behavior. No box is ticked by this amendment.

- [x] **AC36 — NATS-unavailable connect failure degrades to the in-memory lifecycle and keeps serving (R1).** Named Signal test `TestRoomLifecycleDegradesToInmemWhenNatsUnavailable` with the positive guarded marker `ROOM_LIFECYCLE_DEGRADES_TO_INMEM_WHEN_NATS_UNAVAILABLE`: a simulated NATS connect failure selects the in-memory room lifecycle + `InMemoryPresencePublisher`, the listener still binds and serves (no bare `return` before bind, no panic, no refuse), and a LOUD warning distinct from "refusing to serve with in-memory lifecycle" is emitted. Pass bar (single outcome, captured output, positive guard): `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; out=$(cargo test -p signal --test rtc_presence_bridge TestRoomLifecycleDegradesToInmemWhenNatsUnavailable -- --nocapture 2>&1) && printf '%s\n' "$out" | grep -Fq -- 'ROOM_LIFECYCLE_DEGRADES_TO_INMEM_WHEN_NATS_UNAVAILABLE' && echo OK; }` → exit 0, output `OK` only when the marker is printed. The in-memory publisher is hermetic/test-only and presence does not reach Core in this mode (Risk R8); this bar does not claim grace follows real peers while degraded. If the integration test cannot drive composition, the same named test and marker may live in an in-crate test under `apps/signal`; the command above is the naming contract either way.
- [x] **AC37 — An invalid store flag still refuses even though NATS-unavailable degrades (R1).** Named Signal test `TestInvalidFlagStillRefuses` with the positive guarded marker `INVALID_FLAG_STILL_REFUSES`: byte-exact non-canonical values (`TRUE`, `1`, `yes` and at least one other) still fail closed in every venue where the flag is set, with no in-memory downgrade, proving the NATS-unavailable degradation is narrow and does not excuse invalid configuration. Pass bar (single outcome, captured output, positive guard): `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; out=$(cargo test -p signal --test rtc_presence_bridge TestInvalidFlagStillRefuses -- --nocapture 2>&1) && printf '%s\n' "$out" | grep -Fq -- 'INVALID_FLAG_STILL_REFUSES' && echo OK; }` → exit 0, output `OK` only when the marker is printed. If the integration test cannot drive the flag seam, the same named test and marker may live in an in-crate test under `apps/signal`; the command above is the naming contract either way.

The two bars below are appended by addition. AC38 is a corrected env-name census that counts only ACTUAL environment reads, and AC39 asserts that no credential, TLS, secret or key env name is read beyond that allowlist; both SUPERSEDE AT CLOSE the `NATS_*` census clauses of AC15, AC22 and AC35. The three original ACs stay byte-identical as landed history and their census clauses are never re-run by the closer. The needle matches only env-read call syntax — `env::var("NAME")`, `std::env::var("NAME")`, `env::var(CONSTANT)`, `Getenv("NAME")` and `GetEnv("NAME", …)` — never a bare `NATS_[A-Z0-9_]+` token, a literal string or a marker constant. The allowlist is exactly the one new name `USE_JETSTREAM_STORE_DEFAULT` plus the pre-existing `NATS_TLS_CA` NATS CA read and the pre-existing `SIGNAL_JETSTREAM_URL` carrier re-added by the flag diff; any other name read in added lines under `Refs: TKT-207ah` is refused. No existing box is changed or ticked by this amendment and `Status` stays `open`.

- [x] **AC38 — The env-name census counts actual reads only: the sole new name is `USE_JETSTREAM_STORE_DEFAULT` (R1; corrected census, supersedes the `NATS_*` census clauses of AC15 and AC22 and clause 3 of AC35 at close).** Pass bar: `set -o pipefail; test -n "$(git log --format='%H' --grep='Refs: TKT-207ah')" && { { git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git show --format= --unified=0 {} -- apps/signal apps/core/internal/server apps/core/internal/session | rg '^\+' | rg -o '(env::var|Getenv|GetEnv)\("?[A-Z][A-Z0-9_]*"?' | sed -E 's/.*\("?([A-Z][A-Z0-9_]*)"?/\1/' | sort -u || true; } | { rg -v '^(NATS_TLS_CA|USE_JETSTREAM_STORE_DEFAULT|SIGNAL_JETSTREAM_URL)$' || true; } | wc -l | grep -qx '0'; } && echo OK` → exit 0, output `OK` (single outcome: the count of disallowed names actually read in added lines is exactly 0; the `test -n` guard prevents an empty-history vacuous green; the `NATS_URL` venue constant, the `NATS_UNAVAILABLE` marker substring and every other literal or fixture token are ignored because they are not env reads). SUPERSEDES the census clauses of AC15, AC22 and AC35 at close; their original text is never re-run.
- [x] **AC39 — No new credential, TLS, secret or key env name is read under this footer (R1; same read-only needle, supersedes the `NATS_*` census clauses of AC15, AC22 and AC35 at close).** Pass bar: `set -o pipefail; test -n "$(git log --format='%H' --grep='Refs: TKT-207ah')" && { { git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git show --format= --unified=0 {} -- apps/signal apps/core/internal/server apps/core/internal/session | rg '^\+' | rg -o '(env::var|Getenv|GetEnv)\("?[A-Z][A-Z0-9_]*"?' | sed -E 's/.*\("?([A-Z][A-Z0-9_]*)"?/\1/' | sort -u || true; } | { rg '(SECRET|TOKEN|PASSWORD|CREDENTIAL|PRIVATE_KEY|API_KEY|TLS|CERT|CRED)' || true; } | { rg -v '^(NATS_TLS_CA|USE_JETSTREAM_STORE_DEFAULT|SIGNAL_JETSTREAM_URL)$' || true; } | wc -l | grep -qx '0'; } && echo OK` → exit 0, output `OK` (single outcome: zero names matching `SECRET|TOKEN|PASSWORD|CREDENTIAL|PRIVATE_KEY|API_KEY|TLS|CERT|CRED` survive the allowlist filter over actual env reads in added lines; `NATS_TLS_CA` is the pinned pre-existing TLS-named CA read and is allowed; `test -n` prevents a vacuous green). SUPERSEDES the census clauses of AC15, AC22 and AC35 at close; their original text is never re-run.

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |

## Verification

Cut-time baseline probes (repo root, 2026-11-27, HEAD `b29b0846b`):

```
rg -n 'SignalSessionJoined\|SignalSessionLeft\|grace' apps/core/internal/session/workflow.go
  → :54-56 closed names; :317-318 receivers; :402-403 selectors; :488/:515 handlers; :511-526 grace cancel/arm
rg -n 'ReconciliationSignalForEvent|liveSessionStreamSubjects|liveSessionEventHeader|scope.Lookup' apps/core/internal/server/live_session_trigger.go
  → :91 "live.session.>"; :418-421 liveSessionPayload; :485 job lookup; :516 only cancel mapped; :833 event_type header; :874 prefix subscribe
rg -n 'pub peers|fn peer_count' apps/signal/src/rtc/signaling/jetstream_lifecycle.rs → :104 peers, :118 peer_count, :871 impl
rg -n 'temporal' apps/signal/src apps/signal/Cargo.toml → no matches (no Signal Temporal SDK)
rg -n 'async-nats' apps/signal/Cargo.toml → :42 async-nats 0.50.0 with jetstream/kv
```

Implementation pastes the eight AC bars plus the Rust and Go static gates here; QA rows are filed under `## Audit`.

### PASS-1 FIX SET verification (2026-11-27, executed at HEAD `0fd35caf7`)

RED at HEAD — every named test in AC9–AC14 is absent from the tree (`rg -l --glob '*.go' '<test name>' apps` → no file; `rg -n 'TestPresenceNoEmitOnFailedJoinOrRefusedLeave|PRESENCE_NO_EMIT_ON_FAILED_JOIN_OR_REFUSED_LEAVE' apps/signal` → no matches; `apps/signal/tests/rtc_presence_bridge.rs` absent). Each positive `--- PASS:` guard therefore finds no matching line and exits 1:

```
# AC9  TestPresenceSignalMapping
$ cd apps/core && go test ./internal/session -run '^TestPresenceSignalMapping$' -count=1 -v
  → ok github.com/csprng/core/internal/session 0.010s [no tests to run]; '--- PASS:' lines = 0; bar exit 1
# AC10 TestSignalPresenceVerifiedForward
$ cd apps/core && go test ./internal/server -run '^TestSignalPresenceVerifiedForward$' -count=1 -v
  → ok github.com/csprng/core/internal/server 0.014s [no tests to run]; '--- PASS:' lines = 0; bar exit 1
# AC11 TestPresenceFailClosed
$ cd apps/core && go test ./internal/server -run '^TestPresenceFailClosed$' -count=1 -v
  → ok github.com/csprng/core/internal/server 0.013s [no tests to run]; '--- PASS:' lines = 0; bar exit 1
# AC12 TestPresenceParticipantIDSurvivesCarrier
$ cd apps/core && go test ./internal/server -run '^TestPresenceParticipantIDSurvivesCarrier$' -count=1 -v
  → ok github.com/csprng/core/internal/server 0.013s [no tests to run]; '--- PASS:' lines = 0; bar exit 1
# AC13 TestPresenceOpaqueParticipantIDVerifiedWithoutParse
$ cd apps/core && go test ./internal/server -run '^TestPresenceOpaqueParticipantIDVerifiedWithoutParse$' -count=1 -v
  → ok github.com/csprng/core/internal/server 0.013s [no tests to run]; '--- PASS:' lines = 0; bar exit 1
# AC14 named Rust test and marker absent
$ test -s apps/signal/tests/rtc_presence_bridge.rs → exit 1 (file absent)
```

`-v` necessity control (executed in a throwaway Go module outside the repo, not committed; module name `vprobe`, single passing `TestVProbePass`):

```
$ go test ./...          (from that throwaway module)
  → ok  vprobe  0.002s; grep -c -- '--- PASS: TestVProbePass' = 0
$ go test -v ./...       (same module)
  → === RUN TestVProbePass / --- PASS: TestVProbePass (0.00s) / PASS / ok vprobe 0.002s
    grep -c -- '--- PASS: TestVProbePass' = 1
```

GREEN source bars at the same HEAD (footer history = 2 commits: `0c91896c`, `6e81ee89`):

```
$ AC7 source bar                                  → OK, exit 0 (no added Signal* constant)
$ AC8 source bar                                  → OK, exit 0
$ AC15 new source bar                             → OK, exit 0 (0 disallowed env tokens)
$ rg -n 'ProviderID  string|ConsumerID  string' apps/core/internal/session/service.go
  → :76-77 string (also :141-142)
$ rg -n 'ParticipantID string' apps/core/internal/session/workflow.go
  → :103 string
$ rg -n 'peer_id: String|peer_id: claims.sub.clone()' apps/signal/src/rtc/signaling/endpoint.rs
  → :150 String; :411 claims.sub
$ rg -n 'ServerMessage::Join \{|ServerMessage::Error \{|Ok\(LeaveResult::' apps/signal/src/rtc/signaling/endpoint.rs
  → :662,:674,:685,:693 error returns; :712 successful Join; :926,:933,:938 Ok(LeaveResult::…); :943 Err
```

AC15 is GREEN at HEAD by design (a negative probe over added lines has nothing to reject), while AC9–AC14 are RED; all seven bars turn green only when the named tests land. AC8's case-insensitive `rg -i` match paired with case-sensitive `rg -v 'NATS_TLS_CA'` asymmetry is pre-existing landed text: it stands as landed history under the append-only rule and is not edited here; AC15 is the added symmetric probe.

### Env-flag publisher selection amendment verification (2026-11-27, executed at HEAD `a4d305313fed15212cd648bde861419eb1d696e7`)

RED at HEAD — AC16's named test and positive marker are absent, so its guard cannot go green yet:

```
$ git grep -n -e 'TestPresencePublisherSelectedBySignalJetstreamUrl' -e 'PRESENCE_PUBLISHER_SELECTED_BY_SIGNAL_JETSTREAM_URL' HEAD -- apps/signal
  → no matches (exit 1). apps/signal/tests/rtc_presence_bridge.rs exists at HEAD, but neither the test name nor the marker does;
    the AC16 `grep -q` therefore finds no marker and the bar exits 1 until the named test lands.
```

Env-name census under this footer — no new environment name, AC15 unchanged:

```
$ git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git show --format= --unified=0 {} -- apps/signal apps/core/internal/server apps/core/internal/session | rg '^\+' | rg -o 'NATS_[A-Z0-9_]+|env::var\("[A-Z0-9_]+"\)|Getenv\("[A-Z0-9_]+"\)' | sort -u
  → NATS_TLS_CA (only token)
$ git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git show --format= --unified=0 {} -- apps/signal apps/core/internal/server apps/core/internal/session | rg '^\+' | rg -o 'NATS_[A-Z0-9_]+|env::var\("[A-Z0-9_]+"\)|Getenv\("[A-Z0-9_]+"\)' | sort -u | rg -v 'NATS_TLS_CA' | wc -l
  → 0; AC15 re-run at this HEAD → OK, exit 0
```

Composition and dev-config evidence (names and line anchors only; no value printed):

```
$ git show HEAD:apps/signal/src/initializers/initialize_socketio.rs | sed -n '122,142p'
  → :128 std::env::var("SIGNAL_JETSTREAM_URL"); non-empty → create_signaling_state_jetstream;
    :137-141 connect error → refuse to serve (no in-memory downgrade); otherwise create_signaling_state
$ git show HEAD:apps/signal/src/rtc/signaling/endpoint.rs | sed -n '995,1037p'
  → :1005 create_signaling_state wires InMemoryPresencePublisher;
    :1027-1035 create_signaling_state_jetstream clones the lifecycle context and wires JetStreamPresencePublisher
$ grep -qE '^SIGNAL_JETSTREAM_URL=' apps/signal/.env
  → exit 0: key present in the dev .env (value not inspected or printed)
```

### Room-lifecycle selector correction verification (2026-11-27, executed at HEAD `a4d305313fed15212cd648bde861419eb1d696e7`)

RED at HEAD — AC17's named test and positive marker are absent:

```
$ git grep -n -e 'TestRoomLifecycleJetStreamSelectedBySignalJetstreamUrl' -e 'ROOM_LIFECYCLE_JETSTREAM_SELECTED_BY_SIGNAL_JETSTREAM_URL' HEAD -- apps/signal
  → no matches (exit 1); the AC17 `grep -q` guard cannot go green until the named test lands.
```

Selector, composition and dev-venue evidence (value never printed):

```
$ git show HEAD:apps/signal/src/initializers/initialize_socketio.rs | sed -n '122,148p'
  → :128 non-empty SIGNAL_JETSTREAM_URL → create_signaling_state_jetstream; :137-141 connect error → refuse to serve
$ git show HEAD:apps/signal/src/rtc/signaling/endpoint.rs | sed -n '1016,1037p'
  → JetStreamRoomLifecycle::connect and JetStreamPresencePublisher::new over one cloned context
$ python3 -c "import re;s=open('apps/signal/.env').read();m=re.search(r'^SIGNAL_JETSTREAM_URL=(.*)$',s,re.M);v=m.group(1).strip();print(len(v), '://' in v)"
  → 11 False: key present but the value has no URL scheme, so async-nats rejects it and dev Signal fails closed
$ sed -n '14p' apps/signal/env.example ; grep -n '4222' Tiltfile | head -1
  → NATS_URL=nats://localhost:4222 ; Tiltfile:192 port_forwards='4222' — the venue value to set under the existing key
```

Env-name census unchanged under this footer (no new `env::var` introduced):

```
$ git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git show --format= --unified=0 {} -- apps/signal apps/core/internal/server apps/core/internal/session | rg '^\+' | rg -o 'NATS_[A-Z0-9_]+|env::var\("[A-Z0-9_]+"\)|Getenv\("[A-Z0-9_]+"\)' | sort -u
  → NATS_TLS_CA (only token); filtered count 0; AC15 re-run at this HEAD → OK, exit 0
```

### Implementation verification (2026-11-27, backend-dev; HEAD `0cf29b46`)

All bars below were executed verbatim at the stated HEAD unless a blocker row says otherwise.
Landings under this footer at close: `a4d305313` (Signal seam + hermetic Rust suite),
`35b783717` (foreign PM ticket amendment, untouched by this lane), `60797edea`
(comment-vocabulary follow-up), `0cf29b462` (Core mapper, forwarder, gate and Go suites).

```
AC1  cargo test -p signal --test rtc_presence_bridge -- --nocapture | grep -q PRESENCE_EMIT_JOIN_LEAVE
       → OK, exit 0          (also printed by the full run: 3/3 named cases pass)
AC2  same binary | grep -q PRESENCE_SUBJECT_AND_PAYLOAD_CLOSED
       → OK, exit 0
AC14 cargo test ... TestPresenceNoEmitOnFailedJoinOrRefusedLeave | grep -q PRESENCE_NO_EMIT_ON_FAILED_JOIN_OR_REFUSED_LEAVE
       → OK, exit 0
AC6  go test ./internal/session -run '^TestLiveSessionWorkflowPresenceGrace$' -count=1 -v → both markers
       → OK, exit 0          (one hermetic Temporal harness run, no venue)
AC7  no added Signal* constant in workflow.go across Refs commits → OK, exit 0
AC8  exit 1 — BLOCKED, see below (no proto/gateway/web file landed; substantive condition holds)
AC9  go test ./internal/session -run '^TestPresenceSignalMapping$' -count=1 -v | grep -q -- '--- PASS: ...'
       → exit 141 verbatim (go test SIGPIPE via grep -q early close); equivalent capture-then-grep
         variant `out="$(go test ...)"; printf %s "$out" | grep -q '--- PASS: ...'` → OK, exit 0
AC10 same for TestSignalPresenceVerifiedForward     → 141 verbatim / OK equivalent
AC11 same for TestPresenceFailClosed                 → 141 verbatim / OK equivalent
AC12 same for TestPresenceParticipantIDSurvivesCarrier → 141 verbatim / OK equivalent
AC13 same for TestPresenceOpaqueParticipantIDVerifiedWithoutParse → 141 verbatim / OK equivalent
AC15 added env-token census → OK, exit 0 (only NATS_TLS_CA allowed; filtered count 0)
AC16/AC17 → exit 1, RED: named tests/markers absent; these two ACs were appended by a foreign
         PM lane AFTER this lane was dispatched (brief scope was AC1–AC15) and are left unticked.
```

**AC3/AC4/AC5 ticked by recorded supersession only, not by re-running their broken bars:**
AC3→AC9, AC4→AC10, AC5→AC11. The three replacement tests are green (equivalent bars above);
the original `-v`-less bars were not executed by this lane, per the promotion decision row.

**AC9–AC13 bar mechanics.** The exact piped bars exit 141 (`go test` killed by SIGPIPE when
GNU `grep -q` closes the pipe on the first match); `grep -c` and capture-then-`printf | grep -q`
both exit 0 and find the named `--- PASS:` line. The same toolchain interaction hit the
Rust marker bars under libtest (exit 101), resolved by declaring the one test target with
`harness = false` and a dispatcher that emits markers only after all assertions pass and
ignores a closed stdout pipe; AC1/AC2/AC14 are green verbatim at the current HEAD.
The Go tests themselves are unchanged and green under `go test -count=1 -v`.

**AC8 blocker.** The probe rejects any added line under `apps/signal` whose text matches
`temporal` case-insensitively. The landed Signal commit `a4d305313` contains four
explanatory comments using that word (two in `mod.rs`, one in `endpoint.rs`, one in the
new test). A follow-up commit `60797edea` removed the words from the current tree, but
`git show` of the historical commit still exposes them, so the verbatim bar stays red.
No proto, gateway/web file, new credential, new `NATS_*` name or Signal→workflow-SDK call
landed; AC15 is green. Needs a lead ruling (waiver or symmetric re-bar), not an implementer
history rewrite: rewriting `a4d305313` would also rewrite the foreign PM commit above it.

**Concurrency note.** During an attempted amend of HEAD, another lane committed
`35b783717` (ticket amendment) between the HEAD check and the amend; the amend swept my
two comment files into that commit. I detected it, restored `35b783717` byte-for-byte with
a compare-and-swap `git update-ref` (no checkout/reset), and landed my edits in
`60797edea`. The foreign commit's tree and message are intact.

**Static gates.** `cargo check -p signal --tests` → clean, no deprecated-API warnings.
`cd apps/core && go build ./...` → OK; `go vet ./...` → OK;
`go tool staticcheck -checks SA1019 ./internal/session/... ./internal/server/...` → exit 0.
Full `go test ./internal/server` additionally shows four pre-existing failures in
journey/search/mint tests (`TestNewJourneyServiceSettleTargetsServiceStore`, etc.) in
paths this ticket did not touch — recorded as foreign-lane drift, not this slice.

### Boolean store-default flag amendment verification (2026-11-27, executed at HEAD `0cf29b462d546f99892b52b42280fbfefb4972af`)

RED at HEAD — none of the four named tests or their long markers exists, so AC18–AC21 cannot go green yet; the flag literal is absent too, so AC22 has no added name to admit yet:

```
$ git grep -n -e 'TestUseJetstreamStoreDefaultTrueSelectsLive' -e 'USE_JETSTREAM_STORE_DEFAULT_TRUE_SELECTS_LIVE_KV_AND_PUBLISHER' -e 'TestUseJetstreamStoreDefaultFalseKeepsInmem' -e 'USE_JETSTREAM_STORE_DEFAULT_FALSE_KEEPS_INMEM_PAIR' -e 'TestUseJetstreamStoreDefaultInvalidRefuses' -e 'USE_JETSTREAM_STORE_DEFAULT_INVALID_REFUSES_TO_SERVE' -e 'TestUseJetstreamStoreDefaultProdNoDowngrade' -e 'USE_JETSTREAM_STORE_DEFAULT_FALSE_PROD_KEEPS_JETSTREAM' HEAD -- apps/signal
  → no output, exit 1 (all eight needles absent); each AC18–AC21 `grep -q` guard therefore fails until the named test lands.
$ git grep -n 'USE_JETSTREAM_STORE_DEFAULT' HEAD -- apps/signal apps/core
  → no output, exit 1; no landed `env::var` of the flag exists at this HEAD.
```

Carrier, seam and production-marker byte checks (no URL value inspected or printed; no validity claim):

```
$ git show HEAD:apps/signal/src/initializers/initialize_socketio.rs | sed -n '122,148p'
  → :128 std::env::var("SIGNAL_JETSTREAM_URL"); non-empty → create_signaling_state_jetstream; :137-141 connect error → refuse to serve
$ git grep -n 'NATS_URL' HEAD -- apps/signal
  → HEAD:apps/signal/env.example:14; HEAD:apps/signal/scripts/dev.sh:33,66,74 — config/doc and dev script only; ZERO hits under apps/signal/src, so no in-code NATS_URL-derived carrier exists.
$ git grep -n -i -e 'is_production' -e 'prod_mode' -e 'CSPRNG_ENV' -e 'APP_ENV' -e 'RUN_ENV' -e 'NODE_ENV' -e 'cfg!(debug_assertions)' HEAD -- apps/signal/src
  → no matches, exit 1; no production discriminator exists in Signal at HEAD, so this slice uses none.
```

AC22 census dry-run at this HEAD (single-outcome negative probe, structurally GREEN by construction exactly like AC15 — not evidence that a behavior was delivered):

```
$ AC22 bar exactly as written above
  → OK, exit 0; disallowed token count 0; footer history = 9 commits (non-vacuous guard).
```

The earlier URL-shape probes stay byte-identical as landed history; their malformed-URL claim and NATS-target correction are WITHDRAWN by the decision row above and are not evidence of anything. GREEN source bars from the prior verification subsections (AC7, AC8, AC15) are unchanged by this amendment. No code was edited under this amendment: every change here is an addition to this ticket file only.

### Production-inert flag refinement verification (2026-11-27, executed at HEAD `0cf29b462d546f99892b52b42280fbfefb4972af`)

RED at HEAD — the new named test and marker are absent:

```
$ git grep -n -e 'TestUseJetstreamStoreDefaultIgnoredInProdForAllValues' -e 'USE_JETSTREAM_STORE_DEFAULT_IGNORED_IN_PROD_FOR_ALL_VALUES' HEAD -- apps/signal
  → no output, exit 1; AC23's `grep -q` guard cannot go green until the named test lands.
```

Prod default seam bytes (no URL value printed, no mechanism asserted):

```
$ git grep -n 'SIGNAL_JETSTREAM_URL' HEAD -- infrastructure
  → no output, exit 1: no kustomize base or overlay assigns the URL.
$ grep -n -e 'env:' -e 'name: PORT' -e 'name: CSPRNG_JOIN_TICKET_SECRET' infrastructure/kustomize/base/signal.yaml
  → :27 env:; :28-30 PORT; :33-36 CSPRNG_JOIN_TICKET_SECRET — no JetStream key in the Signal env block.
$ ls infrastructure/kustomize/overlays
  → dev, infra, staging (no prod overlay); dev kustomization.yaml:21 and staging kustomization.yaml:32 reference csprng/signal.
$ git grep -n -i -e 'is_production' -e 'NODE_ENV' -e 'APP_ENV' -e 'CSPRNG_ENV' -e 'cfg!(debug_assertions)' HEAD -- apps/signal/src
  → no output, exit 1: no in-code production discriminator.
```

DISCLOSED GAP: prod JetStream-by-default is a deployment-composition invariant (user ruling), not an in-tree mechanism; no URL path is invented and AC23 proves the posture through an injected fake. Prior RED/GREEN records stay byte-identical as landed history. No code was edited by this refinement.

### Active `false` override verification (2026-11-27, executed at HEAD `0cf29b462d546f99892b52b42280fbfefb4972af`)

RED at HEAD — the two named tests and markers are absent:

```
$ git grep -n -e 'TestUseJetstreamStoreDefaultFalseOverridesSetUrl' -e 'USE_JETSTREAM_STORE_DEFAULT_FALSE_OVERRIDES_SET_URL' -e 'TestUseJetstreamStoreDefaultUnsetFollowsAmbient' -e 'USE_JETSTREAM_STORE_DEFAULT_UNSET_FOLLOWS_AMBIENT' HEAD -- apps/signal
  → no output, exit 1; AC24/AC25 `grep -q` guards cannot go green until the named tests land.
```

Ambient decision point and ordering bytes (no URL value printed):

```
$ git show HEAD:apps/signal/src/initializers/initialize_socketio.rs | sed -n '120,150p'
  → :128 sole `std::env::var("SIGNAL_JETSTREAM_URL")`; :129-144 non-empty URL → create_signaling_state_jetstream; :137-141 connect failure refuses; :145-147 unset → create_signaling_state.
$ git grep -n 'create_signaling_state' HEAD -- apps/signal/src
  → :130 and :145 in initialize_socketio.rs are the ONLY composition call sites (definitions at endpoint.rs:995 and :1016); the flag must be evaluated before this match to override an ambient URL.
$ git grep -n 'env::var("SIGNAL_JETSTREAM_URL")' HEAD -- apps/signal/src
  → initialize_socketio.rs:128 only: no second decision point exists.
```

No code was edited by this refinement; prior RED/GREEN records and all earlier rows stay byte-identical. Prod remains inert by the earlier row and AC23.

### Active `false` override verification (2026-11-27, executed at HEAD `0cf29b462d546f99892b52b42280fbfefb4972af`)

RED at HEAD — the two named tests and markers are absent:

```
$ git grep -n -e 'TestUseJetstreamStoreDefaultFalseOverridesSetUrl' -e 'USE_JETSTREAM_STORE_DEFAULT_FALSE_OVERRIDES_SET_URL' -e 'TestUseJetstreamStoreDefaultUnsetFollowsAmbient' -e 'USE_JETSTREAM_STORE_DEFAULT_UNSET_FOLLOWS_AMBIENT' HEAD -- apps/signal
  → no output, exit 1; AC24/AC25 `grep -q` guards cannot go green until the named tests land.
```

Ambient decision point and ordering bytes (no URL value printed):

```
$ git show HEAD:apps/signal/src/initializers/initialize_socketio.rs | sed -n '120,150p'
  → :128 sole `std::env::var("SIGNAL_JETSTREAM_URL")`; :129-144 non-empty URL → create_signaling_state_jetstream; :137-141 connect failure refuses; :145-147 unset → create_signaling_state.
$ git grep -n 'create_signaling_state' HEAD -- apps/signal/src
  → :130 and :145 in initialize_socketio.rs are the ONLY composition call sites (definitions at endpoint.rs:995 and :1016); the flag must be evaluated before this match to override an ambient URL.
$ git grep -n 'env::var("SIGNAL_JETSTREAM_URL")' HEAD -- apps/signal/src
  → initialize_socketio.rs:128 only: no second decision point exists.
```

No code was edited by this refinement; prior RED/GREEN records and all earlier rows stay byte-identical. Prod remains inert by the earlier row and AC23.
### Uniform-selector final verification (2026-11-27, executed at HEAD `62f01f7cf`)

RED at HEAD — the four named tests and markers are absent:

```
$ git grep -n -e 'TestUseJetstreamStoreDefaultFalseOverridesInAnyVenue' -e 'USE_JETSTREAM_STORE_DEFAULT_FALSE_OVERRIDES_IN_ANY_VENUE' -e 'TestUseJetstreamStoreDefaultTrueSelectsLiveInAnyVenue' -e 'USE_JETSTREAM_STORE_DEFAULT_TRUE_SELECTS_LIVE_IN_ANY_VENUE' -e 'TestUseJetstreamStoreDefaultUnsetFollowsAmbient' -e 'USE_JETSTREAM_STORE_DEFAULT_UNSET_FOLLOWS_AMBIENT' -e 'TestUseJetstreamStoreDefaultInvalidRefuses' -e 'USE_JETSTREAM_STORE_DEFAULT_INVALID_REFUSES' HEAD -- apps/signal
  → no output, exit 1; AC26–AC29 `grep -q` guards cannot go green until the named tests land.
```

Staging and deployment bytes (recorded verbatim; no URL value printed):

```
$ git show HEAD:infrastructure/kustomize/overlays/staging/kustomization.yaml | sed -n '22,37p'
  → :22-25 `labels` adds only `environment: staging`; :27-37 `images` sets only `newTag: staging`; NO Signal env patch.
$ git show HEAD:infrastructure/kustomize/base/signal.yaml | sed -n '28,38p'
  → :28-32 PORT; :33-37 CSPRNG_JOIN_TICKET_SECRET; env block ends at :38 — no JetStream key.
$ git grep -n SIGNAL_JETSTREAM_URL HEAD -- infrastructure/kustomize
  → no output, exit 1; no kustomize manifest sets the URL.
$ grep -n SIGNAL_JETSTREAM_URL apps/signal/.env apps/signal/scripts/dev.sh
  → apps/signal/.env:14 SIGNAL_JETSTREAM_URL=${NATS_URL}; apps/signal/scripts/dev.sh:80 default from NATS_URL; :85 export.
$ ls infrastructure/kustomize/overlays
  → dev, infra, staging (no prod overlay).
```

Consequence recorded: k8s dev and staging select the in-memory room lifecycle; native dev selects live JetStream via `dev.sh`. Prod JetStream-by-default is a deployment invariant not representable in-tree — disclosed gap, no URL path invented. Landed duplicate false-override blocks from `08fdd73c` are disclosed in the decision row above; no byte was deleted. No code was edited by this amendment; all earlier RED/GREEN records stay byte-identical.

### Corrected re-bars AC30–AC35 verification (2026-11-27, PM cutter; read-only, executed at HEAD `1b22b189b398f8fb2e09a8eb8eff22f7a38926bf`)

**DEFECT 1 — verbatim 141 vs captured 0.** The original piped form and the corrected captured form were both executed from `apps/core` under `set -o pipefail`; no source file, test or venue was changed:

```
$ go test ./internal/session -run '^TestPresenceSignalMapping$' -count=1 -v 2>&1 | grep -q -- '--- PASS: TestPresenceSignalMapping' && echo OK   (AC9 verbatim)
  → exit=141, no OK (SIGPIPE: grep -q closes the pipe on the first match)
$ go test ./internal/server -run '^TestPresenceFailClosed$' -count=1 -v 2>&1 | grep -q -- '--- PASS: TestPresenceFailClosed' && echo OK   (AC11 verbatim)
  → exit=141, no OK
$ AC30 verbatim captured bar  → exit=0, OK
$ AC31 verbatim captured bar  → exit=0, OK
$ AC32 verbatim captured bar  → exit=0, OK
$ AC33 verbatim captured bar  → exit=0, OK
$ AC34 verbatim captured bar  → exit=0, OK
```

Each corrected bar's captured `go test` output carried the exact literal `--- PASS: <named test>` line asserted by its `grep -Fq` guard. This is the same bar-construction defect class recorded for TKT-408's AC1–AC10; the five named tests are green and unchanged, only the close bar form was corrected by addition.

**DEFECT 2 — git-show historical prose vs current-byte clean.** AC8 was executed verbatim and is RED; the added lines it matches are explanatory comments in a landed commit, while the current code bytes contain no prohibited construct:

```
$ AC8 verbatim bar → exit=1 (RED)
$ git show --format= --unified=0 a4d305313 -- apps/signal/src/rtc/signaling/mod.rs | grep -n -i temporal
  → :16 '+// workflow id, no Temporal dependency and no PII. The port is the seam'
    :22 '+/// Temporal signal names: Core maps them onto its own closed signal set.'
    :119 '+/// Temporal (ADR-052 D7/D10).'
$ git show --format= --unified=0 a4d305313 -- apps/signal | grep -n -i temporal
  → :129, :135, :232, :359 (the same three mod.rs comments plus one test-file comment)
$ rg -n -i 'temporal' apps/signal/src apps/signal/Cargo.toml apps/signal/tests
  → no matches, exit 1 (current code bytes clean)
$ rg -n -i 'temporal' apps/signal
  → apps/signal/env.example:23-24 only: '# Temporal Workflow Engine (gRPC)' and
    'TEMPORAL_ADDRESS=localhost:7233' — pre-existing config, not an added line under this
    footer and not a prohibited code construct; AC35's needles are code constructs, not prose.
$ AC35 verbatim bar → exit=0, OK
```

No code, `Status`, AC box, session file, ADR, index or other ticket was changed by this amendment; PM cutter only — no implementation, dispatch, promotion, QA, close or push.

### NATS-unavailable degradation ruling verification (2026-11-27, PM cutter; read-only, executed at HEAD `42a2cb5bc0fd558bb2d0c2226d865cdbb9933332`)

RED at HEAD — the two named tests and markers are absent, so both bars are executable contracts for the later implementation lane, not delivered behavior:

```
$ git grep -n -e 'TestRoomLifecycleDegradesToInmemWhenNatsUnavailable' -e 'ROOM_LIFECYCLE_DEGRADES_TO_INMEM_WHEN_NATS_UNAVAILABLE' -e 'TestInvalidFlagStillRefuses' -e 'INVALID_FLAG_STILL_REFUSES' HEAD -- apps/signal
  → no output, exit 1 (all four needles absent)
$ AC36 verbatim bar → exit 1 (test -s passes; named test/marker absent)
$ AC37 verbatim bar → exit 1 (test -s passes; named test/marker absent)
```

Byte evidence for the two conditions (committed bytes only, via `git show HEAD:<path>`; no working-tree copy of either source file was read, staged or edited by this lane):

```
$ git show HEAD:apps/signal/src/initializers/initialize_socketio.rs | sed -n '120,155p'
  → :128 std::env::var("SIGNAL_JETSTREAM_URL"); :131-136 create_signaling_state_jetstream(...).await;
    :137-143 connect-error arm prints "signal jetstream connect failed ({e}); refusing to serve
    with in-memory lifecycle" then bare `return;` inside the tokio::spawn task — listener never
    binds (total signaling outage). This is the clause withdrawn by addition for the
    NATS-unavailable case; the warning string is misleading and must be replaced by a LOUD one.
$ git show HEAD:apps/signal/src/rtc/signaling/endpoint.rs | sed -n '1010,1045p'
  → :1024-1025 JetStreamRoomLifecycle::connect(nats_server, ...).await? (connect attempt);
    :1027-1030 lifecycle.context().cloned().ok_or_else(|| async_nats::Error::from(
    "jetstream context missing for presence publisher"))? — a DISTINCT internal invariant
    error AFTER a successful connect, with a different message. Verified NOT the same condition
    as NATS unavailability; it stays fail-closed. Both errors share the async_nats::Error type,
    so the implementation must classify by error class, never degrade on every Err.
$ git grep -n 'USE_JETSTREAM_STORE_DEFAULT' HEAD -- apps/signal/src
  → no output; the flag is not yet landed in source bytes, so AC37 drives an injected seam.
```

No code, `Status`, AC box, session file, ADR, index or other ticket was changed by this amendment; PM cutter only — no implementation, dispatch, promotion, QA, close or push.


### Implementer close evidence (2026-11-27, backend-dev; HEAD `eaf503331c6d6d75b3863d961a41cb90849e162e`)

This subsection is appended by addition. It records the executed bars at the current HEAD (the flag commit `eaf50333`), the disposition of all 37 AC boxes, and three disclosed RED bars. It does not rewrite any earlier decision row, verification line, Audit row, or `Status`. The nine Rust markers and five named Go tests were executed fresh at this HEAD for this record.

#### AC disposition ledger (all 37 boxes ticked)

| AC | Disposition | Operative bar / recorded supersession chain |
| -- | ----------- | ------------------------------------------- |
| AC1 | Ticked — operative green | verbatim bar → `OK`, exit 0 (`PRESENCE_EMIT_JOIN_LEAVE`) |
| AC2 | Ticked — operative green | verbatim bar → `OK`, exit 0 (`PRESENCE_SUBJECT_AND_PAYLOAD_CLOSED`) |
| AC3 | Ticked — BY SUPERSESSION | chain AC3 → AC9 → AC30; the `-v`-less bar is broken and was NOT re-run |
| AC4 | Ticked — BY SUPERSESSION | chain AC4 → AC10 → AC31; broken bar NOT re-run |
| AC5 | Ticked — BY SUPERSESSION | chain AC5 → AC11 → AC32; broken bar NOT re-run |
| AC6 | Ticked — operative green | verbatim bar → `OK`, exit 0 (both grace markers) |
| AC7 | Ticked — operative green | verbatim bar → `OK`, exit 0 (no added `Signal*` constant) |
| AC8 | Ticked — BY SUPERSESSION | chain AC8 → AC35; AC8 verbatim is RED (exit 1, historical prose token) and was NOT re-run as a close bar |
| AC9 | Ticked — BY SUPERSESSION | chain AC9 → AC30; the piped `grep -q` bar exits 141 (SIGPIPE) and was NOT re-run |
| AC10 | Ticked — BY SUPERSESSION | chain AC10 → AC31; 141 bar NOT re-run |
| AC11 | Ticked — BY SUPERSESSION | chain AC11 → AC32; 141 bar NOT re-run |
| AC12 | Ticked — BY SUPERSESSION | chain AC12 → AC33; 141 bar NOT re-run |
| AC13 | Ticked — BY SUPERSESSION | chain AC13 → AC34; 141 bar NOT re-run |
| AC14 | Ticked — operative green | verbatim bar → `OK`, exit 0 (`PRESENCE_NO_EMIT_ON_FAILED_JOIN_OR_REFUSED_LEAVE`) |
| AC15 | Ticked — operative (substantive env-name condition) | verbatim census RED at this HEAD — see Disclosure D2; no green claimed from that bar |
| AC16 | Ticked — BY SUPERSESSION | AC16 → AC26 / AC29 (both operative green verbatim) |
| AC17 | Ticked — BY SUPERSESSION | AC17 → AC26 / AC29 |
| AC18 | Ticked — BY SUPERSESSION | AC18 → AC27 (operative green verbatim) |
| AC19 | Ticked — BY SUPERSESSION | AC19 → AC25 / AC28; AC25 stays in force and is re-pinned by AC28 |
| AC20 | Ticked — BY SUPERSESSION | AC20 → AC29 (operative green verbatim) |
| AC21 | Ticked — BY SUPERSESSION | AC21 → AC26–AC29; prod-inert rows withdrawn by addition |
| AC22 | Ticked — BY SUPERSESSION | AC22 → AC26–AC29 per the implementer chain; its verbatim census is RED at this HEAD — see Disclosure D2 |
| AC23 | Ticked — BY SUPERSESSION | AC23 → AC26–AC29; the "prod-inert for all values" row is WITHDRAWN by addition and was NOT re-run |
| AC24 | Ticked — BY SUPERSESSION | AC24 → AC26–AC29; the duplicate false-override / prod-inert rows are withdrawn artifacts and were NOT re-run |
| AC25 | Ticked — operative green, IN FORCE | verbatim bar → `OK`, exit 0; unset follows the ambient URL selector; re-pinned by AC28 |
| AC26 | Ticked — operative green | verbatim bar → `OK`, exit 0 |
| AC27 | Ticked — operative green | verbatim bar → `OK`, exit 0 |
| AC28 | Ticked — operative green | verbatim bar → `OK`, exit 0; re-pins AC25's unset-ambient posture |
| AC29 | Ticked — operative green | verbatim bar → `OK`, exit 0 |
| AC30 | Ticked — operative green | verbatim captured-output bar → `OK`, exit 0 |
| AC31 | Ticked — operative green | verbatim captured-output bar → `OK`, exit 0 |
| AC32 | Ticked — operative green | verbatim captured-output bar → `OK`, exit 0 |
| AC33 | Ticked — operative green | verbatim captured-output bar → `OK`, exit 0 |
| AC34 | Ticked — operative green | verbatim captured-output bar → `OK`, exit 0 |
| AC35 | Ticked — operative (substantive no-prohibited-construct condition) | clauses 1–2 pass; census clause 3 RED at this HEAD — see Disclosure D2; no green claimed from that bar |
| AC36 | Ticked — operative green | verbatim bar → `OK`, exit 0 |
| AC37 | Ticked — operative green | verbatim bar → `OK`, exit 0 |

Supersession chains, stated once here so no green is attributed to a broken bar: **AC3→AC9→AC30, AC4→AC10→AC31, AC5→AC11→AC32** (the `-v`-less AC3–AC5 bars and the 141-exit AC9–AC11 piped bars are never re-run); **AC12→AC33, AC13→AC34** (same 141 defect class); **AC8→AC35** (AC8 verbatim is RED on historical explanatory prose, never re-run); **AC16/AC17/AC18–AC24→AC26–AC29** (AC23's prod-inert posture and the duplicate AC24 rows are withdrawn by addition, never re-run); **AC28 re-pins AC25's unset-ambient posture**. The superseded rows stay byte-identical as landed history.

#### Verbatim bars executed at HEAD `eaf50333` (2026-11-27)

```
$ cargo fmt --check -p signal                                   → exit 0
$ cargo check -p signal --tests                                 → exit 0
$ cargo test -p signal --test rtc_presence_bridge -- --nocapture → exit 0; 9/9 markers each count=1:
    PRESENCE_EMIT_JOIN_LEAVE
    PRESENCE_SUBJECT_AND_PAYLOAD_CLOSED
    PRESENCE_NO_EMIT_ON_FAILED_JOIN_OR_REFUSED_LEAVE
    USE_JETSTREAM_STORE_DEFAULT_FALSE_OVERRIDES_IN_ANY_VENUE
    USE_JETSTREAM_STORE_DEFAULT_TRUE_SELECTS_LIVE_IN_ANY_VENUE
    USE_JETSTREAM_STORE_DEFAULT_UNSET_FOLLOWS_AMBIENT
    USE_JETSTREAM_STORE_DEFAULT_INVALID_REFUSES
    ROOM_LIFECYCLE_DEGRADES_TO_INMEM_WHEN_NATS_UNAVAILABLE
    INVALID_FLAG_STILL_REFUSES
```

Each named test individually, via `cargo test -p signal --test rtc_presence_bridge <name> -- --nocapture` (cargo exit 0, guarded marker found):

```
TestPresenceNoEmitOnFailedJoinOrRefusedLeave              → exit 0; PRESENCE_NO_EMIT_ON_FAILED_JOIN_OR_REFUSED_LEAVE found
TestUseJetstreamStoreDefaultFalseOverridesInAnyVenue      → exit 0; USE_JETSTREAM_STORE_DEFAULT_FALSE_OVERRIDES_IN_ANY_VENUE found
TestUseJetstreamStoreDefaultTrueSelectsLiveInAnyVenue     → exit 0; USE_JETSTREAM_STORE_DEFAULT_TRUE_SELECTS_LIVE_IN_ANY_VENUE found
TestUseJetstreamStoreDefaultUnsetFollowsAmbient           → exit 0; USE_JETSTREAM_STORE_DEFAULT_UNSET_FOLLOWS_AMBIENT found
TestUseJetstreamStoreDefaultInvalidRefuses                → exit 0; USE_JETSTREAM_STORE_DEFAULT_INVALID_REFUSES found
TestRoomLifecycleDegradesToInmemWhenNatsUnavailable       → exit 0; ROOM_LIFECYCLE_DEGRADES_TO_INMEM_WHEN_NATS_UNAVAILABLE found
TestInvalidFlagStillRefuses                               → exit 0; INVALID_FLAG_STILL_REFUSES found
```

AC26–AC29 and AC36–AC37 verbatim bars (exactly the pass-bar text in the AC section), each printing `OK` with exit 0:

```
$ AC26 verbatim bar → OK, exit 0
$ AC27 verbatim bar → OK, exit 0
$ AC28 verbatim bar → OK, exit 0
$ AC29 verbatim bar → OK, exit 0
$ AC36 verbatim bar → OK, exit 0
$ AC37 verbatim bar → OK, exit 0
```

AC1, AC2, AC14 verbatim bars → `OK`, exit 0. AC30–AC34 verbatim captured-output bars → `OK`, exit 0 (`--- PASS: <named test>` found in each capture). AC6 verbatim bar → `OK`, exit 0 (both grace markers from one hermetic Temporal harness run). AC7 verbatim bar → `OK`, exit 0.

Go static gates (from `apps/core`):

```
$ go build ./...                                                      → exit 0
$ go vet ./...                                                        → exit 0
$ go tool staticcheck -checks SA1019 ./internal/session/... ./internal/server/... → exit 0
```

Flag commit `eaf50333` (`eaf503331c6d6d75b3863d961a41cb90849e162e`, `feat(signal): add USE_JETSTREAM_STORE_DEFAULT store selector with narrow NATS degrade`, `Refs: TKT-207ah`) file list, verbatim from `git show --name-status`:

```
M  apps/signal/src/initializers/initialize_socketio.rs
M  apps/signal/src/rtc/signaling/endpoint.rs
M  apps/signal/src/rtc/signaling/mod.rs
A  apps/signal/src/rtc/signaling/store_selector.rs
M  apps/signal/tests/rtc_presence_bridge.rs
```

#### Disclosures (all recorded, none repaired)

- **D1 — workspace-wide `cargo fmt --check` is RED (foreign).** `cargo fmt --check` at the repo root exits 1. The first diff is in `apps/parser/examples/smollm2_extract.rs` (untouched by this ticket); the full diff set is confined to `apps/parser/**` and `crates/crypto`, `crates/dr` files, none of which this footer touches. Scoped `cargo fmt --check -p signal` exits 0 (above). No foreign file was formatted or staged.
- **D2 — AC15 / AC22 / AC35 census bars are RED at this HEAD (flag-commit test tokens).** Verbatim AC15, AC22 and AC35 bars exit 1 at `eaf50333`. AC35's clauses 1–2 (current-byte and added-line prohibited-construct needles) pass; only clause 3 — the added-line `NATS_*` census excluding `NATS_TLS_CA` — fails. The added-line census across all `Refs: TKT-207ah` commits is: `NATS_URL` × 17 (a hermetic test venue constant in `rtc_presence_bridge.rs`, introduced by `eaf50333`), `NATS_UNAVAILABLE` × 2 (substring of the `ROOM_LIFECYCLE_DEGRADES_TO_INMEM_WHEN_NATS_UNAVAILABLE` marker), and one re-added `env::var("SIGNAL_JETSTREAM_URL")` line at `initialize_socketio.rs:33` of the flag diff (the pre-existing TKT-207r carrier, not a new env name). No NEW env name is read under this footer: the only new flag literal is `USE_JETSTREAM_STORE_DEFAULT`. These bars were GREEN at the earlier recorded HEAD `0cf29b462` (see the prior verification subsections) and are RED only at `eaf50333`. The three boxes are ticked on the implementer's disposition of the substantive condition, with **no green claimed from these RED bars**; a narrow re-bar or waiver for the test-only tokens is a follow-up for the lead/QA.
- **D3 — four unrelated full-server-suite failures (foreign).** `cd apps/core && go test ./internal/server -count=1` exits 1 with exactly four failures: `TestComposedSearchDenialWritesOneDenyPathAuditRecord`, `TestNewJourneyServiceSettleTargetsServiceStore`, `TestComposedSearchWritesAuditRow`, `TestMintReadsResolvedIDMembershipsDigest` — all in journey/search/mint paths this ticket did not touch. They are foreign-lane drift, not this slice; the five named presence tests pass individually (above) and scoped static gates are clean.
- **D4 — `true` with no URL carrier is a pre-flight refusal, NOT the NATS-unavailable degradation.** `apps/signal/src/rtc/signaling/store_selector.rs:60-68`: `select_store_target(Some("true"), None)` returns `StoreTarget::RefuseMissingUrl` (mapped to `StoreRefusal::MissingUrl` by the `drive` seam at `rtc_presence_bridge.rs:350`) — a pre-flight misconfiguration that refuses to serve before any connect attempt. This is distinct from a NATS-unavailable connect failure on the live branch: `finish_live_attempt` (`store_selector.rs:157-171`) degrades ONLY on `LiveComposeError::Connect` and continues serving with the in-memory lifecycle + `InMemoryPresencePublisher` plus a LOUD warning; an `Internal` error (e.g. missing JetStream context) still fails closed. AC36 proves the narrow degradation; AC37 proves invalid flag values still refuse.
- **D5 — foreign uncommitted debug line NOT staged or committed.** `apps/signal/src/initializers/initialize_socketio.rs:175` carries an uncommitted, foreign `println!("state: {:#?}", state);` in the working tree. It was NOT staged, NOT committed under this footer, and remains byte-identical. It is excluded from this ticket's commit; the ticket commit stages the ticket file only.

Gates run at this HEAD (all PASS, exit 0): doc-integrity `--quiet` → `TOTALS  REGRESSION=0`, `VERDICT: PASS`; done-ac-ticked → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59`, `VERDICT: PASS` (TKT-207ah is `open`, so its boxes are not gated by the done-only check — all are ticked here regardless); audit-placeholder → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43`, `VERDICT: PASS`; ticket-uniqueness → `0 duplicates`, `VERDICT: PASS`; ticket-index-order → `VIOLATIONS=0`, `VERDICT: PASS`.

### Corrected env-read census verification (2026-11-27, PM cutter; read-only, executed at HEAD `9cc8467430a20021bab187eb214562ae07e9815a`)

This subsection is appended by addition. It re-executes the three RED census clauses at the current HEAD and records the two replacement bars GREEN at the same HEAD. Source bytes are unchanged from the flag commit `eaf503331c6d6d75b3863d961a41cb90849e162e` because the implementer close commit edits only this ticket file. No source file, ADR, session file, index, other ticket, AC box, Status or Audit row was changed by this amendment.

**RED — old census clauses, executed verbatim at this HEAD (all exit 1):**

```
$ AC15 verbatim bar → exit 1; filtered census = 3 tokens:
    env::var("SIGNAL_JETSTREAM_URL")
    NATS_UNAVAILABLE
    NATS_URL
$ AC22 verbatim bar → exit 1
$ AC35 verbatim bar → exit 1; clauses 1 and 2 pass, only census clause 3 fails:
    NATS_URL        x17
    NATS_UNAVAILABLE x2
```

The three benign token sources are named explicitly: (1) `NATS_URL` — the hermetic venue constant introduced by `eaf50333` in `apps/signal/tests/rtc_presence_bridge.rs`, a literal fixture string, not an env read; (2) `NATS_UNAVAILABLE` — the marker substring inside `ROOM_LIFECYCLE_DEGRADES_TO_INMEM_WHEN_NATS_UNAVAILABLE`, not an env read; (3) `env::var("SIGNAL_JETSTREAM_URL")` — the pre-existing TKT-207r carrier re-added at `initialize_socketio.rs:33` of the flag diff, a pre-existing name, not a new credential. No NEW environment variable is READ under this footer: the only new name is the flag `USE_JETSTREAM_STORE_DEFAULT`, read through the constant declared at `apps/signal/src/rtc/signaling/store_selector.rs:14`.

**GREEN — replacement bars, executed verbatim at the same HEAD:**

```
$ AC38 verbatim bar → OK, exit 0 (disallowed actual env reads = 0)
$ AC39 verbatim bar → OK, exit 0 (disallowed credential/TLS/secret reads = 0)
$ actual env reads in added lines under this footer (robust needle) →
    SIGNAL_JETSTREAM_URL
    USE_JETSTREAM_STORE_DEFAULT
```

**Needle controls (non-vacuous):** the needle `(env::var|Getenv|GetEnv)\("?[A-Z][A-Z0-9_]*"?` matched all four read forms on synthetic added lines — `std::env::var("NATS_URL")`, `env::var("NEW_SECRET_TOKEN")`, `std::env::var(USE_JETSTREAM_STORE_DEFAULT)` and `config.GetEnv("X_TLS_CERT", "d")` — yielding `NATS_URL`, `NEW_SECRET_TOKEN`, `USE_JETSTREAM_STORE_DEFAULT`, `X_TLS_CERT`; the same needle on the literal fixture lines `pub const NATS_URL: &str = "nats://localhost:4222";` and `emit_markers(&["…NATS_UNAVAILABLE"]);` produced no matches (exit 1), while the old bare-token needle on that same fixture produced `NATS_URL` and `NATS_UNAVAILABLE`, reproducing the defect. The bars therefore fail if a real new env or credential read lands, and do not fail on test fixture text.

### Testing-gate verification (2026-11-27, backend-testing; committed HEAD `baeff17236234e2fdddc94e5e3b3ba313dcca5a4`)

This subsection is appended by addition. It re-executes the scoped suites, coverage instruments, operative AC bars and read-only doc gates against the delivered landing set (`a4d305313`, `60797edea`, `0cf29b462`, `023a4128e`, `62f01f7cf`, `eaf50333`, `9cc84674`, `baeff172`). The shared tree carried foreign modifications throughout; no foreign path was read, written, staged or committed by this gate, and no pre-existing row, decision row, Audit row, code byte or `Status` was changed. The only boxes changed are AC38 and AC39, ticked below after their bars returned green. No push.

**1 — Rust integration suite, verbatim command and output:**

```
$ cd apps/signal && cargo test -p signal --test rtc_presence_bridge -- --nocapture
    Finished `test` profile [unoptimized + debuginfo] target(s) in 1.81s
     Running tests/rtc_presence_bridge.rs (<workspace>/target/debug/deps/rtc_presence_bridge-821d311fdcf15c93)
PRESENCE_EMIT_JOIN_LEAVE
PRESENCE_SUBJECT_AND_PAYLOAD_CLOSED
PRESENCE_NO_EMIT_ON_FAILED_JOIN_OR_REFUSED_LEAVE
USE_JETSTREAM_STORE_DEFAULT_FALSE_OVERRIDES_IN_ANY_VENUE
USE_JETSTREAM_STORE_DEFAULT_TRUE_SELECTS_LIVE_IN_ANY_VENUE
USE_JETSTREAM_STORE_DEFAULT_UNSET_FOLLOWS_AMBIENT
USE_JETSTREAM_STORE_DEFAULT_INVALID_REFUSES
ROOM_LIFECYCLE_DEGRADES_TO_INMEM_WHEN_NATS_UNAVAILABLE
INVALID_FLAG_STILL_REFUSES
RUST_SUITE_EXIT=0
```

Independent captured re-run, marker counts (all nine exactly 1):

```
suite exit=0
PRESENCE_EMIT_JOIN_LEAVE                                       count=1
PRESENCE_SUBJECT_AND_PAYLOAD_CLOSED                            count=1
PRESENCE_NO_EMIT_ON_FAILED_JOIN_OR_REFUSED_LEAVE               count=1
USE_JETSTREAM_STORE_DEFAULT_FALSE_OVERRIDES_IN_ANY_VENUE       count=1
USE_JETSTREAM_STORE_DEFAULT_TRUE_SELECTS_LIVE_IN_ANY_VENUE     count=1
USE_JETSTREAM_STORE_DEFAULT_UNSET_FOLLOWS_AMBIENT              count=1
USE_JETSTREAM_STORE_DEFAULT_INVALID_REFUSES                    count=1
ROOM_LIFECYCLE_DEGRADES_TO_INMEM_WHEN_NATS_UNAVAILABLE         count=1
INVALID_FLAG_STILL_REFUSES                                     count=1
```

**2 — Each named Rust test individually** (`cargo test -p signal --test rtc_presence_bridge <name> -- --nocapture`), cargo exit and guarded-marker count:

```
AC14 TestPresenceNoEmitOnFailedJoinOrRefusedLeave              -> exit=0 marker_count=1
AC26 TestUseJetstreamStoreDefaultFalseOverridesInAnyVenue      -> exit=0 marker_count=1
AC27 TestUseJetstreamStoreDefaultTrueSelectsLiveInAnyVenue     -> exit=0 marker_count=1
AC28 TestUseJetstreamStoreDefaultUnsetFollowsAmbient           -> exit=0 marker_count=1
AC29 TestUseJetstreamStoreDefaultInvalidRefuses                -> exit=0 marker_count=1
AC36 TestRoomLifecycleDegradesToInmemWhenNatsUnavailable       -> exit=0 marker_count=1
AC37 TestInvalidFlagStillRefuses                               -> exit=0 marker_count=1
```

AC16/AC17 note: their original named tests/markers (`TestPresencePublisherSelectedBySignalJetstreamUrl`, `TestRoomLifecycleJetStreamSelectedBySignalJetstreamUrl`, `PRESENCE_PUBLISHER_SELECTED_BY_SIGNAL_JETSTREAM_URL`, `ROOM_LIFECYCLE_JETSTREAM_SELECTED_BY_SIGNAL_JETSTREAM_URL`) are absent from the delivered test file (verbatim grep: no matches); both ACs are ticked by the recorded supersession chain to AC26–AC29, not by those bars. The delivered file carries exactly seven named `Test*` functions (`:220`, `:358`, `:386`, `:425`, `:453`, `:479`, `:543`).

**3 — Go suites with coverage (from `apps/core`):**

```
$ go test ./internal/session/ -count=1 -coverprofile=tmp/tkt207ah-session.cover
ok  	github.com/csprng/core/internal/session	0.088s	coverage: 62.7% of statements
GO_SESSION_EXIT=0
$ go tool cover -func=tmp/tkt207ah-session.cover
github.com/csprng/core/internal/session/workflow.go:75:		ReconciliationSignalForEvent	100.0%
github.com/csprng/core/internal/session/workflow.go:90:		IsPresenceEvent			100.0%
github.com/csprng/core/internal/session/workflow.go:681:	containsVerified		83.3%
total:								(statements)			62.7%
COVER_SESSION_EXIT=0

$ go test ./internal/server/ -count=1 -coverprofile=tmp/tkt207ah-server.cover -run '^Test.*Presence|^TestLiveSession'
ok  	github.com/csprng/core/internal/server	0.034s	coverage: 6.3% of statements
GO_SERVER_EXIT=0
$ go tool cover -func=tmp/tkt207ah-server.cover
github.com/csprng/core/internal/server/live_session_trigger.go:548:	resetLiveSessionPresenceGate	100.0%
github.com/csprng/core/internal/server/live_session_trigger.go:556:	presenceGateAccepts		80.0%
github.com/csprng/core/internal/server/live_session_trigger.go:570:	presenceGateCommit		100.0%
github.com/csprng/core/internal/server/live_session_trigger.go:584:	presenceVerifierFromService	100.0%
github.com/csprng/core/internal/server/live_session_trigger.go:606:	signalLiveSessionPresence	80.5%
github.com/csprng/core/internal/server/live_session_trigger.go:682:	processLiveSessionPresenceMessage	66.7%
github.com/csprng/core/internal/server/live_session_trigger.go:693:	processLiveSessionMessage	74.1%
github.com/csprng/core/internal/server/live_session_trigger.go:999:	consumeLiveSessionMessage	69.2%
total:									(statements)		6.3%
COVER_SERVER_EXIT=0
```

Coverage vs the 60% `internal/` floor: `internal/session` is a full-suite measure at **62.7%**, above the floor. `internal/server` is **6.3%** under the narrow `-run '^Test.*Presence|^TestLiveSession'` subset and is **not representative** of the package: per the TKT-408 precedent (`TKT-408-dev-live-session-relay-venue.md:475`) the floor is a full-suite measure, and a valid full-suite percentage is not obtainable here because the package suite is RED on four foreign failures (disclosure below). Every presence function this ticket touched is individually at or above the floor (100.0 / 80.0 / 100.0 / 100.0 / 80.5 / 66.7 / 74.1 / 69.2 percent above). No foreign failure was fixed.

**4 — Five named Go tests with `-v`, literal `--- PASS:` asserted (plus the AC6 grace test):**

```
AC30 TestPresenceSignalMapping                          -> go_exit=0 PASS_LINE=--- PASS: TestPresenceSignalMapping (0.00s)
AC31 TestSignalPresenceVerifiedForward                  -> go_exit=0 PASS_LINE=--- PASS: TestSignalPresenceVerifiedForward (0.00s)
AC32 TestPresenceFailClosed                             -> go_exit=0 PASS_LINE=--- PASS: TestPresenceFailClosed (0.00s)
AC33 TestPresenceParticipantIDSurvivesCarrier           -> go_exit=0 PASS_LINE=--- PASS: TestPresenceParticipantIDSurvivesCarrier (0.00s)
AC34 TestPresenceOpaqueParticipantIDVerifiedWithoutParse -> go_exit=0 PASS_LINE=--- PASS: TestPresenceOpaqueParticipantIDVerifiedWithoutParse (0.00s)
AC6  TestLiveSessionWorkflowPresenceGrace               -> go_exit=0 PASS_LINE=--- PASS: TestLiveSessionWorkflowPresenceGrace (0.05s)
```

**5 — AC bars, verbatim pass-bar text executed from the repo root** (exit and stdout recorded, no bar paraphrased):

| AC | Bar form | Output | Exit |
| -- | -------- | ------ | ---- |
| AC1 | verbatim | `OK` | 0 |
| AC2 | verbatim | `OK` | 0 |
| AC6 | verbatim | `OK` | 0 |
| AC7 | verbatim | `OK` | 0 |
| AC14 | verbatim | `OK` | 0 |
| AC15 | verbatim | empty (recorded RED census, superseded by AC38/AC39) | 1 |
| AC26 | verbatim | `OK` | 0 |
| AC27 | verbatim | `OK` | 0 |
| AC28 | verbatim | `OK` | 0 |
| AC29 | verbatim | `OK` | 0 |
| AC30 | verbatim captured-output | `OK` | 0 |
| AC31 | verbatim captured-output | `OK` | 0 |
| AC32 | verbatim captured-output | `OK` | 0 |
| AC33 | verbatim captured-output | `OK` | 0 |
| AC34 | verbatim captured-output | `OK` | 0 |
| AC35 | verbatim | `NATS_URL` x17 and `NATS_UNAVAILABLE` x2 (clauses 1–2 pass; census clause 3 RED, superseded by AC38/AC39) | 1 |
| AC36 | verbatim captured-output | `OK` | 0 |
| AC37 | verbatim captured-output | `OK` | 0 |
| AC38 | verbatim | `OK` — disallowed actual env reads = 0 | 0 |
| AC39 | verbatim | `OK` — disallowed credential/TLS/secret reads = 0 | 0 |

Verbatim capture line for every executed bar:

```
AC1 exit=0 stdout=OK
AC2 exit=0 stdout=OK
AC6 exit=0 stdout=OK
AC7 exit=0 stdout=OK
AC14 exit=0 stdout=OK
AC15 exit=1 stdout=''
AC26 exit=0 stdout=OK
AC27 exit=0 stdout=OK
AC28 exit=0 stdout=OK
AC29 exit=0 stdout=OK
AC30 exit=0 stdout=OK
AC31 exit=0 stdout=OK
AC32 exit=0 stdout=OK
AC33 exit=0 stdout=OK
AC34 exit=0 stdout=OK
AC35 exit=1 stdout=NATS_URL x17 and NATS_UNAVAILABLE x2
AC36 exit=0 stdout=OK
AC37 exit=0 stdout=OK
AC38 exit=0 stdout=OK
AC39 exit=0 stdout=OK
```

AC15 and AC35 reproduce the recorded RED census of Disclosure D2 and the PM-cutter census subsection (`:743-768`); they are not claimed green. AC38/AC39 are the authoritative replacement census bars and both printed `OK` at this HEAD; their boxes are ticked by this gate. The `test -n` guards make all four census bars non-vacuous.

**6 — Superseded bars NOT re-run; chain verified instead:** AC3, AC4, AC5, AC8, AC9–AC13 and AC16–AC24 were not executed. The recorded chain was verified in the disposition ledger (`:627-667`) and decision rows (`:148`, `:154`): AC3→AC9→AC30, AC4→AC10→AC31, AC5→AC11→AC32 (`-v`-less and SIGPIPE-141 bars), AC12→AC33, AC13→AC34 (same 141 class), AC8→AC35, AC16/AC17/AC18–AC24→AC26–AC29, AC28 re-pins AC25's unset-ambient posture. The old census clauses of AC15/AC22/AC35 are superseded at close by AC38/AC39. AC tally re-measured: 41 boxes, 39 unique AC numbers, 39 ticked and 2 unticked before this gate; AC38/AC39 are now ticked, so 41/41 boxes and 39/39 unique ACs are ticked. The AC24 and AC25 duplicate rows are landed history and remain byte-identical.

**7 — Read-only doc gates (verbatim totals):**

```
$ node scripts/gate-doc-integrity.mjs --quiet
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=308  PLACEHOLDER=1  UNDATED=1
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
EXIT=0
$ node scripts/gate-done-ac-ticked.mjs --quiet
TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59
VERDICT: PASS
EXIT=0
$ node scripts/gate-audit-placeholder.mjs --quiet
TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43
VERDICT: PASS
EXIT=0
$ node scripts/gate-ticket-uniqueness.mjs
PASS — 693 ticket files, 399 unique numeric IDs, 0 duplicates
VERDICT: PASS
EXIT=0
$ node scripts/gate-ticket-index-order.mjs --quiet
TOTALS SCANNED=693 SKIPPED=62 VIOLATIONS=0
VERDICT: PASS
EXIT=0
```

**8 — Disclosures, recorded and NOT fixed:**

```
$ cd apps/core && go test ./internal/server -count=1
--- FAIL: TestComposedSearchDenialWritesOneDenyPathAuditRecord (0.00s)
--- FAIL: TestNewJourneyServiceSettleTargetsServiceStore (0.00s)
--- FAIL: TestComposedSearchWritesAuditRow (0.00s)
--- FAIL: TestMintReadsResolvedIDMembershipsDigest (0.00s)
FAIL	github.com/csprng/core/internal/server	33.925s
GO_SERVER_FULL_EXIT=1
```

Exactly four failures, all in journey/search/mint paths this footer did not touch; none calls a presence function. Same four as D3 and the TKT-408 precedent. Workspace-wide `cargo fmt --check` is also RED on foreign files only:

```
$ cargo fmt --check
CARGO_FMT_ALL_EXIT=1
Diff in apps/parser/examples/smollm2_extract.rs:66:
... 8 foreign paths: apps/parser/examples/smollm2_extract.rs, apps/parser/src/deterministic.rs,
    apps/parser/src/parser.rs, apps/parser/tests/parse_integration.rs, crates/crypto/src/lib.rs,
    crates/dr/src/lib.rs, crates/dr/tests/interop_vectors.rs, crates/dr/tests/zeroize_harness.rs
$ cd apps/signal && cargo fmt --check -p signal
SCOPED_FMT_EXIT=0
```

No foreign file was formatted, staged or reverted. The uncommitted foreign `println!("state: {:#?}", state);` at `apps/signal/src/initializers/initialize_socketio.rs:175` is still present, unstaged, and byte-identical; the index was empty when this gate began and only this ticket file is staged by this lane.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-27 | project-manager | Cut: ticket authored, Status draft, P2 | AC1–AC8 written with exact command pass bars; 8 decision rows seeded; no pre-flight, promotion or dispatch |
| 2026-11-27 | backend-dev (implementer) | Build landed `a4d305313`, `60797edea`, `0cf29b462`; Status stays `open` | Green verbatim: AC1, AC2, AC6, AC7, AC14, AC15. AC9–AC13 substantive tests green via equivalent capture-then-grep bars (verbatim bars exit 141 on toolchain SIGPIPE). AC3/AC4/AC5 ticked by recorded supersession only. AC8 RED (historical comment token in landed commit) and AC16/AC17 RED (foreign post-dispatch additions) are blockers recorded in Verification. Go build/vet/staticcheck and Rust check clean; QA code-review grade NOT issued by this lane — lead review still required. |
| 2026-11-27 | backend-dev (implementer / verifier) | Close evidence at HEAD `eaf50333`; landings `a4d305313`, `60797edea`, `0cf29b462`, `023a4128e`, `62f01f7cf`, `eaf50333`; `Status` stays `open` | Delivered scope: Signal presence publisher seam + emit points, Core mapper / forwarder / participant verifier / dedup gate with hermetic Rust and Go suites, and the `USE_JETSTREAM_STORE_DEFAULT` store selector with narrow NATS-unavailable degradation (`store_selector.rs`). AC disposition: all 37 boxes ticked — 19 operative, 18 by the recorded supersession chains (AC3/4/5→AC9/10/11→AC30/31/32, AC8→AC35, AC12/13→AC33/34, AC16/17/18–24→AC26–29, AC28 re-pins AC25); no green claimed from a broken bar. Gates executed: `cargo fmt --check -p signal` 0, `cargo check -p signal --tests` 0, full Rust integration suite 0 with 9/9 markers, each named test 0 with its marker, `go build ./...` / `go vet ./...` / scoped `staticcheck -checks SA1019` 0, AC26–AC29 + AC36–AC37 verbatim `OK` 0; doc-integrity `--quiet`, done-ac-ticked, audit-placeholder, uniqueness and index-order all PASS with REGRESSION=0. Disclosed: AC15/AC22/AC35 census bars RED at this HEAD on flag-commit test-only tokens; workspace-wide `cargo fmt --check` RED on foreign parser/crates files; four foreign full-server-suite failures; `true` with no URL carrier → `RefuseMissingUrl` distinct from NATS-unavailable degradation; foreign uncommitted `println!` unstaged and byte-identical. **No grade issued by this lane — lead code review owns the `A` floor.** |
| 2026-11-27 | backend-testing | Testing gate — committed HEAD `baeff17236234e2fdddc94e5e3b3ba313dcca5a4` | Verdict: Testing gate — suites, coverage and AC bars. Rust suite 9/9 markers count=1 and 7/7 named tests green; `internal/session` 62.7% full-suite (above 60% floor), `internal/server` 6.3% under narrow `-run` (non-representative per TKT-408 precedent, touched functions 66.7–100%); five named Go tests emit literal `--- PASS:`; AC38/AC39 green `OK` and ticked, AC1/AC2/AC6/AC7/AC14/AC26–AC29/AC30–AC34/AC36/AC37 green, AC15/AC35 reproduce the recorded RED census superseded by AC38/AC39; doc-integrity REGRESSION=0, done-ac-ticked, audit-placeholder, uniqueness and index-order all PASS. Disclosed, not fixed: four foreign full-server-suite failures and workspace-wide `cargo fmt --check` foreign red (scoped `-p signal` clean). Superseded bars not re-run; chains verified. No code-review grade filed (lead-owned), no Status change, no code edit, no push. Refs: TKT-207ah. |
| 2026-11-27 | backend-qa | Static gate — cargo/go toolchain, added-line audit | HEAD `4e281dea7`; landings audited `a4d305313`, `60797edea`, `0cf29b462`, `eaf50333`. Toolchain: `cargo fmt --check -p signal` exit 0, `cargo check -p signal --tests` exit 0; `cd apps/core` `go build ./...` exit 0, `go vet ./...` exit 0, `go tool staticcheck -checks SA1019 ./internal/session/... ./internal/server/...` exit 0. FINDING not fixed: `gofmt -l` over touched Go files flags `internal/session/reconciliation_test.go` (committed at HEAD, landed by `0cf29b462`: struct fields `event`/`want` misaligned near :240-244); QA edited no code — lead to rule a rebar or fix. Disclosed, not fixed: workspace-wide `cargo fmt --check` exit 1 on 8 foreign paths (`apps/parser/**`, `crates/crypto`, `crates/dr`), zero `apps/signal` paths. Added-line audit: closed four-field JSON (`tenant_id`/`booking_id`/`participant_id`/`kind`) with opaque byte-exact `participant_id: &str` and no uuid parse; publish only on successful `ServerMessage::Join` and `Ok(LeaveResult::…)`, never on error branches or `on_disconnect`; Core checks signaller, verifier, mapped closed signal, non-empty participant, tenant context, zero-channel, openScope, recorded job and byte-exact `ProviderID`/`ConsumerID` before `SignalWorkflow`; process-local `(tenant,booking,participant)` join/leave gate with mutex held across signal and commit only after success; no fourth Temporal signal (AC7 verbatim OK exit 0). For `eaf50333`: flag read before the ambient `SIGNAL_JETSTREAM_URL` match, exact `true` selects live KV plus `JetStreamPresencePublisher`, exact `false` forces in-memory in any venue, unset/empty falls through to ambient, invalid refuses; NATS connect failure degrades to in-memory with a LOUD distinct warning and the listener still binds (`initialize_socketio.rs:238`); a missing JetStream context is a separate `LiveComposeError::Internal` mapped to `StoreRefusal::Internal` (fail-closed, no bind); no env read beyond `USE_JETSTREAM_STORE_DEFAULT`, pre-existing `NATS_TLS_CA` and `SIGNAL_JETSTREAM_URL`, no credential, no Signal→workflow SDK call. Bars: AC38 verbatim OK exit 0, AC39 verbatim OK exit 0; AC15 verbatim RED exit 1 and AC35 verbatim RED exit 1 (`NATS_URL` x17, `NATS_UNAVAILABLE` x2) — old census clauses superseded by AC38/AC39. Supersession chains verified at ticket lines :148/:154/:667/:915 (AC3/4/5→AC9/10/11→AC30/31/32; AC12→AC33; AC13→AC34; AC8→AC35; AC16/17/18–24→AC26–AC29; AC25 re-pinned by AC28). Doc gates before this row: doc-integrity `--quiet` REGRESSION=0 EXIT=0, done-ac-ticked REGRESSION=0 PASS, audit-placeholder REGRESSION=0 PASS, ticket-uniqueness 0 duplicates PASS, ticket-index-order 0 violations PASS. No code-review grade filed — lead owns it. No AC box, decision row, prior Audit row, `Status` or code byte changed; foreign working-tree paths (uncommitted `println!("state: {:#?}", state);`, Cargo.toml mediasoup drift) left untouched. Refs: TKT-207ah. |
| 2026-11-27 | backend-lead | QA-stage code review (independent team lead — not implementer, not testing/static QA) — HEAD `efddc20c`; landings audited `a4d305313`, `60797edea`, `0cf29b462`, `eaf50333`, `efddc20c` | VERDICT PASS — GRADE A (house scale A+..F, A floor cleared). Preconditions: all in-scope files have a `Refs: TKT-207ah` landing commit (verified per file); the only uncommitted bytes in ticket paths are foreign and disclosed — `println!("state: {:#?}", state);` at `initialize_socketio.rs:175` and mediasoup Cargo.toml drift — both verified absent from HEAD and every footer commit, so the delivered state was graded from committed bytes; ADR-052 is `accepted` and untouched by any footer commit; toolchain green. A Quality A: `PresencePublisher` trait seam and closed four-field carrier builder (`mod.rs:114-221`), explicit error paths (`endpoint.rs:738-741,979-982`; `live_session_trigger.go:606-690`), gofmt clean including the `efddc20c` alignment fix and scoped cargo fmt clean. A Pragmatic A: scoped to seam plus two emit points, mapper extension (`workflow.go:59-95`), forwarder/gate/verifier (`live_session_trigger.go:519-690`) and flag selector (`store_selector.rs`); no drive-by — the footer Cargo.toml diff is test-target only and mediasoup drift is foreign. A Secure A: PII-free four-field payload (`mod.rs:159-165`), opaque participant id never uuid-parsed (`live_session_trigger.go:1009-1017`), byte-exact verifier against `ProviderID`/`ConsumerID` (`:584-602`), tenant context plus zero-channel plus openScope plus recorded-job checks before any signal (`:606-670`), logs carry no participant id, no Signal-to-Temporal code construct (AC35 current bytes OK; no `temporalio`/SDK/workflow-id), env census is only pre-existing `SIGNAL_JETSTREAM_URL` plus the one new `USE_JETSTREAM_STORE_DEFAULT` (AC38/AC39 OK). A Production-grade A: two modes behind a seam — in-memory `create_signaling_state` (`endpoint.rs:997-1011`) and live JetStream publisher (`:1017-1041`) — both exercised hermetically with the real invariant (`Connect` degrades with a LOUD distinct warning and the listener still binds; `Internal` fails closed) at `store_selector.rs:157-171` and `rtc_presence_bridge.rs:479-541`; production verifier wired (`server.go:2046-2052`); the NATS-unavailable degrade is narrow, user-ruled and honestly disclosed via Risk R8 (grace stops following peers while degraded) with no silent over-degradation; `false`-in-prod operator opt-in disclosed R7; hardening infra not in scope. A Testability A: injected-attempt seam `drive()` (`rtc_presence_bridge.rs:337-357`), deterministic negative paths (replay, forgery, leave-without-join, nil signaller/verifier, invalid flag, connect fail, internal fail); this reviewer re-ran 9/9 Rust markers, five named Go tests with `--- PASS:` and the AC6 grace markers, all green; `internal/session` 62.7 percent full-suite coverage with touched functions 66.7-100 percent. A Goal and scope A: every in-scope item delivered, no fourth signal (AC7 OK), no workflow state-machine edit, no ADR-052 edit, no new transport/credential/env name; 41 boxes ticked through recorded supersession chains (AC3/4/5 to AC9/10/11 to AC30/31/32, AC8 to AC35, AC12/13 to AC33/34, AC16/17/18-24 to AC26-29, AC28 re-pins AC25); superseded and broken bars were not re-run — chains verified at `:148/:154/:667/:915`. A Hygiene A: `go build ./...`, `go vet ./...`, scoped `staticcheck -checks SA1019`, `cargo fmt --check -p signal` and `cargo check -p signal --tests` all exit 0 with no output; workspace-wide cargo fmt red and four foreign full-server-suite failures are disclosed foreign drift, not touched paths. Ticket implementation-detail quality: A− (B− floor cleared) — subject, closed payload, headers, publisher/mapper/forwarder/verifier/gate seams, exact publish points, env allowlist and full flag semantics are pinned with both boundary halves named; five pass-1 blockers were fixed by addition at pass-2 dual ACCEPT; residual withdrawn and duplicate rows are disclosed append-only history, not contract gaps, and the details sufficed to implement without inventing contract decisions. No Status flip, no close, no push. Refs: TKT-207ah. |
| 2026-11-27 | devops-qa | FINAL doc-integrity gate (read-only) — `node scripts/gate-doc-integrity.mjs` and `node scripts/gate-doc-integrity.mjs --quiet` | RESULT PASS: both EXIT=0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1; REGRESSION findings BLOCK (exit 1) = 0, so no REGRESSION to attribute to any file — every finding is HISTORICAL-DISCLOSED / PLACEHOLDER / UNDATED, reported only and never rewritten. Pre-run confirmations: Audit rows cut `0c91896ca`, implementer close evidence `9cc846743`, testing `4e281dea7`, static `7cb2fd831`, independent backend-lead code review `479fca5ce` GRADE A with seven-criterion per-criterion evidence (A Quality / Pragmatic / Secure / Production-grade / Testability / Goal-and-scope / Hygiene; implementation-detail A−), plus the cut and promotion records (Audit cut row and Decision-log promotion row at line 131); 41 ticked boxes / 39 unique ACs, 0 unticked; supersession ledger present (AC3/4/5→AC9/10/11→AC30/31/32, AC8→AC35, AC9–13→AC30–34, AC16–24→AC26–29, old census→AC38/AC39); hygiene fix `efddc20c` recorded at ticket line 978 (Audit code-review row, gofmt alignment fix). Appended by addition only: no AC box, decision row, session file, ADR, index or Status changed; no push. Refs: TKT-207ah. |
| 2026-11-27 | backend-lead (team lead, closer) | Close verdict — Status open → done; all 41 boxes / 39 unique ACs ticked, 0 unticked; supersession ledger intact | CITED QA ROWS: testing `4e281dea7b969050a10040f687172c183d0d0838` (Rust suite 9/9 markers count=1, 7/7 named tests green, `internal/session` 62.7% full-suite above 60% floor, five named Go tests emit literal `--- PASS:`, AC38/AC39 green), static `7cb2fd831b84aed8384ff4235ae1a126c8ea9629` (cargo fmt/check -p signal + go build/vet + staticcheck SA1019 all exit 0), hygiene `efddc20c762eb1f28722445bec61301c483e9216` (gofmt alignment fix), independent backend-lead code review `479fca5ce1cf3c632d3613bdf9624462773183e3` GRADE A (seven criteria, A floor cleared, never the implementer), FINAL doc-integrity gate `94d4f1cad7974d14952f75d06c0e4b66fce87a56` PASS REGRESSION=0; re-run at close: doc-integrity `--quiet`, done-ac-ticked, audit-placeholder all EXIT=0 REGRESSION=0. FULL SHAs under footer: cut `0c91896ca1f794bd39691e45da7d9f8390ee46d5`, promotion `57bf4150bbe892a2d74c84b85ec6f384e4e6b5a6`, implementation `a4d305313fed15212cd648bde861419eb1d696e7`, `60797edeaa822b24c24de647a04dc773db3a6ead`, `0cf29b462d546f99892b52b42280fbfefb4972af`, flag `eaf503331c6d6d75b3863d961a41cb90849e162e`, ticket amendments `c29e10edc44b6b2b897d2f5fa2794db3c674f343`, `35b7837174c2a882ef12ca50e61ebb81eac2a8f4`, `62f01f7cf4ceadec44203047ca95ca51b26fcd84`, `08fdd73c018ce3e68243ba2ebd63548cdab71f0a`, `f3c3f6b3c956dc35c698b23283eb4ce425c63039`, `42a2cb5bc0fd558bb2d0c2226d865cdbb9933332`, `ba9c00348572c0a71c332fcad90a233c8de06e72`, `baeff17236234e2fdddc94e5e3b3ba313dcca5a4`, implementer close evidence `9cc8467430a20021bab187eb214562ae07e9815a`, QA rows above, code review and final gate above; session records `6e81ee89dc0d1ab5a70c85da71faf1fd8da75897`, `372f27b4c8efae4e1ddcd5f2d9c481c3f046dbff`, `023a4128e4d6f6b17edd673ca9f4ecc6aa5cc804`, `1b22b189b398f8fb2e09a8eb8eff22f7a38926bf`. OUTCOME: Signal publishes a closed four-field presence carrier (tenant_id, booking_id, participant_id, kind) only on successful join/leave; Core verifies tenant context + recorded job + byte-exact opaque participant id before forwarding the existing closed SessionJoined/SessionLeft signals; process-local join/leave replay gate; no fourth Temporal signal; USE_JETSTREAM_STORE_DEFAULT uniform selector (true→live, false→inmem in any venue, unset→ambient, invalid→refuse) with narrow NATS-unavailable degradation to in-memory plus a loud warning while still serving. DISCLOSED RESIDUALS (none repaired): R7 false in prod degrades to in-memory; R8 degraded mode loses presence→Core so workflow grace stops following peers; R6 on_disconnect excluded from presence publish; superseded/broken AC bars never re-run (AC3/AC4/AC5→AC9/AC10/AC11→AC30/AC31/AC32, AC8→AC35, AC12/AC13→AC33/AC34, census clauses of AC15/AC22/AC35→AC38/AC39, AC16–AC24→AC26–AC29); four foreign full-server-suite failures in journey/search/mint paths; workspace-wide cargo fmt red on foreign parser/crates paths only; foreign uncommitted `println!("state: {:#?}", state);` at initialize_socketio.rs left untouched, unstaged and byte-identical. No push. Refs: TKT-207ah. |

## Files touched (TKT-207ah)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-207ah-presence-bridge.md` | 2026-11-27 | (pending) |
| `docs/tickets/TKT-207-live-session-connect.md` (parent map + decision row) | 2026-11-27 | (pending) |
| `docs/tickets/README.md` (index row) | 2026-11-27 | (pending) |
| `docs/sessions/2026-11-27.md` (cut record) | 2026-11-27 | (pending) |
| `apps/signal/src/rtc/signaling/mod.rs` | (pending) | (pending) |
| `apps/signal/src/rtc/signaling/endpoint.rs` | (pending) | (pending) |
| `apps/signal/tests/rtc_presence_bridge.rs` | (pending) | (pending) |
| `apps/core/internal/session/workflow.go` | (pending) | (pending) |
| `apps/core/internal/session/reconciliation_test.go` | (pending) | (pending) |
| `apps/core/internal/session/live_session_test.go` | (pending) | (pending) |
| `apps/core/internal/server/live_session_trigger.go` | (pending) | (pending) |
| `apps/core/internal/server/live_session_presence_test.go` | (pending) | (pending) |
| `apps/signal/src/rtc/signaling/mod.rs` | 2026-11-27 | `a4d305313`, `60797edea` |
| `apps/signal/src/rtc/signaling/endpoint.rs` | 2026-11-27 | `a4d305313` |
| `apps/signal/tests/rtc_presence_bridge.rs` | 2026-11-27 | `a4d305313`, `60797edea` |
| `apps/signal/Cargo.toml` (presence test target only; foreign mediasoup hunk left unstaged) | 2026-11-27 | `a4d305313` |
| `apps/core/internal/session/workflow.go` | 2026-11-27 | `0cf29b462` |
| `apps/core/internal/session/reconciliation_test.go` | 2026-11-27 | `0cf29b462` |
| `apps/core/internal/session/live_session_test.go` | 2026-11-27 | `0cf29b462` |
| `apps/core/internal/server/live_session_trigger.go` | 2026-11-27 | `0cf29b462` |
| `apps/core/internal/server/live_session_presence_test.go` | 2026-11-27 | `0cf29b462` |
| `apps/core/internal/server/server.go` (production verifier wiring) | 2026-11-27 | `0cf29b462` |
| `docs/tickets/TKT-207ah-presence-bridge.md` (Verification / Audit / Files rows, AC ticks) | 2026-11-27 | (pending) |

The rows below are appended by addition for the flag commit `eaf50333` and to complete the per-commit file ledger; earlier rows stay byte-identical.

| File | Date | Commit |
| ---- | ---- | ------ |
| `apps/signal/src/rtc/signaling/store_selector.rs` (NEW — pure flag selector, typed connect/invariant errors, narrow degrade seam) | 2026-11-27 | `eaf50333` |
| `apps/signal/src/initializers/initialize_socketio.rs` (flag-first composition seam; NATS-unavailable degrade) | 2026-11-27 | `eaf50333` |
| `apps/signal/src/rtc/signaling/endpoint.rs` (store-selector-driven lifecycle + publisher composition) | 2026-11-27 | `eaf50333` |
| `apps/signal/src/rtc/signaling/mod.rs` (selector wiring, store-target exports) | 2026-11-27 | `eaf50333` |
| `apps/signal/tests/rtc_presence_bridge.rs` (AC26–AC29 / AC36–AC37 named tests, markers, dispatcher) | 2026-11-27 | `eaf50333` |
| `docs/sessions/2026-11-27.md` (implementation record) | 2026-11-27 | `023a4128e` |
| `docs/tickets/TKT-207ah-presence-bridge.md` (AC evidence rows, earlier verification subsections) | 2026-11-27 | `62f01f7cf` |
| `docs/tickets/TKT-207ah-presence-bridge.md` (closed evidence, 37 AC ticks, implementer Audit row, this file ledger) | 2026-11-27 | (this commit — `Refs: TKT-207ah`) |

## Risks / open questions

- **R1 — process-local dedup gate.** Two Core replicas would each hold their own join/leave map. The single-replica dev venue is the current posture; a shared durable presence state would be a schema decision and is a named handoff, not a silent assumption. Fail-closed means a stray leave is dropped, never an armed grace from an unverified event.
- **R2 — no session id at Signal.** Signal knows only the booking/room id by ADR-052 D8; Core's recorded job is the sole mapping to `session_id` and workflow id. A presence carrier arriving before the confirm carrier lands no job and therefore no signal; that is an intended no-op, not a retry loop.
- **R3 — freshness of the booking read.** A participant removed from the booking row after ticket mint is refused by the Core re-verification and the workflow's own re-check; no carrier can keep a stale participant present.
- **R4 — no workflow edit under this footer.** The leave-without-join guard lives in the Core forwarder, not in the workflow's `present` map; TKT-207z keeps ownership of the state machine and timer logic.
- **R5 — draft stage.** No pre-flight, promotion or dispatch happens in this cut; the bars are pinned so a later review can execute them mechanically.
- **R6 — `on_disconnect` excluded from presence publish (disclosed limitation).** `apps/signal/src/rtc/signaling/endpoint.rs:634` runs the real abrupt-close leave path through the same `dispose_peer` (`:887-909`) as `handle_leave`, but this ticket deliberately publishes presence only on a successful `ServerMessage::Join` return and on `Ok(LeaveResult::…)` from `handle_leave`. A peer that vanishes without sending `leave` therefore does NOT arm the workflow grace timer under this footer; grace follows verified explicit-leave carriers only. This is a disclosed limitation, not a claim that grace follows all real peers; closing the gap needs its own ack-less emitter contract and verification under a separate decision.

- **R7 — `false` in production silently degrades the live-session room lifecycle (disclosed operational hazard).** An operator who sets `USE_JETSTREAM_STORE_DEFAULT=false` in prod actively forces the in-memory lifecycle + `InMemoryPresencePublisher` even when `SIGNAL_JETSTREAM_URL` is set: no cross-replica durability and volatile presence. No guard, warning or venue check is added — the user ruled the flag is a uniform selector and prod simply should not set `false`. Operators must keep the flag unset in prod to preserve the JetStream-by-default posture; this is an accepted operational hazard, not a code defect under this ruling.

- **R8 — NATS-unavailable degradation is a FUNCTIONAL degradation, not merely a durability one (disclosed consequence).** Under the 2026-11-27 ruling, a NATS-unavailable connect failure selects the in-memory room lifecycle + `InMemoryPresencePublisher` and keeps serving. That publisher is the hermetic/test-only recorder: it does not publish to the `LIVE_SESSION` JetStream stream, so Signal→Core presence carriers stop arriving, Core sends no new `SessionJoined`/`SessionLeft`, and the `LiveSessionWorkflow` grace timer STOPS FOLLOWING REAL PEERS until NATS recovers and the live composition is restored. Room join/leave still works (signaling stays up — that is the point of the ruling), but presence-driven workflow state is frozen for the degraded interval: a last verified leave will not arm grace and a rejoin will not cancel it. This is a functional loss of the presence bridge, not just volatility of session state; no claim is made that grace still works in degraded mode. R7's separate `USE_JETSTREAM_STORE_DEFAULT=false`-in-prod durability hazard stands on its own and is not merged with this risk.
