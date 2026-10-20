<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-286c — Signal room-ticket key provisioning + dev-mint jti uniqueness

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-dev (implementer; parent TKT-286)
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-10-20
- **Linked sessions:** `docs/sessions/2026-10-20.md`
- **Parent:** [TKT-286](TKT-286-join-ticket-issuance.md)

## Goal

The signal runtime verifies Core-minted `room-ticket-v1` tickets in production posture: at boot it provisions the validator's JWKS cache from `CSPRNG_ROOM_TICKET_SECRET` (when configured) and keeps that entry fresh past the JWKS max-age window, and the dev `/mint` endpoint can no longer collide two same-second mints' `jti` — so a correctly minted ticket is never refused for a provisioning/staleness/collision reason.

## Background / context

Parent diagnosis: [TKT-286](TKT-286-join-ticket-issuance.md) Background §2 and §5. At HEAD the validator's cache is populated only by `seed_test_jwks` under the dev gate (`initialize_socketio.rs:69-77`); no key-provisioning path exists for a real Core-minted kid; `is_kid_stale` treats an unknown kid as stale with fail-closed `unwrap_or(true)` (`auth.rs:320-330`), so any ticket minted by Core is refused as `StaleKid` at HEAD. The dev `/mint` builds `jti = dev-{unix-seconds}` (`initialize_socketio.rs:42`) — two mints in the same second share a `jti` and the second connects as a replay.

## Scope

- In scope:
  - A small config-provider seam in `apps/signal/src/rtc/signaling/` that, at socketio-plane startup (and keep-alive afterward), provisions/refreshes cache entries sourced from deployment env: `CSPRNG_ROOM_TICKET_SECRET` → kid `room-ticket-v1` via the EXISTING `TicketValidator::cache_kid` seam.
  - Freshness: the provisioned entry's fetch-time is re-stamped before the `jwks_max_age_secs` window lapses so a long-lived process never refuses a correctly-signed ticket solely on staleness (this is the committed-form of the staleness fix currently sitting as foreign uncommitted hunks — see Risks).
  - Dev `/mint`: `jti` becomes a fresh UUID per mint (same fix direction as [TKT-286a](TKT-286a-core-session-ticket-mint.md) AC1's Core-side rule); the dev gate `CSPRNG_DEV_ISSUER=1` semantics unchanged.
  - Rust tests pinning provisioning, freshness survival, and jti uniqueness.
- Out of scope / non-goals:
  - Any change to `TicketValidator`'s check semantics (alg set, expiry, skew, deny-list, jti single-use) — [TKT-207c](TKT-207c-signal-socketio.md) landed interface; this child only FEEDS the cache through `cache_kid`/`is_kid_stale` seams.
  - Manifest exposure/env docs (286d), Core mint (286a), web wiring (286b).
  - Real HTTP JWKS fetch/refresh from a Core/gateway endpoint — the symmetric secret is provisioned from env per the parent's Decision log; an endpoint-based key transport stays a future design item.
- Boundary statements:
  - The `TicketValidator` cache surface (`cache_kid`, `is_kid_stale`, `jwks_key_for`) is [TKT-207c](TKT-207c-signal-socketio.md)'s landed interface: this child consumes exactly those seams and owns only the provider that calls them.
  - The socketio initializer wiring (`initialize_socketio.rs`) is this child's file: it owns the provisioning call-site and the dev-mint jti fix; it does NOT commit another lane's uncommitted hunks in that file (Risks).

## Implementation details

- **Provider seam (pinned):** `ConfigKeyProvider` in the signaling module: reads env at startup → `validator.cache_kid("room-ticket-v1", secret, now_secs())`; stores `Option` for the handle so a later unload/unset leaves the cache untouched (no deletion of working entries); wired in `initialize_socketio.rs` next to the existing dev seed so BOTH paths may coexist (dev test kid + prod kid), each with its own TTL.
- **Freshness re-stamp (pinned):** a periodic task (interval ≤ `jwks_max_age_secs / 2`, i.e. 1800 s at default 3600) re-stamps every CONFIG-SOURCED entry's fetch time via `cache_kid` with the same key bytes; seeded test entries from `seed_test_jwks` are refreshed by the same mechanism only when `CSPRNG_DEV_ISSUER=1` (real refresh-on-unknown-kid from an HTTP JWKS stays a named future item — the validator's `StaleKid` refusal semantics unchanged).
- **Dev mint jti (pinned):** `format!("dev-{uuid}")` with a v4 UUID (the crate's existing uuid dependency — `rtc` code already emits uuids for producers/transports, e.g. `endpoint.rs` join paths); never time-derived alone.
- **Secret hygiene (pinned):** the secret is read once at boot into the provider, zeroized after `cache_kid` copies it into the validator's cache entry (validator holds `String`; the mint path zeroizes its own copy — `rtc/` has the `zeroize` precedent, `rtc_turn_mint` AC11), never logged, never echoed in `/mint` responses.
- **Config naming (pinned):** `SignalingConfig` gains `room_ticket_secret: Option<String>` read from `CSPRNG_ROOM_TICKET_SECRET` in the socketio initializer; default `None`; no fallback to `TEST_JWT_KEY` outside the dev gate (fail-closed: unconfigured → no room-ticket-v1 entry → Core-minted tickets refuse as today, loudly, via the existing deny path).

## Plan

1. Provider seam + config field + initializer wiring.
2. Freshness periodic re-stamp.
3. Dev `/mint` jti UUID fix.
4. Rust tests (AC1–AC3 bars) hermetic in-crate.
5. Testing/QA gates (cargo test suite + fmt/clippy/vet); lead close-out with SHAs.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-20 | Provision via env-config provider through the existing `cache_kid` seam, not an HTTP JWKS fetch | The minted ticket is HS256/symmetric (parent decision log); an HTTP JWKS of symmetric keys must be mesh-internal which re-invents secret transport with an endpoint to protect; env config is the proven shape (`CSPRNG_SIGNAL_HMAC_SECRET` precedent) and keeps the fail-closed validator semantics byte-identical. | HTTP JWKS fetch + refresh-on-unknown-kid (rejected: new network surface + leak risk for symmetric keys; named future item if the alg set ever goes asymmetric) / extend the validator with a "config key" concept inside `auth.rs` (rejected: modifies TKT-207c's landed interface; the provider feeds `cache_kid` instead) |
| 2026-10-20 | Re-stamp only config-sourced entries, at ≤ max-age/2 interval | The staleness gate is a security control over FRESHNESS of remote JWKS data; for a static config secret there is no remote source to go stale relative to, but failing open by bypassing `is_kid_stale` would modify the validator. Re-stamping through `cache_kid` keeps every refusal path intact while making the static entry effectively always-fresh — the control degrades to its correct semantics for a static source. | Bypass `is_kid_stale` for config entries (rejected: modifies the landed fail-closed check; a future HTTP key would inherit the bypass) / no refresh (rejected: every long-lived process refuses after 3600 s — the live symptom) |
| 2026-10-20 | Dev `/mint` jti fix included here (signal file), matching 286a's Core-side uniqueness rule | The collision is in the signal file and produces the same user-visible refusal; splitting it out would give one file two lanes. | Fold into 286d (rejected: devops lane doesn't own signal rust) / leave for TKT-207g (rejected: it is a live defect on the only working mint path today) |

## Acceptance criteria

- [ ] **AC1** — Config provisioning: an in-crate test initializes the signaling plane with `CSPRNG_ROOM_TICKET_SECRET` set and validates a Core-shaped HS256 ticket (kid `room-ticket-v1`, valid claims) signed with that secret → accepted; the same ticket with the dev-gate never involved. Pass bar: `cargo test -p signal --test rtc_room_ticket_provision -- --nocapture` exits 0 with `test result: ok` and ≥1 executed test.
- [ ] **AC2** — Freshness survival: an in-crate test advances the clock well past `jwks_max_age_secs` and asserts a correctly-signed ticket is still accepted (config-sourced entry re-stamped), while an UNKNOWN kid still refuses (fail-closed intact). Pass bar: `cargo test -p signal --test rtc_room_ticket_provision -- --nocapture` output contains `FRESHNESS_SURVIVES` and `UNKNOWN_KID_STILL_REFUSED`.
- [ ] **AC3** — Dev mint uniqueness: an in-crate test mints twice in the same wall-clock second and asserts distinct `jti` values. Pass bar: `cargo test -p signal --test rtc_dev_mint_jti -- --nocapture` exits 0 with `test result: ok` and ≥1 executed test.
- [ ] **AC4** — Fail-closed unconfigured: with `CSPRNG_ROOM_TICKET_SECRET` unset and no dev gate, a Core-shaped ticket is refused (StaleKid-family) — no silent admission path. Pass bar: `cargo test -p signal --test rtc_room_ticket_provision -- --nocapture` output contains `UNCONFIGURED_STILL_REFUSED`.
- [ ] **AC5** — Gates: `cargo test -p signal` (full lib+integration suites) exit 0; `cargo fmt --check -p signal` and `cargo clippy -p signal -- -D warnings` exit 0. Pass bar: run the three commands; all exit 0.

## AC waivers

## Verification

## Files touched (TKT-286c)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-286c-signal-room-ticket-provisioning.md | child cut (this file) | TBD |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- **Foreign uncommitted hunks in `initialize_socketio.rs`:** the worktree carries an uncommitted re-seed fix in exactly the file this child edits (dev-JWKS staleness, user-directed). Rule: never stage another lane's hunks. The implementer must, BEFORE its first commit, (a) identify which hunks are foreign (`git diff apps/signal/src/initializers/initialize_socketio.rs`), (b) coordinate with the owning lane to commit or hand over the hunks; if irreconcilably entangled, record the paths here and escalate to the supervisor. If the foreign fix and this ticket's freshness re-stamp turn out to be the SAME fix, the implementer records that in the decision log and the ownership handoff happens in one commit named by the owning lane's ticket if it has one (otherwise supervisor assigns).
- The turn_secret follow-up (parent Risks) lives downstream of provisioning and is 286d's env wiring; this child does not touch TURN mint config.
