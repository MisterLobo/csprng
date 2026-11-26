<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Signal room presence event — display-only `room:state` from the real peer count

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, security, booking
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Depends on:** TKT-207 (parent family that owns the signaling plane), TKT-207c (room lifecycle and the join/leave/disconnect hooks this event observes), TKT-207r (JetStream implementation of `RoomLifecyclePort`), TKT-207q (grace/teardown path the disconnect emit follows). No dependency on ADR-052 or TKT-207aa–207ae — ADR-052 D5 is cited only as a constraint this display-only event must not cross, not as a gate.
- **Depended on by:** TKT-207ag (consumes the pinned event name and closed payload).
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Carries for:** [TKT-207ag](TKT-207ag-session-card-presence-indicator.md) (the web consumer; this ticket pins the event contract that ticket renders)
- **Governing ADR:** [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D1 (room lifecycle is Signal's). ADR-052 D5 and ADR-051 D1 are observed as constraints in Background, not dependencies.

## Goal

Every member of a live room receives a server-initiated, display-only socket event carrying the **real** peer count from Signal's existing room lifecycle, so the in-call card can show "N participants in room" without any fabricated peer, role claim, or read-path into Core. The event is a UI fact only: it never becomes a mint predicate, a no-show input, a roster, or a new service surface.

## Requirements

- **R1 — Display-only wire contract.** The event name is the literal `room:state`; its payload is the closed two-field object `{ room_id: string, peer_count: number }` with no peer ids, no roles, no tenant id, no timestamps, no PII, and no additional fields. It is a new server-initiated socket event and **not** a `ServerMessage` ack variant. No new Core / Gateway / HTTP / proto surface, and no change to mint authority or no-show attribution. Supersedes: none.
- **R2 — Real count at all three emit points.** The `peer_count` value is read from `RoomLifecyclePort::peer_count(tenant_id, room_id)` after the lifecycle mutation completes, and the event is emitted from the existing `join`, `leave`, and `on_disconnect` paths — never guessed, cached, or derived from a client-supplied number. Supersedes: none.
- **R3 — Tenant-scoped delivery, fail closed.** Membership and emission use one tenant-scoped room name derived from the verified `(tenant_id, room_id)` identity; a missing identity, an empty id, or an unverifiable room yields **no** join and **no** emit — never a global broadcast, never a fallback room name, never a cross-tenant delivery. Supersedes: none.
- **R4 — Hermetic proof with the existing seam.** All tests run in-process against the existing `RoomLifecyclePort` seam with no live signal process, port, DSN, or venue. Supersedes: none.

## Background / context

Signal already owns the count and already owns the lifecycle; it simply never broadcasts either.

Measured at cut (file:symbol pins, not line pins):

- `apps/signal/src/rtc/signaling/mod.rs` → `RoomLifecyclePort::peer_count(&self, tenant_id: &str, room_id: &str) -> usize` — the authoritative count port.
- `apps/signal/src/rtc/signaling/room_lifecycle.rs` → `RoomLifecycle::peer_count`, and `room_peer_count(counts, tenant_id, room_id)` — the sum over the `((tenant_id, room_id), peer_id)` keys, so the number is a count of **live peers**, not a count of connections. `RoomLifecycle::leave` computes the same `remaining` value for the leaver's ack; `Leave { remaining }` is already real but is delivered only to the leaving socket.
- `apps/signal/src/rtc/signaling/jetstream_lifecycle.rs` → `SessionState.peers: Vec<String>`, `SessionState::peer_count()`, and the `RoomLifecyclePort` impl's `peer_count` — the durable state has a count and a peer-id vector, but **no role label** anywhere.
- `apps/signal/src/rtc/signaling/endpoint.rs` → `ServerMessage` is a closed, `#[serde(tag = "type", rename_all = "snake_case")]` ack vocabulary: `Join`, `TransportConnected`, `Produce`, `Consume`, `Leave`, `OfferReplaced`, `Ack`, `Error`. The `join` handler (`handle_join`), the `leave` handler, and the `on_disconnect` handler are all present. A cut-time probe for `io.to` and `socket.join(` under `apps/signal/src/rtc/signaling/` returned no matches: Signal never joins a socket.io room and never broadcasts.
- The three emit points are therefore additive, not a new lifecycle: `handle_join` (after a successful join), the `leave` handler (after `dispose_peer`), and `on_disconnect` (after `dispose_peer`).

Architecture constraints observed by this cut (they bound the design but do not gate the work):

- [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D1: room lifecycle is owned by socket.io signaling events in-process on Signal. A presence event is a signaling fact and belongs here; it is not a Core RPC.
- [ADR-052](../adr/ADR-052-live-session-ownership.md) D5: join admission stays ADR-022b STANDING-only and no amendment is owed. Displaying a count must never feed a mint predicate or no-show attribution; the event carries no booking or session identity.
- [ADR-051](../adr/ADR-051-live-session-workflow.md) D1: the workflow, not an event or a reader, is the first writer of `tenant.sessions`. This event is not a roster and writes nothing.
- "Provider is online" is **not derivable**: no Signal peer state carries a role. Deriving it would mean adding a role to the wire or inventing one in the UI, both of which need a separate product/security decision. This ticket pins "N participants in room" only.

## Scope

- In scope:
  - A tenant-scoped socket.io room join for each verified socket on the signaling endpoint.
  - A display-only `room:state` event emitted to that room from the existing `join`, `leave`, and `on_disconnect` paths, with `{ room_id, peer_count }` read from `RoomLifecyclePort::peer_count` after the lifecycle mutation.
  - Fail-closed handling when the peer identity or room cannot be verified.
  - Hermetic Rust tests in `apps/signal/tests/` using the existing in-process seam, plus the Rust static gates.
  - Ticket Decision log and parent/index/session records.
- Out of scope / non-goals:
  - Any web change: [TKT-207ag](TKT-207ag-session-card-presence-indicator.md) owns the listener, the pages, and the display string.
  - Any Core, Gateway, BFF, HTTP, database, schema, or proto change; any read path from the web app into `tenant.sessions`.
  - Any mint, join-admission, no-show, TURN, or room-lifecycle semantics change — the event observes the count, it does not drive it.
  - Peer ids, roles, "Provider is online", participant names, or any other presence vocabulary.
  - Pre-join cards (`/session` stub list, booking-detail card): they have no socket and no honest presence carrier.
  - Live-venue proof. This ticket's bars are hermetic; a composed live demo rides the existing 207 loop family, not this child.

### Boundary table

| Interface consumed | This ticket's half | Owning ticket's half |
| ------------------ | ------------------ | -------------------- |
| `RoomLifecyclePort::peer_count` (`signaling/mod.rs`) | Call it at the three emit points after mutation; read the returned `usize` verbatim | TKT-207c / TKT-207r own the lifecycle and its port implementation; unchanged here |
| `PeerIdentity` extension on the socket (`endpoint.rs`) | Read tenant/room for the room-name derivation; refuse when absent or malformed | TKT-207c / TKT-207w own ticket auth and the `(tenant, room)` key; unchanged here |
| socket.io room membership | Join each verified socket to the tenant-scoped room and emit to that room | socketioxide transport and endpoint mounting are existing Signal code; not re-architected |
| `ServerMessage` (`endpoint.rs`) | Leave the ack enum byte-identical; the broadcast uses a separate two-field payload | TKT-207c owns the ack contract; no variant is added here |
| `SignalingSocket` (`web/src/lib/rtc/transport.ts`) | Publish the event name and payload shape in this contract only | TKT-207ag owns the typed listener and both page surfaces |

## Implementation details

- **Event name** — the literal socket event `room:state`, emitted **server → clients**. It is not a `ServerMessage` variant: `ServerMessage`'s `#[serde(tag = "type", rename_all = "snake_case")]` would add a third `type` field, violating the closed two-field payload. Define a separate Rust payload struct (for example `RoomState`) with exactly two serialized fields, `room_id: String` and `peer_count: usize`, with no `type` tag and no `skip_serializing_if` extras.
- **Payload vocabulary (closed)** — `room_id` is the room id already carried by the verified `PeerIdentity`; `peer_count` is the `usize` returned by `RoomLifecyclePort::peer_count`. Nothing else is serialized: no peer ids, no names, no role, no tenant, no timestamp, no booking/session id, no PII.
- **Room name** — one tenant-scoped string `format!("{tenant_id}\u{1f}{room_id}")` (ASCII unit separator). Pin the invariant that neither id may contain U+001F; if either id is empty or contains that separator, treat the identity as unverifiable and fail closed. This is the same `(tenant_id, room_id)` compound used by the lifecycle's keys; it prevents two tenants' `room-1` from sharing a socket room.
- **Join** — after successful ticket authentication and after `PeerIdentity` is installed, join the socket to that tenant-scoped room. A socket that fails verification is never joined. The join itself is invisible to the wire contract (no event on join membership alone).
- **Emit points** — (1) `handle_join` after a non-`Error` join result; (2) the `leave` handler after the existing dispose/leave path has completed; (3) `on_disconnect` after `dispose_peer` has completed. All three read the count through `RoomLifecyclePort::peer_count` **after** the mutation, so a join sees the incremented count and a leave/disconnect sees the decremented count. Emit to the whole tenant room including the triggering socket for `join`/`leave`; a disconnected socket is no longer a member, so its event goes to the remaining members. Do not reuse `Leave { remaining }` as the broadcast payload — it is an ack to one socket and carries three fields.
- **Zero-count posture** — when the lifecycle has destroyed the room and `peer_count` is `0`, emit no event; there is no live presence to display. Never emit a global event or a fallback room.
- **Failure posture** — missing `PeerIdentity`, empty tenant/room, separator in an id, or a failed room-name derivation means skip the join and skip the emit. Log at most a non-PII diagnostic; no peer id, ticket, token, or tenant string in log output. The endpoint's existing ack/error behavior stays unchanged.
- **No new surface** — no proto, HTTP route, Core gRPC, Gateway method, schema, migration, or config field. The event is emitted only over the existing socket from the existing endpoint.
- **Mint/no-show firewall** — the event is not read by any admission, mint, workflow, or attribution path. Its payload has no field those paths could consume.
- **Test seam** — add one hermetic integration target `apps/signal/tests/rtc_room_state.rs` using the in-process `RoomLifecycle` / `RoomLifecyclePort` seam already used by the signaling tests. It asserts exact serialized payload keys, all three emit points, cross-tenant isolation, and the fail-closed branches. No live signal, port, DSN, or venue.
- **Boundary** — consumed-interface splits are in the Scope boundary table; no contract decision is left to the implementer.

## Prerequisites

- **None beyond existing Signal seams.** `RoomLifecyclePort::peer_count`, `RoomLifecycle`, `PeerIdentity`, and the in-process test pattern are already at HEAD. No live infra, port, credential, or venue is needed for any AC — all bars are greps or `cargo test -p signal --test rtc_room_state` against fakes.
- **STOP LINE:** if `apps/signal/src/rtc/signaling/` or the Rust toolchain is unavailable, record the exact missing path/command and stop; never improvise a venue or point the test at a durable service.
- **Not a dispatch authorization:** all ACs stay unticked at cut. Draft pre-flight and dispatch remain separate, later decisions.

## Plan

1. Add the tenant-scoped room membership and the two-field `RoomState` payload plus `emit_room_state` helper in `apps/signal/src/rtc/signaling/endpoint.rs`; wire it into the three existing paths after their lifecycle mutations. Keep `ServerMessage` unchanged.
2. Add `apps/signal/tests/rtc_room_state.rs` with the three named marker assertions (`PAYLOAD_CLOSED`, `EMIT_ON_JOIN_LEAVE_DISCONNECT`, `TENANT_SCOPED_FAIL_CLOSED`) and run the Rust gate battery (`cargo build -p signal`, `cargo test -p signal --test rtc_room_state -- --nocapture`, `cargo fmt -p signal -- --check`, `cargo clippy -p signal --all-targets -- -D warnings`).
3. QA gate (owner: testing + QA agents + team lead): run the scoped suite with output pasted under `## Verification`, run static analysis, and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut under TKT-207 as `207af`, `draft`, feature P2, tags `backend, security, booking` | The event is a Signal/signaling-plane fact and TKT-207 owns that plane; P2 puts it ahead of the family's design-only work while leaving ADR-052's P3 chain untouched. Double-letter suffixes are accepted by `gate-ticket-uniqueness.mjs` and already used by `TKT-207aa`–`207ae`. | Standalone ticket — rejected: the family map and close bar are where room-surface work is tracked; `open` at cut — rejected: pre-flight has not run and dispatch is the user's ruling. |
| 2026-11-27 | Pin the event name `room:state` with a closed `{ room_id, peer_count }` payload | The user asked for a presence state on the session card, and the only honest Signal fact available is the count. Two fields make the wire contract unambiguous and give the web lane nothing to fabricate a peer from. | A `ServerMessage::RoomState` variant — rejected: the existing `type`-tagged enum would add a third field and mix a server push with ack replies; peer ids / roles / names in the payload — rejected: no role exists in Signal's state and a name is PII on a broadcast channel. |
| 2026-11-27 | Pin "N participants in room" and explicitly reject "Provider is online" | `SessionState.peers` is a `Vec<String>` and `PeerCountsMap` is keyed by peer ids; neither carries a role. Labeling one peer "Provider" would require inventing a role on the wire or in the UI, which is a separate product/security decision. | Sending a role field — rejected: no authoritative carrier exists and it widens the wire vocabulary; inferring from join order — rejected: first joiner is not a provider (TKT-207w removed the first-joiner rule). |
| 2026-11-27 | Tenant-scoped socket room with U+001F separator, fail closed on missing/malformed identity | The lifecycle already keys counts by `(tenant_id, room_id)`; using the same compound for socket membership prevents cross-tenant leakage. A plain colon-delimited name would collide when ids contain colons; an unverifiable identity must never fall back to a global room. | Global broadcast — rejected: cross-tenant disclosure; room id alone — rejected: ADR-022b's `(tenant, room)` key exists precisely to prevent that collision; best-effort emit with a default room — rejected: fail-open on identity. |
| 2026-11-27 | Read the count from `RoomLifecyclePort::peer_count` after each mutation, at join/leave/disconnect | That port is the single authoritative real count and it is already implemented for both the in-memory and JetStream lifecycles; `Leave { remaining }` is an ack to one socket, not a broadcast, and is unavailable on the disconnect path. | Client-supplied count — rejected: untrusted and stale; `SessionState.peers.len()` from durable state — rejected: that is a different lifecycle store with different freshness semantics; new count service — rejected: out of scope and no new surface. |
| 2026-11-27 | UI-only: no Core/BFF read path, no mint or no-show predicate, no roster write | ADR-052 D5 keeps admission STANDING-only with no amendment owed, and ADR-051 D1 keeps `tenant.sessions` owned by the workflow. A presence event must not become a back-door availability signal or a live roster. | Core/BFF endpoint to fetch presence — rejected: new surface, and it would reintroduce the roster Core deliberately does not have; gating mint on the count — rejected: supersedes ADR-052 D5 without an amendment; writing session rows from Signal — rejected: violates ADR-051 D1. |
| 2026-11-27 | Hermetic tests only; no live venue | The count is already exercised in-process; a live signal pod would add a venue dependency and a flaky bar without proving any new property. | Live e2e in this child — rejected: composed loop proof belongs to the 207 loop family, not a draft contract child. |
| 2026-11-27 | Add the `**Depends on:**` / `**Depended on by:**` header lines in the 404-family form | TKT-207 owns the signaling plane; TKT-207c supplies the join/leave/disconnect hooks, TKT-207r the JetStream `RoomLifecyclePort` implementation, and TKT-207q the grace/teardown path the emit follows. Naming them in the header makes the consumed interfaces greppable by a planner, matching the 404 family's convention. ADR-052 and TKT-207aa–207ae are explicitly **not** dependencies: this contract only observes ADR-052 D5 as a constraint it must not cross. | Omitting the header — rejected: dependencies would stay invisible in the field a planner checks; naming ADR-052 or the 207aa–207ae chain as blockers — rejected: they gate no work here; adding a second forward `Blocks` index — rejected: 207af → 207ag is recorded as `Depended on by` only. |

## Acceptance criteria

- [ ] **AC1 — The socket event name is the pinned literal `room:state` (R1).** Pass bar: `test -s apps/signal/src/rtc/signaling/endpoint.rs && rg -Fq '"room:state"' apps/signal/src/rtc/signaling/endpoint.rs && echo OK` → exit 0, output `OK` (the `test -s` guard prevents a vacuous green on a missing or empty file).
- [ ] **AC2 — The broadcast payload is the closed two-field object (R1).** Pass bar: `set -o pipefail; cargo test -p signal --test rtc_room_state -- --nocapture 2>&1 | grep -q 'PAYLOAD_CLOSED' && echo OK` → exit 0, output `OK` (the marker is printed only by the assertion that the serialized payload has exactly `room_id` and `peer_count`).
- [ ] **AC3 — All three emit points read the real count after mutation (R2).** Pass bar: `set -o pipefail; cargo test -p signal --test rtc_room_state -- --nocapture 2>&1 | grep -q 'EMIT_ON_JOIN_LEAVE_DISCONNECT' && echo OK` → exit 0, output `OK`.
- [ ] **AC4 — Delivery is tenant-scoped and unverifiable identities fail closed (R3, R4).** Pass bar: `set -o pipefail; cargo test -p signal --test rtc_room_state -- --nocapture 2>&1 | grep -q 'TENANT_SCOPED_FAIL_CLOSED' && echo OK` → exit 0, output `OK` (the marker covers cross-tenant non-delivery, missing identity, empty id, and separator-in-id).
- [ ] **AC5 — No new Core / Gateway / proto surface landed under this footer (R1).** Pass bar: `test -n "$(git log --format='%H' --grep='Refs: TKT-207af')" && git log --format='%H' --grep='Refs: TKT-207af' | xargs -I{} git diff --name-only {}^! -- proto apps/core apps/gateway | wc -l | grep -qx '0' && echo OK` → exit 0, output `OK` (the `test -n` guard prevents an empty-commit vacuous green).

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |

## Verification

Cut-time baseline probes (repo root, 2026-11-27):

```
sed -n '286,324p' apps/signal/src/rtc/signaling/endpoint.rs | grep -E '^    [A-Z][A-Za-z]+' → Join, TransportConnected, Produce, Consume, Leave, OfferReplaced, Ack, Error (no RoomState)
rg -n 'io\.to|socket\.join\(' apps/signal/src/rtc/signaling → no matches (no broadcast today)
rg -n 'fn peer_count' apps/signal/src/rtc/signaling/{mod.rs,room_lifecycle.rs,jetstream_lifecycle.rs} → the port + both implementations exist
node scripts/gate-ticket-uniqueness.mjs → exit 0, 0 duplicates
```

Implementation pastes the five AC bars plus the Rust gate battery here; QA rows are filed under `## Audit`.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-27 | project-manager | Cut: ticket authored, Status draft, P2 | AC1–AC5 written with exact command pass bars; 7 decision rows seeded; contract handed to TKT-207ag |

## Files touched (TKT-207af)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-207af-signal-room-presence-event.md` | 2026-11-27 | (pending) |
| `apps/signal/src/rtc/signaling/endpoint.rs` | (pending) | (pending) |
| `apps/signal/tests/rtc_room_state.rs` | (pending) | (pending) |
| `docs/tickets/README.md` (index row) | 2026-11-27 | (pending) |
| `docs/tickets/TKT-207-live-session-connect.md` (parent map) | 2026-11-27 | (pending) |

## Risks / open questions

- **Display-only is load-bearing.** If any future lane consumes `room:state` for admission, mint, or no-show, that is a new decision requiring an ADR-052 D5 amendment — not an implementation detail of this ticket.
- **Freshness.** A broadcast count is a point-in-time observation. The web consumer (TKT-207ag) must clear it on disconnect/reconnect; this ticket emits no sequence number and asks for none, because the count is display-only.
- **Multi-pod.** ADR-022a D1's in-process room ownership assumes a single signaling pod; this event inherits that assumption and the existing prod-hardening handoff. No adapter mesh is added here.
- **Draft stage.** No pre-flight, promotion, or dispatch happens in this cut; the event contract is pinned so the web lane's own pre-flight can be reviewed against it.
