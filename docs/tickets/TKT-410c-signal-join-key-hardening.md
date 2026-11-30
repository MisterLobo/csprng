<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-410c — Signal join-ticket key hardening and bounded kid refresh

- **Type:** fix
- **Priority:** P1
- **Tags:** backend, security, crypto
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Child of:** [TKT-410](TKT-410-live-session-peer-discovery.md) — the parent live-session work. This is a LETTERED CHILD of TKT-410 (like TKT-410a): TKT-410 owns browser join/room membership, peer discovery, and the authoritative participant operand; this ticket owns ONLY join-ticket key-material posture and `kid` freshness in Signal.
- **Adjacent:** [TKT-410a](TKT-410a-real-media-negotiation.md) (real media, child of TKT-410 — no shared scope); [TKT-410b](TKT-410b-signal-disconnect-presence.md) (disconnect presence sibling — no shared paths); [TKT-207ah](TKT-207ah-presence-bridge.md) (presence bridge; consumed, not edited); [TKT-407](TKT-407-availability-slots-bearer-forwarding.md) (adjacent bearer-forwarding fix — no shared scope).
- **Link correction (2026-11-28, by addition):** the TKT-410b hyperlink on the line above is broken — the canonical file in `docs/tickets/` is [TKT-410b-disconnect-presence.md](TKT-410b-disconnect-presence.md) (resolved at HEAD `d24e04b1c6`). The stale link stays verbatim above under the append-only rule; this link supersedes it for navigation.

## Goal

A Signal server started without `CSPRNG_JOIN_TICKET_SECRET` is self-diagnosing in every posture: dev refuses or emits a loud, exactly-marked startup error instead of silently serving with no seeded `kid`, while production still refuses. The seeded join-ticket `kid` is re-anchored on a bounded interval derived from `jwks_max_age_secs` independently of `CSPRNG_DEV_ISSUER=1`, so a long-uptime server never rejects every ticket as stale. A failed refresh never downgrades validation to accepting unknown kids. No new env name is introduced and the production posture is unchanged.

## Requirements

- **R1 — No silent missing key material.** Absent `CSPRNG_JOIN_TICKET_SECRET` refuses or emits a loud startup error carrying the exact marker `JOIN_TICKET_SECRET_MISSING` even when `CSPRNG_DEV_ISSUER=1`. Any dev override is an explicit, documented, code-level opt-in seam that is ignored outside dev. Supersedes: none.
- **R2 — Bounded refresh independent of the dev flag.** The join-ticket `kid` seeded at `initialize_socketio.rs:182-190` is re-anchored on an interval bounded by `jwks_max_age_secs` (`apps/signal/src/rtc/signaling/mod.rs:336-337,367`) whether or not `CSPRNG_DEV_ISSUER=1`; the existing dev-only `TEST_JWKS` re-stamp at `:196-216` is not the sole refresh path. Supersedes: none.
- **R3 — Fail closed on refresh failure.** A failed refresh leaves `is_kid_stale`'s unknown-kid default of `true` (`auth.rs:382-392`) and the `StaleKid` refusal at `:182-187` intact; no fallback accepts an unrefreshed or unknown kid. Supersedes: none.
- **R4 — No new env name, production posture unchanged.** `CSPRNG_JOIN_TICKET_SECRET` remains the only key-material name; production still refuses on missing material, still uses real JWKS, and gains no in-memory or unsigned fallback. Supersedes: none.

## Background / context

All pins below were read-only verified at cut HEAD `857fde6f8` on 2026-11-27.

- Native dev Signal `.env` omitted `CSPRNG_JOIN_TICKET_SECRET` while Core signed with it. The venue was corrected manually in the gitignored `.env`; there is NO tracked change to preserve or copy into code.
- `apps/signal/src/initializers/initialize_socketio.rs:28-35`: `startup_refused(dev_enabled, secret_present) = !dev_enabled && !secret_present` tolerates missing material when `dev_enabled` is true.
- `apps/signal/src/initializers/initialize_socketio.rs:182-220`: the join-ticket kid is seeded only when material is `Some`, and the periodic re-stamp task is created only inside `if dev_enabled`. A dev server with no material therefore serves with no seeded kid.
- `apps/signal/src/rtc/signaling/auth.rs:182-187`: a connect with no viable kid returns `StaleKid`; `auth.rs:382-392`: `is_kid_stale` defaults unknown kids to stale and gates on `jwks_max_age_secs`.
- `apps/signal/src/rtc/signaling/mod.rs:336-337,367`: `jwks_max_age_secs` defaults to 3600, so a kid seeded once at startup lapses after one hour of uptime without a mint.
- Observable failure: a 200 handshake followed by `JoinError` on the subsequent join attempt, with no signal in the server log explaining the missing material.
- TKT-410's browser join work (sibling) makes this failure user-visible on every real session; this ticket repairs the server-side cause without touching TKT-410's files.

## Scope

- In scope:
  - Signal startup posture: loud/fail-closed handling of missing key material in dev, with an explicit documented override seam that is inert in production.
  - Signal `kid` refresh: a bounded interval derived from `jwks_max_age_secs`, independent of `CSPRNG_DEV_ISSUER=1`, using the existing cache/staleness seams.
  - Hermetic Rust fixture named in `## Implementation details`, plus this ticket's Decision log and index row.
- Out of scope / non-goals:
  - New env names, credential generation, key rotation ceremony, OpenBao changes, join-ticket signing algorithm/claim-set changes, and the 401 envelope — all unchanged.
  - Live venue runs, Tilt/K8s, port-forwards, real `.env` edits, and any test requiring a running Signal server or Core instance.
  - The dev-only `TEST_JWKS` mint route and its re-stamp task: retained as-is, not relied on for join-ticket kid freshness.
  - Disconnect presence ([TKT-410b](TKT-410b-signal-disconnect-presence.md)), `connect_error` UX ([TKT-410d](TKT-410d-socket-connect-error-ux.md)), browser join/peer discovery ([TKT-410](TKT-410-live-session-peer-discovery.md)), media leg ([TKT-410a](TKT-410a-real-media-negotiation.md)), and availability bearer forwarding ([TKT-407](TKT-407-availability-slots-bearer-forwarding.md)) — no shared paths.
  - **Link correction (2026-11-28, by addition):** canonical TKT-410b file is [TKT-410b-disconnect-presence.md](TKT-410b-disconnect-presence.md); the stale hyperlink on the line above is retained verbatim under the append-only rule and is superseded by this one.
- Interface boundaries (which half is whose):
  - `startup_refused` / `read_join_ticket_secret` / `seed_join_ticket_kid` (`initialize_socketio.rs:20-40,182-220`) — **this ticket's half** is the posture and refresh wiring; the env var name and claim set are owned by ADR-022b / TKT-207j and byte-identical.
  - `TicketValidator::is_kid_stale`, `cache_kid`, and `jwks_max_age_secs` (`auth.rs:382-419`, `mod.rs:336-337,367`) — **read-only consumed** for staleness and caching; this ticket reuses them, does not weaken them.
  - Core join-ticket verification (`apps/core/internal/server/auth_grpc_join_ticket.go`) — **read-only consumed**; Core signing stays unchanged.

## Reproduction

**Steps to reproduce**

1. Start native dev Signal with `CSPRNG_DEV_ISSUER=1` and no `CSPRNG_JOIN_TICKET_SECRET` in its `.env`.
2. Observe startup: no refusal and no loud marker; the `if let Some(material)` seed block is skipped, so no join-ticket kid is seeded.
3. A browser handshake succeeds (HTTP 200) and the first join attempt is refused with `StaleKid` / unknown kid at `auth.rs:182-187`, surfacing as a generic `JoinError`.
4. Separately, with material present, keep the server up for more than `jwks_max_age_secs` (3600) without a mint: the once-seeded kid is stale and all tickets are refused.

**Expected:** startup refuses or prints `JOIN_TICKET_SECRET_MISSING` in dev; the kid stays fresh past 3600 s; a failed refresh still refuses unknown kids.
**Actual:** silent tolerance, no seeded kid, 200-then-`JoinError`; long-uptime staleness.
**Reproduces on:** cut HEAD `857fde6f8`; hermetic simulation uses explicit `now` values, no real clock wait and no venue.

**The fix** — (a) extend the posture at `initialize_socketio.rs:28-35,182-190` so missing material is loud/fail-closed in dev too (with an explicit documented override seam), (b) add a bounded re-anchor of the join-ticket kid driven by `jwks_max_age_secs` outside the `if dev_enabled` block at `:196-216`, and (c) keep the refresh failure path fail-closed through `auth.rs:382-392`. No new env name.

## Implementation details

- **Startup marker (pinned).** The literal `JOIN_TICKET_SECRET_MISSING` is printed on stderr or returned as the refusal reason whenever material is absent, including dev; the dev override is a named code-level opt-in parameter on the posture function, documented at its definition, and forced to `false` whenever the posture is production. No new `CSPRNG_*` env name.
- **Refresh seam (pinned).** Reuse `seed_join_ticket_kid(validator, material, now)` at `initialize_socketio.rs:41-52` and `TicketValidator::cache_kid` at `auth.rs:395-400` with the existing `jwks_max_age_secs` accessor at `:419-420`; the interval is `jwks_max_age_secs / 2` (bounded, >0) and the task is spawned regardless of the dev flag. The dev-only `TEST_JWKS` re-stamp at `:196-216` remains untouched.
- **Hermetic fixture (pinned).** New `apps/signal/tests/rtc_join_ticket_key_hardening.rs` with top-level tests named exactly `missing_secret_is_loud_in_dev`, `dev_override_is_inert_in_prod`, `kid_stays_fresh_past_jwks_max_age`, `refresh_failure_keeps_unknown_kid_refused`, and `production_startup_posture_is_unchanged`. Each prints its marker with `println!` AFTER its assertions: `DEV_MISSING_SECRET_IS_LOUD=1`, `DEV_OVERRIDE_REFUSED_IN_PROD=1`, `KID_FRESH_PAST_MAX_AGE=1`, `REFRESH_FAILURE_REFUSES_UNKNOWN_KID=1`, `PROD_POSTURE_UNCHANGED=1`. Time is simulated with explicit `now` values; no `tokio::time::sleep`, wall clock wait, env census, or live service.
- **Shell form for every bar (pinned).** Each bar captures the test output first, then greps the printed marker with `grep -Fq`; no history scan and no literal-token env census.
- **Pass-1 fix pins (2026-11-28, added by addition; these constrain the implementer where they name a seam, and no landed line above is rewritten):**
  - **Legacy `startup_refused` is byte-identical and stays that way.** At HEAD `d24e04b1c6` it is `apps/signal/src/initializers/initialize_socketio.rs:33-35`, signature `pub fn startup_refused(dev_enabled: bool, secret_present: bool) -> bool`, body line exactly `    !dev_enabled && !secret_present`. This ticket does NOT change it. The legacy suite `apps/signal/tests/rtc_join_ticket_seeding.rs:20-21` asserts `!startup_refused(true,false)` and `!startup_refused(true,true)`; AC6 guards the exact source bytes and AC7 requires that suite to stay green.
  - **New dev-loud decision seam (a SEPARATE function, pinned).** `pub fn join_ticket_startup_diagnostic(dev_enabled: bool, secret_present: bool, dev_loud_override: bool) -> Option<&'static str>` — pure: no env read, no clock read, no IO. It returns `Some("JOIN_TICKET_SECRET_MISSING: CSPRNG_JOIN_TICKET_SECRET is unset")` exactly when `dev_enabled && !secret_present && !dev_loud_override`, and `None` otherwise (including every production posture and the explicit override). The hermetic fixture `missing_secret_is_loud_in_dev` (AC1) calls this function with explicit booleans, asserts the full `Some`/`None` truth table, then prints `DEV_MISSING_SECRET_IS_LOUD=1` AFTER its assertions; the real startup initializer calls the SAME function and writes the returned string to stderr before continuing. No second env name, no silent dev tolerance, no change to the production refusal at `:178-180`.
  - **Bounded refresh decision seam (pure, pinned).** `pub fn join_ticket_refresh_due(now: u64, last_stamp: u64, max_age_secs: u64) -> bool` — pure and dev-independent by construction (no dev-flag parameter, no clock read, no IO). Let `interval = if max_age_secs == 0 { 1 } else { max_age_secs / 2 + max_age_secs % 2 }` (ceiling of half the age, always > 0); return `true` iff `now >= last_stamp && now - last_stamp >= interval`. The hermetic fixture `kid_stays_fresh_past_jwks_max_age` (AC3) drives this function with explicit `now`, `last_stamp` and `max_age_secs = 3600`, asserting the boundary at half-age with no `dev_enabled` input and no `tokio::time::sleep`.
  - **Dev-independent task wiring (pinned).** The startup initializer spawns the periodic join-ticket re-anchor task OUTSIDE the `if dev_enabled { ... }` block — after that block closes at `initialize_socketio.rs:219` and before `SocketIo::builder()` — on every startup regardless of `CSPRNG_DEV_ISSUER`. Each tick reads `now`, calls `join_ticket_refresh_due(now, last_stamp, state.validator.jwks_max_age_secs())`, and on `true` calls `seed_join_ticket_kid(state.validator.as_ref(), material, now)` and advances `last_stamp`. The dev-only `TEST_JWKS` re-stamp task inside `if dev_enabled` stays untouched and is NOT the join-ticket refresh path. AC9's source-needle bar fails unless that decision call exists outside the dev block.
  - **Stale-pin re-anchors at HEAD `d24e04b1c6` (byte evidence; landed text above is not edited).** `seed_join_ticket_kid` is at `initialize_socketio.rs:44-51` — signature at `:45`, body `    validator.cache_kid(JOIN_TICKET_KID, material, now);` at `:50`, closing `}` at `:51` — not the `:41-52` pin above. The dev re-stamp/task block is at `:198-219` — comment starts `:198`, `let interval_secs = state.validator.jwks_max_age_secs() / 2;` at `:205`, `re_stamp_test_jwks(task_validator.as_ref(), now);` at `:216`, block closing `}` at `:219` — not the `:196-216` pin above. These re-anchored spans are the implementer's authority; the earlier spans stand as landed history.

## Plan

1. Implementer lands the startup posture and bounded refresh under `Refs: TKT-410c` with explicit pathspecs, no reformatting of untouched Signal code.
2. Implementer adds the named hermetic fixture in the same logical slice and pastes outputs into `## Verification`.
3. Implementer runs AC1–AC5 locally; testing agent re-runs the scoped suite with coverage; QA runs static analysis and the non-author review.
4. QA gate (owner: testing + QA agents + team lead): run the scoped Rust suite with coverage and `cargo clippy -p signal --all-targets -- -D warnings`, then have `backend-lead` (non-author) perform the QA-stage code review — seven criteria, `A` floor, grade plus per-criterion findings recorded in `## Audit`. `devops-qa` then runs `node scripts/gate-doc-integrity.mjs --quiet` as the FINAL read-only gate.
5. Lead close-out (owner: `backend-lead`): verify 100% ACs ticked, all commits landed with `Refs: TKT-410c`, QA and the `A`/`A+` review row cited from `## Audit`; record the verdict and full commit SHAs, and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. Rows are append-only: new dated rows supersede, never rewrite existing rows.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut as sibling `TKT-410c` (fix, P1), NOT folded into TKT-410 and NOT a TKT-207 lettered child; no new env name | User ruling 2026-11-27: "not necessarily 410 but could be sibling ticket instead". `startup_refused` at `initialize_socketio.rs:28-35` tolerates missing material under `CSPRNG_DEV_ISSUER=1`, the seed at `:182-190` is skipped, and the only re-stamp at `:196-216` is dev-gated; `auth.rs:182-187,382-392` then refuses every ticket. P1 matches a live-path correctness defect for real callers. No new env name is pinned because a second name would split custody of the same key material. | Folding into TKT-410 rejected: different lane, different close bar, and the user explicitly allowed siblings. Introducing a new env name rejected: two names for one key would invite divergent custody. Copying the corrected gitignored `.env` value into tracked code rejected: credential in code and a forbidden secret commit. Editing the gitignored venue rejected: it is already corrected manually and no tracked change exists. Dropping the dev issuer flag rejected: it is owned by TKT-207j and out of scope here. |
| 2026-11-27 | Scope boundary: sibling of TKT-410; dev override is an explicit code-level seam, not a new env var | A loud marker plus a fail-closed default fixes the reported misconfiguration without creating a second configuration channel; the production posture is already correct and must stay unchanged. The bounded refresh reuses `jwks_max_age_secs` (`mod.rs:336-337,367`) rather than inventing a second TTL. | Relying on the dev-only `TEST_JWKS` re-stamp for join tickets rejected: it does not exist when the dev flag is off and is not the join-ticket key. Accepting unknown kids on refresh failure rejected: destroys the fail-closed verification the repo relies on. Touching TKT-411 (another lane's nats-nui ticket at `7ba83829f`) or TKT-407's bearer forwarding rejected: unrelated scopes. |
| 2026-11-27 | **Rename by addition — numeric ID released for reuse:** this ticket is now `TKT-410c`, a lettered child of TKT-410; the former numeric ID `TKT-413` is deliberately released for reuse under the user's 2026-11-27 ruling that "412, 413, 414 should be renamed so can be reused for other purposes" | `git mv` preserved the cut history as a rename; the only content edits are the ID/title, header cross-references and this appended row — every other landed byte is unchanged. TKT-410's reciprocal cross-reference is owned by a separate pre-flight lane during this pass and is not claimed as updated here. | Keeping a closed `TKT-413` file rejected: the uniqueness gate maps every non-lettered TKT-NNN file to an ID, so the number would stay occupied. Rewriting landed rows rejected: append-only. Editing TKT-410 rejected: another lane owns it. |
| 2026-11-28 | **Pass-1 pre-flight fix set — additive only; Status stays `draft` and all ACs stay unticked.** B1: keep `startup_refused` byte-identical (`initialize_socketio.rs:33-34`, body exactly `    !dev_enabled && !secret_present`); put the new dev-loud behavior in a SEPARATE pure function `join_ticket_startup_diagnostic(dev_enabled, secret_present, dev_loud_override) -> Option<&'static str>` called by AC1's fixture and by the real startup path; add AC6 source-byte guard and AC7 requiring `cargo test -p signal --test rtc_join_ticket_seeding` to stay green. B2: add AC8 positive source-needle guard for the exact literal `JOIN_TICKET_SECRET_MISSING`. B3: pin pure `join_ticket_refresh_due(now, last_stamp, max_age_secs) -> bool`, re-scope AC3 to it, add AC9 requiring the call after the `if dev_enabled` block closes. B4/L1: append corrected `TKT-410b-disconnect-presence.md` links at the Adjacent and out-of-scope lines with dated supersession notes; stale links retained verbatim. B5/L2: disclose the vacuous 0-file cut-time scope-clarity green and name the staged ticket-scoped form; full-corpus `REGRESSION=1` is solely foreign TKT-353 (F4). L4: the numeric-ID release is NOT true of committed state — `docs/tickets/TKT-413-signal-join-key-hardening.md` still resolves at HEAD `d24e04b1c6` and its deletion is a foreign uncommitted change; the task's `e6cf8c6ef` is an ancestor, not this HEAD. Stale pins re-anchored with byte evidence: `seed_join_ticket_kid` `:44-51` (not `:41-52`), dev re-stamp `:198-219` (not `:196-216`). | Legacy `startup_refused` is a TKT-207u seam and its two dev assertions at `rtc_join_ticket_seeding.rs:20-21` are landed evidence; byte-identical retention repairs the posture without breaking a sibling suite or rewriting landed assertions. A pure diagnostic and a pure due-decision seam make AC1/AC3 hermetic, deterministic and stub-resistant, and keep the dev override fail-closed in production by construction. Source needles (AC6, AC8, AC9) catch literal and wiring drift that a fixture token alone cannot: the marker literal and the refresh call are both absent at HEAD, so those bars are RED until implemented. Append-only link and pin corrections preserve landed history while making navigation current. The 0-file scan proved nothing, so the staged single-ticket form is named as the real bar; the foreign TKT-353 regression is reported, never repaired. The ID-release claim is disclosed rather than asserted because uniqueness is a property of committed files, and the deletion is another lane's uncommitted work. | Changing the `startup_refused` signature or repinning the legacy test's asserts rejected: breaks a sibling suite and rewrites landed evidence for no gain. Printing the marker only inside the fixture rejected: stub-passable and vacuous. Relying on the dev-only `TEST_JWKS` re-stamp rejected: absent when the dev flag is off. Rewriting the stale links or stale line pins in place rejected: append-only. Treating the 0-file `REGRESSION=0` as proof rejected: vacuous. Staging foreign deletions or repairing TKT-353 rejected: another lane's scope. Adding a new `CSPRNG_*` env name rejected: out of scope and splits custody of one key. |
| 2026-11-28 | **Pass-2 dual pre-flight ACCEPT → promote `draft → open` (PM cutter only, no implementation, dispatch, QA, close or push).** Verdicts at HEAD `aeee577a586a53cb31b7297a9347def0dcf6ca44` (technical re-verified at current tree): `backend-lead` ACCEPT, implementation-detail grade **B+**; `backend-qa` ACCEPT, grade **A−**. Pass count **2 of 10** (pass 1: technical C+, lifecycle B, HOLD; pass 2: dual ACCEPT after the additive B1–B5 and L1/L2/L4 fix set recorded in the prior row). Non-blocking residuals carried forward: AC9 awk nested-brace false-green window, AC1/AC3 fixture source-needles absent pre-implementation, off-by-one `:198` → `:197` re-anchor, interval pin `/2` vs ceiling drift, and numeric-ID release pending a foreign uncommitted deletion. `Status: draft → open` and the TKT-410c README status cell flip to `open` ride this commit with all 9 AC boxes unticked; dispatch of the build is a SEPARATE user ruling, not granted by promotion. No ADR change and no new env name authorized. | The pre-flight loop ran exactly two read-only lanes per pass; both halves returned ACCEPT at the same HEAD, which is the draft→open auto-promotion condition in `AGENTS.md` and `docs/house-rules.md`. Pass 1 was a HOLD (technical C+, lifecycle B) whose findings were folded by addition in the prior row; pass 2 re-read the tree at `aeee577a` and cleared both lanes. These pre-flight grades are document grades: the impl-detail floor is B− and the code-review A floor applies to delivered code at QA, not to this promotion. The listed residuals are non-blocking because the AC pass bars stay mechanically checkable and fail-closed and both grades sit above their floors. Promotion is only a lifecycle flip — ACs stay unticked until the built slice passes QA, dispatch remains the user's explicit ruling, ADR acceptance stays user-only, and the numeric-ID release is disclosed as pending rather than asserted while the deletion is another lane's uncommitted work. | Closing or marking `done` rejected: no build, no QA gates, 9/9 ACs unticked. Advancing to `in-progress`/`qa` rejected: no dispatch ruling and no landed slice. Keeping `draft` rejected: both halves ACCEPT at one HEAD. Ticking any AC on promotion rejected: bars are run at close. Treating the residuals as blocking rejected — grades are above floors and gates are mechanically green — and fixing them in this pass rejected as out-of-scope PM work. Editing an ADR, introducing a new `CSPRNG_*` env name, staging the foreign numeric-ticket deletions, or dispatching the implementer rejected: each is a separate ruling or another lane's scope. |

## Acceptance criteria

- [x] **AC1 — Missing key material is loud in dev (R1).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_join_ticket_key_hardening missing_secret_is_loud_in_dev -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'DEV_MISSING_SECRET_IS_LOUD=1' && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC2 — The dev override is inert in production (R1).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_join_ticket_key_hardening dev_override_is_inert_in_prod -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'DEV_OVERRIDE_REFUSED_IN_PROD=1' && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC3 — The kid stays fresh past the old 3600 s window (R2).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_join_ticket_key_hardening kid_stays_fresh_past_jwks_max_age -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'KID_FRESH_PAST_MAX_AGE=1' && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC4 — Refresh failure never admits an unknown kid (R3).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_join_ticket_key_hardening refresh_failure_keeps_unknown_kid_refused -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'REFRESH_FAILURE_REFUSES_UNKNOWN_KID=1' && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC5 — The production startup posture is unchanged (R4).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_join_ticket_key_hardening production_startup_posture_is_unchanged -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'PROD_POSTURE_UNCHANGED=1' && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC6 — `startup_refused` is byte-identical to the landed seam (R1, B1).** Pass bar:
  ```
  f=apps/signal/src/initializers/initialize_socketio.rs
  grep -Fq -- 'pub fn startup_refused(dev_enabled: bool, secret_present: bool) -> bool' "$f" || exit 1
  grep -Fq -- '    !dev_enabled && !secret_present' "$f" || exit 1
  echo OK
  ```
  → exit 0, output `OK`. Both needles are the exact HEAD bytes at `:33-34`.
- [x] **AC7 — The legacy join-ticket seeding suite stays green (R1, B1).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_join_ticket_seeding -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'RTC_JOIN_TICKET_UNSET_REFUSES_START' && echo OK
  ```
  → exit 0, output `OK`. Whole-file run (no `-t` filter), so an absent or renamed legacy test yields a missing token; both legacy dev assertions at `:20-21` must keep passing.
- [x] **AC8 — The exact failure-marker literal is present in source (R1, B2).** Pass bar:
  ```
  f=apps/signal/src/initializers/initialize_socketio.rs
  grep -Fq -- 'JOIN_TICKET_SECRET_MISSING' "$f" && echo OK
  ```
  → exit 0, output `OK`. This is a positive fail-closed source-byte guard in addition to AC1's fixture token; the literal is ABSENT at HEAD, so the bar is RED until the implementer lands it.
- [x] **AC9 — The refresh decision is wired outside the dev block (R2, B3).** Pass bar:
  ```
  f=apps/signal/src/initializers/initialize_socketio.rs
  awk '
    /if dev_enabled \{/ { indev=1 }
    indev && /^[[:space:]]*\}/ { indev=0; closebrace=NR }
    /join_ticket_refresh_due\(/ { n++; call=NR }
    END { if (n>=2 && closebrace>0 && call>closebrace) print "OK"; else exit 1 }
  ' "$f" | grep -Fq -- 'OK'
  ```
  → exit 0, output `OK`. Requires a definition plus a call site (`n>=2`) whose last occurrence is AFTER the `if dev_enabled` block closes; it fails with no call, with the only call inside the dev block, and with a call placed before the block.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1–AC5 → cd apps/signal && cargo test -p signal --test rtc_join_ticket_key_hardening <case> -- --nocapture → exit 0 + marker
```

The named fixture file is absent at cut by design, so AC1–AC5 are necessarily RED until the implementer creates it; that is the fail-closed anchor. Cut-time read-only gates: doc-integrity `--quiet` REGRESSION=0, ticket-uniqueness 0 duplicates, ticket-index-order 0 violations, required-sections PASS, scope-clarity `--staged --quiet` REGRESSION=0, session stamp order/future PASS. No box is ticked at cut.

**Cut-time verification disclosure (2026-11-28, by addition — supersedes the reading of the sentence above, not the sentence itself):** the cut-time `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` returned `REGRESSION=0` while scanning **0 ticket files** because the cut commit staged no ticket path; that green was vacuous. The non-vacuous ticket-scoped form is: stage only this ticket with `git add -- docs/tickets/TKT-410c-signal-join-key-hardening.md`, then run `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` and require the summary to say `1 ticket file(s) scanned` together with `TOTALS REGRESSION=0` and `VERDICT: PASS`. The full-corpus form `node scripts/gate-ticket-scope-clarity.mjs` was also run at this HEAD: it reports `TOTALS REGRESSION=1 HISTORICAL-DISCLOSED=366`, and the single REGRESSION is `[F4] docs/tickets/TKT-353-readonly-preconfigured-fields.md — no ## Implementation details section`. That file is a foreign, untracked lane's ticket: it is out of this ticket's scope, is not staged by this pass, and is not repaired here. This pass re-runs the staged form with this ticket actually staged, so its green is non-vacuous.

**Implementer verification (2026-11-28, by addition — `backend-dev`).** All bars below were re-executed by this lane at HEAD `52e64f28c91680715c9125b7a6258fa7f61a294e`, not copied from the implementer's report. The shared tree also carries a foreign, uncommitted `println!("state: {:#?}", state);` in `initialize_socketio.rs`; it was never staged and matches none of the needles or awk patterns below, so it does not affect any bar result.

Landing commit `52e64f28c91680715c9125b7a6258fa7f61a294e` — `fix(signal): harden join-ticket startup and bounded kid refresh`, footer verbatim `Refs: TKT-410c` (`%B` = subject, blank line, footer). File list from `git show --name-status`: `apps/signal/src/initializers/initialize_socketio.rs` modified, **+98** lines; `apps/signal/tests/rtc_join_ticket_key_hardening.rs` added (new), **+160** lines. No other path in that commit.

**AC bars — all nine re-run, each on its own bar:**

- AC1 — exit 0, output `OK` (`missing_secret_is_loud_in_dev`, marker `DEV_MISSING_SECRET_IS_LOUD=1`).
- AC2 — exit 0, output `OK` (`dev_override_is_inert_in_prod`, marker `DEV_OVERRIDE_REFUSED_IN_PROD=1`).
- AC3 — exit 0, output `OK` (`kid_stays_fresh_past_jwks_max_age`, marker `KID_FRESH_PAST_MAX_AGE=1`).
- AC4 — exit 0, output `OK` (`refresh_failure_keeps_unknown_kid_refused`, marker `REFRESH_FAILURE_REFUSES_UNKNOWN_KID=1`).
- AC5 — exit 0, output `OK` (`production_startup_posture_is_unchanged`, marker `PROD_POSTURE_UNCHANGED=1`).
- AC6 — exit 0, output `OK`; both exact needles found in `initialize_socketio.rs`: `pub fn startup_refused(dev_enabled: bool, secret_present: bool) -> bool` and body `    !dev_enabled && !secret_present` (source bytes at `:33-34`), so `startup_refused` is byte-identical to the landed seam.
- AC7 — exit 0, output `OK`; whole-file legacy run `cargo test -p signal --test rtc_join_ticket_seeding -- --nocapture` → `test result: ok. 3 passed; 0 failed`, marker `RTC_JOIN_TICKET_UNSET_REFUSES_START` present.
- AC8 — exit 0, output `OK`; positive source needle `JOIN_TICKET_SECRET_MISSING` present in `initialize_socketio.rs` (diagnostic string at `:57`).
- AC9 — **verbatim bar** `awk '...' "$f" | grep -Fq -- 'OK'` exits **0** but prints **nothing**: `grep -Fq` consumes the `OK` its stdin supplies and emits no stdout. That is the pinned bar's declared shape, not a silent failure. Run separately, the underlying awk prints `OK` and exits 0. Both recorded honestly: verbatim = exit 0 / stdout empty; awk alone = `OK` / exit 0. The call at `:308` follows the `if dev_enabled` block close at `:278`, and the refresh task (`:280-317`) sits before `SocketIo::builder()` at `:320`.

**Full fixture / legacy suite:** `cargo test -p signal --test rtc_join_ticket_key_hardening -- --nocapture` → `test result: ok. 5 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out`, with all five markers in that single run: `DEV_MISSING_SECRET_IS_LOUD=1`, `DEV_OVERRIDE_REFUSED_IN_PROD=1`, `KID_FRESH_PAST_MAX_AGE=1`, `REFRESH_FAILURE_REFUSES_UNKNOWN_KID=1`, `PROD_POSTURE_UNCHANGED=1`. Legacy `rtc_join_ticket_seeding` suite: `3 passed; 0 failed`.

**Pure seams (source + fixture assertions):** `join_ticket_startup_diagnostic(dev_enabled, secret_present, dev_loud_override)` returns `Some("JOIN_TICKET_SECRET_MISSING: CSPRNG_JOIN_TICKET_SECRET is unset")` only for `(true, false, false)` and `None` for the other seven rows of the truth table (fixture asserts all eight; AC2/AC5 assert the production rows and the override). `join_ticket_refresh_due` uses `join_ticket_refresh_interval` (`:84-90`), the ceiling of half the age with `max_age_secs = 0 → 1`, as the single source of truth shared by the decision and the ticker period. Fixture assertions: exact-interval boundary `!due(boot+interval-1, boot, 3600)` / `due(boot+interval, boot, 3600)`, `!due(boot, boot, 3600)`; backward clock never refreshes (`!due(boot, second_refresh, max_age)`); zero-age bound `!due(6, 6, 0)` / `due(7, 6, 0)`. Dev override `JOIN_TICKET_DEV_LOUD_OVERRIDE` is a `false` code constant (no new `CSPRNG_*` name) and is inert in production by construction: `join_ticket_startup_diagnostic(false, *, *)` is `None` for every override value, while the legacy `startup_refused` refusal truth table is unchanged (AC5). No new env name — the only `CSPRNG_*` names in the changed files are `CSPRNG_DEV_ISSUER` and `CSPRNG_JOIN_TICKET_SECRET`.

**Gates (all exit 0):** `cargo fmt --check -p signal` → 0; `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS REGRESSION=0 ...` / `VERDICT: PASS`; `node scripts/gate-done-ac-ticked.mjs --quiet` → `REGRESSION=0` / `VERDICT: PASS`; `node scripts/gate-audit-placeholder.mjs --quiet` → `REGRESSION=0` / `VERDICT: PASS`; `node scripts/gate-ticket-uniqueness.mjs` → `0 duplicates` / `VERDICT: PASS`; `node scripts/gate-ticket-index-order.mjs --quiet` → `VIOLATIONS=0` / `VERDICT: PASS`.

**Disclosure:** `cargo clippy -p signal --all-targets -- -D warnings` exits **101**, failing **only** on two pre-existing findings in files the implementer commit did not touch — `apps/signal/src/rtc/signaling/auth.rs:167` (`clippy::manual_contains`) and `apps/signal/tests/rtc_presence_bridge.rs:312-313` (`clippy::doc_lazy_continuation`, two lines). Adding only those two lint classes as allowed (`-A clippy::manual_contains -A clippy::doc_lazy_continuation`) makes the same scoped run exit **0** with `Finished dev profile`; neither finding is in this ticket's scope and neither is repaired here. No live venue, port-forward, Tilt/K8s, wall-clock wait or `tokio::time::sleep` was used: every assertion is driven by explicit booleans/timestamps against pure seams, and no Signal/Core service was started.

**Testing-gate verification (2026-11-28, by addition — `backend-testing`).** This gate made NO code changes. Every bar below was re-executed here at HEAD `8b19ca911722e19cf8e271878655f738d998033f`, not copied from an earlier report. The shared tree carries foreign uncommitted paths (including the `println!("state: {:#?}", state);` line in `initialize_socketio.rs`); this gate stages only the ticket by explicit pathspec and leaves every foreign path untouched. That line matches none of the needles or awk patterns below and affects no bar result.

Redaction note (honesty about the verbatim claim): the two captured `Running tests/...` lines below had their machine-specific absolute build-artifact path prefix shortened to the repo-relative form `target/debug/deps/...` so the committed ticket satisfies `scripts/gate-path-leak.mjs` (P1/P5). Nothing else was altered — test names, pass/fail counts, markers, and exit codes are reproduced exactly as observed.

Full hardening suite, verbatim:

```
$ cd apps/signal && cargo test -p signal --test rtc_join_ticket_key_hardening -- --nocapture 2>&1
    Finished `test` profile [unoptimized + debuginfo] target(s) in 1.56s
     Running tests/rtc_join_ticket_key_hardening.rs (target/debug/deps/rtc_join_ticket_key_hardening-bb9cef9f86b065fe)

running 5 tests
DEV_MISSING_SECRET_IS_LOUD=1
PROD_POSTURE_UNCHANGED=1
test missing_secret_is_loud_in_dev ... ok
test production_startup_posture_is_unchanged ... ok
DEV_OVERRIDE_REFUSED_IN_PROD=1
test dev_override_is_inert_in_prod ... ok
KID_FRESH_PAST_MAX_AGE=1
test kid_stays_fresh_past_jwks_max_age ... okREFRESH_FAILURE_REFUSES_UNKNOWN_KID=1

test refresh_failure_keeps_unknown_kid_refused ... ok

test result: ok. 5 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.00s

=== EXIT: 0 ===
```

All five markers present in that single run: `DEV_MISSING_SECRET_IS_LOUD=1`, `DEV_OVERRIDE_REFUSED_IN_PROD=1`, `KID_FRESH_PAST_MAX_AGE=1`, `REFRESH_FAILURE_REFUSES_UNKNOWN_KID=1`, `PROD_POSTURE_UNCHANGED=1` (the last two prints interleaved in the parallel capture; both are present). Legacy suite verbatim:

```
$ cd apps/signal && cargo test -p signal --test rtc_join_ticket_seeding -- --nocapture 2>&1
    Finished `test` profile [unoptimized + debuginfo] target(s) in 0.43s
     Running tests/rtc_join_ticket_seeding.rs (target/debug/deps/rtc_join_ticket_seeding-1d424599f7011c07)

running 3 tests
RTC_JOIN_TICKET_DEV_ROUTE_SUPPRESSED_WHEN_FLAG_UNSET
test dev_route_suppressed_when_flag_unset ... ok
RTC_JOIN_TICKET_UNSET_REFUSES_START
test unset_secret_with_flag_unset_refuses_startup ... ok
RTC_JOIN_TICKET_SEEDED_KID_VERIFIES
test seeded_kid_verifies_core_minted_ticket_shape ... ok

test result: ok. 3 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.00s

=== EXIT: 0 ===
```

Marker `RTC_JOIN_TICKET_UNSET_REFUSES_START` present — no-collateral-regression proof.

Each named case was run individually through its verbatim AC bar (test run captured first, marker grepped with `grep -Fq`, then `echo OK`):

```
AC1  missing_secret_is_loud_in_dev                  -> OK  (exit 0), marker DEV_MISSING_SECRET_IS_LOUD=1
AC2  dev_override_is_inert_in_prod                  -> OK  (exit 0), marker DEV_OVERRIDE_REFUSED_IN_PROD=1
AC3  kid_stays_fresh_past_jwks_max_age              -> OK  (exit 0), marker KID_FRESH_PAST_MAX_AGE=1
AC4  refresh_failure_keeps_unknown_kid_refused      -> OK  (exit 0), marker REFRESH_FAILURE_REFUSES_UNKNOWN_KID=1
AC5  production_startup_posture_is_unchanged        -> OK  (exit 0), marker PROD_POSTURE_UNCHANGED=1
```

AC6–AC9, verbatim bars:

```
AC6  -> OK  (exit 0); both exact needles present: 'pub fn startup_refused(dev_enabled: bool, secret_present: bool) -> bool' and body '    !dev_enabled && !secret_present'
AC7  -> OK  (exit 0); whole-file legacy run, marker RTC_JOIN_TICKET_UNSET_REFUSES_START present, 3 passed; 0 failed
AC8  -> OK  (exit 0); positive source needle JOIN_TICKET_SECRET_MISSING present in initialize_socketio.rs
AC9  verbatim bar (awk | grep -Fq -- 'OK') -> exit 0, stdout EMPTY: grep -Fq consumes the OK its stdin supplies
AC9  underlying awk run alone               -> stdout 'OK', exit 0
```

AC9 is recorded honestly in both forms: the pinned verbatim bar exits 0 with empty stdout (that is its declared shape, not a silent failure), and the underlying awk prints `OK` and exits 0. No stdout `OK` is claimed for the verbatim form.

Gates, verbatim summaries (all exit 0):

```
node scripts/gate-doc-integrity.mjs --quiet      -> TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=308  PLACEHOLDER=1  UNDATED=1 ; VERDICT: PASS
node scripts/gate-done-ac-ticked.mjs --quiet     -> TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59 ; VERDICT: PASS
node scripts/gate-audit-placeholder.mjs --quiet  -> TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43 ; VERDICT: PASS
node scripts/gate-ticket-uniqueness.mjs          -> PASS — 702 ticket files, 402 unique numeric IDs, 0 duplicates ; VERDICT: PASS
node scripts/gate-ticket-index-order.mjs --quiet -> TOTALS SCANNED=702 SKIPPED=62 VIOLATIONS=0 ; VERDICT: PASS
```

Disclosure (not fixed here): `cargo clippy -p signal --all-targets -- -D warnings` has two pre-existing findings in files this landing did not touch — `apps/signal/src/rtc/signaling/auth.rs:167` (`clippy::manual_contains`) and `apps/signal/tests/rtc_presence_bridge.rs:312-313` (`clippy::doc_lazy_continuation`). Both are foreign to TKT-410c and are carried forward as follow-ups, not repaired by this gate. No live venue was used or required: both suites are hermetic (explicit booleans and timestamps against pure seams), and no Signal/Core service, port-forward or Tilt/K8s resource was started.

Count summary: hardening suite 5 passed / 0 failed; legacy suite 3 passed / 0 failed; AC1–AC9 all green (AC1–AC8 `OK` exit 0; AC9 verbatim exit 0 with empty stdout, awk alone `OK`); five gates all REGRESSION=0 / PASS. Status remains `open` and no code-review grade is issued by this gate.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-28 | backend-testing | QA gate: scoped Rust suites with coverage — recorded at `9d409895813a595b642c9a6b843d554bf4b3656a` | PASS — hardening suite 5 passed / 0 failed; legacy suite 3 passed / 0 failed; AC1–AC9 all green; five gates REGRESSION=0 / PASS. Full verbatim evidence in the backend-testing row below and in `## Verification`. |
| 2026-11-28 | backend-qa | Static gate: Rust toolchain and added-line audit — recorded at `2137b96bb196d274e0231fe6b61c43fdf8ecc8dc` | PASS — `cargo fmt --check -p signal` exit 0; scoped clippy with two pre-existing foreign allows exit 0; `cargo check -p signal --tests` exit 0; literal `-D warnings` exit 101 only on two foreign findings carried forward; five gates REGRESSION=0 / PASS. Full evidence in the backend-qa row below. |
| 2026-11-28 | backend-lead | **Code review (QA stage) — grade A** — recorded at `4a02a590f199a395d6b934e33c40c69d821d7e4d` | VERDICT grade A (house scale A+..F; A floor passed): A Quality, B Pragmatic, C Secure, D Production-grade, E Testability, F Goal & Scope, G Hygiene/currency each carry `file:line` and command evidence in the independent non-author review row below. Close performs no re-grade. |
| 2026-11-28 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** — recorded at `a6b13e552b2990bb02ce2a949bf1609e91a1b50d` | exit 0; REGRESSION=0, HISTORICAL-DISCLOSED=308, PLACEHOLDER=1, UNDATED=1; VERDICT: PASS; nothing under `docs/` modified. |
| 2026-11-28 | backend-lead | Close verdict + commits: nine committed slices with footer `Refs: TKT-410c`, full SHAs enumerated in the appended close-verdict row | ACs 9/9 ticked, Status open → done; grade A review at `4a02a590f199a395d6b934e33c40c69d821d7e4d` cited; this close commit carries the same footer. |
| 2026-11-28 | backend-dev | Implementation commit `52e64f28c91680715c9125b7a6258fa7f61a294e` — `fix(signal): harden join-ticket startup and bounded kid refresh` | Implementation — join-ticket startup and bounded kid refresh; files `apps/signal/src/initializers/initialize_socketio.rs` (+98), `apps/signal/tests/rtc_join_ticket_key_hardening.rs` (+160, new); footer `Refs: TKT-410c`. Implementer evidence in `## Verification` above. No code-review grade — the QA-stage review and close verdict remain separate lead-owned gates. |
| 2026-11-28 | backend-testing | Testing gate: scoped Rust suites with coverage + AC1–AC9 verbatim bars | Testing gate — Rust suites and all 9 AC bars — PASS; hardening 5 passed / 0 failed, legacy 3 passed / 0 failed, AC1–AC9 all green, five gates REGRESSION=0 / PASS. No code-review grade issued by this gate; Status stays `open`. Verbatim evidence in `## Verification` above. |
| 2026-11-28 | backend-qa | Static gate — Rust toolchain and added-line audit | Static gate PASS — Rust toolchain: `cargo fmt --check -p signal` exit 0; scoped `cargo clippy -p signal --all-targets -- -D warnings -A clippy::manual_contains -A clippy::doc_lazy_continuation` exit 0; literal `-D warnings` exit 101 failing ONLY on two pre-existing foreign findings the delivered commit did not touch (`apps/signal/src/rtc/signaling/auth.rs:167` clippy::manual_contains and `apps/signal/tests/rtc_presence_bridge.rs:312-313` clippy::doc_lazy_continuation, two lines), carried forward as follow-ups; `cargo check -p signal --tests` exit 0. Added-line audit: `startup_refused` byte-identical (`!dev_enabled && !secret_present`, AC6); pure seams `join_ticket_startup_diagnostic`, `join_ticket_refresh_due`, `join_ticket_refresh_interval` have no env read, clock read or IO; exact literal `JOIN_TICKET_SECRET_MISSING: CSPRNG_JOIN_TICKET_SECRET is unset` returned only for `dev && !secret && !override`, `None` otherwise; refresh interval is the ceiling of half the max-age (`max_age_secs = 0` maps to 1); re-anchor task spawned after the `if dev_enabled` block closes at `:278` and before `SocketIo::builder()` at `:320`, with the `join_ticket_refresh_due` call at `:308`; production startup posture unchanged; no new env name, credential or PII; legacy suite untouched. AC1–AC9 re-executed green (AC9 verbatim bar exit 0 with empty stdout, underlying awk prints `OK`). Five gates all REGRESSION=0 / PASS: doc-integrity `--quiet`, done-ac-ticked, audit-placeholder, ticket-uniqueness (0 duplicates), ticket-index-order (0 violations). No code-review grade issued by this gate; Status stays `open`. |
| 2026-11-28 | backend-lead | **Code review (QA stage, independent non-author reviewer): landing `52e64f28c91680715c9125b7a6258fa7f61a294e`** | VERDICT **grade A** (house scale A+..F; A floor passed). Preconditions: delivered slice fully committed at `52e64f28c` with footer `Refs: TKT-410c` (two files, +98/+160, pure additive, 98 added/0 removed in source); toolchain evidence committed at `9d4098958` (testing) and `2137b96bb` (static); the one foreign uncommitted line `println!("state: {:#?}", state);` (working-tree `:223`, another lane, never staged, matches no needle or AC bar) is disclosed and left to its owner, and this review is scoped to the committed landing. **A Quality** — pure seams at `initialize_socketio.rs:51-61` (diagnostic) and `:84-99` (interval plus due decision) are documented `#[must_use]`, env/clock/IO-free, no dead code; `cargo fmt --check -p signal` exit 0 (static row); no reformat of untouched lines. **B Pragmatic** — smallest change that meets the Goal: separate diagnostic keeps legacy `startup_refused` byte-identical, one shared `join_ticket_refresh_interval` drives both decision and ticker period, no drive-by refactor or speculative abstraction. **C Secure** — exact literal `JOIN_TICKET_SECRET_MISSING: CSPRNG_JOIN_TICKET_SECRET is unset` returned only for `(true,false,false)` at `:56-57` and `None` for the other seven truth-table rows; no new `CSPRNG_*` name (only pre-existing `CSPRNG_DEV_ISSUER` and `CSPRNG_JOIN_TICKET_SECRET`), override is a `false` code constant at `:42`; no key material in any log string; missing material seeds no key (seed guarded at `:240-246`, refresh task early-returns at `:297-299`) so the unknown-kid stale default and `StaleKid` refusal stand; production refusal unchanged. **D Production-grade** — two modes exercised: hermetic mode (five tests drive explicit booleans/timestamps through pure seams, no env census, wall-clock wait or service) and real startup mode (`:229-235` sends the same diagnostic to stderr, `:288-317` spawns the real-clock re-anchor task); dev is loud and fail-closed, production posture unchanged and the dev seam inert in production by construction; no live venue by ticket scope (TKT-207g owns that proof), so the production path is verified at source-contract level via AC6 byte-identity and AC9 wiring needle rather than a boot. **E Testability** — five named hermetic tests at `apps/signal/tests/rtc_join_ticket_key_hardening.rs:15,37,53,101,143` assert behavior before printing their markers, covering the eight-row diagnostic truth table, interval boundaries (`interval-1` false, `interval` true, `now==last_stamp` false, backward clock false, zero age 1 second), the legacy refusal truth table, and `Err(AuthError::StaleKid)` for an unknown kid; hardening suite 5 passed/0 failed and legacy suite 3 passed/0 failed (testing row). **F Goal & Scope** — R1-R4 delivered: startup loud in dev, override inert in prod, bounded dev-independent kid refresh, refresh failure stays fail-closed, no stub, no contract drift, no out-of-scope file touched, no new env name. **G Hygiene/currency** — scoped clippy clean with two foreign allows and `cargo check -p signal --tests` exit 0 (static row); literal `-D warnings` fails only on two pre-existing foreign findings in files this landing did not touch (`auth.rs:167` `clippy::manual_contains`, `rtc_presence_bridge.rs:312-313` `clippy::doc_lazy_continuation`), carried forward as follow-ups; AC9 verbatim bar exit 0 with empty stdout and underlying awk `OK` recorded honestly in `## Verification` (no stdout `OK` claimed for the verbatim form); no deprecated API in touched paths. Status remains `open`; close verdict is a separate lead-owned gate. |
| 2026-11-28 | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** (full form `node scripts/gate-doc-integrity.mjs` also run) | exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1; VERDICT: PASS — no REGRESSION-class finding, nothing under docs/ modified. Read-only: no history rewritten; ACs, decision rows, session files and Status untouched. Status remains `open`; no close verdict issued by this gate. |

| 2026-11-28 | backend-lead | Close verdict — team-lead close of landing `52e64f28c91680715c9125b7a6258fa7f61a294e`; grade A review at `4a02a590f199a395d6b934e33c40c69d821d7e4d` (not re-graded at close) | VERDICT close — ACs 9/9 ticked, 0 unticked; Status open → done; code review grade A (house scale A+..F, A floor passed) filed by independent non-author `backend-lead` at `4a02a590f199a395d6b934e33c40c69d821d7e4d`; no re-grade performed. Committed slices citing `Refs: TKT-410c` (all full SHAs from `git log --format='%H %s' --grep='Refs: TKT-410c'`): `d0e1615e806ebd71d6adea2f270ea6eb56eb43b3` (pass-1 pre-flight fix set); `875bb4e1a8dda564a7a11c34325bdc013ba63001` (draft → open promotion); `fbba30db3f3149e43d671dece13a458c2a58701f` (session record); `52e64f28c91680715c9125b7a6258fa7f61a294e` (Signal fix landing, `fix(signal): harden join-ticket startup and bounded kid refresh`); `8b19ca911722e19cf8e271878655f738d998033f` (verification + nine AC ticks); `9d409895813a595b642c9a6b843d554bf4b3656a` (backend-testing gate); `2137b96bb196d274e0231fe6b61c43fdf8ecc8dc` (backend-qa static gate); `4a02a590f199a395d6b934e33c40c69d821d7e4d` (grade A code review); `a6b13e552b2990bb02ce2a949bf1609e91a1b50d` (devops-qa final doc-integrity gate). This close commit carries the same `Refs: TKT-410c` footer. Gates re-run at close on the done-state file: `node scripts/gate-doc-integrity.mjs --quiet` exit 0, REGRESSION=0 (L8 satisfied by the grade A review row); `node scripts/gate-done-ac-ticked.mjs --quiet` exit 0, REGRESSION=0, VERDICT: PASS; `node scripts/gate-audit-placeholder.mjs --quiet` exit 0, REGRESSION=0, VERDICT: PASS. Outcome: pure `join_ticket_startup_diagnostic` emits `JOIN_TICKET_SECRET_MISSING: CSPRNG_JOIN_TICKET_SECRET is unset` loudly in dev with a documented code-level override seam (`JOIN_TICKET_DEV_LOUD_OVERRIDE = false`) that is inert in production; legacy `startup_refused` is byte-identical so the three-test legacy suite stays green; pure `join_ticket_refresh_due` with the ceiling-half `join_ticket_refresh_interval` drives a bounded kid refresh task spawned outside the `if dev_enabled` block on every startup; production startup posture unchanged; no new env name, credential or PII. Residuals carried forward, none repaired here: no live-venue proof (TKT-207g owns it); two pre-existing foreign clippy findings at `apps/signal/src/rtc/signaling/auth.rs:167` and `apps/signal/tests/rtc_presence_bridge.rs:312-313`; AC9 verbatim bar exits 0 with empty stdout because `grep -Fq` consumes the `OK`, while the underlying awk prints `OK` and exits 0; numeric-ID release pending a foreign uncommitted deletion of `docs/tickets/TKT-413-signal-join-key-hardening.md`; a foreign uncommitted `println!("state: {:#?}", state);` in `initialize_socketio.rs` left to its owner. |

## Files touched (TKT-410c)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-410c-signal-join-key-hardening.md | 2026-11-27 | `e6cf8c6ef` (rename to TKT-410c; cut as TKT-413 on 2026-11-27) |
| docs/tickets/README.md | 2026-11-27 | `e6cf8c6ef` (index row landed with the rename) |
| docs/tickets/TKT-410c-signal-join-key-hardening.md | 2026-11-28 | `8b19ca911` (verification + AC ticks); `9d409895`, `2137b96b`, `4a02a590`, `a6b13e55` (gate rows); close commit carries `Refs: TKT-410c` |

## Risks / open questions

- This fix touches crypto/key handling and a bounded refresh interval, so the full QA-stage code review applies regardless of line count.
- The dev override is deliberately a code-level seam, not an env var; if an operator needs a runtime switch later, that is a separate ticket with a license/config decision and a named owner.
- Foreign uncommitted paths (including `initialize_socketio.rs` bytes owned by another lane) remain in the shared tree at cut; only the two paths in `## Files touched` are staged, and any interleave is escalated rather than reverted.
- No dispatch, pre-flight promotion, ADR change, or push is authorized by this cut; Status stays `draft` and every AC stays unticked.
- **2026-11-28 disclosure (by addition):** the numeric-ID release claimed in the 2026-11-27 decision row is pending, not landed — `docs/tickets/TKT-413-signal-join-key-hardening.md` still resolves at HEAD `d24e04b1c6`; its deletion and the other numeric-ticket deletions are foreign, uncommitted working-tree changes. This pass stages and commits only this ticket file.
