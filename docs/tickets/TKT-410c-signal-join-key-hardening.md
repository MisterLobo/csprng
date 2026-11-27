<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-410c — Signal join-ticket key hardening and bounded kid refresh

- **Type:** fix
- **Priority:** P1
- **Tags:** backend, security, crypto
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Child of:** [TKT-410](TKT-410-live-session-peer-discovery.md) — the parent live-session work. This is a LETTERED CHILD of TKT-410 (like TKT-410a): TKT-410 owns browser join/room membership, peer discovery, and the authoritative participant operand; this ticket owns ONLY join-ticket key-material posture and `kid` freshness in Signal.
- **Adjacent:** [TKT-410a](TKT-410a-real-media-negotiation.md) (real media, child of TKT-410 — no shared scope); [TKT-410b](TKT-410b-signal-disconnect-presence.md) (disconnect presence sibling — no shared paths); [TKT-207ah](TKT-207ah-presence-bridge.md) (presence bridge; consumed, not edited); [TKT-407](TKT-407-availability-slots-bearer-forwarding.md) (adjacent bearer-forwarding fix — no shared scope).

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

## Acceptance criteria

- [ ] **AC1 — Missing key material is loud in dev (R1).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_join_ticket_key_hardening missing_secret_is_loud_in_dev -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'DEV_MISSING_SECRET_IS_LOUD=1' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC2 — The dev override is inert in production (R1).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_join_ticket_key_hardening dev_override_is_inert_in_prod -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'DEV_OVERRIDE_REFUSED_IN_PROD=1' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC3 — The kid stays fresh past the old 3600 s window (R2).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_join_ticket_key_hardening kid_stays_fresh_past_jwks_max_age -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'KID_FRESH_PAST_MAX_AGE=1' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC4 — Refresh failure never admits an unknown kid (R3).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_join_ticket_key_hardening refresh_failure_keeps_unknown_kid_refused -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'REFRESH_FAILURE_REFUSES_UNKNOWN_KID=1' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC5 — The production startup posture is unchanged (R4).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_join_ticket_key_hardening production_startup_posture_is_unchanged -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'PROD_POSTURE_UNCHANGED=1' && echo OK
  ```
  → exit 0, output `OK`.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1–AC5 → cd apps/signal && cargo test -p signal --test rtc_join_ticket_key_hardening <case> -- --nocapture → exit 0 + marker
```

The named fixture file is absent at cut by design, so AC1–AC5 are necessarily RED until the implementer creates it; that is the fail-closed anchor. Cut-time read-only gates: doc-integrity `--quiet` REGRESSION=0, ticket-uniqueness 0 duplicates, ticket-index-order 0 violations, required-sections PASS, scope-clarity `--staged --quiet` REGRESSION=0, session stamp order/future PASS. No box is ticked at cut.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: scoped Rust suite with coverage | <exit 0 + summary> |
| <YYYY-MM-DD> | <QA agent> | Static gate: `cargo clippy -p signal --all-targets -- -D warnings` | <exit 0, no findings> |
| <YYYY-MM-DD> | <backend-lead> | **Code review (QA stage) — grade A or A+** | <per-criterion findings with evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <backend-lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, Status → done> |

## Files touched (TKT-410c)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-410c-signal-join-key-hardening.md | 2026-11-27 | <short SHA at landing> |
| docs/tickets/README.md | 2026-11-27 | <short SHA at landing> |

## Risks / open questions

- This fix touches crypto/key handling and a bounded refresh interval, so the full QA-stage code review applies regardless of line count.
- The dev override is deliberately a code-level seam, not an env var; if an operator needs a runtime switch later, that is a separate ticket with a license/config decision and a named owner.
- Foreign uncommitted paths (including `initialize_socketio.rs` bytes owned by another lane) remain in the shared tree at cut; only the two paths in `## Files touched` are staged, and any interleave is escalated rather than reverted.
- No dispatch, pre-flight promotion, ADR change, or push is authorized by this cut; Status stays `draft` and every AC stays unticked.
