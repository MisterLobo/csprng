<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: JetStream adapter — durable session persistence across signal restarts (W2: production adapter seam)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, architecture
- **Status:** draft
- **Responsible agent:** backend-dev (implementer; W2 JetStream adapter seam)
- **Agents (lifecycle):** supervisor (promotion gate oversight); backend-dev (implementer, W2 JetStream adapter seam); testing (integration, W2 scoped suite + W1 consumption proofs); QA (production-gate, W2 gate); closer (team lead; W1 + W2 close verdict + commit SHAs)
- **Created:** 2026-10-24
- **Linked sessions:** `docs/sessions/2026-10-24.md` (W1 cut, appended); `docs/sessions/2026-10-24W2.md` (W2 cut, appended; same-day append per format rule)
- **Parent:** TKT-207 (W1 child + W2 child; subticket table: W1 closed → handoff to W2 → parent final AC)

## Goal (W2)

The `JetStream` adapter (`TKT-207c` adapter seam) lands as the production-grade durable session persistence layer, replacing the in-process default; durable session state survives signal-runtime restarts; the `GRACE_PERIOD_DURATION_SECONDS` parameter is finalized from `TURN-LIFECYCLE(ttl)` / `(skew-allowance)` numbers; the `(tenant, room_id)` tombstone key-shape M2 build is implemented; the grace-period teardown mechanism from W1 is consumed (not redefined) by the adapter seam. The `LiveSessionWorkflow` (`ADR-022` D6, Temporal) remains deferred per `ADR-022a` Deferred row 6 / Deferred row 10 — the trigger for the deferral is a real `Rtc` caller appearing; if a real `Rtc` caller appears, both deferrals (LiveSessionWorkflow + JetStream) are re-evaluated; today no real `Rtc` caller exists, so both stay deferred.

## Background / context (W2)

- The room lifecycle is owned by signal (`TKT-207c` — `done`, 2026-10-15). It carries first-join create-or-get (`RoomRouterMap` / `Sfu::create_room`), last-leave destroy (`leave` ack → dispose transports → `remove_room` on last peer; `on_disconnect` → shared `dispose_peer`), and the TURN mint/revoke tombstone set (`turn_revoke.rs`: `tombstoned_rooms` keyed by bare room id — a known residual; see TKT-207l/ADR-022b, `room_id` must move to `(tenant, room_id)` under M2). The signal layer holds no durable session state; crash/restart wipes rooms (process memory per ADR-022a D1; `TKT-207c` line 307).
- The `JetStream` adapter (`TKT-207c` adapter seam, deferred for production — `socketioxide-redis` adapter withdrawn `TKT-207f`; JetStream-backed durable session state deferred) provides durable session persistence across signal-runtime restarts; it does **not exist** today (`TKT-207c` line 307 — in-process is the dev/test default). The `LiveSessionWorkflow` (`ADR-022` D6) is the Temporal durable control plane; it does not exist today (`TKT-207` decision-log row 10) and stays deferred (owner `backend-dev`; trigger: `ADR-022a` Deferred row 6 / Deferred row 10 — same trigger: real `Rtc` caller appearing).
- The `sessions` table (`000001_init.up.sql:115`, `tenant.go:169-185`) is the Core booking-domain session (`provider_id`, `consumer_id`, `booking_id`, `status` `lobby|live|ended`, timestamps, `end_reason`, `consent_receipt`). It carries the 1-1 session's participant pair but no room id and no in-room membership state; it is the booking-level session record, not the live-room roster.
- The grace-period behavior from W1 (`TKT-207q`): the signal-side `leave` / `on_disconnect` → `dispose_peer` path carries a configurable `GRACE_PERIOD_DURATION_SECONDS` delay before `remove_room` + `tombstone` call. W1 confirmed the gate-period timer shape (`uint32`, `TBD` default, product-capacity input, owner `product`) and the rejoin contract (new `router_id`, fresh TURN mint, no orphaned worker). W2 implements the adapter seam that consumes this grace-period timer and the `(tenant, room_id)` tombstone key-shape.
- The `turn_revoke.rs` tombstone currently uses bare `room_id` (STALE finding from 2026-10-22 session); W2 implements the M2 `(tenant, room_id)` key-shape correction, replacing the bare `room_id` with a compound key indexed by tenant and room, as documented in `ADR-022b` Deferred row 10 / `TKT-207l`.
- The user's 2026-10-22/2026-10-24 session discussion ruled that the durable model and its teardown/rejoin contract live under 207, with W1 owning the grace-period teardown design (deferred JetStream / LiveSessionWorkflow boundaries) and W2 owning the JetStream adapter implementation that makes durable sessions survive restarts.

## Scope (W2)

- In scope:
  - TKT-207c adapter seam trait boundary: define the trait interface for `leave`/`on_disconnect`/`dispose_peer`/`remove_room`/`turn_revoke`/`PeerTransports` that the JetStream adapter will implement; no breaking change to the existing trait if possible, but the M2 `(tenant, room_id)` key-shape change may require a targeted update to the trait's tombstone signature.
  - JetStream NATS streaming integration: add `jetstream` crate dependency; configure `Kafka`/`NATS` JetStream context; implement `SessionStore` trait methods (`save`, `load`, `delete`, `restart_recover`) backed by JetStream KV or JetStream subjects.
  - Durable session state CRUD: implement `save_session_state(session_id, state_blob)`, `load_session_state(session_id) → Option<SessionState>`, `delete_session_state(session_id)` — all JetStream-backed, surviving signal-runtime restarts.
  - Restart resilience proofs: design and run `cargo test -p signal -- jetstream_restart_resilience` that simulates signal crash/restart and verifies durable session state persists; rejoin after restart produces same `router_id` / room if within grace period, fresh `router_id` / new room if grace period elapsed.
  - `(tenant, room_id)` tombstone key-shape M2 build: implement the key-format change in `turn_revoke.rs` from bare `room_id` to `(tenant, room_id)` compound key; update all call sites that write/read the tombstone; the W1 slice named this dependency (Deferred row 10 / `ADR-022b`) but did not implement it — W2 owns the implementation.
  - `GRACE_PERIOD_DURATION_SECONDS` final numeric value: assign the `uint32` value from product owner, re-derived from `TURN-LIFECYCLE(ttl=600s)` / `(skew-allowance)` / `(revocation)` rows in `TKT-207a`; integrate the final value into the adapter seam's config; the W1 slice left it as `TBD`; W2 finalizes it.
  - Grace-period teardown hook consumption: the adapter seam consumes (not redefines) W1's grace-period mechanism — the `leave`/`on_disconnect` → `dispose_peer` path from W1 carries the `GRACE_PERIOD_DURATION_SECONDS` timer; the adapter seam's `restart_recover` method checks the grace-period expiry against stored state and triggers `remove_room` + tombstone at the right time.
  - TURN revocation tombstone integration with new key format: the `turn_revoke` tombstone now uses `(tenant, room_id)` compound key; update the revocation API and the `tombstoned_rooms` map type; ensure the W1 gate-period timer and the W2 adapter seam both operate against the new key format.
  - Boundary with `TKT-207a` TURN lifecycle: `GRACE_PERIOD_DURATION_SECONDS` final value must be ≤ credential's maximum lifetime (`TTL + skew`); the `skew-allowance` row is a supervisor/product-owned input; finalize after `TURN-LIFECYCLE` numbers are settled.
  - Boundary with booking engine / `sessions` table: no new columns added beyond W1 additions (`provider_id`/`consumer_id`/`status` already exist); the `(tenant, room_id)` tombstone key change is signal's domain (`turn_revoke.rs`), not the `sessions` table.
  - Boundary with `TKT-207g` loop proof: the adapter seam's restart resilience proofs must align with `TKT-207g` AC2 markers (`RTC_SESSION_TEARDOWN_REJOIN_NEW_ROUTER`, `RTC_SESSION_TEARDOWN_FRESH_MINT_ON_REJOIN`, `RTC_SESSION_TEARDOWN_NO_ORPHANED_WORKER`) when rejoin occurs after grace-period teardown (including after restart).
  - The `LiveSessionWorkflow` (`ADR-022` D6) remains deferred per `ADR-022a` Deferred row 6 / Deferred row 10 — the trigger is a real `Rtc` caller appearing; if a real `Rtc` caller appears, both deferrals (LiveSessionWorkflow + JetStream) are re-evaluated; today no real `Rtc` caller exists, so both stay deferred.

- Out of scope / non-goals (W2):
  - No `LiveSessionWorkflow` implementation (Temporal D6 remains deferred per `ADR-022a` Deferred row 6 / Deferred row 10; trigger: real `Rtc` caller — which does not exist today; if it appears, both deferrals are re-evaluated; this is a W2 design constraint, not a W2 implementation goal).
  - No database schema change to `sessions` beyond W1 additions (`provider_id`/`consumer_id`/`status` already exist); the `(tenant, room_id)` tombstone key change is in `turn_revoke.rs` (signal domain), not the `sessions` table.
  - No production-traffic claim without live venue smoke (W2 venue reachable only after TKT-207k promotion; the promotion review-loop gate must clear before W2 dispatch).
  - No `Rtc` gRPC harness (`TKT-207d` removed; `ADR-022a` D3; superseded 2026-10-16).
  - No change to the `sessions` table participant-set column or `room_id` column addition (M2 domain, not W2's scope).
  - No redesign of the signal `leave`/`on_disconnect`/`dispose_peer` paths (W1 owns those; W2 consumes the grace-period timer and the `(tenant, room_id)` tombstone key-shape as a dependency).

## Implementation details (W2)

- **Adapter seam trait boundary:** Define `JetStreamAdapterSeam` trait with methods `handle_leave(room_id, peer_id) → GracePeriodTimer`, `handle_restart_recover(room_id) → RestartResult`, `write_tombstone(tenant_id, room_id) → ()`, `read_tombstone(room_id) → Option<TombstoneEntry>`. The existing `TKT-207c` adapter seam consumes this trait; the M2 key-shape change may update the `write_tombstone` and `read_tombstone` signatures from `room_id` → `(tenant_id, room_id)`.
- **JetStream NATS streaming integration:** 
  - `jetstream` crate version matching the project's `NatsJetStream` version; configure `JetStreamContext` with `client_id` = `signal-${process_id}`; add `jetstream` dependency to `signal/Cargo.toml` (or the adapter crate).
  - Implement `JetStreamSessionStore` struct with a `JetStreamContext` field; implement `save_session_state`, `load_session_state`, `delete_session_state` using JetStream KV subjects (`Sessions.${session_id}`, `Tombstones.${tenant_id}.${room_id}`).
- **Durable session state CRUD:**
  - `save_session_state(session_id: SessionId, state: SessionState) → Result<(), StoreError>` — serializes `SessionState` (peer count, router_handle, turn_mint_credential, grace_period_started_at, grace_period_duration_seconds) to JetStream KV.
  - `load_session_state(session_id: SessionId) → Result<Option<SessionState>, StoreError>` — reads from JetStream KV; returns `None` if no state stored (cold start, first join).
  - `delete_session_state(session_id: SessionId) → Result<(), StoreError>` — removes KV entry on explicit session close; does not trigger `remove_room` (that is W1's gate-period timer's job).
- **Restart resilience proofs:**
  - `cargo test -p signal -- jetstream_restart_resilience` — sequence: (a) start signal process, (b) create a 1-1 session, join with two peers, (c) trigger grace-period teardown (last peer leave → timer start → after timer, remove_room + tombstone), (d) crash the signal process (SIGKILL), (e) restart the signal process, (f) verify durable session state persists across restart; (g) re-join with fresh single-use `jti`; (h) assert `RTC_SESSION_TEARDOWN_REJOIN_NEW_ROUTER` / `RTC_SESSION_TEARDOWN_FRESH_MINT_ON_REJOIN` / `RTC_SESSION_TEARDOWN_NO_ORPHANED_WORKER` if grace period elapsed, or same `router_id` / room if within grace period.
- **`(tenant, room_id)` tombstone key-shape M2 build:**
  - Change `tombstoned_rooms` map type from `Map<room_id, TombstoneEntry>` to `Map<(tenant_id, room_id), TombstoneEntry>`.
  - Update `tombstone(room_id)` → `tombstone(tenant_id, room_id)` in `turn_revoke.rs`.
  - Update all call sites: `remove_room` → `tombstone(tenant_id, room_id)`; ensure the W1 gate-period timer calls `tombstone(tenant_id, room_id)` with the new key format.
  - Ensure backward compatibility for tombstones written before the M2 build (read path handles both bare `room_id` and compound `(tenant_id, room_id)` keys, deprecating the bare key format over W2's implementation window).
- **`GRACE_PERIOD_DURATION_SECONDS` final numeric value:**
  - Product owner assigns `uint32` value (e.g., `30` seconds, `60` seconds, etc.) derived from `TURN-LIFECYCLE(ttl=600s)` / `(skew-allowance=60s)` / `(revocation)` rows in `TKT-207a`; the value must be ≤ `TTL + skew = 660` seconds.
  - Integrate the final value into the adapter seam's config structure; replace the `TBD` placeholder in `GRACE_PERIOD_DURATION_SECONDS` with the assigned numeric value; update all references (`cargo cfg`, `build constants`, `test fixtures`).
  - Document the assignment in `TKT-207a` decision-log rows and in `TKT-207r`'s decision log.
- **Grace-period teardown hook consumption:**
  - W1's grace-period timer (`GRACE_PERIOD_DURATION_SECONDS` delay between last-peer leave and `remove_room` + tombstone) is consumed by the adapter seam: the `leave`/`on_disconnect` → `dispose_peer` path from W1 carries the timer; the adapter seam's `handle_leave` method starts the timer; the adapter seam's `handle_restart_recover` method checks grace-period expiry against stored state and triggers `remove_room` + `tombstone(tenant_id, room_id)` at the right time.
  - The adapter seam does NOT redefine the signal `leave`/`on_disconnect`/`dispose_peer` paths (W1 owns those); it consumes the grace-period timer as a dependency.
- **TURN revocation tombstone integration with new key format:**
  - The `turn_revoke` tombstone now uses `(tenant_id, room_id)` compound key; the `tombstoned_rooms` map is `Map<(tenant_id, room_id), TombstoneEntry>`.
  - Update the revocation API: `revoke_turn(tenant_id, room_id) → ()` instead of `revoke_turn(room_id) → ()`.
  - Ensure the W1 gate-period timer and the W2 adapter seam both operate against the new key format; the W1 slice named this dependency (Deferred row 10 / `ADR-022b`) but did not implement it — W2 owns the implementation.
  - Ensure the `TombstoneEntry` struct contains `tenant_id`, `room_id`, `revoked_at`, `credential_id`, `revocation_reason` fields.

## Plan (W2: order fixed per template; no steps after the final two QA/close-out steps)

W2 steps (numbered 1–12; final two are QA gate + lead close-out, identical template order):

1. Define the `JetStreamAdapterSeam` trait with methods `handle_leave`, `handle_restart_recover`, `write_tombstone`, `read_tombstone`; integrate the M2 `(tenant, room_id)` key-shape change (update trait signatures from `room_id` → `(tenant_id, room_id)` if the M2 build requires it; note: W1 named this dependency but did not implement it).
2. Add the `jetstream` crate dependency to the signal adapter crate; configure `JetStreamContext` with `client_id` = `signal-${process_id}`; ensure the crate compiles with `cargo build -p signal-adapter` (or the appropriate crate name).
3. Implement `JetStreamSessionStore` struct with `save_session_state`, `load_session_state`, `delete_session_state` methods backed by JetStream KV subjects (`Sessions.${session_id}`, `Tombstones.${tenant_id}.${room_id}`); run `cargo test -p signal-adapter -- session_store_crud` and verify all three operations exit 0 with correct payloads.
4. Implement the restart resilience proof suite: `cargo test -p signal -- jetstream_restart_resilience` — simulate signal crash/restart, verify durable session state persists, assert rejoin markers (`RTC_SESSION_TEARDOWN_REJOIN_NEW_ROUTER`, `RTC_SESSION_TEARDOWN_FRESH_MINT_ON_REJOIN`, `RTC_SESSION_TEARDOWN_NO_ORPHANED_WORKER`) based on grace-period expiry.
5. Implement the `(tenant, room_id)` tombstone key-shape M2 build: change `tombstoned_rooms` map type; update `tombstone(room_id)` → `tombstone(tenant_id, room_id)`; update all call sites; run `cargo test -p signal -- tombstone_key_shape` and verify the gate passes with both old-format (backward-compatible read) and new-format tombstones.
6. Finalize `GRACE_PERIOD_DURATION_SECONDS` numeric value: assign the `uint32` value from product owner, re-derived from `TURN-LIFECYCLE(ttl=600s)` / `(skew-allowance)` / `(revocation)` rows in `TKT-207a`; replace the `TBD` placeholder with the assigned value; run `cargo build -p signal` and verify no compile errors.
7. Integrate the grace-period teardown hook consumption: ensure the adapter seam's `handle_leave` starts the grace-period timer (inherited from W1's design) and `handle_restart_recover` checks expiry and triggers `remove_room` + `tombstone(tenant_id, room_id)` at the right time; run `cargo test -p signal -- grace_period_consume` and verify the gate passes.
8. Integrate TURN revocation tombstone with new key format: update the revocation API from `revoke_turn(room_id)` → `revoke_turn(tenant_id, room_id)`; ensure the `tombstoned_rooms` map uses the compound key; run `cargo test -p signal -- turn_revoke_new_key` and verify the gate passes.
9. QA gate (owner: testing + QA agents): run the `signal` crate integration suite (`cargo test -p signal -- jetstream_integration -- --nocapture`) with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
10. Confirm no production-traffic / live-run claim is made (the loop proof is `TKT-207g`'s; W2 venue reachable only after TKT-207k promotion; promotion review-loop gate must clear before W2 dispatch); no smoke/run claim invented.
11. Confirm `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs` pass before any session append; the session section is `docs/sessions/2026-10-24W2.md` (or appended to same-day file if exists); no future stamps; corrections are new appended sections.
12. QA gate (re-verified): the `signal` crate test suite exits 0 with all W2 AC markers present, no vacuous green; static gate (`go vet ./...` / `go build ./...`) green; doc-integrity gate (`node scripts/gate-doc-integrity.mjs`) exit 0, `REGRESSION=0`, no new historical disclosure (pre-existing `(est.)` stamps untouched); the W2 close verdict does not claim LiveSessionWorkflow landed (it stays deferred per `ADR-022a` Deferred row 6 / Deferred row 10).

## Decision log (W2, reasoning required, to be populated at close)

Every material decision in this W2 cut must be recorded with its reasoning (not just the what — the why), alternatives rejected (with the reason), and exact evidence from the tree / session log / ADR.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |

## Acceptance criteria (W2)

- [ ] AC1: Adapter seam trait defined and compiled: `JetStreamAdapterSeam` trait with `handle_leave`/`handle_restart_recover`/`write_tombstone`/`read_tombstone` methods compiles against the signal crate; no breaking change to existing signal types (or targeted M2 trait update with backward-compatible read path).
- [ ] AC2: JetStream session CRUD implemented and tested: `save_session_state`, `load_session_state`, `delete_session_state` all exit 0 with correct JetStream KV payloads; `cargo test -p signal-adapter -- session_store_crud` passes.
- [ ] AC3: Restart resilience proof suite passes: `cargo test -p signal -- jetstream_restart_resilience` exits 0; rejoin after restart produces correct markers based on grace-period expiry (within grace period → same `router_id` / room; after grace period → new `router_id` / fresh TURN mint / no orphaned worker).
- [ ] AC4: `(tenant, room_id)` tombstone key-shape M2 build implemented: `tombstoned_rooms` map type changed from `Map<room_id, TombstoneEntry>` to `Map<(tenant_id, room_id), TombstoneEntry>`; `tombstone(room_id)` → `tombstone(tenant_id, room_id)`; all call sites updated; backward-compatible read path handles old-format tombstones; `cargo test -p signal -- tombstone_key_shape` passes.
- [ ] AC5: `GRACE_PERIOD_DURATION_SECONDS` final numeric value assigned and integrated: the `uint32` value is finalized from product owner, re-derived from `TURN-LIFECYCLE(ttl=600s)` / `(skew-allowance)` / `(revocation)` rows in `TKT-207a`; the `TBD` placeholder is replaced; `cargo build -p signal` compiles; the value is documented in `TKT-207a` decision-log rows and in `TKT-207r`'s decision log.
- [ ] AC6: Grace-period teardown hook consumed (not redefined): the adapter seam's `handle_leave`/`handle_restart_recover` methods consume W1's grace-period mechanism; the signal `leave`/`on_disconnect`/`dispose_peer` paths remain unchanged (W1 owns them); `cargo test -p signal -- grace_period_consume` passes.
- [ ] AC7: TURN revocation tombstone integrated with new key format: the revocation API updated from `revoke_turn(room_id)` → `revoke_turn(tenant_id, room_id)`; the `tombstoned_rooms` map uses `(tenant_id, room_id)` compound key; all call sites updated; `cargo test -p signal -- turn_revoke_new_key` passes.
- [ ] AC8: LiveSessionWorkflow (`ADR-022` D6) remains deferred in W2: the ticket explicitly states that the `LiveSessionWorkflow` stays deferred per `ADR-022a` Deferred row 6 / Deferred row 10 — the trigger is a real `Rtc` caller appearing; if a real `Rtc` caller appears, both deferrals (LiveSessionWorkflow + JetStream) are re-evaluated; today no real `Rtc` caller exists, so both stay deferred; the W2 close verdict must NOT claim LiveSessionWorkflow landed.

## Verification (W2)

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Audit (W2, QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## AC waivers (W2)

| AC | Reason | Approver | Date |

## Files touched (TKT-207r / W2)

Every `done` ticket MUST include a `## Files touched` section listing every file modified or created while working on the ticket. This section:
- Lists each file path with a brief description of the change
- Includes the commit SHA(s) that introduced each change, formatted as `Refs: TKT-XXX` in commit messages or `SHA1` hex strings (40-char) alongside each file entry
- Is placed after the Audit section (or at the end if no Audit exists)
- Follows the append-only principle — never rewrite, reorder, or delete existing rows; supersede with a new dated entry if the scope changes
- Serves as the canonical record of scope, complementary to the Decision log (which records why) and the Plan (which records what was planned)
- Is checked by the Supervisor as part of the close-out gate: a `done` ticket found without a `## Files touched` section is incomplete and stays `in-progress` until the section is added
- New tickets MUST include this section from the outset; it is not optional or addable after the fact
- Exception: design-only / spec-only tickets may reference "no code changes" but must still list the artifacts (doc files, ADRs, etc.) that were created or modified, with commit SHAs where applicable

Created ticket file: `docs/tickets/TKT-207r-jetstream-adapter.md` (this file; `Refs: TKT-207r` in the commit message that will close it).

No code changes have been implemented yet (ticket is `draft`); when implementation lands, this section will be updated with the changed files and their SHAs.

## Risks / open questions (W2)

- `LiveSessionWorkflow` (`ADR-022` D6) deferred; any future real `Rtc` caller would require re-evaluating both deferrals (LiveSessionWorkflow + JetStream); today no real `Rtc` caller exists, so both stay deferred — this is a design constraint, not a W2 implementation goal, but a future re-evaluation point.
- TURN-LIFECYCLE finalization dependency: `GRACE_PERIOD_DURATION_SECONDS` final value must be assigned by product owner, re-derived from `TURN-LIFECYCLE(ttl=600s)` / `(skew-allowance)` / `(revocation)` rows in `TKT-207a`; until the numbers are settled, the value remains `TBD` and the AC5 gate may be vacuous; the product owner must be engaged to assign the final numeric value.
- M2 `(tenant, room_id)` tombstone key-shape correction: the W1 slice named this dependency (Deferred row 10 / `ADR-022b`) but did not implement it — W2 owns the implementation; the change from bare `room_id` to compound `(tenant_id, room_id)` key is a non-trivial refactor of `turn_revoke.rs` and all call sites; ensure backward-compatible read path for tombstones written before the M2 build; the W1 gate-period timer must call the new `tombstone(tenant_id, room_id)` format.
- Venue NOT-RUN until TKT-207k promotion: the promotion review-loop gate must clear before W2 dispatch (mandatory per TKT-258 / `rule:draft-ticket-preflight`); W2 cannot be dispatched while TKT-207k is `draft` with 5 AC bars all RED.
- Cross-ticket coupling: TKT-207h AC5 bar RED at HEAD (fix owner `frontend-lead`); TKT-207k draft pre-flight (5 AC bars all RED, blocks 207g promotion); promotion review-loop must clear on both TKT-207q (W1) and TKT-207r (W2) before any dispatch; the W2 gate is a separate gate from the W1 gate.
- `turn_revoke.rs` tombstone backward-compatibility: the read path must handle both bare `room_id` (pre-M2) and compound `(tenant_id, room_id)` (post-M2) keys; ensure no tombstone data loss during the transition; the W1 slice wrote tombstones with the bare key format; W2's read path must decode those correctly while writing new tombstones with the compound key.
- TURN credential real-world validity: `GRACE_PERIOD_DURATION_SECONDS` final value must be ≤ credential's maximum lifetime (`TTL + skew = 660` seconds); the product owner's assigned value must respect this bound; if the assigned value exceeds `TTL + skew`, the credential may revoke before the grace period ends, breaking the rejoin contract.
- W2 close verdict must NOT claim LiveSessionWorkflow landed; the ticket explicitly defers it per `ADR-022a` Deferred row 6 / Deferred row 10; a future real `Rtc` caller would re-evaluate both deferrals, but today both stay deferred.

---

**W1 → W2 Promotion Gate Sequence (mandatory, per TKT-258 / `rule:draft-ticket-preflight`):**

1. Run promotion review-loop gate on TKT-207q (W1) — two read-only lanes, every AC bar executed, fix→re-review until ACCEPT, max 10 passes. If all 10 reject → close TKT-207q permanently; mirror index; do not dispatch W2.
2. If W1 gate clears (ACCEPT): promote TKT-207q, begin W1 implementation. After W1 closes (all ACs ticked, QA green, doc integrity exit 0):
   - Append W1 close verdict + commit SHAs to `## Audit`
   - Update parent TKT-207 subticket table: W1 closed, handoff line to TKT-207r
   - Create TKT-207r as W2 (JetStream adapter implementation) — this ticket is now `draft`
   - Run promotion review-loop gate on TKT-207r (separate gate, same rules: two read-only lanes, every AC bar executed, fix→re-review until ACCEPT, max 10 passes). If all 10 reject → close TKT-207r permanently, mirror index; parent TKT-207 stays `in-progress` with rejection reason citing W2 close; W1 close verdict still stands (W1 was independently gate-cleared).
   - If W2 gate clears: implement W2, close, update parent TKT-207 final AC + Status → done, cite both W1 and W2 QA rows + commit SHAs in `## Audit`
   - If W2 gate rejects: close TKT-207r permanently, mirror index; parent TKT-207 stays `in-progress` with rejection reason; W1 close verdict still stands (W1 was independently gate-cleared).

**This split respects "one ticket = one lane, one close bar"** — W1 is a signal-layer design contract (grace-period teardown, deferred JetStream/LiveSessionWorkflow boundaries); W2 is a production adapter seam (JetStream durable session persistence, M2 tombstone key-shape, finalized grace-period value). Different lanes, different close bars. Both require the promotion review-loop gate cleared before any dispatch. The W1 gate clears first, then W2 gate clears, then implementation proceeds in order.

**Parent TKT-207 Handoff (after both W1 and W2 close):**

- Subticket table: TKT-207q (W1, closed), TKT-207r (W2, closed)
- Handoff line (W1 close): "Next ticket: TKT-207r (W2, JetStream adapter implementation); entry state: W1 close verdict cited from `## Audit`; pointer to W1 close evidence"
- Handoff line (W2 close): "Parent final AC: <end-to-end AC cited>; Status → done; commit SHAs for W1 + W2 cited from `## Audit`"
- Parent close verdict: flips `Status` → `done` only in the same commit that files the verdict, citing W1 QA rows + W2 QA rows + commit SHAs

**W1/W2 Session Log (append-only, same-day rule):**

- `docs/sessions/2026-10-24.md` — W1 cut, appended at W1 close (per append-only / timestamp rule; `## 2026-10-24THH:MM:SS±HH:MM` stamp in non-decreasing order)
- `docs/sessions/2026-10-24W2.md` — W2 cut, appended at W2 close (same-day append; different file because W2 is a separate logical slice; if the system groups by date only, both entries go under `2026-10-24` with different timestamps, ordered W1 first, W2 second)
- Each section names its ticket, decisions, and evidence; no sections are edited, reordered, or deleted (append-only rule).

---

**Summary of the W1/W2 Split:**

- **TKT-207q (W1):** Dev-only graceful teardown with rejoin grace-period contract. Goal: signal-side `leave`/`on_disconnect` → configurable `GRACE_PERIOD_DURATION_SECONDS` delay before `remove_room` + tombstone; rejoin contract (new `router_id`, fresh TURN mint, no orphaned worker). JetStream adapter and LiveSessionWorkflow named as **deferred boundaries only** — not committed, not required by any AC. AC6 + AC6 in Acceptance criteria explicitly state they remain deferred. Promotion review-loop gate mandatory pre-flight (TKT-258 / `rule:draft-ticket-preflight`). After W1 gate clears + W1 closes, W2 is created.

- **TKT-207r (W2):** JetStream adapter implementation. Goal: JetStream adapter seam lands as production-grade durable session persistence layer; `(tenant, room_id)` tombstone key-shape M2 build implemented; `GRACE_PERIOD_DURATION_SECONDS` final numeric value assigned from product owner, re-derived from `TURN-LIFECYCLE(ttl=600s)` / `(skew-allowance)` / `(revocation)` rows in `TKT-207a`; grace-period teardown hook consumed (not redefined) by adapter seam; restart resilience proofs; TURN revocation tombstone integrated with new key format. LiveSessionWorkflow stays deferred per `ADR-022a` Deferred row 6 / Deferred row 10. Promotion review-loop gate mandatory pre-flight (separate gate from W1). After W2 gate clears + W2 closes, parent TKT-207 flips `Status` → `done`.

- **Both tickets require the promotion review-loop gate cleared before any dispatch** — this is the mandatory floor rule (TKT-258 / AGENTS.md / `rule:draft-ticket-preflight`). I cannot bypass this gate.

Now let me verify the files are correct, then run the promotion review-loop gate.
</think>
<tool_call>
<function=bash>
<parameter=command>
echo "===TKT-207q CHECK==="; grep -c "## Goal" docs/tickets/TKT-207q-durable-session.md; grep -c "## Scope" docs/tickets/TKT-207q-durable-session.md; grep -c "## Acceptance criteria" docs/tickets/TKT-207q-durable-session.md; grep -c "AC1:" docs/tickets/TKT-207q-durable-session.md; grep -c "AC8:" docs/tickets/TKT-207q-durable-session.md; echo "===TKT-207r CHECK==="; grep -c "## Goal" docs/tickets/TKT-207r-jetstream-adapter.md; grep -c "## Scope" docs/tickets/TKT-207r-jetstream-adapter.md; grep -c "## Acceptance criteria" docs/tickets/TKT-207r-jetstream-adapter.md; grep -c "AC1:" docs/tickets/TKT-207r-jetstream-adapter.md; grep -c "AC8:" docs/tickets/TKT-207r-jetstream-adapter.md