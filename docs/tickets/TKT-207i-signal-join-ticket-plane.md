<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207i — Signal join-ticket plane: dev-mint freshness, jti uniqueness, room binding

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, security
- **Status:** draft (pre-flight review pending; foreign-hunks coordination in Risks is the first act on dispatch)
- **Responsible agent:** backend-dev (Rust — signal signaling plane; parent TKT-207)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-10-20); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-20 (lettered into the TKT-207 family per user direction; re-cut from a same-day-freed precursor family — see the [parent row 20](TKT-207-live-session-connect.md) and `docs/sessions/2026-10-20.md`)
- **Linked sessions:** `docs/sessions/2026-10-20.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** none in the 207 family (wave-3 surface already landed via [TKT-207c](TKT-207c-signal-socketio.md));

## Goal

The signal runtime's on-demand join-ticket mint (`GET /mint`, `apps/signal/src/initializers/initialize_socketio.rs:11-48`, gated `CSPRNG_DEV_ISSUER=1`) can be consumed by a real client without mint-side refusal causes: the minted ticket verifies against the same process's validator across arbitrarily long uptimes (key-freshness window never lapses for a self-minted ticket), two mints can never share a `jti`, and the minted ticket binds the room the client actually wants to join (query-param `room`, default `dev-room`) — so `connect_error "unauthorized"` is never caused by the mint plane itself. [ADR-022b](../adr/) (mint-authority amendment, [TKT-207l](TKT-207l-mint-authority-adr.md)) will govern production key material; the dev-flow defect fix is this ticket's sole scope.

## Background / context

Diagnosis (carried from the defect report via the freed precursor family; the full evidence trail lives in [parent row 20](TKT-207-live-session-connect.md) and `docs/sessions/2026-10-20.md`): at HEAD the only working mint is the dev `/mint`; the validator's JWKS cache is populated only by `seed_test_jwks` at boot (`initialize_socketio.rs:69-77`) and `is_kid_stale` is fail-closed (`auth.rs:320-330`), so every dev ticket refuses `StaleKid` one hour after process boot (key goes stale; no refresh). The worktree carries an uncommitted re-seed-on-mint fix in exactly this file (2026-10-20, user-directed "Option A") — see Risks. The mint's `jti = dev-{unix-seconds}` (`initialize_socketio.rs:42`) collides for two mints in the same second (second ticket refused as replay). The mint hard-codes `aud: "dev-room"` (`:40`) while the client surfaces join `roomId` from the URL (`/conference/[roomId]`), so a real room binding requires the mint to honor the requested room instead of baking one in.

## Scope

- In scope:
  - Freshness: land the on-mint test-JWKS re-seed as committed code (the substance of the foreign hunks, coordinated per Risks), PLUS a periodic re-stamp (interval ≤ `jwks_max_age_secs / 2`) so the dev-gated seeded entry never lapses even when no mint happens for > 1 h. Both go through the existing `TicketValidator::cache_kid` seam — `auth.rs` check semantics untouched ([TKT-207c](TKT-207c-signal-socketio.md) landed interface).
  - Dev `/mint`: `jti` becomes a fresh v4 UUID per mint (never time-derived alone); honors `?room=<roomId>` (aud claim; no param → `dev-room` as today).
  - Rust tests pinning freshness survival, jti uniqueness, and room binding.
- Out of scope / non-goals:
  - Any change to `TicketValidator`'s check semantics (alg set, expiry, skew, deny-list, jti single-use).
  - Production key material — `CSPRNG_ROOM_TICKET_SECRET`-style provisioning DELETED at re-cut (in the current implementation there is no cross-service consumer to share a secret with; any production contract follows [TKT-207l](TKT-207l-mint-authority-adr.md)'s ADR outcome).
  - Web client wiring (207j), manifest exposure (207k), TURN secret env wiring (207k).
- Boundary statements:
  - Consumes the `TicketValidator` cache surface (`cache_kid`, `is_kid_stale`, `jwks_key_for`) and `seed_test_jwks`/`build_test_jwt` from `auth.rs` ([TKT-207c](TKT-207c-signal-socketio.md))-landed: this child owns only the provider code in `initialize_socketio.rs` (+ a small signaling-module helper if the periodic re-stamp task needs a home).
  - The socketio initializer wiring is this child's file; it does NOT commit another lane's uncommitted hunks without the Risks coordination.

## Implementation details

- **Freshness (pinned):** keep the on-mint `seed_test_jwks(validator, now)` call (current foreign-hunk shape, `initialize_socketio.rs:37`) so every mint re-anchors freshness; add a spawned periodic task (interval = `jwks_max_age_secs / 2`, dev gate only) that re-stamps the seeded entry the same way when `CSPRNG_DEV_ISSUER=1`. The validator's stale-kid refusal stays byte-identical; entries are refreshed, never exempted.
- **jti (pinned):** `format!("dev-{uuid}")` v4 UUID via the crate's existing `uuid` dependency (precedent: `endpoint.rs` producers/transports).
- **Room binding (pinned):** handler reads `Option<String>` room from `axum::extract::Query` (or raw query-string parse — same crate pattern as existing extractors); `aud` = provided (≤ some sanity length, no control chars, else the dev-room default) — the dev mint never registers the room, it only names it (room lifecycle stays the join path's create-or-get, [TKT-207c](TKT-207c-signal-socketio.md)).
- **Fail-closed posture (pinned):** the `CSPRNG_DEV_ISSUER=1` gate semantics unchanged — no flag → 403, no mint, no admission. The re-stamp task also only runs under the gate.

## Plan

1. Coordinate foreign hunks (Risks) → identify owned code shape.
2. Freshness: on-mint reseed committed + periodic re-stamp; tests.
3. jti UUID + room query param; tests.
4. Testing/QA gates; lead close-out with SHAs.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-20 | **Re-cut from the same-day-freed precursor family's signal child: the cross-service `CSPRNG_ROOM_TICKET_SECRET` provider scope is DELETED; kept — freshness machinery (reseed + periodic re-stamp), jti UUID; added — `?room=` binding** | The user reported the defect through the flow as it exists, where mint and validation are the same signal process and key — the env-shared secret solved a problem that no decided or built design has; production key material routes to the [TKT-207l](TKT-207l-mint-authority-adr.md)/ADR-022b decision (which may confirm ADR-022's Core-mints posture and re-introduce a cross-service contract under its own cut), and pre-empting it with a provider for a kid nothing mints would be dead configuration. | Keep the env provider speculatively (rejected: unowned config surface in a ticket whose scope is the dev-flow defect; the ADR's outcome drives any re-add) |
| 2026-10-20 | Freshness via on-mint re-seed + periodic re-stamp through `cache_kid`; validator semantics untouched | The staleness gate is the security control on JWKS freshness; refreshing the entry it guards keeps every refusal path intact while making a self-minted key effectively always-fresh — correct semantics for a key the same process mints with. | Bypass `is_kid_stale` for dev entries (rejected: modifies the landed fail-closed check) / do nothing (rejected: the measured 1-hour refusal IS the reported bug) |
| 2026-10-20 | `aud` honored from the request's room query param, defaults `dev-room` | The client surfaces join the URL's `roomId`; a hard-coded aud joins a different room than the user believes (URL room never compared — meet the mint plane to the real surface), with zero added trust surface on a dev-gated endpoint. | Web side picks aud by rewriting the join call (rejected: moves the mismatch into the client and misrepresents the room id on the wire) |

## Acceptance criteria

- [ ] **AC1** — Freshness survival: an in-crate test advances the clock well past `jwks_max_age_secs` without any mint and asserts a ticket signed by the dev key is still accepted (periodic re-stamp working), while an UNKNOWN kid still refuses (fail-closed intact). Pass bar: `cargo test -p signal --test rtc_dev_mint_freshness -- --nocapture` output contains `FRESHNESS_SURVIVES` and `UNKNOWN_KID_STILL_REFUSED`.
- [ ] **AC2** — Dev mint uniqueness: an in-crate test runs the mint-claims construction twice within the same wall-clock second and asserts distinct `jti` values. Pass bar: `cargo test -p signal --test rtc_dev_mint_jti -- --nocapture` exits 0 with ≥1 executed test.
- [ ] **AC3** — Room binding: the mint handler honors `?room=` (aud = provided room; default `dev-room` when absent/invalid). Pass bar: `cargo test -p signal --test rtc_dev_mint_room -- --nocapture` exits 0 with ≥1 executed test asserting both branches.
- [ ] **AC4** — Gates: `cargo test -p signal` (lib + integration suites) exit 0; `cargo fmt --check -p signal` and `cargo clippy -p signal -- -D warnings` exit 0. Pass bar: run the three commands; all exit 0.

## AC waivers

## Verification

## Files touched (TKT-207i)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207i-signal-join-ticket-plane.md | cut 2026-10-20 (this file) | TBD |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- **Foreign uncommitted hunks in `initialize_socketio.rs`:** the re-seed-on-mint fix sits uncommitted in exactly this file. Rule: never stage another lane's hunks. The implementer, BEFORE its first commit, must (a) diff the file, (b) coordinate with the owning lane (the 2026-10-20 user-directed fix; the owning ticket is unconfirmed — check for a bugfix carrying it) to commit or hand over the hunks; if the hunks ARE this ticket's own fix unshipped, ownership is assigned here and the first commit carries them with the decision logged; if irreconcilable, record paths + escalate to the supervisor.
- `turn_secret` wiring is 207k's; this child only knows the post-auth join ack can fail `Error { error: "empty secret" }` — do not fix config in Rust here.
