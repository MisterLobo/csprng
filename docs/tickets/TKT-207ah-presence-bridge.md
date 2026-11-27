<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Presence bridge — Signal room join/leave → Core → `SessionJoined`/`SessionLeft` on the running `LiveSessionWorkflow`

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, security, booking
- **Status:** draft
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

## Acceptance criteria

- [ ] **AC1 — Signal emits the presence carrier from the successful join and leave paths (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge -- --nocapture 2>&1 | grep -q 'PRESENCE_EMIT_JOIN_LEAVE' && echo OK; }` → exit 0, output `OK` (marker is printed only by the assertions that both hooks publish once and a failed join or a failed leave publishes nothing).
- [ ] **AC2 — The published carrier has the pinned subject, closed payload and headers (R1).** Pass bar: `test -s apps/signal/tests/rtc_presence_bridge.rs && { set -o pipefail; cargo test -p signal --test rtc_presence_bridge -- --nocapture 2>&1 | grep -q 'PRESENCE_SUBJECT_AND_PAYLOAD_CLOSED' && echo OK; }` → exit 0, output `OK` (asserts literal `live.session.presence.<tenant>.<booking>`, exactly the four JSON keys `tenant_id`/`booking_id`/`participant_id`/`kind`, `event_type` and `Nats-Msg-Id` headers, and no PII key).
- [ ] **AC3 — Presence carrier kinds map only to the existing closed signals (R3).** Pass bar: `{ set -o pipefail; cd apps/core && go test ./internal/session -run '^TestPresenceSignalMapping$' -count=1 2>&1 | grep -q -- '--- PASS: TestPresenceSignalMapping' && echo OK; }` → exit 0, output `OK` (the named test asserts both presence kinds map to `SessionJoined`/`SessionLeft`, confirm maps to none, cancel still maps to `SessionEnded`, and `IsPresenceEvent` is true only for the two new kinds).
- [ ] **AC4 — Core forwards only after tenant, job and participant verification (R2).** Pass bar: `{ set -o pipefail; cd apps/core && go test ./internal/server -run '^TestSignalPresenceVerifiedForward$' -count=1 2>&1 | grep -q -- '--- PASS: TestSignalPresenceVerifiedForward' && echo OK; }` → exit 0, output `OK` (the named test drives the fake tenant context, the recorded job and the authoritative booking-row verifier and asserts one `SignalWorkflow` call carrying `session.LiveSessionSignal` with a verified participant id and the recorded workflow id).
- [ ] **AC5 — Duplicate, replayed, forged and leave-without-join carriers change nothing (R4).** Pass bar: `{ set -o pipefail; cd apps/core && go test ./internal/server -run '^TestPresenceFailClosed$' -count=1 2>&1 | grep -q -- '--- PASS: TestPresenceFailClosed' && echo OK; }` → exit 0, output `OK` (the named test asserts zero signals for a repeated join, a replayed leave, a leave without a recorded join, a non-party participant id, a missing tenant context, a missing job, a nil signaller and a nil verifier).
- [ ] **AC6 — A verified leave arms the workflow grace timer and a rejoin cancels it (R5).** Pass bar: `{ set -o pipefail; cd apps/core && out="$(go test ./internal/session -run '^TestLiveSessionWorkflowPresenceGrace$' -count=1 -v 2>&1)" && printf '%s\n' "$out" | grep -q 'GRACE_ARMED_ON_LAST_LEAVE' && printf '%s\n' "$out" | grep -q 'GRACE_CANCELLED_ON_REJOIN' && echo OK; }` → exit 0, output `OK` (both markers come from one hermetic Temporal test run with no live venue).
- [ ] **AC7 — No fourth Temporal signal is introduced (R3).** Pass bar: `set -o pipefail; test -n "$(git log --format='%H' --grep='Refs: TKT-207ah')" && ! { git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git show --format= --unified=0 {} -- apps/core/internal/session/workflow.go | rg -q '^\+\s*Signal[A-Z][A-Za-z]+\s*='; } && echo OK` → exit 0, output `OK` (the `test -n` guard prevents an empty-history vacuous green).
- [ ] **AC8 — No new proto, transport, credential or Signal→Temporal call lands under this footer (R1).** Pass bar: `set -o pipefail; test -n "$(git log --format='%H' --grep='Refs: TKT-207ah')" && git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git diff --name-only {}^! -- proto apps/gateway apps/web | wc -l | grep -qx '0' && ! { git log --format='%H' --grep='Refs: TKT-207ah' | xargs -I{} git show --format= --unified=0 {} -- apps/signal | rg -i '^\+.*(temporal|nats_[a-z_]+|rtc\.proto)' | rg -v 'NATS_TLS_CA' | grep -q .; } && echo OK` → exit 0, output `OK` (reuse of the existing `NATS_TLS_CA` line is allowed; any new env name, proto field or Temporal reference is rejected).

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

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-27 | project-manager | Cut: ticket authored, Status draft, P2 | AC1–AC8 written with exact command pass bars; 8 decision rows seeded; no pre-flight, promotion or dispatch |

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

## Risks / open questions

- **R1 — process-local dedup gate.** Two Core replicas would each hold their own join/leave map. The single-replica dev venue is the current posture; a shared durable presence state would be a schema decision and is a named handoff, not a silent assumption. Fail-closed means a stray leave is dropped, never an armed grace from an unverified event.
- **R2 — no session id at Signal.** Signal knows only the booking/room id by ADR-052 D8; Core's recorded job is the sole mapping to `session_id` and workflow id. A presence carrier arriving before the confirm carrier lands no job and therefore no signal; that is an intended no-op, not a retry loop.
- **R3 — freshness of the booking read.** A participant removed from the booking row after ticket mint is refused by the Core re-verification and the workflow's own re-check; no carrier can keep a stale participant present.
- **R4 — no workflow edit under this footer.** The leave-without-join guard lives in the Core forwarder, not in the workflow's `present` map; TKT-207z keeps ownership of the state machine and timer logic.
- **R5 — draft stage.** No pre-flight, promotion or dispatch happens in this cut; the bars are pinned so a later review can execute them mechanically.
