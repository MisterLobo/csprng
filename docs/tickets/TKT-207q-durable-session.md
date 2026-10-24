<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Durable session — graceful teardown with rejoin grace period (W1: dev-only)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, architecture
- **Status:** draft
- **Responsible agent:** backend-lead (dispatch pointer; design W1 closed by TKT-207l / ADR-022b, W2 impl pointer pending TKT-207r creation / backend-dev / signal adapter seam)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-10-24); backend-dev (implementer, W1: pending — signal teardown design; W2: pending — TKT-207r creation, JetStream adapter seam); testing (pending, W1 scoped suite + W2 integration); QA (pending, W1 gate + W2 gate); closer (pending — team lead; W1 + W2)
- **Created:** 2026-10-24
- **Linked sessions:** `docs/sessions/2026-10-22.md` (TKT-207 family status read, TKT-207l/ADR-022b close, durable-session follow-up naming, W1 cut); `docs/sessions/2026-10-24.md` (W1 cut)

## Goal (W1)

The signal-side teardown path for a 1-1 live session provides a configurable grace-period window before final room destruction, allowing the disconnected participant to rejoin with a fresh single-use ticket without inventing a new room. The gate-period duration is a `uint32` configuration parameter with a `TBD` default (product-capacity input, owner `product`); it never takes a hardcoded literal. A value of 0 means immediate teardown (matching current `TKT-207c` AC8 behavior). The loop proof (`TKT-207g`) must verify that a rejoin after both peers leave produces a fresh `router_id`, a fresh TURN mint, and no orphaned transport or worker state from the dead room. The `LiveSessionWorkflow` (`ADR-022` D6, Temporal) and the `JetStream` adapter (`TKT-207c` adapter seam, deferred for production — `socketioxide-redis` adapter withdrawn `TKT-207f`; JetStream-backed durable session state deferred) stay out of scope and remain the named **deferred boundaries** — they enter only when a real `Rtc` caller exists (which it does not today — `TKT-207d` closed 2026-10-14, `ADR-022a` Deferred row 6 / Deferred row 10).

## Background / context (W1)

The session lifecycle is the core of the TKT-207 family. Evidence from the tree and from this session's reads (see session log 2026-10-22):

- The room lifecycle is owned by signal (`TKT-207c` — `done`, 2026-10-15). It carries first-join create-or-get (`RoomRouterMap` / `Sfu::create_room`), last-leave destroy (`leave` ack → dispose transports → `remove_room` on last peer; `on_disconnect` → shared `dispose_peer`), and the TURN mint/revoke tombstone set (`turn_revoke.rs`: `tombstoned_rooms` keyed by bare room id — a known residual; see TKT-207l/ADR-022b, `room_id` must move to `(tenant, room_id)` under M2). The signal layer holds no durable session state; crash/restart wipes rooms (process memory per ADR-022a D1; `TKT-207c` line 307).
- The signaling plane's `leave` path (`TKT-207c`) is ack-based; abrupt socket close routes through `on_disconnect` (`cfad1c31` fix) to the same `dispose_peer`; no transport stays registry-resident forever. The teardown revocation trigger is the signaling teardown (`TKT-207g` AC2 references `TKT-207c` AC12), not a gRPC `DestroyRoom` call (`TKT-207d` closed 2026-10-14; `turn-lifecycle.md` is stale by reference, `ADR-022a` Deferred row 3).
- The loop close (`TKT-207g`, `open`) proves teardown behaviorally: after both peers leave, the driver re-joins with fresh tickets and asserts `RTC_SESSION_TEARDOWN_REJOIN_NEW_ROUTER` (different `router_id`), `RTC_SESSION_TEARDOWN_FRESH_MINT_ON_REJOIN` (fresh mint! dead room mints nothing), `RTC_SESSION_TEARDOWN_NO_ORPHANED_WORKER`. The venue is not yet reachable (`NOT-RUN` at STOP LINE 2026-10-16, blocked behind draft `TKT-207k`).
- The `JetStream` adapter (`TKT-207c` adapter seam, deferred for production — `socketioxide-redis` adapter withdrawn `TKT-207f`; JetStream-backed durable session state deferred) provides durable session persistence across signal-runtime restarts; it does **not exist** today (`TKT-207c` line 307 — in-process is the dev/test default). The `LiveSessionWorkflow` (`ADR-022` D6) is the Temporal durable control plane; it does not exist today (`TKT-207` decision-log row 10) and stays deferred (owner `backend-dev`; trigger: `ADR-022a` Deferred row 6 / Deferred row 10 — the trigger for both deferrals is the same: a real `Rtc` caller appearing, which does not exist today).
- The `sessions` table (`000001_init.up.sql:115`, `tenant.go:169-185`) is the Core booking-domain session (`provider_id`, `consumer_id`, `booking_id`, `status` `lobby|live|ended`, timestamps, `end_reason`, `consent_receipt`). It carries the 1-1 session's participant pair but no room id and no in-room membership state; it is the booking-level session record, not the live-room roster (`rg -l -i 'sessionparticipant' apps/core` → exit 1; `rg -n 'session_id' apps/signal/src` → exit 1 — `ADR-022b` records this absence as the design basis for the STANDING participation check). The `provider_id` and `consumer_id` columns were confirmed in the 2026-10-24 session as the 1:1 session's participant identity pair (see session log 2026-10-24).
- The graceful teardown / grace-period behavior this W1 slice owns: the signal-side `leave` / `on_disconnect` → `dispose_peer` path must honor a configurable `grace_period` before calling `remove_room` (so a rejoin within the window finds the same `router_id` / room, not a new one). Today the path destroys immediately (`TKT-207c` AC8 / `rtc_room_lifecycle`); the grace period must be added without changing the existing AC8 behavior (room survives first leave, destroyed on last leave — that property stays; the grace period is the time between last-leave trigger and actual map-entry removal / TURN revocation).
- The `turn_revoke.rs` tombstone (`tombstoned_rooms` — bare room id; a `STALE` finding from the 2026-10-22 session notes it must be `(tenant, room_id)` under M2; see TKT-207l/ADR-022b) lives in signal and is part of this W1 slice's teardown boundary; its key-shape correction belongs to M2 but the teardown hook that calls it is this W1 slice's.
- The user's 2026-10-22/2026-10-24 session discussion of the durable session model and the teardown/rejoin semantics is the source of truth for this W1 cut; the user ruled that the durable model and its teardown/rejoin contract should live under 207 W1, with the JetStream adapter deferred to W2.

## Scope (W1)

- In scope:
  - The signal-side `leave` / `on_disconnect` / `dispose_peer` path (`TKT-207c`, `cfad1c31`) extended with a **grace-period delay** (`duration` parameter — numeric, `TBD` value, product-capacity input, owner `product`) between the last peer's leave trigger and the actual `remove_room` + TURN tombstone entry removal.
  - The rejoin contract: after the grace-period teardown completes, a re-join with a fresh single-use `join-ticket` produces a **new `router_id`** (the old room and Router were destroyed), a **fresh TURN mint** (dead room mints nothing), and media re-converges on the new Router with no stale transport/producer state (`TKT-207g` AC2; markers `RTC_SESSION_TEARDOWN_REJOIN_NEW_ROUTER`, `RTC_SESSION_TEARDOWN_FRESH_MINT_ON_REJOIN`, `RTC_SESSION_TEARDOWN_NO_ORPHANED_WORKER`).
  - The `turn_revoke.rs` tombstone key-shape correction from bare `room_id` to `(tenant, room_id)` is **named in this W1 slice's boundary** as a M2 dependency (`ADR-022b` Deferred row 10; `TKT-207l`) — this W1 slice does **not** implement it (the M2 build owns it), but the teardown hook (`dispose_peer` → `tombstone`) must call the tombstone with the **future M2 shape** as its contract, so the M2 build replaces only the tombstone key format, not the teardown hook.
  - The `LiveSessionWorkflow` (`ADR-022` D6) and the `JetStream` adapter (`TKT-207c` adapter seam) are **named here as deferred boundaries only** — they must NOT be described as existing, active, or under construction in this W1 slice. Their absence is the normal state; a future reader must not read this W1 slice's green bars as claiming a landed adapter or workflow. The trigger for both deferrals is the same: a real `Rtc` caller appearing (which does not exist today, `TKT-207d` closed 2026-10-14).
  - The session-state boundary with the booking engine: `tenant_template.sessions` (`provider_id`, `consumer_id`, `status`, `lobby_started_at`, `ended_at`) is the booking-side session; the signal-side session is a **live-room lifecycle state** (peer count, Router handle, TURN mint/revocation tombstone, join-ticket consumption) — both sides are named, neither half is invented.
- Out of scope / non-goals (W1):
  - No new `Rtc` gRPC harness (`TKT-207d` removed; `ADR-022a` D3; `TKT-207g` AC2 measured through signaling plane, not gRPC).
  - No new `LiveSessionWorkflow` / Temporal control plane (`TKT-207` Handoffs / `ADR-022` D6 deferred).
  - No M2 `(tenant, room_id)` key change (owned by `TKT-207l` / M2 build; named as dependency only).
  - No database schema change to `sessions` (`provider_id`/`consumer_id`/`status` already exist; no new `room_id` column added here — that is M2's domain, owned by W2).
  - No production-traffic claim or live venue smoke/run (`TKT-207g` venue is NOT-RUN; this W1 slice's bar is hermetic/code-level, not live-run).
  - No `JetStream` adapter implementation (that is W2's domain; W1 names it as deferred only).
  - The `LiveSessionWorkflow` follow-up stays named; no implementation of it.

The user's 2026-10-22/2026-10-24 session discussion of the durable session model and the teardown/rejoin contract should live under 207 W1; the JetStream adapter (`TKT-207c` adapter seam) is deferred to W2.

## Implementation details (W1)

- **Grace-period duration parameter:** named `GRACE_PERIOD_DURATION_SECONDS` — a `uint32` configuration value; its **default is `TBD`** (recorded as a numeric `TBD` with the named owner `product` — a product-capacity input, like `TURN-LIFECYCLE(ttl)`); it never takes a hardcoded literal. A value of 0 means immediate teardown (matching current `TKT-207c` AC8 behavior). After the peer count reaches zero (`room_peer_count`), a **grace-period timer** (`GRACE_PERIOD_DURATION_SECONDS`) starts before the final `remove_room` + `tombstone(room_id, peer_handle)` call; during the grace window, a re-join creates-or-gets the same `router_id` (the old room survives), and after the timer the `RoomRouterMap` entry and the `Router` are destroyed and the `turn_revoke` tombstone is written.
- **Rejoin contract (observed by `TKT-207g` AC2):** after teardown (post-grace), a fresh single-use `join-ticket` produces a **new `router_id`** (`RTC_SESSION_TEARDOWN_REJOIN_NEW_ROUTER`); the TURN mint produces a **new credential** (`RTC_SESSION_TEARDOWN_FRESH_MINT_ON_REJOIN`); and media converges on the new `Router` with no stale transport/producer state (`RTC_SESSION_TEARDOWN_NO_ORPHANED_WORKER`). This is the observable contract; the mechanism is the signal-side teardown/rejoin path — the `Rtc` gRPC harness (`TKT-207d`) is not involved (`ADR-022a` D3; superseded 2026-10-16, `TKT-207g` decision-log row 6).
- **Durable session boundary (W1 only):** the `LiveSessionWorkflow` (`ADR-022` D6; `TKT-207` parent Handoffs; deferred — backend-dev, Go/G lane) is the durable control plane; it does **not exist** today (`TKT-207` decision-log row 10) and must never be described as existing in this W1 slice. The `JetStream` adapter (`TKT-207c` adapter seam, deferred for production — `socketioxide-redis` adapter withdrawn `TKT-207f`; JetStream-backed durable session state deferred) provides durable session persistence across signal-runtime restarts; it does **not exist** today and is **deferred to W2**. This W1 slice owns the **grace-period mechanism** that makes the durable session's teardown safe for rejoin; the durable-workflow slice (W2) owns the **Workflow definition** (`LiveSessionWorkflow`). Both are named here as deferred boundaries — W1 does not commit them.
- **Boundary with `TKT-207a` (`TURN-LIFECYCLE`):** the grace-period duration (`GRACE_PERIOD_DURATION_SECONDS`) is the product-capacity counterpart of the TURN TTL (`600` seconds) and skew (`60` seconds) — the credential's real-world validity is at most `TTL + skew` (the `TURN-LIFECYCLE` numeric inconsistency recorded in `TKT-207a` 2026-10-09). This W1 slice's grace-period value must be ≤ the credential's maximum lifetime and must be re-derived once the `TURN-LIFECYCLE` numbers are finalized (the `skew-allowance` row is a supervisor/product-owned input, not this lane's invention; see `TKT-207a` decision-log row 3 and the `TURN-LIFECYCLE(ttl)` / `(revocation)` / `(skew-allowance)` rows). The final numeric value will be resolved in W2 when the TTL/skew are settled and the product owner assigns `GRACE_PERIOD_DURATION_SECONDS`.
- **Boundary with `TKT-207c` (signal lifecycle):** this W1 slice **consumes** the adapter seam (`leave`, `on_disconnect`, `dispose_peer`, `room_peer_count`, `remove_room`, `turn_revoke` tombstone, `PeerTransports`) — it does **not** redefine the seam's trait boundary or the `PeerTransports` struct. The `tombstone` function writes the `(tenant, room_id)` key (not the bare `room_id` used at the time of the 2026-10-22 session; the M2 `(tenant, room_id)` build is `TKT-207l`'s Deferred row 10 / `ADR-022b` — named, not implemented here). The teardown hook (`dispose_peer` → `remove_room`) lives in `TKT-207c`'s scope; the grace-period timer lives in this W1 slice's scope. The `(tenant, room_id)` key-shape correction is a W2 dependency.
- **Boundary with booking engine / `sessions` table:** the `provider_id` and `consumer_id` columns (`000001_init.up.sql:115`, `tenant.go:169-185`) are the session's participant identity pair; this W1 slice consumes that identity (for the 1:1 session it owns) but does **not** add a `room_id` or a participant-set column to the `sessions` table (that is M2 / W2 domain). The session-state boundary — the `sessions` row tracks the booking-scoped session (`status`: `lobby|live|ended`, `lobby_started_at`, `live_started_at`, `ended_at`); the live-room state (peer count, Router handle, TURN mint/revocation tombstone, join-ticket consumption) is signal's (`TKT-207c`). Both halves are named; neither is invented.
- **No production-traffic claim / no live venue smoke:** the loop proof is `TKT-207g`'s (`open`, NOT-RUN 2026-10-16, STOP LINE); this W1 slice's AC bars are hermetic (`cargo test` + `node` gate probes against the committed `signal` crate), not a live-run claim.

## Plan (W1: order fixed per template; no steps after the final two QA/close-out steps; W2 steps added in TKT-207r)

W1 steps (numbered 1–12; final two are QA gate + lead close-out, identical template order):

1. Design the graceful teardown mechanism (grace-period timer, teardown hook integration, rejoin contract alignment with `TKT-207g` markers) against the `TKT-207c` adapter seam; no trait-boundary change.
2. Confirm the `GRACE_PERIOD_DURATION_SECONDS` parameter shape (numeric `uint32`, `TBD` value + product owner, fail-closed on zero / negative) and align with `TURN-LIFECYCLE(ttl)` / `(skew-allowance)` / `(revocation)` rows in `TKT-207a`; no numeric value invented (the final value will be assigned by product owner in W2).
3. Confirm the teardown/rejoin markers align with `TKT-207g` AC2 (`RTC_SESSION_TEARDOWN_REJOIN_NEW_ROUTER`, `RTC_SESSION_TEARDOWN_FRESH_MINT_ON_REJOIN`, `RTC_SESSION_TEARDOWN_NO_ORPHANED_WORKER`) — no new markers invented; the contract uses existing markers.
4. Confirm the M2 `(tenant, room_id)` tombstone key dependency is named in `## Scope` / `## Risks` as deferred (`TKT-207l` / `ADR-022b` Deferred row 10); no M2 key change implemented (W2 dependency).
5. Confirm the `LiveSessionWorkflow` deferred follow-up and the `JetStream` adapter deferred are named in `## Scope` / `## Risks` as deferred boundaries only (`TKT-207` parent Handoffs / `ADR-022` D6; `TKT-207c` adapter seam); never described as committed in W1.
6. Confirm the `sessions` table boundary (`provider_id`/`consumer_id` = 1:1 session participants; no `room_id` added; no participant-set column) is named in `## Scope`; no schema change committed (W2 domain).
7. Confirm the `JetStream` adapter deferred is named in `## Scope` / `## Risks` as deferred only (`TKT-207c` adapter seam); never described as committed in W1.
8. QA gate (owner: testing + QA agents): run the `signal` crate scoped suite (`cargo test -p signal --test rtc_room_lifecycle -- --nocapture` verifies teardown markers; `--test rtc_signaling_endpoint` verifies `leave`/`dispose_peer`); record results in `## Audit`.
9. Confirm no production-traffic / live-run claim is made (the loop proof stays `TKT-207g`'s, NOT-RUN; this W1 slice's AC bars are hermetic/code-level only); no smoke/run claim invented.
10. Confirm `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs` pass before any session append; the session section is `docs/sessions/2026-10-24.md` (or appended to same-day file if exists).
11. QA gate (re-verified): the `signal` crate test suite exits 0 with the teardown markers present, no vacuous green (`0 passed`); static gate (`go vet ./...` / `go build ./...`) green; doc-integrity gate (`node scripts/gate-doc-integrity.mjs`) exit 0, `REGRESSION=0`, no new historical disclosure (pre-existing `(est.)` stamps untouched).
12. Confirm AC bars are present, non-vacuous, fail-closed anchored, and graded (A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F; B− floor); the `## Implementation details` are sufficient for the reviewer to implement without inventing contract decisions. The W1 close verdict does not claim JetStream adapter or LiveSessionWorkflow landed.

## Decision log (reasoning required, W1)

Every material decision in this W1 cut must be recorded with its reasoning (not just the what — the why), alternatives rejected (with the reason), and exact evidence from the tree / session log / ADR.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------ | -------- | --------- | ------------------------------- |
| 2026-10-24 | Cut the W1 graceful-teardown / rejoin-grace-period slice as `TKT-207q` (child of TKT-207 family; `P3` — enabling work on the session lifecycle, W1 scope only) | The user directed the durable-session model and its graceful-teardown / rejoin contract (session log 2026-10-22 and 2026-10-24: signal-side teardown survives first peer's disconnect; last peer's disconnect triggers room destruction after a configurable grace-period delay; rejoin uses fresh `jti` / new `router_id` / fresh TURN mint). The design lives in `ADR-022a` (D1 — in-process lifecycle), the signal lifecycle in `TKT-207c` (AC7–AC8/AC12), the loop proof in `TKT-207g` (AC2 — teardown markers), the TURN lifecycle / TTL / revocation in `TKT-207a` (600 s / 60 s, room-bound), and the deferred durable-workflow (`LiveSessionWorkflow`, `ADR-022` D6) and deferred adapter (`JetStream`, `TKT-207c` seam) in the TKT-207 parent Handoffs. The teardown/rejoin contract is a W1-level build, not a W2-level build; the JetStream adapter and LiveSessionWorkflow are explicitly named as **deferred boundaries only** for W1, with implementation deferred to W2 (`TKT-207r`). No existing child (207a–207p) owns the graceful-teardown/rejoin-grace-period contract as a standalone close bar, so a new scoped child W1 ticket is required by the decomposition rule (one lane / one close bar / one ticket = one close bar). | A standalone `TKT-207` parent extension (rejected: parent close requires children done; the teardown/rejoin contract is a W1 child-level build, not parent-level); rolling it into `TKT-207g` (rejected: 207g owns the loop proof, which is venue-level and NOT-RUN; the teardown mechanism is signal-level code, a separate W1 slice with its own ACs, and the JetStream/LiveSessionWorkflow deferral to W2 is a design separation); leaving it unowned (rejected: the user's direct instruction to cut the impl slice (2026-10-24) requires this ticket as a child of TKT-207, per the ticket-first workflow and decomposition rule (one lane / one close bar / one ticket = one close bar); a childless parent cannot close, and the user's directive to create a standalone impl slice mandates a scoped child ticket, with the JetStream adapter and LiveSessionWorkflow deferred to a second wave (W2) ticket). |
| 2026-10-24 | **Promotion review-loop pass 1 → HOLD (1/10 passes; loop continues under the cap).** Two read-only review lanes (technical + lifecycle) executed; every AC pass bar executed per `.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md`; every load-bearing finding re-verified by the Supervisor with executed commands before recording. | **Numbered blockers (each verified against the tree with executed commands):** (1) AC bars not dispatchable — 1 of 8 ACs carries a command-bearing bar; AC2–AC8 are prose-only, violating the firma mechanically-checkable-bar rule. (2) AC1/Plan-step-8 bars are green with the deliverable absent — `cargo test -p signal --test rtc_room_lifecycle` → `6 passed; 0 failed` (re-run by Supervisor) but all six tests are `TKT-207c`'s pre-committed land; the bar selects no grace-period test, so a green close proves nothing AC1 claims (reference §2 taxonomy #7 vacuous-green). `cargo test -p signal --test rtc_signaling_endpoint` → `2 passed`, both handshake/timeout tests — Plan step 8's parenthetical "verifies teardown markers"/"verifies leave/dispose_peer" is false of the tree (`rg RTC_SESSION_TEARDOWN apps/signal` → 0 hits; markers exist only in `apps/web-e2e/src/rtc-driver/protocol.ts:25`, venue level). (3) Tombstone contract mis-pinned: `turn_revoke.rs:23,50` uses a bare `room_id` key, so details line 56's "The tombstone function writes the `(tenant, room_id)` key" is false at HEAD and contradicts Risks line 142; Scope line 36 demands the W1 hook "call the tombstone with the future M2 shape" while a bare key is the only shape that exists — the signature decision is left to invent (reference §2 taxonomy #8, consumed-contract mis-pin). (4) AC4 unmeetable at W1 by its own text — its bar compares a `TBD` value the same AC refuses to assign; no artifact can make the box tick without a waiver. (5) False citation: `ADR-022a` has no Deferred row 10 (its Deferred table ends at row 8); the real row 10 is `ADR-022b`'s (verified in `ADR-022b-join-ticket-mint-authority.md`, owned by backend-dev signal lane); cited at ticket lines 16, 25, and mirrored in the session log. (6) Citation drift: `Linked sessions` claims 2026-10-22.md carries the durable-session follow-up/W1 cut — `rg TKT-207q docs/sessions/2026-10-22.md` → 0 hits; and ticket line 26's "confirmed in the 2026-10-24 session" for `provider_id`/`consumer_id` has no carrier in that log (`rg provider_id docs/sessions/2026-10-24.md` → 0). (7) The landed cut commit `5c08cdf1` is an orphan at its cut point — `git show HEAD:docs/tickets/README.md \| grep TKT-207[qr]` → 0 rows; the q/r index rows sit as uncommitted working-tree lines (must land in the index owner's commit). (8) Session-log fiction recorded as fact: `docs/sessions/2026-10-24.md:170` claims the promotion loop "(already ACCEPT)" — this pass 1 falsifies it; :169/:190 pin `GRACE_PERIOD_SECONDS = 30s` against the ticket's pinned name `GRACE_PERIOD_DURATION_SECONDS` and `TBD` default; :170 claims "no ACs are run in W1 (contract-only)" against the ticket's own cargo-gate ACs. Uncommitted session halves to be aligned to the ticket before landing (fix-pass item, user go-ahead required). (9) Gate-class mismatch: Plan step 11 pins `go vet ./...`/`go build ./...` on a signal/Rust-only slice; precedent `TKT-207c` line 30 establishes the cargo gate class (`cargo build/test/clippy/fmt -p signal`); the ticket never cites the exemption or adopts the cargo gate. (10) Plan violates the final-two-steps directive — no lead close-out step exists as the last step; steps 8 and 11 both re-run the QA gate. (11) Detail drift: ticket names `lobby_started_at` (Scope line 38, details line 57) — the real column is `lobby_entered_at` (`000001_init.up.sql:121`, `tenant.go:181`). **Impl-details grade: C+** (below the B− floor → reject on grading) — criterion (a) mostly sufficient, (b) two false-of-tree boundaries (tombstone shape; hermetic marker locus), (c) AC3 vs details:56 disagreement on what already exists. | **Alternatives rejected:** promoting to open anyway (rejected: dispatch against bars that cannot see the work — the close bar would be a lottery); closing the ticket permanently (rejected: pass 1 found fixable ticket-shape defects, not unmeetable scope; 1 of 10 passes burned); treating the session log's "(already ACCEPT)" claims as the record (rejected: an unrecorded, uncommitted verdict has no repo home and the record is falsifiable). |

## Acceptance criteria (W1)

- [ ] AC1: Grace-period timer integration: `leave`/`on_disconnect` → `dispose_peer` → configurable `GRACE_PERIOD_DURATION_SECONDS` delay before `remove_room` + `tombstone` call; the timer is a `uint32` parameter with `TBD` default (0 = immediate teardown, matching current `TKT-207c` AC8); run `cargo test -p signal --test rtc_room_lifecycle` and verify the gate passes.
- [ ] AC2: Rejoin contract: after grace-period teardown, a fresh single-use `join-ticket` produces a new `router_id` (`RTC_SESSION_TEARDOWN_REJOIN_NEW_ROUTER`), fresh TURN mint (`RTC_SESSION_TEARDOWN_FRESH_MINT_ON_REJOIN`), and no orphaned worker state (`RTC_SESSION_TEARDOWN_NO_ORPHANED_WORKER`); verified by `TKT-207g` AC2 markers in the hermetic test suite.
- [ ] AC3: Boundary with `TKT-207c` adapter seam: the grace-period mechanism consumes the existing `leave`/`on_disconnect`/`dispose_peer`/`remove_room`/`turn_revoke` hooks without trait-boundary change; confirm no recompile of the seam's core trait.
- [ ] AC4: Boundary with `TKT-207a` TURN lifecycle: `GRACE_PERIOD_DURATION_SECONDS` ≤ credential's maximum lifetime (`TTL + skew`); the numeric value is `TBD` with product owner; the final value will be resolved in W2 once `TURN-LIFECYCLE` numbers are finalized and the product owner assigns `GRACE_PERIOD_DURATION_SECONDS`.
- [ ] AC5: Boundary with booking engine / `sessions` table: `provider_id`/`consumer_id` = 1:1 session participants; no `room_id` or participant-set column added to `sessions` table; boundary named in Scope, no schema change (W2 domain: `room_id` column addition).
- [ ] AC6: `LiveSessionWorkflow` (`ADR-022` D6) and `JetStream` adapter (`TKT-207c`) remain deferred in W1; never described as committed, under construction, or required by any AC; their absence is the normal state; a future reader must not read this W1 slice's green bars as claiming a landed adapter or workflow.
- [ ] AC7: No production-traffic / live-run claim (the loop proof is `TKT-207g`'s, NOT-RUN; this W1 slice's AC bars are hermetic/code-level only).
- [ ] AC8: Session-state boundary correctness: `sessions` table carries `provider_id`/`consumer_id`/`status` (`lobby|live|ended`); no new columns added; the live-room state (peer count, Router handle, TURN mint/revocation tombstone) is signal's domain (`TKT-207c`); no `room_id` column added (W2 domain).

## Verification (W1)

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Audit (W1, QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## AC waivers (W1)

| AC | Reason | Approver | Date |

## Files touched (TKT-207q / W1)

Every `done` ticket MUST include a `## Files touched` section listing every file modified or created while working on the ticket. This section:
- Lists each file path with a brief description of the change
- Includes the commit SHA(s) that introduced each change, formatted as `Refs: TKT-XXX` in commit messages or `SHA1` hex strings (40-char) alongside each file entry
- Is placed after the Audit section (or at the end if no Audit exists)
- Follows the append-only principle — never rewrite, reorder, or delete existing rows; supersede with a new dated entry if the scope changes
- Serves as the canonical record of scope, complementary to the Decision log (which records why) and the Plan (which records what was planned)
- Is checked by the Supervisor as part of the close-out gate: a `done` ticket found without a `## Files touched` section is incomplete and stays `in-progress` until the section is added
- New tickets MUST include this section from the outset; it is not optional or addable after the fact
- Exception: design-only / spec-only tickets may reference "no code changes" but must still list the artifacts (doc files, ADRs, etc.) that were created or modified, with commit SHAs where applicable

Created ticket file: `docs/tickets/TKT-207q-durable-session.md` (this file; `Refs: TKT-207q` in the commit message that will close it).

No code changes have been implemented yet (ticket is `draft` / W1 scope); when W1 implementation lands, this section will be updated with the changed files and their SHAs. When W2 is created (TKT-207r), its `## Files touched` will list the adapter seam changes separately.

## Risks / open questions (W1)

- GRACE_PERIOD_DURATION_SECONDS value is `TBD` — product owner must assign a numeric value; until then, grace-period behavior is a no-op (zero delay = immediate teardown, matching current `TKT-207c` AC8 behavior).
- M2 `(tenant, room_id)` tombstone key-shape correction (`TKT-207l` / `ADR-022b` Deferred row 10) is a dependency; the teardown hook calls the tombstone with the future M2 shape as contract, but M2 builds the actual key-format change (W2 dependency).
- `LiveSessionWorkflow` (`ADR-022` D6) and `JetStream` adapter (`TKT-207c`) deferred; any future real `Rtc` caller would require re-evaluating these deferrals (W2 will re-evaluate).
- TURN-LIFECYCLE numeric inconsistency (`TKT-207a` rows 3, `ttl=600` / `skew=60`) — grace-period value must be ≤ `TTL + skew`; until `TURN-LIFECYCLE` numbers are finalized and product owner assigns `GRACE_PERIOD_DURATION_SECONDS`, the `TBD` value must be conservatively small.
- Venue NOT-RUN (`TKT-207g` `open`, STOP LINE 2026-10-16, blocked behind draft `TKT-207k`); this W1 slice's AC bars are hermetic, not a live-run claim.
- Cross-ticket coupling: TKT-207h AC5 bar RED at HEAD (fix owner `frontend-lead`); TKT-207k draft pre-flight (5 AC bars all RED, blocks 207g promotion); promotion review-loop must clear before any dispatch (W1 gate, then W2 gate).
- `turn_revoke.rs` tombstone key currently uses bare `room_id` (STALE finding from 2026-10-22 session); M2 `(tenant, room_id)` key is deferred; the teardown hook's contract must use the future shape but the actual key-change belongs to W2.
- W1 close verdict must NOT claim JetStream adapter or LiveSessionWorkflow landed; deferred boundary markers must persist through close.

---

**W2 Ticket (TKT-207r) — to be created after W1 gate clears:**

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, architecture
- **Status:** draft
- **Responsible agent:** backend-dev (implementer; W2 JetStream adapter seam)
- **Agents (lifecycle):** supervisor (promotion gate oversight); backend-dev (implementer); testing (integration); QA (production-gate); closer (team lead; W1 + W2 close verdict + commit SHAs)
- **Created:** <date of W2 creation>
- **Linked sessions:** `docs/sessions/2026-10-24.md` (W1 cut, appended); `docs/sessions/YYYY-MM-DD.md` (W2 cut, appended)
- **Parent:** TKT-207 (W1 child + W2 child; subticket table: W1 closed → handoff to W2 → parent final AC)

- **Goal (W2):** The `JetStream` adapter (`TKT-207c` adapter seam) lands as the production-grade durable session persistence layer, replacing the in-process default; durable session state survives signal-runtime restarts; the `GRACE_PERIOD_DURATION_SECONDS` parameter is finalized from `TURN-LIFECYCLE(ttl)` / `(skew-allowance)` numbers; the `(tenant, room_id)` tombstone key-shape M2 build is implemented; the grace-period teardown mechanism from W1 is consumed (not redefined) by the adapter seam.

- **Scope (W2):** 
  - In scope: TKT-207c adapter seam trait boundary; JetStream NATS streaming; durable session state CRUD (write/read); restart recovery proofs; `(tenant, room_id)` tombstone key-shape M2 build (noting W1 named the dependency but did not implement); `GRACE_PERIOD_DURATION_SECONDS` final numeric value (product owner assigned, re-derived from `TURN-LIFECYCLE(ttl=600s)` / `(skew-allowance)` / `(revocation)` rows); graceful-period teardown hook consumption (W1's grace-period timer → adapter seam integration); TURN revocation tombstone integration with new `(tenant, room_id)` key format.
  - Out of scope: No `LiveSessionWorkflow` implementation (Temporal D6 remains deferred per `ADR-022a` Deferred row 6 / trigger: real `Rtc` caller — which does not exist today; if a real `Rtc` caller appears, both deferrals (LiveSessionWorkflow + JetStream) are re-evaluated); no database schema change beyond W1 additions; no production-traffic claim without live venue smoke (W2 venue reachable after TKT-207k promotion).

- **Implementation details (W2):** (to be written when W2 is created)
  - Adapter seam trait definition and `JetStream`-backed implementation
  - Durable session state write/read lifecycle
  - Restart resilience test suite
  - `(tenant, room_id)` tombstone key reformat in `turn_revoke.rs`
  - `GRACE_PERIOD_DURATION_SECONDS` final value assignment and integration
  - Grace-period teardown hook integration with adapter seam (W1's grace-period timer consumed, not redefined)

- **Plan (W2):** (to be written when W2 is created; QA gate + lead close-out template order)

- **Decision log (W2):** (to be written when W2 is created; reasoning required)

- **Acceptance criteria (W2):** (to be written when W2 is created; AC1–ACn for adapter seam landing)

- **Verification (W2):** (to be written when W2 is created; commands + evidence)

- **Audit (W2):** (to be written when W2 is created; QA rows + close verdict + commit SHAs)

- **Files touched (W2):** (to be written when W2 is created; lists adapter seam files + SHAs)

- **Risks / open questions (W2):** (to be written when W2 is created; deferred LiveSessionWorkflow re-evaluation if real `Rtc` caller appears; TURN-LIFECYCLE finalization dependency; venue reachability after TKT-207k promotion)

---

**Parent TKT-207 Handoff (to be updated after W1 gate clears):**

- Subticket table: TKT-207q (W1, status → done when W1 gate clears + ACs all ticked), TKT-207r (W2, created after W1 close, status → in-progress)
- Handoff line (W1 close): "Next ticket: TKT-207r (W2, JetStream adapter implementation); entry state: W1 close verdict cited from `## Audit`; pointer to W1 close evidence"
- Handoff line (W2 close): "Parent final AC: <end-to-end AC cited>; Status → done; commit SHAs for W1 + W2 cited from `## Audit`"
- Parent close verdict: flips `Status` → `done` only in the same commit that files the verdict, citing W1 QA rows + W2 QA rows + commit SHAs

---

**W1 → W2 Promotion Gate Sequence (mandatory):**

1. Run promotion review-loop gate on TKT-207q (W1) — two read-only lanes, every AC bar executed, fix→re-review until ACCEPT, max 10 passes. If all 10 reject → close TKT-207q permanently; mirror index; do not dispatch W2.
2. If gate clears (ACCEPT): promote TKT-207q, refactor status → open/in-progress, begin W1 implementation. After W1 closes (all ACs ticked, QA green, doc integrity exit 0): 
   - Append W1 close verdict + commit SHAs to `## Audit`
   - Update parent TKT-207 subticket table: W1 closed, handoff line to TKT-207r
   - Create TKT-207r as W2 (JetStream adapter implementation)
   - Run promotion review-loop gate on TKT-207r (separate gate, same rules)
   - If W2 gate clears: implement W2, close, update parent TKT-207 final AC + Status → done, cite both W1 and W2 QA rows + commit SHAs in `## Audit`
   - If W2 gate rejects: close TKT-207r permanently, mirror index, parent stays `in-progress` with rejection reason; W1 close verdict still stands (W1 was independently gate-cleared)

**This split respects "one ticket = one lane, one close bar"** — W1 is a signal-layer design contract; W2 is a production adapter seam. Different lanes, different close bars. Both require the promotion review-loop gate cleared before any dispatch.