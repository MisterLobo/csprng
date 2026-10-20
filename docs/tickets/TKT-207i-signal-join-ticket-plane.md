<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207i — Signal join-ticket plane: dev-mint freshness, jti uniqueness, room binding

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, security
- **Status:** open (promoted 2026-10-20 after pass-1 ACCEPT-hold fix set; pre-flight pass 2 pending)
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

**Rust QA constraint (cited from [TKT-207 decision-log row 5](TKT-207-live-session-connect.md#decision-log-reasoning-required), carried 2026-10-07):** this lane's QA gate is `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings` and `cargo fmt -p signal -- --check` — not the Go gate (`go test -coverprofile`, `go vet`) written in `AGENTS.md`, which cannot run against a Rust crate. Coverage is recorded **`verify`-not-run** unless a coverage tool is installed (`cargo-llvm-cov` and `cargo-tarpaulin` were absent as of 2026-10-03); installing one is a license-first adoption decision ([license-policy.md](../architecture/license-policy.md)), never a side effect of this ticket. The doc-integrity gate (`node scripts/gate-doc-integrity.mjs`, devops-qa) stays the final gate.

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

- **Freshness (pinned):** keep the on-mint `seed_test_jwks(validator, now)` call (current foreign-hunk shape, `initialize_socketio.rs:37`) so every mint re-anchors freshness; add a spawned periodic task (interval = `jwks_max_age_secs / 2`, dev gate only) that re-stamps the seeded entry the same way when `CSPRNG_DEV_ISSUER=1`. **Deterministic test seam:** the periodic task delegates its tick to a test-visible `pub` function `re_stamp_test_jwks(validator: &TicketValidator, now: u64)`, pinned home `apps/signal/src/rtc/signaling/auth.rs` — it takes `now: u64` and calls `seed_test_jwks(validator, now)` (that function carries the `now` param, `auth.rs:385`) through the existing `cache_kid` seam — so AC1's test invokes `re_stamp_test_jwks(...)` directly with an advanced timestamp instead of racing a real-time spawn, and the spawned task just calls it with the wall clock. The validator's stale-kid refusal stays byte-identical; entries are refreshed, never exempted.
- **jti (pinned):** `format!("dev-{uuid}")` v4 UUID via the crate's existing `uuid` dependency (precedent: `apps/signal/src/rtc/tests/rtc_authorize.rs`).
- **Room binding (pinned):** no `axum::extract::Query` exists in the crate — the crate's mint handler is an axum handler taking extractors per the landed pattern in `initialize_socketio.rs` (State extraction, the Option-A hunks); room binding reads the raw query string or `axum::extract::RawQuery`. `aud` = provided room if valid (≤64 bytes, ASCII, no control chars, no path separators), else `dev-room` — the dev mint never registers the room, it only names it (room lifecycle stays the join path's create-or-get, [TKT-207c](TKT-207c-signal-socketio.md)).
- **Claims helper (pinned):** extract from the private `mint_dev_ticket` handler (claims inline today, `initialize_socketio.rs:38-45`) the pair (i) `TicketClaims` construction (`dev-{uuid}` jti, iat/exp, sub/tenant) and (ii) the room→aud resolution into a `pub` helper pinned home `apps/signal/src/rtc/signaling/auth.rs`, exact name `build_dev_mint_claims(room: Option<&str>, now: u64, jti: &str) -> TicketClaims` (or adjusted to compile with the crate's style — any deviation from that exact name recorded in the decision log); the handler becomes a thin wrapper over it, so AC2/AC3's `--test` bars reach the contract via the crate's `pub` API path.
- **Fail-closed posture (pinned):** the `CSPRNG_DEV_ISSUER=1` gate semantics unchanged — no flag → 403, no mint, no admission. The re-stamp task also only runs under the gate.

## Plan

1. Coordinate foreign hunks (Risks) → identify owned code shape.
2. Freshness: on-mint reseed committed + periodic re-stamp; tests.
3. jti UUID + room query param; tests.
4. QA gate (owner: testing + QA agents): the testing agent runs the Rust gate — `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings`, `cargo fmt -p signal -- --check` — with the static/advisory gates per house rules (scope-clarity in pre-commit; doc-integrity read-only, owned by devops-qa); record results in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-20 | **Re-cut from the same-day-freed precursor family's signal child: the cross-service `CSPRNG_ROOM_TICKET_SECRET` provider scope is DELETED; kept — freshness machinery (reseed + periodic re-stamp), jti UUID; added — `?room=` binding** | The user reported the defect through the flow as it exists, where mint and validation are the same signal process and key — the env-shared secret solved a problem that no decided or built design has; production key material routes to the [TKT-207l](TKT-207l-mint-authority-adr.md)/ADR-022b decision (which may confirm ADR-022's Core-mints posture and re-introduce a cross-service contract under its own cut), and pre-empting it with a provider for a kid nothing mints would be dead configuration. | Keep the env provider speculatively (rejected: unowned config surface in a ticket whose scope is the dev-flow defect; the ADR's outcome drives any re-add) |
| 2026-10-20 | Freshness via on-mint re-seed + periodic re-stamp through `cache_kid`; validator semantics untouched | The staleness gate is the security control on JWKS freshness; refreshing the entry it guards keeps every refusal path intact while making a self-minted key effectively always-fresh — correct semantics for a key the same process mints with. | Bypass `is_kid_stale` for dev entries (rejected: modifies the landed fail-closed check) / do nothing (rejected: the measured 1-hour refusal IS the reported bug) |
| 2026-10-20 | `aud` honored from the request's room query param, defaults `dev-room` | The client surfaces join the URL's `roomId`; a hard-coded aud joins a different room than the user believes (URL room never compared — meet the mint plane to the real surface), with zero added trust surface on a dev-gated endpoint. | Web side picks aud by rewriting the join call (rejected: moves the mismatch into the client and misrepresents the room id on the wire) |
| 2026-10-20 | Pass-1 fix set landed: 8 rulings pre-settled by the supervisor (pass-1 verdict HOLD, `docs/sessions/2026-10-20.md` 20:53+08:00 section) landed verbatim, this commit — (1) AC1 deterministic test seam pinned: the periodic re-stamp task delegates its tick to a `pub` test-visible `re_stamp_test_jwks(validator: &TicketValidator, now: u64)` homed in `apps/signal/src/rtc/signaling/auth.rs`, which calls `seed_test_jwks` (carries the `now` param, `auth.rs:385`) through the existing `cache_kid` seam — the test advances the timestamp directly instead of racing a real-time spawn, the spawned task just calls it with the wall clock, and the validator's refusal path stays untouched. (2) AC2/AC3 reachability seam pinned: the private `mint_dev_ticket` handler's inline claims (`initialize_socketio.rs:38-45`) extract into `pub` `build_dev_mint_claims(room: Option<&str>, now: u64, jti: &str) -> TicketClaims` homed in `auth.rs`; the handler becomes a thin wrapper so the `--test` bars reach the contract over the crate's `pub` API. (3) False citations replaced with executed-evidence facts: the uuid precedent is `apps/signal/src/rtc/tests/rtc_authorize.rs` (not `endpoint.rs`, which imports no uuid), the extractor precedent is honest (zero `axum::extract::Query` in the crate; axum-extractor pattern per the landed `initialize_socketio.rs` State extraction, the Option-A hunks; room binding reads the raw query string or `axum::extract::RawQuery`), and the aud sanity bound is pinned to a number (≤64 bytes, ASCII, no control chars, no path separators, else `dev-room`). (4) Risks extended: boundary-file hunks `endpoint.rs`, `env.example`, `scripts/dev.sh` (numstat-verified +30/−10, +6/−2, +18/−7) under the same never-stage rule as the `initialize_socketio.rs` hunks; the re-stamp/claims helpers are homed in `auth.rs` on purpose, away from the `endpoint.rs` hunks. (5) Parent subticket-map cell `TKT-207-live-session-connect.md:99` re-synced from stale `in-progress` to `open`, mirroring this ticket's post-fix status. (6) The Rust QA constraint block is carried from TKT-207 decision-log row 5, mirroring `TKT-207b:23`. (7) `## Files touched (TKT-207i)` moved after `## Audit` per TEMPLATE.md:315. (8) Plan step 4 split into a QA-gate step then a lead close-out step per TEMPLATE.md:183-186. Status flipped `draft` → `open` for promotion and the README index row mirrored in the same commit. | The pass-1 pre-flight (two read-only review lanes) graded the ticket's implementation details C+ (below the B− floor) and produced this exactly-scoped fixable set of seam/citation/order defects; the fix lane executes the pre-settled rulings verbatim, re-verifying every cited fact with its own executed commands before landing (numstat `git diff HEAD --numstat` for the boundary-file hunks; `rg` for the uuid and `axum::extract::Query` precedents; file reads for `auth.rs:385` and `initialize_socketio.rs:38-45`; TKT-207 decision-log row 5 and `TKT-207b:23` for the QA block; TEMPLATE.md:315/:183-186 for the order rules). Promotion re-opens dispatch; fix dispatch after a HOLD waits for the user's go-ahead (repo precedent), and pass 2 re-reviews after this lands. | Relitigate the rulings (rejected: pre-settlement exists to stop ticket ping-pong); deviate from the pinned helper name/home (rejected: the rulings fix both exactly — a compile-honesty deviation would be flagged to the supervisor first, and none arose) |

## Acceptance criteria

- [ ] **AC1** — Freshness survival: an in-crate test advances the clock well past `jwks_max_age_secs` without any mint and asserts a ticket signed by the dev key is still accepted (periodic re-stamp working), while an UNKNOWN kid still refuses (fail-closed intact). Pass bar: `cargo test -p signal --test rtc_dev_mint_freshness -- --nocapture` output contains `FRESHNESS_SURVIVES` and `UNKNOWN_KID_STILL_REFUSED`.
- [ ] **AC2** — Dev mint uniqueness: an in-crate test runs the mint-claims construction twice within the same wall-clock second and asserts distinct `jti` values. Pass bar: `cargo test -p signal --test rtc_dev_mint_jti -- --nocapture` exits 0 with ≥1 executed test.
- [ ] **AC3** — Room binding: the mint handler honors `?room=` (aud = provided room; default `dev-room` when absent/invalid). Pass bar: `cargo test -p signal --test rtc_dev_mint_room -- --nocapture` exits 0 with ≥1 executed test asserting both branches.
- [ ] **AC4** — Gates: `cargo test -p signal` (lib + integration suites) exit 0; `cargo fmt --check -p signal` and `cargo clippy -p signal -- -D warnings` exit 0. Pass bar: run the three commands; all exit 0.

## AC waivers

## Verification

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Files touched (TKT-207i)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207i-signal-join-ticket-plane.md | cut 2026-10-20 (this file) | TBD |

## Risks / open questions

- **Foreign uncommitted hunks in `initialize_socketio.rs`:** the re-seed-on-mint fix sits uncommitted in exactly this file. Rule: never stage another lane's hunks. The implementer, BEFORE its first commit, must (a) diff the file, (b) coordinate with the owning lane (the 2026-10-20 user-directed fix; the owning ticket is unconfirmed — check for a bugfix carrying it) to commit or hand over the hunks; if the hunks ARE this ticket's own fix unshipped, ownership is assigned here and the first commit carries them with the decision logged; if irreconcilable, record paths + escalate to the supervisor.
- `turn_secret` wiring is 207k's; this child only knows the post-auth join ack can fail `Error { error: "empty secret" }` — do not fix config in Rust here.
- **Foreign uncommitted hunks beyond the `initialize_socketio.rs` set:** boundary files also carry foreign hunks this child may never stage — `apps/signal/src/rtc/signaling/endpoint.rs` (+30/−10), `apps/signal/env.example` (+6/−2), `apps/signal/scripts/dev.sh` (+18/−7) per `git diff HEAD --numstat` (verified 2026-10-20) — same never-stage rule as the `initialize_socketio.rs` hunks above; the re-stamp and claims helpers are pinned to `auth.rs` on purpose, away from the `endpoint.rs` hunks.
