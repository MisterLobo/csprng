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
- **Depended on by:** named child `TKT-410a-real-media-negotiation` (to be cut by the PM before dispatch; see R7 and the Decision log)

## Goal

When Alice joins a booking as Provider and Bob joins the same booking as Consumer, each sees the other as a real remote tile in the same live session, backed by a server-authoritative room membership reached through a socket event the web actually emits. The browser emits `join` before requesting router capabilities; Signal admits the socket to a tenant-scoped room and broadcasts a display-safe peer set on join, leave, and disconnect; the web populates `remoteParticipants` from that event and renders both roles. The presence bridge is reconciled so the opaque signaling handle and the booking-authoritative participant identity are the same byte-exact value at the verifier, without changing the 401 envelope, join-ticket signing, or tenant isolation. The mediasoup `produce`/`consume`/`offer`/`answer`/`ice` negotiation and replacement of `InlineNativeTransport` are a named child handoff, not silently dropped. All acceptance bars are hermetic; no live venue is needed here — [TKT-207g](TKT-207g-integration-loop-close.md) stays the live e2e proof.

## Requirements

- **R1 — Peer visibility must be driven by a real room membership mutation reached from an event the browser emits.** No tile, headcount, or participant entry may be fabricated from local state; the web must emit `join` before `get-router-caps`, and Signal's `handle_join` must be the server-side cause of the peer set. Supersedes: none.
- **R2 — Room membership and delivery are tenant-scoped and fail closed.** The room name is derived from the verified `(tenant_id, room_id)` pair keyed at `apps/signal/src/rtc/room_map.rs:154-160`; a missing or unverifiable identity yields no join and no emit; no global broadcast, no fallback room, no room-id-only key, and no cross-tenant delivery. Supersedes: none (the [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) tenant key is consumed, not amended).
- **R3 — The peer-set event is a closed, display-safe contract distinct from the count event.** Its name is `room:peers` and its payload is exactly `{ room_id: string, peers: [{ alias: string }] }`; `alias` is an opaque per-socket UUID used only as a tile key, never a participant id, principal, role, tenant, name, or PII. It is not a `ServerMessage` variant and does not add peer ids to [TKT-207af](../tickets/TKT-207af-signal-room-presence-event.md)'s display-only `room:state`. Supersedes: none.
- **R4 — The web consumes the server fact, not a local placeholder.** `remoteParticipants` is populated only from `room:peers`, the local alias is filtered out, and the Provider and Consumer of the same booking each render the other as a tile. Supersedes: none.
- **R5 — Presence bridge contract: the join-ticket peer handle is the booking-authoritative participant id.** The web supplies the verified booking's `ProviderID` or `ConsumerID` as the mint request's `peer_id`; Signal's presence publisher forwards that peer id; Core's byte-exact verifier at `apps/core/internal/server/live_session_trigger.go:584-596` stays unchanged and still refuses any non-matching value. The opaque random UUID minted today at `apps/web/src/lib/rtc/join-ticket.ts:62-68` is no longer used as the signaling handle. **Supersedes: [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) N-b peer-handle generation pin at `docs/adr/ADR-022b-join-ticket-mint-authority.md:109` and the fresh-per-mint consequence at `:111`, solely in the "fresh per mint / request-scoped" clause, via a named architect-authored ADR amendment that must reach ACCEPT before implementation; uniqueness and entropy are retained because the participant id is an opaque UUID and there is at most one live socket per participant per booking. No implementation may land before that amendment.** Supersedes: ADR-022b N-b, via named architect amendment (hard pre-flight gate).
- **R6 — Byte-identity of the security surface.** The browser-visible 401 envelope, join-ticket signing (algorithm, key, claim set), Core's `grpcAuthDenied`, the gateway's opaque bearer forwarding, and the `(tenant, room, peer)` ticket binding are unchanged. Supersedes: none.
- **R7 — The real media leg is a named child, not a dropped requirement.** `TKT-410a-real-media-negotiation` owns replacing `InlineNativeTransport` and driving `produce`/`consume`/`offer`/`answer`/`ice` through the existing Signal handlers; the PM cuts it before dispatch. This ticket's close bar proves real membership and real tiles from server facts, never media frames. Supersedes: none.
- **R8 — Hermetic proof and clean toolchain.** Every behavior bar runs in-process with fake adapters: Rust `rtc_peer_discovery` integration target, a Jest spec under `apps/web/src/app/session/`, and a Core server unit fixture — no DB, port, credential, pod, or venue. `cargo clippy -p signal --all-targets -- -D warnings`, scoped web `tsc --noEmit`, and the read-only doc-integrity gate are clean; a non-author team lead grades the delivered code at `A` floor. Supersedes: none.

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
  - ADR authoring: the N-b amendment is delegated to `architect`; this ticket records the dependency and stops if it is not accepted.
- Interface boundaries (which half is whose):
  - `RoomLifecyclePort::join` / `::leave` and the `(tenant, room)` key (`apps/signal/src/rtc/signaling/mod.rs`, `apps/signal/src/rtc/room_map.rs:154-160`) — **read-only consumed**: this ticket makes `handle_join`/`handle_leave` reachable; the lifecycle implementation and key are owned by [TKT-207c](TKT-207c-signal-socketio.md) / [TKT-207r](TKT-207r-jetstream-room-lifecycle.md) and unchanged.
  - `PeerIdentity` extension installed by `connect_middleware` (`endpoint.rs:433-434`) — **read-only consumed** for tenant/room derivation; ticket verification stays as-is.
  - `ServerMessage` ack enum (`endpoint.rs:294-332`) — **byte-identical**; `room:peers` is a separate server-initiated event, owned by this ticket, and no variant is added.
  - `SignalingSocket` (`apps/web/src/lib/rtc/transport.ts`) — **this ticket's half** is emitting `join` and registering the `room:peers` listener; the class's transport lifecycle and the bare `transport-connect` ack stay as-is until `TKT-410a`.
  - Web room pages (`session/[roomId]/page.tsx`, `conference/[roomId]/page.tsx`) — **this ticket's half** is the join emit, listener, and `remoteParticipants` source; the callscreen UI chrome and seeded content stay with [TKT-207h](TKT-207h-call-screen-ui.md).
  - Core presence verifier (`live_session_trigger.go:584-596`) — **read-only consumed**: unchanged; the contract fix is on the web mint operand side.
  - ADR-022b N-b (`docs/adr/ADR-022b-join-ticket-mint-authority.md:109,111`) — **named dependency and handoff**: `architect` authors the narrow amendment; no implementation before ACCEPT.
  - [TKT-207g](TKT-207g-integration-loop-close.md) — **named downstream proof**: this ticket supplies the implementation it will later verify live; no AC here depends on that venue.

## Implementation details

- **Signal event contract (pinned).** Add `socket.emit("room:peers", payload)` from Signal to the tenant-scoped socket room. Payload is a Rust struct with exactly two serialized fields: `room_id: String` (the verified room id) and `peers: Vec<PeerAlias>` where `PeerAlias` has exactly one field `alias: String`. No serde `type` tag, no peer id, no principal, no role, no tenant, no timestamp, no name. The literal event name is `room:peers`; it is not a `ServerMessage` variant.
- **Display alias (pinned).** The web mints a fresh `crypto.randomUUID()` alias at join and sends it in the `join` event payload as `{ "alias": string }`; the server stores it in a `PeerAliasRegistry` keyed by `(tenant_id, room_id, peer_id)`, derived from the already-verified `PeerIdentity`, and removes it on leave/disconnect. An absent or malformed alias is replaced by a server-generated UUID; the alias is never used as an identity, a mint predicate, or a deny-list key. The client filters its own alias from the received peer set.
- **Room membership (pinned).** On a successful verified `join`, call `socket.join(tenant_scoped_room)` where the name is `format!("{tenant_id}\u{1f}{room_id}")` with U+001F as separator; pin that neither id may contain the separator, and fail closed (no join, no emit) on empty/missing identity. Emit only to that room. [TKT-207af](../tickets/TKT-207af-signal-room-presence-event.md) uses the same room-name derivation for its separate `room:state` event; this ticket neither edits nor depends on that contract.
- **Emit points (pinned).** After the lifecycle mutation completes at `handle_join` (`endpoint.rs:661-668`), after `handle_leave` (`endpoint.rs:937-923`), and after `dispose_peer` on `on_disconnect` (`endpoint.rs:643`), read the alias registry for the tenant/room and emit the full alias set. A disconnected socket is no longer a room member but the remaining members receive the update. When the set is empty, emit no event.
- **Web join order (pinned).** The socket setup in `session/[roomId]/page.tsx` and `conference/[roomId]/page.tsx` emits `join` with the alias first, then emits `get-router-caps`; the existing caps timeout/ack handling is unchanged. A `room:peers` listener updates `remoteParticipants` with one tile per remote alias; the local alias is excluded. The Provider and Consumer of one booking share the same room id, so the hermetic two-peer fixture must show one local and one remote tile on each side.
- **Presence operand (pinned).** `newPeerHandle()` at `apps/web/src/lib/rtc/join-ticket.ts:62-68` becomes a supplied-value seam: the caller passes the booking-authoritative participant id from the verified booking read (the same value Core compares at `live_session_trigger.go:595`); no random UUID is minted for the signaling handle. Join-ticket signing, claim names, and the 401 envelope are byte-identical; only the `peer_id` operand's source changes. The ADR-022b N-b amendment (narrow: drop "fresh per mint" only) is a hard pre-flight gate recorded in R5.
- **Hermetic named fixtures (pinned).** Rust `apps/signal/tests/rtc_peer_discovery.rs`: `peer_set_payload_is_closed_and_alias_only`, `room_membership_is_tenant_scoped_and_join_emits_to_members`, `peer_set_is_disjoint_across_tenants_for_same_room_id`, `leave_and_disconnect_emit_updated_peer_set`. Jest `apps/web/src/app/session/room-peer-discovery.spec.tsx`: five **top-level** `it(...)` calls named exactly `emits join before requesting router caps`, `populates remote participants from room peers`, `filters the local alias out of the remote list`, `renders provider and consumer tiles for one booking`, `supplies the booking participant id as the join ticket peer id`. Core `apps/core/internal/server/presence_bridge_contract_test.go`: `TestPresenceVerifierAcceptsAuthoritativeParticipantID` and `TestPresenceVerifierRefusesRandomHandle`. No fixture uses a DB, network, pod, port-forward, or credential.
- **Shell form for every test AC (pinned).** No bare `go test | grep -q` under `pipefail`; Go captures `-v` output first, then greps a `--- PASS:` line. Jest captures with `FORCE_COLOR=0` and checks the literal `Test Suites: 1 passed, 1 total`, a `Tests:.*1 passed` regex, a `✓ <case>` count of exactly 1, and zero uppercase `FAIL` lines. Rust captures the harness's `test <name> ... ok` line. All fixtures are named and top-level so these guards are decisive.

## Prerequisites

- **No live infrastructure.** All bars run in-process: the Signal integration target uses the existing in-process `RoomLifecyclePort` seam; the Jest spec uses a fake socket and fake booking read; the Core test uses a fake `LiveSessionService`. No DSN, port 15432, pod, Tilt context, credential, or service start is authorized.
- **STOP LINE:** if the architect N-b amendment has not reached ACCEPT, record that exact blocker and stop before any implementation commit — no peer-handle value change, no silent ADR supersession. If the named signal/web fixture paths cannot be created because another lane owns them, record the interleave and escalate; never stage a foreign file.
- **Not a dispatch authorization.** Status stays `draft`; all ACs stay unticked at cut. Draft pre-flight and dispatch remain later decisions.

## Plan

1. PM cuts the named child `TKT-410a-real-media-negotiation` before dispatch (owner: frontend-dev + backend-dev) and records its ID in the Decision log and index; the architect authors and obtains ACCEPT for the narrow ADR-022b N-b amendment (hard gate from R5).
2. Implementers land the Signal event/membership slice, the web join/listener/render slice, and the web mint-operand slice in separate logical commits under `Refs: TKT-410` with explicit pathspecs; the Core fixture lands with the presence-contract slice. No commit before its gates are green.
3. Implementers run AC1–AC14 locally and paste outputs into `## Verification`. Testing agents run the scoped Rust, Jest, and Go suites with coverage.
4. QA gate (owner: testing + QA agents + team lead): run the scoped suites, `cargo clippy -p signal --all-targets -- -D warnings`, and scoped web `tsc --noEmit`; have `frontend-lead` (non-author) perform the QA-stage code review — seven criteria, `A` floor, grade plus per-criterion findings recorded in `## Audit`. `devops-qa` then runs `node scripts/gate-doc-integrity.mjs` as the FINAL read-only gate.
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

## Acceptance criteria

- [ ] **AC1 — The web emits `join` with an alias before requesting router caps (R1).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-peer-discovery.spec.tsx' --testNamePattern='^emits join before requesting router caps$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ emits join before requesting router caps')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC2 — The web populates `remoteParticipants` from the `room:peers` event (R1, R4).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-peer-discovery.spec.tsx' --testNamePattern='^populates remote participants from room peers$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ populates remote participants from room peers')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC3 — The local alias is filtered out of the remote list (R4).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-peer-discovery.spec.tsx' --testNamePattern='^filters the local alias out of the remote list$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ filters the local alias out of the remote list')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC4 — Provider and Consumer of one booking each render the other as a tile (R1, R4).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-peer-discovery.spec.tsx' --testNamePattern='^renders provider and consumer tiles for one booking$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ renders provider and consumer tiles for one booking')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC5 — The web supplies the booking participant id as the mint `peer_id` (R5).** Pass bar:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-peer-discovery.spec.tsx' --testNamePattern='^supplies the booking participant id as the join ticket peer id$' --verbose --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- '✓ supplies the booking participant id as the join ticket peer id')" = 1 && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && echo OK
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
- [ ] **AC15 — The signal crate is clippy-clean for the touched targets (R8).** Pass bar: `out=$(cd apps/signal && cargo clippy -p signal --all-targets -- -D warnings 2>&1); s=$?; printf '%s\n' "$out"; test "$s" = 0 && echo OK` → exit 0, output `OK`.
- [ ] **AC16 — The web typecheck is clean (R8).** Pass bar: `out=$(cd apps/web && bunx tsc --noEmit -p tsconfig.json 2>&1); s=$?; printf '%s\n' "$out"; test "$s" = 0 && echo OK` → exit 0, output `OK`.
- [ ] **AC17 — The read-only doc-integrity gate reports no regression (R8).** Pass bar:
  ```
  out=$(node scripts/gate-doc-integrity.mjs --quiet 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'REGRESSION=0' && echo OK
  ```
  → exit 0, output `OK`.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1–AC5  → FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/room-peer-discovery.spec.tsx' --testNamePattern=<case> --verbose --runInBand --skip-nx-cache → exit 0 + OK
AC6–AC9  → cd apps/signal && cargo test -p signal --test rtc_peer_discovery <case> -- --nocapture → exit 0 + OK
AC10–AC11 → cd apps/core && go test ./internal/server -run <case> -count=1 -v → exit 0 + OK
AC12–AC14 → literal source pins → exit 0 + OK
AC15–AC17 → clippy, tsc, doc-integrity → exit 0 + OK
```

Cut-time baseline (PM, read-only): `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with `REGRESSION=0`; `node scripts/gate-ticket-uniqueness.mjs` reports 0 duplicates; `node scripts/gate-ticket-index-order.mjs --quiet` reports `VIOLATIONS=0`; scoped `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` reports `REGRESSION=0`. The five literal source needles in AC12/AC13 were executed at cut and all matched. The three named fixture files (`apps/signal/tests/rtc_peer_discovery.rs`, `apps/web/src/app/session/room-peer-discovery.spec.tsx`, `apps/core/internal/server/presence_bridge_contract_test.go`) are **absent at cut by design**, so AC1–AC11 are necessarily RED on a missing path until the implementer creates them; that is the fail-closed anchor, not a vacuous green. The Jest needle form follows the verified TKT-409 PASS-2 precedent (`FORCE_COLOR=0`, literal suite line, `Tests:.*1 passed`, `✓ <case>` count, zero `FAIL`), and the Go form follows its capture-then-grep `--- PASS:` precedent. No AC has been ticked at cut.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: scoped Rust, Jest and Go suites with coverage | <exit 0 + summary> |
| <YYYY-MM-DD> | <QA agent> | Static gate: `cargo clippy` / `tsc --noEmit` | <exit 0, no findings> |
| <YYYY-MM-DD> | <frontend-lead> | **Code review (QA stage) — grade A or A+** | <per-criterion findings with evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <frontend-lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, Status → done> |

## Files touched (TKT-410)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-410-live-session-peer-discovery.md | 2026-11-27 | <short SHA at landing> |
| docs/tickets/README.md | 2026-11-27 | <short SHA at landing> |

## Risks / open questions

- **Hard gate:** the ADR-022b N-b amendment must be authored by `architect` and reach ACCEPT before any implementation commit. If it is rejected, this ticket records the verdict, stays `draft`, and the presence half is re-cut; no implementer may invent a different handle contract.
- **Named child:** `TKT-410a-real-media-negotiation` must be cut by the PM before dispatch. If it is not, the peer tiles will show real members without media; that residual is disclosed, not silently accepted as complete media behavior.
- **Sibling contract:** [TKT-207af](../tickets/TKT-207af-signal-room-presence-event.md) is a draft that pins a display-only count event. This ticket deliberately does not consume it; if it later lands with a conflicting room-name derivation, the two must be reconciled in a dated decision row by the owning lanes.
- **Reachability residual:** the dev-only `get-router-caps` / `transport-connect` stubs stay until `TKT-410a`; this ticket's green bars prove membership and tiles, not media frames or E2EE.
- **Foreign worktree:** many unrelated paths are dirty at cut. Only the two paths named in `## Files touched` are staged; any interleave is escalated, never resolved by reverting another lane's bytes.
