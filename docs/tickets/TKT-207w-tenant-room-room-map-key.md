<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207w — Signal's room map keyed by `(tenant, room_id)`

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** project-manager (next action: dispatch)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-11-04); backend-dev (implementer lane, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-11-04
- **Linked sessions:** `docs/sessions/2026-11-04.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) `accepted` 2026-10-22 (Deferred row 10); [TKT-207t](TKT-207t-core-join-ticket-rpc.md) (the Core-attested tenant claim this key consumes)

## Goal

Signal's room state is keyed by `(tenant, room_id)` — the tenant being the ticket's Core-attested tenant — with the tenant carried through the whole tenant-blind room → Router path (including the TURN revocation record), and no first-joiner tenancy rule, so a client-chosen room id can no longer address another tenant's room.

## Background / context

Deferred row 10: "Signal's room map gains a tenant dimension — the room ↔ tenant binding, on the PURE `(tenant, room_id)` key, with NO first-joiner rule." The map is room-id-alone today (`apps/signal/src/rtc/mod.rs:164` `rooms: RoomRouterMap`; `apps/signal/src/rtc/room_map.rs:141-142` `rooms: Mutex<HashMap<RoomId, RoomRoute>>`; `create_room` takes only a room id at `mod.rs:242`), and the room id is client-supplied and unpinned (`apps/web/src/app/session/[roomId]/page.tsx:1664-1667`; `apps/web/src/lib/rtc/join-ticket.ts:28`), so a ticket asserting `(tenant A, room id R)` is admitted into whatever room holds R — a cross-tenant room-join hole. The rule (D1): the tenant is the ticket's Core-attested tenant, the room's tenancy IS the key's tenant, a room id is never shared across tenants, and a ticket whose Core-attested tenant differs from the key's tenant does not reach that room at all (its own `(tenant, room_id)` key is what it resolves). The known residual is intra-tenant squatting — bounded by the tenant's own user set, not eliminated.

Re-baseline to HEAD (pass-1 fix, 2026-11-04 — supersedes the cut-time claims below where they conflict): the TURN revocation record is **already** compound — `turn_revoke.rs:40` `tombstoned_rooms: Mutex<HashSet<(String, String)>>` (TKT-207r W2 M2), with `tombstone(&self, tenant_id, room_id)` already tenant-first and a legacy bare-read fallback — so this ticket's true delta on that surface is nil (see Scope). `PeerIdentity` **already** carries the verified tenant as `tenant_id` (`endpoint.rs:155-161` `tenant_id: String` — not `tenant`), and `handle_leave` (`endpoint.rs:895`) / `dispose_peer` (`endpoint.rs:859`) **already** take `tenant_id` as their first operand and already write the compound tombstone on `RoomDestroyed`. The remaining tenant-blind delta is the room map and every room-id-alone reader/writer listed in Scope. Corrected anchors: `room_lifecycle.rs` `join` at `:144`, `peer_count` at `:291`, trait impl `peer_count` at `:378`, `room_peer_count` helper at `:388`; all signaling paths are `apps/signal/src/rtc/signaling/*`.

## Scope

- In scope:
  - The room map key: `HashMap<(String, String), RoomRoute>` — tenant first, room second; `(String, String)` is pinned (see Implementation details) — plus the `by_router` reverse index (`room_map.rs:143`, value becomes `(String, String)`), `lookup` (`:200`) and `remove_room` (`:269`) gaining the tenant. `lookup_router(&self, router_id)` (`:219`) gains **no** tenant operand: it resolves the tenant internally from the reverse index's compound value (a `router_id` is unique per `(tenant, room)` router, so the reverse lookup is already tenant-scoped by construction).
  - The `Rtc`/`Sfu` accessors (`mod.rs:233/:242/:266`): `router_for` (sync `pub fn`), `create_room` (async `pub async fn`), `create_transport` (async `pub async fn`) — each gains the tenant as its first operand after `&self`. They are split per AC2, not grouped.
  - The whole Group-1 path: room-lifecycle room-keyed readers (`peer_count`, `room_peer_count` — `room_lifecycle.rs:291/:388`), the offer/answer store's outer map (`offer_answer.rs:36`), the ICE store's outer map (`ice.rs:69`), and the publish/consume authorization gate (`authorize.rs:248/:268/:283/:319`).
  - Transport registry rekey (`transport.rs`, **implement** — not deferred): `WebRtcTransportHandle` gains a `tenant_id: String` field populated from the `RoomRoute` at `create` (`:275`); `transports_for_room` (`:232`), `close_room` (`:294`) and `require_in_room` (`:307-323`) each gain the tenant (see Implementation details for pinned signatures). Without this, `require_in_room` would compare a bare room id and re-admit a same-named cross-tenant transport.
  - `ProducerRegistry` tenant-scoping (`authorize.rs:192/:201`, **implement** — not deferred): the registry value becomes the compound `(tenant, room)` key, so a producer authorized in tenant A's room R is not consumable in tenant B's same-named room R (gate 3). `room_of` / `producers_in_room` / `record` gain/replace the tenant operand as pinned below; `Authorizer::resolve` and `authorize_connect` / `authorize_publish` / `authorize_consume` thread the tenant through.
  - `RoomLifecyclePort` join/leave/peer_count threading (`signaling/mod.rs:53/62/65`, **implement** — not deferred), in **both** impls: the in-process `RoomLifecycle` (`room_lifecycle.rs:144` `join`, `:197`-region `leave`, `:291` `peer_count`, `:378` trait impl) and the JetStream `JetStreamRoomLifecycle` (`jetstream_lifecycle.rs:815/829/861` trait impl). Signatures pinned below. The JetStream delegate's `room_peers` map and its persisted `SessionState` / `persist_sync` / `delete_sync` are keyed by the compound `(tenant, room)` and persist the tenant from the `join` operand directly (no side record — see B2 removal).
  - `pending_teardowns` keying (`room_lifecycle.rs:79`, **implement** — not deferred): `HashMap<String, u64>` becomes `HashMap<(String, String), u64>` keyed `(tenant, room)`, with `teardown_pending`, `spawn_teardown_finalize` and `finalize_teardown` threaded to match, so tenant A's grace window does not cancel or finalize tenant B's same-named room. The `TeardownHook` type is re-signed to carry both operands (pinned below).
  - `peer_counts` rekey (`room_lifecycle.rs:59`): `(room_id, peer_id)` becomes `((tenant, room_id), peer_id)` so `peer_count(tenant, room)` sums only that tenant's peers; `room_peer_count` gains the tenant. (Group-2 exact-peer keys stay as-is — see Out of scope.)
  - Removal of the `room_tenants` / `record_tenant` tenancy side-record (the B2 choice — **removal**, not grandfathering): delete `SignalingState::room_tenants` (`endpoint.rs:93` and its two write sites `:649/:875` and the grace-hook closure `:982-1000`), the `RoomLifecyclePort::record_tenant` default method (`signaling/mod.rs:77`) and both impls (`jetstream_lifecycle.rs:604/:865`), and `JetStreamRoomLifecycle::{room_tenants, tenant_for}` (`:488/:613`); the grace hook is re-signed to `(tenant, room)` so it tombstones the compound record directly with no lookup and no legacy-bare fallback. The JetStream persisted `SessionState.tenant_id` (`jetstream_lifecycle.rs:704/:745`) is populated from the `join`/`leave` tenant operand, not from `tenant_for`.
  - The six room-id-only handlers gaining the tenant: `handle_client_message`, `handle_offer`, `handle_answer`, `handle_ice` (`endpoint.rs:722/:803/:813/:818`) — `handle_leave` (`:895`) and `dispose_peer` (`:859`) already take `tenant_id` and are consumed unchanged; the create-or-get join (`room_lifecycle.rs:144`) scoped to `(tenant, room)` — a duplicate join inside one tenant returns that tenant's `router_id`. `PeerIdentity.tenant_id` is already landed (`endpoint.rs:155-161`) and is consumed, not added.
  - Rust tests: same room id in two tenants → two distinct rooms; tenant B's ticket for a tenant-A room id never reaches A's room; tenant-A teardown of `(A, R)` does not revoke tenant B's same-named room (re-baselined per AC4).
- Out of scope / non-goals:
  - Ticket minting, the verifier's claim parsing, key provisioning (TKT-207t/207u), the gateway/app routes (TKT-207x/207y), rotation/multi-pod (row 7), cross-pod `jti` (row 14), unguessable room-id generation, and the handshake `Origin` allowlist (row 15, existing boundary).
  - Group-2 peer-scoped entries — no tenant in the *peer* component: the peer handle is fresh per mint, opaque and unguessable, bound to one ticket and one socket, so it is a routing key, not an identity (D1's Group-2 reasoning). Two consequences, pinned: (a) `PeerTransports` (`endpoint.rs:116`, `(room_id, peer_id) → TransportId`s) keeps its exact `(room, peer)` key — `take(room, peer)` is an exact-peer lookup, so no cross-tenant sum or scan can collide (peer ids are per-mint unique); (b) the two room-outer stores (offer/answer, ICE) and the lifecycle `peer_counts` outer component DO gain the tenant, because they are read by room-alone readers/sums (`pending_count`, `candidate_count`, `peer_count`) that would otherwise aggregate across tenants.
  - First-joiner tenancy establishment — explicitly forbidden (the withdrawn rule; a pre-creator must not be able to pin a room id's tenancy).
- Boundary statements:
  - Ticket claims — TKT-207w consumes the verified ticket's `tenant` claim (the landed `TicketClaims` shape carries it; the claim's production is TKT-207t's). Signal never derives the tenant from the request, the socket, or the peer handle — the tenant comes only from the Core-signed claim.
  - `PeerIdentity` — already landed with `tenant_id` (`endpoint.rs:155-161`); this ticket consumes it and adds nothing to the struct. The middleware's ticket-validation order is existing code, consumed and unchanged. (Cut-time wording "this ticket owns adding the verified tenant to it" is superseded — see Decision log 2026-11-04 pass-1 row.)
  - Room tenancy — the key's tenant IS the room's tenancy (not a separate fact, not established by any joiner); no code path may write "room R belongs to tenant X" outside the key. The `room_tenants` side-record that did exactly that is removed by this ticket (Scope, B2), not grandfathered.
  - TURN revocation record — already compound at HEAD (`turn_revoke.rs:40`, TKT-207r); this ticket's delta is **none** beyond consuming the already-tenant-first `tombstone(tenant_id, room_id)` from the now-tenant-carrying lifecycle/grace hook. The legacy bare-read fallback stays (transition safety) and is not widened.
  - `lookup_router` — reverse-index resolution only; no caller tenant operand (Scope). Its compound reverse value is the tenant carrier.
  - Transport / producer registries — in scope and owned here (Scope, B1): `TransportRegistry` and `ProducerRegistry` are rekeyed to the compound key; no deferral, no other ticket owns them.

## Implementation details

- Key shape (pinned): `(tenant, room_id)` — the tenant first, the room id second; `room_map.rs`'s `rooms` becomes `Mutex<HashMap<(String, String), RoomRoute>>`. `(String, String)` is pinned — NOT `(TenantId, RoomId)`: `RoomId(String)` exists (`room_map.rs:26`) but no `TenantId` type exists anywhere in `apps/signal/src/` (verified by grep, 2026-11-04), so the implementer must not invent one. `by_router` becomes `Mutex<HashMap<RouterId, (String, String)>>`.
- Signature shape (pinned, tenant first after `&self` throughout):
  - `pub fn router_for(&self, tenant_id: &str, room_id: &str)` (sync, `mod.rs:233`)
  - `pub async fn create_room(&self, tenant_id: &str, room_id: &str)` (`mod.rs:242`)
  - `pub async fn create_transport(&self, tenant_id: &str, room_id: &str)` (`mod.rs:266`)
  - `lookup(&self, tenant_id: &str, room_id: &str)`; `remove_room(&self, tenant_id: &str, room_id: &str)`; `RoomRouterMap::create_room(&self, tenant_id: &str, room_id: &str, worker, worker_id)`; `lookup_router(&self, router_id)` — unchanged signature, tenant resolved from the reverse index.
  - `RoomLifecyclePort` + both impls: `join(&self, tenant_id: &str, room_id: &str, peer_id: &str)`, `leave(&self, tenant_id: &str, room_id: &str, peer_id: &str)`, `peer_count(&self, tenant_id: &str, room_id: &str)`. `record_tenant` is deleted from the trait and both impls (B2 removal).
  - `RoomLifecycle::{teardown_pending(&self, tenant_id, room_id), peer_count(tenant_id, room_id)}`; `pending_teardowns: HashMap<(String, String), u64>`; `peer_counts: HashMap<((String, String), String), usize>`; `room_peer_count(counts, tenant_id, room_id)`.
  - `TeardownHook = Arc<dyn Fn(&str, &str) + Send + Sync>` — `(tenant_id, room_id)`, tenant first; the endpoint's hook calls `turn_revoker.tombstone(tenant_id, room_id)` directly (no `room_tenants` lookup, no legacy fallback).
  - `TransportRegistry`: `transports_for_room(&self, tenant_id: &str, room_id: &RoomId)`, `close_room(&self, tenant_id: &str, room_id: &RoomId)`, `require_in_room(&self, transport_id: &TransportId, tenant_id: &str, room_id: &RoomId)`; `WebRtcTransportHandle` gains `tenant_id: String` (populated from `route.tenant_id()` — `RoomRoute` likewise gains a `tenant_id` accessor from its compound key) with a `tenant_id()` accessor; `RoomMismatch` compares both operands.
  - `ProducerRegistry`: `inner: Mutex<HashMap<ProducerId, (String, String)>>`; `tenant_room_of(&self, producer_id) -> Option<(String, String)>` (replaces `room_of`), `producers_in_room(&self, tenant_id: &str, room_id: &RoomId)`, `record(&self, producer_id, tenant_id: &str, room_id: RoomId)`. `Authorizer::{resolve, authorize_connect, authorize_publish, authorize_consume}` each gain `tenant_id: &str` as their first operand after `&self`; gate 3 compares the producer's compound owner to the resolved route's compound key.
  - Offer/answer + ICE outer maps: `submit_offer/take_offer/pending_count` and `trickle_from/candidate_count` each gain `tenant_id: &str` first; outer key becomes `(String, String)`. `RoomRoute` gains `tenant_id()`; `RouterLookupError::{NoRouter, UnmappedRouter}` carry the compound key (tenant + room).
- Handler threading (pinned): the four remaining handlers (`handle_client_message`, `handle_offer`, `handle_answer`, `handle_ice`) take the tenant from `PeerIdentity.tenant_id` (already landed); `dispose_peer` and `handle_leave` already take `tenant_id` and are consumed unchanged.
- Tenant source (pinned): `PeerIdentity.tenant_id` = the verified `TicketClaims.tenant` (Core-attested) — never the query string, never `?room=`, never the socket's own state.
- Create-or-get (pinned): `join` calls `create_room(tenant_id, room_id)` and falls back to `router_for(tenant_id, room_id)` on `AlreadyExists` — the existing fallback, now tenant-scoped.
- No-first-joiner (pinned): no code path records or checks "first admitted ticket's tenant" for a room; tenancy is the key, established by construction, never by admission order. The `room_tenants` map — the one place that recorded admission-order tenancy — is deleted, which is what makes AC5 checkable.
- Tests (pinned names, integration tests so `--exact` matches the root path): `two_tenants_same_room_id_two_rooms` in `apps/signal/tests/rtc_room_lifecycle.rs` (AC3) and `tenant_a_teardown_does_not_revoke_tenant_b_same_room` in `apps/signal/tests/rtc_room_lifecycle.rs` (AC4; asserts B's `router_for` still resolves and `is_tombstoned(B, R) == false` after A's last-leave teardown, while `is_tombstoned(A, R) == true`).

## Reproduction

**Steps to reproduce**

1. Mint a ticket for `(tenant A, room R)` and join; the room map holds `R → Router` with no tenant in the key (`rg -n 'HashMap<RoomId' apps/signal/src/rtc/room_map.rs` shows the bare key).
2. Present a ticket for `(tenant B, room R)` (or reason from the code: `create_room(room_id)` takes only a room id, so B's join resolves whatever room holds R).

**Expected:** after this ticket, `(A, R)` and `(B, R)` are two distinct rooms; B's ticket resolves B's key, never A's room.

**Actual:** today a ticket asserting `(tenant A, room id R)` is admitted into whatever room holds R, because the room id is client-supplied and the key carries no tenant — a cross-tenant room-join hole.

**Reproduces on:** HEAD at cut (2026-11-04).

**The build** — the `(tenant, room_id)` key and the whole Group-1 threading above, with `Refs: TKT-207w` on the landing commit.

## Plan

1. Re-key the room map + reverse index + lookup/remove; thread the tenant through the `Sfu` accessors and Group-1 surfaces (including transport/producer registries, both lifecycle impls, `pending_teardowns`); delete the `room_tenants`/`record_tenant` side-record and re-sign the grace hook to `(tenant, room)`. The TURN revocation record itself needs no change (already compound).
2. Thread `PeerIdentity.tenant_id` (already landed) through the four remaining handlers and the create-or-get join; `handle_leave`/`dispose_peer` already carry it. Pin no-first-joiner (no tenancy-establishment write anywhere; the side-record that did so is deleted).
3. Rust tests (pinned names): `two_tenants_same_room_id_two_rooms` (distinct `router_id`s) and `tenant_a_teardown_does_not_revoke_tenant_b_same_room` (AC4, re-baselined) in `apps/signal/tests/rtc_room_lifecycle.rs`; duplicate-join same `router_id` within one tenant.
4. QA gate (owner: testing + QA agents + team lead): `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings`, `cargo fmt -p signal -- --check` (Rust gate per TKT-207's carried constraint), and the team-lead code review (seven criteria, `A` floor, grade + per-criterion findings in `## Audit`).
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | **Cut as TKT-207w under TKT-207: ADR-022b Deferred row 10 (room map keyed by `(tenant, room_id)`).** | Without the binding, a Core-minted ticket asserting `(A, R)` is admitted into whatever room holds `R` — the mint authority is only half a fix while the room state stays tenant-blind. The Group-1 list is D1's measured list, so the carrier cannot omit a tenant-blind surface. Lettered child per the family convention. | Number it 312 (rejected: the family's children are lettered) / map-only keying without the TURN record (rejected: row 10 includes the revocation record, and a global bare-room tombstone recreates the squat at the revocation layer) |
| 2026-11-04 | **Pass-1 fix (B1): scope completed vs Deferred row 10 — transport registry, `ProducerRegistry`, `RoomLifecyclePort` (both impls) and `pending_teardowns` are all IN scope (implement, not deferred).** | The cut Scope omitted four tenant-blind surfaces the row-10 sweep (`rg -n 'room_id' apps/signal/src/rtc/`) reaches: `transport.rs` `transports_for_room`/`close_room`/`require_in_room`, `authorize.rs` `ProducerRegistry`, `signaling/mod.rs` `RoomLifecyclePort::join/leave/peer_count` in both impls, and `room_lifecycle.rs` `pending_teardowns`. Leaving any silent re-creates the squat at that layer (e.g. a bare-room `require_in_room` admits a same-named cross-tenant transport). No deferral was chosen because each surface is a mechanical rekey of the same compound key, and deferring any one leaves a named hole the ACs would not catch. | Defer-with-owner per surface (rejected: permission to leave a tenant-blind reader in place is exactly the defect row 10 exists to close) |
| 2026-11-04 | **Pass-1 fix (B2): `room_tenants` / `record_tenant` are REMOVED, not grandfathered; AC5 is scoped to the removal.** | Verified before choosing: `lookup_router` (`room_map.rs:219`) resolves the tenant from the `by_router` reverse index internally, so no caller-side tenancy record is needed for reverse resolution; the only consumers of `room_tenants` were the endpoint write sites, the grace hook, and the JetStream persistence (`tenant_for` at `:704/:745`) — all three are re-sourced from the `join`/`leave` tenant operand once the trait carries it. Keeping a bare `room → tenant` map alongside the compound key would preserve exactly the first-joiner-shaped fact D1 forbids, and AC5's bar (`room_tenant` → exit 1) can only be sound if the map is gone. AC5 is therefore scoped to true no-first-joiner + this removal (not narrowed to a "first-joiner pattern" carve-out). | Narrow AC5 to a true first-joiner pattern + grandfather `room_tenants` (rejected: grandfathering keeps a tenancy-establishment write in the tree and makes AC5 vacuous) |
| 2026-11-04 | **Pass-1 fix (B3/B4/AC1): AC2 split per accessor with pinned async/sync shape; AC3/AC4 pinned to named tests with `--exact` bars; AC1 pinned to `(String, String)`.** | The cut AC2 grouped a sync `router_for` with async `create_room`/`create_transport` under one `pub async fn` pattern that could never match `router_for` (vacuous exit-1). AC3/AC4's bare `cargo test -p signal` passed with the tests absent. `TenantId` does not exist in the tree, so AC1's `(TenantId, RoomId)` alternative invited inventing a type; `(String, String)` is the only honest pin. | Keep grouped AC2 / bare cargo-test bars / implementer-chosen tuple type (rejected: each is vacuous or invites drift) |
| 2026-11-04 | **Pass-1 fix (B5/L3): re-baselined to HEAD — `turn_revoke` already compound (TKT-207r), `PeerIdentity.tenant_id` already landed, `handle_leave`/`dispose_peer` already tenant-first; stale anchors/paths corrected in place.** | Verified by grep at HEAD: `turn_revoke.rs:40` is `HashSet<(String, String)>`; `endpoint.rs:155-161` field is `tenant_id`; `dispose_peer` `:859` / `handle_leave` `:895` already take `tenant_id`. The cut ticket's "add the tenant to the TURN record / add tenant to `PeerIdentity`" claims were stale and shrank the true delta incorrectly. AC4's teardown-isolation test is re-baselined: the compound tombstone half is pre-satisfied by TKT-207r, so the test now pins what is NEW — tenant A's room-map/lifecycle teardown does not destroy or resolve-away tenant B's same-named room. The stale prose was corrected in place (Background/Scope/Implementation) per the brief; this row records the supersession, and the cut row above is left untouched per append-only. | Rewrite the cut decision row (rejected: append-only logs are superseded, never rewritten) |
| 2026-11-04 | **Promoted `draft` -> `open` on dual ACCEPT (technical pass-2 grade A-, lifecycle pass-2 ACCEPT); promotion loop closes 2 of max 10.** | Dual ACCEPT satisfies the draft-ticket promotion gate (TKT-258 two-lane pre-flight, pass 2 of max 10); the loop closes at 2 of max 10, so no further pass is owed. Status and the README + parent mirror cells flip in this same commit. | Keep `draft` (rejected: dual ACCEPT clears the promotion criteria — leaving a cleared ticket in `draft` under-reports its state) |
| 2026-11-04 | **Implementation (backend-dev lane): compound `(String, String)` tenant-first key landed across room map, Sfu accessors, Group-1, transport/producer registries, both lifecycle impls, `pending_teardowns`, offer/answer + ICE; `room_tenants`/`record_tenant`/`tenant_for` deleted and the grace hook re-signed to `(tenant, room)`.** | Pinned shapes implemented as written. Implementer-chosen details where the ticket was silent: (a) JetStream persisted `SessionState.session_id` is the compound `{tenant_id}.{room_id}` (mirrors the `Tombstones.{tenant}.{room}` subject) so the durable record cannot collide across tenants; `persist_logged` gained the tenant operand for the same reason; (b) `RouterLookupError::{NoRouter, UnmappedRouter}`, `TransportError::RoomMismatch` and `AuthorizationError::CrossRoom` carry the compound key/owner — gate 3 compares the producer's compound owner to the resolved route's compound key; (c) `PeerCountsMap`/`CandidatesMap` type aliases added after `cargo clippy` flagged `type_complexity` on the rekeyed maps (baseline-equality restored without an `allow` exception); (d) mechanical tenant-argument updates across 11 existing test files, with each file's tenant taken from its own recorded/minted tenant where one existed. | Inventing a `TenantId` type (rejected: AC1 pins `(String, String)`, no such type exists) / keeping bare `session_id` (rejected: cross-tenant durable-record collision) / `#[allow(clippy::type_complexity)]` (rejected: an exception with no removal trigger; an alias is smaller) |

## Acceptance criteria

- [x] **AC1** — The room-map key carries the tenant, pinned to `(String, String)` (tenant first). Pass bar: `rg -n 'HashMap<\(String, String\), RoomRoute>' apps/signal/src/rtc/room_map.rs` → exit 0; `rg -n 'TenantId' apps/signal/src/` → exit 1 (no invented type).
- [x] **AC2** — No room-id-alone accessors remain, split per accessor with pinned async/sync shape. Pass bars (all → exit 1): `rg -n 'pub async fn create_room\(&self, room_id' apps/signal/src/rtc/`; `rg -n -U 'pub async fn create_transport\(\s*&self,\s*room_id' apps/signal/src/rtc/` (`-U`: the signature wraps across lines); `rg -n 'pub fn router_for\(&self, room_id' apps/signal/src/rtc/`. (Cut-time grouped `pub async fn (create_room|router_for|create_transport)` pattern is superseded — it could never match the sync `router_for`.)
- [x] **AC3** — Two tenants, same room id, two rooms. Pass bar: `cargo test -p signal two_tenants_same_room_id_two_rooms -- --exact` → exit 0 **and** output reports `1 passed` (0 passed = test absent = fail). The test (`apps/signal/tests/rtc_room_lifecycle.rs`) asserts distinct `router_id`s for `(A, R)` and `(B, R)`.
- [x] **AC4** — Teardown isolation (re-baselined: the compound tombstone half is pre-satisfied by TKT-207r; the NEW assertion is room-map/lifecycle isolation). Pass bar: `cargo test -p signal tenant_a_teardown_does_not_revoke_tenant_b_same_room -- --exact` → exit 0 **and** output reports `1 passed`. The test asserts that after tenant A's last-leave teardown of `(A, R)`, tenant B's `router_for(B, R)` still resolves, `is_tombstoned(B, R) == false`, and `is_tombstoned(A, R) == true`.
- [x] **AC5** — No first-joiner write exists, scoped to the `room_tenants` removal (B2). Pass bar: `rg -n -i 'first.*tenant|tenancy.*established|room_tenant|record_tenant' apps/signal/src/` → exit 1 (the side-record is deleted; nothing establishes tenancy by admission). Today this bar is red-absent by design — the map still exists.
- [x] **AC6** — Gate: `cargo build -p signal` + `cargo test -p signal` + `cargo clippy -p signal --all-targets -- -D warnings` + `cargo fmt -p signal -- --check` all exit 0 (foreign reds disclosed with file:line attribution per the TKT-248c precedent, never waived silently).
- [x] **AC7** — B1 surfaces rekeyed (transport/producer/lifecycle/`pending_teardowns`). Pass bars: `rg -n 'pub fn transports_for_room\(&self, room_id|pub fn close_room\(&self, room_id' apps/signal/src/rtc/transport.rs` → exit 1 and `rg -n -U 'pub fn require_in_room\(\s*&self,\s*transport_id: &TransportId,\s*room_id' apps/signal/src/rtc/transport.rs` → exit 1 (`-U`: wrapped signature); `rg -n 'fn (join|leave|peer_count)\(&self, room_id' apps/signal/src/rtc/signaling/` → exit 1; `rg -n 'pending_teardowns: Arc<Mutex<HashMap<String, u64>>>' apps/signal/src/rtc/signaling/room_lifecycle.rs` → exit 1.

## AC waivers

## Verification

Cut-time baseline (2026-11-04), run by the cutter:

```
rg -n 'HashMap<RoomId' apps/signal/src/rtc/room_map.rs → matches (bare room-id key, as expected)
rg -n 'pub async fn create_room\(&self, room_id' apps/signal/src/rtc/mod.rs → matches (tenant-blind accessor, as expected)
```

Pass-1 fix baseline (2026-11-04, backend-dev lane — all bars run, all soundly red-absent except where noted):

```
AC1  rg 'HashMap<\(String, String\), RoomRoute>' room_map.rs → exit 1 (red, as designed); rg 'TenantId' apps/signal/src/ → exit 1 (already true, no invented type)
AC2  create_room(&self, room_id → matches mod.rs:242; create_transport -U wrapped → matches mod.rs:266-268; router_for(&self, room_id → matches mod.rs:233 (all red)
AC3/AC4  tests two_tenants_same_room_id_two_rooms / tenant_a_teardown_does_not_revoke_tenant_b_same_room absent from apps/signal/tests/ (red; --exact + `1 passed` check makes absence a fail, not a vacuous green)
AC5  rg -i 'room_tenant|record_tenant' apps/signal/src/ → 10+ matches (endpoint.rs:93, mod.rs:77, jetstream_lifecycle.rs:488/:604/:613/:865) (red, as designed)
AC7  transports_for_room/close_room, require_in_room (-U), join/leave/peer_count, pending_teardowns HashMap<String,u64> → all match current tree (red)
Gates: node scripts/gate-doc-integrity.mjs → PASS (REGRESSION=0, exit 0); node scripts/gate-ticket-scope-clarity.mjs → PASS (REGRESSION=0, exit 0)
```


Implementation evidence (2026-11-04, backend-dev lane — all bars executed):

```
AC1  rg 'HashMap<\(String, String\), RoomRoute>' room_map.rs → line 158, exit 0; rg 'TenantId' apps/signal/src/ → exit 1
AC2  create_room(&self, room_id / create_transport -U / router_for(&self, room_id → all exit 1
AC3  cargo test -p signal --test rtc_room_lifecycle two_tenants_same_room_id_two_rooms -- --exact → exit 0, 1 passed
AC4  cargo test -p signal --test rtc_room_lifecycle tenant_a_teardown_does_not_revoke_tenant_b_same_room -- --exact → exit 0, 1 passed
AC5  rg -i 'first.*tenant|tenancy.*established|room_tenant|record_tenant' apps/signal/src/ → exit 1
AC7  transports_for_room/close_room, require_in_room (-U), join/leave/peer_count, pending_teardowns HashMap<String,u64> → all exit 1
AC6  cargo build -p signal → exit 0; cargo test -p signal -j2 --no-fail-fast → 214 passed, 1 failed (see disclosure);
     cargo clippy -p signal --all-targets → exit 0 with exactly the baseline warning set (1 foreign warning,
     apps/signal/src/rtc/signaling/auth.rs:167 manual_contains — untouched by this ticket, disclosed not waived);
     cargo fmt -p signal -- --check → exit 0 (in-slice endpoint.rs drift fixed by fmt; foreign files untouched)
```

Disclosure — the 1 failing test is pre-existing foreign red, not this ticket's: `rtc_interim_deny::scan_scope_covers_adr_roots`
flags (a) `apps/signal/src/rtc/signaling/jetstream_lifecycle.rs:80` `NATS_TLS_CA` — present verbatim at HEAD
(`git show HEAD:...jetstream_lifecycle.rs` line 80, landed in `efcef407` without an allowlist update), and
(b) untracked foreign `apps/signal/.env` (mtime 2026-11-04 17:52, before this lane). This ticket's diff touches
neither. It is recorded here with file:line attribution per the TKT-248c precedent and is not counted against AC6's
baseline-equality bar; the owning lane must clear it.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | backend-dev (implementer lane) | Implementation: `(String, String)` tenant-first rekey + `room_tenants` removal + 2 pinned tests; per-AC evidence in Verification | All 7 ACs ticked on executed evidence (AC6 on baseline-equality with the foreign `rtc_interim_deny` red disclosed); `cargo build` exit 0, `cargo test` 214 passed / 1 pre-existing foreign failure, clippy = baseline (1 foreign warning `auth.rs:167`), fmt exit 0. Status stays `open` — QA/review/close owned by downstream lanes. |
| 2026-11-04 | supervisor (author/cutter) | Cut: ticket filed, no code landed | Status `draft`; QA gates pending (`pending` roster) |
| 2026-11-04 | backend-dev (pass-1 fix lane) | Pass-1 ticket-text fix: B1 scope completion, B2 `room_tenants` removal, B3 AC2 split, B4 named-test bars, B5 re-baseline, AC1 `(String, String)` pin; no code landed | Status stays `draft`; gates run by this lane and recorded below in Verification. Pass-2 re-review supervisor-dispatched. |
| 2026-11-04 | backend-dev | Promotion: dual ACCEPT (technical pass-2 grade A-, lifecycle pass-2 ACCEPT), promotion loop closes 2 of max 10 | Promotion verdict ACCEPT (technical ACCEPT grade A-; lifecycle ACCEPT); Status `draft` -> `open`; README + parent mirror cells flip in this same commit |

## Files touched (TKT-207w)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207w-tenant-room-room-map-key.md | cut (this file) | this commit |
| docs/tickets/README.md | index rows (PM-owned; mirrored in the same pass) | this commit |
| docs/tickets/TKT-207-live-session-connect.md | parent subticket-map rows | this commit |
| apps/signal/src/rtc/room_map.rs | rekey `rooms`/`by_router` to `(String, String)`; `lookup`/`remove_room`/`create_room` gain tenant; `lookup_router` unchanged (reverse-index tenant) | this commit |
| apps/signal/src/rtc/mod.rs | `router_for`/`create_room`/`create_transport` gain tenant | this commit |
| apps/signal/src/rtc/transport.rs | handle gains `tenant_id`; `transports_for_room`/`close_room`/`require_in_room` gain tenant | this commit |
| apps/signal/src/rtc/authorize.rs | `ProducerRegistry` compound value; `Authorizer` threads tenant | this commit |
| apps/signal/src/rtc/signaling/mod.rs | `RoomLifecyclePort` join/leave/peer_count gain tenant; `record_tenant` deleted | this commit |
| apps/signal/src/rtc/signaling/room_lifecycle.rs | join/leave/peer_count gain tenant; `pending_teardowns` + `peer_counts` rekeyed; `TeardownHook` re-signed | this commit |
| apps/signal/src/rtc/signaling/jetstream_lifecycle.rs | trait impl threads tenant; `room_peers`/persistence compound; `room_tenants`/`tenant_for`/`record_tenant` deleted | this commit |
| apps/signal/src/rtc/signaling/endpoint.rs | four handlers gain tenant; `room_tenants` field + write sites + grace-hook lookup deleted | this commit |
| apps/signal/src/rtc/signaling/offer_answer.rs, apps/signal/src/rtc/signaling/ice.rs | outer maps keyed `(tenant, room)`; methods gain tenant | this commit |
| apps/signal/tests/rtc_room_lifecycle.rs | pinned tests `two_tenants_same_room_id_two_rooms`, `tenant_a_teardown_does_not_revoke_tenant_b_same_room` | this commit |

## Risks / open questions

- **Intra-tenant squatting is a known residual, not eliminated.** Within one tenant a principal can pre-create a room id another principal of the same tenant later uses. Bounded by the tenant's own user set; the standing check already authorizes within the tenant; a tenant needing non-squat-able room ids enforces server-issued ids itself. Recorded in D1, not re-decided here.
- **The inventory completeness rests on the group's probe.** `rg -n 'room_id' apps/signal/src/rtc/ --glob '!**/tests/**'` run against D1's Group-1 list is the cross-check; a hit off the list is an unnamed tenant-blind surface and blocks close. Pass-1 widening: the probe now explicitly includes `transport.rs`, `authorize.rs` (`ProducerRegistry`), `signaling/mod.rs` (`RoomLifecyclePort`), `room_lifecycle.rs` (`pending_teardowns`, `peer_counts`), `jetstream_lifecycle.rs` (`room_peers`, persistence), and `endpoint.rs` (`room_tenants`, `PeerTransports`) — every hit on those files is accounted for in Scope (in, removed, or Group-2-exact-key with reasoning). An implementer finding a further `room_id`-alone reader during the sweep must name it in this section before close, not silently rekey or silently skip it.
