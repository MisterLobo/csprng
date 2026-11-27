<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-410 — Live session peer discovery: make both parties exist in the same room

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend, backend, booking
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); backend-dev (implementer, pending); frontend-testing (testing, pending); backend-testing (testing, pending); frontend-lead (QA and closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Parent family:** [TKT-207](TKT-207-live-session-connect.md) (the live-session family; this is a new standalone repair, not a 207 child)
- **Depends on:** [TKT-207g](TKT-207g-integration-loop-close.md) (live e2e proof, named handoff — NOT an AC dependency); [TKT-207af](TKT-207af-signal-room-presence-event.md) (sibling display-only count contract, not consumed here); an architect-authored amendment to [ADR-022b](ADR-022b-join-ticket-mint-authority.md) N-b (hard pre-flight gate, see R5 and `## Risks`)
- **Depended on by:** named child `TKT-410a-real-media-negotiation` (cut and landed at `64dfc2d4a4`; see R7 and the Decision log)

## Goal

When Alice joins a booking as Provider and Bob joins the same booking as Consumer, each sees the other as a real remote tile in the same live session, backed by a server-authoritative room membership reached through a socket event the web actually emits. The browser emits `join` before requesting router capabilities; Signal admits the socket to a tenant-scoped room and broadcasts a display-safe peer set on join, leave, and disconnect; the web populates `remoteParticipants` from that event and renders both roles. The presence bridge is reconciled so the opaque signaling handle and the booking-authoritative participant identity are the same byte-exact value at the verifier, without changing the 401 envelope, join-ticket signing, or tenant isolation. The mediasoup `produce`/`consume`/`offer`/`answer`/`ice` negotiation and replacement of `InlineNativeTransport` are a named child handoff, not silently dropped. All acceptance bars are hermetic; no live venue is needed here — [TKT-207g](TKT-207g-integration-loop-close.md) stays the live e2e proof.

## Requirements

- **R1 — Peer visibility must be driven by a real room membership mutation reached from an event the browser emits.** No tile, headcount, or participant entry may be fabricated from local state; the web must emit `join` before `get-router-caps`, and Signal's `handle_join` must be the server-side cause of the peer set. Supersedes: none.
- **R2 — Room membership and delivery are tenant-scoped and fail closed.** The room name is derived from the verified `(tenant_id, room_id)` pair keyed at `apps/signal/src/rtc/room_map.rs:154-160`; a missing or unverifiable identity yields no join and no emit; no global broadcast, no fallback room, no room-id-only key, and no cross-tenant delivery. Supersedes: none (the [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) tenant key is consumed, not amended).
- **R3 — The peer-set event is a closed, display-safe contract distinct from the count event.** Its name is `room:peers` and its payload is exactly `{ room_id: string, peers: [{ alias: string }] }`; `alias` is an opaque per-socket UUID used only as a tile key, never a participant id, principal, role, tenant, name, or PII. It is not a `ServerMessage` variant and does not add peer ids to [TKT-207af](../tickets/TKT-207af-signal-room-presence-event.md)'s display-only `room:state`. Supersedes: none.
- **R4 — The web consumes the server fact, not a local placeholder.** `remoteParticipants` is populated only from `room:peers`, the local alias is filtered out, and the Provider and Consumer of the same booking each render the other as a tile. Supersedes: none.
- **R5 — Presence bridge contract: the join-ticket peer handle is the booking-authoritative participant id.** The web supplies the verified booking's `ProviderID` or `ConsumerID` as the mint request's `peer_id`; Signal's presence publisher forwards that peer id; Core's byte-exact verifier at `apps/core/internal/server/live_session_trigger.go:584-596` stays unchanged and still refuses any non-matching value. The opaque random UUID minted today at `apps/web/src/lib/rtc/join-ticket.ts:62-68` is no longer used as the signaling handle. **Disclosed assumption, not an enforced fact:** uniqueness of live handles rests on "at most one live socket per participant per booking", a client-side invariant the tree does NOT enforce — `apps/signal/src/rtc/signaling/room_lifecycle.rs:172-178` increments the per-`(tenant,room,peer)` count without refusing a duplicate join (ADR-022b amendment `:373`). Owner `frontend-lead`; trigger "TKT-410 implementation" (any observed duplicate socket for one participant). **Supersedes:** ADR-022b N-b peer-handle generation pin at `docs/adr/ADR-022b-join-ticket-mint-authority.md:109` and the fresh-per-mint consequence at `:111`, solely in the "fresh per mint / request-scoped" clause, via the architect-authored amendment landed at `6c1dcdfc20c`; entropy is retained because the participant id is an opaque UUID, while uniqueness is retained only subject to the disclosed assumption above — not as a claimed server-enforced guarantee. **Landed prerequisite (pinned, not re-argued):** the amendment is `reviewed` with reviewer ACCEPT from `security` and `backend-lead` (ADR `:412-413,426`); its user-only `accepted` is NOT set. This ticket is gated on that landed reviewer-ACCEPT state, not on a user acceptance no agent here may grant. Supersedes: ADR-022b N-b, via the landed architect amendment at `6c1dcdfc20c`.
- **R6 — Byte-identity of the security surface.** The browser-visible 401 envelope, join-ticket signing (algorithm, key, claim set), Core's `grpcAuthDenied`, the gateway's opaque bearer forwarding, and the `(tenant, room, peer)` ticket binding are unchanged. Supersedes: none.
- **R7 — The real media leg is a named child, not a dropped requirement.** `TKT-410a-real-media-negotiation` owns replacing `InlineNativeTransport` and driving `produce`/`consume`/`offer`/`answer`/`ice` through the existing Signal handlers; it was cut and landed at `64dfc2d4a4`. This ticket's close bar proves real membership and real tiles from server facts, never media frames. Supersedes: none.
- **R8 — Hermetic proof and clean toolchain.** Every behavior bar runs in-process with fake adapters: Rust `rtc_peer_discovery` integration target, a Jest spec under `apps/web/src/app/session/`, and a Core server unit fixture — no DB, port, credential, pod, or venue. the scoped signal clippy subset `cargo clippy -p signal --lib --test rtc_signaling_endpoint -- -D warnings -A clippy::manual_contains`, scoped web `tsc --noEmit`, and the read-only doc-integrity gate are clean; a non-author team lead grades the delivered code at `A` floor. The crate-wide `--all-targets` baseline is RED on an unowned pre-existing lint (`apps/signal/src/rtc/signaling/auth.rs:167`, `manual_contains`) and is recorded in `## Verification`, never fixed here. Supersedes: none.

## Background / context

All `file:line` pins below were read-only verified at cut HEAD `51be889c1` on 2026-11-27; the signal endpoint, both room pages, `transport.ts`, `join-ticket.ts`, `room_map.rs`, and `live_session_trigger.go` are clean at that HEAD, so the pins are not shifted by another lane's uncommitted work.

**PRIMARY EVIDENCE — the production room lifecycle is never exercised by a browser session (new evidence supplied by the user in session `ses_de350d815ffeH7ve6MwCPeqybU`, verified by byte census at cut).** The exact call-site census, verbatim commands and outputs:

1. `rg -n 'room_lifecycle\.join\(|\.join\(tenant' apps/signal/src` → exactly two lines:
   - `apps/signal/src/rtc/signaling/endpoint.rs:668` — `state.room_lifecycle.join(...)` inside `pub async fn handle_join` (`:661`).
   - `apps/signal/src/rtc/signaling/jetstream_lifecycle.rs:821` — `self.inner.join(...)` inside `async fn join` (`:815`) of `impl RoomLifecyclePort for JetStreamRoomLifecycle` (`:814`); this is the trait implementation delegating to its inner lifecycle, **not an external caller**.
2. `rg -n 'room_lifecycle\.leave\(|\.leave\(tenant' apps/signal/src` → exactly two lines:
   - `apps/signal/src/rtc/signaling/endpoint.rs:923` — `state.room_lifecycle.leave(...)` inside `pub async fn handle_leave` (`:937`).
   - `apps/signal/src/rtc/signaling/jetstream_lifecycle.rs:840` — `self.inner.leave(...)` inside `fn leave` (`:834`), again self-delegation inside the trait impl, **not an external caller**.
3. `rg -n 'room_lifecycle\.join\(|\.join\(tenant|room_lifecycle\.leave\(|\.leave\(tenant' apps/signal/tests` → **no matches**. The test suite drives the lifecycle through its port directly (`rtc_jetstream_seam.rs:23,30,36,40`, `rtc_jetstream_grace.rs:37-119`, `rtc_room_lifecycle.rs:26,46,49`, and others), never through the endpoint handlers. `handle_join` / `handle_leave` appear in tests only in `apps/signal/tests/rtc_presence_bridge.rs:114,122,145,149,161-162,235,255,278,288`.
4. **Production SOURCE call sites DO exist.** They are `apps/signal/src/rtc/signaling/endpoint.rs:668` (`state.room_lifecycle.join(...)` inside `handle_join`) and `:923` (`state.room_lifecycle.leave(...)` inside `handle_leave`). `JetStreamRoomLifecycle::join` / `::leave` (`jetstream_lifecycle.rs:815`, `:834`) are invoked through the wrapper's `self.inner.join` / `self.inner.leave` at `:821`, `:840`, so they would execute if those events fired.
5. **Those handlers ARE registered in production.** `socket.on("join", …)` is registered at `endpoint.rs:437-457` and `socket.on("leave", …)` at `:612-631`, both inside `connect_handler` (`:435`). `connect_handler` is mounted in the production namespace by `attach_signal_handlers` at `endpoint.rs:1079,1082` (`io.ns("/", connect_handler.with(connect_middleware))`), which is called from `apps/signal/src/initializers/initialize_socketio.rs:227`. `on_disconnect` disposal is registered at `endpoint.rs:643`.
6. **But the browser never fires them.** The repo-wide grep `rg -n '\.emit\(' apps/web/src --glob '*.ts' --glob '*.tsx'` returns only `get-router-caps` (`app/loop-debug/page.tsx:94`, `app/session/[roomId]/page.tsx:212`, `app/conference/[roomId]/page.tsx:216`) and `transport-connect` (`lib/rtc/transport.ts:167`). There is no `.emit(` for `join`, `leave`, `clientmessage`, `produce`, `consume`, `offer`, or `ice` anywhere in `apps/web/src`. The browser also listens for no peer event: the session page's listener set is `connect_error` / `disconnect` / `connect` / `call-ended` only (`session/[roomId]/page.tsx:658-678`), and the conference page's is `connect_error` / `disconnect` / `connect` / `call-ended` / `room-full` only (`conference/[roomId]/page.tsx:724-730`).

**Conclusion, stated precisely.** The production room-lifecycle call sites exist and are registered, but they are **UNREACHABLE FROM BROWSER SESSIONS**. No live-session room state is ever established by the actual client, so "the same session" cannot exist today. This is stronger than "no discovery event" — the room state is not merely invisible to the UI, it is never created by a real session — while stopping short of the false claim that no production call sites exist.

**Secondary evidence — the discovery plane has no peer fact to show even if the handlers were reached.**

- `apps/signal/src/rtc/signaling/endpoint.rs:294-332` — `ServerMessage` is a closed `type`-tagged ack enum (`Join`, `TransportConnected`, `Produce`, `Consume`, `Leave`, `OfferReplaced`, `Ack`, `Error`); there is no peer-list or new-peer variant.
- `apps/signal/src/rtc/signaling/endpoint.rs:437-655` — the registered events are `join`, `clientmessage`, `offer`, `answer`, `ice`, `get-router-caps` (twice, `:555` and `:585`), `transport-connect` (twice, `:578` and `:604`), and `leave` (`:612`). A census of `socket.join(`, `io.to(`, `socket.to(`, `io.emit(`, `socket.broadcast`, and `.emit(` under `apps/signal/src` returns **no matches**: Signal never joins a socket.io room and never broadcasts.
- `apps/web/src/app/session/[roomId]/page.tsx:468` declares `remoteParticipants`; the only setter call is `setRemoteParticipants([])` at `:558` (teardown). It is consumed at `:1189` (`: [localParticipant, ...remoteParticipants]`) and `:1196` (`remoteParticipants.at(0)`), so the live list is always `[localParticipant]`. `apps/web/src/app/conference/[roomId]/page.tsx:404,536,463` has the same shape.
- Both pages build `InlineNativeTransport` fakes (`:247` and `:261`); Signal's `get-router-caps` returns empty codec arrays (`endpoint.rs:555-572`) and `transport-connect` is a bare `{"ok": true}` ack (`:578-580`, `:604-609`). No mediasoup negotiation exists on the browser path.
- Room key is `(tenant_id, room_id)` (`apps/signal/src/rtc/room_map.rs:154-160`), and `room_id = claims.aud = booking id` for both roles (`apps/core/internal/server/auth_grpc_join_ticket.go:229-236`; the web booking page derives the same id at `:223`). A tenant mismatch is a secondary candidate, not the primary cause.

**Deferral history and ownership gap.** [TKT-207n](TKT-207n-live-room-real-participants.md) (`done`) records at `:654` that the real peer map is [TKT-207g](TKT-207g-integration-loop-close.md)'s wiring and the live list is exactly one entry; [TKT-207o](TKT-207o-conference-room-real-participants.md) (`done`) repeats the same disclosure. TKT-207g is `open` and is only the **live-venue e2e proof with a STOP LINE**, not the implementation. [TKT-207af](TKT-207af-signal-room-presence-event.md) (`draft`) pins a display-only `room:state` count event and explicitly forbids peer ids in that payload. Nothing owns the implementation: this ticket does.

**Presence bridge mismatch (secondary).** Signal's presence publisher forwards the socket's peer id as the participant operand (`apps/signal/src/rtc/signaling/endpoint.rs:737-738` join, `:978-979` leave), while Core's production verifier requires a byte-exact match with the booking's authoritative `ProviderID` or `ConsumerID` (`apps/core/internal/server/live_session_trigger.go:584-596`, especially `:595`). The web mints a fresh random UUID handle (`apps/web/src/lib/rtc/join-ticket.ts:62-68`), so every real presence signal is refused. R5 pins the reconciliation; ADR-022b N-b's fresh-per-mint clause is the one pin superseded, under a named architect amendment.

## Scope

- In scope:
  - Signal: a tenant-scoped socket.io room join on the verified `join` path; a `room:peers` broadcast carrying opaque aliases on join and an updated set on leave/disconnect; fail-closed handling of missing identity.
  - Web: emit `join` with a display alias before `get-router-caps`; listen for `room:peers`; populate and filter `remoteParticipants`; render Provider and Consumer tiles in a hermetic fixture; supply the booking-authoritative participant id as the mint `peer_id`.
  - Presence bridge: a hermetic Core fixture proving the byte-exact verifier accepts the authoritative id and refuses the random handle; no Core production-code change.
  - Named handoff for the real media child `TKT-410a-real-media-negotiation`; this ticket's own Decision log and index row.
- Out of scope / non-goals:
  - The 401 envelope, join-ticket signing, tenant isolation, `grpcAuthDenied`, gateway bearer forwarding, ADR-022b's tenant key, schema, migrations, proto, and service restarts — all byte-identical.
  - Live venue runs, Tilt/K8s, port-forwards, credentials, and any test requiring a running signal pod. [TKT-207g](TKT-207g-integration-loop-close.md) remains the live e2e proof with its STOP LINE.
  - `InlineNativeTransport` replacement, mediasoup transport creation, and `produce`/`consume`/`offer`/`answer`/`ice` negotiation — owned by the named child `TKT-410a`.
  - [TKT-207af](../tickets/TKT-207af-signal-room-presence-event.md)'s `room:state` contract: unchanged, unconsumed, and not modified here.
  - Mock/seed tiles, seeded chat, seeded agendas, headcount-as-participant substitution, roles or names on a broadcast event, and any Core read path into live room state.
  - ADR authoring: the N-b amendment is already landed at `6c1dcdfc20c` in `reviewed` state with dual reviewer ACCEPT; this ticket consumes that state, does not re-author the ADR, and does not set its user-only `accepted`.
- Interface boundaries (which half is whose):
  - `RoomLifecyclePort::join` / `::leave` and the `(tenant, room)` key (`apps/signal/src/rtc/signaling/mod.rs`, `apps/signal/src/rtc/room_map.rs:154-160`) — **read-only consumed**: this ticket makes `handle_join`/`handle_leave` reachable; the lifecycle implementation and key are owned by [TKT-207c](TKT-207c-signal-socketio.md) / [TKT-207r](TKT-207r-jetstream-room-lifecycle.md) and unchanged.
  - `PeerIdentity` extension installed by `connect_middleware` (`endpoint.rs:433-434`) — **read-only consumed** for tenant/room derivation; ticket verification stays as-is.
  - `ServerMessage` ack enum (`endpoint.rs:294-332`) — **byte-identical**; `room:peers` is a separate server-initiated event, owned by this ticket, and no variant is added.
  - `SignalingSocket` (`apps/web/src/lib/rtc/transport.ts`) — **this ticket's half** is emitting `join` and registering the `room:peers` listener; the class's transport lifecycle and the bare `transport-connect` ack stay as-is until `TKT-410a`.
  - Web room pages (`session/[roomId]/page.tsx`, `conference/[roomId]/page.tsx`) — **this ticket's half** is the join emit, listener, and `remoteParticipants` source; the callscreen UI chrome and seeded content stay with [TKT-207h](TKT-207h-call-screen-ui.md).
  - Core presence verifier (`live_session_trigger.go:584-596`) — **read-only consumed**: unchanged; the contract fix is on the web mint operand side.
  - ADR-022b N-b (`docs/adr/ADR-022b-join-ticket-mint-authority.md:109,111`, amendment at `:361-393`) — **landed prerequisite, read-only consumed**: the architect-authored narrow amendment is `reviewed` at `6c1dcdfc20c` with reviewer ACCEPT from `security` and `backend-lead` (`:412-413,426`); user-only `accepted` is not set. No re-authoring here; the operand source is pinned in `## Implementation details`.
  - [TKT-207g](TKT-207g-integration-loop-close.md) — **named downstream proof**: this ticket supplies the implementation it will later verify live; no AC here depends on that venue.

## Implementation details

- **Signal event contract (pinned).** Add `socket.emit("room:peers", payload)` from Signal to the tenant-scoped socket room. Payload is a Rust struct with exactly two serialized fields: `room_id: String` (the verified room id) and `peers: Vec<PeerAlias>` where `PeerAlias` has exactly one field `alias: String`. No serde `type` tag, no peer id, no principal, no role, no tenant, no timestamp, no name. The literal event name is `room:peers`; it is not a `ServerMessage` variant.
- **Display alias (pinned).** The web mints a fresh `crypto.randomUUID()` alias at join and sends it in the `join` event payload as `{ "alias": string }`; the server stores it in a `PeerAliasRegistry` keyed by `(tenant_id, room_id, peer_id)`, derived from the already-verified `PeerIdentity`, and removes it on leave/disconnect. An absent or malformed alias is replaced by a server-generated UUID; the alias is never used as an identity, a mint predicate, or a deny-list key. The client filters its own alias from the received peer set.
- **Room membership (pinned).** On a successful verified `join`, call `socket.join(tenant_scoped_room)` where the name is `format!("{tenant_id}\u{1f}{room_id}")` with U+001F as separator; pin that neither id may contain the separator, and fail closed (no join, no emit) on empty/missing identity. Emit only to that room. [TKT-207af](../tickets/TKT-207af-signal-room-presence-event.md) uses the same room-name derivation for its separate `room:state` event; this ticket neither edits nor depends on that contract.
- **Emit points (pinned).** After the lifecycle mutation completes at `handle_join` (`endpoint.rs:661-668`), after `handle_leave` (`endpoint.rs:937-923`), and after `dispose_peer` on `on_disconnect` (`endpoint.rs:643`), read the alias registry for the tenant/room and emit the full alias set. A disconnected socket is no longer a room member but the remaining members receive the update. When the set is empty, emit no event.
- **Web join order (pinned).** The socket setup in `session/[roomId]/page.tsx` and `conference/[roomId]/page.tsx` emits `join` with the alias first, then emits `get-router-caps`; the existing caps timeout/ack handling is unchanged. A `room:peers` listener updates `remoteParticipants` with one tile per remote alias; the local alias is excluded. The Provider and Consumer of one booking share the same room id, so the hermetic two-peer fixture must show one local and one remote tile on each side.
- **Authoritative operand reads (pinned; ADR-022b amendment `:389,392`).** The sole admissible `peer_id` operand is the caller's own authoritative participant id from a verified booking read: Provider role → `BookingView.provider_id`, Consumer role → `BookingView.consumer_id` (`apps/web/src/lib/booking/api.ts:164-178`, typed `string`; reached only through the same-origin booking BFF `bookingRequest` at `:202-226`, never a client invention). Provider is carried by the gateway detail projection (`apps/gateway/src/booking/booking.controller.ts:454-461`, `getBooking()` at `apps/web/src/lib/booking/api.ts:319-325`). The gateway detail projection deliberately omits `consumer_id` (`:454-461`; web note `apps/web/src/app/bookings/[bookingId]/page.tsx:46-50`), so the Consumer slice MUST source `consumer_id` from a verified read that actually carries it — the create echo `createBooking()` at `apps/web/src/lib/booking/api.ts:308-315` is the pinned carrier — and **fail closed (no operand → no join emit, no mint attempt) when that field is absent or ambiguous**. This is an OPERAND only: it never authorizes the mint, adds a claim, changes signing, or creates an admission authority; Core's standing check and the two-operand mint check stay byte-identical (ADR `:371`). Owner `frontend-lead`; trigger "TKT-410 implementation / AC5 for the Consumer role" (ADR `:392`).
- **Presence operand (pinned).** `newPeerHandle()` at `apps/web/src/lib/rtc/join-ticket.ts:62-68` becomes a supplied-value seam: the caller passes the ProviderID or ConsumerID read per the preceding bullet (the same value Core compares at `live_session_trigger.go:595`); no random UUID is minted for the signaling handle. Join-ticket signing, claim names, and the 401 envelope are byte-identical; only the `peer_id` operand's source changes. The ADR-022b N-b amendment (narrow: drop "fresh per mint" only) is landed at `6c1dcdfc20c` in `reviewed` state with dual reviewer ACCEPT, as pinned in R5.
- **Hermetic named fixtures (pinned).** Rust `apps/signal/tests/rtc_peer_discovery.rs` keeps the four compound top-level cases named exactly `peer_set_payload_is_closed_and_alias_only`, `room_membership_is_tenant_scoped_and_join_emits_to_members`, `peer_set_is_disjoint_across_tenants_for_same_room_id`, `leave_and_disconnect_emit_updated_peer_set` (read by AC6–AC9, which stay byte-identical), and ADDS four single-outcome top-level cases named exactly `verified_join_joins_tenant_scoped_room`, `join_emits_room_peers_to_members`, `leave_emits_updated_peer_set`, `disconnect_emits_updated_peer_set` (the AC18–AC21 bars; AC6/AC9 are superseded at close, the originals are not edited). Jest `apps/web/src/app/session/room-peer-discovery.spec.tsx`: six **top-level** `it(...)` calls named exactly `emits join before requesting router caps`, `populates remote participants from room peers`, `filters the local alias out of the remote list`, `renders provider and consumer tiles for one booking`, `supplies the booking participant id as the join ticket peer id`, `supplies the consumer participant id as the join ticket peer id` (AC24); each prints one distinctive marker literal with `console.log` after its assertions: `AC1_PEER_JOIN_EMIT_OK`, `AC2_PEER_SET_APPLIED_OK`, `AC3_LOCAL_ALIAS_FILTERED_OK`, `AC4_TWO_ROLE_TILES_OK`, `AC5_AUTHORITATIVE_PEER_ID_OK`, `AC24_CONSUMER_OPERAND_OK`. Core `apps/core/internal/server/presence_bridge_contract_test.go`: `TestPresenceVerifierAcceptsAuthoritativeParticipantID` and `TestPresenceVerifierRefusesRandomHandle`. No fixture uses a DB, network, pod, port-forward, or credential.
- **Shell form for every test AC (pinned).** Every bar captures its command output first and fails closed on a nonzero command exit (`|| { printf '%s\n' "$out"; exit 1; }` or captured `$?` + `test`), then `&&`-chains a single decisive positive guard. No bare `go test | grep -q` under `pipefail`; Go captures `-v` output first, then greps a `--- PASS:` line. Jest captures with `FORCE_COLOR=0`; Nx **consumes** `--verbose` (the web config has no `reporters` key), so the default reporter prints no `✓ <case>` lines — the bars therefore check the literal `Test Suites: 1 passed, 1 total`, a `Tests:.*1 passed` regex, zero uppercase `FAIL`, and exactly one four-space-indented fixture-emitted marker line (`grep -cFx -- '    <MARKER>' = 1`) selected by a whitespace-free `--testNamePattern` matching the case. A control bar against the existing passing `lib/rtc/join-ticket.spec.ts` case (`JOIN_TICKET_FETCHED`) proves this mechanism; see `## Verification`. Rust captures the harness's `test <name> ... ok` line. All fixtures are named and top-level so these guards are decisive and no skipped-only or empty-iteration run can go green.

## Prerequisites

- **No live infrastructure.** All bars run in-process: the Signal integration target uses the existing in-process `RoomLifecyclePort` seam; the Jest spec uses a fake socket and fake booking read; the Core test uses a fake `LiveSessionService`. No DSN, port 15432, pod, Tilt context, credential, or service start is authorized.
- **Landed gate, not a future STOP LINE:** the architect N-b amendment is already `reviewed` at `6c1dcdfc20c` with reviewer ACCEPT from `security` (ADR `:412`) and `backend-lead` (`:413`, overall A− at `:426`); its user-only `accepted` is NOT set and is not required by this ticket. No implementation may invent a different handle contract or set that user-only status. If the named signal/web fixture paths cannot be created because another lane owns them, record the interleave and escalate; never stage a foreign file.
- **Not a dispatch authorization.** Status stays `draft`; all ACs stay unticked at cut. Draft pre-flight and dispatch remain later decisions.

## Plan

1. The named child `TKT-410a-real-media-negotiation` was cut and landed at `64dfc2d4a4` (owner: frontend-dev + backend-dev); the architect-authored narrow ADR-022b N-b amendment landed at `6c1dcdfc20c` in `reviewed` state with dual reviewer ACCEPT (hard gate from R5, already cleared). Neither is a remaining pre-dispatch task.
2. Implementers land the Signal event/membership slice, the web join/listener/render slice, and the web mint-operand slice in separate logical commits under `Refs: TKT-410` with explicit pathspecs; the Core fixture lands with the presence-contract slice. No commit before its gates are green.
3. Implementers run AC1–AC14 locally and paste outputs into `## Verification`. Testing agents run the scoped Rust, Jest, and Go suites with coverage.
4. QA gate (owner: testing + QA agents + team lead): run the scoped suites, the scoped `cargo clippy -p signal --lib --test rtc_signaling_endpoint -- -D warnings -A clippy::manual_contains`, and scoped web `tsc --noEmit`; have `frontend-lead` (non-author) perform the QA-stage code review — seven criteria, `A` floor, grade plus per-criterion findings recorded in `## Audit`. `devops-qa` then runs `node scripts/gate-doc-integrity.mjs` as the FINAL read-only gate.
5. Lead close-out (owner: `frontend-lead`): verify 100% ACs ticked, all commits landed with `Refs: TKT-410`, QA and the `A`/`A+` review row cited from `## Audit`; record the verdict and full commit SHAs and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. Rows are append-only: new dated rows supersede, never rewrite existing rows.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut as standalone TKT-410, `draft`, feature P1, tags `frontend, backend, booking`, not a TKT-207 lettered child | The byte census proves the production room lifecycle is never reached by a browser session, so no existing ticket owns the implementation: TKT-207g is only the live proof with a STOP LINE, TKT-207n/o are done and explicitly deferred the real peer map, and TKT-207af is a draft display-only count contract. P1 matches a live-path correctness defect with no security or money consequence. | Folding into TKT-207g rejected: a live-venue proof ticket cannot own a hermetic implementation, and its STOP LINE would block the fix. Folding into TKT-207af rejected: its closed `room:state` payload forbids peer ids and its scope forbids web changes. Lettered child rejected: the family map does not own this repair and a child would inherit the proof ticket's venue gate. |
| 2026-11-27 | Primary evidence is the production call-site census, not the missing peer event | `room_lifecycle.join`/`leave` have only two production-shaped callers each; both are endpoint handlers behind `join`/`leave` events the web never emits, and JetStream's own `join`/`leave` are self-delegating trait impls. Room state is therefore inert for real sessions, which explains the observed failure more strongly than a missing broadcast alone. | Tenant mismatch as primary cause rejected: both roles use the same booking id as `aud` and the same room key; it is a secondary candidate only. Treating the registered `join` handler as "already working" rejected: registration is not reachability. |
| 2026-11-27 | New `room:peers` event with opaque aliases, distinct from `room:state` | A headcount cannot render a remote tile, and 207af deliberately forbids peer ids in its payload. A second, closed, display-safe event gives the web a tile key without leaking a principal, role, or tenant. | Adding peer ids to `room:state` rejected: breaks 207af's closed two-field pin and puts identities on a broadcast channel. Adding a `ServerMessage` variant rejected: mixes an ack enum with a server push. Reusing `LocalParticipant` or a mock list rejected: fabrication, the exact defect being repaired. |
| 2026-11-27 | Presence operand is the booking-authoritative participant id; narrow supersession of ADR-022b N-b, gated on an architect amendment | Signal already forwards its peer id as the presence participant operand, and Core byte-compares it to ProviderID/ConsumerID; a random UUID can never match. The participant id is itself an opaque UUID, so entropy and live uniqueness survive; only "fresh per mint" is dropped, and a stable handle makes Signal's deny-list strictly stronger, not weaker. Core verification and all signing stay byte-identical. | Adding a new participant-id claim to the ticket rejected: changes join-ticket signing, explicitly out of scope. Weakening Core's verifier to accept any UUID rejected: destroys the verification being relied on. Keeping the random handle and accepting broken presence rejected: leaves the user-visible defect in place. Publishing presence from a new Core surface rejected: new surface and out of scope. |
| 2026-11-27 | Real media path split into named child `TKT-410a-real-media-negotiation`; this ticket proves real membership only | mediasoup negotiation touches both runtimes and the client transport class; folding it here would make one close bar span two lanes and contradict one-ticket-one-lane. Recording it as a named handoff keeps it owned rather than dropped. | Silent deferral rejected: that is how the media plane went unbuilt under 16 green ACs (TKT-207c). Making an AC depend on the child's close rejected: recursive ticket dependency and a non-hermetic bar. |
| 2026-11-27 | All bars hermetic; no live venue | The room-state and presence properties are observable in-process; a live venue would add a flaky dependency without proving any new property. TKT-207g remains the composed live proof. | Live Playwright loop as this ticket's AC rejected: the user's evidence is a hermetic root cause, and the 207g STOP LINE would make the box uncheckable without infra. |
| 2026-11-27 | Added evidence: no production callsite on `JetStreamRoomLifecycle.join`/`leave` beyond self-delegation | Supplied verbatim by the user in session `ses_de350d815ffeH7ve6MwCPeqybU` and verified by the four-command census in `## Background`: the only production-shaped callers are the unreachable endpoint handlers, and the tests drive the port directly. This is folded in before the first commit, not appended after it, so no landed row is rewritten. | Treating the earlier "no discovery event" finding as sufficient rejected: it understated the defect — room state is not just unshown, it is never created by a real browser session. |
| 2026-11-27 | **PRECISION CORRECTION, folded in before commit:** production source call sites DO exist and the handlers ARE registered; the accurate claim is "unreachable from browser sessions", not "no production call sites exist" | Re-verified by bytes in the same session: `endpoint.rs:668` and `:923` are real production call sites; `socket.on("join", …)` at `:437-457` and `socket.on("leave", …)` at `:612-631` are registered inside `connect_handler` (`:435`), mounted by `attach_signal_handlers` at `:1079,1082` from `initialize_socketio.rs:227`; `jetstream_lifecycle.rs:821,840` would execute through the wrapper. The browser's only emits are `get-router-caps` and `transport-connect`, and it listens for no peer event. Stating "no production call sites" would be a false witness a reviewer could disprove with one grep, so the Background conclusion was tightened before the first landing commit. | Keeping the imprecise wording rejected: one grep disproves it and it would poison every downstream citation. Weakening the finding to "no discovery event" rejected: it loses the stronger reachability fact. This row is by addition: no landed byte was rewritten. |
| 2026-11-27 | **Sibling ownership note (by addition, no Status flip, no AC renumbering):** the three disclosed caveats are owned by siblings, not by this ticket — abrupt-disconnect presence by [TKT-412](TKT-412-signal-disconnect-presence.md), Signal join-ticket key hardening and `kid` refresh by [TKT-413](TKT-413-signal-join-key-hardening.md), and browser `connect_error` UX by [TKT-414](TKT-414-socket-connect-error-ux.md); each cross-references TKT-410 as the parent live-session work and remains a sibling, not a lettered child | The user ruled 2026-11-27 that the caveats are "not necessarily 410 but could be sibling ticket instead", cancelling the earlier folding instruction. No folding edit or closure commit landed in this session, so there are no folded rows to supersede and no duplicate to close. This ticket keeps its own scope: browser join and room reachability, `room:peers` discovery, and the authoritative participant operand; the named child [TKT-410a](TKT-410a-real-media-negotiation.md) keeps the media leg. The ID `TKT-411` was already occupied at HEAD `857fde6f8` by another lane's unrelated nats-nui ticket, so the siblings were cut at the next free unique IDs 412, 413 and 414. | Folding the three caveats into this ticket's Requirements and ACs rejected: the user cancelled that instruction and the caveat fixes are different lanes with different close bars. Closing any sibling as a duplicate rejected: none was ever cut under a colliding ID by this lane, and the earlier folding instruction was never committed. Editing the other lane's TKT-411 rejected: foreign scope. Reopening or flipping this ticket's `Status` rejected: the note records ownership only. |
| 2026-11-27 | **PASS-1 draft pre-flight fix set (PM cutter, append-only): greenable web/AC bars, scoped clippy, pinned operand source, disclosed one-socket assumption, landed ADR/child vocabulary, split compound bars, landed-file audit and complete Files touched.** This row supersedes by addition the earlier landed R5 uniqueness phrasing that stated the one-socket invariant as fact; that phrase is now a disclosed assumption with owner `frontend-lead` and trigger `TKT-410 implementation`. It also records the landed ADR-022b N-b handoff (`6c1dcdfc20c`, `reviewed`, dual reviewer ACCEPT, user-only `accepted` not set) and the landed child cut (`64dfc2d4a4`) instead of any future STOP LINE. | Both read-only lanes returned HOLD: technical implementation-detail C and lifecycle C+. The web bars used `✓ <case>` counts, but Nx consumes `--verbose`, `apps/web/jest.config.cts` has no `reporters` key, and a control run showed `Tests: 5 skipped, 1 passed, 6 total` with zero `✓` lines — ungreenable by construction. AC1–AC5 now require a 1-passed suite line, a 1-passed tests line, zero `FAIL`, and exactly one four-space-indented fixture-emitted marker; a passing `lib/rtc/join-ticket.spec.ts` control using `JOIN_TICKET_FETCHED` proved the same guard shape on `@csprng/web` itself (exit 0 + OK), while each changed bar was executed verbatim and stays RED only because `session/room-peer-discovery.spec.tsx` is absent. `cargo clippy -p signal --all-targets -- -D warnings` is RED on pre-existing unowned `apps/signal/src/rtc/signaling/auth.rs:167` (`manual_contains`, exit 101), so AC15 is scoped to the touched lib and endpoint test target with one narrow allow. The ADR amendment names the ConsumerID carrier gap at `booking.controller.ts:454-461` with owner `frontend-lead` and trigger `TKT-410 implementation / AC5 for the Consumer role`; the authoritative operand reads and a new AC24 fixture case now pin it as an OPERAND only, with no mint predicate or new admission authority. `room_lifecycle.rs:172-178` increments without refusal, so the one-socket claim is disclosed, not asserted. AC6/AC9/AC13 were compound; AC18–AC24 add single-outcome bars and close records the supersession with originals byte-identical. | Editing ACs in place without executing every bar rejected: an unproved guard is exactly the teardown the lanes flagged. Closing with the old ungreenable `✓`-count bars or crate-wide clippy rejected: both are permanently RED on tree facts this ticket does not own. Silently dropping the ADR amendment and child-cut handoffs rejected: they are landed evidence at `6c1dcdfc20c` and `64dfc2d4a4` and downstream lanes depend on the pointer. Rewriting any decision-log row, ticking an AC, changing `Status`, or fixing `auth.rs` here rejected: append-only, draft-stage and foreign-scope rules bind. Citing the TKT-409 gateway Jest precedent as web proof rejected: the control is a `@csprng/web` spec. |
| 2026-11-27 | project-manager | By addition — lettered sibling rename (`e6cf8c6ef`) | BY ADDITION — sibling ownership row correction: numeric TKT-412/413/414 files were renamed with `git mv` to lettered siblings TKT-410b (abrupt-disconnect presence), TKT-410c (Signal join-ticket key hardening and kid refresh), and TKT-410d (browser connect-error UX). The earlier row naming numeric IDs is landed history and remains byte-identical; those numeric IDs are deliberately released for reuse, and the lettered files are the operative owners. Reasoning: user ruling that the caveat fixes should be lettered siblings like TKT-410a, and that numeric IDs must be free for other purposes. Rejected: leaving closed numeric files that keep the IDs occupied; rewriting the earlier row; deleting landed history. |

## Acceptance criteria

- [ ] **AC1 — The web emits `join` with an alias before requesting router caps (R1).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-peer-discovery.spec.tsx' --testNamePattern='emits.*before' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC1_PEER_JOIN_EMIT_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC2 — The web populates `remoteParticipants` from the `room:peers` event (R1, R4).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-peer-discovery.spec.tsx' --testNamePattern='populates' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC2_PEER_SET_APPLIED_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC3 — The local alias is filtered out of the remote list (R4).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-peer-discovery.spec.tsx' --testNamePattern='filters' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC3_LOCAL_ALIAS_FILTERED_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC4 — Provider and Consumer of one booking each render the other as a tile (R1, R4).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-peer-discovery.spec.tsx' --testNamePattern='renders' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC4_TWO_ROLE_TILES_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC5 — The web supplies the booking participant id as the mint `peer_id` (R5).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-peer-discovery.spec.tsx' --testNamePattern='booking.*participant' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC5_AUTHORITATIVE_PEER_ID_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC6 — A verified join joins the tenant-scoped room and emits `room:peers` to its members (R2, R3).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_peer_discovery room_membership_is_tenant_scoped_and_join_emits_to_members -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'test room_membership_is_tenant_scoped_and_join_emits_to_members ... ok' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC7 — The `room:peers` payload is the closed alias-only object (R3).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_peer_discovery peer_set_payload_is_closed_and_alias_only -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'test peer_set_payload_is_closed_and_alias_only ... ok' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC8 — The same room id in two tenants produces disjoint peer sets (R2).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_peer_discovery peer_set_is_disjoint_across_tenants_for_same_room_id -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'test peer_set_is_disjoint_across_tenants_for_same_room_id ... ok' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC9 — Leave and disconnect emit an updated peer set to remaining members (R3).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_peer_discovery leave_and_disconnect_emit_updated_peer_set -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'test leave_and_disconnect_emit_updated_peer_set ... ok' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC10 — Core's presence verifier accepts the booking-authoritative participant id (R5).** Pass bar:
  ```
  out=$(cd apps/core && go test ./internal/server -run '^TestPresenceVerifierAcceptsAuthoritativeParticipantID$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestPresenceVerifierAcceptsAuthoritativeParticipantID' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC11 — Core's presence verifier refuses a random UUID handle (R5).** Pass bar:
  ```
  out=$(cd apps/core && go test ./internal/server -run '^TestPresenceVerifierRefusesRandomHandle$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestPresenceVerifierRefusesRandomHandle' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC12 — The browser-visible 401 envelope is byte-identical (R6).** Pass bar: `test -s apps/web/src/app/api/rtc/join-ticket/route.ts && rg -Fq "Session expired or invalid. Please sign in again." apps/web/src/app/api/rtc/join-ticket/route.ts && rg -Fq "invalid_or_expired" apps/gateway/src/auth/auth.service.ts && echo OK` → exit 0, output `OK`.
- [ ] **AC13 — Core's denial value and ADR-022b tenant binding are byte-identical (R6).** Pass bar: `test -s apps/core/internal/server/auth_grpc.go && rg -Fq 'status.Error(codes.Unauthenticated, "invalid or expired token")' apps/core/internal/server/auth_grpc.go && rg -Fq 'claims.TenantID' apps/core/internal/server/auth_grpc.go && rg -Fq 'tenant_id.to_string(), room_id.to_string()' apps/signal/src/rtc/room_map.rs && echo OK` → exit 0, output `OK`.
- [ ] **AC14 — The real-media child handoff is recorded in this ticket (R7).** Pass bar: `test -s docs/tickets/TKT-410-live-session-peer-discovery.md && rg -Fq 'TKT-410a-real-media-negotiation' docs/tickets/TKT-410-live-session-peer-discovery.md && echo OK` → exit 0, output `OK` (a recorded handoff, not a dependency on the child's close).
- [ ] **AC15 — The touched signal targets are clippy-clean (R8).** Pass bar: `out=$(cd apps/signal && cargo clippy -p signal --lib --test rtc_signaling_endpoint -- -D warnings -A clippy::manual_contains 2>&1); s=$?; printf '%s\n' "$out"; test "$s" = 0 && echo OK` → exit 0, output `OK`. The single `-A` is scoped to the pre-existing unowned `apps/signal/src/rtc/signaling/auth.rs:167` lint; every other warning still fails under `-D warnings`. Crate-wide `--all-targets` baseline failure is recorded in `## Verification` and is NOT fixed here.
- [ ] **AC16 — The web typecheck is clean (R8).** Pass bar: `out=$(cd apps/web && bunx tsc --noEmit -p tsconfig.json 2>&1); s=$?; printf '%s\n' "$out"; test "$s" = 0 && echo OK` → exit 0, output `OK`.
- [ ] **AC17 — The read-only doc-integrity gate reports no regression (R8).** Pass bar:
  ```
  out=$(node scripts/gate-doc-integrity.mjs --quiet 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'REGRESSION=0' && echo OK
  ```
  → exit 0, output `OK`.

- [ ] **AC18 — A verified join joins the tenant-scoped room (R2).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_peer_discovery verified_join_joins_tenant_scoped_room -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'test verified_join_joins_tenant_scoped_room ... ok' && echo OK
  ```
  → exit 0, output `OK`. Single outcome: room membership mutation. The `room:peers` emit is checked by AC19, not here.
- [ ] **AC19 — A verified join emits `room:peers` to the room members (R3).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_peer_discovery join_emits_room_peers_to_members -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'test join_emits_room_peers_to_members ... ok' && echo OK
  ```
  → exit 0, output `OK`. Single outcome: the emit on join.
- [ ] **AC20 — Leave emits an updated peer set to remaining members (R3).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_peer_discovery leave_emits_updated_peer_set -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'test leave_emits_updated_peer_set ... ok' && echo OK
  ```
  → exit 0, output `OK`. Single outcome: the leave emit; disconnect is AC21.
- [ ] **AC21 — Disconnect emits an updated peer set to remaining members (R3).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_peer_discovery disconnect_emits_updated_peer_set -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'test disconnect_emits_updated_peer_set ... ok' && echo OK
  ```
  → exit 0, output `OK`. Single outcome: the disconnect emit; leave is AC20.
- [ ] **AC22 — Core's denial value is byte-identical (R6).** Pass bar: `test -s apps/core/internal/server/auth_grpc.go && rg -Fq 'status.Error(codes.Unauthenticated, "invalid or expired token")' apps/core/internal/server/auth_grpc.go && echo OK` → exit 0, output `OK`. Single outcome: the exact denial literal.
- [ ] **AC23 — The ADR-022b tenant binding is byte-identical (R6).** Pass bar: `test -s apps/signal/src/rtc/room_map.rs && rg -Fq 'tenant_id.to_string(), room_id.to_string()' apps/signal/src/rtc/room_map.rs && echo OK` → exit 0, output `OK`. Single outcome: the exact tenant/room key literal.
- [ ] **AC24 — The Consumer role supplies the booking `ConsumerID` as the mint `peer_id` (R5).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-peer-discovery.spec.tsx' --testNamePattern='consumer.*participant' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    AC24_CONSUMER_OPERAND_OK')" = 1 && echo OK
  ```
  → exit 0, output `OK`. Single outcome: the Consumer-role operand from the authoritative read; the Provider-role operand is AC5.

## Verification

PASS-1 fix-set evidence (PM, 2026-11-27): every changed bar below was executed **verbatim** from the repo root via `bash -c`; exits are exact. Implementer pastes post-implementation outputs at close.

```
CONTROL — existing passing @csprng/web spec, mechanism proof (NOT the TKT-409 gateway precedent):
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='lib/rtc/join-ticket.spec.ts' --testNamePattern='JOIN_TICKET_FETCHED' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    JOIN_TICKET_FETCHED')" = 1 && echo OK
  → exit 0, output OK. Observed `Test Suites: 1 passed, 1 total`, `Tests:       2 skipped, 1 passed, 3 total`, `✓` count 0. Nx consumes `--verbose` and `apps/web/jest.config.cts` has no `reporters` key, so the default reporter prints no `✓ <case>` line; the distinctive fixture-emitted marker line is the decisive guard. This control is a web spec, not the gateway precedent.
AC1 (emits.*before / AC1_PEER_JOIN_EMIT_OK)      → exit 1 — `No tests found, exiting with code 1` (spec absent by design)
AC2 (populates / AC2_PEER_SET_APPLIED_OK)        → exit 1 — same absent-spec failure
AC3 (filters / AC3_LOCAL_ALIAS_FILTERED_OK)      → exit 1 — same absent-spec failure
AC4 (renders / AC4_TWO_ROLE_TILES_OK)            → exit 1 — same absent-spec failure
AC5 (booking.*participant / AC5_AUTHORITATIVE_PEER_ID_OK) → exit 1 — same absent-spec failure
AC24 (consumer.*participant / AC24_CONSUMER_OPERAND_OK)   → exit 1 — same absent-spec failure
AC18–AC21 (rtc_peer_discovery named cases)       → exit 1 each — `error: no test target named rtc_peer_discovery in signal package` (fixture absent by design)
AC22 (denial literal, auth_grpc.go)              → exit 0, output OK
AC23 (tenant/room key literal, room_map.rs)      → exit 0, output OK
AC15 (scoped clippy)                             → exit 0, output OK
```

Crate-wide clippy baseline, recorded and NOT fixed here: `cd apps/signal && cargo clippy -p signal --all-targets -- -D warnings` → exit **101**, `error: using 'contains()' instead of 'iter().any()' is more efficient` at `apps/signal/src/rtc/signaling/auth.rs:167:13` (`clippy::manual_contains`), `could not compile signal (lib)`. Pre-existing and unowned by TKT-410. AC15 therefore lints the touched lib and endpoint test target with a single narrow `-A clippy::manual_contains`; `-D warnings` still fails every other warning, and the allow is removed when the owning lane fixes `auth.rs:167` (removal trigger). With the allow, bare `--all-targets` still fails on pre-existing doc-lint findings in the `rtc_presence_bridge` test, which is why AC15 names its two targets explicitly.

Three named fixture files (`apps/signal/tests/rtc_peer_discovery.rs`, `apps/web/src/app/session/room-peer-discovery.spec.tsx`, `apps/core/internal/server/presence_bridge_contract_test.go`) are **absent at cut by design**, so AC1–AC5, AC18–AC21 and AC24 are necessarily RED on missing paths until the implementer creates them; that is the fail-closed anchor, not a vacuous green. Go bars keep the capture-then-grep `--- PASS:` form. No skipped-only, empty-iteration or missing-marker run can go green: each Jest bar requires a 1-passed suite line, a 1-passed tests line, zero `FAIL`, and exactly one printed marker.

Close-out note (owner `frontend-lead`, file in `## Audit` at close): AC6, AC9 and AC13 are **superseded as pass bars** by AC18–AC19, AC20–AC21 and AC22–AC23 respectively; the original boxes are byte-identical and are recorded as superseded, never deleted or rewritten.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: scoped Rust, Jest and Go suites with coverage | <exit 0 + summary> |
| <YYYY-MM-DD> | <QA agent> | Static gate: `cargo clippy` / `tsc --noEmit` | <exit 0, no findings> |
| <YYYY-MM-DD> | <frontend-lead> | **Code review (QA stage) — grade A or A+** | <per-criterion findings with evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <frontend-lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, Status → done> |
| 2026-11-27 | project-manager | Landed commit `174a53d86` — `docs(tickets): cut TKT-410 live session peer discovery` | `Refs: TKT-410`; ticket and index row landed as `draft`, no AC ticked |
| 2026-11-27 | project-manager | Landed commit `3f7796c7a` — `docs(sessions): record TKT-410 cut and peer-discovery root cause` | `Refs: TKT-410`; `docs/sessions/2026-11-27.md` section recorded |
| 2026-11-27 | project-manager | Landed commit `64dfc2d4a4` — `docs(tickets): cut TKT-410a real media negotiation` | `Refs: TKT-410a`; named child and index row landed; parent's R7 handoff now points at a real ticket |
| 2026-11-27 | project-manager | Landed commit `6c1dcdfc20c` — `docs(adr): narrow ADR-022b N-b peer handle to booking authority` | `Refs: TKT-410`; amendment `reviewed` with reviewer ACCEPT from `security` and `backend-lead`; user-only `accepted` not set |
| 2026-11-27 | project-manager | Landed commit `857fde6f8` — `docs(sessions): record ADR-022b N-b amendment review loop` | `Refs: TKT-410`; dual-ACCEPT review record and overall A− recorded in the session |
| 2026-11-27 | project-manager | Landed commit `96e5eb393` — `docs(tickets): record sibling ownership of live-session caveats` | `Refs: TKT-410`; append-only sibling cross-reference row, no Status flip or AC renumbering |
| 2026-11-27 | project-manager | Landed commit `7db007e9b` — `docs(sessions): record sibling caveat cuts and ownership ruling` | `Refs: TKT-410`; session record of the sibling ownership ruling |

## Files touched (TKT-410)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-410-live-session-peer-discovery.md | 2026-11-27 | 174a53d86 |
| docs/tickets/README.md | 2026-11-27 | 174a53d86 |
| docs/tickets/TKT-410a-real-media-negotiation.md | 2026-11-27 | 64dfc2d4a4 |
| docs/adr/ADR-022b-join-ticket-mint-authority.md | 2026-11-27 | 6c1dcdfc20c |
| docs/sessions/2026-11-27.md | 2026-11-27 | 3f7796c7a |
| docs/sessions/2026-11-27.md | 2026-11-27 | 857fde6f8 |
| docs/sessions/2026-11-27.md | 2026-11-27 | 7db007e9b |
| apps/signal/src/rtc/signaling/endpoint.rs | pending | pending — TKT-410 join/leave reachability and `room:peers` emit points |
| apps/signal/src/rtc/signaling/auth.rs | pending | pending — alias registry keyed from the verified `PeerIdentity` |
| apps/signal/src/rtc/signaling/mod.rs | pending | pending — room-scoped state plumbing if the emit seam requires it |
| apps/signal/tests/rtc_peer_discovery.rs | pending | pending — hermetic Rust fixture (new target) |
| apps/web/src/app/session/[roomId]/page.tsx | pending | pending — `join` emit, `room:peers` listener, `remoteParticipants` source |
| apps/web/src/app/conference/[roomId]/page.tsx | pending | pending — same join/listener/source slice on the conference page |
| apps/web/src/lib/rtc/transport.ts | pending | pending — `SignalingSocket` emit/listener seam only |
| apps/web/src/lib/rtc/join-ticket.ts | pending | pending — supplied authoritative-operand seam, no random handle |
| apps/web/src/app/session/room-peer-discovery.spec.tsx | pending | pending — six-case Jest fixture with the distinct printed markers |
| apps/core/internal/server/presence_bridge_contract_test.go | pending | pending — hermetic Core fixture, no production change |
| apps/core/internal/server/live_session_trigger.go | pending | pending — read-only consumed and byte-identical; a row here only if an unavoidable edit is escalated and ruled |

## Risks / open questions

- **Landed prerequisite, not a future STOP LINE:** the architect-authored ADR-022b N-b amendment landed at `6c1dcdfc20c` in `reviewed` state with reviewer ACCEPT from `security` (ADR `:412`) and `backend-lead` (`:413`, overall A− `:426`); the amendment's user-only `accepted` is NOT set and is not this ticket's gate. No implementer may invent a different handle contract or set that user-only status.
- **Named child:** `TKT-410a-real-media-negotiation` was cut and landed at `64dfc2d4a4`. Its media leg is still outstanding, so peer tiles will show real members without media until that child lands; the residual is disclosed, not silently accepted as complete media behavior.
- **Consumer operand carrier gap (ADR-022b amendment `:392`):** the gateway read projection omits `consumer_id` (`apps/gateway/src/booking/booking.controller.ts:454-461`; web note `apps/web/src/app/bookings/[bookingId]/page.tsx:46-50`). Owner `frontend-lead` (TKT-410 web mint slice); trigger "TKT-410 implementation / AC5 for the Consumer role". Until a verified read carrying `consumer_id` is used, the Consumer role fails closed (no operand → no join); this is an operand source only, never a mint predicate or new admission authority.
- **Disclosed one-socket assumption (R5):** "at most one live socket per participant per booking" is a client-side assumption, not an enforced fact — `apps/signal/src/rtc/signaling/room_lifecycle.rs:172-178` increments the per-`(tenant,room,peer)` count without refusing a duplicate join (ADR `:373`). Owner `frontend-lead`; trigger "TKT-410 implementation" (any observed duplicate socket for one participant). Uniqueness bars must not be cited as a server-enforced guarantee.
- **Toolchain baseline owned elsewhere:** `cargo clippy -p signal --all-targets -- -D warnings` exits 101 on pre-existing `apps/signal/src/rtc/signaling/auth.rs:167` (`manual_contains`), unrelated to this ticket. AC15 uses the scoped touched-target command with one narrow allow; the owning lane fixes `auth.rs:167` and the allow is then removed.
- **Sibling contract:** [TKT-207af](../tickets/TKT-207af-signal-room-presence-event.md) is a draft that pins a display-only count event. This ticket deliberately does not consume it; if it later lands with a conflicting room-name derivation, the two must be reconciled in a dated decision row by the owning lanes.
- **Reachability residual:** the dev-only `get-router-caps` / `transport-connect` stubs stay until `TKT-410a`; this ticket's green bars prove membership and tiles, not media frames or E2EE.
- **Foreign worktree:** many unrelated paths are dirty at cut and other lanes have staged their own sibling tickets. This pass stages only `docs/tickets/TKT-410-live-session-peer-discovery.md` by explicit pathspec; any interleave is escalated, never resolved by reverting another lane's bytes.
