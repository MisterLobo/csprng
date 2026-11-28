<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-412 — Signal DEBUG=1 full debug and stack cause logging

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security, dx
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) implementer; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md` (Supervisor owns that section; this ticket-doc cut does not edit it)
- **Depends on:** none — consumes landed seams from [TKT-409](TKT-409-core-debug-cause-logging.md), [TKT-408](TKT-408-dev-live-session-relay-venue.md), and [TKT-410c](TKT-410c-signal-join-key-hardening.md) read-only
- **Depended on by:** none yet

## Goal

When `signal-cli` runs with the existing `DEBUG=1` gate in a non-production venue, the socket and room-lifecycle paths emit **full DEBUG output with the raw, unmasked underlying error and a structured call stack**, so a failed join can be diagnosed without guessing. Concretely: (1) the tracing subscriber is installed in **both** console and `LOG_FORMAT=json` modes, with `with_target(true).with_file(true).with_line_number(true)` in both and `LOG_FORMAT` affecting format only; (2) the EnvFilter uses the maximum useful level for the `signal`/`rtc` targets, with `RUST_LOG` remaining the override and no new env name; (3) every named failure site in [endpoint.rs](../../apps/signal/src/rtc/signaling/endpoint.rs), [room_lifecycle.rs](../../apps/signal/src/rtc/signaling/room_lifecycle.rs), [jetstream_lifecycle.rs](../../apps/signal/src/rtc/signaling/jetstream_lifecycle.rs), and [turn_mint.rs](../../apps/signal/src/rtc/signaling/turn_mint.rs) logs the exact `Display`/`Debug` of the underlying error plus a structured `stack` field captured with `std::backtrace::Backtrace::force_capture()` (std only — no new dependency); (4) with `DEBUG=0` or unset, no raw error line and no stack field is emitted; (5) with `DEBUG=1` in a production venue the process refuses boot FATALLY, so raw causes and stacks never ship in prod.

The security boundary is absolute: no join ticket or bearer, JWT claim value, tenant secret, TURN secret value, or cookie content ever appears in a raw error line or stack field; a backend error that embeds such material is logged as its raw variant and source location with only that substring redacted, as a **disclosed exception** to "unmasked". The 401 envelope, `ServerMessage` shape, [ADR-052](../../docs/adr/ADR-052-live-session-ownership.md), [ADR-022b](../../docs/adr/ADR-022b-join-ticket-mint-authority.md) tenant isolation, presence carrier, [TKT-410](TKT-410-live-session-peer-discovery.md)/410a–410f behavior, and [TKT-411](TKT-411-nats-nui-dev-infra-tilt.md) NATS UI stay byte-identical. No live venue, no service start, no new credential, no PII in logs.

**User ruling folded in at cut (2026-11-28, verbatim): "full debug+stack trace when DEBUG=1".** The reported 15 s `JoinError` gave no cause at all; raw error text plus `file`/`line` plus a captured stack is the fastest path to diagnosis. This ruling is folded into this same ticket: no new ID is cut.

## Requirements

- **R1 — Reuse the `DEBUG=1` env gate; no new env name and no CLI flag.** The only enable switch is `DEBUG == "1"`, read at the composition root ([main.rs](../../apps/signal/src/bin/main.rs), outside `apps/signal/src/rtc/**`); `RUST_LOG` remains the EnvFilter override. No `SIGNAL_DEBUG`, no `--debug`, no config struct field, no new `CSPRNG_*` name. Supersedes: none.
- **R2 — Subscriber installed in both modes, format only differs.** One subscriber configuration with `with_target(true).with_file(true).with_line_number(true)` is installed in the console path AND the `LOG_FORMAT=json` path; `LOG_FORMAT` selects JSON vs console formatting and must not gate installation. Supersedes: none.
- **R3 — Maximum useful filter with DEBUG on, quiet with it off.** `debug_filter_directive(true, None)` returns the literal `debug,signal=trace` (global DEBUG, signal and its `rtc` sub-targets at TRACE); `debug_filter_directive(false, None)` returns `info`; `debug_filter_directive(_, Some(s))` returns `s` verbatim, so `RUST_LOG` is the override. No new env name. Supersedes: none.
- **R4 — Raw-cause coverage at every named failure site.** Each named site emits one DEBUG record carrying the exact `Display`/`Debug` of the underlying error and a `site` token: connect-middleware ticket rejection; join handler room-lifecycle join, TURN mint, producer transport creation, consumer transport creation, router-capability lookup, peer-discovery registration; leave disposal and disconnect disposal; presence publish failure; room-lifecycle join/leave/teardown; JetStream KV store connect/create/get/put/delete; and TURN mint errors. No error may be reduced to a class token when `DEBUG=1`. Supersedes: none.
- **R5 — Every DEBUG raw-error record carries a structured `stack`.** The field is produced by `std::backtrace::Backtrace::force_capture()` (std only), is non-empty, and contains the failing call-site function name in the hermetic fixture. `file`, `line`, and `target` come from tracing's existing metadata; the raw error text stays unmasked. **No new Cargo dependency** — `tracing-error`, `anyhow`, and third-party backtrace crates are forbidden; `apps/signal/Cargo.toml` dependency lines stay byte-identical. Supersedes: none.
- **R6 — DEBUG off is silent.** With `DEBUG=0` or unset, no raw error line and no `stack` field is emitted anywhere; only the pre-existing WARN/INFO posture remains. Supersedes: none.
- **R7 — Production fails closed.** `debug_fatal_reason(true, true)` returns a distinct non-empty reason, and the production boot path calls it before any listener, relay, consumer, or subscriber starts; `debug_fatal_reason(_, false)` and `debug_fatal_reason(false, _)` return `None`. Raw causes and stacks therefore never exist in production. Supersedes: none.
- **R8 — Secret and PII boundary with one disclosed exception.** No join ticket or bearer, JWT claim value, tenant secret, TURN secret value, cookie content, or participant PII may appear in a raw error line or stack field. If an error variant can embed such material, the record logs the raw variant name and source location and redacts only that substring; the exception is disclosed in `## Decision log`, never a silent broadening of the rule. Supersedes: none.
- **R9 — Byte-identity of the security surface.** The 401 envelope, `ServerMessage` shape and `error: e.to_string()` sites, [ADR-052](../../docs/adr/ADR-052-live-session-ownership.md), [ADR-022](../../docs/adr/ADR-022-webrtc-sfu-signaling.md)/[ADR-022b](../../docs/adr/ADR-022b-join-ticket-mint-authority.md), presence carrier, TKT-410/410a–410f behavior, and TKT-411 NATS UI are untouched. No new credential, no schema, no wire field. Supersedes: none.
- **R10 — Hermetic proof only.** Every AC runs without database, NATS, TURN, SFU, port-forward, credential, or service start, using a scoped `tracing` subscriber over a capture writer; Rust bars use `cargo test -p signal --test <name> <case> -- --nocapture` with a fixture-printed marker, capture output before grepping, and never depend on `✓` or a bare piped grep. Supersedes: none.
- **R11 — Toolchain clean and independent A-floor review.** `cargo fmt --check -p signal`, `cargo check -p signal --tests`, scoped `cargo clippy -p signal --all-targets` (with the two recorded pre-existing foreign allows), the read-only doc-integrity gate with `REGRESSION=0`, and a non-author team-lead code review graded `A`/`A+` in `## Audit`. Supersedes: none.

## Background / context

All line pins below were verified read-only at cut, working-tree HEAD `71b4ffb0d`. Pre-flight must re-verify every pin at the review HEAD.

**The concrete cause of "no debug logs".** [main.rs:32-46](../../apps/signal/src/bin/main.rs#L32) builds `EnvFilter::try_from_default_env().or_else(|| try_new("debug"))` at `:32-34` and computes `is_json` at `:36`, but `tracing_subscriber::fmt()...init()` is called ONLY inside `if is_json` at `:38-46`. The normal console path installs no subscriber at all, so no `tracing::debug!`/`warn!` line can ever appear. The `info!("tracing subscriber initialized (OTLP + console)")` at `:48` is emitted after the branch and is misleading in console mode. Fixing this is a precondition: no amount of added `debug!` calls produces a log line until a subscriber exists.

**Failure sites that currently mask their cause.** [endpoint.rs:428-434](../../apps/signal/src/rtc/signaling/endpoint.rs#L428) rejects a ticket in `connect_middleware` and only emits `tracing::warn!("connect_middleware: ticket rejected: {:?}", e)` at `:432` — a WARN, never a DEBUG, with no stack. The join ack handler is at `:500-547`; `handle_join` returns `ServerMessage::Error { error: e.to_string() }` with no log at `:797-804` (room lifecycle), `:806-816` (TURN mint), `:820-827` (producer transport), and `:828-835` (consumer transport). Router-capability lookup is at `:844-848`; presence publish WARNs at `:865-871`, `:1083`, and `:1135`. Peer-discovery WARNs at `:486`, `:539`, `:729`, and `:779`. Existing `tracing::warn!` sites are `:432`, `:486`, `:539`, `:729`, `:779`, `:870`, `:1083`, `:1135` — all of them class-or-message lines, none a raw cause with a stack.

**Raw `Display` strings already exist but are never logged on failure.** [room_lifecycle.rs:33-46](../../apps/signal/src/rtc/signaling/room_lifecycle.rs#L33) defines `RoomLifecycleError` with variants `CreateFailed(String)`, `DestroyFailed(String)`, and `PeerNotInRoom { room_id, peer_id }`; its `Display` at `:48-58` renders `create_failed: …`, `destroy_failed: …`, and `peer_not_in_room: …`. [jetstream_lifecycle.rs:136-155](../../apps/signal/src/rtc/signaling/jetstream_lifecycle.rs#L136) defines `StoreError` with `Backend(String)`, `Decode(String)`, `Encode(String)` and `Display` strings `store_backend: …`, `store_decode: …`, `store_encode: …`. [turn_mint.rs:34-50](../../apps/signal/src/rtc/signaling/turn_mint.rs#L34) defines `TurnMinterError::{UnsupportedAlg(String), EmptySecret}` with `Display` strings `unsupported algorithm: …` and `empty secret`. (Pin correction to the task brief: `StoreError` lives in `jetstream_lifecycle.rs`, not in `room_lifecycle.rs`; the ticket cites the verified tree, not the paraphrase.)

**Precedent and ruling chain.** [TKT-409](TKT-409-core-debug-cause-logging.md) landed the Core `DEBUG=1` raw-cause tier with `Debug: GetEnv("DEBUG", "") == "1"` at [config.go:138](../../apps/core/internal/config/config.go#L138), plus a pure `debugBootRefusalReason` seam and a stack field on every DEBUG record. [TKT-408](TKT-408-dev-live-session-relay-venue.md) and [TKT-410c](TKT-410c-signal-join-key-hardening.md) ruled dev-only diagnostic flags FATAL in production. This ticket mirrors those rulings on the Signal side, reusing the same switch and the same pure-seam pattern.

**Environment boundary.** [rtc/mod.rs:11-14](../../apps/signal/src/rtc/mod.rs#L11) forbids environment lookups anywhere under `apps/signal/src/rtc/**` (`G-INTERIM-RTC-ENFORCEMENT`, allowlist currently empty). Therefore `DEBUG` and `LOCO_ENV` are read only at the composition root in [main.rs](../../apps/signal/src/bin/main.rs); the helpers under `rtc/signaling/` receive plain booleans. `LOCO_ENV` is the existing Loco environment selector documented at [development.yaml:6](../../apps/signal/config/development.yaml#L6); no new environment name is introduced.

**Interfaces this ticket consumes and where the boundary sits.** The `Display`/`Debug` impls of the three error enums are read-only consumed (we log their output; we do not edit the strings). `tracing-subscriber` 0.3 is consumed at its existing pin; no version or feature change. `RUST_LOG`/`LOG_FORMAT` are consumed as existing knobs. The 401 envelope, Core BFF relay, gateway mint route, `ServerMessage` enum, presence publisher, and ADR files belong to their owning tickets and are byte-identical here. [TKT-129](TKT-129-rls-enforcement.md) tenant resolution and TKT-207g live proof are named dependencies that this ticket does not implement.

## Scope

- In scope:
  - [main.rs](../../apps/signal/src/bin/main.rs): read `DEBUG` and Loco environment, build one subscriber configuration for console and JSON modes, install it in both, wire the pure filter/fatal seams, and FATAL on production + `DEBUG=1`.
  - A new std-only helper module under `apps/signal/src/rtc/signaling/` (pure `signal_debug_enabled`, `debug_filter_directive`, `debug_fatal_reason`, and the `debug_cause` logger) plus `site` debug calls at every named failure site in `endpoint.rs`, `room_lifecycle.rs`, `jetstream_lifecycle.rs`, and `turn_mint.rs`.
  - A new hermetic integration test `apps/signal/tests/rtc_signal_debug_logging.rs` with the named fixtures pinned in `## Implementation details`.
  - This ticket file and the single [README.md](README.md) index row.
- Out of scope / non-goals:
  - A new env name, CLI flag, config field, Cargo dependency, backtrace crate, credential, schema, migration, `.proto`, wire field, or service restart.
  - Any production raw cause or stack; any change to 401 envelope, `ServerMessage` shape, ADR-052/022/022b text, tenant isolation, presence carrier, TKT-410/410a–410f behavior, TKT-411 NATS UI, TKT-129 resolver, or TKT-207g live proof.
  - Editing the `Display` strings of the three error enums, reformatting untouched lines, or driving a live join against a venue.
  - Fixing the two pre-existing foreign clippy findings at `apps/signal/src/rtc/signaling/auth.rs:167` and `apps/signal/tests/rtc_presence_bridge.rs:312-313`; they are carried forward as follow-ups, not repaired here.
- Interface boundaries (what this ticket owns vs. what its dependencies own):
  - `DEBUG` at [main.rs](../../apps/signal/src/bin/main.rs) — **this ticket's new read**; Core's `cfg.Debug` ([config.go:138](../../apps/core/internal/config/config.go#L138)) is read-only precedent, untouched.
  - `RUST_LOG`, `LOG_FORMAT` — **read-only consumed**; no new name, `RUST_LOG` stays the override and `LOG_FORMAT` stays format-only.
  - `tracing`/`tracing-subscriber` pins — **read-only consumed**; no Cargo.toml dependency-line change.
  - Error enums and their `Display` impls — **read-only consumed**; this ticket adds logging at the call sites only.
  - `SignalingState`, `SocketPeerDiscovery`, presence publisher — **read-only consumed**; the debug flag arrives as a plain boolean, no state-shape change.
  - 401 envelope, gateway mint route, BFF relay, `ServerMessage`, ADR-052/022/022b, presence carrier, TKT-410/410a–410f, TKT-411 — **owned by their own tickets**, byte-identical here.
  - `apps/signal/src/rtc/**` env-allowlist enforcement — **constraint owned by rtc/mod.rs**; no env read is added under that tree.

## Implementation details

- **Env read and filter (composition root only).** In [main.rs](../../apps/signal/src/bin/main.rs), read `std::env::var("DEBUG").as_deref() == Ok("1")` and the Loco environment; pass the resulting booleans into the pure seams. Define `pub fn debug_filter_directive(debug_flag: bool, rust_log: Option<&str>) -> String`: `Some(s) => s.to_owned()`, `None` + `true` => the literal `debug,signal=trace`, `None` + `false` => `info`. `signal=trace` matches the `signal` library target prefix, which covers `signal::rtc::*`; the binary target is covered by global `debug`. Keep `RUST_LOG` as the only filter override. Do not add an env name or CLI flag.
- **Pure seams (TKT-409 pattern).** `pub fn signal_debug_enabled(debug_flag: bool) -> bool` mirrors the gate and is the single enable check used by the logger; `pub fn debug_fatal_reason(debug_flag: bool, is_production: bool) -> Option<&'static str>` returns a distinct non-empty reason only for `(true, true)`. Both are env-free, clock-free, IO-free, `#[must_use]`, and directly called by hermetic fixtures. Production boot calls `debug_fatal_reason` before subscriber install, listener, relay, or consumer start.
- **Subscriber install in both modes.** Build one `tracing_subscriber::fmt()` builder with `.with_env_filter(filter).with_target(true).with_file(true).with_line_number(true)`; in the JSON branch add `.json().init()`, in the console branch add `.init()` (two `.init()` call sites, one in each arm). Remove no other filter behavior. `LOG_FORMAT=json` changes format only; console mode must install a subscriber too. The misleading unconditional `info!("tracing subscriber initialized (OTLP + console)")` at `main.rs:48` must be moved after a confirmed install in both modes or corrected to state the actual mode.
- **Debug logger and stack.** New helper `pub fn debug_cause(site: &'static str, err: &dyn std::fmt::Display)` under `apps/signal/src/rtc/signaling/`, gated by a passed-in `debug_enabled: bool`. When enabled it emits one `tracing::debug!` with fields: `site` (the closed token below), `cause = %err` (the raw unmasked `Display`), and `stack = %std::backtrace::Backtrace::force_capture()`. `file`, `line`, and `target` are supplied by tracing's existing metadata; the helper must not invent them. The backtrace is captured only on the enabled path. **No new dependency**: `std::backtrace` is std, and `tracing-error`, `anyhow`, and third-party backtrace crates are not adopted.
- **Closed `site` tokens (pinned, one per failure site).** `connect_middleware_ticket_rejected`, `join_room_lifecycle`, `join_turn_mint`, `join_producer_transport`, `join_consumer_transport`, `join_router_capability`, `join_peer_discovery`, `leave_disposal`, `disconnect_disposal`, `presence_join_publish`, `presence_leave_publish`, `room_lifecycle_leave`, `room_lifecycle_teardown`, `store_connect`, `store_create`, `store_get`, `store_put`, `store_delete`, `turn_mint`. Each named error-return or warn site calls `debug_cause` with its token; existing `ServerMessage::Error` returns and WARN lines stay byte-identical (the DEBUG call is additive).
- **Secret boundary and disclosed exception.** The verified variants (`RoomLifecycleError::{CreateFailed, DestroyFailed, PeerNotInRoom}`, `StoreError::{Backend, Decode, Encode}`, `TurnMinterError::{UnsupportedAlg, EmptySecret}`) carry no ticket, bearer, JWT claim, tenant secret, or TURN secret value — `EmptySecret` renders the literal `empty secret`, never the secret. `PeerNotInRoom` embeds `room_id`/`peer_id`; if either can resolve to participant PII, the record logs the raw variant and `site` but redacts that substring to `<redacted>`, and the exception is recorded in `## Decision log`. No new credential is introduced and no PII is emitted.
- **Hermetic fixture file (new).** `apps/signal/tests/rtc_signal_debug_logging.rs` with top-level tests, no `t.Run` equivalent, exact names: `console_subscriber_installs_with_file_line_target` (AC1), `debug_enabled_logs_raw_empty_secret` (AC3), `debug_enabled_logs_raw_create_failed` (AC4), `stack_field_is_nonempty_with_call_site` (AC5), `debug_off_emits_no_raw_or_stack` (AC6), `production_debug_fatal_is_fail_closed` (AC7), `captured_debug_has_no_ticket_secret_or_pii` (AC8), and `rust_log_override_and_trace_directive` (AC9). Each prints its marker with `println!` AFTER its assertions; markers are `CONSOLE_SUB_FILE_LINE_TARGET=1`, `RAW_CAUSE_EMPTY_SECRET=1`, `RAW_CAUSE_CREATE_FAILED=1`, `STACK_FIELD_HAS_CALL_SITE=1`, `DEBUG_OFF_NO_RAW_OR_STACK=1`, `PROD_DEBUG_FATAL=1`, `NO_SECRETS_IN_RAW=1`, `RUST_LOG_OVERRIDE_AND_FILTER=1`. Tests use a scoped subscriber (`tracing::subscriber::with_default`) over `tracing_subscriber::registry()` with a `fmt::Layer` writing into an in-memory capture, so no global subscriber is installed and no service, env census, wall-clock wait, or venue is involved.
- **AC shell form (binds every test AC).** Capture output before grepping; no bare piped grep and no `✓` dependency:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging <case> -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '<MARKER>' && echo OK
  ```
  A missing, renamed, or skipped fixture yields no marker and fails closed.

## Prerequisites

No live infrastructure is required or authorized: no NATS, JetStream, TURN, mediasoup worker, database, port-forward, credential, or service start. Cut-time baseline: `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with `REGRESSION=0`; `node scripts/gate-ticket-uniqueness.mjs` reports 0 duplicates in the working tree; `node scripts/gate-ticket-index-order.mjs --quiet` reports 0 violations; `node scripts/gate-ticket-required-sections.mjs` reports PASS; the session stamp gates report PASS; the staged scope-clarity gate reports `1 ticket file(s) scanned` with `REGRESSION=0`. **Stop lines:** (1) if a reviewer finds that `apps/signal/src/rtc/**` would need an env read, stop and route the flag through the composition root instead; (2) if a backtrace cannot be symbolized in the hermetic debug build, stop and record the limitation rather than faking a stack string; (3) if any error variant is found to embed secret material, stop, record the exact variant and source location, and implement the disclosed redaction before proceeding.

## Plan

1. Implementer (only after explicit dispatch): land the pure seams and the subscriber fix in `main.rs` and the new helper module first, with `Refs: TKT-412` in the commit body; no site calls yet.
2. Implementer: add `debug_cause` calls at every named failure site in the four named source files, keeping the existing WARN and `ServerMessage::Error` lines byte-identical; second logical commit under the same footer.
3. Implementer: add the hermetic fixture file and run AC1–AC9 locally, pasting outputs into `## Verification`. Testing agent: run the scoped Rust suite and paste outputs. QA agent: run the scoped Rust static gates (`cargo fmt --check -p signal`, `cargo check -p signal --tests`, scoped `cargo clippy -p signal --all-targets` with the two recorded foreign allows).
4. QA gate (owner: testing + QA agents + team lead): with the suite green and static clean, have `backend-lead` (independent, never the implementer) perform the QA-stage code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. Full review is mandatory: the change touches an authentication rejection path, a production fail-closed gate, secret-adjacent logging, and more than five lines of production code. `devops-qa` then runs the read-only `node scripts/gate-doc-integrity.mjs` as the FINAL gate.
5. Lead close-out (owner: `backend-lead`): verify 100% ACs ticked with pasted evidence, all commits landed under `Refs: TKT-412`, QA and the `A`/`A+` code-review row cited from `## Audit`; record the close verdict and full commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. Rows are append-only: new dated rows supersede, never rewrite existing rows.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-11-28 | Type is `feature`, not `bugfix` | The deliverable is a new diagnostic capability spanning four source files, a new helper, a new subscriber wiring and a new test suite; the subscriber-init repair is one component, not a single defective path. Full QA code review applies regardless because the change is security-adjacent and exceeds five lines. | Typing it `bugfix` rejected: would imply a narrow single-path fix and invite the five-line fast path on a change that touches an auth rejection path and a production gate. |
| 2026-11-28 | Reuse `DEBUG=1`; no new env name or CLI flag | [TKT-409](TKT-409-core-debug-cause-logging.md) established `DEBUG=1` as the corpus-wide diagnostic switch and Core already reads it at config.go:138; one switch means one fail-closed story and no second custody channel. | A new `SIGNAL_DEBUG` or `SIGNAL_LOG_RAW` env name rejected: splits custody, needs new documentation and a second production gate. A `--debug` CLI flag rejected: changes the launch contract of a Loco binary. |
| 2026-11-28 | `DEBUG=1` in production is FATAL at boot | [TKT-408](TKT-408-dev-live-session-relay-venue.md) and [TKT-410c](TKT-410c-signal-join-key-hardening.md) rule dev-only diagnostic flags FATAL in prod; raw causes and stacks are diagnosis tools, not production telemetry, and a fail-closed boot is the only posture that guarantees they never ship. | Allowing raw error logs in prod rejected: risks secret or PII exposure and contradicts the standing house ruling. A warn-and-continue gate rejected: a missed check would silently log raw causes in prod. |
| 2026-11-28 | Install the subscriber in BOTH console and JSON modes | main.rs:38-46 currently installs a subscriber only inside `if is_json`; the normal console path installs none, so no added debug call can ever be observed. This is the concrete root cause of "no debug logs" and must be repaired before any logging work has value. | Leaving console mode uninitialized rejected: keeps the bug. JSON-only debug rejected: makes diagnosis depend on a format flag. A global-once `init()` with a type-erased subscriber rejected as speculative complexity where two `.init()` call sites suffice. |
| 2026-11-28 | Full DEBUG output: `debug,signal=trace` fallback, `RUST_LOG` override | The reported 15 s `JoinError` gave no cause; maximum useful level on the signal and rtc targets with raw error plus file/line plus stack is the fastest diagnosis. `RUST_LOG` stays the override so an operator can widen or narrow without a new name. | Keeping the old unconditional `debug` fallback rejected: it is noisy off-switch behavior and does not target the rtc modules. Adding a new filter env name rejected: splits custody of one diagnostic switch. Class-only masking rejected: loses the exact cause that the ruling asks for. |
| 2026-11-28 | Stack via `std::backtrace::Backtrace::force_capture()` only | The user ruling asks for a full stack trace; std provides `force_capture` with no adoption, license review, or lockfile churn, satisfying license-first and minimal-change rules. The field is DEBUG-only and dev-only by the production FATAL gate. | Adopting `tracing-error`, `anyhow`, or a third-party backtrace crate rejected: new dependency, new license review, new lockfile churn for a capability std already provides. A hand-built pseudo-stack string rejected: it would be a stub, not a backtrace. |
| 2026-11-28 | Raw error text unmasked with one narrow, disclosed redaction exception | The exact `Display` string (`empty secret`, `create_failed: …`, `store_backend: …`) is the diagnostic payload; blanket masking defeats the goal. The verified variants carry no ticket, bearer, JWT claim, tenant secret or TURN secret value, so the rule is safe as stated; `PeerNotInRoom`'s room/peer id is the one id-bearing variant and gets a substring redaction if it can resolve to PII, recorded here rather than silently widening the rule. | Class-only tokens rejected: they discard the cause. Blanket raw logging with no secret boundary rejected: violates the house no-secrets-in-logs rule. Silently broadening "unmasked" to cover secrets rejected: the exception must be disclosed. |
| 2026-11-28 | Hermetic bars only; no live-venue AC | A diagnosis aid must be provable on a clean machine; a scoped in-memory capture subscriber exercises the behavior without NATS, TURN, SFU, or credential, and keeps this lane clear of TKT-207g's live proof. | A live-join reproduction AC rejected: flaky, needs infra, and crosses another lane's venue ownership. |
| 2026-11-28 | Evidence pin correction disclosed, not silently applied | The task brief paraphrased `StoreError` as a `RoomLifecycleError` variant; the verified tree puts `StoreError` in jetstream_lifecycle.rs:136-155 and `RoomLifecycleError` in room_lifecycle.rs:33-46 with `CreateFailed`/`DestroyFailed`/`PeerNotInRoom`. The ticket cites the verified bytes so pre-flight grades real scope, not a paraphrase. | Repeating the brief's paraphrase rejected: a stale pin would make AC4 unverifiable against the tree. Rewriting the brief rejected: it is not a repo artifact. |
| 2026-11-28 | Numeric-ID interleave disclosed at cut (no foreign scope staged) | The working-tree uniqueness gate passes because the old `TKT-412-signal-disconnect-presence.md` is deleted in the working tree, but that deletion is another lane's uncommitted change and HEAD still carries the old path. This cut stages only this ticket and the README row; the owner of the deletion must land it, after which the committed tree has exactly one TKT-412. Recorded here under the irreconcilable-interleave rule and reported to the Supervisor. | Staging the foreign deletion rejected: never commit another lane's scope. Reusing a different numeric ID rejected: explicit user instruction requires TKT-412. Reverting the deletion rejected: destroys another lane's work. |

## Acceptance criteria

- [ ] **AC1 — Console-mode subscriber installs with target, file and line (R2).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging console_subscriber_installs_with_file_line_target -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'CONSOLE_SUB_FILE_LINE_TARGET=1' && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts the captured console event carries `target`, `file`, and `line`.
- [ ] **AC2 — Subscriber installation is not JSON-gated (R2).** Pass bar:
  ```
  f=apps/signal/src/bin/main.rs
  grep -Fq -- 'if is_json {' "$f" || exit 1
  n=$(grep -cF -- '.init()' "$f"); test "$n" -ge 2 || exit 1
  awk '/if is_json \{/ { mark=NR } /\.init\(\)/ { if (mark>0 && NR>mark) after=1; else before=1 } END { if (before && after) print "OK"; else exit 1 }' "$f" | grep -Fq -- 'OK'
  ```
  → exit 0, output `OK`; one `.init()` before the `if is_json` line and one after it, so both modes install.
- [ ] **AC3 — DEBUG=1 logs the raw TURN-mint cause (R1, R4).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging debug_enabled_logs_raw_empty_secret -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'RAW_CAUSE_EMPTY_SECRET=1' && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts the captured `cause` field is the exact literal `empty secret`.
- [ ] **AC4 — DEBUG=1 logs the raw room-lifecycle cause (R4).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging debug_enabled_logs_raw_create_failed -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'RAW_CAUSE_CREATE_FAILED=1' && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts the captured `cause` field starts with `create_failed:`.
- [ ] **AC5 — The DEBUG record carries a non-empty stack with the failing function (R5).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging stack_field_is_nonempty_with_call_site -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'STACK_FIELD_HAS_CALL_SITE=1' && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts the `stack` field is non-empty and contains the name of the hermetic failing call-site function.
- [ ] **AC6 — DEBUG=0 emits no raw cause and no stack (R6).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging debug_off_emits_no_raw_or_stack -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'DEBUG_OFF_NO_RAW_OR_STACK=1' && echo OK
  ```
  → exit 0, output `OK`; the fixture drives the same failure with the flag off and asserts neither `cause` nor `stack` appears in the capture.
- [ ] **AC7 — Production plus DEBUG=1 fails closed (R7).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging production_debug_fatal_is_fail_closed -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'PROD_DEBUG_FATAL=1' && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts `debug_fatal_reason(true, true)` is non-empty and the other three combinations are `None`.
- [ ] **AC8 — Captured raw logs contain no ticket, bearer, claim, TURN secret, cookie or PII (R8).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging captured_debug_has_no_ticket_secret_or_pii -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'NO_SECRETS_IN_RAW=1' && echo OK
  ```
  → exit 0, output `OK`; adversarial sentinels for all six classes are absent from the capture, and the `PeerNotInRoom` id exception is asserted redacted.
- [ ] **AC9 — RUST_LOG overrides and the DEBUG fallback targets signal at trace (R1, R3).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging rust_log_override_and_trace_directive -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'RUST_LOG_OVERRIDE_AND_FILTER=1' && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts `debug_filter_directive(true, None) == "debug,signal=trace"`, `debug_filter_directive(false, None) == "info"`, and an explicit `RUST_LOG` string is returned verbatim.
- [ ] **AC10 — The security surface is byte-identical (R9).** Pass bar:
  ```
  git diff HEAD --exit-code -- apps/gateway/src/auth/auth.service.ts apps/core/internal/server/auth_grpc.go apps/web/src/app/api/rtc/join-ticket/route.ts docs/adr/ADR-052-live-session-ownership.md docs/adr/ADR-022-webrtc-sfu-signaling.md docs/adr/ADR-022b-join-ticket-mint-authority.md || exit 1
  test "$(grep -cF -- 'error: e.to_string()' apps/signal/src/rtc/signaling/endpoint.rs)" -ge 4 || exit 1
  echo OK
  ```
  → exit 0, output `OK`; no byte changed in the envelope, ADR, or gateway/web/core paths, and the four `ServerMessage::Error` cause sites remain.
- [ ] **AC11 — No new Cargo dependency is authorized (R5, R10).** Pass bar:
  ```
  git diff HEAD --exit-code -- apps/signal/Cargo.toml || exit 1
  grep -Fq -- 'tracing-subscriber = { version = "0.3", features = ["env-filter", "json"] }' apps/signal/Cargo.toml || exit 1
  ! grep -Eq 'tracing-error|anyhow|backtrace' apps/signal/Cargo.toml || exit 1
  echo OK
  ```
  → exit 0, output `OK`; `Cargo.toml` is byte-identical to HEAD and no backtrace crate name is present.
- [ ] **AC12 — Toolchain gates are green and the A-floor review is filed (R11).** Pass bar:
  ```
  (cd apps/signal && cargo fmt --check -p signal && cargo check -p signal --tests) || exit 1
  node scripts/gate-doc-integrity.mjs --quiet | grep -Fq -- 'REGRESSION=0' || exit 1
  awk '/^## Audit/{on=1} on && /-lead/ && /grade A/ {print "OK"; exit}' docs/tickets/TKT-412-signal-debug-cause-logging.md | grep -Fq -- 'OK'
  ```
  → exit 0, output `OK`; scoped clippy evidence and the two recorded foreign allows are pasted in `## Verification`, and the `## Audit` row carries a `-lead` owner with `grade A` or `grade A+`.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1–AC9  → cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging <case> -- --nocapture → exit 0 + marker
AC10–AC12 → the exact bar blocks above → exit 0 + OK
```

The named fixture file is absent at cut by design, so AC1 and AC3–AC9 are necessarily RED until the implementer creates it; that is the fail-closed anchor. Cut-time read-only gates: doc-integrity `--quiet` REGRESSION=0, ticket-uniqueness 0 duplicates in the working tree, ticket-index-order 0 violations, required-sections PASS, scope-clarity `--staged --quiet` PASS with this ticket actually staged, session stamp order/future PASS, ADR-review staged form PASS. No box is ticked at cut.

**Interleave disclosure at cut:** `HEAD` still carries `docs/tickets/TKT-412-signal-disconnect-presence.md`; its deletion is another lane's uncommitted work. The working-tree uniqueness gate is green only because of that deletion. This cut stages only this ticket and the README row under the irreconcilable-interleave rule; the owning lane must land the deletion so the committed tree holds exactly one numeric-412 file.

**ADR-gate disclosure at cut:** `node scripts/gate-adr-review-integrity.mjs --staged` exits 0 with `REGRESSION=0`, but it scanned **0** ADRs and **0** tickets because this cut stages no ADR and no ADR-bound ticket — the green is vacuous, not proof of this ticket's ADR hygiene. The full-corpus form `node scripts/gate-adr-review-integrity.mjs` reports `REGRESSION=4`, all four `[F2]` findings on `ADR-039a-consumer-id-read-carrier.md` carriers pointing at `TKT-410e` AC1/AC2/AC8/AC11, which are foreign, another lane's files, and are not staged or repaired here. This ticket links no ADR and introduces no ADR pin, so the staged form is the applicable gate; the corpus drift is reported, never rewritten.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: `cargo test -p signal --test rtc_signal_debug_logging -- --nocapture` | <exit 0 + markers> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `cargo fmt --check -p signal` + `cargo check -p signal --tests` + scoped clippy | <exit 0, findings disclosed> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA cited, Status → done> |

## Files touched (TKT-412)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-412-signal-debug-cause-logging.md | 2026-11-28 | <short SHA> |
| docs/tickets/README.md | 2026-11-28 | <short SHA> |

## Risks / open questions

- The old numeric-412 ticket file is deleted only in the working tree at cut; until that foreign deletion lands, the committed tree transiently carries two numeric-412 files. Escalated to the Supervisor at cut, not repaired here.
- `git diff HEAD --exit-code -- apps/signal/Cargo.toml` in AC11 is a whole-file byte guard: a concurrent lane editing that file would make the bar red without this ticket adding a dependency. Re-run at close and record any foreign change as a disclosure, never repair it.
- If a backtrace is not symbolized in the test profile, AC5 needs a recorded limitation rather than a synthesized stack string; the helper must still capture a real `std::backtrace::Backtrace`.
- The two pre-existing foreign clippy findings at `apps/signal/src/rtc/signaling/auth.rs:167` and `apps/signal/tests/rtc_presence_bridge.rs:312-313` are carried forward, not fixed here.
- No live join is reproduced by this ticket: the 15 s `JoinError` is motivation, not an AC. Live proof stays with TKT-207g.
