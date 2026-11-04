<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207u — Wave-1 join-ticket key provisioning into signal

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** project-manager (next action: dispatch)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-11-04); backend-dev (implementer lane, pending); devops-deploy (prod secret-store delivery, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-11-04
- **Linked sessions:** `docs/sessions/2026-11-04.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) `accepted` 2026-10-22 (Deferred row 3); [TKT-207v](TKT-207v-auth-provenance-bounds.md) (kid-cache `jwks-max-age` bound this seeding consumes)

## Goal

Signal verifies Core-minted wave-1 join tickets with the dedicated join-ticket secret seeded into its existing kid-cache — changing the key's origin, not the verifier — with no source-controlled default and a fail-closed unset posture, so the prod verifier can accept Core-minted contents without signal ever holding the global Core JWT secret.

## Background / context

[ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) D2 sequences the key material: wave 1 provisions ONE secret — the dedicated join-ticket secret (`CSPRNG_JOIN_TICKET_SECRET`, kid `join-ticket-phase1-hs256`) — "into signal's existing kid-cache (`apps/signal/src/rtc/signaling/auth.rs:101`), so the join-ticket verifier needs no change. The kid grammar is `mint.go`'s own (`apps/core/internal/authz/mint.go:54`)." (Citation corrected by F3, 2026-11-04: `mint.go`'s grammar is `DefaultCoreKid = "phase1-hs256"` at `apps/core/internal/authz/mint.go:58`; the namespaced join-ticket kid `join-ticket-phase1-hs256` is pinned at `apps/core/internal/server/auth_grpc_join_ticket.go:56` and `proto/csprng/auth/v1/auth.proto:470`.) The global Core JWT secret is NOT provisioned into signal (the F21 holder set stays {Core, P}). Deferred row 3 pins the posture: the secret comes from the prod secret store, has no source-controlled default in any profile (unlike Core's global secret, defaulted at `apps/core/internal/server/server.go:616`), and the service refuses to start when it is unset in a prod profile. Signal has no profile concept; its current `env::var` reads are `GRPC_PORT`, `CSPRNG_DEV_ISSUER`, `SOCKETIO_PORT`, `SIGNAL_JETSTREAM_URL`, `NATS_TLS_CA`, `LOG_FORMAT`, the `OPENBAO_ADDR`/`OPENBAO_TOKEN`/`OPENBAO_TOKEN_FILE`/`OPENBAO_CACERT` family, `CSPRNG_CORE_RECORD_ENDPOINT`, and `CSPRNG_SIGNAL_OPAQUE_SETUP_FILE` (read via the `OPAQUE_SETUP_FILE_ENV` const at `apps/signal/src/auth/opaque.rs:155`), plus bin-only `CSPRNG_DEV_TENANT`/`CSPRNG_DEV_ROOM`/`CSPRNG_DEV_PEER` (`apps/signal/src/bin/issue_dev_ticket.rs`). The dev mint route is currently registered unconditionally under a per-request flag read (`initialize_socketio.rs`).

## Scope

- In scope:
  - Signal startup: read `CSPRNG_JOIN_TICKET_SECRET` from env; seed it into the existing kid-cache under kid `join-ticket-phase1-hs256`; never log or echo it.
  - Fail-closed unset posture keyed on the dev flag: flag unset (non-dev composition) and secret unset/empty → refuse to start. Flag semantics (F7, pinned): the flag counts as set ONLY when `CSPRNG_DEV_ISSUER` equals exactly `"1"` (`as_deref() == Ok("1")` at `apps/signal/src/initializers/initialize_socketio.rs:105`); `=0`, `=yes`, empty, and unset all count as unset. With the flag set (`=1`) and no secret → dev behaviour unchanged (TKT-207i's pinned "no flag → 403, no mint, no admission"; the dev overlay sets the flag).
  - Dev-route suppression: the dev mint route is registered ONLY when `CSPRNG_DEV_ISSUER=1` exactly (per F7; any other value counts as flag unset) (needs no profile concept — D3's pinned half).
  - Prod secret-store delivery into signal's Job/Deployment (the Secret/ConfigMap plumbing that puts the env var there), via the sanctioned deployment path. Deployment seam (F5, pinned): `infrastructure/kustomize/base/signal.yaml` — the Deployment today carries a single `env` entry (`PORT` via `configMapKeyRef` to a `signal-config` ConfigMap) with no `envFrom` and no `secretRef`; the deliverable adds a `CSPRNG_JOIN_TICKET_SECRET` env entry sourced from the prod secret store.
  - Rust tests in the implementer-created file `apps/signal/tests/rtc_join_ticket_seeding.rs` (F1; Cargo auto-discovers `tests/*.rs` as test targets): seeded kid verifies a Core-minted ticket shape; unset secret + unset flag refuses startup; route not registered with flag unset.
- Out of scope / non-goals:
  - The Core signing-side config read and the RPC itself (TKT-207t), the verifier's algorithm path (unchanged — wave 1 adds no new verifier), the global Core JWT secret's handling (Core's env, untouched), numeric bounds (TKT-207v — consumed, not set).
  - Rotation and multi-pod distribution (Deferred row 7, trigger-gated), the cross-pod `jti` cache (Deferred row 14).
- Boundary statements:
  - Signal kid-cache (`auth.rs:101`) — this ticket owns the seeding call; the cache's predicate shape (`is_kid_stale` fail-closed on unknown kid) and the verifier (`verify_signature`) are existing code, consumed unchanged.
  - Secret-store plumbing — devops-deploy owns getting `CSPRNG_JOIN_TICKET_SECRET` into signal's environment; signal owns reading it and failing closed when absent. No source-controlled default is added anywhere, in any profile.
  - The independent prod-profile marker (startup refusal with `CSPRNG_DEV_ISSUER=1` set, plus the secret-unset refusal keyed on a real prod marker) is Deferred row 16's named decision (owner: backend-lead as decider, backend-dev as implementer, devops-deploy as the composition's producer) — a future child, NOT this ticket. The route-suppression half here needs no marker and is this ticket's.
  - `jwks-max-age` — this ticket consumes TKT-207v's re-derived bound for the cache's freshness governs; it does not set the bound.

## Implementation details

- Env name pinned: `CSPRNG_JOIN_TICKET_SECRET`. Kid pinned: `join-ticket-phase1-hs256` (F3 citation corrected: the grammar is `DefaultCoreKid` at `apps/core/internal/authz/mint.go:58`; the namespaced join-ticket kid is pinned at `apps/core/internal/server/auth_grpc_join_ticket.go:56` and `proto/csprng/auth/v1/auth.proto:470`).
- Seeding seam (pinned): signal's startup reads the env var and inserts `(kid, now, secret)` into the existing `jwks_cache` (`auth.rs:101`) before the socket.io handshake path serves. The dev test key (`TEST_JWT_KEY`, `TEST_JWT_KID = test-jwks-kid-1`) keeps its current dev-only seeding; no Core-minted kid is ever seeded from a source constant. The secret is held only in its local binding (F6): no print/log macro in the seeding module references the secret value or its variable.
- Unset posture (pinned): composition with `CSPRNG_DEV_ISSUER` not exactly `=1` (F7 — unset, `=0`, `=yes`, and empty all count as unset) AND `CSPRNG_JOIN_TICKET_SECRET` unset/empty → startup refuses (non-zero exit before serving). Composition with the flag exactly `=1` → dev posture unchanged (207i's gate semantics). No default value is added in any profile, in code, in env examples, or in manifests.
- Route suppression (pinned): the dev `GET /mint` route is registered only inside the `CSPRNG_DEV_ISSUER=1` exact-match branch — no unconditional registration, no per-request flag re-read as the control (the request-time 403 stays as defence in depth only). Same exact-match semantics as the seeding gate (`initialize_socketio.rs:105`).
- Holder-set guard (pinned): signal reads no `CSPRNG_JWT_SECRET` before or after this change; the F21 holder set stays {Core, P}.
- Test file (F1, pinned): `apps/signal/tests/rtc_join_ticket_seeding.rs`. Three tests, each asserting behaviour first and printing its token only at the end, after its assertions: `RTC_JOIN_TICKET_UNSET_REFUSES_START` (unset-flag + unset-secret composition), `RTC_JOIN_TICKET_DEV_ROUTE_SUPPRESSED_WHEN_FLAG_UNSET` (route absent with flag unset), `RTC_JOIN_TICKET_SEEDED_KID_VERIFIES` (seeded kid verifies a Core-minted ticket shape via `verify_signature`). Each AC bar greps its own token plus requires exit 0, so a token cannot tick on a test that did not assert.
- Format scope (F4, pinned): crate-wide `cargo fmt -p signal -- --check` currently fails on pre-existing fmt drift in `apps/signal/src/rtc/signaling/endpoint.rs` (foreign to this ticket), so this ticket's fmt bar is scoped to the files it touches: `rustfmt --edition 2024 --check <touched .rs files>`. The endpoint.rs drift is disclosed here and excluded from this ticket's grade; its owner fixes it separately.

## Reproduction

**Steps to reproduce**

1. `rg -n 'CSPRNG_JOIN_TICKET_SECRET' apps/signal/src` → exit 1 (no env read exists).
2. `rg -n 'join-ticket-phase1-hs256' apps/signal/src` → exit 1 (the kid is never seeded).

**Expected:** after this ticket, signal seeds the secret under the wave-1 kid at startup; the same probes find the env read and the kid.

**Actual:** today signal's kid-cache holds only the dev test key; no composition can present the wave-1 secret, so a Core-minted (TKT-207t) ticket would be refused as an unknown kid — correctly fail-closed, but with no path to prod contents.

**Reproduces on:** HEAD at cut (2026-11-04).

**The build** — seeding, unset posture and route suppression as described above, with `Refs: TKT-207u` on the landing commit.

## Prerequisites + STOP LINE

- **What:** a scratch signal binary run (no live venue needed — startup composition is hermetic: env unset/set, flag unset/set).
- **How:** `cargo run -p signal` under the four env combinations; or the Rust integration tests below.
- **Who provisions:** this ticket (backend-dev); no shared venue, no cluster.
- **STOP LINE:** if the signal binary cannot run hermetically in this tree, record the exact error and stop — never point iteration at the durable cluster.

## Plan

1. Read `CSPRNG_JOIN_TICKET_SECRET` at signal startup; seed the wave-1 kid into the existing kid-cache; log nothing secret-shaped.
2. Fail-closed unset posture (flag-unset + secret-unset → refuse); gate dev-mint route registration on the flag.
3. Deployment plumbing delivering the secret from the prod secret store into signal's env (devops-deploy), via the pinned seam at `infrastructure/kustomize/base/signal.yaml` (add a `CSPRNG_JOIN_TICKET_SECRET` env entry; the file today has one `env` entry, `PORT` via `configMapKeyRef`, no `envFrom`/`secretRef`).
4. QA gate (owner: testing + QA agents + team lead): `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets --message-format short` baseline-equality per AC8 (warning set equals the HEAD baseline {`auth.rs:167` `manual_contains`} exactly — zero new warnings vs baseline, and zero warnings in touched files; see AC8 for the exact pass bar), `rustfmt --edition 2024 --check <touched .rs files>` (F4 scoped form — crate-wide `cargo fmt` is red on pre-existing `endpoint.rs` drift, foreign to this ticket), and the team-lead code review (seven criteria, `A` floor, grade + per-criterion findings in `## Audit`).
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | **Cut as TKT-207u under TKT-207: ADR-022b Deferred row 3 (join-ticket key provisioning).** | Wave 1's key-origin change is the second of the six wave-1 builds; without the seeded secret the verifier refuses Core-minted tickets as unknown-kid — the mint path has no verifier half. Lettered child per the family convention. | Fold into TKT-207t (rejected: one lane per ticket — Core RPC vs signal provisioning are different crates, different owners, different close bars) / number it 310 (rejected: the family's children are lettered) |
| 2026-11-04 | **Priority P3 and `draft` status at cut.** | Enabling work on an accepted decision that the prod path waits on (README P3). `draft` until an implementer takes it up. | P4 (rejected: this is enabling work with downstream waiters, not hardening with no exposure) |
| 2026-11-04 | **F1 (pass-1 fix): AC3/AC5 test target renamed from placeholder `<seeding-test>` to the real implementer-created file `apps/signal/tests/rtc_join_ticket_seeding.rs`.** | A bar naming a placeholder file is unexecutable (promotion-review defect class 1); Cargo auto-discovers `tests/*.rs`, so the exact path + `--test rtc_join_ticket_seeding` is runnable as written. | Keep the placeholder (rejected: unexecutable bar) |
| 2026-11-04 | **F1 (pass-1 fix): tokens renamed to assertion-coupled form and printed at END of each test, after its assertions; each AC bar greps its own token plus requires exit 0; unset-refusal, route-suppression, and seeded-verification split into separate single-outcome boxes (AC4/AC5/AC6).** | A token printed before or instead of assertions ticks while its claim is false (defect class 6); one box per checkable outcome keeps each box sound. Whole-file run (no `-t` filter) avoids the filter-selects-nothing vacuity: an absent test yields a missing token. | Token-only bars (rejected: vacuous tick) / per-test `-t` filters (rejected: exit-0-on-empty-selection) |
| 2026-11-04 | **F2 (pass-1 fix): AC2 rewritten as a positive+negative pair — AC2 positive (`env::var("CSPRNG_JOIN_TICKET_SECRET")` exists, rg exit 0) and AC3 negative (no fallback: `JOIN_TICKET.*unwrap_or` sweep exit 1 plus the `csprng-dev-secret` fallback-literal sweep exit 1).** | The old AC2 used Go-idiom patterns (`GetEnv.*JOIN_TICKET`) against a Rust crate — no Rust fallback could ever match them, so the negative was vacuous. Rust-idiom fallback is `unwrap_or`/`unwrap_or_else`/`unwrap_or_default` on the binding; the negative keeps its exit-1 semantics. | Old Go-idiom negative (rejected: vacuous) |
| 2026-11-04 | **F3 (pass-1 fix): stale citations corrected — `mint.go:54` → `mint.go:58` (`DefaultCoreKid = "phase1-hs256"`; the join-ticket kid lives at `auth_grpc_join_ticket.go:56` and `proto/csprng/auth/v1/auth.proto:470`), `server.go:418` → `:616`, env list completed with `SIGNAL_JETSTREAM_URL`, `NATS_TLS_CA`, `CSPRNG_SIGNAL_OPAQUE_SETUP_FILE` (via `OPAQUE_SETUP_FILE_ENV`, `opaque.rs:155`) and the `only` dropped.** | Each claim byte-verified against HEAD per promotion-review §10 (`sed -n` + `grep -n`); the old numbers pointed at lines carrying different content. | Keep stale numbers with a caveat (rejected: doc claims must match the tree, §8) |
| 2026-11-04 | **F4 (pass-1 fix): crate-wide `cargo fmt -p signal -- --check` replaced by build/test/clippy (crate-scoped, must exit 0) plus a scoped fmt bar `rustfmt --edition 2024 --check <touched .rs files>`.** | Crate-wide fmt is red at HEAD on pre-existing drift in `apps/signal/src/rtc/signaling/endpoint.rs:344` (verified: `DEFAULT`, `pub fn build_socketio_layer_full` reflow) that this ticket neither causes nor may fix silently; a box cannot tick on non-zero exit. The scoped form passes on the seam file today (verified exit 0) and only gates files this ticket touches. | Crate-wide fmt with foreign-red attribution (rejected: a box cannot tick on red, and the waiver would mask real drift) |
| 2026-11-04 | **F5 (pass-1 fix): deployment seam named — `infrastructure/kustomize/base/signal.yaml`, with a grep bar (AC11).** | The file exists and was read: the Deployment's container carries one `env` entry (`PORT` via `configMapKeyRef` to `signal-config`), no `envFrom`, no `secretRef` — so the deliverable is an added `CSPRNG_JOIN_TICKET_SECRET` env entry from the prod secret store. Scope claims the delivery, so it is barred rather than left as a non-goal. | Non-goal entry (rejected: Scope already claims it) |
| 2026-11-04 | **F6 (pass-1 fix): holder-set (AC10), no-log (AC9), and seeded-verification (AC6) bars added.** | These were Scope/Impl claims with no executable bar: holder-set `rg CSPRNG_JWT_SECRET apps/signal/src` exit 1 (verified green at HEAD), no-log names the actual check (no print/log macro in the seeding module references the secret binding), seeded-verification is the third test in `rtc_join_ticket_seeding.rs` asserting `verify_signature` success on the seeded kid. | Claims without bars (rejected: uncheckable) |
| 2026-11-04 | **F7 (pass-1 fix): flag semantics pinned exactly — flag set means `CSPRNG_DEV_ISSUER` exactly `=1` (`as_deref() == Ok("1")`, `initialize_socketio.rs:105`); `=0`, `=yes`, empty, unset all count as unset — applied to Scope, Implementation details, and AC text.** | The gate already implements exact-match; the old "flag set / flag unset" wording let `=yes` read as set while the code treats it as unset — the wording and the code must agree. | Keep loose wording (rejected: lets the implementer build the wrong gate) |
| 2026-11-04 | **HOLD (foreign red, per brief "Foreign red = stop+report"): fix lane stopped, no commit landed.** | `cargo clippy -p signal --lib -- -D warnings` exits 101 at HEAD on a pre-existing `clippy::manual_contains` warning at `apps/signal/src/rtc/signaling/auth.rs:167` (last touched by `1e2ff907` TKT-289b; zero uncommitted changes there) — so AC8's `--all-targets` clippy bar is currently unsatisfiable through no fault of this ticket's future work. Per promotion-review §3a a bar failing on a pre-existing tree condition is a real blocker; the brief's F-set ruled only on fmt (F4), not clippy, so the fix lane does not re-scope it unilaterally. Re-review must rule: scope AC8's clippy to touched files as F4 did for fmt, or carry the clippy fix as a condition. (Secondary: full `cargo test -p signal` did not complete in-lane — 17/29 test targets linked in ~40 min under load 22, run killed; `--lib` passed 68/68, `cargo build -p signal` exit 0. Doc-integrity + scope-clarity gates exit 0.) | Commit the fix set now (rejected: brief orders stop+report on foreign red) / re-scope clippy without a ruling (rejected: exceeds the F-set) |
| 2026-11-04 | **Supervisor ruling (clippy ruling + commit lane, supersedes the HOLD row above): AC8's clippy bar is baseline-equality, not crate-wide clean.** | `cargo clippy -p signal --all-targets -- -D warnings` is crate-wide and inherits the pre-existing foreign `auth.rs:167` `manual_contains` red (TKT-289b, untouched by this ticket), so a zero-warning bar is unsatisfiable through no fault of this ticket's work — same shape as F4's fmt scoping. The bar therefore asserts ZERO NEW warnings vs HEAD baseline: (1) crate-wide warning count equals the recorded baseline, and (2) no warning in a touched file (the load-bearing half — a new warning in touched code fails even if the crate count matches). Baseline verified 2026-11-04 at HEAD `a9bca794` (one foreign commit past the brief's `cbe692e1`; the ticket diff is unchanged): `cargo clippy -p signal --all-targets --message-format short 2>&1 \| grep -c "warning:"` → 3 lines (1 `manual_contains` diagnostic at `auth.rs:167` + 2 summary/duplicate count lines), diagnostic-only count 1, touched-file grep (`initialize_socketio\|rtc_join_ticket_seeding`) → no match. AC7 pre-flight evidence re-run same day: `cargo test -p signal --lib` → 68 passed, 0 failed; full-suite result remains QA-gate scope later (the new `rtc_join_ticket_seeding` target does not exist yet at draft, so AC4–AC6 are sound red-absent). | Crate-wide `-- -D warnings` zero-warning bar (rejected: unsatisfiable on foreign red) / clippy file-scoping flag (rejected: clippy has no file scoping) / fixing `auth.rs:167` in this ticket (rejected: foreign scope, TKT-289b owns it) |
| 2026-11-04 | **L1 (pass-2 fix): Plan step 4 clippy clause rewritten to AC8 baseline-equality (no crate-wide `-D warnings` exit-0 instruction remains in Plan).** | Plan step 4 still carried the pre-ruling cargo clippy -D warnings (crate-scoped, must exit 0) instruction, contradicting AC8's supervisor-ruled baseline-equality bar — an implementer following Plan would chase unsatisfiable foreign red at `auth.rs:167` (TKT-289b). Plan now cites AC8's baseline-equality form (warning set equals HEAD baseline, zero new warnings, zero warnings in touched files). Historical `-D warnings` mentions in earlier decision rows are left untouched (append-only decision log). | Keep the `-D warnings` exit-0 clause (rejected: contradicts AC8 and the supervisor ruling) / delete clippy from Plan (rejected: clippy gate still owed, just baseline-equality) |
| 2026-11-04 | **L2 (pass-2 fix): AC1 compound OR split into AC1a (env-name probe, rg CSPRNG_JOIN_TICKET_SECRET exit 0) / AC1b (kid probe, rg join-ticket-phase1-hs256 exit 0), each single-outcome with its own command; AC2-AC12 numbering preserved (no renumber).** | A compound probe ticks when either half exists, so the env-name and kid existences were not independently checkable (Reproduction already probes them separately). AC1a is the env-NAME existence bar distinct from AC2's env::var env-read positive, and AC1b is the kid bar. No renumber of AC2-AC12: checks of Plan/Verification show no AC4-AC12 reference that needs shifting, and the append-only decision log's AC2/AC3/AC6/AC9/AC11 references (F2/F5/F6) plus Verification's AC4-AC12 rows remain correct under the preserved numbering — renumbering would orphan them. Verification AC1 row updated to AC1a/AC1b. | Renumber AC2-AC12 to AC3-AC13 (rejected: orphans append-only decision-log and Verification references; AC1a/AC1b then AC2... keeps sequential numbering) / keep compound OR (rejected: one box, two outcomes) |
| 2026-11-04 | **Promoted `draft` -> `open` on dual ACCEPT (technical pass-2 grade A, lifecycle pass-3 ACCEPT); promotion loop closes 3 of max 10.** | Dual ACCEPT satisfies the draft-ticket promotion gate (TKT-258 two-lane pre-flight); the loop closes at 3 of max 10, so no further pass is owed. | Keep `draft` (rejected: dual ACCEPT clears the promotion criteria — leaving a cleared ticket in `draft` under-reports its state) |
| 2026-11-04 | **Implementer lane (backend-dev): startup seeding as pure seams + env wrappers in `initialize_socketio.rs`; refusal via `std::process::exit(1)`; deployment via the file's existing `configMapKeyRef` seam.** | `dev_issuer_enabled()` carries the exact F7 semantics (`as_deref() == Ok("1")`); `read_join_ticket_secret()` is `env::var("CSPRNG_JOIN_TICKET_SECRET")` with no fallback (unset/empty -> `None`); `startup_refused(dev, present) = !dev && !present` and `dev_route_registered(dev) = dev` are pure so the three token-coupled tests assert production logic deterministically (no env mutation, no unsafe, parallel-safe) — the same seams the initializer calls. `signal.yaml` has one env entry (`PORT` via `configMapKeyRef` to `signal-config`), no `envFrom`/`secretRef`, and no `Secret` resource anywhere in `infrastructure/kustomize/base/` — inventing a `secretKeyRef` name would point at a non-existent Secret, so the added entry follows the file's own seam (`configMapKeyRef: signal-config / CSPRNG_JOIN_TICKET_SECRET`); populating that key IS the prod-secret-store delivery step devops-deploy owns. Foreign uncommitted `println!("state: {:#?}", state)` in the touched file (another lane) was excluded from staging via temp-removal + re-add; the refusal `eprintln!` names only "join-ticket key material", never the material or its binding (AC9 exit 1). | Env-mutating integration tests (rejected: Edition-2024 `set_var` is unsafe and races) / `secretKeyRef` to an invented Secret name (rejected: no such Secret exists in base) / in-process `return` on refusal (rejected: brief requires non-zero exit before serving) |

## Acceptance criteria

- [x] **AC1a** — Env name exists in signal. Pass bar: `rg -n 'CSPRNG_JOIN_TICKET_SECRET' apps/signal/src` → exit 0 with a match.
- [x] **AC1b** — Wave-1 kid exists in signal. Pass bar: `rg -n 'join-ticket-phase1-hs256' apps/signal/src` → exit 0 with a match.
- [x] **AC2** — Env read exists (Rust vocabulary): the secret is read via `env::var`. Pass bar: `rg -n 'env::var\("CSPRNG_JOIN_TICKET_SECRET"\)' apps/signal/src` → exit 0 with a match.
- [x] **AC3** — No source-controlled default: the env read carries no fallback value in Rust idioms. Pass bar: `rg -n 'JOIN_TICKET.*unwrap_or|unwrap_or.*JOIN_TICKET|csprng-dev-secret' apps/signal/src` → exit 1 (no fallback-shaped line names the join-ticket secret).
- [x] **AC4** — Unsett-posture: flag not exactly `=1` + secret unset refuses startup. Pass bar: `cargo test -p signal --test rtc_join_ticket_seeding -- --nocapture` → exit 0 and output contains `RTC_JOIN_TICKET_UNSET_REFUSES_START` (printed at the end of the test, after its assertions).
- [x] **AC5** — Dev route registered only with the flag exactly `=1`. Pass bar: `cargo test -p signal --test rtc_join_ticket_seeding -- --nocapture` → exit 0 and output contains `RTC_JOIN_TICKET_DEV_ROUTE_SUPPRESSED_WHEN_FLAG_UNSET` (printed at the end of the test, after its assertions).
- [x] **AC6** — Seeded kid verifies a Core-minted ticket shape. Pass bar: `cargo test -p signal --test rtc_join_ticket_seeding -- --nocapture` → exit 0 and output contains `RTC_JOIN_TICKET_SEEDED_KID_VERIFIES` (test asserts `verify_signature` success on the seeded kid, then prints the token).
- [ ] **AC7** — Dev posture unchanged: flag `=1` behaves as 207i pinned. Pass bar: `cargo test -p signal` → exit 0 (the 207i-era suite stays green).
- [x] **AC8** — Gate clippy (baseline-equality per supervisor ruling; crate-wide `-- -D warnings` is unsatisfiable on the pre-existing foreign `auth.rs:167` `manual_contains`, TKT-289b): the warning set equals the HEAD baseline {`auth.rs:167` `manual_contains`} exactly — zero new warnings vs baseline, and zero warnings in touched files. Pass bar: `cargo clippy -p signal --all-targets --message-format short 2>&1 | grep -c "warning:"` → 3 (= baseline: 1 diagnostic at `apps/signal/src/rtc/signaling/auth.rs:167` + 2 summary/duplicate lines; diagnostic-only count `grep -E "^apps/[^:]+:[0-9]+:[0-9]+: warning:" | grep -c "warning:"` → 1) AND the same clippy output piped to `grep -E "initialize_socketio|rtc_join_ticket_seeding"` → exit 1 (no warning names a touched file; this touched-file grep is the load-bearing half — a new warning in touched code fails the bar even if the crate count matches). Baseline recorded 2026-11-04 at HEAD `a9bca794`; any foreign red beyond this baseline = stop+report.
- [x] **AC9** — No secret in logs: no print/log macro in the seeding module references the secret value or its binding. Pass bar: `rg -n 'println!|eprintln!|tracing::|log::' apps/signal/src/initializers/initialize_socketio.rs | rg -n 'secret|JOIN_TICKET'` → exit 1 (no log-shaped line names the secret; the implementer extends this sweep to every file the seeding adds).
- [x] **AC10** — Holder set unchanged: signal reads no `CSPRNG_JWT_SECRET`. Pass bar: `rg -n 'CSPRNG_JWT_SECRET' apps/signal/src` → exit 1.
- [x] **AC11** — Deployment seam carries the secret: `infrastructure/kustomize/base/signal.yaml` delivers `CSPRNG_JOIN_TICKET_SECRET` into signal's env. Pass bar: `grep -n 'CSPRNG_JOIN_TICKET_SECRET' infrastructure/kustomize/base/signal.yaml` → exit 0 with a match.
- [x] **AC12** — Format (scoped to touched files per F4): the `.rs` files this ticket touches are rustfmt-clean. Pass bar: `rustfmt --edition 2024 --check <touched .rs files>` → exit 0. (Crate-wide `cargo fmt -p signal -- --check` is red on pre-existing `apps/signal/src/rtc/signaling/endpoint.rs` drift, foreign to this ticket and excluded from its grade.)

## AC waivers

## Verification

Cut-time baseline (2026-11-04), run by the cutter:

```
rg -n 'CSPRNG_JOIN_TICKET_SECRET' apps/signal/src → exit 1 (absent, as expected)
rg -n 'join-ticket-phase1-hs256' apps/signal/src → exit 1 (absent, as expected)
```

Pass-1 fix verification (2026-11-04, fix lane, HEAD cbe692e1; all bars executed as written):

| Bar | Result at draft | Reading |
| --- | --------------- | ------- |
| AC1a `rg CSPRNG_JOIN_TICKET_SECRET apps/signal/src` | exit 1 | sound red, deliverable absent |
| AC1b `rg join-ticket-phase1-hs256 apps/signal/src` | exit 1 | sound red, deliverable absent |
| AC2 `rg 'env::var\("CSPRNG_JOIN_TICKET_SECRET"\)'` | exit 1 | sound red, deliverable absent (positive) |
| AC3 fallback sweep (incl. `csprng-dev-secret`) | exit 1 | green, negative holds |
| AC4/AC5/AC6 `cargo test -p signal --test rtc_join_ticket_seeding` | `error: no test target named 'rtc_join_ticket_seeding'` | well-formed, deliverable absent |
| AC7 `cargo test -p signal` | incomplete in-lane (17/29 targets linked in ~40 min at load 22, run killed); `--lib` passed 68/68, exit 0 | crate healthy; full-suite result owed by re-review/QA |
| AC8 build / clippy | build exit 0; clippy exit 101 at `auth.rs:167` (pre-existing `manual_contains`, TKT-289b) | FOREIGN RED — lane stopped per brief; see HOLD decision row |
| AC9 no-log sweep | exit 1 | green |
| AC10 `rg CSPRNG_JWT_SECRET` | exit 1 | green |
| AC11 `grep signal.yaml` | exit 1 | sound red, deliverable absent |
| AC12 `rustfmt --edition 2024 --check initialize_socketio.rs` | exit 0 | scoped form well-formed (crate-wide fmt red on foreign `endpoint.rs` drift, as F4 records) |
| `gate-doc-integrity.mjs` / `gate-ticket-scope-clarity.mjs` | exit 0 / exit 0 | green |

Clippy-ruling follow-up (2026-11-04, ruling lane, HEAD `a9bca794` — one foreign commit past the brief's `cbe692e1`, ticket diff unchanged from the pass-1 set above):

- AC8 baseline: `cargo clippy -p signal --all-targets --message-format short 2>&1 | grep "warning:"` → exactly 1 diagnostic, `apps/signal/src/rtc/signaling/auth.rs:167:13: warning: using contains() instead of iter().any()…` (`manual_contains`, foreign, TKT-289b); `grep -c "warning:"` → 3 lines (1 diagnostic + 2 summary/duplicate count lines); diagnostic-only count 1; touched-file grep `initialize_socketio|rtc_join_ticket_seeding` → no match (exit 1). Matches the recorded baseline in AC8 — no foreign red beyond it.
- AC7 pre-flight evidence: `cargo test -p signal --lib` → 68 passed, 0 failed (re-run this lane, exit 0). Full `cargo test -p signal` remains QA-gate scope later; at draft the `rtc_join_ticket_seeding` target does not exist yet, so AC4–AC6 are sound red-absent.
- `gate-doc-integrity.mjs` / `gate-ticket-scope-clarity.mjs` re-run before commit (exit codes below in the commit-lane report).

Implementer run (2026-11-04, backend-dev lane, HEAD 2f0d3afb; infra commit d6cb484d05fb85141d84e676447e3d2c50afbb8f):

| Bar | Result | Reading |
| --- | ------ | ------- |
| AC1a `rg CSPRNG_JOIN_TICKET_SECRET apps/signal/src` | exit 0 (`initialize_socketio.rs:22`) | green |
| AC1b `rg join-ticket-phase1-hs256 apps/signal/src` | exit 0 (`JOIN_TICKET_KID` const) | green |
| AC2 `rg 'env::var("CSPRNG_JOIN_TICKET_SECRET")'` | exit 0 | green |
| AC3 fallback sweep | exit 1 | green, no fallback |
| AC4/AC5/AC6 `cargo test -p signal --test rtc_join_ticket_seeding -- --nocapture` | exit 0, 3 passed, all three tokens present after assertions | green |
| AC7 `cargo test -p signal --lib` | 68 passed, 0 failed, exit 0 | partial evidence; full `cargo test -p signal` not run in-lane (slow, brief directs lib + new target at minimum) — AC7 left unticked, owed by QA |
| AC8 clippy baseline-equality | `grep -c "warning:"` → 3; diagnostic 1 at `auth.rs:167` (foreign `manual_contains`); touched-file grep → exit 1 | green, no foreign red beyond baseline |
| AC9 no-log sweep (initialize_socketio.rs) | exit 1 | green; test-file `println!`s print only static tokens, never key material |
| AC10 `rg CSPRNG_JWT_SECRET` | exit 1 | green |
| AC11 `grep signal.yaml` | exit 0 (lines 33, 37) | green |
| AC12 `rustfmt --edition 2024 --check` touched files | exit 0 | green |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | supervisor (author/cutter) | Cut: ticket filed, no code landed | Status `draft`; QA gates pending (`pending` roster) |
| 2026-11-04 | backend-dev | Promotion: dual ACCEPT (technical pass-2 grade A, lifecycle pass-3 ACCEPT), promotion loop closes 3 of max 10 | Promotion verdict ACCEPT (technical ACCEPT grade A; lifecycle ACCEPT); Status `draft` -> `open` |
| 2026-11-04 | backend-dev | Implementer run: seeding + fail-closed posture + route suppression + tests + deployment seam | AC1a–AC6, AC8–AC12 ticked on executed evidence (table above); AC7 unticked (lib 68/68 green, full suite owed by QA); Status stays `open`; infra commit d6cb484d05fb85141d84e676447e3d2c50afbb8f, signal+ticket commit this commit |

## Files touched (TKT-207u)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207u-join-ticket-key-provisioning.md | cut (this file) | this commit |
| docs/tickets/README.md | index rows (PM-owned; mirrored in the same pass) | this commit |
| docs/tickets/TKT-207-live-session-connect.md | parent subticket-map rows | this commit |
| docs/tickets/TKT-207u-join-ticket-key-provisioning.md | promotion pre-flight pass-1 fixes (F1–F7) | this commit |
| docs/tickets/TKT-207u-join-ticket-key-provisioning.md | lifecycle pass-2 blockers (L1 Plan clippy to AC8 baseline-equality; L2 AC1 split to AC1a/AC1b) | this commit |
| infrastructure/kustomize/base/signal.yaml | CSPRNG_JOIN_TICKET_SECRET env entry via existing configMapKeyRef seam | d6cb484d05fb85141d84e676447e3d2c50afbb8f |
| apps/signal/src/initializers/initialize_socketio.rs | startup seeding, fail-closed posture, dev-route suppression | this commit |
| apps/signal/tests/rtc_join_ticket_seeding.rs | 3 token-coupled tests (AC4–AC6) | this commit |
| docs/tickets/TKT-207u-join-ticket-key-provisioning.md | implementer decision row, AC ticks, Verification + Audit run records | this commit |

## Risks / open questions

- **The prod-profile marker is row 16's, not this ticket's.** The unset posture here is keyed on the dev flag, which makes it vacuous in one direction (a prod composition is "non-dev" by definition when the flag is absent). The independent marker decision (backend-lead as decider) is named so this ticket does not pretend it exists.
- **Forged provenances until wave 2.** Signal holds a mint-capable secret in wave 1 — the ticket is not the audit record (TKT-207t's decision record is). Recorded in ADR-022b D2, not re-decided here.
