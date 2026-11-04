<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207w — Signal's room map keyed by `(tenant, room_id)`

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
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

## Scope

- In scope:
  - The room map key: `HashMap<(TenantId, RoomId), RoomRoute>` (or the equivalent tuple key) — plus the `by_router` reverse index (`room_map.rs:143`), `lookup` (`:200`) and `remove_room` (`:269`) gaining the tenant.
  - The `Rtc` accessors: `router_for`, `create_room` (gains the tenant — `create_room(&self, tenant: &str, room_id: &str)`), `create_transport` (`mod.rs:233/:242/:266`).
  - The whole Group-1 path: room-lifecycle room-keyed readers (`peer_count`, `room_peer_count` — `room_lifecycle.rs:157/:197`), the TURN revocation record (`turn_revoke.rs:23/:50/:60/:74` — tombstone set gains the tenant, because a global bare-room tombstone would recreate the squat at the revocation layer), the offer/answer store's outer map (`offer_answer.rs:36/:82`), the ICE store's outer map (`ice.rs:69/:159`), and the publish/consume authorization gate (`authorize.rs:248/:268/:283/:319`).
  - The six room-id-only handlers gaining the tenant: `handle_client_message`, `handle_offer`, `handle_answer`, `handle_ice`, `handle_leave`, `dispose_peer` (`endpoint.rs`); the create-or-get join (`room_lifecycle.rs:86-97`) scoped to `(tenant, room)` — a duplicate join inside one tenant returns that tenant's `router_id`. `PeerIdentity` gains the verified ticket's tenant so handlers receive it.
  - Rust tests: same room id in two tenants → two distinct rooms; tenant B's ticket for a tenant-A room id never reaches A's room; tenant-A teardown of `(A, R)` does not revoke tenant B's same-named room.
- Out of scope / non-goals:
  - Ticket minting, the verifier's claim parsing, key provisioning (TKT-207t/207u), the gateway/app routes (TKT-207x/207y), rotation/multi-pod (row 7), cross-pod `jti` (row 14), unguessable room-id generation, and the handshake `Origin` allowlist (row 15, existing boundary).
  - Group-2 peer-scoped entries (the `(room_id, peer_id)` peer-count map, per-peer transport map, peer-scoped store entries) — no tenant needed: the peer handle is fresh per mint, opaque and unguessable, bound to one ticket and one socket, so it is a routing key, not an identity (D1's Group-2 reasoning). The OUTER room-id component of the two peer-scoped stores still gains the tenant (it is on the Group-1 list via the room-id-alone readers).
  - First-joiner tenancy establishment — explicitly forbidden (the withdrawn rule; a pre-creator must not be able to pin a room id's tenancy).
- Boundary statements:
  - Ticket claims — TKT-207w consumes the verified ticket's `tenant` claim (the landed `TicketClaims` shape carries it; the claim's production is TKT-207t's). Signal never derives the tenant from the request, the socket, or the peer handle — the tenant comes only from the Core-signed claim.
  - `PeerIdentity` — this ticket owns adding the verified tenant to it (populated by `connect_middleware` after `validate_ticket`); the middleware's ticket-validation order is existing code, consumed and unchanged.
  - Room tenancy — the key's tenant IS the room's tenancy (not a separate fact, not established by any joiner); no code path may write "room R belongs to tenant X" outside the key.
  - TURN revocation record — in this ticket's scope (Deferred row 10 includes it): tombstone/read surfaces gain the `(tenant, room_id)` key alongside the room map, with the same no-first-joiner rule.

## Implementation details

- Key shape (pinned): `(tenant, room_id)` — the tenant first, the room id second; `room_map.rs`'s `rooms` becomes `Mutex<HashMap<(String, String), RoomRoute>>` (or a `(TenantId, RoomId)` tuple key — the implementer picks the tuple type; the order is pinned). `by_router` becomes `Mutex<HashMap<RouterId, (TenantId, RoomId)>>`.
- Signature shape (pinned): `create_room(&self, tenant: &str, room_id: &str)`; `router_for(&self, tenant: &str, room_id: &str)`; `create_transport(&self, tenant: &str, room_id: &str)`; `lookup(&self, tenant: &str, room_id: &str)`; `remove_room(&self, tenant: &str, room_id: &str)`; `tombstone(&self, tenant: &str, room_id: &str)` on the revocation record.
- Handler threading (pinned): the six handlers take the tenant from `PeerIdentity.tenant` (populated from the verified ticket at connect); `dispose_peer`'s tombstone write uses that same `(tenant, room_id)`.
- Tenant source (pinned): `PeerIdentity.tenant` = the verified `TicketClaims.tenant` (Core-attested) — never the query string, never `?room=`, never the socket's own state.
- Create-or-get (pinned): `join` calls `create_room(tenant, room_id)` and falls back to `router_for(tenant, room_id)` on `AlreadyExists` — the existing fallback, now tenant-scoped.
- No-first-joiner (pinned): no code path records or checks "first admitted ticket's tenant" for a room; tenancy is the key, established by construction, never by admission order.

## Reproduction

**Steps to reproduce**

1. Mint a ticket for `(tenant A, room R)` and join; the room map holds `R → Router` with no tenant in the key (`rg -n 'HashMap<RoomId' apps/signal/src/rtc/room_map.rs` shows the bare key).
2. Present a ticket for `(tenant B, room R)` (or reason from the code: `create_room(room_id)` takes only a room id, so B's join resolves whatever room holds R).

**Expected:** after this ticket, `(A, R)` and `(B, R)` are two distinct rooms; B's ticket resolves B's key, never A's room.

**Actual:** today a ticket asserting `(tenant A, room id R)` is admitted into whatever room holds R, because the room id is client-supplied and the key carries no tenant — a cross-tenant room-join hole.

**Reproduces on:** HEAD at cut (2026-11-04).

**The build** — the `(tenant, room_id)` key and the whole Group-1 threading above, with `Refs: TKT-207w` on the landing commit.

## Plan

1. Re-key the room map + reverse index + lookup/remove; thread the tenant through the `Rtc` accessors and Group-1 surfaces; add the tenant to the TURN revocation record.
2. Thread `PeerIdentity.tenant` from the verified claims through the six handlers and the create-or-get join; pin no-first-joiner (no tenancy-establishment write anywhere).
3. Rust tests: two-tenant same-room-id distinctness; teardown isolation; duplicate-join same `router_id` within one tenant.
4. QA gate (owner: testing + QA agents + team lead): `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings`, `cargo fmt -p signal -- --check` (Rust gate per TKT-207's carried constraint), and the team-lead code review (seven criteria, `A` floor, grade + per-criterion findings in `## Audit`).
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | **Cut as TKT-207w under TKT-207: ADR-022b Deferred row 10 (room map keyed by `(tenant, room_id)`).** | Without the binding, a Core-minted ticket asserting `(A, R)` is admitted into whatever room holds `R` — the mint authority is only half a fix while the room state stays tenant-blind. The Group-1 list is D1's measured list, so the carrier cannot omit a tenant-blind surface. Lettered child per the family convention. | Number it 312 (rejected: the family's children are lettered) / map-only keying without the TURN record (rejected: row 10 includes the revocation record, and a global bare-room tombstone recreates the squat at the revocation layer) |

## Acceptance criteria

- [ ] **AC1** — The room-map key carries the tenant. Pass bar: `rg -n 'HashMap<\(String, String\)|HashMap<\(TenantId, RoomId\)' apps/signal/src/rtc/room_map.rs` → exit 0 (a tuple key, tenant first).
- [ ] **AC2** — No room-id-alone accessors remain. Pass bar: `rg -n 'pub async fn (create_room|router_for|create_transport)\(&self, room_id' apps/signal/src/rtc/` → exit 1 (every accessor takes the tenant).
- [ ] **AC3** — Two tenants, same room id, two rooms. Pass bar: `cargo test -p signal` → exit 0; the two-tenant test asserts distinct `router_id`s.
- [ ] **AC4** — Teardown isolation. Pass bar: `cargo test -p signal` → exit 0; the teardown test asserts tenant A's `(A, R)` teardown does not revoke tenant B's same-named room.
- [ ] **AC5** — No first-joiner write exists. Pass bar: `rg -n -i 'first.*tenant|tenancy.*established|room_tenant' apps/signal/src/` → exit 1 (nothing establishes tenancy by admission).
- [ ] **AC6** — Gate: `cargo build -p signal` + `cargo test -p signal` + `cargo clippy -p signal --all-targets -- -D warnings` + `cargo fmt -p signal -- --check` all exit 0 (foreign reds disclosed with file:line attribution per the TKT-248c precedent, never waived silently).

## AC waivers

## Verification

Cut-time baseline (2026-11-04), run by the cutter:

```
rg -n 'HashMap<RoomId' apps/signal/src/rtc/room_map.rs → matches (bare room-id key, as expected)
rg -n 'pub async fn create_room\(&self, room_id' apps/signal/src/rtc/mod.rs → matches (tenant-blind accessor, as expected)
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | supervisor (author/cutter) | Cut: ticket filed, no code landed | Status `draft`; QA gates pending (`pending` roster) |

## Files touched (TKT-207w)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207w-tenant-room-room-map-key.md | cut (this file) | this commit |
| docs/tickets/README.md | index rows (PM-owned; mirrored in the same pass) | this commit |
| docs/tickets/TKT-207-live-session-connect.md | parent subticket-map rows | this commit |

## Risks / open questions

- **Intra-tenant squatting is a known residual, not eliminated.** Within one tenant a principal can pre-create a room id another principal of the same tenant later uses. Bounded by the tenant's own user set; the standing check already authorizes within the tenant; a tenant needing non-squat-able room ids enforces server-issued ids itself. Recorded in D1, not re-decided here.
- **The inventory completeness rests on the group's probe.** `rg -n 'room_id' apps/signal/src/rtc/ --glob '!**/tests/**'` run against D1's Group-1 list is the cross-check; a hit off the list is an unnamed tenant-blind surface and blocks close.
