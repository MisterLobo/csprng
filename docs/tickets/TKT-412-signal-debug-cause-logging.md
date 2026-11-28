<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-412 — Signal DEBUG=1 full debug and stack cause logging

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security, dx
- **Status:** open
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
- **R5a — Qualifier to R5 (fix pass 2026-11-28, by addition; supersedes the literal reading of "unmasked", never the R5 row itself).** "The raw error text stays unmasked" in R5 is **not** absolute: it means unmasked **except the single disclosed secret/PII redaction exception pinned in R8**. Where an error variant embeds a ticket, bearer, JWT claim, tenant secret, TURN secret value, cookie content, or participant PII, only that substring is redacted to `<redacted>` and the exception is disclosed in `## Decision log`. AC8's no-secrets/no-PII bar is unchanged and binding; R5's "unmasked" clause must never be read as authorizing those bytes. Supersedes: the literal, unqualified reading of R5 only.

- **R12 — Closed stage indicators on the Signal live-session path.** With `DEBUG=1`, the progression join → room lifecycle → room:peers → presence → leave/disconnect emits one closed stage indicator per successful stage: `LIVE_SESSION_JOIN_ACK_OK`, `LIVE_SESSION_ROOM_LIFECYCLE_OK`, `LIVE_SESSION_PEERS_EMIT_OK`, `LIVE_SESSION_PRESENCE_PUBLISH_OK`, `LIVE_SESSION_LEAVE_OK`, `LIVE_SESSION_DISCONNECT_OK`. Each is a structured `live_session_stage` field on one `tracing::debug!` record emitted from the success branch it names; no new env name, no new dependency, no change to the 401 envelope, `ServerMessage` shape, presence carrier, ADR text or tenant isolation. Supersedes: none.
- **R13 — Failed stages carry the indicator suffix plus the raw cause.** On any failure in those stages, `DEBUG=1` emits the matching `LIVE_SESSION_*` indicator with the `_FAILED` suffix **and** the exact raw underlying error through the existing three-argument `debug_cause`; a class-only token in place of the cause is prohibited. All 19 landed closed `site` tokens stay wired. Supersedes: none.
- **R14 — Silence and secret boundary extend to indicators.** With `DEBUG=0` or unset, no indicator and no raw cause is emitted. No indicator or raw cause may carry a tenant id, participant PII, alias, join ticket, bearer, JWT claim value, TURN secret or cookie; the disclosed `PeerNotInRoom` `<redacted>` exception (R8/R5a) stays the only redaction. The prod + `DEBUG=1` FATAL gate and the existing AC1–AC16 security surface stay byte-identical. Supersedes: none.

- **R15 — Raw cause is emitted at ERROR level with a grep-able root-cause marker (by addition 2026-11-28).** User ruling verbatim: "the raw error must be logged as an ERROR" and "so hard to find the root cause in these logs". With `DEBUG=1`, `debug_cause` emits exactly ONE `tracing::error!` record per failure site — NOT `tracing::debug!` — carrying `cause = %err` (raw `Display`, unmasked except the disclosed `PeerNotInRoom` redaction of R8/R5a), `site = %site`, a structured `stack` from `std::backtrace::Backtrace::force_capture()`, and the constant field `root_cause = "LIVE_SESSION_ROOT_CAUSE"` so one grep finds the root cause. `tracing::error!` is deliberate: the landed DEBUG records were too noisy and effectively invisible in the operative logs; one ERROR record per failure with a constant marker is findable. The exact signature `pub fn debug_cause(site: &'static str, err: &dyn Display, debug_enabled: bool)` stays byte-identical to the AC14 needle — only the body changes. `file`, `line` and `target` come from the subscriber. With `debug_enabled == false` there is NO record at all, including no ERROR record. Supersedes: the literal `DEBUG` emission-level reading of R4/R5 only; their rows stay byte-identically and their coverage, raw-cause and stack requirements are unchanged.
- **R16 — Failure indicators stay paired with the raw-cause ERROR record (by addition 2026-11-28).** The six `_FAILED` `live_session_stage` indicators stay on their existing failure branches with byte-identical tokens; the paired `debug_cause` record is now the ERROR-level record of R15 and carries `root_cause = "LIVE_SESSION_ROOT_CAUSE"`. No class-only token may replace the raw cause. Supersedes: none; R13 is unchanged.
- **R17 — Gate, silence, FATAL and redaction surface stay byte-identical (by addition 2026-11-28).** The `DEBUG == "1"` enable switch at the composition root, `DEBUG=0` silence (now explicitly including the ERROR level), the prod + `DEBUG=1` FATAL before any listener/subscriber, and every secret/PII redaction rule of R8/R5a stay byte-identical. No new env name, no new dependency, no change to `ServerMessage` or `warn!` lines, no schema or wire field. Supersedes: none.

- **R18 — Every registered Signal socket.io WS event handler emits a DEBUG entry indicator (by addition 2026-11-28).** With the startup `DEBUG=1` boolean enabled, each handler closure registered in `connect_handler` for the event names `join`, `clientmessage`, `offer`, `answer`, `ice`, `get-router-caps`, `transport-connect`, `leave`, plus the `on_disconnect` callback, emits exactly one `tracing::debug!(live_session_stage = %token)` record with the exact token `WS_EVENT_<NAME>_RECEIVED` at handler entry via the existing pure `live_session_stage(token, startup_debug_enabled())` seam. The record carries the event-name token only: no room id, peer id, alias, join ticket, bearer, JWT claim, tenant secret, TURN secret, cookie, transport id or participant PII is allowed in any field. Supersedes: none.
- **R19 — Handler-level failures pair the `_FAILED` indicator with the raw cause at ERROR (by addition 2026-11-28).** For each of the nine names, any handler-level failure emits the exact `WS_EVENT_<NAME>_FAILED` token through `live_session_stage` AND the existing three-argument `debug_cause("ws_<name>", &e, enabled)` at ERROR level with the exact raw underlying `Display` (redaction per R8/R5a only), the closed `ws_<name>` site and a non-empty `stack`; for `on_disconnect`, failure means a publish/disposal error. A class-only token may not replace the raw cause, and no new helper signature or `debug_cause` body change is authorized. Supersedes: none.
- **R20 — Acks, responses, gate and redaction surface stay byte-identical (by addition 2026-11-28).** Existing handler acks and `ServerMessage`/JSON response shapes, all `warn!` and `error: e.to_string()` lines, the `DEBUG == "1"` enable gate, `DEBUG=0` silence, prod + `DEBUG=1` FATAL, and every R8/R5a/R14 secret/PII redaction rule stay byte-identical; no new env name, no new Cargo dependency and no live venue is introduced. Proof is hermetic through a fake-socket fixture with a scoped capture subscriber. Supersedes: none.
- **R21 — Each dispatched `clientmessage` media action emits a distinct DEBUG token and a paired raw-cause ERROR record (by addition 2026-11-28, folded into this same amendment).** Inside `handle_client_message`, each successfully dispatched action emits one distinct structured `live_session_stage` token at DEBUG — `WS_CLIENTMESSAGE_CONNECT_PRODUCER`, `WS_CLIENTMESSAGE_CONNECT_CONSUMER`, `WS_CLIENTMESSAGE_PRODUCE`, `WS_CLIENTMESSAGE_CONSUME` — and each failure arm emits the matching `_FAILED` token plus the existing three-argument `debug_cause("ws_clientmessage_<action>", &e, enabled)` at ERROR with the raw underlying error. No transport id, producer/consumer id, RTP parameter, room/peer id, alias, ticket, claim or secret may appear in any indicator; only the action token and the raw error class/text permitted by the existing redaction rules. Supersedes: none.

- **R22 — Dev-only file sink mirrors the same diagnostics to a fixed file under `DEBUG=1` (by addition 2026-11-28).** With `DEBUG=1` in a non-production venue, Signal writes the SAME records it emits to stdout to a dev-only file at the fixed path `tmp/signal-debug.log`, relative to the Signal runtime CWD (`apps/signal` in native dev): the `root_cause = "LIVE_SESSION_ROOT_CAUSE"` ERROR records (raw `cause`, `site`, `stack`), the `live_session_stage` success and `_FAILED` indicators, and the WS handler/clientmessage entry and `_FAILED` indicators. The file is opened ONCE at the composition root (append-or-create) and the existing `fmt()` layer tees each formatted event to both stdout and the file via a `MakeWriterExt`-style fanout; no second subscriber, no per-event open, and no change to the logger bodies. `DEBUG=0` creates and writes NO file; prod + `DEBUG=1` stays FATAL before any file is opened. The path is fixed — no new env name and no new ignore rule (root `.gitignore:5` already ignores `tmp`). Supersedes: none.
- **R23 — The file's field boundary equals the stdout boundary (by addition 2026-11-28).** The file receives exactly the same serialized events as stdout, with no additional field and no looser rule: no join ticket or bearer, JWT claim value, tenant secret, TURN secret value, cookie content, participant PII, room/peer id, alias, transport/producer/consumer id or RTP parameter may appear in any field or raw cause, and the disclosed `PeerNotInRoom` `<redacted>` wrapper (R8/R5a) stays in force. The file is a TEE of the stdout stream, not a second logger that logs secrets "for diagnosis completeness". Supersedes: none.
- **R24 — Reuse `tracing-subscriber` only; append-only dev file with manual cleanup; STOP if the fanout is not expressible (by addition 2026-11-28).** No new Cargo dependency: no `tracing-appender`, no rotation crate, no backtrace crate, and no new env name. Open once at the composition root with append-or-create semantics; the file is gitignored and disposable and its cleanup is a documented manual dev action — no retention policy, truncation or rotation in code. If the implementer finds the enabled `tracing-subscriber` feature set cannot express the `MakeWriterExt` fanout, STOP and record the exact limitation in this ticket; do NOT add a crate or widen the dependency line (the AC11 scoped no-new-dependency guard stays binding). Supersedes: none.

- **R25 — A real-style native transport must be explicitly connected from the Join ack (by addition 2026-11-28).** With a native transport that registers its `connect` handler but NEVER auto-fires it (the real mediasoup-client behavior), `createMediaPlane` MUST invoke `connect(dtlsParameters, callback, errback)` on BOTH the send and receive native transports — using the Join ack's `producer_transport.dtls_parameters` for send and `consumer_transport.dtls_parameters` for receive — so that both `RtcTransport` instances reach `state === 'connected'` and the existing `RtcTransport.handleConnect` seam emits both tagged `clientmessage` connect actions. No fabricated `rtp_capabilities`, no synthesized `join` ack, no bypass of `clientmessage`, and no change to the dev-only auto-fire fixture's path. Supersedes: none.
- **R26 — The consumed TKT-410/410a/410e seams and the real-media module exports stay byte-identical (by addition 2026-11-28).** The session page's TKT-410/410e block (authoritative participant operand, `room:peers` listener, `socket.emit('join', { alias })` before the cap request), the exported symbol set of `apps/web/src/lib/rtc/media-negotiation.ts`, and the `apps/web/src/lib/rtc/device.ts` blob remain byte-identical to amendment HEAD `2a7c5fc2a46677f15c3fd6c2171f6406ce2f4080`. No new env name, no new dependency, no new credential, and no change to the 401 envelope, `ServerMessage`/`ClientMessage` wire shapes, join-ticket signing, tenant isolation or the dev-only stub paths. Supersedes: none.

- **R27 — The join path must not gate on transport `state === 'connected'` before media negotiation runs (by addition 2026-11-28; supersedes the FIX DIRECTION of R25 only, R25 stays byte-identical).** The installed `mediasoup-client@3.24.5` has no public `connect()` method; its `connect` event fires only from produce/consume. Therefore the fix belongs in `apps/web/src/app/session/[roomId]/page.tsx`: remove or relocate the `waitForConnected` gate at `:881` so the join reaches in-call while transports are still `new`, keep the tagged `clientmessage` connect action flowing through the existing `RtcTransport.handleConnect` seam when produce/consume runs later, and make the `CALLSCREEN_JOIN_WIRED` marker assertion at `:926-929` truthful — never claim connected transports while they are `new`. No fabricated `rtp_capabilities`, no synthesized `join` ack, no bypass of `clientmessage`, no stub, no new env name or dependency. Supersedes: R25's explicit-`connect()` fix direction only.
- **R28 — No connect invocation added to `media-negotiation.ts`; consumed seams stay byte-identical (by addition 2026-11-28).** The real path must leave `apps/web/src/lib/rtc/media-negotiation.ts` with zero `.connect(` and zero `connect.call(` tokens (the landed AC39 no-op helper uses the latter spelling and a literal-only grep would be vacuous). The three TKT-410/410a/410e byte guards of R26/AC40 keep their exact hashes; their meaning is narrowed by addition to the seam only, no longer a proof of join readiness. Supersedes: none.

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
- **Fix-pass alignment: single enable check (2026-11-28, by addition).** `signal_debug_enabled` is called at startup only — once, in the composition root `main.rs` — and the resulting boolean is threaded into every `debug_cause` call as its third argument. The landed phrase "the single enable check used by the logger" is pinned to mean: the logger consumes the boolean computed at startup; it performs no enable check of its own, reads no environment, and re-evaluates no gate. This keeps R1's "only enable switch is `DEBUG == "1"`, read at the composition root" literal and keeps every helper under `apps/signal/src/rtc/**` env-free.
- **Subscriber install in both modes.** Build one `tracing_subscriber::fmt()` builder with `.with_env_filter(filter).with_target(true).with_file(true).with_line_number(true)`; in the JSON branch add `.json().init()`, in the console branch add `.init()` (two `.init()` call sites, one in each arm). Remove no other filter behavior. `LOG_FORMAT=json` changes format only; console mode must install a subscriber too. The misleading unconditional `info!("tracing subscriber initialized (OTLP + console)")` at `main.rs:48` must be moved after a confirmed install in both modes or corrected to state the actual mode.
- **Fix-pass pin: if/else subscriber structure (2026-11-28, by addition; supersedes the landed "one builder" phrasing and AC2's landed `before/after` awk, both retained byte-identically as history).** The operative structure in `main.rs` is `if is_json { <json builder> .json().init() } else { <console builder> .init() }`. Both `.init()` calls are AFTER the `if is_json {` line — one in each arm — and `} else {` must exist. Each arm constructs its own builder carrying `.with_target(true).with_file(true).with_line_number(true)`, because `.init()` consumes the builder and one builder cannot be initialized twice. `LOG_FORMAT` therefore changes format only and console mode installs a subscriber too. The AC2 operative sub-bullet and AC13 assert this structure; the landed AC2 awk (one `.init()` before the `if is_json` line) is a superseded bar and is never rewritten.
- **Debug logger and stack.** New helper `pub fn debug_cause(site: &'static str, err: &dyn std::fmt::Display)` under `apps/signal/src/rtc/signaling/`, gated by a passed-in `debug_enabled: bool`. When enabled it emits one `tracing::debug!` with fields: `site` (the closed token below), `cause = %err` (the raw unmasked `Display`), and `stack = %std::backtrace::Backtrace::force_capture()`. `file`, `line`, and `target` are supplied by tracing's existing metadata; the helper must not invent them. The backtrace is captured only on the enabled path. **No new dependency**: `std::backtrace` is std, and `tracing-error`, `anyhow`, and third-party backtrace crates are not adopted.
- **Fix-pass signature pin (2026-11-28, by addition; supersedes the two-argument `debug_cause` sketch in the bullet above, retained byte-identically as history).** The exact implemented signature is `pub fn debug_cause(site: &'static str, err: &dyn Display, debug_enabled: bool)` (with `use std::fmt::Display;` at the helper module top; `&dyn std::fmt::Display` is the same type but the pinned token form is `&dyn Display`). The third argument is the startup boolean from `signal_debug_enabled`; the backtrace is captured only when it is true. The two-argument form in the landed Implementation details bullet is NOT the contract. AC14 asserts this exact source needle — RED at cut and greenable only with the pinned three-argument form.
- **Closed `site` tokens (pinned, one per failure site).** `connect_middleware_ticket_rejected`, `join_room_lifecycle`, `join_turn_mint`, `join_producer_transport`, `join_consumer_transport`, `join_router_capability`, `join_peer_discovery`, `leave_disposal`, `disconnect_disposal`, `presence_join_publish`, `presence_leave_publish`, `room_lifecycle_leave`, `room_lifecycle_teardown`, `store_connect`, `store_create`, `store_get`, `store_put`, `store_delete`, `turn_mint`. Each named error-return or warn site calls `debug_cause` with its token; existing `ServerMessage::Error` returns and WARN lines stay byte-identical (the DEBUG call is additive).
- **Secret boundary and disclosed exception.** The verified variants (`RoomLifecycleError::{CreateFailed, DestroyFailed, PeerNotInRoom}`, `StoreError::{Backend, Decode, Encode}`, `TurnMinterError::{UnsupportedAlg, EmptySecret}`) carry no ticket, bearer, JWT claim, tenant secret, or TURN secret value — `EmptySecret` renders the literal `empty secret`, never the secret. `PeerNotInRoom` embeds `room_id`/`peer_id`; if either can resolve to participant PII, the record logs the raw variant and `site` but redacts that substring to `<redacted>`, and the exception is recorded in `## Decision log`. No new credential is introduced and no PII is emitted.
- **Hermetic fixture file (new).** `apps/signal/tests/rtc_signal_debug_logging.rs` with top-level tests, no `t.Run` equivalent, exact names: `console_subscriber_installs_with_file_line_target` (AC1), `debug_enabled_logs_raw_empty_secret` (AC3), `debug_enabled_logs_raw_create_failed` (AC4), `stack_field_is_nonempty_with_call_site` (AC5), `debug_off_emits_no_raw_or_stack` (AC6), `production_debug_fatal_is_fail_closed` (AC7), `captured_debug_has_no_ticket_secret_or_pii` (AC8), and `rust_log_override_and_trace_directive` (AC9). Each prints its marker with `println!` AFTER its assertions; markers are `CONSOLE_SUB_FILE_LINE_TARGET=1`, `RAW_CAUSE_EMPTY_SECRET=1`, `RAW_CAUSE_CREATE_FAILED=1`, `STACK_FIELD_HAS_CALL_SITE=1`, `DEBUG_OFF_NO_RAW_OR_STACK=1`, `PROD_DEBUG_FATAL=1`, `NO_SECRETS_IN_RAW=1`, `RUST_LOG_OVERRIDE_AND_FILTER=1`. Tests use a scoped subscriber (`tracing::subscriber::with_default`) over `tracing_subscriber::registry()` with a `fmt::Layer` writing into an in-memory capture, so no global subscriber is installed and no service, env census, wall-clock wait, or venue is involved.
- **AC shell form (binds every test AC).** Capture output before grepping; no bare piped grep and no `✓` dependency:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging <case> -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '<MARKER>' && echo OK
  ```
  A missing, renamed, or skipped fixture yields no marker and fails closed.

### Reopen pin — live-session stage indicators (2026-11-28, by addition)

All `file:line` pins below were verified from `git show HEAD:<path>` bytes at reopen HEAD `10fe37b066b7a915786af1426561256f3d600afc`; `endpoint.rs`, `room_lifecycle.rs`, `debug_cause.rs` and `main.rs` are clean against HEAD in the working tree. Pre-flight re-verifies every pin at its own HEAD.

- **Indicator helper and field (no new seam family).** A new pure helper `pub fn live_session_stage(token: &'static str, debug_enabled: bool)` in `apps/signal/src/rtc/signaling/debug_cause.rs` emits exactly one `tracing::debug!(live_session_stage = %token)` record and returns early when `debug_enabled == false`. The boolean is the same startup-carried value already pinned for `debug_cause` (`startup_debug_enabled()` at `debug_cause.rs:32`, computed once at `main.rs:35-36` and installed at `main.rs:45`). No `std::env` read under `apps/signal/src/rtc/**`, no new env name, no new Cargo dependency, no backtrace change. Each indicator is a **structured field** (`live_session_stage`) on that record; the fixture-printed markers below are test output, not wire fields.
- **Raw causes reuse the existing seam.** On every failure branch the call site emits both `live_session_stage("<TOKEN>_FAILED", debug_enabled)` and the existing three-argument `debug_cause("<closed site token>", &e, debug_enabled)` (signature pinned at `debug_cause.rs:72`, unchanged). No class-only token may replace the raw cause. Existing `warn!`, `error: e.to_string()` and `ServerMessage` lines stay byte-identical.
- **Exact `_FAILED` counterparts (2026-11-28, by addition).** The closed failure tokens are, in stage order, `LIVE_SESSION_JOIN_ACK_FAILED`, `LIVE_SESSION_ROOM_LIFECYCLE_FAILED`, `LIVE_SESSION_PEERS_EMIT_FAILED`, `LIVE_SESSION_PRESENCE_PUBLISH_FAILED`, `LIVE_SESSION_LEAVE_FAILED`, `LIVE_SESSION_DISCONNECT_FAILED`. Each is the literal `<matching success token>_FAILED` emitted at the failure branch named below; no other `_FAILED` spelling is authorized and no failure stage is class-only.
- **`LIVE_SESSION_JOIN_ACK_OK`** / `_FAILED` — emitted in `connect_handler`'s `"join"` handler closure (`apps/signal/src/rtc/signaling/endpoint.rs:501-548`): success immediately before `ack.send(&response).ok()` at `:546` on the `ServerMessage::Join` path (`:527`); failure on the non-Join ack path, including the no-identity early return at `:509-514`, with the raw cause from the failure that produced the non-Join response.
- **`LIVE_SESSION_ROOM_LIFECYCLE_OK`** / `_FAILED` — emitted in `handle_join` (`endpoint.rs:794-885`) in the success arm of `state.room_lifecycle.join(...)` at `:802-803`; failure in the `Err(e)` arm at `:804-805` alongside `debug_cause("join_room_lifecycle", …)` at `:805`. The underlying `RoomLifecycle::join` seam is `room_lifecycle.rs:150-186` (success return `Ok(route.router_id().to_string())` at `:185`).
- **`LIVE_SESSION_PEERS_EMIT_OK`** / `_FAILED` — emitted in `SocketPeerDiscovery::emit_peer_set` (`endpoint.rs:481-491`), the success branch of `.emit(peer_discovery::ROOM_PEERS_EVENT, payload).await` at `:482-487` (the `is_err()` check at `:487` is false); failure in the WARN arm at `:488-490`. The current code discards the error with `.is_err()` at `:487`, so the failure branch must bind it to `e` and call `debug_cause` with the raw error while keeping the WARN line at `:489` byte-identical.
- **`LIVE_SESSION_PRESENCE_PUBLISH_OK`** / `_FAILED` — emitted on the successful `PresencePublisher::publish` branches at `endpoint.rs:876-883` in `handle_join` (insert after the `if let Err` block, before `response` at `:884`), at `endpoint.rs:1092-1099` in `publish_disconnect_presence`, and at `endpoint.rs:1147-1154` in `handle_leave`; failure alongside the existing `debug_cause("presence_join_publish", …)` at `:881` and `debug_cause("presence_leave_publish", …)` at `:1097`/`:1152`.
- **`LIVE_SESSION_LEAVE_OK`** / `_FAILED` — emitted in `handle_leave` (`endpoint.rs:1105-1156`) on the `Ok(LeaveResult::…)` match at `:1117-1141` (arms `:1118`, `:1125`, `:1130`); failure in the `Err(e)` arm at `:1135-1136` alongside `debug_cause("leave_disposal", &RedactedRoomError(e), …)` at `:1136`.
- **`LIVE_SESSION_DISCONNECT_OK`** / `_FAILED` — emitted in `connect_handler`'s `on_disconnect` closure at `endpoint.rs:750-787` after `publish_disconnect_presence(...).await` at `:763-770` when `dispose_peer` at `:753` succeeded; failure in `publish_disconnect_presence`'s `Err(e)` arm at `:1088-1090` alongside `debug_cause("disconnect_disposal", &RedactedRoomError(e), …)` at `:1089`. The `PeerNotInRoom` `<redacted>` wrapper stays in force at both disposal sites.
- **Hermetic fixture file and shell form (new).** `apps/signal/tests/rtc_live_session_indicators.rs`, top-level cases `live_join_ack_indicator_is_emitted` (AC17), `live_room_lifecycle_indicator_is_emitted` (AC18), `live_room_peers_emit_indicator_is_emitted` (AC19), `live_presence_publish_indicator_is_emitted` (AC20), `live_disposal_indicators_are_emitted` (AC21), `live_stage_failure_logs_indicator_and_raw_cause` (AC22), `live_session_indicators_silent_when_debug_off` (AC23), `live_session_indicators_carry_no_sensitive_bytes` (AC24). Each prints its own marker with `println!` **after** its assertions. Every Rust bar is hermetic (`FORCE_COLOR=0`, both streams captured, `--nocapture`, capture-then-grep, exactly one exact-line fixture marker, one decisive `OK`, no `✓`, no bare `cargo test … | grep`, no marker containing the `FAIL` substring):
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_live_session_indicators <case> -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- '<MARKER>' <<< "$out")" -eq 1 && echo OK
  ```
  A missing, renamed or skipped fixture yields zero markers and fails closed. No venue, service, credential, port-forward or environment census is used.

### Amendment pin — ERROR-level root-cause logging (2026-11-28, by addition)

User ruling verbatim: "the raw error must be logged as an ERROR" and "so hard to find the root cause in these logs". PM cutter only — this subsection pins the contract for a later implementer; no code, dispatch, QA or close is performed here. Every landed requirement, AC box, decision row and section above stays byte-identical.

- **Body-only change, signature frozen.** The only source change authorized is the BODY of `pub fn debug_cause(site: &'static str, err: &dyn Display, debug_enabled: bool)` in `apps/signal/src/rtc/signaling/debug_cause.rs` — the AC14 signature needle is unchanged byte-for-byte. With `debug_enabled == true` the body emits exactly ONE `tracing::error!` record (NOT `tracing::debug!`) with fields `cause = %err` (raw `Display`, unmasked except the disclosed `PeerNotInRoom` `<redacted>` exception of R8/R5a), `site = %site`, a structured `stack` from a local `let stack = std::backtrace::Backtrace::force_capture();` captured only on the enabled path (std only — no new dependency), and the constant field `root_cause = "LIVE_SESSION_ROOT_CAUSE"` so one grep finds the cause. `file`, `line` and `target` come from the subscriber; the helper invents none. With `debug_enabled == false` the body returns early and emits NO record at all, including no ERROR record. The `live_session_stage` helper keeps its own `tracing::debug!` record byte-identically; only `debug_cause` changes level.
- **Failure branches unchanged.** All six `_FAILED` `live_session_stage` indicators stay on their existing failure branches with byte-identical tokens; the paired `debug_cause` record is the ERROR record above and carries the root-cause marker. No class-only token may replace the raw cause. Existing `warn!`, `error: e.to_string()` and `ServerMessage` lines, the 401 envelope, ADR text, tenant isolation and presence carrier are byte-identical.
- **Gates unchanged.** `DEBUG == "1"` is still the only enable switch, read at the composition root; `DEBUG=0` silence now also means no ERROR record and no root-cause marker; prod + `DEBUG=1` still calls `debug_fatal_reason(debug_enabled, is_production)` and exits FATAL before any listener, relay, consumer or subscriber; every R8/R5a secret/PII redaction rule stays byte-identical. No new env name, no new dependency, no schema or wire field.
- **New hermetic fixtures (single-outcome each).** Two new top-level cases in `apps/signal/tests/rtc_live_session_indicators.rs`: `debug_cause_emits_error_with_root_cause` (AC26) prints `LIVE_SESSION_ROOT_CAUSE_ERROR=1` only after asserting the captured record is at ERROR level and carries `root_cause=LIVE_SESSION_ROOT_CAUSE`, the exact raw `cause`, the `site` and a non-empty `stack`; `debug_off_emits_no_error_record` (AC27) prints `LIVE_SESSION_NO_ERROR_WHEN_OFF=1` only after asserting that with the flag off there is no ERROR record and no root-cause marker. Neither marker contains the `FAIL` substring. Both use the existing scoped-subscriber capture form (both streams captured, `FORCE_COLOR=0`, `--nocapture`, capture-then-`grep -cFx`, exactly one marker, one decisive `OK`, no `✓`, no bare piped grep, no venue). AC28 is a static source guard, not a fixture case.

### Amendment pin — WS event-handler entry, failure and clientmessage-action logging (2026-11-28, by addition)

PM cutter only — this subsection pins the contract for a later implementer; no code, dispatch, QA or close is performed here. Every landed requirement, AC box, decision row and section above stays byte-identical. This subsection includes the user's folded addition "also logs on the client message handlers"; no separate ticket or lettered child is cut.

- **Verified registration surface.** All pins below were read from `apps/signal/src/rtc/signaling/endpoint.rs` at amendment HEAD `3fd78f9a8333e74bf1200e4ab0fadb370778f6e0`; pre-flight re-verifies them at its own HEAD. `connect_handler` at `:507` registers `"join"` at `:509`, `"clientmessage"` at `:566`, `"offer"` at `:587`, `"answer"` at `:612`, `"ice"` at `:633`, `"get-router-caps"` at `:661` and again at `:691`, `"transport-connect"` at `:684` and again at `:710`, and `"leave"` at `:718`; `socket.on_disconnect` is registered at `:765`. The two stub event names have TWO registrations each in the tree: both closures emit the same entry token at entry, and the fixture asserts the token is present at least once per event name (not an exact count of one). No other event name is in scope.
- **Exact entry/failure token list (closed; no other spelling authorized).** `WS_EVENT_JOIN_RECEIVED` / `WS_EVENT_JOIN_FAILED`; `WS_EVENT_CLIENTMESSAGE_RECEIVED` / `WS_EVENT_CLIENTMESSAGE_FAILED`; `WS_EVENT_OFFER_RECEIVED` / `WS_EVENT_OFFER_FAILED`; `WS_EVENT_ANSWER_RECEIVED` / `WS_EVENT_ANSWER_FAILED`; `WS_EVENT_ICE_RECEIVED` / `WS_EVENT_ICE_FAILED`; `WS_EVENT_GET_ROUTER_CAPS_RECEIVED` / `WS_EVENT_GET_ROUTER_CAPS_FAILED`; `WS_EVENT_TRANSPORT_CONNECT_RECEIVED` / `WS_EVENT_TRANSPORT_CONNECT_FAILED`; `WS_EVENT_LEAVE_RECEIVED` / `WS_EVENT_LEAVE_FAILED`; `WS_EVENT_DISCONNECT_RECEIVED` / `WS_EVENT_DISCONNECT_FAILED`. For `on_disconnect`, failure means a publish/disposal error, not an absent client ack.
- **Exact `site` tokens for the paired ERROR records.** `ws_join`, `ws_clientmessage`, `ws_offer`, `ws_answer`, `ws_ice`, `ws_get_router_caps`, `ws_transport_connect`, `ws_leave`, `ws_disconnect` — the underscored form of `<NAME>`, not the hyphenated wire event string. If a handler has more than one failure arm, every handler-level failure arm emits both the `_FAILED` token and its `debug_cause` with that same closed site; no new site spelling is authorized.
- **Emission mechanics.** At each handler entry, call `live_session_stage("<TOKEN>_RECEIVED", startup_debug_enabled())` before any identity lookup or dispatch. In existing `Err`/error-return arms, bind the error as `e` and call `debug_cause("ws_<name>", &e, startup_debug_enabled())`. Do not add a new helper signature, alter `debug_cause` (AC14 signature needle and AC28 body guard stay byte-identical), or re-read the environment under `apps/signal/src/rtc/**`. Where a handler already emits `LIVE_SESSION_*` indicators or `debug_cause` calls — the join closure at `:515-561`, the disconnect closure at `:765-788`, and the leave/disposal sites — those landed calls stay byte-identical and the WS-event calls are additive alongside them. Every `warn!`, `ServerMessage` and `error: e.to_string()` line stays byte-identical.
- **Folded clientmessage action pins.** `handle_client_message` is at `:916-1001`: the combined `ConnectProducerTransport | ConnectConsumerTransport` or-pattern at `:925-932`, `authorize_connect` `Err` arm at `:940-944`, transport-connect `Err` arm at `:952-954`, `Produce` arm at `:957-975` (`authorize_publish` `Err` at `:971-973`), and `Consume` arm at `:976-999` (`authorize_consume` `Err` at `:996-998`). The two connect variants are matched by one or-pattern: the implementer must split or tag that arm so each emits **its own** distinct success token — `WS_CLIENTMESSAGE_CONNECT_PRODUCER` for `ConnectProducerTransport`, `WS_CLIENTMESSAGE_CONNECT_CONSUMER` for `ConnectConsumerTransport` — while leaving the shared authorization and `ServerMessage::TransportConnected { transport_id }` response byte-identical. `Produce` success emits `WS_CLIENTMESSAGE_PRODUCE`; `Consume` success emits `WS_CLIENTMESSAGE_CONSUME`. Each failure arm emits the matching `_FAILED` token plus `debug_cause("ws_clientmessage_connect_producer" | "ws_clientmessage_connect_consumer" | "ws_clientmessage_produce" | "ws_clientmessage_consume", &e, enabled)` at ERROR with the raw underlying error; the existing `error: e.to_string()` acks stay byte-identical. The startup boolean is obtained from the existing `startup_debug_enabled()` seam (threaded as an added private-function parameter or read once there) — never a new env read. Entry-only logging cannot tell which media primitive failed, so these per-action tokens are required; indicators carry the action token only — no transport id, producer/consumer id, RTP parameter, room/peer id, alias, ticket, claim or secret — and raw errors remain subject to the R8/R5a `RedactedRoomError` exception.
- **Field boundary.** All new indicators carry the token only: no room id, peer id, alias, join ticket, bearer, JWT claim, tenant secret, TURN secret, cookie, transport id, producer/consumer id or RTP parameter. The raw cause continues through the existing three-argument `debug_cause` ERROR record with the disclosed `<redacted>` exception unchanged. `DEBUG=0` stays silent for every new record; prod + `DEBUG=1` stays FATAL before any listener or subscriber.
- **Hermetic fixture (new).** `apps/signal/tests/rtc_ws_event_logging.rs` with top-level cases `ws_join_handler_entry_is_logged` (AC29), `ws_media_handler_entries_are_logged` (AC30), `ws_stub_handler_entries_are_logged` (AC31), `ws_leave_and_disconnect_entries_are_logged` (AC32), `ws_handler_failure_logs_raw_cause` (AC33), and `ws_clientmessage_actions_are_logged` (AC34). Each prints its own marker with `println!` **after** its assertions. The fixture drives the registered handlers with fake socket/fakes (fake authorizer doubles for the four clientmessage actions — success and failure), no venue, no service, no credential, no port-forward and no environment census, using a scoped `tracing` subscriber over an in-memory capture. Every Rust bar uses the pinned capture-then-grep form: `FORCE_COLOR=0`, both streams captured, `--nocapture`, capture-then-`grep -cFx`, exactly one exact-line marker, one decisive `OK`, no `✓`, no bare `cargo test … | grep`. AC33 drives the `join` handler with a failing room-lifecycle double returning `RoomLifecycleError::CreateFailed("ws_cause_sentinel_do_not_log_pii")` and asserts `WS_EVENT_JOIN_FAILED`, `site = ws_join`, the exact raw `cause`, `root_cause = LIVE_SESSION_ROOT_CAUSE`, a non-empty `stack`, and absence of the six PII/secret sentinel classes. AC34 drives all four actions through the fake authorizer on both success and failure and asserts each distinct success token and each `_FAILED` + ERROR raw-cause pair.
- **Interface boundaries.** `live_session_stage`, `debug_cause` and `startup_debug_enabled` — **read-only consumed**; no signature or body change and no new helper family. `Authorizer`, `ServerMessage`, ack payloads, 401 envelope, ADR-052/022/022b text, presence carrier and TKT-410/410a–410f/411 behavior — **owned by their own tickets**, byte-identical here. `DEBUG`/`LOCO_ENV` — **read only at the composition root**; no env read is added under `apps/signal/src/rtc/**`. The new fixture owns capture and fake doubles only; it does not own or modify any production seam.

### Amendment pin — dev-only debug file sink (2026-11-28, by addition)

PM cutter only — this subsection pins the contract for a later implementer; no code, dispatch, QA, close or push is performed here. Every landed requirement, AC box, decision row, Audit row and section above stays byte-identically; all bytes in this amendment are additions. The WS-handler amendment pin committed at `226d588be` and the close stop line at `77a46e252`, so this slice is applied by addition, not folded into a pending amendment.

- **Fixed path, ignore and gate.** The sink path is the literal `tmp/signal-debug.log`, relative to the Signal runtime CWD (`apps/signal` in native dev). Verified read-only at amendment HEAD: `git check-ignore -v apps/signal/tmp/signal-debug.log` → `.gitignore:5:tmp	apps/signal/tmp/signal-debug.log`. No new `.gitignore` rule, no configurable path and no new env name (explicitly no `SIGNAL_DEBUG_LOG_PATH` or similar) — one switch (`DEBUG == "1"`, read at the composition root) still owns custody. `DEBUG=0` opens and writes no file at all; prod + `DEBUG=1` still calls `debug_fatal_reason` at `main.rs:41-44` and exits FATAL before any file is opened, before any listener, relay, consumer or subscriber.
- **One open, append-or-create, tee the existing `fmt()` layer.** In the composition root `apps/signal/src/bin/main.rs` only, open the file once with `std::fs::OpenOptions::new().create(true).append(true).open("tmp/signal-debug.log")`, then fan the existing `fmt()` writer out so each formatted event goes to BOTH stdout and the file via `tracing_subscriber::fmt::writer::MakeWriterExt`-style composition (e.g. `std::io::stdout.and(file)`). Both the console and JSON arms keep their byte-identical `.with_target(true).with_file(true).with_line_number(true)` and exactly one `.init()` per arm; `LOG_FORMAT` remains format-only. No second subscriber, no global writer install, no per-event open, no change to the `debug_cause` or `live_session_stage` bodies, no change to the AC14 three-argument signature needle or AC28's function-scoped body guard.
- **Feature-missing STOP line.** Verified read-only at cut: `apps/signal/Cargo.toml:17` is `tracing-subscriber = { version = "0.3", features = ["env-filter", "json"] }` with default features NOT disabled, so the `fmt` feature and `MakeWriterExt` are present (`pub trait MakeWriterExt` resolves in `tracing-subscriber-0.3.23/src/fmt/writer.rs`). If the implementer nonetheless finds the fanout genuinely unexpressible with the enabled features, STOP and record the exact compiler error and feature set in this ticket — do NOT add `tracing-appender`, a rotation crate, or any new dependency line; R24 and the AC11 scoped no-new-dependency guard stay binding.
- **Append-only lifecycle, no retention in code.** The file is opened in append mode. A long-running dev session may grow it; that is accepted for a disposable dev-only diagnostic. Cleanup is a documented manual dev action (`rm` of the gitignored file), not a policy enforced by code: no rotation, truncation, size cap, TTL or retention logic is added. No production path ever opens the file — the FATAL gate precedes it.
- **Field boundary identical to stdout.** The sink receives the exact same serialized events with the same fields; no extra field is added for the file and nothing that stdout suppresses is emitted to the file. The disclosed `RedactedRoomError` `<redacted>/<redacted>` exception (R8/R5a) stays in force at all three id-bearing sites (`endpoint.rs` disposal sites and `room_lifecycle.rs` teardown). A second copy of the diagnostics must not become a second, looser secret boundary.
- **Hermetic fixture file (new, independent of the in-flight WS fixture).** `apps/signal/tests/rtc_debug_file_sink.rs` with top-level cases `debug_file_has_root_cause` (AC35), `debug_off_creates_no_file` (AC36), and `debug_file_has_no_secrets` (AC37). A new file is pinned rather than adding cases to `apps/signal/tests/rtc_ws_event_logging.rs`, which is a foreign in-flight lane's untracked file at amendment HEAD; this keeps the sink proof hermetic and independent. Each case installs a scoped `tracing` subscriber over a `fmt::Layer` writing to a scoped file writer inside a hermetic temp directory (no global subscriber, no venue, no service, no env census, no port-forward, no credential), drives `debug_cause`/`live_session_stage` with explicit booleans, reads the file bytes, asserts, and prints its exact marker with `println!` AFTER all assertions. Every Rust bar uses the pinned capture-then-grep form (`FORCE_COLOR=0`, both streams captured, `--nocapture`, capture-then-`grep -cFx`, exactly one exact-line marker, one decisive `OK`, no `✓`, no bare `cargo test … | grep`, no marker containing the `FAIL` substring).
- **Interface boundaries.** `debug_cause`, `live_session_stage`, `debug_fatal_reason`, `signal_debug_enabled` and `RedactedRoomError` — **read-only consumed**; no signature or body change and no new helper family. `main.rs` subscriber install — this ticket's change is confined to the writer/fanout at the composition root; the `if is_json`/`} else {` structure, the per-arm metadata calls, `LOG_FORMAT` format-only behavior and the FATAL call stay byte-identical (AC13/AC25/AC28 guards unchanged). `ServerMessage`, the 401 envelope, ADR-052/022/022b text, presence carrier, TKT-410/410a–410f/411 behavior and the `apps/signal/src/rtc/**` env-allowlist enforcement — **owned by their own tickets**, byte-identical here; no env read is added under that tree.

### Amendment pin — plain-text file sink (no ANSI escapes) (2026-11-28, by addition)

PM cutter only — this subsection pins the contract for a later implementer; no code, dispatch, QA, close or push is performed here. Every landed requirement, AC box, decision row, Audit row and section above stays byte-identically; all bytes in this amendment are additions. This slice is applied by addition to the landed dev-only file-sink amendment pin; no new ticket and no lettered child is cut.

- **Verified cause (read-only bytes at amendment HEAD `74817bcafd23f0c1fb285bdb843b90d82d28db81`):** `apps/signal/tmp/signal-debug.log` is 444818 bytes and contains raw ANSI escape bytes — `LC_ALL=C grep -ac $'\x1b' apps/signal/tmp/signal-debug.log` → **1691** ESC-bearing lines; `\x1b[2m` → **1691**, `\x1b[34m` → **1502**, `\x1b[31m` → **30**. `head -n 3 | cat -v` shows `^[[2m2026-11-28T05:15:17.530849Z^[[0m ^[[32m INFO^[[0m …`. The file sink currently shares the console `tracing_subscriber::fmt()` layer: `main.rs:75-78` builds one `BoxMakeWriter` fanout `std::io::stdout.and(Arc::clone(file))` and `main.rs:85`/`:94` pass that single writer into one `fmt()` builder per arm. `fmt()` emits ANSI by default, so the durable file receives the same escape-decorated bytes as the console. The user cannot read the file; that is the defect this amendment repairs. The log file is gitignored and disposable — no byte of it is staged, edited or repaired here.
- **Separate plain-text file layer; console formatting unchanged.** The file sink MUST be its OWN `tracing_subscriber::fmt()` layer with `.with_ansi(false)`, writing to the already-opened `Arc<File>`. The stdout/console layer keeps its current formatting (ANSI in the console arm, `.json()` in the JSON arm) and its `with_target(true).with_file(true).with_line_number(true)` metadata calls byte-identically. Both layers are registered in the SAME single `.init()` per subscriber arm via `tracing_subscriber::registry().with(console_layer).with(file_layer).with_env_filter(log_filter)…init()` (or the equivalent layer-composition form the enabled `tracing-subscriber` features express); no second subscriber, no double-init, and the `if is_json` / `} else {` two-arm structure of AC2/AC13 is unchanged. No new dependency (only the existing `tracing-subscriber` pin at `apps/signal/Cargo.toml:17`), no new env name, path stays `tmp/signal-debug.log`; the `DEBUG == "1"` gate, `DEBUG=0` silence, prod + `DEBUG=1` FATAL before any open/listener/subscriber, append-or-create custody, and every R8/R5a/R23 secret/PII redaction rule stay byte-identical. This supersedes ONLY the single-layer `stdout.and(Arc<File>)` fanout mechanism pinned in R22 and in the landed dev-only file-sink amendment pin at `main.rs:75-78`/`:85`/`:94` (both retained byte-identically as history); every other clause of R22/R23/R24 is unchanged.
- **Implementation note — replace the fanout, keep the AC2/AC13 guard.** Replace the current `stdout.and(Arc<File>)` fanout through one layer (`main.rs:75-78`, `:85`, `:94`) with two layers: a console layer writing to `std::io::stdout` with ANSI exactly as today, and a file layer writing to the opened `Arc<File>` with `.with_ansi(false)`; compose both with `.with(...)` before `.init()` in each arm. **Byte verification of the guard at amendment:** the AC13 operative AWK was executed verbatim against current `apps/signal/src/bin/main.rs` and printed `OK`, exit 0 — `grep -cF '.init()'` → **2** (one per arm), `} else {` present, and `with_target(`/`with_file(`/`with_line_number(` present in both arms. Adding `.with(...)` layer composition introduces no `.init()` token, so the "exactly one `.init()` per arm" guard still holds under the pinned composition. **STOP condition:** if the implementer finds that composing two layers with the enabled `tracing-subscriber` feature set cannot keep exactly one `.init()` per arm (for example, it would require a second `.init()` or a second subscriber), STOP, record the exact compiler error and feature set in this ticket, and do not break AC2/AC13 — do not add a crate, a second subscriber, or a second `.init()` as a workaround (R24 and the AC11 scoped no-new-dependency guard stay binding).
- **Hermetic fixture case (new, added to the existing file).** Add one top-level case `debug_file_has_no_ansi_escapes` to `apps/signal/tests/rtc_debug_file_sink.rs` (the existing hermetic file-sink fixture owned by AC35–AC37; no new fixture file and no change to those three cases): with `debug_enabled = true`, drive one `debug_cause("join_room_lifecycle", &RoomLifecycleError::CreateFailed("file_sink_plain_text_sentinel"), true)` ERROR record and at least one `live_session_stage("LIVE_SESSION_JOIN_ACK_OK", true)` indicator, read the scoped file bytes, assert ZERO ESC bytes (`0x1b`) and zero `[2m`, `[34m` and `[31m` byte sequences, and assert the plain-text `root_cause=LIVE_SESSION_ROOT_CAUSE` line is still present; print marker `DEBUG_FILE_PLAIN_TEXT=1` with `println!` **after** all assertions. The marker contains no `FAIL` substring; single outcome (the file is plain text and still carries the root cause). All prior fixture cases, markers and the pinned capture-then-`grep -cFx` shell form stay byte-identical.

### Amendment pin — real transport connect (2026-11-28, by addition)

PM cutter only — this subsection pins the contract for a later implementer; no code, dispatch, QA, close or push is performed here. Every landed requirement, AC box, decision row, Audit row and section above stays byte-identically; all bytes in this amendment are additions. This slice is applied by addition to the landed plain-text file-sink amendment pin; no new ticket and no lettered child is cut.

- **Where the fix belongs.** In `apps/web/src/lib/rtc/media-negotiation.ts`, inside `createMediaPlane` (`:332`), immediately AFTER the real send and receive native transports are created at `:357-358` and BEFORE the page awaits `waitForConnected` at `apps/web/src/app/session/[roomId]/page.tsx:881`, call `connect` on BOTH native transports. Pass `options.ack.producer_transport.dtls_parameters` to the send transport and `options.ack.consumer_transport.dtls_parameters` to the receive transport, together with the callback/errback pair the mediasoup-client transport expects; await both connects (or otherwise wire their callbacks) so the transports are genuinely connected before `waitForConnected` is entered. Extend `MediaTransportLike` in `apps/web/src/lib/rtc/transport.ts` with an OPTIONAL `connect` method if the type boundary requires it. `RtcTransport.handleConnect` (`transport.ts:157-175`) is the EXISTING carrier: it emits the tagged `transport-connect`/`clientmessage` action and flips `transportState` to `connected` only on the server ack, so no new emit path is authorized. The dev-only `DevConnectNativeTransport` (`media-negotiation.ts:254-280`) stays byte-identical and its `queueMicrotask` auto-fire (`:263-273`) remains a hermetic test double only.
- **No new surface.** No new env name, no new dependency, no new credential, no fabricated caps, no synthesized `join` ack and no bypass of `clientmessage`. The production `ack === null` path stays fail-closed at `media-negotiation.ts:336`; this fix drives ONLY the real-ack path. The 401 envelope, `ServerMessage`/`ClientMessage` shapes, join-ticket signing, tenant isolation and dev-only stub paths stay byte-identical (R26/AC40).
- **Hermetic fixture (new, single outcome).** `apps/web/src/app/session/real-transport-connect.spec.tsx` with ONE top-level `it(...)` named exactly `initiates explicit transport connect for a real-style native transport (REAL_TRANSPORT_CONNECT_INITIATED)`. Its fake native transport implements `MediaTransportLike` WITH an explicit `connect(dtlsParameters, callback, errback)` method and registers the `connect` handler but DOES NOT auto-fire it (unlike `DevConnectNativeTransport` at `media-negotiation.ts:263-273`). The fixture supplies a complete valid `type:"join"` ack through `readJoinMediaAck` with non-empty `rtp_capabilities` and DISTINCT producer/consumer `dtls_parameters`, then asserts all three halves of ONE outcome: (1) `connect` was invoked on both native transports with the matching ack `dtls_parameters`; (2) both `RtcTransport` instances reach `state === 'connected'`; (3) the fake socket observed both tagged `clientmessage` connect actions (`connect_producer_transport` and `connect_consumer_transport`). Only after all assertions does it print `REAL_TRANSPORT_CONNECT_INITIATED=1` with `console.log` (rendered four-space-indented by Jest). The marker contains no `FAIL` substring. No venue, service, credential, port-forward, environment census or browser RTC stack; the case is top-level because an anchored `--testNamePattern` skips `describe`-wrapped cases on this toolchain.
- **Pinned shell form (identical to TKT-410a's proven `@csprng/web` form).** Capture both streams, require the exact Jest summaries, zero uppercase `FAIL`, exactly one four-space-indented marker, one decisive `OK`, no `✓` count, no bare piped grep:
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-transport-connect.spec.tsx' --testNamePattern='REAL_TRANSPORT_CONNECT_INITIATED' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    REAL_TRANSPORT_CONNECT_INITIATED=1')" = 1 && echo OK
  ```
  A missing, renamed or skipped fixture fails closed with no marker and no `OK`. AC39 is this bar verbatim; AC40 is the byte-identity guard over the consumed seams plus the new fixture's existence.

### Amendment pin — corrected pre-connect deadlock mechanism and fix location (2026-11-28, by addition; PM cutter only)

PM cutter only — this subsection pins the contract for a later implementer; no code, dispatch, QA, close or push is performed here. Every landed requirement, AC box, decision row, Audit row and section above stays byte-identically; all bytes in this subsection are additions. This slice supersedes ONLY the fix direction of the landed "Amendment pin — real transport connect" above (the bullet starting "Where the fix belongs"): its instruction to add an explicit `connect()` inside `apps/web/src/lib/rtc/media-negotiation.ts` before `page.tsx:881` is INCOMPLETE/WRONG and is retained byte-identically as superseded history.

- **Verified mechanism (read-only bytes at HEAD `32863ba68dcb0af0471a57fd08206d6b46a69604`).** Installed `mediasoup-client@3.24.5` `node_modules/mediasoup-client/lib/Transport.d.ts:110` declares `connect` as an EVENT, `:209` a `connectionState` getter, `:230` `restartIce`; there is no `connect(...)` call signature, and mediasoup-client fires that event only from produce/consume. `apps/web/src/app/session/[roomId]/page.tsx` has no produce/consume call at all, while `:881` awaits `waitForConnected`, whose loop `:352-368` requires every `RtcTransport.state === 'connected'`; that state changes only in `RtcTransport.handleConnect` (`apps/web/src/lib/rtc/transport.ts:157-175`), driven by the native `connect` event. The 15 s timer at `page.tsx:942` therefore rejects the generic `JoinError`. `DevConnectNativeTransport` auto-fired `connect` via `queueMicrotask` (`media-negotiation.ts:263-273`), which is why hermetic suites stayed green. The AC39 implementer's `connectFromJoinAck` (`media-negotiation.ts:333-345`, calls at `:404`/`:408`) checks `typeof connect !== 'function'` and returns `Promise.resolve()`, so it is a no-op with the installed client.
- **Where the fix belongs — `apps/web/src/app/session/[roomId]/page.tsx`, NOT `media-negotiation.ts`.** Remove or relocate the pre-in-call `waitForConnected` gate at `:881` so the join can enter in-call without a pre-produce transport connection; the tagged `clientmessage` connect action still flows through the existing `RtcTransport.handleConnect` seam when media negotiation runs. The TKT-410/410e block at `:726-851` is NOT edited: AC42 asserts the SAME three hashes as AC40, so that region's byte guard is retained byte-identically but its meaning is superseded by addition — it now pins the TKT-410/410e seam only, NOT the fix location or join-readiness proof. No fabricated `rtp_capabilities`, no synthesized `join` ack, no bypass of `clientmessage`, no stub, no new env name, no new dependency.
- **Final marker assertion stays honest.** The `CALLSCREEN_JOIN_WIRED` marker at `page.tsx:930` is currently preceded by the assertion at `:926-929` that both transports have `state === 'connected'`. Under the real mediasoup-client path they stay `new` until produce/consume, so that assertion must be removed, relocated, or replaced with a truthful condition; do not claim connected transports while they are still `new`. Keep the rest of the in-call sequence and the marker's assert-then-print discipline intact.
- **No connect invocation added to `media-negotiation.ts` for the real path.** The fix slice must leave `apps/web/src/lib/rtc/media-negotiation.ts` with zero literal `.connect(` tokens AND zero `connect.call(` tokens: the landed AC39 helper spells its invocation `connect.call(...)`, so a literal `.connect(` grep alone would be vacuous. The helper's optional `connect` on `MediaTransportLike` (`transport.ts:105-119`) is not a fix and must not be extended or relied on. AC42 checks both spellings explicitly.
- **Hermetic fixture (new case in the existing file).** Add ONE top-level `it(...)` to `apps/web/src/app/session/real-transport-connect.spec.tsx` named `joins without pre-connect gating and connects on later produce (REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK)`. Its fake native transport implements `MediaTransportLike` WITHOUT a `connect()` method (mediasoup-client-shaped), registers the `connect` handler and fires it ONLY when `produce`/`consume` is invoked — never via `queueMicrotask` or any pre-in-call path. Supply a complete valid `type:"join"` ack through `readJoinMediaAck` with non-empty `rtp_capabilities` and DISTINCT producer/consumer `dtls_parameters`. Assert BOTH halves of ONE outcome: (1) the join reaches in-call while both `RtcTransport` states are still `new` — i.e. it does not block on `state === 'connected'` before in-call; (2) a subsequent produce/consume on those transports emits the tagged `clientmessage` connect actions (`connect_producer_transport` / `connect_consumer_transport`) through the existing `handleConnect` seam. Print `REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK=1` with `console.log` only after all assertions (rendered four-space-indented by Jest); the marker contains no `FAIL` substring. No venue, service, credential, port-forward, environment census or browser RTC stack; top-level because an anchored `--testNamePattern` skips `describe`-wrapped cases on this toolchain. Pass bar (same pinned `@csprng/web` capture-then-grep form as AC39, anchored to the new case):
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-transport-connect.spec.tsx' --testNamePattern='REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK=1')" = 1 && echo OK
  ```
  A missing, renamed or skipped case fails closed with no marker and no `OK`. AC41 is this bar verbatim; AC42 is the byte-identity guard over the consumed seams plus the no-connect-invocation check.

## Prerequisites

No live infrastructure is required or authorized: no NATS, JetStream, TURN, mediasoup worker, database, port-forward, credential, or service start. Cut-time baseline: `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with `REGRESSION=0`; `node scripts/gate-ticket-uniqueness.mjs` reports 0 duplicates in the working tree; `node scripts/gate-ticket-index-order.mjs --quiet` reports 0 violations; `node scripts/gate-ticket-required-sections.mjs` reports PASS; the session stamp gates report PASS; the staged scope-clarity gate reports `1 ticket file(s) scanned` with `REGRESSION=0`. **Stop lines:** (1) if a reviewer finds that `apps/signal/src/rtc/**` would need an env read, stop and route the flag through the composition root instead; (2) if a backtrace cannot be symbolized in the hermetic debug build, stop and record the limitation rather than faking a stack string; (3) if any error variant is found to embed secret material, stop, record the exact variant and source location, and implement the disclosed redaction before proceeding.

- **CLOSE STOP LINE (2026-11-28, user ruling; by addition — no prior text rewritten).** Status must remain open until the real JoinError root cause is identified from the instrumented logs and recorded in the ticket with file:line evidence. QA gates, grade A review and doc-integrity are necessary but not sufficient; no closer may flip done while this stop line is unresolved.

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
| 2026-11-28 | Pass-1 fix set applied by addition only (pre-flight HOLD remediation; Status stays `draft`, no box ticked) | Both pre-flight lanes returned HOLD (technical impl-detail C+, lifecycle C+). Eight blockers fixed in one pass with zero rewrites: (1) AC2's landed awk required a `.init()` before `if is_json {`, contradicting the pinned if/else design — the AC2 operative sub-bullet and AC13 now assert `} else {`, exactly one `.init()` per arm, and `with_target`/`with_file`/`with_line_number` in each arm; executed RED against current `main.rs` and OK against a synthetic if/else file; (2) the exact signature is pinned to `pub fn debug_cause(site: &'static str, err: &dyn Display, debug_enabled: bool)` with `signal_debug_enabled` called at startup only, and AC14 asserts that needle (RED at cut); (3) AC10's "four cause sites" was false — the tree has nine `error: e.to_string()` sites at 801/813/824/832/905/916/935/960/1121, four of them join-handler sites at 801/813/824/832 — prose corrected by addition with the `>=4` floor kept; (4) AC12 was compound and embedded a close-only `## Audit` grade row — split into single-outcome AC15 and AC16, with the `-lead grade A` row pinned as an L8 CLOSE gate, not a promotion bar, and the exact owner token fixed as `-lead` rather than `<team lead>`; (5) AC1/AC7 were fixture-only — AC1 re-scoped to hermetic metadata only and AC7 disclosed, with `main.rs` wiring moved to AC13; (6) R5's "unmasked" qualified by R5a to the single disclosed R8 redaction exception; (7) AC11's whole-file Cargo byte guard was RED on a foreign mediasoup 0.28.1 to 0.33.1 bump — a scoped no-new-dependency guard is operative and green at cut, foreign diff disclosed; (8) metadata refreshed: uniqueness is 703 files / 403 numeric IDs / 0 duplicates with exactly one TKT-412, the numeric-412 interleave RESOLVED by `d024ef19`, and the vacuous staged scope-clarity green replaced by an executed staged run. Landed rows, ACs and sections remain byte-identical; no box ticked, no promotion, no dispatch. | Keeping the before/init awk rejected: it asserts the opposite structure from the pinned if/else and stays RED on the correct implementation. Inventing a signature rejected: AC14 must match the pinned three-argument form or it grades the wrong contract. Treating the `-lead grade A` audit row as a promotion bar rejected: it cannot exist at `draft` and L8 is a close gate. Keeping whole-file Cargo byte identity rejected: it fails on foreign dirty paths and tests the wrong rule. In-place rewrites of landed rows, ACs or sections rejected: immutability protects the review trail; every change lands as an addition. Staging or repairing foreign paths rejected: never commit another lane's scope. |
| 2026-11-28 | Draft → open promotion after dual pass-2 pre-flight ACCEPT (PM cutter only; no dispatch) | Both read-only pre-flight lanes returned ACCEPT at verdict HEAD `462521c3f4c866978f62f67b37e54ec1bcff22c1` (short `462521c3`): technical `backend-lead` ACCEPT, implementation-detail grade A−; lifecycle `backend-qa` ACCEPT, grade A−. Pass count 2 of 10 (pass 1: dual HOLD, technical impl-detail C+ and lifecycle C+; pass 2: dual ACCEPT after the 106-addition fix set landed in `462521c3`). Status flips `draft → open` and the README status cell mirrors in this same commit; all 16 AC boxes stay unticked. Pass-1 → pass-2 fix history (all by addition, landed rows and AC lines byte-identical): the AC2 operative if/else guard plus AC13 replaced the stale before/init awk; AC14 pinned the three-argument `debug_cause` signature; AC10 corrected the nine-site count from the false "four sites" prose while keeping the `>=4` floor; AC12's close-only audit grade row was split into the single-outcome AC15 and AC16 promotion bars; AC1/AC7 were re-scoped so no fixture AC claims `main.rs` wiring; R5a qualified "unmasked" to the single disclosed R8 redaction exception; AC11's scoped no-new-dependency guard replaced the whole-file Cargo byte guard; and metadata was refreshed (one numeric-412 file after `d024ef19`, executed staged scope-clarity run, current gate totals). Non-blocking residuals carried forward, not repaired: AC14 lacks an explicit R-citation — recorded here by addition that its implicit trace is R1/R5, with the landed AC14 line left byte-identical; the startup-boolean threading of `signal_debug_enabled` into every `debug_cause` call and the `PeerNotInRoom` room/peer-id secret/PII redaction wrapper are left to the implementer; R5's "apps/signal/Cargo.toml dependency lines stay byte-identical" phrase is literally false under the foreign mediasoup `=0.28.1` → `=0.33.1` bump, but AC11's scoped guard enforces the actual no-new-dependency rule and is green. Dispatch of the build remains a separate user ruling; no implementer was dispatched by this promotion. | Promoting on the pass-1 HOLD grades rejected: both floors had to clear first. Editing the landed AC14 line to add an R-citation rejected: immutability protects the review trail; the R1/R5 trace is recorded here by addition instead. Rewriting R5's superseded dependency-lines phrase rejected: it is landed history and AC11's scoped guard is the operative bar. Holding the README cell back rejected: the index must resolve to the ticket's status in the same commit. Ticking any AC or dispatching a build rejected: promotion is a lifecycle flip only, and dispatch is the user's explicit ruling. Staging or repairing any foreign path rejected: never commit another lane's scope. |
| 2026-11-28 | Reopen TKT-412 from `done` to `open` for the Signal live-session indicator slice (PM cutter only) | User ruling verbatim: "412 add debug logs on the live session path with indicators". The clarifying question resolved: "scope = SIGNAL live-session path (join → room lifecycle → room:peers → presence → leave/disconnect), and ticket form = REOPEN TKT-412 (not a lettered child)". The landed 19 closed `site` tokens already log raw causes at isolated failure sites, but they do not mark the live-session progression: when a join stops, an operator cannot tell which stage was reached or which stage last succeeded. Closed stage indicators on success and failure branches, with the raw cause retained on failure, make that progression traceable without a live venue. Existing AC1–AC16 and every landed row stay byte-identical; only new Requirements, ACs, pins and evidence are added. | A lettered child (TKT-412a) rejected: the user explicitly chose a reopen of this ticket, and the new slice reuses this ticket's `DEBUG` gate, seams and fixture family. Leaving TKT-412 `done` rejected: a closed ticket cannot carry unticked ACs or be dispatched. Class-only logging rejected: it discards the raw cause that R4/R13 and the standing ruling require. Enabling raw logs in production rejected: the `debug_fatal_reason` fail-closed gate is the corpus ruling, so prod stays FATAL with `DEBUG=1`. |
| 2026-11-28 | Log the raw cause at `tracing::error!` with a grep-able `root_cause = "LIVE_SESSION_ROOT_CAUSE"` marker, by addition (body-only; signature frozen) | User ruling: "the raw error must be logged as an ERROR" and "so hard to find the root cause in these logs". The landed `tracing::debug!` records were too noisy and effectively invisible in the operative logs, so an operator could not find the root cause with one grep. A single constant marker field on one ERROR record gives one grep hit per failure and keeps the raw `cause`, `site` and `stack` intact; the six `_FAILED` indicators stay on their branches, so stage tracing is unchanged. The DEBUG gate and prod FATAL gate stay byte-identical, so this does not widen exposure; only the `debug_cause` body changes and the AC14 signature needle survives. | A new helper with a different signature rejected: it would break the byte-identical AC14 needle and duplicate an existing seam. Emitting ERROR in production rejected: the `debug_fatal_reason` fail-closed gate is the corpus ruling and raw causes must never ship in prod. A class-only token in place of the raw cause rejected: it discards the cause the ruling asks for (R4/R13). Dropping the DEBUG gate rejected: with `DEBUG=0` no record of any level may be emitted, and one switch keeps one fail-closed story. |
| 2026-11-28 | Add DEBUG entry/failure indicators in the Signal WS event handlers with `site=ws_<name>` raw-cause ERROR records (by addition; PM cutter only) | User ruling verbatim: "add logs in the ws event handlers". The 15 s `JoinError` still gives no visibility into which WS event ever reached Signal: the landed closed `site` tokens cover isolated failure sites but not handler entry, so an operator cannot tell whether `join`, a media event, a stub event or teardown ever fired. An entry token plus a paired `_FAILED` + ERROR raw cause on the same handler makes that greppable per event, with hermetic fake-socket proof and an event-name-only field boundary. Existing acks, `warn!` lines, the DEBUG gate and the prod FATAL gate stay byte-identical. | Logging in Core/gateway rejected: the events are registered in Signal's `connect_handler`, so those layers cannot observe handler entry and it would widen custody and scope. Logging raw room/peer ids, alias, ticket, claims or secrets rejected: violates R8/R14 and the standing no-PII rule. A new env name or Cargo dependency rejected: reuse `DEBUG=1` and the existing pure `live_session_stage`/`debug_cause` seams; one switch, license-first. Enabling raw logs in production rejected: the `debug_fatal_reason` fail-closed gate is the corpus ruling. |
| 2026-11-28 | Fold "also logs on the client message handlers" into the same amendment: per-action `clientmessage` dispatch tokens with paired raw-cause ERROR records (no new ticket) | User addition to the in-flight WS amendment. Entry-only indicators show the event arrived but cannot tell which media primitive failed: the `clientmessage` handler dispatches four actions through one authorizer, and a failure must be attributable to the exact action. Distinct `WS_CLIENTMESSAGE_*` success tokens and `_FAILED` + `debug_cause("ws_clientmessage_<action>", &e, enabled)` pairs make the media primitive greppable while carrying only the action token and the raw error permitted by the existing redaction rules. Folded before commit into this same ticket, as instructed. | Logging transport/producer/consumer ids for convenience rejected: they are ids/PII-adjacent and barred by R18/R20/R8/R14. A new helper, env name or dependency rejected: the existing `live_session_stage`/`debug_cause`/`startup_debug_enabled` seams already carry the boolean and the raw cause. Enabling raw logs in prod rejected: prod + `DEBUG=1` remains FATAL. A separate lettered ticket rejected: the user explicitly required the same amendment. |
| 2026-11-28 | CLOSE STOP LINE — TKT-412 stays open until the real JoinError root cause is found from the instrumented logs (user ruling verbatim: "dont close 412 under the root cause on the session join is found") | The diagnostic instrumentation landed across this ticket — raw ERROR root-cause records carrying `root_cause = "LIVE_SESSION_ROOT_CAUSE"`, live-session stage indicators, and WS handler/clientmessage entry plus failure logs — is only valuable if it actually identifies why the user's `JoinError` at the 15 s timer occurs. Green ACs, an `A` review and `REGRESSION=0` prove the logging was built, not that the join was fixed; closing on green bars while the user still cannot join is a symptom/process success with the defect unresolved. A recorded stop line makes the real cause an explicit, checkable precondition with `file:line` evidence before any close. | Close on green gates alone rejected: every AC, the `A` review and the doc gate can hold while the user still cannot join, which is exactly the process-versus-defect confusion the ruling forbids. Cutting a separate ticket for the diagnosis rejected: the user explicitly required this ticket stay open until the cause is found, so diverting the diagnosis to a new ID would evade the stop line. Marking done with a follow-up note rejected: a note does not make the unresolved cause a gate and would let a closer flip `done` before the cause is recorded. |
| 2026-11-28 | Add a dev-only file sink that tees the same DEBUG diagnostics to `tmp/signal-debug.log` (by addition; PM cutter only) | User ruling: "to make it better also output the logs to a file so you can also diagnose the root cause". Console scrollback is lost when a terminal is closed or scrolled, so a post-hoc diagnosis of the 15 s `JoinError` has no durable record; a file mirroring the SAME root-cause ERROR records, live-session stage indicators and WS/clientmessage entry plus `_FAILED` indicators lets an operator grep the root cause after the fact without a live venue. The path is fixed inside the already-gitignored `tmp/` tree (verified `.gitignore:5`) and the tee reuses the existing `tracing-subscriber` writer, so no new env name, no new ignore rule and no new dependency; DEBUG=0 silence and the prod FATAL gate stay byte-identical. Append-only with manual dev cleanup keeps rotation and retention policy out of code. | A new env-configurable path (`SIGNAL_DEBUG_LOG_PATH`) rejected: splits custody of one diagnostic switch and needs new validation and documentation. `tracing-appender` or a rotation crate rejected: new dependency, license review and lockfile churn for a dev-only file; if the enabled features cannot express the fanout the implementer must STOP and record it, not adopt a crate. Production file logging rejected: raw causes and stacks must never ship, and prod + `DEBUG=1` stays FATAL before any file open. Logging secrets, tickets, claims or ids "for completeness" rejected: the file is a tee of the stdout boundary, not a looser second logger (R8/R5a/R23). |
| 2026-11-28 | Emit the file sink through a separate `.with_ansi(false)` `fmt()` layer instead of the ANSI-decorated console fanout (by addition; PM cutter only) | User ruling verbatim: "the logs in the logfile are unreadable. fix it". Read-only bytes at amendment HEAD `74817bcafd` confirm the durable file carries raw ANSI escapes (`\x1b[2m` 1691, `\x1b[34m` 1502, `\x1b[31m` 30; 1691 ESC-bearing lines) because the file shares the console `fmt()` writer fanout, which emits ANSI by default. A diagnostic written for post-hoc root-cause analysis is worthless if an operator cannot read it with an ordinary editor or grep; a separate plain-text layer fixes the defect at the source while leaving the console view unchanged. The fix stays inside the existing `tracing-subscriber` pin, the single `DEBUG=1` switch and the fixed `tmp/signal-debug.log` path, so the fail-closed story and secret boundary are untouched; AC38 proves the bytes are clean and the root-cause line survives. | Stripping escapes when reading rejected: it puts the burden on every operator and tool, leaves unreadable bytes on disk, and does not fix the producer. An env-configurable ANSI toggle rejected: a second switch splits custody of one diagnostic flag and adds validation/documentation for a fixed dev-only file. A new appender crate (`tracing-appender`, a rotation or strip-ANSI writer) rejected: new dependency, license review and lockfile churn where the existing `fmt()` layer already exposes `.with_ansi(false)`. Disabling ANSI globally in the console rejected: it changes the operator's live console view (not requested) and breaks the byte-identical console-formatting pin (AC2/AC13). A second `.init()` or subscriber for the file rejected: it breaks the AC2/AC13 one-`.init()`-per-arm guard and risks double-installing a global subscriber. |
| 2026-11-28 | ROOT CAUSE IDENTIFIED — the browser never initiates the real mediasoup transport `connect()`; recorded with file:line evidence (CLOSE STOP LINE identification condition MET; the fix still must land before close). | Verified read-only at amendment HEAD `2a7c5fc2a46677f15c3fd6c2171f6406ce2f4080`. Instrumented log `apps/signal/tmp/signal-debug.log` (plain-text lines, no ANSI): at 05:35:03Z `:2470` `WS_EVENT_JOIN_RECEIVED`, `:2471` `WS_EVENT_GET_ROUTER_CAPS_RECEIVED`, `:2488` `LIVE_SESSION_ROOM_LIFECYCLE_OK`, `:2500` `LIVE_SESSION_PRESENCE_PUBLISH_OK`, `:2501` `LIVE_SESSION_PEERS_EMIT_OK`, `:2502` `LIVE_SESSION_JOIN_ACK_OK`; then `:2505` `WS_EVENT_DISCONNECT_RECEIVED` at 05:35:18Z (15 s later). Signal had NO failure: `grep -cF root_cause` on that log is 0, so no `LIVE_SESSION_ROOT_CAUSE` ERROR exists, and `grep -cF WS_CLIENTMESSAGE_` is 0 — Signal received zero clientmessage actions. The browser's `ack value:` log is a complete valid `type:"join"` ack carrying producer and consumer transports and non-empty `rtp_capabilities`, so the ack itself is sound. Root cause, verified by bytes: `apps/web/src/app/session/[roomId]/page.tsx:881` awaits `waitForConnected`, whose loop at `:352-368` requires every `RtcTransport.state === 'connected'`; that state changes ONLY in `RtcTransport.handleConnect` (`apps/web/src/lib/rtc/transport.ts:157-175`), invoked when the native transport emits its `connect` event. Real mediasoup-client transports require an explicit `.connect(dtlsParameters)` call and there is NO `.connect(` call anywhere in the page (`grep -cF '.connect('` → 0). Therefore no `clientmessage` connect action is emitted, no state transition occurs, and the outer 15 s timer at `page.tsx:942` rejects with the generic `JoinError`. Hermetic tests passed because `DevConnectNativeTransport` auto-fires `connect` via `queueMicrotask` (`apps/web/src/lib/rtc/media-negotiation.ts:263-273`), masking the production path. This satisfies the CLOSE STOP LINE's identification condition with file:line evidence; it is a diagnosis, not a fix — the transport still never connects. | Blame Signal rejected: the log shows every Signal stage OK and zero `root_cause` ERROR records, so Signal has no failure to repair. Blame the join ticket rejected: the browser holds a complete valid `type:"join"` ack with both transports and non-empty caps, so mint, validation and presence all succeeded. Generic timeout extension rejected: it would only move the 15 s symptom; with no connect call the transport state can never become `connected`, so a longer timer cannot produce a join. Rely on the dev fixture rejected: `DevConnectNativeTransport`'s `queueMicrotask` auto-fire is exactly what hid the production defect, so green hermetic suites are the false green, not proof of a working join. Closing on the diagnosis alone rejected: identification is a stop-line precondition, not a delivered fix. |
| 2026-11-28 | CLOSE-STOP-LINE UPDATE — the stop line's "identify root cause" condition is now MET by the row above; TKT-412 MUST stay open until the FIX is implemented, verified, reviewed and recorded. | The `## Prerequisites` CLOSE STOP LINE requires the real JoinError cause to be identified from the instrumented logs and recorded in this ticket with `file:line` evidence; the row above does exactly that. The same stop line and the user's standing ruling also require more than diagnosis: green ACs, an `A` code review and `REGRESSION=0` prove the logging was built, not that the browser joins. Here the cause is known but the defective code path is untouched — no `.connect(` call exists in the page at this HEAD — so closing now would leave the user's join broken and would reduce a hard gate to a recorded note. `Status` stays `open`, no AC box changes, no QA/close verdict is filed and no implementation lane is dispatched by this amendment. | Flipping `Status` to `qa` or `done` rejected: the fix has not landed, been verified, been independently reviewed or been recorded in `## Audit`. Treating identification as completion rejected: the stop line demands a fix before close, not just a cause. Cutting a new ticket for the fix rejected: it would evade this ticket's explicit stop line. Extending the timeout as a "fix" rejected: a symptom patch that leaves the missing `connect()` cause alive is a `C` under criterion `F` regardless of size. |
| 2026-11-28 | CORRECTION — the root-cause mechanism recorded at `d35de07c3` is INCOMPLETE/WRONG in its FIX DIRECTION; supersedes ONLY the earlier row's "no explicit `.connect()` call" phrasing, which stays byte-identical as history. CLOSE STOP LINE identification remains MET only under THIS corrected mechanism. | Verified by bytes at HEAD `32863ba68dcb0af0471a57fd08206d6b46a69604`: installed `mediasoup-client@3.24.5` `node_modules/mediasoup-client/lib/Transport.d.ts` has NO public `connect()` method — `connect` is an EVENT type at `:110`, `connectionState` getter at `:209`, `restartIce` at `:230` (267-line file, no `connect(...)` call signature). mediasoup-client emits its `connect` event during produce/consume, NOT via an explicit `connect()` call. `apps/web/src/app/session/[roomId]/page.tsx` has NO `produce(` / `consume(` / `.produce` / `.consume` call anywhere (the only `consumer` grep hits at `:731`/`:740` are `consumerBookingRead`/`consumer_id`), yet `:881` awaits `waitForConnected` immediately after `createMediaPlane`; its loop at `:352-368` requires every `RtcTransport.state === 'connected'`. That state flips only in `RtcTransport.handleConnect` (`apps/web/src/lib/rtc/transport.ts:157-175`), driven by the native `connect` event. So the join waits for a state that cannot be reached until media negotiation runs — a deadlock ending in the 15 s timer at `page.tsx:942`. The dev fixture masked it because `DevConnectNativeTransport` auto-fired `connect` via `queueMicrotask` (`media-negotiation.ts:263-273`). The AC39 implementer (`32863ba68`, footer `Refs: TKT-412`) added `connectFromJoinAck` (`media-negotiation.ts:333-345`, called at `:404`/`:408`) whose `if (typeof connect !== 'function') return Promise.resolve();` makes it a NO-OP with the installed mediasoup-client; it does not fix production. The earlier row's claim that a real transport "requires an explicit `.connect(dtlsParameters)` call" is therefore wrong as a fix direction and is superseded here. | Calling a nonexistent `connect()` rejected: a no-op against the installed mediasoup-client, leaves the deadlock intact. Extending the 15 s timeout rejected: symptom patch, the cause survives, `C` under `F`. Keeping the `state === 'connected'` gate before any produce/consume rejected: that gate IS the deadlock and cannot be satisfied until negotiation emits `connect`. Fabricating `rtp_capabilities` or synthesizing a `join` ack rejected: fabricated media and contract drift. Moving the fix into `media-negotiation.ts` as another connect invocation rejected: wrong layer and wrong mechanism. |
| 2026-11-28 | CLOSE-STOP-LINE UPDATE — the identification condition is MET only with the CORRECTED mechanism above; the FIX still must land before close. | The `## Prerequisites` CLOSE STOP LINE requires the real JoinError cause to be identified from the instrumented logs and recorded with `file:line` evidence. The instrumented evidence (all stage OK, zero `root_cause` lines, zero `WS_CLIENTMESSAGE_` actions, disconnect 15 s later) plus the corrected byte mechanism identify the cause: `page.tsx:881` gates join on a state that only produce/consume can produce, and nothing in the page calls produce/consume. Cause recorded under the wrong fix direction does not satisfy the stop line in spirit, so this row re-affirms that identification is MET only with the correction. The fix half is NOT met: the optional connect helper at `32863ba68` is a no-op, the pre-in-call `waitForConnected` gate at `page.tsx:881` still blocks, and the final `CALLSCREEN_JOIN_WIRED` marker assertion at `page.tsx:926-929` still claims `state === 'connected'` while the transports remain `new`. `Status` stays `open`; no AC box changes, no close verdict, no implementation dispatch by this amendment. | Flipping `Status` to `qa` or `done` on the superseded mechanism rejected: the recorded fix direction was wrong and the deadlock is unresolved. Treating the AC39 no-op `connect()` as the fix rejected: symptom patch with the cause alive. Closing on green AC1–AC40 rejected: the stop line demands the fix land, be verified, independently reviewed and recorded in `## Audit` first. Cutting a separate ticket for the fix rejected: it would evade this ticket's explicit stop line. |
| 2026-11-28 | Remove the uncommitted ack diagnostic `console.log('ack value:', value)` at `apps/web/src/lib/rtc/media-negotiation.ts:535` (user-directed; by addition; no code commit) | The user directed plain removal after the diagnosis was complete. Reasoning: (a) the line printed the full Join ack — including the TURN username, credential and TTTL plus the ICE passwords — to the browser console, violating the standing no-secrets-in-logs rule; (b) it was uncommitted in a TKT-412 code path and blocked the QA-stage code-review precondition that `git status --short -- <the ticket paths>` be empty, so no independent `-lead` review could start; (c) its purpose (discriminating an ack-consumption failure) was fulfilled when the user pasted a valid `type:"join"` ack and the root cause was pinned to the pre-negotiation `waitForConnected` deadlock. The Supervisor removed the line from the working tree; the file is now byte-identical to HEAD `542b6ae535d8364e60ad5d32a2c6c3ae0c114627` and delivered commit `90000feb8b8d95f0c92b5965caa218ee8147d8ca`, so removal produced zero diff: the line was never part of a landed commit and no production diff or code commit is attributed here. No Status change, AC box change, close verdict or code-review grade is filed by this row. | Keeping the line and leaving the ticket unclosable rejected: it both leaves secrets in the console and fails the code-review precondition. Committing it as instrumentation rejected: it would land a no-secrets-in-logs violation under `Refs: TKT-412`. Replacing it with a redacted variant rejected: the user chose plain removal and the diagnostic purpose is already served, so no ack logging is needed. |

## Acceptance criteria

- [x] **AC1 — Console-mode subscriber installs with target, file and line (R2).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging console_subscriber_installs_with_file_line_target -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'CONSOLE_SUB_FILE_LINE_TARGET=1' && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts the captured console event carries `target`, `file`, and `line`.
  - **Fix-pass re-scope (2026-11-28, by addition; landed AC1 bar unchanged).** AC1 verifies the hermetic fixture's own scoped subscriber metadata only — `target`, `file` and `line` on the captured event. It does NOT prove that `main.rs` installs a subscriber in console mode. Production `main.rs` wiring is verified by the AC2 operative guard and AC13, both executed against `apps/signal/src/bin/main.rs`.
- [x] **AC2 — Subscriber installation is not JSON-gated (R2).** Pass bar:
  ```
  f=apps/signal/src/bin/main.rs
  grep -Fq -- 'if is_json {' "$f" || exit 1
  n=$(grep -cF -- '.init()' "$f"); test "$n" -ge 2 || exit 1
  awk '/if is_json \{/ { mark=NR } /\.init\(\)/ { if (mark>0 && NR>mark) after=1; else before=1 } END { if (before && after) print "OK"; else exit 1 }' "$f" | grep -Fq -- 'OK'
  ```
  → exit 0, output `OK`; one `.init()` before the `if is_json` line and one after it, so both modes install.
  - **AC2 operative guard (fix pass 2026-11-28, by addition; supersedes the landed `before/after` awk above, retained byte-identically as superseded history).** The pinned design is the if/else two-arm form: `} else {` exists, both `.init()` calls are AFTER `if is_json {` (exactly one per arm), and each arm carries `with_target`, `with_file`, `with_line_number`. Verbatim pass bar (restated standalone as AC13):
    ```
    f=apps/signal/src/bin/main.rs
    grep -Fq -- 'if is_json {' "$f" || exit 1
    grep -Fq -- '} else {' "$f" || exit 1
    awk '
      index($0,"if is_json {") { mark=NR; arm="json"; next }
      arm=="json" && index($0,"} else {") { arm="console"; next }
      arm=="json" && index($0,".init()") { ji++ }
      arm=="console" && index($0,".init()") { ci++ }
      arm=="json" && index($0,"with_target(") { jt=1 }
      arm=="json" && index($0,"with_file(") { jf=1 }
      arm=="json" && index($0,"with_line_number(") { jl=1 }
      arm=="console" && index($0,"with_target(") { ct=1 }
      arm=="console" && index($0,"with_file(") { cf=1 }
      arm=="console" && index($0,"with_line_number(") { cl=1 }
      END {
        e=0
        if (mark==0) e=1
        if (ji!=1 || ci!=1) e=1
        if (!(jt && jf && jl && ct && cf && cl)) e=1
        exit e
      }
    ' "$f" || exit 1
    echo OK
    ```
    → exit 0, output `OK`; cut-time evidence: against current `main.rs` (`if is_json {` at line 38, sole `.init()` at line 45, no `else` arm) the guard exits 1 with no `OK` (RED — console arm absent); against a synthetic if/else file it prints `OK`, exit 0. Both executions are pasted in `## Verification`.
- [x] **AC3 — DEBUG=1 logs the raw TURN-mint cause (R1, R4).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging debug_enabled_logs_raw_empty_secret -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'RAW_CAUSE_EMPTY_SECRET=1' && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts the captured `cause` field is the exact literal `empty secret`.
- [x] **AC4 — DEBUG=1 logs the raw room-lifecycle cause (R4).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging debug_enabled_logs_raw_create_failed -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'RAW_CAUSE_CREATE_FAILED=1' && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts the captured `cause` field starts with `create_failed:`.
- [x] **AC5 — The DEBUG record carries a non-empty stack with the failing function (R5).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging stack_field_is_nonempty_with_call_site -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'STACK_FIELD_HAS_CALL_SITE=1' && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts the `stack` field is non-empty and contains the name of the hermetic failing call-site function.
- [x] **AC6 — DEBUG=0 emits no raw cause and no stack (R6).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging debug_off_emits_no_raw_or_stack -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'DEBUG_OFF_NO_RAW_OR_STACK=1' && echo OK
  ```
  → exit 0, output `OK`; the fixture drives the same failure with the flag off and asserts neither `cause` nor `stack` appears in the capture.
- [x] **AC7 — Production plus DEBUG=1 fails closed (R7).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging production_debug_fatal_is_fail_closed -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'PROD_DEBUG_FATAL=1' && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts `debug_fatal_reason(true, true)` is non-empty and the other three combinations are `None`.
  - **Fix-pass disclosure (2026-11-28, by addition; landed AC7 bar unchanged).** AC7 exercises the pure `debug_fatal_reason` seam in the hermetic fixture only; it does not assert the production boot-path call site in `main.rs`. The boot-path wiring is pinned in `## Implementation details` and is graded at the QA-stage review, not by this fixture. Together with AC1's re-scope, no fixture AC is read as proof of `main.rs` wiring — that proof is AC2/AC13.
- [x] **AC8 — Captured raw logs contain no ticket, bearer, claim, TURN secret, cookie or PII (R8).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging captured_debug_has_no_ticket_secret_or_pii -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'NO_SECRETS_IN_RAW=1' && echo OK
  ```
  → exit 0, output `OK`; adversarial sentinels for all six classes are absent from the capture, and the `PeerNotInRoom` id exception is asserted redacted.
- [x] **AC9 — RUST_LOG overrides and the DEBUG fallback targets signal at trace (R1, R3).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging rust_log_override_and_trace_directive -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'RUST_LOG_OVERRIDE_AND_FILTER=1' && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts `debug_filter_directive(true, None) == "debug,signal=trace"`, `debug_filter_directive(false, None) == "info"`, and an explicit `RUST_LOG` string is returned verbatim.
- [x] **AC10 — The security surface is byte-identical (R9).** Pass bar:
  ```
  git diff HEAD --exit-code -- apps/gateway/src/auth/auth.service.ts apps/core/internal/server/auth_grpc.go apps/web/src/app/api/rtc/join-ticket/route.ts docs/adr/ADR-052-live-session-ownership.md docs/adr/ADR-022-webrtc-sfu-signaling.md docs/adr/ADR-022b-join-ticket-mint-authority.md || exit 1
  test "$(grep -cF -- 'error: e.to_string()' apps/signal/src/rtc/signaling/endpoint.rs)" -ge 4 || exit 1
  echo OK
  ```
  → exit 0, output `OK`; no byte changed in the envelope, ADR, or gateway/web/core paths, and the four `ServerMessage::Error` cause sites remain.
  - **AC10 count correction (fix pass 2026-11-28, by addition; the landed bar and its `>=4` guard stay byte-identical).** The landed prose "the four `ServerMessage::Error` cause sites remain" is false as a count of the whole file: the verified tree has **nine** `error: e.to_string()` sites in `apps/signal/src/rtc/signaling/endpoint.rs`, at lines **801, 813, 824, 832, 905, 916, 935, 960, 1121** (byte evidence: `grep -nF -- 'error: e.to_string()' apps/signal/src/rtc/signaling/endpoint.rs`, `grep -cF ...` = `9`, both pasted in `## Verification`). The **four join-handler** sites are **801, 813, 824, 832**, matching the Background ranges `:797-804`, `:806-816`, `:820-827`, `:828-835`; the other five (905, 916, 935, 960, 1121) are separate failure sites. The `>=4` guard is retained deliberately as a fail-closed floor, not as a claim of exactly four sites; it passes on the nine-site tree and would still catch the deletion of most sites.
- [x] **AC11 — No new Cargo dependency is authorized (R5, R10).** Pass bar:
  ```
  git diff HEAD --exit-code -- apps/signal/Cargo.toml || exit 1
  grep -Fq -- 'tracing-subscriber = { version = "0.3", features = ["env-filter", "json"] }' apps/signal/Cargo.toml || exit 1
  ! grep -Eq 'tracing-error|anyhow|backtrace' apps/signal/Cargo.toml || exit 1
  echo OK
  ```
  → exit 0, output `OK`; `Cargo.toml` is byte-identical to HEAD and no backtrace crate name is present.
  - **AC11 scoped operative guard (fix pass 2026-11-28, by addition; the landed whole-file `git diff HEAD --exit-code` bar is retained byte-identically as superseded history).** The ticket's actual rule is "no NEW dependency line for `tracing-error`, `anyhow`, or a third-party backtrace crate" — not byte identity of a file that parallel lanes edit. Verbatim operative pass bar:
    ```
    grep -Fq -- 'tracing-subscriber = { version = "0.3", features = ["env-filter", "json"] }' apps/signal/Cargo.toml || exit 1
    ! grep -Eq 'tracing-error|anyhow|backtrace' apps/signal/Cargo.toml || exit 1
    echo OK
    ```
    → exit 0, output `OK`; executed verbatim at the fix pass against the current dirty tree (green). Disclosed: `git diff HEAD -- apps/signal/Cargo.toml` shows a FOREIGN mediasoup pin bump `=0.28.1` → `=0.33.1` (no new dependency line); that foreign edit makes the landed whole-file guard RED without this ticket adding anything, so the scoped guard is operative and the foreign diff is recorded, never repaired or staged here.
- [x] **AC12 — Toolchain gates are green and the A-floor review is filed (R11).** Pass bar:
  ```
  (cd apps/signal && cargo fmt --check -p signal && cargo check -p signal --tests) || exit 1
  node scripts/gate-doc-integrity.mjs --quiet | grep -Fq -- 'REGRESSION=0' || exit 1
  awk '/^## Audit/{on=1} on && /-lead/ && /grade A/ {print "OK"; exit}' docs/tickets/TKT-412-signal-debug-cause-logging.md | grep -Fq -- 'OK'
  ```
  → exit 0, output `OK`; scoped clippy evidence and the two recorded foreign allows are pasted in `## Verification`, and the `## Audit` row carries a `-lead` owner with `grade A` or `grade A+`.
  - **AC12 supersession (fix pass 2026-11-28, by addition; landed AC12 bar retained byte-identically).** AC12 is compound: it fuses a promotion-runnable toolchain bar, a promotion-runnable doc-integrity bar, and a **close-only** `## Audit` code-review grade row that cannot exist while this ticket is `draft`. The grade row is **not a promotion bar**: it is a CLOSE gate enforced by `scripts/gate-doc-integrity.mjs` check `L8` for tickets created on/after 2026-10-26, and it is filed only by the independent `backend-lead` at close after QA. The exact owner token is a concrete `-lead` role (for this ticket, `backend-lead`), never the literal `<team lead>` placeholder. The two promotion bars now stand alone as single-outcome AC15 and AC16; the AC12 row remains as superseded history and is never rewritten.
- [x] **AC13 — main.rs installs the subscriber in both console and JSON modes (R2; operative AC2 half).** Pass bar (byte-identical to the AC2 operative guard, run against the composition root):
  ```
  f=apps/signal/src/bin/main.rs
  grep -Fq -- 'if is_json {' "$f" || exit 1
  grep -Fq -- '} else {' "$f" || exit 1
  awk '
    index($0,"if is_json {") { mark=NR; arm="json"; next }
    arm=="json" && index($0,"} else {") { arm="console"; next }
    arm=="json" && index($0,".init()") { ji++ }
    arm=="console" && index($0,".init()") { ci++ }
    arm=="json" && index($0,"with_target(") { jt=1 }
    arm=="json" && index($0,"with_file(") { jf=1 }
    arm=="json" && index($0,"with_line_number(") { jl=1 }
    arm=="console" && index($0,"with_target(") { ct=1 }
    arm=="console" && index($0,"with_file(") { cf=1 }
    arm=="console" && index($0,"with_line_number(") { cl=1 }
    END {
      e=0
      if (mark==0) e=1
      if (ji!=1 || ci!=1) e=1
      if (!(jt && jf && jl && ct && cf && cl)) e=1
      exit e
    }
  ' "$f" || exit 1
  echo OK
  ```
  → exit 0, output `OK`; RED at cut (current `main.rs` has `if is_json {` at line 38, one `.init()` at line 45, no `} else {`), OK against the synthetic if/else file. This — not AC1 — is the `main.rs` wiring proof.
- [x] **AC14 — The pinned three-argument `debug_cause` signature is implemented (impl-detail pin).** Pass bar:
  ```
  grep -RFq -- "pub fn debug_cause(site: &'static str, err: &dyn Display, debug_enabled: bool)" apps/signal/src/rtc/signaling/ || exit 1
  echo OK
  ```
  → exit 0, output `OK`; RED at cut (no helper module exists), greenable only with the exact pinned form. The `signal_debug_enabled` boolean is passed as the third argument and no per-call enable check is introduced.
- [x] **AC15 — Toolchain is clean for the touched package (R11; promotion bar split from AC12).** Pass bar:
  ```
  (cd apps/signal && cargo fmt --check -p signal && cargo check -p signal --tests) || exit 1
  echo OK
  ```
  → exit 0, output `OK`; single outcome, no close-only grade row. Scoped clippy evidence and the two recorded foreign allows are pasted in `## Verification` at close.
- [x] **AC16 — Doc-integrity gate reports no REGRESSION (R11; promotion bar split from AC12).** Pass bar:
  ```
  node scripts/gate-doc-integrity.mjs --quiet | grep -Fq -- 'REGRESSION=0' || exit 1
  echo OK
  ```
  → exit 0, output `OK`; single outcome. The `## Audit` `-lead grade A`/`grade A+` row is explicitly NOT part of this promotion bar (see the AC12 supersession note); it is the L8 close gate.

- [x] **AC17 — DEBUG=1 emits the successful join-ack stage indicator (R12).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_live_session_indicators live_join_ack_indicator_is_emitted -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'LIVE_SESSION_JOIN_ACK_OK=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts the captured `live_session_stage` field carries `LIVE_SESSION_JOIN_ACK_OK` on the successful `ServerMessage::Join` ack, then prints the marker. Single outcome: the join-ack success stage is indicated.
- [x] **AC18 — DEBUG=1 emits the successful room-lifecycle stage indicator (R12).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_live_session_indicators live_room_lifecycle_indicator_is_emitted -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'LIVE_SESSION_ROOM_LIFECYCLE_OK=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts `live_session_stage == LIVE_SESSION_ROOM_LIFECYCLE_OK` after a successful `room_lifecycle.join`, then prints the marker. Single outcome: the room-lifecycle success stage is indicated.
- [x] **AC19 — DEBUG=1 emits the successful room:peers broadcast indicator (R12).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_live_session_indicators live_room_peers_emit_indicator_is_emitted -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'LIVE_SESSION_PEERS_EMIT_OK=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts `live_session_stage == LIVE_SESSION_PEERS_EMIT_OK` after the successful `ROOM_PEERS_EVENT` emit, then prints the marker. Single outcome: the peer-set success stage is indicated.
- [x] **AC20 — DEBUG=1 emits the successful presence-publish indicator (R12).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_live_session_indicators live_presence_publish_indicator_is_emitted -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'LIVE_SESSION_PRESENCE_PUBLISH_OK=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; the fixture asserts `live_session_stage == LIVE_SESSION_PRESENCE_PUBLISH_OK` on a successful presence publish, then prints the marker. Single outcome: the presence success stage is indicated.
- [x] **AC21 — DEBUG=1 emits both successful disposal-stage indicators (R12).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_live_session_indicators live_disposal_indicators_are_emitted -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'LIVE_SESSION_DISPOSAL_OK=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; one hermetic fixture drives the successful `handle_leave` and `on_disconnect` disposal paths, asserts both `LIVE_SESSION_LEAVE_OK` and `LIVE_SESSION_DISCONNECT_OK` in the capture, then prints one marker. Single outcome: both disposal success stages are indicated; one box covers both paths as the user permits, no lettered child AC is cut.
- [x] **AC22 — A failed live-session stage logs its `_FAILED` indicator plus the raw cause (R13).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_live_session_indicators live_stage_failure_logs_indicator_and_raw_cause -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'LIVE_SESSION_ERROR_STAGE_AND_CAUSE=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; the fixture drives the failure arm of every stage, asserts each captured `_FAILED` `live_session_stage` is paired with a `debug_cause` record carrying the exact raw underlying `Display`, and prints the marker. Single outcome: failure stages are traceable by indicator **and** raw cause, never class-only. The marker literal contains no `FAIL` substring by construction.
- [x] **AC23 — DEBUG=0 emits no stage indicator and no raw cause (R14).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_live_session_indicators live_session_indicators_silent_when_debug_off -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'LIVE_SESSION_SILENT_WHEN_OFF=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; the fixture replays the same success and failure paths with the flag off and asserts neither `live_session_stage` nor `cause` appears in the capture, then prints the marker. Single outcome: the existing silence contract extends to indicators.
- [x] **AC24 — Indicators and raw causes carry no sensitive bytes (R14).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_live_session_indicators live_session_indicators_carry_no_sensitive_bytes -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'LIVE_SESSION_NO_SENSITIVE_BYTES=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; adversarial sentinels for tenant id, participant PII, alias, join ticket, bearer, JWT claim value, TURN secret and cookie are absent from every captured field value including indicator records and raw causes, while the disclosed `PeerNotInRoom` `<redacted>` exception is asserted intact. Single outcome: the secret/PII boundary holds for the new records.
- [x] **AC25 — The prod FATAL gate and the AC1–AC16 security surface stay byte-identical (R14, R9); static guard.** Pass bar:
  ```
  git diff HEAD --exit-code -- apps/signal/src/bin/main.rs apps/gateway/src/auth/auth.service.ts apps/core/internal/server/auth_grpc.go apps/web/src/app/api/rtc/join-ticket/route.ts docs/adr/ADR-052-live-session-ownership.md docs/adr/ADR-022b-join-ticket-mint-authority.md || exit 1
  grep -Fq -- 'debug_fatal_reason(debug_enabled, is_production)' apps/signal/src/bin/main.rs || exit 1
  echo OK
  ```
  → exit 0, output `OK`; `main.rs` byte-identity preserves the FATAL call at `main.rs:41-44` (prod + `DEBUG=1` exits before any listener or subscriber) and the five AC10 core security paths stay byte-identical. Foreign `ADR-022` edit is excluded here and disclosed by the AC10 ledger, never repaired. Single outcome: no regression of the existing prod/security surface.

- [x] **AC26 — With DEBUG=1 the raw cause is logged at ERROR level with the root-cause marker (R15).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_live_session_indicators debug_cause_emits_error_with_root_cause -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'LIVE_SESSION_ROOT_CAUSE_ERROR=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; single outcome, hermetic. The fixture drives one failure through the pinned `debug_cause` seam with `debug_enabled = true` and a scoped capture subscriber, asserts the captured record is at ERROR level (not DEBUG), contains `root_cause=LIVE_SESSION_ROOT_CAUSE`, the exact raw `cause`, the `site`, and a non-empty `stack`, then prints the marker after its assertions. The marker contains no `FAIL` substring. RED at amendment: the fixture case and the ERROR-level body are both absent by design — the deliverable is not cut here.
- [x] **AC27 — With DEBUG=0 no ERROR record and no root-cause marker is emitted (R6, R14, R17).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_live_session_indicators debug_off_emits_no_error_record -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'LIVE_SESSION_NO_ERROR_WHEN_OFF=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; single outcome, hermetic. The fixture replays the same failure with `debug_enabled = false` and asserts the capture contains no record at ERROR level, no `root_cause` field and no `LIVE_SESSION_ROOT_CAUSE` marker value, then prints the marker after its assertions. The marker contains no `FAIL` substring. RED at amendment: same absent-deliverable anchor as AC26.
- [x] **AC28 — Source byte guard: `debug_cause` uses `tracing::error!`, the AC14 signature needle is unchanged, and the prod FATAL call is byte-identical (R15, R1, R9, R7).** Pass bar:
  ```
  f=apps/signal/src/rtc/signaling/debug_cause.rs
  awk '
    /pub fn debug_cause\(/ { inf=1 }
    inf && index($0,"tracing::error!") { err=1 }
    inf && index($0,"tracing::debug!") { dbg=1 }
    inf && index($0,"root_cause") { rc=1 }
    inf && /^}/ { inf=0 }
    END { if (err && !dbg && rc) exit 0; else exit 1 }
  ' "$f" || exit 1
  grep -RFq -- "pub fn debug_cause(site: &'static str, err: &dyn Display, debug_enabled: bool)" apps/signal/src/rtc/signaling/ || exit 1
  grep -Fq -- 'debug_fatal_reason(debug_enabled, is_production)' apps/signal/src/bin/main.rs || exit 1
  echo OK
  ```
  → exit 0, output `OK`; the AWK scopes to the `debug_cause` function body only (the `live_session_stage` helper keeps its own `tracing::debug!` byte-identically, so a whole-file `debug!` check would be wrong): the body must contain `tracing::error!` and `root_cause`, and must contain no `tracing::debug!`. The two greps re-resolve the byte-identical AC14 signature needle and the prod FATAL call; `main.rs` and the five AC10 core security paths stay byte-identical under AC25's guard. RED at amendment: the landed body emits `tracing::debug!(%site, cause = %err, stack = %stack)` with no `root_cause`, so the AWK exits 1.

- [x] **AC29 — The `join` handler emits its DEBUG entry indicator (R18, R20).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_ws_event_logging ws_join_handler_entry_is_logged -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'WS_EVENT_JOIN_RECEIVED=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; single outcome, hermetic. The fake-socket fixture drives the `"join"` handler with `DEBUG=1`, asserts the captured `live_session_stage` field equals `WS_EVENT_JOIN_RECEIVED` on entry, asserts the captured record carries no id/alias/ticket/secret field, then prints the marker after its assertions. RED at amendment: the fixture file `apps/signal/tests/rtc_ws_event_logging.rs` is absent and the token has zero occurrences in `endpoint.rs`, so the cargo command fails closed with no marker and no `OK`.
- [x] **AC30 — The four media handlers emit their DEBUG entry indicators (R18, R20).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_ws_event_logging ws_media_handler_entries_are_logged -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'WS_EVENT_MEDIA_ENTRIES_OK=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; single outcome, hermetic. One fixture drives `offer`, `answer`, `ice` and `clientmessage` through the fake socket and asserts `WS_EVENT_OFFER_RECEIVED`, `WS_EVENT_ANSWER_RECEIVED`, `WS_EVENT_ICE_RECEIVED` and `WS_EVENT_CLIENTMESSAGE_RECEIVED` are each present in the capture (one box covers the four media entries as one outcome), then prints the marker. RED at amendment: same absent-fixture anchor as AC29. The marker contains no `FAIL` substring.
- [x] **AC31 — The two stub handlers emit their DEBUG entry indicators (R18, R20).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_ws_event_logging ws_stub_handler_entries_are_logged -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'WS_EVENT_STUB_ENTRIES_OK=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; single outcome, hermetic. The fixture drives `get-router-caps` and `transport-connect` and asserts `WS_EVENT_GET_ROUTER_CAPS_RECEIVED` and `WS_EVENT_TRANSPORT_CONNECT_RECEIVED` are each present at least once (both registered closures emit the same token where the tree registers the name twice), with the ack/JSON shapes byte-identical, then prints the marker. RED at amendment: same absent-fixture anchor as AC29. The marker contains no `FAIL` substring.
- [x] **AC32 — The teardown handlers emit their DEBUG entry indicators (R18, R20).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_ws_event_logging ws_leave_and_disconnect_entries_are_logged -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'WS_EVENT_TEARDOWN_ENTRIES_OK=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; single outcome, hermetic. One fixture drives the `leave` event and the `on_disconnect` callback and asserts `WS_EVENT_LEAVE_RECEIVED` and `WS_EVENT_DISCONNECT_RECEIVED` in the capture (one box covers both teardown entries as one outcome), then prints the marker. RED at amendment: same absent-fixture anchor as AC29. The marker contains no `FAIL` substring.
- [x] **AC33 — A handler-level failure logs its `_FAILED` token and the raw cause at ERROR (R19, R20).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_ws_event_logging ws_handler_failure_logs_raw_cause -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'WS_EVENT_FAILURE_CAUSE_OK=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; single outcome, hermetic. The fixture drives one handler failure (the `join` handler with a failing room-lifecycle double returning `RoomLifecycleError::CreateFailed("ws_cause_sentinel_do_not_log_pii")`) and asserts a `WS_EVENT_*_FAILED` token, a three-argument `debug_cause` record at ERROR with `site = ws_join`, the exact raw `cause`, a non-empty `stack` and no PII sentinel in the capture, then prints the marker after its assertions. RED at amendment: same absent-fixture anchor as AC29. **Marker-convention exception:** the literal `WS_EVENT_FAILURE_CAUSE_OK=1` is pinned verbatim by the user ruling and contains the substring `FAIL` only inside the word `FAILURE`; the no-`FAIL` convention is disclosed as excepted for this one marker in the amendment verification note and holds for AC30–AC32 and AC34.
- [x] **AC34 — Each dispatched `clientmessage` action logs its token and paired raw cause (R21, R20).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_ws_event_logging ws_clientmessage_actions_are_logged -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'WS_CLIENTMESSAGE_ACTIONS_OK=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; single outcome, hermetic. One fixture drives all four actions (`ConnectProducerTransport`, `ConnectConsumerTransport`, `Produce`, `Consume`) through a fake authorizer on both the success and failure paths; it asserts `WS_CLIENTMESSAGE_CONNECT_PRODUCER`, `WS_CLIENTMESSAGE_CONNECT_CONSUMER`, `WS_CLIENTMESSAGE_PRODUCE` and `WS_CLIENTMESSAGE_CONSUME` on success, and for each the matching `_FAILED` token paired with an ERROR `debug_cause("ws_clientmessage_<action>", &e, enabled)` carrying the exact raw cause, with ack shapes byte-identical and no transport/producer/consumer id, RTP parameter, room/peer id, alias, ticket, claim or secret in any indicator, then prints the marker after its assertions. RED at amendment: same absent-fixture anchor as AC29. The marker contains no `FAIL` substring.

- [x] **AC35 — With DEBUG=1 the file sink carries the root-cause ERROR and a live-session stage indicator (R22, R23).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_debug_file_sink debug_file_has_root_cause -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'DEBUG_FILE_HAS_ROOT_CAUSE=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; single outcome, hermetic. With `debug_enabled = true` and a scoped file-writer subscriber, the fixture drives one `debug_cause("join_room_lifecycle", &RoomLifecycleError::CreateFailed("file_sink_root_cause_sentinel"), true)` and one `live_session_stage("LIVE_SESSION_JOIN_ACK_OK", true)`, then reads the scoped file and asserts it contains a line with `root_cause=LIVE_SESSION_ROOT_CAUSE`, the exact raw cause `create_failed: file_sink_root_cause_sentinel`, the `site=join_room_lifecycle`, and at least one `live_session_stage` indicator token `LIVE_SESSION_JOIN_ACK_OK`, printing the marker after its assertions. RED at amendment: `apps/signal/tests/rtc_debug_file_sink.rs` is absent, so `cargo test -p signal --test rtc_debug_file_sink debug_file_has_root_cause` fails closed with no marker and no `OK`.
- [x] **AC36 — With DEBUG=0 the sink creates and writes no file; prod FATAL stays byte-identical (R22, R24, R7).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_debug_file_sink debug_off_creates_no_file -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'DEBUG_FILE_OFF_NO_WRITE=1' <<< "$out")" -eq 1 || exit 1
  grep -Fq -- 'debug_fatal_reason(debug_enabled, is_production)' apps/signal/src/bin/main.rs || exit 1
  echo OK
  ```
  → exit 0, output `OK`; one decisive `OK`. The fixture drives the same failure and stage paths with `debug_enabled = false` and a scoped file writer at a scoped path, asserts that path has no file and no bytes written (`std::fs::metadata` returns `NotFound`), asserts `debug_fatal_reason(true, true)` is non-empty and the other three combinations are `None`, then prints the marker after its assertions; the bar's static grep re-resolves the FATAL boot call at `main.rs:41-44`. Single outcome: DEBUG=0 writes no file and prod + DEBUG=1 still exits before any file is opened. RED at amendment: same absent-fixture anchor as AC35. Marker contains no `FAIL` substring.
- [x] **AC37 — The file sink carries no secret or PII bytes (R23, R8, R5a).** Pass bar:
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_debug_file_sink debug_file_has_no_secrets -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'DEBUG_FILE_NO_SECRETS=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; single outcome, hermetic. With `debug_enabled = true` the fixture drives failures carrying adversarial sentinels for all seven classes — join ticket, bearer, JWT claim, tenant secret, TURN secret, cookie and participant-PII room/peer id — through the same seams, with `PeerNotInRoom` ids passed through `RedactedRoomError`, then reads the file bytes and asserts each sentinel is absent while the disclosed `peer_not_in_room: <redacted>/<redacted>` string is present, printing the marker after its assertions. RED at amendment: same absent-fixture anchor as AC35. Marker contains no `FAIL` substring.
- [x] **AC38 — The file sink is plain text: no ANSI escape bytes, root cause still present (R22, R23; by addition 2026-11-28).** Pass bar (pinned capture-then-`grep -cFx` form, one decisive `OK`, no `✓`, no bare piped grep):
  ```
  out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_debug_file_sink debug_file_has_no_ansi_escapes -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  test "$(grep -cFx -- 'DEBUG_FILE_PLAIN_TEXT=1' <<< "$out")" -eq 1 && echo OK
  ```
  → exit 0, output `OK`; single outcome, hermetic. With `debug_enabled = true` the fixture emits one ERROR root-cause record and at least one `live_session_stage` indicator into the scoped file, reads the file bytes, asserts ZERO ESC bytes (`0x1b`) and zero `[2m`/`[34m`/`[31m` byte sequences, and asserts the plain-text `root_cause=LIVE_SESSION_ROOT_CAUSE` line is still present; it prints `DEBUG_FILE_PLAIN_TEXT=1` with `println!` only after those assertions. RED at amendment: the case `debug_file_has_no_ansi_escapes` and the marker `DEBUG_FILE_PLAIN_TEXT` each have **0** occurrences under `apps/signal/src` and `apps/signal/tests` (`grep -rcF`), so the bar fails closed with no marker and no `OK`. The marker contains no `FAIL` substring. AC1–AC37 stay byte-identical.

- [ ] **AC39 — A real-style native transport is explicitly connected by `createMediaPlane` (R25).** Single outcome, hermetic: one top-level Jest case `initiates explicit transport connect for a real-style native transport (REAL_TRANSPORT_CONNECT_INITIATED)` in the new `apps/web/src/app/session/real-transport-connect.spec.tsx`. With a native transport that registers the `connect` handler but never auto-fires it, the fixture asserts that `createMediaPlane` invokes `connect` on both transports with the Join ack's `producer_transport.dtls_parameters` / `consumer_transport.dtls_parameters`, that both `RtcTransport` states reach `connected`, and that both tagged `clientmessage` connect actions were emitted, then prints `REAL_TRANSPORT_CONNECT_INITIATED=1` after all assertions. Pass bar (pinned TKT-410a web capture-then-grep form, `FORCE_COLOR=0`, one decisive `OK`, no `✓`, no bare piped grep):
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-transport-connect.spec.tsx' --testNamePattern='REAL_TRANSPORT_CONNECT_INITIATED' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    REAL_TRANSPORT_CONNECT_INITIATED=1')" = 1 && echo OK
  ```
  → exit 0, output `OK`. RED at amendment: the fixture file is absent and the production `.connect(` call does not exist, so the command exits 1 with `No tests found` and no marker. The marker contains no `FAIL` substring.
- [ ] **AC40 — The consumed TKT-410/410a/410e seams and real-media exports stay byte-identical (R26).** Single outcome, static guard: at amendment HEAD `2a7c5fc2a46677f15c3fd6c2171f6406ce2f4080` the session page's TKT-410/410e block (`apps/web/src/app/session/[roomId]/page.tsx:726-851`, authoritative participant operand plus `room:peers` listener and `socket.emit('join', { alias })` before the cap request) hashes to `61e990d485f484992827fe51d034e7b83d5076fa`, the exported symbol lines of `apps/web/src/lib/rtc/media-negotiation.ts` hash to `e1884b0d54e5d3bc3355e6c218c340a42c138c77`, and `apps/web/src/lib/rtc/device.ts` is blob `19715e77e74df90b012630bdf4ad4fc80ba8778b`; the fix slice must leave all three byte-identical and land the new hermetic fixture. Pass bar:
  ```
  set -e
  f='apps/web/src/app/session/[roomId]/page.tsx'
  test "$(git show "2a7c5fc2a46677f15c3fd6c2171f6406ce2f4080:$f" | sed -n '726,851p' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | git hash-object --stdin)" || exit 1
  m=apps/web/src/lib/rtc/media-negotiation.ts
  test "$(git show "2a7c5fc2a46677f15c3fd6c2171f6406ce2f4080:$m" | grep '^export ' | git hash-object --stdin)" = "$(grep '^export ' "$m" | git hash-object --stdin)" || exit 1
  test "$(git rev-parse 2a7c5fc2a46677f15c3fd6c2171f6406ce2f4080:apps/web/src/lib/rtc/device.ts)" = "$(git hash-object apps/web/src/lib/rtc/device.ts)" || exit 1
  test -f apps/web/src/app/session/real-transport-connect.spec.tsx || exit 1
  echo OK
  ```
  → exit 0, output `OK`. RED at amendment (all three byte halves are GREEN as recorded in `## Verification`, but the fixture-existence half fails because the deliverable is absent). `apps/web/src/lib/rtc/media-negotiation.ts` carries a foreign unstaged `console.log('ack value:', value)` line; hashing only its `^export ` lines keeps the guard green on that foreign edit and still fails closed on any export drift. `transport.ts` is deliberately excluded because R25 authorizes an optional `connect` on `MediaTransportLike` there. AC1–AC38 stay byte-identical.

- [x] **AC41 — A mediasoup-client-shaped transport with no `connect()` does not deadlock the join, and a later produce/consume still drives the tagged `clientmessage` connect action (R27).** Single outcome, hermetic: one NEW top-level `it(...)` named `joins without pre-connect gating and connects on later produce (REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK)` in the existing `apps/web/src/app/session/real-transport-connect.spec.tsx`, using a fake native transport that implements `MediaTransportLike` WITHOUT `connect()`, registers the `connect` handler and fires it ONLY on produce/consume (never via `queueMicrotask` or any pre-in-call path), with a complete valid `type:"join"` ack carrying non-empty `rtp_capabilities` and distinct producer/consumer `dtls_parameters`. It asserts both halves of ONE outcome: the join reaches in-call while both `RtcTransport` states are still `new` (no `state === 'connected'` pre-gate), and a subsequent produce/consume emits both tagged `clientmessage` connect actions (`connect_producer_transport` / `connect_consumer_transport`) through `RtcTransport.handleConnect`. It prints `REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK=1` with `console.log` only after all assertions. Pass bar (pinned `@csprng/web` capture-then-grep form, `FORCE_COLOR=0`, one decisive `OK`, no `✓`, no bare piped grep):
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-transport-connect.spec.tsx' --testNamePattern='REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK=1')" = 1 && echo OK
  ```
  → exit 0, output `OK`. RED at amendment: the case and marker have **0** occurrences in the fixture file (which carries only AC39's `REAL_TRANSPORT_CONNECT_INITIATED` case), so the anchored run matches no case and prints no marker and no `OK`. The marker contains no `FAIL` substring. AC1–AC40 stay byte-identical; this AC supersedes AC39's false fix direction by addition without rewriting AC39.
- [x] **AC42 — The consumed TKT-410/410a/410e seams stay byte-identical and no connect invocation was added to `media-negotiation.ts` for the real path (R28, R26).** Single outcome, static guard: the SAME three hashes as AC40, plus zero `.connect(` and zero `connect.call(` tokens in `apps/web/src/lib/rtc/media-negotiation.ts` (the landed AC39 no-op helper uses `connect.call(...)`, so a literal-only grep would be vacuous). Pass bar:
  ```
  set -e
  head=2a7c5fc2a46677f15c3fd6c2171f6406ce2f4080
  f='apps/web/src/app/session/[roomId]/page.tsx'
  m=apps/web/src/lib/rtc/media-negotiation.ts
  test "$(git show "$head:$f" | sed -n '726,851p' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | git hash-object --stdin)" || exit 1
  test "$(git show "$head:$m" | grep '^export ' | git hash-object --stdin)" = "$(grep '^export ' "$m" | git hash-object --stdin)" || exit 1
  test "$(git rev-parse "$head:apps/web/src/lib/rtc/device.ts")" = "$(git hash-object apps/web/src/lib/rtc/device.ts)" || exit 1
  test "$(grep -cF '.connect(' "$m")" -eq 0 || exit 1
  test "$(grep -cF 'connect.call(' "$m")" -eq 0 || exit 1
  echo OK
  ```
  → exit 0, output `OK`. RED at amendment: the three hash halves are GREEN with the exact AC40 values, but `grep -cF 'connect.call(' "$m"` → **1** (AC39 no-op helper at `media-negotiation.ts:339`), so the `test … -eq 0` half fails and no `OK` is printed. No guard half was weakened. AC1–AC40 stay byte-identical; the region `:726-851` guard is retained but its meaning is narrowed to the TKT-410/410e seam only (not the fix location or join-readiness proof).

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

### Fix-pass verification and metadata refresh (2026-11-28, by addition)

Evidence executed at the fix pass, at HEAD `d024ef19` with this ticket staged. Landed cut-time evidence above is retained byte-identically; the refresh below supersedes its stale counts only.

- **AC2 operative guard / AC13 — RED at cut:** the verbatim block with `f=apps/signal/src/bin/main.rs` exited **1**, no `OK`. Current `main.rs` has `if is_json {` at line 38, one `.init()` at line 45, and no `} else {`. **OK on synthetic:** the same block against a temporary file with `if is_json { … .init(); } else { … .init(); }` and all three metadata calls in each arm printed `OK`, exit **0**. A third probe with `.init()` before the `if` exited 1, confirming the landed AWK shape is rejected.
- **AC14 needle — RED at cut:** the verbatim `grep -RFq -- "pub fn debug_cause(site: &'static str, err: &dyn Display, debug_enabled: bool)" apps/signal/src/rtc/signaling/` exited **1** (`RED`); no helper module exists. Greenable only with the pinned three-argument form.
- **AC11 scoped guard — OK at cut:** the verbatim block printed `OK`, exit **0**. Foreign diff disclosed: `git diff HEAD -- apps/signal/Cargo.toml` shows only `-mediasoup = "=0.28.1"` / `+mediasoup = "=0.33.1"` — a foreign version bump, no new `tracing-error`/`anyhow`/third-party-backtrace dependency line. Untouched and unstaged here.
- **AC10 byte evidence:** `grep -nF -- 'error: e.to_string()' apps/signal/src/rtc/signaling/endpoint.rs` → lines **801, 813, 824, 832, 905, 916, 935, 960, 1121**; `grep -cF` → **9**. The four join-handler sites are **801/813/824/832**.
- **Uniqueness refresh:** `node scripts/gate-ticket-uniqueness.mjs` → `PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates`, exit 0. `git ls-tree -r --name-only HEAD docs/tickets/ | grep TKT-412` resolves to exactly one file, `docs/tickets/TKT-412-signal-debug-cause-logging.md`; the earlier "two numeric-412 files" disclosure is **RESOLVED** by `d024ef19` (old TKT-412/413/414 deletions landed), not merely uncommitted.
- **Staged scope-clarity refresh (supersedes the vacuous claim):** before this fix pass `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` scanned **0** ticket files — a vacuous green. Executed with this ticket staged: `1 ticket file(s) scanned (1 gated, 0 pre-rule/grandfathered)`, `REGRESSION=0`, `VERDICT: PASS`, exit 0. After the commit the staged set is empty again, so a post-commit staged green is vacuous by construction and is not cited as evidence.
- **Final gates at the fix-pass HEAD (ticket staged):** `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`, exit 0; `node scripts/gate-ticket-uniqueness.mjs` → PASS / 0 duplicates; `node scripts/gate-ticket-index-order.mjs --quiet` → `SCANNED=703 SKIPPED=62 VIOLATIONS=0`, PASS; `node scripts/gate-ticket-required-sections.mjs` → PASS; `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` → PASS, 1 ticket scanned; `node scripts/gate-session-stamp-order.mjs` → `2882 stamps across 86 file(s), 0 violation(s)`, PASS; `node scripts/gate-session-stamp-future.mjs` → `AHEAD=0 COMPARABLE=2881`, PASS; `node scripts/gate-adr-review-integrity.mjs --staged` → `REGRESSION=0`, PASS.
- **ADR staged-form disclosure retained:** the staged ADR gate scans 0 ADRs and 0 tickets; it is the applicable form for this ADR-free ticket, not proof of corpus ADR hygiene. The full-corpus form's four foreign `[F2]` findings on `ADR-039a` / `TKT-410e` AC1/AC2/AC8/AC11 remain reported, never rewritten.
- **State at the fix pass:** `Status: draft`, all 16 AC boxes unticked, no promotion, no dispatch, no code change, no foreign path staged or repaired.

### Implementer verification (2026-11-28, by addition; landed cut-time and fix-pass evidence above retained byte-identically)

This evidence pass does **not** change `Status` (still `open`) and does **not** file a close verdict or a code-review grade. All 16 AC boxes are ticked on the operative/superseding evidence stated below; landed bars and decision/Audit rows are untouched.

**Landing commits — each verified by `git show -s --format='%B' <sha>` to carry the exact footer `Refs: TKT-412`:**

- `6ed11020c0389798999ea94279f03c2e45f16155` (short `6ed11020c`) — `feat(signal): add DEBUG cause seams and dual-mode subscriber`. Full file list: `apps/signal/src/bin/main.rs`, `apps/signal/src/rtc/signaling/debug_cause.rs`, `apps/signal/src/rtc/signaling/mod.rs` — 3 files, 130 insertions, 5 deletions.
- `5efb46cf8331b3d99160a2b02a1b8a0914c1d5ad` (short `5efb46cf8`) — `feat(signal): log raw causes at named failure sites`. Full file list: `apps/signal/src/rtc/signaling/endpoint.rs`, `apps/signal/src/rtc/signaling/jetstream_lifecycle.rs`, `apps/signal/src/rtc/signaling/room_lifecycle.rs`, `apps/signal/src/rtc/signaling/turn_mint.rs` — 4 files, 96 insertions, 30 deletions.
- `0ea8c30f615e7fcc1a13c424206863b87628431a` (short `0ea8c30f6`) — `test(signal): add hermetic DEBUG cause logging fixtures`. Full file list: `apps/signal/tests/rtc_signal_debug_logging.rs` — 1 file, 346 insertions.

**Eight named hermetic fixtures — `cargo test -p signal --test rtc_signal_debug_logging <case> -- --nocapture`, each run with output captured before grepping (no bare piped grep, no `✓` dependency). Aggregate line: `running 8 tests` / `test result: ok. 8 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out`:**

- AC1 `console_subscriber_installs_with_file_line_target` → marker `CONSOLE_SUB_FILE_LINE_TARGET=1` present, exit 0.
- AC3 `debug_enabled_logs_raw_empty_secret` → marker `RAW_CAUSE_EMPTY_SECRET=1` present, exit 0.
- AC4 `debug_enabled_logs_raw_create_failed` → marker `RAW_CAUSE_CREATE_FAILED=1` present, exit 0.
- AC5 `stack_field_is_nonempty_with_call_site` → marker `STACK_FIELD_HAS_CALL_SITE=1` present, exit 0.
- AC6 `debug_off_emits_no_raw_or_stack` → marker `DEBUG_OFF_NO_RAW_OR_STACK=1` present, exit 0.
- AC7 `production_debug_fatal_is_fail_closed` → marker `PROD_DEBUG_FATAL=1` present, exit 0.
- AC8 `captured_debug_has_no_ticket_secret_or_pii` → marker `NO_SECRETS_IN_RAW=1` present, exit 0.
- AC9 `rust_log_override_and_trace_directive` → marker `RUST_LOG_OVERRIDE_AND_FILTER=1` present, exit 0.

**All 16 operative bars, each executed verbatim with exit 0:**

- AC1 → fixture + `CONSOLE_SUB_FILE_LINE_TARGET=1`, exit 0 (hermetic scoped-subscriber metadata only; `main.rs` wiring is AC2/AC13).
- AC2 operative sub-bullet → if/else two-arm guard over `apps/signal/src/bin/main.rs`, exit 0, `OK`. The landed `before/after` awk is RED/superseded and retained byte-identically; the operative guard is the byte-identical twin of AC13.
- AC3–AC9 → the eight fixture bars above, each exit 0 with its marker.
- AC10 → ticked **BY SUPERSESSION**, not on its original bar: the landed `git diff HEAD --exit-code` bar is RED solely because of a **foreign** unstaged `docs/adr/ADR-022-webrtc-sfu-signaling.md` edit (`+2` lines). Replacement evidence: the core security paths (`apps/gateway/src/auth/auth.service.ts`, `apps/core/internal/server/auth_grpc.go`, `apps/web/src/app/api/rtc/join-ticket/route.ts`, `docs/adr/ADR-052-live-session-ownership.md`, `docs/adr/ADR-022b-join-ticket-mint-authority.md`) show **no** diff (`git diff HEAD --exit-code` exit 0); `grep -nF -- 'error: e.to_string()' apps/signal/src/rtc/signaling/endpoint.rs` → lines **807, 820, 832, 841, 917, 928, 947, 972, 1138**, `grep -cF` → **9**, so the retained `>=4` fail-closed floor passes. Original bar's green is **not** claimed.
- AC11 scoped operative guard → `grep -Fq` on the `tracing-subscriber` pin and `! grep -Eq 'tracing-error|anyhow|backtrace'` both pass, `OK`, exit 0. The landed whole-file byte guard is RED only on the foreign mediasoup bump and is retained as history; no new dependency line was added by this ticket.
- AC12 → ticked **BY SUPERSESSION**, not on its original compound bar: the embedded close-only `## Audit` `-lead grade A` row is an L8 CLOSE gate, not a promotion bar, and is explicitly not claimed green here. Replacement evidence is AC15 (toolchain, exit 0) and AC16 (doc gate, exit 0). Original bar's green is **not** claimed.
- AC13 if/else guard → `grep -Fq 'if is_json {'`, `grep -Fq '} else {'`, and the per-arm awk asserting exactly one `.init()` in each arm and `with_target(`/`with_file(`/`with_line_number(` in both arms all pass, `OK`, exit 0. This, not AC1, is the `main.rs` wiring proof.
- AC14 exact signature needle → `grep -RFq -- "pub fn debug_cause(site: &'static str, err: &dyn Display, debug_enabled: bool)" apps/signal/src/rtc/signaling/` exit 0, `OK`.
- AC15 toolchain → `cargo fmt --check -p signal` exit 0 (`fmt OK`) and `cargo check -p signal --tests` exit 0 (`Finished dev profile ... in 0.40s`); `OK`, exit 0.
- AC16 doc gate → `node scripts/gate-doc-integrity.mjs --quiet` exit 0 with `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1` / `VERDICT: PASS`; `OK`, exit 0.

**Seam facts verified in the landed bytes:**

- `apps/signal/src/rtc/signaling/debug_cause.rs:72` — exact `pub fn debug_cause(site: &'static str, err: &dyn Display, debug_enabled: bool)`; `:76` captures `std::backtrace::Backtrace::force_capture()` only after the `:73-75` enabled guard returns early; `:77` emits one `tracing::debug!(%site, cause = %err, stack = %stack)` with the raw `Display` and no invented `file`/`line`/`target`. `use std::fmt::Display;` at `:14`; no new dependency.
- Startup boolean computed **once** in `apps/signal/src/bin/main.rs:35-36` (`DEBUG == "1"` read, then `signal_debug_enabled`), installed at `:45`, and consumed at call sites without a second environment read; no `DEBUG`/`LOCO_ENV` lookup under `apps/signal/src/rtc/**`.
- Both subscriber arms carry `with_target(true).with_file(true).with_line_number(true)`: JSON arm `main.rs:55-61`, console arm `main.rs:63-68`, each with its own `.init()` after `} else {`; `LOG_FORMAT` changes format only.
- Production fails closed before any listener/subscriber: `main.rs:41-44` calls `debug_fatal_reason` and `std::process::exit(1)` before `install_startup_debug_enabled` (`:45`) and before the subscriber branches (`:54` onward).
- Raw `Display` is passed unmasked through `cause = %err` except the one disclosed exception: `RedactedRoomError` (`:85-96`) renders only `PeerNotInRoom` ids as `<redacted>/<redacted>`; every other variant is byte-identical.
- **19 distinct closed `site` tokens wired** (each grep-resolves under `apps/signal/src/rtc/signaling/`): `connect_middleware_ticket_rejected`, `join_room_lifecycle`, `join_turn_mint`, `join_producer_transport`, `join_consumer_transport`, `join_router_capability`, `join_peer_discovery`, `leave_disposal`, `disconnect_disposal`, `presence_join_publish`, `presence_leave_publish`, `room_lifecycle_leave`, `room_lifecycle_teardown`, `store_connect`, `store_create`, `store_get`, `store_put`, `store_delete`, `turn_mint`.
- Existing `warn!` and `error: e.to_string()` lines were not removed or rewritten: scanning all `-` lines of `5efb46cf8` for `warn!`/`error: e.to_string()`/`ServerMessage::Error` returned **zero** lines; the DEBUG calls are additive.

**Gates:** `cargo fmt --check -p signal` exit 0; `cargo check -p signal --tests` exit 0; scoped `cargo clippy -p signal --all-targets` exits 0 with exactly the two recorded pre-existing foreign findings — `apps/signal/src/rtc/signaling/auth.rs:167` (`using contains() instead of iter().any()`) and `apps/signal/tests/rtc_presence_bridge.rs:312-313` (`doc list item without indentation`) — carried forward, not repaired; lib suite `cargo test -p signal --lib` → `running 71 tests` / `71 passed; 0 failed`; doc-integrity `REGRESSION=0`, `VERDICT: PASS`; `gate-done-ac-ticked.mjs` → `TOTALS REGRESSION=0`, `VERDICT: PASS`; `gate-audit-placeholder.mjs` → `TOTALS REGRESSION=0`, `VERDICT: PASS`; `gate-ticket-uniqueness.mjs` → `PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates`; `gate-ticket-index-order.mjs --quiet` → `SCANNED=703 SKIPPED=62 VIOLATIONS=0`, `VERDICT: PASS`.

**Disclosures:** `apps/signal/Cargo.toml` carries a **foreign** mediasoup `=0.28.1` → `=0.33.1` bump that is untouched and unstaged here and makes the landed whole-file AC11 bar RED; ADR-022 carries a **foreign** edit that makes the landed AC10 bar RED; the superseded AC10/AC12/landed AC2/AC11 bars are retained byte-identically and not claimed green; no live venue, service, credential, or port-forward was used — all proof is hermetic.

### Testing-gate verification (2026-11-28, by addition; implementer evidence above retained byte-identically)

Verifier `backend-testing`; verdict HEAD `490e132ea1707d1f7805b492ca96b7745f48f6e9`. This gate changes no code, stages no foreign path, files no code-review grade, and leaves `Status: open` and all 16 ticked AC boxes untouched.

**Verification rows (each executed verbatim at the verdict HEAD; exit as observed):**

| Row | Evidence run verbatim | Observed outcome | Exit |
| --- | --- | --- | --- |
| T1 | `cargo test -p signal --test rtc_signal_debug_logging -- --nocapture` | `running 8 tests` → `8 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out`; all eight markers present | 0 |
| T2 | eight named fixtures individually via the ticket's AC shell form (capture before grep) | each `running 1 test`, `1 passed; 0 failed`, one marker, `OK` | 0 (×8) |
| T3 | `cargo test -p signal --lib` | `running 71 tests` → `71 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out` | 0 |
| T4 | coverage tooling probe (informational) | `cargo-llvm-cov` and `cargo-tarpaulin` not installed; `cargo llvm-cov` → `no such command`; no coverage figure asserted | n/a |
| T5 | AC2 operative guard / AC13 if-else guard | `OK` | 0 |
| T6 | AC14 exact signature needle | `OK` | 0 |
| T7 | AC11 scoped no-new-dependency guard | `OK` | 0 |
| T8 | AC15 toolchain (`cargo fmt --check -p signal && cargo check -p signal --tests`) | `Finished dev profile [unoptimized + debuginfo] target(s) in 0.41s`, `OK` | 0 |
| T9 | AC16 doc gate (`node scripts/gate-doc-integrity.mjs --quiet \| grep -Fq -- 'REGRESSION=0'`) | `OK` | 0 |
| T10 | AC10 landed bar — **DISCLOSURE ONLY, NOT a tick basis** | exit 1 (RED) solely from the foreign ADR-022 edit | 1 (expected) |
| T11 | AC10 replacement evidence (supersession tick basis) | five core security paths diff exit 0; `grep -cF` → 9 `error: e.to_string()` sites (807/820/832/841/917/928/947/972/1138) | 0 |
| T12 | AC11 landed whole-file byte bar — **DISCLOSURE ONLY, NOT the operative tick** | exit 1 (RED) solely from the foreign mediasoup bump | 1 (expected) |
| T13 | scoped `cargo clippy -p signal --all-targets` (disclosure) | exit 0 with exactly the two recorded pre-existing foreign findings | 0 |
| T14 | AC7/AC8 independent confirmation over captured output | `PROD_DEBUG_FATAL=1`, `NO_SECRETS_IN_RAW=1`; six sentinel classes each 0 hits | 0 |
| T15 | `node scripts/gate-doc-integrity.mjs --quiet` | `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS` | 0 |
| T16 | `node scripts/gate-done-ac-ticked.mjs` | `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59`, `VERDICT: PASS` | 0 |
| T17 | `node scripts/gate-audit-placeholder.mjs` | `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43`, `VERDICT: PASS` | 0 |
| T18 | `node scripts/gate-ticket-uniqueness.mjs` | `PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates`, `VERDICT: PASS` | 0 |
| T19 | `node scripts/gate-ticket-index-order.mjs --quiet` | `TOTALS SCANNED=703 SKIPPED=62 VIOLATIONS=0`, `VERDICT: PASS` | 0 |

**T1 — aggregate suite, verbatim output:**

```
Finished `test` profile [unoptimized + debuginfo] target(s) in 0.57s
     Running tests/rtc_signal_debug_logging.rs (<repo>/target/debug/deps/rtc_signal_debug_logging-4e8836ac95cb83d0)

running 8 tests
CONSOLE_SUB_FILE_LINE_TARGET=1
DEBUG_OFF_NO_RAW_OR_STACK=1
PROD_DEBUG_FATAL=1
RUST_LOG_OVERRIDE_AND_FILTER=1
test console_subscriber_installs_with_file_line_target ... ok
test debug_off_emits_no_raw_or_stack ... ok
test production_debug_fatal_is_fail_closed ... ok
test rust_log_override_and_trace_directive ... ok
RAW_CAUSE_CREATE_FAILED=1
test debug_enabled_logs_raw_create_failed ... ok
RAW_CAUSE_EMPTY_SECRET=1
test debug_enabled_logs_raw_empty_secret ... ok
STACK_FIELD_HAS_CALL_SITE=1
test stack_field_is_nonempty_with_call_site ... ok
NO_SECRETS_IN_RAW=1
test captured_debug_has_no_ticket_secret_or_pii ... ok

test result: ok. 8 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.40s

EXIT=0
```

All eight markers observed: `CONSOLE_SUB_FILE_LINE_TARGET=1`, `RAW_CAUSE_EMPTY_SECRET=1`, `RAW_CAUSE_CREATE_FAILED=1`, `STACK_FIELD_HAS_CALL_SITE=1`, `DEBUG_OFF_NO_RAW_OR_STACK=1`, `PROD_DEBUG_FATAL=1`, `NO_SECRETS_IN_RAW=1`, `RUST_LOG_OVERRIDE_AND_FILTER=1`.

**T2 — each named test individually, verbatim AC shell form** (`out=$(cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging <case> -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }` then `printf '%s\n' "$out" | grep -Fq -- '<MARKER>' && echo OK`), each argument below substituted for `<case>` / `<MARKER>`:

| AC | Case | Marker line (verbatim) | Fixture result line (verbatim) | Bar result |
| --- | --- | --- | --- | --- |
| AC1 | `console_subscriber_installs_with_file_line_target` | `CONSOLE_SUB_FILE_LINE_TARGET=1` | `test result: ok. 1 passed; 0 failed; 0 ignored; 0 measured; 7 filtered out; finished in 0.00s` | `OK`, exit 0 |
| AC3 | `debug_enabled_logs_raw_empty_secret` | `RAW_CAUSE_EMPTY_SECRET=1` | `test result: ok. 1 passed; 0 failed; 0 ignored; 0 measured; 7 filtered out; finished in 0.40s` | `OK`, exit 0 |
| AC4 | `debug_enabled_logs_raw_create_failed` | `RAW_CAUSE_CREATE_FAILED=1` | `test result: ok. 1 passed; 0 failed; 0 ignored; 0 measured; 7 filtered out; finished in 0.40s` | `OK`, exit 0 |
| AC5 | `stack_field_is_nonempty_with_call_site` | `STACK_FIELD_HAS_CALL_SITE=1` | `test result: ok. 1 passed; 0 failed; 0 ignored; 0 measured; 7 filtered out; finished in 0.40s` | `OK`, exit 0 |
| AC6 | `debug_off_emits_no_raw_or_stack` | `DEBUG_OFF_NO_RAW_OR_STACK=1` | `test result: ok. 1 passed; 0 failed; 0 ignored; 0 measured; 7 filtered out; finished in 0.00s` | `OK`, exit 0 |
| AC7 | `production_debug_fatal_is_fail_closed` | `PROD_DEBUG_FATAL=1` | `test result: ok. 1 passed; 0 failed; 0 ignored; 0 measured; 7 filtered out; finished in 0.00s` | `OK`, exit 0 |
| AC8 | `captured_debug_has_no_ticket_secret_or_pii` | `NO_SECRETS_IN_RAW=1` | `test result: ok. 1 passed; 0 failed; 0 ignored; 0 measured; 7 filtered out; finished in 0.40s` | `OK`, exit 0 |
| AC9 | `rust_log_override_and_trace_directive` | `RUST_LOG_OVERRIDE_AND_FILTER=1` | `test result: ok. 1 passed; 0 failed; 0 ignored; 0 measured; 7 filtered out; finished in 0.00s` | `OK`, exit 0 |

**T3 — full scoped lib suite, verbatim summary lines:**

```
     Running unittests src/lib.rs (<repo>/target/debug/deps/signal-1e1ccd9d2850b685)

running 71 tests
...
test result: ok. 71 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 14.83s

EXIT=0
```

**T5/T6/T7/T8/T9 — operative AC bars, verbatim results:**

```
===== AC2 operative guard / AC13 — VERBATIM =====
OK
EXIT=0
===== AC14 signature needle — VERBATIM =====
OK
EXIT=0
===== AC11 scoped operative guard — VERBATIM =====
OK
EXIT=0
===== AC15 toolchain — VERBATIM =====
    Finished `dev` profile [unoptimized + debuginfo] target(s) in 0.41s
OK
EXIT=0
===== AC16 doc gate — VERBATIM =====
OK
EXIT=0
```

**T10/T12 — superseded landed bars, disclosure only (never a tick basis):**

```
===== AC10 LANDED BAR — DISCLOSURE ONLY (NOT a tick basis) =====
diff --git a/docs/adr/ADR-022-webrtc-sfu-signaling.md b/docs/adr/ADR-022-webrtc-sfu-signaling.md
@@ -263,6 +263,8 @@ The following stack is pinned for the RTC plane. License cells are primary-sourc
 ### D6 — Control plane: Temporal drives lifecycle via gRPC
 
+**Status (2026-10-14):** Superseded by [ADR-022a](./ADR-022a-rtc-control-plane.md) D1/D3. Room lifecycle moved to socket.io signaling in-process; the `Rtc` gRPC contract removed from MVP scope. Temporal for durable RTC sessions is **deferred, not rejected** — the 2026-10-14 session ruling records lifecycle YES but NOT in MVP (no caller exists); re-entry needs a real caller. See [ADR-022a Context](./ADR-022a-rtc-control-plane.md#context) for the full deferral record.
+
 **Decision:** The Temporal session-lifecycle workflow (`temporal-workflows.md` §1.6) drives room creation and destruction via the `Rtc` gRPC service (`proto/csprng/rtc/v1/rtc.proto`). The SFU exposes `CreateRoom`, `DestroyRoom`, `RoomStatus`, and `HealthCheck` RPCs. Temporal is the orchestrator; the SFU is the executor.
EXIT=1
===== AC11 LANDED WHOLE-FILE BAR — DISCLOSURE ONLY (NOT the operative tick) =====
diff --git a/apps/signal/Cargo.toml b/apps/signal/Cargo.toml
@@ -70,7 +70,7 @@ tower-resilience = { version = "0.13", features = [
-mediasoup = "=0.28.1"
+mediasoup = "=0.33.1"
EXIT=1
```

Both REDs are foreign edits, untouched and unstaged by this gate. AC12's landed compound bar is likewise **not** re-run as a tick basis: its supersession ledger stands (close-only `-lead grade A` audit row is an L8 CLOSE gate, not a promotion bar), and its promotion halves are AC15 and AC16, both green above.

**T11 — AC10 replacement evidence (verbatim):**

```
core_paths_diff_EXIT=0
grep -nF -- 'error: e.to_string()' apps/signal/src/rtc/signaling/endpoint.rs:
807:                error: e.to_string(),
820:                error: e.to_string(),
832:                error: e.to_string(),
841:                error: e.to_string(),
917:                        error: e.to_string(),
928:                    error: e.to_string(),
947:                    error: e.to_string(),
972:                error: e.to_string(),
1138:                error: e.to_string(),
grep -cF => 9
```

**T13 — scoped clippy, verbatim warning text (exit 0):**

```
warning: using `contains()` instead of `iter().any()` is more efficient
   --> apps/signal/src/rtc/signaling/auth.rs:167:13
    = note: `#[warn(clippy::manual_contains)]` on by default
warning: `signal` (lib) generated 1 warning (run `cargo clippy --fix --lib -p signal` to apply 1 suggestion)
warning: doc list item without indentation
   --> apps/signal/tests/rtc_presence_bridge.rs:312:5
    = note: `#[warn(clippy::doc_lazy_continuation)]` on by default
warning: doc list item without indentation
   --> apps/signal/tests/rtc_presence_bridge.rs:313:5
warning: `signal` (test "rtc_presence_bridge") generated 2 warnings
    Finished `dev` profile [unoptimized + debuginfo] target(s) in 0.67s
EXIT=0
```

Exactly the two recorded pre-existing foreign findings; carried forward, not repaired by this gate.

**T14 — AC7/AC8 independent confirmation, verbatim:**

```
AC7_MARKER=OK
AC8_MARKER=OK
--- sentinel grep over AC8 captured output (expect no hits) ---
JOIN_TICKET_SENTINEL_DO_NOT_LOG => 0
BEARER_SENTINEL_DO_NOT_LOG => 0
JWT_CLAIM_SENTINEL_DO_NOT_LOG => 0
TENANT_SECRET_SENTINEL_DO_NOT_LOG => 0
TURN_SECRET_SENTINEL_DO_NOT_LOG => 0
COOKIE_SENTINEL_DO_NOT_LOG => 0
```

Fixture source confirms the assertions behind those markers: `rtc_signal_debug_logging.rs:254-260` asserts `signal_debug_enabled(true)`, `!signal_debug_enabled(false)`, non-empty `debug_fatal_reason(true, true)`, and `None` for the other three combinations; `:266-329` asserts the six sentinels absent from both the capture text and every captured field value, plus `PeerNotInRoom` rendered `peer_not_in_room: <redacted>/<redacted>`. So prod+DEBUG is fail closed and no secret/PII appears in any captured raw log.

**T15–T19 — gates, verbatim summary:**

```
gate-doc-integrity --quiet : TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=308  PLACEHOLDER=1  UNDATED=1
                             VERDICT: PASS — no REGRESSION-class finding. ... EXIT=0
gate-done-ac-ticked        : TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59 / VERDICT: PASS / EXIT=0
gate-audit-placeholder     : TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43 / VERDICT: PASS / EXIT=0
gate-ticket-uniqueness     : PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates / VERDICT: PASS / EXIT=0
gate-ticket-index-order    : TOTALS SCANNED=703 SKIPPED=62 VIOLATIONS=0 / VERDICT: PASS / EXIT=0
```

**Disclosures (nothing repaired):** foreign `apps/signal/src/rtc/signaling/auth.rs:167` and `apps/signal/tests/rtc_presence_bridge.rs:312-313` clippy findings; foreign `docs/adr/ADR-022-webrtc-sfu-signaling.md` edit making the landed AC10 bar RED; foreign `apps/signal/Cargo.toml` mediasoup bump making the landed AC11 whole-file bar RED; three gate scripts (`gate-done-ac-ticked.mjs`, `gate-audit-placeholder.mjs`, `gate-ticket-uniqueness.mjs`) are themselves foreign-modified in the working tree and were executed as-found; the two pasted `Running …` lines redact the machine-specific repo prefix to `<repo>` to satisfy the read-only `gate-path-leak.mjs` (all other captured bytes are verbatim); no live venue, service, credential, or port-forward was used — all proof is hermetic.

### Post-fix verification note (2026-11-28, by addition)

PM cutter record only — no implementation, dispatch, QA, close, or push. `Status` stays `open` and all 16 AC boxes stay unchanged; every landed section, decision row and prior Audit row above is retained byte-identically. This note adds the fix-pass record only.

- **Fix commit `166d209b`** (`fix(signal): redact room-lifecycle ids at disposal sites`, footer `Refs: TKT-412`): `endpoint.rs:1089` now wraps `disconnect_disposal` and `:1136` wraps `leave_disposal` with `RedactedRoomError`; `room_lifecycle.rs:224-228` is unchanged. A source pin over all three id-bearing sites confirms each routes through the wrapper. The re-reviewer accepted the implemented `&RedactedRoomError(e)` form (brief said `&RedactedRoomError(&e)`): `e` is already `&RoomLifecycleError`, so the extra borrow produced a clippy `needless_borrow` warning; the wrapper type and `<redacted>/<redacted>` output are identical and no new warning was introduced.
- **AC8 fixture strengthened:** it now drives the real `handle_leave` + `publish_disconnect_presence` paths on a `PeerNotInRoom` error and asserts both captured `cause` values equal `peer_not_in_room: <redacted>/<redacted>`, with an `include_str!` source pin across the sites. All eight named fixtures are **8 passed / 0 failed** with their markers; the verbatim AC8 bar prints `OK`, exit 0.
- **Gates after the fix:** `cargo fmt --check -p signal` exit 0; `cargo check -p signal --tests` exit 0; scoped `cargo clippy -p signal --all-targets` exit 0 with only the two pre-existing foreign warnings (`auth.rs:167` manual_contains, `rtc_presence_bridge.rs:312-313` doc_lazy_continuation), carried forward not repaired; doc-integrity `--quiet` `REGRESSION=0`, `VERDICT: PASS`, exit 0.
- **Review history:** the prior code review returned REQUESTED-CHANGES at `e6755aa5` (PII-in-log at the two disposal sites); the re-file returned PASS grade `A` at `023e09c2` with all seven criteria at `A`. Both Audit rows are retained byte-identically in `## Audit` — no decision row or prior Audit row was rewritten.
- **Residual disclosures unchanged:** foreign mediasoup `=0.28.1` → `=0.33.1` bump in `apps/signal/Cargo.toml`, foreign `ADR-022` edit, no live venue/service/credential/port-forward, and superseded landed bars RED only on those foreign files. None was staged or repaired here.

### Reopen verification note (2026-11-28, by addition; PM cutter only)

Reopen record only — no implementation, dispatch, QA, close or push. `Status` flips `done → open` and the README status cell mirrors in this same commit; AC1–AC16 stay ticked byte-identically and AC17–AC25 stay unticked. No landed decision row, AC, section or Audit row was rewritten. The single D1 finding the first append raised (a blank line separating the new row from the decision table) was cured in the **newly added bytes only** — the landed table was never edited.

Gates executed at reopen HEAD `10fe37b066b7a915786af1426561256f3d600afc` with this ticket staged, all exit 0:

- `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`.
- `node scripts/gate-ticket-uniqueness.mjs` → `PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates`, `VERDICT: PASS`.
- `node scripts/gate-ticket-index-order.mjs --quiet` → `SCANNED=703 SKIPPED=62 VIOLATIONS=0`, `VERDICT: PASS`.
- `node scripts/gate-ticket-required-sections.mjs` → `REGRESSION=0`, `VERDICT: PASS`.
- `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` → `1 ticket file(s) scanned (1 gated, 0 pre-rule/grandfathered)`, `REGRESSION=0`, `VERDICT: PASS`.
- `node scripts/gate-session-stamp-order.mjs` → `2885 stamps across 86 file(s), 0 violation(s)`, PASS; `node scripts/gate-session-stamp-future.mjs` → `AHEAD=0 COMPARABLE=2884 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, PASS.
- `node scripts/gate-adr-review-integrity.mjs --staged` → `REGRESSION=0`, `VERDICT: PASS`. Disclosed: the staged form scans 0 ADRs and 0 tickets because this reopen stages no ADR and no ADR-bound ticket; it is the applicable form for this ADR-free slice, not proof of corpus-wide ADR hygiene. Foreign corpus findings remain reported, never repaired.

**AC25 static guard — GREEN at reopen:** executed verbatim, `OK`, exit 0. `apps/signal/src/bin/main.rs` and the five AC10 core security paths are byte-identical to HEAD, and the `debug_fatal_reason(debug_enabled, is_production)` needle resolves in the FATAL block at `main.rs:41-44`, so prod + `DEBUG=1` still exits before any listener, subscriber, relay or consumer.

**Behavior ACs RED at reopen (deliverable absent):** AC17's verbatim bar exits 101 with `MARKER_COUNT=0` because `apps/signal/tests/rtc_live_session_indicators.rs` is intentionally not created by this PM cut; AC18–AC24 are RED for the same reason. They are fail-closed anchors, not waivers — no box is ticked and no implementation lane is dispatched by this reopen. All `file:line` pins above were read from HEAD bytes (`git show HEAD:<path>`) and the four pinned source files are clean against HEAD in the working tree.

**Foreign paths untouched:** the Cargo.toml mediasoup bump, ADR-022 edit, `media-negotiation.ts` debug line, gate-script edits, Tiltfile, `ports.md`, session files and infra YAMLs are other lanes' work; none was staged, repaired or swept. Only this ticket and its README status cell are staged under `Refs: TKT-412`.

### Live-session stage-indicator verification (2026-11-28, by addition; implementer)

Implementer evidence for the reopen slice only. `Status` stays `open`; this pass files no close verdict and no code-review grade. AC1–AC16 remain ticked byte-identically; AC17–AC24 are ticked on their own bars below; AC25 is ticked on the static guard already executed green at reopen (`10fe37b066b7a915786af1426561256f3d600afc`). No landed decision row, Verification byte, or prior Audit row was rewritten.

**Slice landing commit:** `df40098ad54fa100db32e5cb9e223f80622e5340` (short `df40098ad5`) — `feat(signal): emit live-session stage indicators with raw causes`, footer `Refs: TKT-412`; files `apps/signal/src/rtc/signaling/debug_cause.rs`, `apps/signal/src/rtc/signaling/endpoint.rs`, and the new `apps/signal/tests/rtc_live_session_indicators.rs`.

**Eight named hermetic fixtures** — `FORCE_COLOR=0 cargo test -p signal --test rtc_live_session_indicators <case> -- --nocapture`, both streams captured before the exact-line count (`grep -cFx`), no bare piped grep and no `✓` dependency:

- AC17 `live_join_ack_indicator_is_emitted` → marker `LIVE_SESSION_JOIN_ACK_OK=1` counted exactly once, `OK`, exit 0.
- AC18 `live_room_lifecycle_indicator_is_emitted` → marker `LIVE_SESSION_ROOM_LIFECYCLE_OK=1` counted exactly once, `OK`, exit 0.
- AC19 `live_room_peers_emit_indicator_is_emitted` → marker `LIVE_SESSION_PEERS_EMIT_OK=1` counted exactly once, `OK`, exit 0.
- AC20 `live_presence_publish_indicator_is_emitted` → marker `LIVE_SESSION_PRESENCE_PUBLISH_OK=1` counted exactly once, `OK`, exit 0.
- AC21 `live_disposal_indicators_are_emitted` → marker `LIVE_SESSION_DISPOSAL_OK=1` counted exactly once, `OK`, exit 0; asserts both `LIVE_SESSION_LEAVE_OK` and `LIVE_SESSION_DISCONNECT_OK` in the capture.
- AC22 `live_stage_failure_logs_indicator_and_raw_cause` → marker `LIVE_SESSION_ERROR_STAGE_AND_CAUSE=1` counted exactly once, `OK`, exit 0; the marker literal contains no `FAIL` substring.
- AC23 `live_session_indicators_silent_when_debug_off` → marker `LIVE_SESSION_SILENT_WHEN_OFF=1` counted exactly once, `OK`, exit 0.
- AC24 `live_session_indicators_carry_no_sensitive_bytes` → marker `LIVE_SESSION_NO_SENSITIVE_BYTES=1` counted exactly once, `OK`, exit 0.

Aggregate suite: `running 8 tests` / `test result: ok. 8 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out` — 8/0. Each AC17–AC24 bar above was executed verbatim with exit 0; AC25's static guard was already green at reopen and re-checked with exit 0. No fixture was skipped or renamed, and no marker is supplied by a bare piped grep.

**Stage-indicator facts verified in the landed bytes:**

- `apps/signal/src/rtc/signaling/debug_cause.rs:88-93` — pure `pub fn live_session_stage(token: &'static str, debug_enabled: bool)` with an early return when `debug_enabled == false` and exactly one `tracing::debug!(live_session_stage = %token)` at `:92`. It reads no environment, adds no dependency and changes no backtrace behavior; the boolean is the startup-carried value consumed by `debug_cause`.
- Six success tokens — `LIVE_SESSION_JOIN_ACK_OK` (`:554`), `LIVE_SESSION_ROOM_LIFECYCLE_OK` (`:822`), `LIVE_SESSION_PEERS_EMIT_OK` (`:495`), `LIVE_SESSION_PRESENCE_PUBLISH_OK` (`:907`, `:1127`, `:1189`), `LIVE_SESSION_LEAVE_OK` (`:1147`), `LIVE_SESSION_DISCONNECT_OK` (`:787`) — and six exact `_FAILED` counterparts (`LIVE_SESSION_JOIN_ACK_FAILED` (`:517`, `:556`), `LIVE_SESSION_ROOM_LIFECYCLE_FAILED` (`:826`), `LIVE_SESSION_PEERS_EMIT_FAILED` (`:491`), `LIVE_SESSION_PRESENCE_PUBLISH_FAILED` (`:903`, `:1123`, `:1185`), `LIVE_SESSION_LEAVE_FAILED` (`:1168`), `LIVE_SESSION_DISCONNECT_FAILED` (`:1114`)) at the pinned seams in `apps/signal/src/rtc/signaling/endpoint.rs`.
- Every failure branch emits the `_FAILED` indicator plus a three-argument `debug_cause` carrying the exact raw underlying `Display` (`join_ack`, `join_room_lifecycle`, `peers_emit`, `presence_join_publish`, `presence_leave_publish`, `disconnect_disposal`, `leave_disposal`); no class-only token replaces the cause. The disclosed `RedactedRoomError` wrapper is retained at both disposal sites (`:1114`, `:1168`) and the `PeerNotInRoom` `<redacted>/<redacted>` exception is intact.
- Existing `warn!`, `ServerMessage::Error { error: e.to_string() }` lines, the 401 envelope, ADR-052 text and tenant isolation are byte-identical; no new env name, wire field or dependency was introduced.

**Gates:** `cargo fmt --check -p signal` exit 0; `cargo check -p signal --tests` exit 0; scoped `cargo clippy -p signal --all-targets` exit 0 with exactly the two pre-existing foreign warnings (`apps/signal/src/rtc/signaling/auth.rs:167` manual_contains, `apps/signal/tests/rtc_presence_bridge.rs:312-313` doc_lazy_continuation), carried forward not repaired; `node scripts/gate-doc-integrity.mjs --quiet` → `REGRESSION=0`, `VERDICT: PASS`, exit 0; `node scripts/gate-done-ac-ticked.mjs` → `REGRESSION=0`, `VERDICT: PASS`; `node scripts/gate-audit-placeholder.mjs` → `REGRESSION=0`, `VERDICT: PASS`; `node scripts/gate-ticket-uniqueness.mjs` → 0 duplicates, PASS; `node scripts/gate-ticket-index-order.mjs --quiet` → `VIOLATIONS=0`, PASS.

**Disclosures:** the `apps/signal/Cargo.toml` mediasoup `=0.28.1` → `=0.33.1` bump, ADR edits, `apps/web/src/lib/rtc/media-negotiation.ts` debug line and gate-script edits are other lanes' work and were left untouched; no live venue, service, credential or port-forward was used — all proof is hermetic. Earlier reopen-time RED bars (AC17–AC24 marker count 0 while the fixture file was absent) and the superseded AC2/AC10/AC11/AC12 bars are retained as history and not claimed green here.

### Testing-gate verification — live-session stage indicators (2026-11-28, by addition)

Verifier `backend-testing`; verdict HEAD `9135daec22bc3a7f27bd65596771d8a00ac961e0` (delivered slice `df40098ad54fa100db32e5cb9e223f80622e5340`, footer verified `Refs: TKT-412`). This gate changes no code, stages no foreign path, files no code-review grade, and leaves `Status: open` and all 25 ticked AC boxes untouched. Every row below was executed verbatim at the verdict HEAD; both streams were captured before the exact-line count (`grep -cFx`), with `FORCE_COLOR=0`, `--nocapture`, exactly one exact-line marker and a single decisive `OK` per AC bar — no bare piped grep and no `✓` dependency.

**Verification rows:**

| Row | Evidence run verbatim | Observed outcome | Exit |
| --- | --- | --- | --- |
| LV1 | `cd apps/signal && cargo test -p signal --test rtc_live_session_indicators -- --nocapture` | `running 8 tests` → `test result: ok. 8 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out`; all eight markers present exactly once | 0 |
| LV2 | AC17 verbatim bar — `live_join_ack_indicator_is_emitted` | `running 1 test`, `1 passed; 0 failed; 7 filtered out`; `LIVE_SESSION_JOIN_ACK_OK=1` count 1; `OK` | 0 |
| LV3 | AC18 verbatim bar — `live_room_lifecycle_indicator_is_emitted` | `running 1 test`, `1 passed; 0 failed; 7 filtered out`; `LIVE_SESSION_ROOM_LIFECYCLE_OK=1` count 1; `OK` | 0 |
| LV4 | AC19 verbatim bar — `live_room_peers_emit_indicator_is_emitted` | `running 1 test`, `1 passed; 0 failed; 7 filtered out`; `LIVE_SESSION_PEERS_EMIT_OK=1` count 1; `OK` | 0 |
| LV5 | AC20 verbatim bar — `live_presence_publish_indicator_is_emitted` | `running 1 test`, `1 passed; 0 failed; 7 filtered out`; `LIVE_SESSION_PRESENCE_PUBLISH_OK=1` count 1; `OK` | 0 |
| LV6 | AC21 verbatim bar — `live_disposal_indicators_are_emitted` (both leave and disconnect paths) | `running 1 test`, `1 passed; 0 failed; 7 filtered out`; `LIVE_SESSION_DISPOSAL_OK=1` count 1; `OK` | 0 |
| LV7 | AC22 verbatim bar — `live_stage_failure_logs_indicator_and_raw_cause` | `running 1 test`, `1 passed; 0 failed; 7 filtered out`; `LIVE_SESSION_ERROR_STAGE_AND_CAUSE=1` count 1; `OK` | 0 |
| LV8 | AC23 verbatim bar — `live_session_indicators_silent_when_debug_off` | `running 1 test`, `1 passed; 0 failed; 7 filtered out`; `LIVE_SESSION_SILENT_WHEN_OFF=1` count 1; `OK` | 0 |
| LV9 | AC24 verbatim bar — `live_session_indicators_carry_no_sensitive_bytes` | `running 1 test`, `1 passed; 0 failed; 7 filtered out`; `LIVE_SESSION_NO_SENSITIVE_BYTES=1` count 1; `OK` | 0 |
| LV10 | AC25 static guard (byte-identity plus FATAL needle) | `OK` | 0 |
| LV11 | `cd apps/signal && cargo test -p signal --lib -- --nocapture` | `running 71 tests` → `71 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out` | 0 |
| LV12 | `cd apps/signal && cargo clippy -p signal --all-targets` | exit 0 with exactly the two recorded pre-existing foreign findings (`auth.rs:167` manual_contains; `rtc_presence_bridge.rs:312-313` doc_lazy_continuation) | 0 |
| LV13 | `node scripts/gate-doc-integrity.mjs --quiet` | `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`; `VERDICT: PASS` | 0 |
| LV14 | `node scripts/gate-done-ac-ticked.mjs` | `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59`; `VERDICT: PASS` | 0 |
| LV15 | `node scripts/gate-audit-placeholder.mjs` | `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43`; `VERDICT: PASS` | 0 |
| LV16 | `node scripts/gate-ticket-uniqueness.mjs` | `PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates`; `VERDICT: PASS` | 0 |
| LV17 | `node scripts/gate-ticket-index-order.mjs --quiet` | `TOTALS SCANNED=703 SKIPPED=62 VIOLATIONS=0`; `VERDICT: PASS` | 0 |

**LV1 — aggregate suite, verbatim output:**

```
Finished `test` profile [unoptimized + debuginfo] target(s) in 0.55s
     Running tests/rtc_live_session_indicators.rs (<repo>/target/debug/deps/rtc_live_session_indicators-c70dddd0d51d924d)

running 8 tests
LIVE_SESSION_JOIN_ACK_OK=1
LIVE_SESSION_PEERS_EMIT_OK=1
test live_join_ack_indicator_is_emitted ... ok
test live_room_peers_emit_indicator_is_emitted ... ok
LIVE_SESSION_DISPOSAL_OK=1
test live_disposal_indicators_are_emitted ... ok
LIVE_SESSION_PRESENCE_PUBLISH_OK=1
test live_presence_publish_indicator_is_emitted ... ok
LIVE_SESSION_ROOM_LIFECYCLE_OK=1
test live_room_lifecycle_indicator_is_emitted ... ok
LIVE_SESSION_NO_SENSITIVE_BYTES=1
test live_session_indicators_carry_no_sensitive_bytes ... ok
LIVE_SESSION_SILENT_WHEN_OFF=1
test live_session_indicators_silent_when_debug_off ... ok
LIVE_SESSION_ERROR_STAGE_AND_CAUSE=1
test live_stage_failure_logs_indicator_and_raw_cause ... ok

test result: ok. 8 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.31s

EXIT=0
```

All eight markers observed: `LIVE_SESSION_JOIN_ACK_OK=1`, `LIVE_SESSION_ROOM_LIFECYCLE_OK=1`, `LIVE_SESSION_PEERS_EMIT_OK=1`, `LIVE_SESSION_PRESENCE_PUBLISH_OK=1`, `LIVE_SESSION_DISPOSAL_OK=1`, `LIVE_SESSION_ERROR_STAGE_AND_CAUSE=1`, `LIVE_SESSION_SILENT_WHEN_OFF=1`, `LIVE_SESSION_NO_SENSITIVE_BYTES=1`.

**LV2–LV9 — each named case individually, verbatim result lines** (AC shell form: `out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_live_session_indicators <case> -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }`, then `test "$(grep -cFx -- '<MARKER>' <<< "$out")" -eq 1 && echo OK`):

```
AC17 live_join_ack_indicator_is_emitted           → LIVE_SESSION_JOIN_ACK_OK=1              → 1 passed; 0 failed; 7 filtered out; finished in 0.00s → OK, EXIT=0
AC18 live_room_lifecycle_indicator_is_emitted     → LIVE_SESSION_ROOM_LIFECYCLE_OK=1        → 1 passed; 0 failed; 7 filtered out; finished in 0.01s → OK, EXIT=0
AC19 live_room_peers_emit_indicator_is_emitted    → LIVE_SESSION_PEERS_EMIT_OK=1            → 1 passed; 0 failed; 7 filtered out; finished in 0.00s → OK, EXIT=0
AC20 live_presence_publish_indicator_is_emitted   → LIVE_SESSION_PRESENCE_PUBLISH_OK=1      → 1 passed; 0 failed; 7 filtered out; finished in 0.01s → OK, EXIT=0
AC21 live_disposal_indicators_are_emitted         → LIVE_SESSION_DISPOSAL_OK=1              → 1 passed; 0 failed; 7 filtered out; finished in 0.01s → OK, EXIT=0
AC22 live_stage_failure_logs_indicator_and_raw_cause → LIVE_SESSION_ERROR_STAGE_AND_CAUSE=1 → 1 passed; 0 failed; 7 filtered out; finished in 0.29s → OK, EXIT=0
AC23 live_session_indicators_silent_when_debug_off → LIVE_SESSION_SILENT_WHEN_OFF=1         → 1 passed; 0 failed; 7 filtered out; finished in 0.01s → OK, EXIT=0
AC24 live_session_indicators_carry_no_sensitive_bytes → LIVE_SESSION_NO_SENSITIVE_BYTES=1   → 1 passed; 0 failed; 7 filtered out; finished in 0.28s → OK, EXIT=0
```

**LV6/LV7/LV8/LV9 — semantic confirmation of the four asserted behaviors (read-only fixture inspection, `apps/signal/tests/rtc_live_session_indicators.rs`):**

- **AC21 — both paths:** the fixture drives the successful `handle_leave` path (`:341-347`, asserting `ServerMessage::Leave`) and the `dispose_peer` + `publish_disconnect_presence` disconnect path (`:350-351`), then asserts `LIVE_SESSION_LEAVE_OK` (`:355`) and `LIVE_SESSION_DISCONNECT_OK` (`:360`) in the same capture, plus a source pin that `LIVE_SESSION_DISCONNECT_OK` is wired inside the `on_disconnect` closure (`:364-374`). One box covers both paths as the user permits.
- **AC22 — `_FAILED` stage plus raw cause at every failure branch:** the fixture drives the failure arms of all stages (`:390-411`), asserts all six `_FAILED` tokens (`:414-426`), asserts each exact raw `cause` including both redacted disposal variants (`:436-447`), and pairs every `_FAILED` token with its `debug_cause` site via `assert_paired` (`:449-457`). No class-only token replaces a cause; the marker literal contains no `FAIL` substring.
- **AC23 — silence under DEBUG=0:** the fixture runs `with_debug_flag(false)` (`:464`) and passes `debug_enabled = false` to both helpers on success and failure paths (`:466-472`), then asserts no captured event carries a `live_session_stage` field (`:491-496`) and none carries a `cause` field (`:497-500`).
- **AC24 — no sensitive bytes:** nine adversarial sentinels (join ticket, bearer, JWT claim, tenant secret, TURN secret, cookie, alias, PII room id, PII peer id) at `:506-514` are asserted absent from every captured field value (`:602-620`); both disposal `cause` values are asserted equal to `peer_not_in_room: <redacted>/<redacted>` (`:563-573`) with a source pin that both sites retain `RedactedRoomError` (`:577-588`).

**LV10 — AC25 static guard, verbatim:**

```
===== AC25 static guard — VERBATIM =====
OK
EXIT=0
```

`apps/signal/src/bin/main.rs` and the five AC10 core security paths are byte-identical to HEAD, and `debug_fatal_reason(debug_enabled, is_production)` resolves in the FATAL block (`main.rs:41-44`), so prod + `DEBUG=1` still exits before any listener or subscriber.

**LV11/LV12 — scoped lib suite and clippy, verbatim:**

```
running 71 tests
test result: ok. 71 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 15.15s

warning: using `contains()` instead of `iter().any()` is more efficient
   --> apps/signal/src/rtc/signaling/auth.rs:167:13
warning: `signal` (lib) generated 1 warning (run `cargo clippy --fix --lib -p signal` to apply 1 suggestion)
warning: doc list item without indentation
   --> apps/signal/tests/rtc_presence_bridge.rs:312:5
warning: doc list item without indentation
   --> apps/signal/tests/rtc_presence_bridge.rs:313:5
warning: `signal` (test "rtc_presence_bridge") generated 2 warnings
    Finished `dev` profile [unoptimized + debuginfo] target(s) in 0.52s
CLIPPY_EXIT=0
```

Exactly the two recorded pre-existing foreign findings, carried forward, not repaired by this gate.

**LV13–LV17 — gates, verbatim summaries (all exit 0):**

```
gate-doc-integrity --quiet : TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1 / VERDICT: PASS / EXIT=0
gate-done-ac-ticked        : TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59 / VERDICT: PASS / EXIT=0
gate-audit-placeholder     : TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43 / VERDICT: PASS / EXIT=0
gate-ticket-uniqueness     : PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates / VERDICT: PASS / EXIT=0
gate-ticket-index-order    : TOTALS SCANNED=703 SKIPPED=62 VIOLATIONS=0 / VERDICT: PASS / EXIT=0
```

**Disclosures (nothing repaired):** `scripts/gate-audit-placeholder.mjs`, `scripts/gate-done-ac-ticked.mjs` and `scripts/gate-ticket-uniqueness.mjs` are themselves foreign-modified in the working tree and were executed as-found; the two pre-existing foreign clippy findings (`auth.rs:167`, `rtc_presence_bridge.rs:312-313`), the foreign `apps/signal/Cargo.toml` mediasoup bump, the ADR edits and the `apps/web/src/lib/rtc/media-negotiation.ts` debug line were left untouched and unstaged; the single pasted `Running …` line redacts the machine-specific repo prefix to `<repo>` to satisfy the read-only `gate-path-leak.mjs`; no live venue, service, credential or port-forward was used — all proof is hermetic.

### Root-cause ERROR amendment verification note (2026-11-28, by addition; PM cutter only)

PM cutter record only — no implementation, dispatch, QA, close or push. `Status` stays `open` and all 25 existing AC boxes stay `[x]` byte-identically; AC26–AC28 are added unticked (`[ ]`). No landed requirement, AC, decision row, Audit row or section was rewritten or deleted — every byte added in this amendment is append-only (43 added lines, 0 deleted lines in `git diff --numstat` on this ticket before this note).

- **AC26–AC28 RED at amendment (deliverable absent):** `apps/signal/src/rtc/signaling/debug_cause.rs:77` still emits `tracing::debug!(%site, cause = %err, stack = %stack)` with no `root_cause` field, and `apps/signal/tests/rtc_live_session_indicators.rs` has zero occurrences of `debug_cause_emits_error_with_root_cause` and zero of `debug_off_emits_no_error_record` (`grep -cF` → 0 for each). Executed verbatim: AC26's cargo command exits 0 with `running 0 tests` / `8 filtered out` (no case matched), but `grep -cFx -- 'LIVE_SESSION_ROOT_CAUSE_ERROR=1'` → 0, so the `-eq 1 && echo OK` bar fails with no `OK`; AC27 is identical with `LIVE_SESSION_NO_ERROR_WHEN_OFF=1` → 0. AC28's function-scoped AWK exits **1** on the landed body (no `tracing::error!`, no `root_cause`), while its two greps still resolve the byte-identical AC14 signature needle and the prod FATAL call (`OK`). These are fail-closed anchors, not waivers — no box is ticked and no implementation lane is dispatched by this amendment. The verbatim pass bars are pinned in `## Acceptance criteria` above and are what a future implementer must turn green.
- **Unchanged surface:** AC1–AC25 and every prior evidence subsection stand byte-identically. The DEBUG=1 gate (`main.rs:35-36`), DEBUG=0 silence, prod + DEBUG=1 FATAL before any listener (`main.rs:41-44`), the six `_FAILED` indicators and their failure branches, all R8/R5a secret/PII redaction rules, the AC14 signature needle, `ServerMessage` and `warn!` lines are untouched. No new env name, no new dependency, no live venue, service, credential or port-forward.
- **Gates executed with this ticket staged (all exit 0):** `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`; `node scripts/gate-ticket-uniqueness.mjs` → `PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates`; `node scripts/gate-ticket-index-order.mjs --quiet` → `SCANNED=703 SKIPPED=62 VIOLATIONS=0`, PASS; `node scripts/gate-ticket-required-sections.mjs` → `REGRESSION=0`, PASS; `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` → `1 ticket file(s) scanned (1 gated, 0 pre-rule/grandfathered)`, `REGRESSION=0`, PASS; `node scripts/gate-session-stamp-order.mjs` → `2885 stamps across 86 file(s), 0 violation(s)`, PASS; `node scripts/gate-session-stamp-future.mjs` → `AHEAD=0 COMPARABLE=2884 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, PASS; `node scripts/gate-adr-review-integrity.mjs --staged` → `REGRESSION=0`, PASS. Disclosed: the staged ADR form scans 0 ADRs and 0 tickets — this amendment stages no ADR and no ADR-bound ticket, so the staged form is applicable, not proof of corpus-wide ADR hygiene; foreign corpus findings remain reported, never repaired.
- **Foreign paths untouched:** the Cargo.toml mediasoup bump, ADR edits, `apps/web/src/lib/rtc/media-negotiation.ts` debug line and gate-script edits are other lanes' work; none was staged, repaired or swept. Only this ticket file is staged under `Refs: TKT-412`.

### ERROR-level root-cause logging verification (2026-11-28, by addition; implementer)

Implementer evidence for the root-cause ERROR amendment only. `Status` stays `open`; this pass files no close verdict and no code-review grade. AC1–AC25 remain ticked byte-identically; AC26–AC28 are ticked on their own bars below (28/28). No landed requirement, decision row, prior Verification byte or prior Audit row was rewritten.

**Landing commit:** `2cf9364df171ec8b030ee135fef91387c1d07852` (short `2cf9364df1`) — `feat(signal): log raw causes at ERROR with root-cause marker`. `git show -s --format='%B' 2cf9364d` verifies the exact footer `Refs: TKT-412`. Two-path file list (`git show --name-status --format='' 2cf9364d`):

- `apps/signal/src/rtc/signaling/debug_cause.rs` — body-only (`1` insertion, `1` deletion): `tracing::debug!(%site, cause = %err, stack = %stack)` → `tracing::error!(%site, cause = %err, stack = %stack, root_cause = "LIVE_SESSION_ROOT_CAUSE")`; signature byte-identical.
- `apps/signal/tests/rtc_live_session_indicators.rs` — two new top-level cases (`69` insertions, `0` deletions): `debug_cause_emits_error_with_root_cause` and `debug_off_emits_no_error_record`.

**AC26/AC27/AC28 bars — each executed verbatim, `OK`, exit 0:**

- AC26 → case `debug_cause_emits_error_with_root_cause`, `LIVE_SESSION_ROOT_CAUSE_ERROR=1` counted exactly once (`grep -cFx`), `OK`, exit 0.
- AC27 → case `debug_off_emits_no_error_record`, `LIVE_SESSION_NO_ERROR_WHEN_OFF=1` counted exactly once (`grep -cFx`), `OK`, exit 0.
- AC28 → static source guard, `OK`, exit 0: the AWK confines its checks to the `debug_cause` function body (`tracing::error!` present, no `tracing::debug!`, `root_cause` present), and both greps re-resolve the unchanged AC14 signature needle and the prod FATAL call.

**Aggregate hermetic fixture suite:** `cd apps/signal && cargo test -p signal --test rtc_live_session_indicators -- --nocapture` → `running 10 tests` / `test result: ok. 10 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out` (10/0). All ten markers observed exactly once, one per case: `LIVE_SESSION_JOIN_ACK_OK=1`, `LIVE_SESSION_ROOM_LIFECYCLE_OK=1`, `LIVE_SESSION_PEERS_EMIT_OK=1`, `LIVE_SESSION_PRESENCE_PUBLISH_OK=1`, `LIVE_SESSION_DISPOSAL_OK=1`, `LIVE_SESSION_ERROR_STAGE_AND_CAUSE=1`, `LIVE_SESSION_SILENT_WHEN_OFF=1`, `LIVE_SESSION_NO_SENSITIVE_BYTES=1`, `LIVE_SESSION_ROOT_CAUSE_ERROR=1`, `LIVE_SESSION_NO_ERROR_WHEN_OFF=1`. Each case was also run individually through the AC shell form (both streams captured before the exact-line `grep -cFx`, `FORCE_COLOR=0`, `--nocapture`, one decisive `OK`, no bare piped grep, no `✓`).

**Field facts verified in the landed bytes:**

- `apps/signal/src/rtc/signaling/debug_cause.rs:77` emits exactly one record at `ERROR` level (not DEBUG) with `cause = %err` (raw `Display`, unmasked except the disclosed `PeerNotInRoom` `<redacted>` exception of R8/R5a), `site = %site`, `stack = %stack` from `std::backtrace::Backtrace::force_capture()` (non-empty, captured only on the enabled path), and the constant `root_cause = "LIVE_SESSION_ROOT_CAUSE"`. `file`, `line` and `target` come from the subscriber.
- With `debug_enabled == false` the body returns early at `:73-75` — no record at any level, including no ERROR record and no root-cause marker.
- The `live_session_stage` helper keeps its own `tracing::debug!(live_session_stage = %token)` byte-identically; AC28's AWK is deliberately function-scoped, so a whole-file `debug!` check would be wrong.
- Prod FATAL and redaction rules are unchanged: this commit touches no path other than the two listed above; `main.rs:41-44` still calls `debug_fatal_reason(debug_enabled, is_production)` and exits before any listener or subscriber, and the `RedactedRoomError` `<redacted>` wrapper is intact.

**Gates:** `cargo fmt --check -p signal` exit 0; `cargo check -p signal --tests` exit 0; scoped `cargo clippy -p signal --all-targets` exit 0 with exactly the two pre-existing foreign findings (`apps/signal/src/rtc/signaling/auth.rs:167` manual_contains; `apps/signal/tests/rtc_presence_bridge.rs:312-313` doc_lazy_continuation), carried forward not repaired; `node scripts/gate-doc-integrity.mjs --quiet` → `REGRESSION=0`, `VERDICT: PASS`, exit 0; `node scripts/gate-done-ac-ticked.mjs` → `REGRESSION=0`, PASS; `node scripts/gate-audit-placeholder.mjs` → `REGRESSION=0`, PASS; `node scripts/gate-ticket-uniqueness.mjs` → 0 duplicates, PASS; `node scripts/gate-ticket-index-order.mjs --quiet` → `VIOLATIONS=0`, PASS.

**Disclosures (nothing repaired):** the doc comment above `debug_cause` (`debug_cause.rs:68-71`) still reads "Emit exactly one DEBUG record ..." — the body-only pin left that comment stale; it is flagged here to the independent reviewer as a follow-up and is not edited here, since a comment edit would exceed the body-only authorization. Foreign `apps/signal/Cargo.toml` mediasoup `=0.28.1` → `=0.33.1` bump, ADR edits, the `apps/web/src/lib/rtc/media-negotiation.ts` debug line and gate-script edits are other lanes' work, left untouched and unstaged; no live venue, service, credential or port-forward was used — all proof is hermetic.

### WS event-handler logging amendment verification note (2026-11-28, by addition; PM cutter only)

PM cutter record only — no implementation, dispatch, QA, close or push. `Status` stays `open`; AC1–AC28 stay `[x]` byte-identically; AC29–AC34 are added unticked (`[ ]`). Every landed requirement, AC, decision row, Audit row and section above stays byte-identically: the staged diff on this ticket has **0 deleted lines**, all bytes are additions, including the folded clientmessage-action ruling. No session file is edited here; the session stamp gates are run read-only.

- **AC29–AC34 RED at amendment (fixture absent):** read-only probes at amendment HEAD `3fd78f9a8333e74bf1200e4ab0fadb370778f6e0` — `test -e apps/signal/tests/rtc_ws_event_logging.rs` → **ABSENT**; `grep -cF 'WS_EVENT_JOIN_RECEIVED' apps/signal/src/rtc/signaling/endpoint.rs` → **0**. With no such test target, each pinned `cargo test -p signal --test rtc_ws_event_logging <case>` fails and the `|| { printf '%s\n' "$out"; exit 1; }` arm exits 1 with no fixture marker and no `OK`; the `grep -cFx … -eq 1` check would also fail on zero markers. These are fail-closed anchors, not waivers — no box is ticked and no implementation lane is dispatched by this amendment.
- **Exact AC29–AC34 bars (verbatim, capture-then-grep, one decisive `OK` each):**
  - AC29 — `out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_ws_event_logging ws_join_handler_entry_is_logged -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }` then `test "$(grep -cFx -- 'WS_EVENT_JOIN_RECEIVED=1' <<< "$out")" -eq 1 && echo OK`.
  - AC30 — same form, case `ws_media_handler_entries_are_logged`, marker `WS_EVENT_MEDIA_ENTRIES_OK=1`.
  - AC31 — same form, case `ws_stub_handler_entries_are_logged`, marker `WS_EVENT_STUB_ENTRIES_OK=1`.
  - AC32 — same form, case `ws_leave_and_disconnect_entries_are_logged`, marker `WS_EVENT_TEARDOWN_ENTRIES_OK=1`.
  - AC33 — same form, case `ws_handler_failure_logs_raw_cause`, marker `WS_EVENT_FAILURE_CAUSE_OK=1`.
  - AC34 — same form, case `ws_clientmessage_actions_are_logged`, marker `WS_CLIENTMESSAGE_ACTIONS_OK=1`.
- **Unchanged surface:** AC1–AC28 and every prior Verification/Audit byte stand untouched. The DEBUG=1 gate (`main.rs:35-36`), DEBUG=0 silence, prod + DEBUG=1 FATAL before any listener (`main.rs:41-44`), all landed `LIVE_SESSION_*` indicators and failure branches, the AC14 signature needle, AC28's function-scoped body guard, the R8/R5a `RedactedRoomError` exception, all handler acks (including `TransportConnected`/`Produce`/`Consume` shapes), `warn!` and `error: e.to_string()` lines are unchanged. No new env name, no new dependency, no venue, service, credential or port-forward.
- **Marker-convention disclosure:** AC30–AC32 and AC34 markers contain no `FAIL` substring. AC33's marker is the user's exact pin `WS_EVENT_FAILURE_CAUSE_OK=1`, which contains `FAIL` only inside the word `FAILURE`; the no-`FAIL` convention is explicitly excepted for this one marker by that exact pin. The `WS_EVENT_*_FAILED` strings are required failure-token names, not fixture markers, so the convention does not apply to them.
- **Gates executed with this ticket staged (all exit 0):** `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`; `node scripts/gate-ticket-uniqueness.mjs` → `PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates`; `node scripts/gate-ticket-index-order.mjs --quiet` → `SCANNED=703 SKIPPED=62 VIOLATIONS=0`, PASS; `node scripts/gate-ticket-required-sections.mjs` → `REGRESSION=0`, PASS; `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` → `1 ticket file(s) scanned (1 gated, 0 pre-rule/grandfathered)`, `REGRESSION=0`, PASS; `node scripts/gate-session-stamp-order.mjs` → `2885 stamps across 86 file(s), 0 violation(s)`, PASS; `node scripts/gate-session-stamp-future.mjs` → `AHEAD=0 COMPARABLE=2884 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, PASS; `node scripts/gate-adr-review-integrity.mjs --staged` → `REGRESSION=0`, PASS. Disclosed: the staged ADR form scans 0 ADRs and 0 tickets — this amendment stages no ADR and no ADR-bound ticket, so the staged form is the applicable one, not proof of corpus-wide ADR hygiene; foreign corpus findings remain reported, never repaired.
- **Foreign paths untouched:** the Cargo.toml mediasoup bump, ADR edits, `apps/web/src/lib/rtc/media-negotiation.ts` debug line, gate-script edits, session files and infra YAMLs are other lanes' work; none was staged, repaired or swept. Only this ticket file is staged under `Refs: TKT-412`.

### Close-stop verification note — root cause of the session-join failure (2026-11-28, by addition; PM cutter only)

PM cutter record only — no implementation, dispatch, QA, close or push. `Status` stays `open`; every landed decision row, AC box, Verification byte and Audit row above stays byte-identically. This subsection records the evidence state that leaves the CLOSE STOP LINE in `## Prerequisites` unresolved and gives the discriminator for whoever next reads the instrumented logs.

User ruling verbatim: "dont close 412 under the root cause on the session join is found".

**Evidence known at 2026-11-28 — none of it a root-cause line:**

- Browser error: `[session handleJoin] root: JoinError ... at CallScreen...timer (page.tsx:942:20)` — the 15 s timer still fires; this names the symptom, not the cause.
- Signal is listening on port `33001`; `DEBUG=1` is set in the gitignored Signal `.env`, so the raw-cause ERROR records and stage indicators are enabled in that venue.
- NO `root_cause` line has been supplied by the user yet. The stop line is therefore UNRESOLVED: this ticket must not be closed on the strength of green ACs, the `A` code review or `REGRESSION=0` alone.

**Discriminator for the instrumented logs (recorded from the previous analysis).** The first `root_cause = "LIVE_SESSION_ROOT_CAUSE"` ERROR record after a fresh join attempt decides which layer owns the fix:

| Observed `root_cause` record | Interpretation |
| --- | --- |
| `join_turn_mint` with `cause="empty secret"` | runtime TURN Secret not provisioned in that venue |
| `join_room_lifecycle` with `create_failed` | KV/room issue in that venue |
| `join_ack` with no peer identity | join-ticket validation failure |
| no `root_cause` line at all | browser never reached Signal — stale web bundle or socket not connected |

Until one of these is confirmed from real logs and recorded in this ticket with `file:line` evidence, `Status` stays `open` and no closer may flip `done`.

### Dev-only file-sink amendment verification note (2026-11-28, by addition; PM cutter only)

PM cutter record only — no implementation, dispatch, QA, close or push. `Status` stays `open`; all 34 existing AC boxes stay `[x]`/`[ ]` byte-identically (AC1–AC28 `[x]`, AC29–AC34 `[ ]`); AC35–AC37 are added unticked (`[ ]`). Every landed requirement, decision row, AC bar, Audit row, Files-touched row and section above stays byte-identically — this amendment is 38 added lines / 0 deleted lines in `git diff --cached --numstat` on this ticket. The WS-handler amendment pin committed at `226d588be` and the close stop line at `77a46e252`, so this slice is applied by addition, not folded into a pending amendment. The WS fixture `apps/signal/tests/rtc_ws_event_logging.rs` is a foreign in-flight lane's untracked file at amendment HEAD; it is not staged, read as this amendment's proof, or modified here.

- **AC35–AC37 RED at amendment (fixture absent):** read-only probes at amendment HEAD `77a46e252` — `test -e apps/signal/tests/rtc_debug_file_sink.rs` → **ABSENT**; `grep -rcF 'DEBUG_FILE_HAS_ROOT_CAUSE' apps/signal/src apps/signal/tests` → **0**, likewise `DEBUG_FILE_OFF_NO_WRITE` → **0** and `DEBUG_FILE_NO_SECRETS` → **0**; `grep -cF 'tmp/signal-debug.log' apps/signal/src/bin/main.rs` → **0**; `grep -rcF 'MakeWriterExt' apps/signal/src` → **0**. With no such test target, each pinned `cargo test -p signal --test rtc_debug_file_sink <case>` fails closed with no marker and no `OK`; the `grep -cFx … -eq 1` check would also fail on zero markers. These are fail-closed anchors, not waivers — no box is ticked and no implementation lane is dispatched by this amendment.
- **Exact AC35–AC37 bars (verbatim, capture-then-grep, one decisive `OK` each):**
  - AC35 — `out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_debug_file_sink debug_file_has_root_cause -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }` then `test "$(grep -cFx -- 'DEBUG_FILE_HAS_ROOT_CAUSE=1' <<< "$out")" -eq 1 && echo OK`; marker `DEBUG_FILE_HAS_ROOT_CAUSE=1`.
  - AC36 — same `out=$(…)` form, case `debug_off_creates_no_file`; then `test "$(grep -cFx -- 'DEBUG_FILE_OFF_NO_WRITE=1' <<< "$out")" -eq 1 || exit 1`, `grep -Fq -- 'debug_fatal_reason(debug_enabled, is_production)' apps/signal/src/bin/main.rs || exit 1`, `echo OK`; marker `DEBUG_FILE_OFF_NO_WRITE=1`.
  - AC37 — same `out=$(…)` form, case `debug_file_has_no_secrets`; then `test "$(grep -cFx -- 'DEBUG_FILE_NO_SECRETS=1' <<< "$out")" -eq 1 && echo OK`; marker `DEBUG_FILE_NO_SECRETS=1`.
- **Pin re-verification (read-only, at amendment HEAD):** `git check-ignore -v apps/signal/tmp/signal-debug.log` → `.gitignore:5:tmp	apps/signal/tmp/signal-debug.log`; `grep -nF 'tracing-subscriber' apps/signal/Cargo.toml` → `:17:tracing-subscriber = { version = "0.3", features = ["env-filter", "json"] }` (default features not disabled); `pub trait MakeWriterExt` resolves at `tracing-subscriber-0.3.23/src/fmt/writer.rs`; `grep -nF 'debug_fatal_reason(debug_enabled, is_production)' apps/signal/src/bin/main.rs` → `:41`. No new ignore rule, env name, dependency line or session file is staged.
- **Unchanged surface:** all 34 prior AC boxes and every prior Verification/Audit byte stand untouched. The DEBUG=1 gate (`main.rs:35-36`), DEBUG=0 silence, prod + DEBUG=1 FATAL before any listener (`main.rs:41-44`), the six `_FAILED` indicators and their failure branches, the AC14 signature needle, AC28's function-scoped body guard, the WS entry/`_FAILED` tokens and clientmessage action tokens, the R8/R5a `RedactedRoomError` exception, all handler acks, `warn!` and `error: e.to_string()` lines are unchanged. No new env name, no new dependency, no venue, service, credential or port-forward.
- **Gates executed with this ticket staged (all exit 0):** `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=308  PLACEHOLDER=1  UNDATED=1`, `VERDICT: PASS`; `node scripts/gate-ticket-uniqueness.mjs` → `PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates`, `VERDICT: PASS`; `node scripts/gate-ticket-index-order.mjs --quiet` → `TOTALS SCANNED=703 SKIPPED=62 VIOLATIONS=0`, `VERDICT: PASS`; `node scripts/gate-ticket-required-sections.mjs` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=0`, `VERDICT: PASS`; `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` → `1 ticket file(s) scanned (1 gated, 0 pre-rule/grandfathered)`, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=0`, `VERDICT: PASS`; `node scripts/gate-session-stamp-order.mjs` → `2885 stamps across 86 file(s), 0 violation(s)`, `VERDICT: PASS`; `node scripts/gate-session-stamp-future.mjs` → `AHEAD=0 COMPARABLE=2884 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, `VERDICT: PASS`; `node scripts/gate-adr-review-integrity.mjs --staged` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=0 ADVISORY=0`, `VERDICT: PASS`. Disclosed: the staged ADR form scans 0 ADRs and 0 tickets because this amendment stages no ADR and no ADR-bound ticket — the staged form is the applicable one, not proof of corpus-wide ADR hygiene; foreign corpus findings remain reported, never repaired.
- **Foreign paths untouched:** the Cargo.toml mediasoup bump, ADR edits, `apps/web/src/lib/rtc/media-negotiation.ts` debug line, gate-script edits, the untracked WS fixture, session files and infra YAMLs are other lanes' work; none was staged, repaired or swept. Only this ticket file is staged under `Refs: TKT-412`.
- **Line-count clarification (by addition, 2026-11-28):** the `38 added lines / 0 deleted lines` figure above was measured before this verification note itself was appended. The landing commit `4cc74986d641c15ac3efcd08ca99f8aa4ff621ff` records **52 insertions / 0 deletions** on this ticket (`git show --numstat --format='' 4cc74986`); both counts are addition-only and no earlier line was rewritten.

### Plain-text file-sink amendment verification note (2026-11-28, by addition; PM cutter only)

PM cutter record only — no implementation, dispatch, QA, close or push. `Status` stays `open`; AC1–AC37 stay `[x]`/`[ ]` byte-identically (AC1–AC28 `[x]`, AC29–AC37 `[ ]`); AC38 is added unticked (`[ ]`). Every landed requirement, AC box, decision row, Audit row and section above stays byte-identically — this amendment is addition-only on this ticket; no prior line was rewritten or deleted. No session file is edited here; the session stamp gates are run read-only.

- **Verified cause (read-only bytes at amendment HEAD `74817bcafd23f0c1fb285bdb843b90d82d28db81`):** `apps/signal/tmp/signal-debug.log` exists (444818 bytes, gitignored); `LC_ALL=C grep -ac $'\x1b' apps/signal/tmp/signal-debug.log` → **1691**; `\x1b[2m` → **1691**, `\x1b[34m` → **1502**, `\x1b[31m` → **30**; `head -n 3 | cat -v` shows `^[[2m2026-11-28T05:15:17.530849Z^[[0m ^[[32m INFO^[[0m …`. The single `fmt()` layer with the `stdout.and(Arc<File>)` fanout at `main.rs:75-78`, `:85` and `:94` is why the durable file carries console ANSI. Nothing in this amendment edits or stages that log file.
- **AC38 RED at amendment (case absent):** read-only probes at amendment HEAD `74817bcafd` — `test -e apps/signal/tests/rtc_debug_file_sink.rs` → **PRESENT** (the AC35–AC37 fixture, a foreign in-flight lane's file, not staged or modified here); `grep -rcF 'debug_file_has_no_ansi_escapes' apps/signal/src apps/signal/tests` → **0** in every file; `grep -rcF 'DEBUG_FILE_PLAIN_TEXT' apps/signal/src apps/signal/tests` → **0** in every file. With no such case or marker, the pinned cargo command cannot match a fixture and the `grep -cFx … -eq 1` bar fails closed with no marker and no `OK`. This is a fail-closed anchor, not a waiver — no box is ticked and no implementation lane is dispatched by this amendment.
- **Exact AC38 bar (verbatim, capture-then-`grep -cFx`, one decisive `OK`):** `out=$(cd apps/signal && FORCE_COLOR=0 cargo test -p signal --test rtc_debug_file_sink debug_file_has_no_ansi_escapes -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }` then `test "$(grep -cFx -- 'DEBUG_FILE_PLAIN_TEXT=1' <<< "$out")" -eq 1 && echo OK`; marker `DEBUG_FILE_PLAIN_TEXT=1`.
- **AC2/AC13 byte guard still holds (STOP check):** the AC13 operative AWK was executed verbatim against current `apps/signal/src/bin/main.rs` and printed `OK`, exit 0 — `grep -cF '.init()'` → **2** (one per arm), `} else {` present, and `with_target(`/`with_file(`/`with_line_number(` present in both arms. Layer composition via `.with(...)` adds no `.init()` token, so the pinned "exactly one `.init()` per arm" structure survives the two-layer design. If the implementer finds it cannot, the STOP condition in the amendment pin applies and the exact error is recorded here before any code change is attempted.
- **Unchanged surface:** AC1–AC37 and every prior Verification/Audit byte stand untouched. The DEBUG=1 gate (`main.rs:37-38`), DEBUG=0 silence, prod + DEBUG=1 FATAL before any listener/subscriber (`main.rs:43-46`), the stdout console format (ANSI) and JSON format, the fixed path `tmp/signal-debug.log`, append-or-create custody, the six `_FAILED` indicators, the AC14 signature needle, AC28's function-scoped body guard, all WS entry/clientmessage tokens, the R8/R5a/R23 `RedactedRoomError` exception, all handler acks, `warn!` and `error: e.to_string()` lines are unchanged. No new env name, no new dependency, no venue, service, credential or port-forward.
- **Gates executed with this ticket staged (all exit 0):** `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=308  PLACEHOLDER=1  UNDATED=1`, `VERDICT: PASS`; `node scripts/gate-ticket-uniqueness.mjs` → `PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates`, `VERDICT: PASS`; `node scripts/gate-ticket-index-order.mjs --quiet` → `TOTALS SCANNED=703 SKIPPED=62 VIOLATIONS=0`, `VERDICT: PASS`; `node scripts/gate-ticket-required-sections.mjs` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=0`, `VERDICT: PASS`; `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` → `1 ticket file(s) scanned (1 gated, 0 pre-rule/grandfathered)`, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=0`, `VERDICT: PASS`; `node scripts/gate-session-stamp-order.mjs` → `2885 stamps across 86 file(s), 0 violation(s)`, `VERDICT: PASS`; `node scripts/gate-session-stamp-future.mjs` → `AHEAD=0 COMPARABLE=2884 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, `VERDICT: PASS`; `node scripts/gate-adr-review-integrity.mjs --staged` → `REGRESSION=0 HISTORICAL-DISCLOSED=0 ADVISORY=0`, `VERDICT: PASS`. Disclosed: the staged ADR form scans **0** ADRs and **0** tickets because this amendment stages no ADR and no ADR-bound ticket — the staged form is applicable, not proof of corpus-wide ADR hygiene; foreign corpus findings remain reported, never repaired.
- **Foreign paths untouched:** the Cargo.toml mediasoup bump, ADR edits, `apps/web/src/lib/rtc/media-negotiation.ts` debug line, gate-script edits, the AC35–AC37 fixture file, the gitignored `apps/signal/tmp/signal-debug.log`, session files and infra YAMLs are other lanes' work; none was staged, repaired or swept. Only this ticket file is staged under `Refs: TKT-412`.

### WS handler + plain-text file-sink implementation verification (2026-11-28, by addition; implementer)

Implementer evidence for the WS-handler slice and the plain-text file-sink slice. `Status` stays `open`; this pass files no close verdict and no code-review grade. AC1–AC28 stay `[x]` byte-identically; AC29–AC38 are ticked on their own bars below — **38/38 ticked**. The CLOSE STOP LINE in `## Prerequisites` remains UNRESOLVED (no `root_cause` line from a real join has been supplied), so no closer may flip `done` on the strength of these bars.

**New code commit (this slice):** `bd1964d22558de8da8679605d24de5fd186de3bc` (short `bd1964d225`) — `fix(signal): write plain-text DEBUG file via separate fmt layer`; `git show -s --format='%B'` verifies the exact footer `Refs: TKT-412`. Two-path file list (`git show --name-status --format=''`):

- `apps/signal/src/bin/main.rs` — the `BoxMakeWriter`/`std::io::stdout.and(Arc<File>)` single-layer fanout is replaced by two layers composed into the SAME subscriber per arm: a console `fmt` layer on `std::io::stdout` keeping today's formatting (ANSI in the console arm, `.json()` in the JSON arm) and a file `fmt` layer on the already-open `Arc<File>` with `.with_ansi(false)`. Both arms keep `with_target(true).with_file(true).with_line_number(true)` and exactly one `.init()`; no second subscriber, no new dependency/env/path.
- `apps/signal/tests/rtc_debug_file_sink.rs` — new top-level case `debug_file_has_no_ansi_escapes` (prints `DEBUG_FILE_PLAIN_TEXT=1` after all assertions); the three prior cases are byte-identical.

**Prior landing commits verified by `git show -s --format='%B'` to carry the exact footer `Refs: TKT-412`:**

- `fd800e9cad25f089077314a6a572b3483e0e420b` (short `fd800e9ca`) — `feat(signal): log WS handler stages and per-action raw causes`. File list: `apps/signal/src/rtc/signaling/endpoint.rs` (entry/`_FAILED` tokens and per-action `clientmessage` raw-cause pairs), `apps/signal/tests/rtc_ws_event_logging.rs` (new hermetic fixture).
- `45f00eea1c7fa7af345011f2ea2fd25525acd44d` (short `45f00eea1`) — `test(signal): use distinct RTP mids in WS logging fixture`. File list: `apps/signal/tests/rtc_ws_event_logging.rs` only.
- `74817bcafd23f0c1fb285bdb843b90d82d28db81` (short `74817bcaf`) — `feat(signal): tee DEBUG diagnostics to dev-only file sink`. File list: `apps/signal/src/bin/main.rs`, `apps/signal/tests/rtc_debug_file_sink.rs` (new hermetic fixture).

**AC29–AC38 — all ten bars executed verbatim, capture-then-`grep -cFx`, one decisive `OK` each, `FORCE_COLOR=0`, `--nocapture`, no bare piped grep and no `✓` dependency.** Every case reported `running 1 test` / `test <case> ... ok` / `test result: ok. 1 passed; 0 failed; 0 ignored; 0 measured; N filtered out`, one exact-line marker (`MARKER_COUNT=1`) and `EXIT=0`:

| AC | Fixture | Case | Marker | Bar |
| --- | --- | --- | --- | --- |
| AC29 | `rtc_ws_event_logging` | `ws_join_handler_entry_is_logged` | `WS_EVENT_JOIN_RECEIVED=1` | `OK`, exit 0 |
| AC30 | `rtc_ws_event_logging` | `ws_media_handler_entries_are_logged` | `WS_EVENT_MEDIA_ENTRIES_OK=1` | `OK`, exit 0 |
| AC31 | `rtc_ws_event_logging` | `ws_stub_handler_entries_are_logged` | `WS_EVENT_STUB_ENTRIES_OK=1` | `OK`, exit 0 |
| AC32 | `rtc_ws_event_logging` | `ws_leave_and_disconnect_entries_are_logged` | `WS_EVENT_TEARDOWN_ENTRIES_OK=1` | `OK`, exit 0 |
| AC33 | `rtc_ws_event_logging` | `ws_handler_failure_logs_raw_cause` | `WS_EVENT_FAILURE_CAUSE_OK=1` | `OK`, exit 0 |
| AC34 | `rtc_ws_event_logging` | `ws_clientmessage_actions_are_logged` | `WS_CLIENTMESSAGE_ACTIONS_OK=1` | `OK`, exit 0 |
| AC35 | `rtc_debug_file_sink` | `debug_file_has_root_cause` | `DEBUG_FILE_HAS_ROOT_CAUSE=1` | `OK`, exit 0 |
| AC36 | `rtc_debug_file_sink` | `debug_off_creates_no_file` | `DEBUG_FILE_OFF_NO_WRITE=1` | `OK`, exit 0 |
| AC37 | `rtc_debug_file_sink` | `debug_file_has_no_secrets` | `DEBUG_FILE_NO_SECRETS=1` | `OK`, exit 0 |
| AC38 | `rtc_debug_file_sink` | `debug_file_has_no_ansi_escapes` | `DEBUG_FILE_PLAIN_TEXT=1` | `OK`, exit 0 |

All ten markers observed exactly once: `WS_EVENT_JOIN_RECEIVED=1`, `WS_EVENT_MEDIA_ENTRIES_OK=1`, `WS_EVENT_STUB_ENTRIES_OK=1`, `WS_EVENT_TEARDOWN_ENTRIES_OK=1`, `WS_EVENT_FAILURE_CAUSE_OK=1`, `WS_CLIENTMESSAGE_ACTIONS_OK=1`, `DEBUG_FILE_HAS_ROOT_CAUSE=1`, `DEBUG_FILE_OFF_NO_WRITE=1`, `DEBUG_FILE_NO_SECRETS=1`, `DEBUG_FILE_PLAIN_TEXT=1`. AC33's marker is the user's exact pin; `FAIL` occurs only inside `FAILURE` (disclosed convention exception in the WS amendment note).

**AC38 bar — verbatim output:**

```
===== AC38 bar (verbatim) =====
running 1 test
DEBUG_FILE_PLAIN_TEXT=1
test debug_file_has_no_ansi_escapes ... ok
test result: ok. 1 passed; 0 failed; 0 ignored; 0 measured; 3 filtered out; finished in 0.40s
MARKER_LINE=DEBUG_FILE_PLAIN_TEXT=1
MARKER_COUNT=1
OK
EXIT=0
```

**Aggregate hermetic suites:** `cargo test -p signal --test rtc_ws_event_logging -- --nocapture` → `running 6 tests` / `test result: ok. 6 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out`; all six WS markers observed. `cargo test -p signal --test rtc_debug_file_sink -- --nocapture` → `running 4 tests` / `test result: ok. 4 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out`; all four file-sink markers (`DEBUG_FILE_OFF_NO_WRITE=1`, `DEBUG_FILE_HAS_ROOT_CAUSE=1`, `DEBUG_FILE_PLAIN_TEXT=1`, `DEBUG_FILE_NO_SECRETS=1`) observed. Nothing skipped, renamed or downloaded; no venue, service, credential or port-forward.

**Field-boundary and no-ANSI proof:** the WS fixture's `assert_entry` checks each handler-entry record carries only the event token (no room/peer id, alias, ticket, bearer, claim, secret, transport id, RTP parameter or PII), `assert_failure_pair` checks the `_FAILED` token plus an ERROR `debug_cause` with the exact raw cause, non-empty `stack` and site `ws_*`, and `assert_no_sensitive` checks nine adversarial sentinel classes are absent. The file-sink fixture asserts the disclosed `RedactedRoomError` `peer_not_in_room: <redacted>/<redacted>` string survives and eight sentinel classes are absent (AC37), and AC38 reads the scoped file's raw bytes and asserts zero `0x1b` bytes, zero `\x1b[2m`/`\x1b[34m`/`\x1b[31m` sequences and zero bare `[2m`/`[34m`/`[31m` sequences while the plain-text `root_cause=LIVE_SESSION_ROOT_CAUSE` marker remains present. In production `main.rs`, the file layer is the only one with `.with_ansi(false)`; the console JSON/ANSI formatting is untouched. The `DEBUG == "1"` gate, `DEBUG=0` silence, prod + `DEBUG=1` FATAL before any open/listener/subscriber, and every R8/R5a/R23 redaction rule stay byte-identical.

**Static guards re-run after the code commit:** AC2/AC13 if/else AWK guard → `OK`, exit 0 (`grep -cF '.init()'` → **2**, `} else {` present, `with_target(`/`with_file(`/`with_line_number(` in both arms); AC28 function-scoped `debug_cause` body guard → `OK`, exit 0; AC11 scoped no-new-dependency guard → `OK`, exit 0. No STOP condition was reached: the two-layer composition is expressible with the enabled `tracing-subscriber` features, keeps exactly one `.init()` per arm, and needs no new dependency.

**Gates:** `cargo fmt --check -p signal` exit 0; `cargo check -p signal --tests` exit 0; scoped `cargo clippy -p signal --all-targets` exit 0 with exactly the two recorded pre-existing foreign findings (`apps/signal/src/rtc/signaling/auth.rs:167` `manual_contains`; `apps/signal/tests/rtc_presence_bridge.rs:312-313` `doc_lazy_continuation`), carried forward not repaired; `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`, exit 0; `node scripts/gate-done-ac-ticked.mjs --quiet` → `REGRESSION=0`, `VERDICT: PASS`; `node scripts/gate-audit-placeholder.mjs --quiet` → `REGRESSION=0`, `VERDICT: PASS`; `node scripts/gate-ticket-uniqueness.mjs` → `PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates`, `VERDICT: PASS`; `node scripts/gate-ticket-index-order.mjs --quiet` → `SCANNED=703 SKIPPED=62 VIOLATIONS=0`, `VERDICT: PASS`. All were re-run after both commits.

**Disclosures (nothing repaired):** the foreign `apps/signal/Cargo.toml` mediasoup `=0.28.1` → `=0.33.1` bump, ADR edits, the `apps/web/src/lib/rtc/media-negotiation.ts` debug line, gate-script edits, Tiltfile, `ports.md`, session files, infra YAMLs and the gitignored `apps/signal/tmp/signal-debug.log` are other lanes' work and were left untouched and unstaged; the three code commits above plus this ticket are the only paths landed under `Refs: TKT-412` by this pass. No code-review grade is filed — this is an implementer row, not an independent `-lead` review; `Status` remains `open`.

### Testing-gate verification — WS handler + file-sink slices and AC29–AC38 (2026-11-28, by addition)

Verifier `backend-testing`; verdict HEAD `250415c26d4e9b96113d17f79d43ec724b197838`. Delivered slices `fd800e9cad25f089077314a6a572b3483e0e420b`, `45f00eea1c7fa7af345011f2ea2fd25525acd44d`, `74817bcafd23f0c1fb285bdb843b90d82d28db81`, `bd1964d22558de8da8679605d24de5fd186de3bc` — each verified by `git show -s --format='%B'` to carry the exact footer `Refs: TKT-412`, as does the evidence HEAD `250415c26`. This gate changes no code, stages no foreign path, files no code-review grade, and leaves `Status: open`, all 38 ticked AC boxes, and the CLOSE STOP LINE untouched/unresolved. Every row below was executed verbatim at the verdict HEAD; for the AC bars both streams were captured before the exact-line count (`grep -cFx`) with `FORCE_COLOR=0` and `--nocapture`, one exact-line marker and one decisive `OK` per bar — no bare piped grep and no `✓` dependency.

**Verification rows:**

| Row | Evidence run verbatim | Observed outcome | Exit |
| --- | --- | --- | --- |
| WFS1 | `cd apps/signal && cargo test -p signal --test rtc_ws_event_logging -- --nocapture` | `running 6 tests` → `test result: ok. 6 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out`; all six markers observed (`WS_EVENT_JOIN_RECEIVED=1`, `WS_EVENT_MEDIA_ENTRIES_OK=1`, `WS_EVENT_STUB_ENTRIES_OK=1`, `WS_EVENT_TEARDOWN_ENTRIES_OK=1`, `WS_EVENT_FAILURE_CAUSE_OK=1`, `WS_CLIENTMESSAGE_ACTIONS_OK=1`) | 0 |
| WFS2 | `cd apps/signal && cargo test -p signal --test rtc_debug_file_sink -- --nocapture` | `running 4 tests` → `test result: ok. 4 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out`; all four markers observed (`DEBUG_FILE_HAS_ROOT_CAUSE=1`, `DEBUG_FILE_OFF_NO_WRITE=1`, `DEBUG_FILE_NO_SECRETS=1`, `DEBUG_FILE_PLAIN_TEXT=1`, including the plain-text case) | 0 |
| WFS3 | `cd apps/signal && cargo test -p signal --test rtc_live_session_indicators -- --nocapture` | `running 10 tests` → `test result: ok. 10 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out`; all ten markers observed | 0 |
| WFS4 | `cd apps/signal && cargo test -p signal --test rtc_signal_debug_logging -- --nocapture` | `running 8 tests` → `test result: ok. 8 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out`; all eight markers observed | 0 |
| WFS5 | AC29–AC38 ten bars, verbatim capture-then-`grep -cFx` form, one decisive `OK` each | each bar `OK`; `AC29_EXIT` through `AC38_EXIT` all `0` (10/10 exit 0 with its exact-line marker counted once) | 0 (×10) |
| WFS6 | AC1–AC28 regression spot-check: 18 fixture bars (AC1, AC3–AC9, AC17–AC24, AC26, AC27) plus static bars AC11-scoped, AC13, AC14, AC15, AC16, AC25, AC28 | every operative bar `OK`, exit 0; the three superseded landed bars (AC2 before/after awk, AC10 byte bar, AC11 whole-file byte bar) RED only from the known foreign edits and if/else structure, disclosed below | 0 (×25 operative) |
| WFS7 | AC38 source confirmation (read-only) in `apps/signal/tests/rtc_debug_file_sink.rs:234-274` | asserts zero `0x1b` bytes, zero `\x1b[2m`/`\x1b[34m`/`\x1b[31m` and bare `[2m`/`[34m`/`[31m` sequences, and the plain-text `root_cause` line survives; marker `DEBUG_FILE_PLAIN_TEXT=1` printed after all assertions | n/a |
| WFS8 | `cd apps/signal && cargo fmt --check -p signal` | no output, `FMT_EXIT=0` | 0 |
| WFS9 | `cd apps/signal && cargo check -p signal --tests` | `Finished \`dev\` profile [unoptimized + debuginfo] target(s) in 0.68s` | 0 |
| WFS10 | `cd apps/signal && cargo clippy -p signal --all-targets` | exit 0 with exactly the two recorded pre-existing foreign findings (`auth.rs:167` manual_contains; `rtc_presence_bridge.rs:312-313` doc_lazy_continuation), carried forward not repaired | 0 |
| WFS11 | `node scripts/gate-doc-integrity.mjs --quiet` | `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`; `VERDICT: PASS` | 0 |
| WFS12 | `node scripts/gate-done-ac-ticked.mjs` | `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59`; `VERDICT: PASS` | 0 |
| WFS13 | `node scripts/gate-audit-placeholder.mjs` | `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43`; `VERDICT: PASS` | 0 |
| WFS14 | `node scripts/gate-ticket-uniqueness.mjs` | `PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates`; `VERDICT: PASS` | 0 |
| WFS15 | `node scripts/gate-ticket-index-order.mjs --quiet` | `TOTALS SCANNED=703 SKIPPED=62 VIOLATIONS=0`; `VERDICT: PASS` | 0 |
| WFS16 | `git show -s --format='%B' <sha>` over the four delivered slices and the evidence HEAD | all five print the exact footer `Refs: TKT-412` | 0 |

**WFS1–WFS4 — aggregate suites, verbatim result lines:**

```
WS:    running 6 tests → test result: ok. 6 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.34s → EXIT=0
FILE:  running 4 tests → test result: ok. 4 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.41s → EXIT=0
LIVE:  running 10 tests → test result: ok. 10 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.30s → EXIT=0
DEBUG: running 8 tests → test result: ok. 8 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.35s → EXIT=0
```

**WFS5 — AC29–AC38 bars, verbatim per-bar result:**

```
AC29 ws_join_handler_entry_is_logged            → WS_EVENT_JOIN_RECEIVED=1        → OK / AC29_EXIT=0
AC30 ws_media_handler_entries_are_logged        → WS_EVENT_MEDIA_ENTRIES_OK=1     → OK / AC30_EXIT=0
AC31 ws_stub_handler_entries_are_logged         → WS_EVENT_STUB_ENTRIES_OK=1      → OK / AC31_EXIT=0
AC32 ws_leave_and_disconnect_entries_are_logged → WS_EVENT_TEARDOWN_ENTRIES_OK=1  → OK / AC32_EXIT=0
AC33 ws_handler_failure_logs_raw_cause          → WS_EVENT_FAILURE_CAUSE_OK=1     → OK / AC33_EXIT=0
AC34 ws_clientmessage_actions_are_logged        → WS_CLIENTMESSAGE_ACTIONS_OK=1   → OK / AC34_EXIT=0
AC35 debug_file_has_root_cause                  → DEBUG_FILE_HAS_ROOT_CAUSE=1     → OK / AC35_EXIT=0
AC36 debug_off_creates_no_file                  → DEBUG_FILE_OFF_NO_WRITE=1 + FATAL needle → OK / AC36_EXIT=0
AC37 debug_file_has_no_secrets                  → DEBUG_FILE_NO_SECRETS=1         → OK / AC37_EXIT=0
AC38 debug_file_has_no_ansi_escapes             → DEBUG_FILE_PLAIN_TEXT=1         → OK / AC38_EXIT=0
```

**WFS6 — AC1–AC28 spot-check, verbatim per-bar result:**

```
AC1/AC3-AC9  (8 fixture bars via AC shell form, printf | grep -Fq):
  AC1 CONSOLE_SUB_FILE_LINE_TARGET=1 ... AC9 RUST_LOG_OVERRIDE_AND_FILTER=1 → each OK, EXIT=0
AC17-AC24 + AC26/AC27 (10 fixture bars, FORCE_COLOR=0, grep -cFx count 1):
  LIVE_SESSION_JOIN_ACK_OK=1 ... LIVE_SESSION_NO_ERROR_WHEN_OFF=1 → each OK, EXIT=0
AC11 scoped / AC13 / AC14 / AC25 / AC28 static guards → each OK, EXIT=0
AC15 toolchain (fmt + check) → Finished dev in 0.55s, OK, EXIT=0
AC16 doc-integrity bar → OK, EXIT=0
DISCLOSURE ONLY (not a tick basis, expected RED):
  AC2_LANDED_EXIT=1  — landed before/after awk; source is now if/else with both .init() after 'if is_json'
  AC10_LANDED_EXIT=1 — foreign docs/adr/ADR-022-webrtc-sfu-signaling.md edit (+2 lines)
  AC11_LANDED_EXIT=1 — foreign apps/signal/Cargo.toml mediasoup =0.28.1 → =0.33.1 bump
Every operative AC1–AC28 bar re-run green; no regression found.
```

**WFS10 — scoped clippy, verbatim warning text (exit 0):**

```
warning: using `contains()` instead of `iter().any()` is more efficient
   --> apps/signal/src/rtc/signaling/auth.rs:167:13
    = note: `#[warn(clippy::manual_contains)]` on by default
warning: `signal` (lib) generated 1 warning
warning: doc list item without indentation
   --> apps/signal/tests/rtc_presence_bridge.rs:312:5
warning: doc list item without indentation
   --> apps/signal/tests/rtc_presence_bridge.rs:313:5
    = note: `#[warn(clippy::doc_lazy_continuation)]` on by default
warning: `signal` (test "rtc_presence_bridge") generated 2 warnings
    Finished `dev` profile [unoptimized + debuginfo] target(s) in 1.03s
CLIPPY_EXIT=0
```

Exactly the two recorded pre-existing foreign findings; carried forward, not repaired by this gate.

**WFS11–WFS15 — gates, verbatim summary (all exit 0):**

```
gate-doc-integrity --quiet : TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1 / VERDICT: PASS / EXIT=0
gate-done-ac-ticked        : TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59 / VERDICT: PASS / EXIT=0
gate-audit-placeholder     : TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43 / VERDICT: PASS / EXIT=0
gate-ticket-uniqueness     : PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates / VERDICT: PASS / EXIT=0
gate-ticket-index-order    : TOTALS SCANNED=703 SKIPPED=62 VIOLATIONS=0 / VERDICT: PASS / EXIT=0
```

**Disclosures (nothing repaired):** the CLOSE STOP LINE in `## Prerequisites` remains UNRESOLVED — no `root_cause` line from a real join has been supplied, so this gate does not close, mark done, change `Status`, or file a grade; no live venue, service, credential or port-forward was used — all proof is hermetic. Foreign paths left untouched and unstaged: the `apps/signal/Cargo.toml` mediasoup bump, ADR edits, the `apps/web/src/lib/rtc/media-negotiation.ts` debug line, gate-script edits, the gitignored `apps/signal/tmp/signal-debug.log`, session files and infra YAMLs. The three superseded landed bars (AC2/AC10/AC11) are RED from those foreign files and the if/else structure and are never a tick basis; the operative guards are green. The two pre-existing foreign clippy findings are disclosed, not repaired. No absolute machine-specific repo paths are pasted — only relative paths and verbatim result lines are recorded, per the read-only path-leak convention. Only this ticket file is staged under `Refs: TKT-412`.

### Root-cause identification amendment verification note (2026-11-28, by addition; PM cutter only)

PM cutter record only — no implementation, dispatch, QA, close or push. `Status` stays `open`; AC1–AC38 stay `[x]`/`[ ]` byte-identically (AC1–AC28 `[x]`, AC29–AC38 `[ ]`); AC39–AC40 are added unticked (`[ ]`). Every landed requirement, AC box, decision row, Audit row, Files-touched row and section above stays byte-identical — the staged diff on this ticket is **38 added lines / 0 deleted lines** before this note, all additions. No session file is edited here; the session gates are run read-only.

- **Root cause identified (satisfies the CLOSE STOP LINE's identification half, not the fix half).** At amendment HEAD `2a7c5fc2a46677f15c3fd6c2171f6406ce2f4080`, `apps/signal/tmp/signal-debug.log` (gitignored, read-only) carries the plain-text stage lines `:2470` `WS_EVENT_JOIN_RECEIVED`, `:2471` `WS_EVENT_GET_ROUTER_CAPS_RECEIVED`, `:2488` `LIVE_SESSION_ROOM_LIFECYCLE_OK`, `:2500` `LIVE_SESSION_PRESENCE_PUBLISH_OK`, `:2501` `LIVE_SESSION_PEERS_EMIT_OK`, `:2502` `LIVE_SESSION_JOIN_ACK_OK` at 05:35:03Z and `:2505` `WS_EVENT_DISCONNECT_RECEIVED` at 05:35:18Z (15 s later). `grep -cF root_cause` → **0** (Signal had no failure, hence no root-cause ERROR) and `grep -cF WS_CLIENTMESSAGE_` → **0** (Signal received no connect action). The browser's `ack value:` dump is a complete valid `type:"join"` ack with producer/consumer transports and non-empty `rtp_capabilities`. The cause is in the browser: `apps/web/src/app/session/[roomId]/page.tsx:881` awaits `waitForConnected`, whose loop `:352-368` demands every `RtcTransport.state === 'connected'`; that state changes only in `RtcTransport.handleConnect` (`apps/web/src/lib/rtc/transport.ts:157-175`), driven by the native transport's `connect` event. Real mediasoup-client transports need an explicit `.connect(dtlsParameters)` call and there is NO `.connect(` call in the page (`grep -cF '.connect('` → **0**); the outer 15 s timer at `page.tsx:942` therefore rejects the generic `JoinError`. Hermetic suites stayed green because `DevConnectNativeTransport` auto-fires `connect` via `queueMicrotask` (`media-negotiation.ts:263-273`), masking production. The full row with rejected alternatives is in `## Decision log`; the CLOSE-STOP-LINE UPDATE row records that the fix must still land.
- **AC39 RED at amendment (fixture absent).** The verbatim bar exits **1**: `out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-transport-connect.spec.tsx' --testNamePattern='REAL_TRANSPORT_CONNECT_INITIATED' --runInBand --skip-nx-cache 2>&1)` fails into its `|| { printf '%s\n' "$out"; exit 1; }` arm with `No tests found, exiting with code 1` and `Pattern: session/real-transport-connect.spec.tsx - 0 matches` (634 files checked, 103 test files matched overall); no marker and no `OK`. Fail-closed anchor, not a waiver — no box is ticked and no implementation lane is dispatched by this amendment.
- **AC40 RED at amendment (fixture-existence half absent; byte halves GREEN).** Executed verbatim at amendment HEAD: the session-page seam blob `apps/web/src/app/session/[roomId]/page.tsx:726-851` hashes to `61e990d485f484992827fe51d034e7b83d5076fa` in both `git show HEAD:<path>` and the working tree (GREEN); the `^export ` lines of `apps/web/src/lib/rtc/media-negotiation.ts` hash to `e1884b0d54e5d3bc3355e6c218c340a42c138c77` in both (GREEN, despite the foreign unstaged `console.log('ack value:', value)` line at `:535`); `apps/web/src/lib/rtc/device.ts` is blob `19715e77e74df90b012630bdf4ad4fc80ba8778b` in both (GREEN). `test -f apps/web/src/app/session/real-transport-connect.spec.tsx` fails (ABSENT), so the chained bar exits **1** with no `OK`. No guard half was weakened.
- **Unchanged surface:** AC1–AC38 and every prior Verification/Audit byte stand untouched. The DEBUG=1 gate, DEBUG=0 silence, prod + DEBUG=1 FATAL, all `LIVE_SESSION_*`/`WS_EVENT_*`/`WS_CLIENTMESSAGE_*` tokens, the AC14 signature needle, AC28's function-scoped body guard, the `RedactedRoomError` exception, the fixed `tmp/signal-debug.log` sink and plain-text pin, and every handler ack stay byte-identical. No new env name, no new dependency, no venue, service, credential or port-forward.
- **Implementation pin (recap):** the fix belongs in `apps/web/src/lib/rtc/media-negotiation.ts` `createMediaPlane`, after the native send/recv transports are created at `:357-358` and before `page.tsx:881` awaits `waitForConnected`; pass the ack's `producer_transport.dtls_parameters` / `consumer_transport.dtls_parameters` to explicit `connect` calls on both transports, extending `MediaTransportLike` with an optional `connect` if needed. No fabricated caps, no bypass of `clientmessage`, no new env or dependency, and the dev fixture path stays unchanged.
- **Gates executed with this ticket staged (all exit 0):** `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`; `node scripts/gate-ticket-uniqueness.mjs` → `PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates`; `node scripts/gate-ticket-index-order.mjs --quiet` → `TOTALS SCANNED=703 SKIPPED=62 VIOLATIONS=0`, `VERDICT: PASS`; `node scripts/gate-ticket-required-sections.mjs` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=0`, `VERDICT: PASS`; `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` → `1 ticket file(s) scanned (1 gated, 0 pre-rule/grandfathered)`, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=0`, `VERDICT: PASS`; `node scripts/gate-session-stamp-order.mjs` → `2885 stamps across 86 file(s), 0 violation(s)`, PASS; `node scripts/gate-session-stamp-future.mjs` → `AHEAD=0 COMPARABLE=2884 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, PASS; `node scripts/gate-session-filename.mjs` → `REGRESSION=0 EXEMPT=2 CHECKED=87`, PASS; `node scripts/gate-adr-review-integrity.mjs --staged` → `REGRESSION=0 HISTORICAL-DISCLOSED=0 ADVISORY=0`, PASS. Disclosed: the staged ADR form scans 0 ADRs and 0 tickets because this amendment stages no ADR and no ADR-bound ticket — it is the applicable form, not proof of corpus-wide ADR hygiene; foreign corpus findings remain reported, never repaired.
- **Foreign paths untouched:** the unstaged `apps/web/src/lib/rtc/media-negotiation.ts` `console.log('ack value:', value)` line, the Cargo.toml mediasoup bump, ADR edits, gate-script edits, session files, the gitignored `apps/signal/tmp/signal-debug.log` and infra YAMLs are other lanes' work; none was staged, repaired or swept. Only this ticket file is staged under `Refs: TKT-412`.
- **Tick-census correction (2026-11-28, by addition; the preceding note is retained byte-identically).** The preceding note's parenthetical claiming AC29–AC38 are `[ ]` is inaccurate: the landed census at this amendment is **38 `[x]` boxes (AC1–AC28 and AC29–AC38) and 2 unticked boxes (AC39, AC40)**. This amendment changed no AC box — all 38 prior boxes remain exactly as landed; the line records the census only.

### Corrected root-cause mechanism and supersession amendment verification note (2026-11-28, by addition; PM cutter only)

PM cutter record only — no implementation, dispatch, QA, close or push. `Status` stays `open`; AC1–AC40 stay byte-identically (38 `[x]` boxes AC1–AC38 and 2 unticked boxes AC39/AC40); AC41 and AC42 are added unticked (`[ ]`). Every landed requirement, AC box, decision row, Audit row, Files-touched row and section above stays byte-identically — every byte in this subsection is an addition. No session file is edited here; the session gates are run read-only.

- **Correction recorded, not a rewrite.** The `d35de07c3` root-cause row's fix direction ("an explicit `.connect()` call is missing") is INCOMPLETE/WRONG and is superseded by the new decision rows above while remaining byte-identical. Read-only byte evidence at HEAD `32863ba68dcb0af0471a57fd08206d6b46a69604`: `mediasoup-client@3.24.5` `Transport.d.ts:110` `connect` EVENT, `:209` `connectionState` getter, `:230` `restartIce`, no `connect(...)` signature; `page.tsx` has no produce/consume call but awaits `waitForConnected` at `:881` before the in-call path; `waitForConnected`'s loop `:352-368` requires `state === 'connected'`, which changes only in `RtcTransport.handleConnect` (`transport.ts:157-175`) on the native `connect` event; the 15 s timer at `page.tsx:942` rejects `JoinError`; the dev fixture masked this via `queueMicrotask` (`media-negotiation.ts:263-273`). The AC39 implementer's `connectFromJoinAck` (`media-negotiation.ts:333-345`, `:404`/`:408`) is a NO-OP with the installed client because `typeof connect !== 'function'` returns early — recorded honestly; it is not a fix.
- **AC41 RED at amendment (case absent).** `grep -cF 'REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK' apps/web/src/app/session/real-transport-connect.spec.tsx` → **0** (the file exists with only AC39's `REAL_TRANSPORT_CONNECT_INITIATED` case at `:227`/`:270`). The pinned `bunx nx test @csprng/web --testPathPatterns='session/real-transport-connect.spec.tsx' --testNamePattern='REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK' …` therefore matches no case, prints no marker and no `OK`, and the `|| { … exit 1; }` arm plus the marker-count check fail closed. Fail-closed anchor, not a waiver — no box is ticked and no implementation lane is dispatched by this amendment.
- **AC42 RED at amendment (no-connect-invocation half fails; byte halves GREEN).** Re-verified at amendment HEAD with identical values to AC40: `page.tsx:726-851` → `61e990d485f484992827fe51d034e7b83d5076fa`; `media-negotiation.ts` `^export ` lines → `e1884b0d54e5d3bc3355e6c218c340a42c138c77`; `device.ts` blob → `19715e77e74df90b012630bdf4ad4fc80ba8778b`. But `grep -cF 'connect.call(' apps/web/src/lib/rtc/media-negotiation.ts` → **1** (the AC39 no-op helper at `:339`), so `test … -eq 0` fails and the bar exits 1 with no `OK`; `grep -cF '.connect('` → **0** alone would be vacuous against the landed `connect.call(` spelling, which is why AC42 checks both tokens. No guard half was weakened. Fail-closed anchor, not a waiver.
- **Unchanged surface:** AC1–AC40 and every prior Verification/Audit byte stand untouched. The DEBUG=1 gate, DEBUG=0 silence, prod + DEBUG=1 FATAL, all `LIVE_SESSION_*`/`WS_EVENT_*`/`WS_CLIENTMESSAGE_*` tokens, the AC14 signature needle, AC28's function-scoped body guard, the `RedactedRoomError` exception, the fixed `tmp/signal-debug.log` sink and plain-text pin, every handler ack, and the TKT-410/410a/410e seam bytes are unchanged. No new env name, no new dependency, no venue, service, credential or port-forward.
- **Foreign paths untouched:** the unstaged `apps/web/src/lib/rtc/media-negotiation.ts` `console.log('ack value:', value)` line, the Cargo.toml mediasoup bump, ADR edits, gate-script edits, session files, the gitignored `apps/signal/tmp/signal-debug.log` and infra YAMLs are other lanes' work; none was staged, repaired or swept. Only this ticket file is staged under `Refs: TKT-412`.
- **Gates executed with this ticket staged (all exit 0):** `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`; `node scripts/gate-ticket-uniqueness.mjs` → `PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates`, `VERDICT: PASS`; `node scripts/gate-ticket-index-order.mjs --quiet` → `TOTALS SCANNED=703 SKIPPED=62 VIOLATIONS=0`, `VERDICT: PASS`; `node scripts/gate-ticket-required-sections.mjs` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=0`, `VERDICT: PASS`; `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` → `1 ticket file(s) scanned (1 gated, 0 pre-rule/grandfathered)`, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=0`, `VERDICT: PASS`; `node scripts/gate-session-stamp-order.mjs` → `2885 stamps across 86 file(s), 0 violation(s)`, PASS; `node scripts/gate-session-stamp-future.mjs` → `AHEAD=0 COMPARABLE=2884 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1`, PASS; `node scripts/gate-session-filename.mjs` → `REGRESSION=0 EXEMPT=2 CHECKED=87`, PASS; `node scripts/gate-adr-review-integrity.mjs --staged` → `REGRESSION=0 HISTORICAL-DISCLOSED=0 ADVISORY=0`, PASS. Disclosed: the staged ADR form scans 0 ADRs and 0 tickets because this amendment stages no ADR and no ADR-bound ticket — it is the applicable form, not proof of corpus-wide ADR hygiene; foreign corpus findings remain reported, never repaired.

### Pre-negotiation connect deadlock fix verification (2026-11-28, by addition; PM cutter record of implementer evidence)

PM cutter record only — no implementation, dispatch, QA, close or push. `Status` stays `open`; AC1–AC38 stay `[x]` byte-identically and AC39/AC40 stay `[ ]` as superseded history. AC41 and AC42 are ticked `[x]` on their own bars below (both reported green by the implementer; this pass records the evidence, it does not re-run the QA gate). Every landed requirement, AC bar, decision row, prior Verification byte, prior Audit row and section above stays byte-identically; every byte in this subsection is an addition.

- **Landing commit:** `90000feb8b8d95f0c92b5965caa218ee8147d8ca` (short `90000feb`) — `fix(web): remove pre-in-call connect gate and no-op DTLS helper`; `git show -s --format='%B' 90000feb` verifies the exact footer `Refs: TKT-412`. Five-path file list (`git show --name-status --format='' 90000feb`), all under `apps/web/`:
  - `src/app/session/[roomId]/page.tsx` — removed the pre-in-call `waitForConnected` gate and made the final marker assertion truthful.
  - `src/lib/rtc/media-negotiation.ts` — removed the no-op `connectFromJoinAck` helper and its two calls.
  - `src/lib/rtc/transport.ts` — removed the optional `connect` from `MediaTransportLike`.
  - `src/app/session/real-media-negotiation.spec.tsx` — reverted the earlier fixture rename.
  - `src/app/session/real-transport-connect.spec.tsx` — rewritten around a mediasoup-client-shaped transport with no `connect()`, driving the tagged `clientmessage` connect actions only at produce/consume.
- **AC41 — verbatim bar (reported green), exit 0 + `OK`:**
  ```
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-transport-connect.spec.tsx' --testNamePattern='REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK=1')" = 1 && echo OK
  ```
  → `Test Suites: 1 passed, 1 total`, `Tests: 1 passed`, marker `    REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK=1` counted exactly once, zero `FAIL`, `OK`, exit 0.
- **AC42 — verbatim bar (reported green), exit 0 + `OK`:**
  ```
  set -e
  head=2a7c5fc2a46677f15c3fd6c2171f6406ce2f4080
  f='apps/web/src/app/session/[roomId]/page.tsx'
  m=apps/web/src/lib/rtc/media-negotiation.ts
  test "$(git show "$head:$f" | sed -n '726,851p' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | git hash-object --stdin)" || exit 1
  test "$(git show "$head:$m" | grep '^export ' | git hash-object --stdin)" = "$(grep '^export ' "$m" | git hash-object --stdin)" || exit 1
  test "$(git rev-parse "$head:apps/web/src/lib/rtc/device.ts")" = "$(git hash-object apps/web/src/lib/rtc/device.ts)" || exit 1
  test "$(grep -cF '.connect(' "$m")" -eq 0 || exit 1
  test "$(grep -cF 'connect.call(' "$m")" -eq 0 || exit 1
  echo OK
  ```
  → `OK`, exit 0. All three byte halves re-verified read-only by this pass against amendment HEAD `2a7c5fc2a46677f15c3fd6c2171f6406ce2f4080`: `page.tsx:726-851` → `61e990d485f484992827fe51d034e7b83d5076fa`, `media-negotiation.ts` `^export ` lines → `e1884b0d54e5d3bc3355e6c218c340a42c138c77`, `device.ts` blob → `19715e77e74df90b012630bdf4ad4fc80ba8778b` — all unchanged. `grep -cF '.connect('` → **0** and `grep -cF 'connect.call('` → **0** on `apps/web/src/lib/rtc/media-negotiation.ts` (both spellings checked, so the literal-only grep cannot be vacuous against the removed `connect.call(` helper).
- **Scoped web suite and static checks (reported green):** `@csprng/web` scoped run → **5 suites / 23 tests green**; `npx tsc --noEmit` exit 0; scoped `npx eslint` on the touched web paths exit 0, no errors.
- **Root cause and fix, recorded with `file:line`:** the installed `mediasoup-client@3.24.5` has no public `connect()` method — `node_modules/mediasoup-client/lib/Transport.d.ts:110` declares `connect` as an EVENT, `:209` the `connectionState` getter, `:230` `restartIce`; there is no `connect(...)` call signature, and the event fires only from produce/consume. The page never called produce/consume, so the pre-in-call `await waitForConnected(...)` gate at `apps/web/src/app/session/[roomId]/page.tsx:881` waited for a state that could never be reached before negotiation, and the 15 s timer rejected with the generic `JoinError`. The fix removes that gate; the false `state === 'connected'` assertion at pre-fix `page.tsx:926-929` is replaced by an honest "media plane came from the verified Join ack" assertion (`media.device.loaded` at landed `:921`, the ack transport-id check at `:932`, `CALLSCREEN_JOIN_WIRED` marker at `:941`); the no-op `connectFromJoinAck` helper is removed from `media-negotiation.ts` (0 grep hits) and the optional `connect` is removed from `MediaTransportLike` in `transport.ts` (only `on('connect', …)` at `:102`). The dev fixture masked the deadlock because `DevConnectNativeTransport` auto-fired `connect` via `queueMicrotask` (`media-negotiation.ts:263-273`, landed `:266`), which is why hermetic suites stayed green while production hung. Tagged `clientmessage` connect actions still flow through the existing `RtcTransport.handleConnect` seam when produce/consume runs later.
- **Foreign debug line left untouched:** `console.log('ack value:', value)` at `apps/web/src/lib/rtc/media-negotiation.ts:535` remains uncommitted (`git status --short -- <path>` reports `M`; `git show HEAD:<path> | grep -cF` → 0) and byte-identical; it was not staged, repaired or swept by this pass.
- **Disclosure:** a pre-existing unrelated failure in `apps/web/src/app/session/room.callscreen.spec.tsx` (stale `/mint` stub) is reported, not repaired. No live venue, service, credential or port-forward was used.
- **CLOSE STOP LINE:** the identification half is MET (root cause recorded above in `## Decision log`) and the fix is now landed and recorded with `file:line`; QA review (an independent non-author `-lead` code review, `A` floor) and the final read-only doc-integrity gate are still required before close. This pass files no close verdict and no code-review grade, and does not flip `Status`.

### Testing-gate verification — TKT-412 web deadlock fix (2026-11-28, by addition)

Verifier `frontend-testing`; verdict HEAD `380a3a98788f32b61d9108b0ec1a068557b5300b` (evidence commit `380a3a98`). Delivered slice `90000feb8b8d95f0c92b5965caa218ee8147d8ca` (`fix(web): remove pre-in-call connect gate and no-op DTLS helper`, footer `Refs: TKT-412`, five web paths). This gate changes no code, files no code-review grade, neither closes nor marks done, and leaves `Status: open`, the 40 ticked AC boxes and the CLOSE STOP LINE untouched. Nothing was repaired, staged or committed except this ticket file. No live venue, service, credential or port-forward was used. The AC42 bar was executed verbatim under `bash`: the harness shell is `zsh`, where the `$head:apps` token expands via zsh's `:a` history modifier; the pinned bar text is unchanged and exits 0 with `OK` under bash, the dialect it was authored and recorded in.

**Verification rows (each executed verbatim at the verdict HEAD):**

| Row | Evidence run verbatim | Observed outcome | Exit |
| --- | --- | --- | --- |
| T412-W1 | AC41 pinned capture-then-grep bar (exact bar in block below) | `Test Suites: 1 passed, 1 total`; `Tests: 1 passed, 1 total`; marker `    REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK=1` counted exactly once; zero `FAIL`; printed `OK` | 0 |
| T412-W2 | AC42 pinned static bar (exact bar in block below, bash) | printed `OK`; `page.tsx:726-851` = `61e990d485f484992827fe51d034e7b83d5076fa`, `media-negotiation.ts` `^export ` lines = `e1884b0d54e5d3bc3355e6c218c340a42c138c77`, `device.ts` blob = `19715e77e74df90b012630bdf4ad4fc80ba8778b`; `.connect(` and `connect.call(` counts both 0 | 0 |
| T412-W3 | `FORCE_COLOR=0 bunx nx test @csprng/web` with five `session/` path patterns, `--runInBand --skip-nx-cache` (exact command in block below) | `Test Suites: 5 passed, 5 total`; `Tests: 23 passed, 23 total`; `Snapshots: 0 total`; marker re-checked in the isolated real-transport-connect run: exact-line count 1 | 0 |
| T412-W4 | `FORCE_COLOR=0 bunx nx test @csprng/web` on `session/room.callscreen.spec.tsx` (out-of-scope disclosure only) | `FAIL @csprng/web src/app/session/room.callscreen.spec.tsx`; `Test Suites: 1 failed, 1 total`; `Tests: 1 failed, 3 passed, 4 total`; `expect(received).toBe(expected)` at `room.callscreen.spec.tsx:356`, expected `"ticket-stub-1"`, received `undefined` (stale `/mint` stub); pre-existing, unrelated, not repaired | 1 (disclosed) |
| T412-W5 | `bunx tsc --noEmit -p apps/web/tsconfig.json` | no output; type-clean | 0 |
| T412-W6 | `bunx eslint` on the five touched paths | only the pre-existing `ESLintIgnoreWarning` about `.eslintignore`; zero errors and zero warnings in the touched paths; lint-clean. `@typescript-eslint/no-deprecated` is `'error'` at `eslint.config.mjs:53`; its `'off'` block at `:79` names only two unrelated spec files | 0 |
| T412-W7 | `git show -s --format='%B'` and `git show --stat --format=''` on `90000feb8b8d95f0c92b5965caa218ee8147d8ca` | exact footer `Refs: TKT-412`; all five paths committed (`page.tsx`, `media-negotiation.ts`, `transport.ts`, `real-media-negotiation.spec.tsx`, `real-transport-connect.spec.tsx`; 229 insertions, 171 deletions) | 0 |
| T412-W8 | `node scripts/gate-doc-integrity.mjs --quiet` | `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=308  PLACEHOLDER=1  UNDATED=1`; `VERDICT: PASS` | 0 |
| T412-W9 | `node scripts/gate-done-ac-ticked.mjs` | `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59`; `VERDICT: PASS` | 0 |
| T412-W10 | `node scripts/gate-audit-placeholder.mjs` | `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43`; `VERDICT: PASS` | 0 |
| T412-W11 | `node scripts/gate-ticket-uniqueness.mjs` | `PASS — 703 ticket files, 403 unique numeric IDs, 0 duplicates`; `VERDICT: PASS` | 0 |
| T412-W12 | `node scripts/gate-ticket-index-order.mjs --quiet` | `TOTALS SCANNED=703 SKIPPED=62 VIOLATIONS=0`; `VERDICT: PASS` | 0 |

**Verbatim AC bars and suite command:**

```
AC41 (pinned bar, verbatim):
  out=$(FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/real-transport-connect.spec.tsx' --testNamePattern='REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK' --runInBand --skip-nx-cache 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'Test Suites: 1 passed, 1 total' && printf '%s\n' "$out" | grep -Eq -- 'Tests:.*1 passed' && test "$(printf '%s\n' "$out" | grep -cF -- 'FAIL')" = 0 && test "$(printf '%s\n' "$out" | grep -cFx -- '    REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK=1')" = 1 && echo OK
  → Test Suites: 1 passed, 1 total / Tests: 1 passed, 1 total / marker count 1 / zero FAIL / OK / exit 0

AC42 (pinned bar, verbatim, executed under bash):
  set -e
  head=2a7c5fc2a46677f15c3fd6c2171f6406ce2f4080
  f='apps/web/src/app/session/[roomId]/page.tsx'
  m=apps/web/src/lib/rtc/media-negotiation.ts
  test "$(git show "$head:$f" | sed -n '726,851p' | git hash-object --stdin)" = "$(sed -n '726,851p' "$f" | git hash-object --stdin)" || exit 1
  test "$(git show "$head:$m" | grep '^export ' | git hash-object --stdin)" = "$(grep '^export ' "$m" | git hash-object --stdin)" || exit 1
  test "$(git rev-parse "$head:apps/web/src/lib/rtc/device.ts")" = "$(git hash-object apps/web/src/lib/rtc/device.ts)" || exit 1
  test "$(grep -cF '.connect(' "$m")" -eq 0 || exit 1
  test "$(grep -cF 'connect.call(' "$m")" -eq 0 || exit 1
  echo OK
  → OK / exit 0

Scoped five-suite run:
  FORCE_COLOR=0 bunx nx test @csprng/web --testPathPatterns='session/(real-transport-connect|real-media-negotiation|room-connect-error|consumer-carrier|room-peer-discovery).spec.tsx' --runInBand --skip-nx-cache
  → Test Suites: 5 passed, 5 total / Tests: 23 passed, 23 total / exit 0
```

**Precondition disclosure (code review blocked, no grade issued by this lane):** `git status --short -- <the five ticket paths>` is NOT empty — `apps/web/src/lib/rtc/media-negotiation.ts` carries a foreign uncommitted `console.log('ack value:', value)` at `:535`. That line is absent from `HEAD` (`git show HEAD:<path> | grep -cF` → 0) and from the delivered commit `90000feb` (count 0), so it is NOT part of the delivered diff; it was not staged, repaired or swept. The code-review precondition "nothing uncommitted on the ticket paths" therefore fails. The other foreign dirty paths (mediasoup `Cargo.toml` bump, ADR edits, gate-script edits, Tiltfile, infra YAMLs, sessions) were left untouched and unstaged. All proof is hermetic.

### Ack diagnostic removal — code-review precondition cleared (2026-11-28, by addition)

PM cutter record only — no implementation, dispatch, QA review, close or push. `Status` stays `open`; all 40 ticked AC boxes and the 2 unticked boxes stay unchanged; no close verdict is filed and no code-review grade token is added. Every landed decision row, AC, Verification byte and Audit row above is retained byte-identically — this note is append-only.

- **User-directed removal:** the user directed that the uncommitted diagnostic `console.log('ack value:', value)` at `apps/web/src/lib/rtc/media-negotiation.ts:535` be removed. The Supervisor removed it from the working tree; that file is now byte-identical to HEAD `542b6ae535d8364e60ad5d32a2c6c3ae0c114627` and to delivered commit `90000feb8b8d95f0c92b5965caa218ee8147d8ca`. `git status --short -- apps/web/src/lib/rtc/media-negotiation.ts` is empty. The line was never part of a landed commit, so no code commit is required and there is no production diff to attribute here.
- **Precondition cleared:** at this post-removal HEAD, `git status --short -- <all TKT-412 code paths>` is empty — checked over all 16 production and test paths of `## Files touched (TKT-412)` (`apps/signal/src/bin/main.rs`, the six `apps/signal/src/rtc/signaling/` files, the four `apps/signal/tests/` files and the five `apps/web/` files). The QA-stage precondition "nothing uncommitted on the ticket paths" therefore holds. Independent non-author `-lead` A-floor code review and the final read-only doc-integrity gate are still required before close; this note files neither.
- **Supersession by addition:** the testing-gate commit `542b6ae535d8364e60ad5d32a2c6c3ae0c114627` recorded the line as a verdict-HEAD disclosure in the "Precondition disclosure (code review blocked, no grade issued by this lane)" paragraph above and in the `frontend-testing` row of `## Audit`. This note supersedes that disclosure by addition; that paragraph and that row are not rewritten.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-28 | backend-testing | QA gate: `cargo test -p signal --test rtc_signal_debug_logging -- --nocapture` (full evidence at verdict HEAD `aeed2e74bb458d4ca575bee7c0131f44329b6721`) | exit 0; `8 passed; 0 failed` with all eight markers, `71 passed; 0 failed` lib suite, 16/16 operative AC bars green; detailed testing rows below. |
| 2026-11-28 | backend-qa | Static gate: `cargo fmt --check -p signal` + `cargo check -p signal --tests` + scoped `cargo clippy -p signal --all-targets` (verdict HEAD `cfc0c40a3e6320fdfeb4478982912b4a179e3942`) | exit 0; exactly the two pre-existing foreign clippy findings at `auth.rs:167` and `rtc_presence_bridge.rs:312-313`, carried forward not repaired; detailed static row below. |
| 2026-11-28 | backend-lead | Code review (QA stage): REQUESTED-CHANGES at `e6755aa54de967c59843a027edc0357d4f61cd22`, PASS grade A re-file at `023e09c21ea16443f8bbc3be0505c8669ee51ac3` | Seven criteria all A; the PII-in-log C finding cured at all three disposal sites; full per-criterion evidence in the two detailed review rows below. |
| 2026-11-28 | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet` (verdict HEAD `4aa9cf8128f8af1afeee920dbb236e2e025753c3`) | exit 0; REGRESSION=0, HISTORICAL-DISCLOSED=308, PLACEHOLDER=1, UNDATED=1; VERDICT: PASS; detailed final-gate row below. |
| 2026-11-28 | backend-lead | Close verdict — all 16 `Refs: TKT-412` commits (full SHAs): `9a80d16fb43426c5028d701a24e0a0c48d23b423` (superseded sibling cut); `5770e1b4bd5c57b86fab831c4557aa2a165f845e` (cut); `462521c3f4c866978f62f67b37e54ec1bcff22c1` (pre-flight fix); `95c1e2352b24dee13a476d32eb9ba50c63ee8b27` (promote); `8fbbf282f81a119d0d5d46d51588012139f344dc` (session log); `6ed11020c0389798999ea94279f03c2e45f16155` (seams + subscriber); `5efb46cf8331b3d99160a2b02a1b8a0914c1d5ad` (site logging); `0ea8c30f615e7fcc1a13c424206863b87628431a` (fixtures); `490e132ea1707d1f7805b492ca96b7745f48f6e9` (implementer verification); `aeed2e74bb458d4ca575bee7c0131f44329b6721` (testing gate); `cfc0c40a3e6320fdfeb4478982912b4a179e3942` (static gate); `e6755aa54de967c59843a027edc0357d4f61cd22` (review REQUESTED-CHANGES); `166d209b15956add0bed51a1e0d9458f9297cd0c` (redaction fix); `023e09c21ea16443f8bbc3be0505c8669ee51ac3` (review re-file grade A); `33dfdab8eede79c31506a1afde6cde512330ea71` (post-fix note); `4aa9cf8128f8af1afeee920dbb236e2e025753c3` (final doc gate) | Grade A (non-author backend-lead re-file at `023e09c2`, A floor met, seven criteria A). Gates: 8/8 fixtures with all markers, 71/0 lib, 16/16 ACs (AC10/AC12 by supersession), fmt/check green, scoped clippy green with two disclosed foreign findings, doc-integrity `--quiet` REGRESSION=0/PASS, done-ac-ticked REGRESSION=0/PASS, audit-placeholder REGRESSION=0/PASS. Outcome: DEBUG=1 installs the subscriber in console and JSON modes with target/file/line; raw unmasked underlying errors plus std `Backtrace::force_capture()` `stack` at 19 socket/room-lifecycle/JetStream/TURN failure sites; DEBUG=0 silent; prod + DEBUG=1 FATAL before any listener; no ticket/bearer/JWT/secret/cookie in logs with the disclosed `PeerNotInRoom` `<redacted>` exception; no new Cargo dependency. Residuals: foreign mediasoup bump and foreign ADR-022 edit leave the landed AC2/AC10/AC11 whole-file bars RED by supersession (never repaired); two pre-existing foreign clippy findings carried forward; no live venue or service start; no-new-dependency guard scoped rather than whole-file byte identity; session-log coverage owned by the Supervisor. Status open to done, README row mirrored. |
| 2026-11-28 | backend-dev | Implementation — Signal DEBUG raw-cause tier | Implementer evidence in `## Verification`; commits `6ed11020c`, `5efb46cf8`, `0ea8c30f6` (all `Refs: TKT-412`); 16/16 operative ACs ticked, 8/8 fixtures and 71/0 lib green, toolchain and doc gate clean. No grade — implementer row, not an independent `-lead` code review; Status remains `open`. |
| 2026-11-28 | backend-testing | Testing gate — Rust suites and all 16 AC bars | PASS — 8/8 integration fixtures with all eight markers, 71/0 lib, 16/16 operative AC bars green (AC2/AC13 guard, AC14 needle, AC11 scoped guard, AC15 toolchain, AC16 doc gate); doc-integrity, done-ac-ticked, audit-placeholder, uniqueness and index-order all REGRESSION=0 / PASS. AC10/AC12 ticked by supersession; landed bars re-run only as disclosures (RED from foreign ADR-022 edit and foreign mediasoup bump), never as tick basis; two foreign clippy findings disclosed, not repaired; no live venue. No review grade filed — testing lane, not the independent lead review; Status remains `open`. |
| 2026-11-28 | backend-qa | Static gate — Rust toolchain and added-line audit | PASS at verdict HEAD `aeed2e74` — `cargo fmt --check -p signal` exit 0; `cargo check -p signal --tests` exit 0 (Finished dev in 0.41s); scoped `cargo clippy -p signal --all-targets` exit 0 with exactly the two recorded foreign warnings (`auth.rs:167` manual_contains, `rtc_presence_bridge.rs:312-313` doc_lazy_continuation), carried forward not repaired. Added-line audit: if/else subscriber at `main.rs:54-69` with target/file/line in both arms and one `.init()` per arm; exact 3-arg `debug_cause` at `debug_cause.rs:72`, std `Backtrace::force_capture()` at `:76` only after the `:73-75` enabled guard; startup boolean read from DEBUG at `main.rs:35-36` and installed at `:45`; prod+DEBUG FATAL at `:41-44` before any listener/subscriber; 19 distinct site tokens wired additively; raw Display unmasked except the disclosed PeerNotInRoom redaction; zero removed `warn!`/`error: e.to_string()`/`ServerMessage::Error` lines in `5efb46cf8`; no env read added under `rtc/**` (two pre-existing reads at `mod.rs:391` and `jetstream_lifecycle.rs:81` blamed to older commits); no ticket/bearer/JWT/secret/cookie in production log calls; no security-surface change. No new dependency line for tracing-error/anyhow/third-party backtrace (scoped guard OK); foreign mediasoup `=0.28.1` to `=0.33.1` bump disclosed, untouched and unstaged. AC bars re-executed: AC1/AC3-AC9 8/8 fixtures OK, AC2/AC13 guard OK, AC14 needle OK, AC11 scoped OK, AC15 OK, AC16 OK; AC10/AC12 ticked by supersession ledger, landed bars re-run as disclosure only (RED solely from foreign ADR-022 edit and mediasoup bump). Gates: doc-integrity `--quiet` REGRESSION=0/PASS, done-ac-ticked REGRESSION=0/PASS, audit-placeholder REGRESSION=0/PASS, uniqueness 703 files/0 duplicates PASS, index-order VIOLATIONS=0 PASS. No grade filed — static QA lane, not the independent `-lead` code review; Status remains `open`. |
| 2026-11-28 | backend-lead | **Code review (QA stage) — REQUESTED-CHANGES (no pass grade issued; A floor not met)**; verdict HEAD `cfc0c40a`, commits reviewed `6ed11020c`, `5efb46cf8`, `0ea8c30f6` | Seven criteria with executed file:line evidence. **A Quality:** `debug_cause.rs:72-78` is the exact 3-arg seam, `Backtrace::force_capture()` at `:76` runs only after the `:73-75` early return, no invented file/line/target; `main.rs:54-69` if/else installs one subscriber per arm, both arms carry `with_target/with_file/with_line_number`, and `:75-76` fixes the misleading init log; `git show 5efb46cf8` minus-lines contain zero removed `warn!`/`error: e.to_string()`/`ServerMessage::Error` lines (additive-only). **B Pragmatic:** smallest change; only the foreign mediasoup `=0.28.1→=0.33.1` bump is present (disclosed, unstaged). Static QA's AtomicBool observation is **ACCEPTED, not a deduction**: AC14 pins only the signature, `startup_debug_enabled()` preserves the single startup gate, no per-call env read, and the fail-closed default `AtomicBool::new(false)` (`debug_cause.rs:22`); threading a bool through every socket handler would be invasive. **C Secure — FINDING (house-rule F example: PII in a log):** `endpoint.rs:1089` calls `debug_cause("disconnect_disposal", e, debug_enabled)` and `:1136` calls `debug_cause("leave_disposal", &e, debug_enabled)` with the RAW `RoomLifecycleError`; `dispose_peer` at `:1064` can return `PeerNotInRoom{room_id,peer_id}` (documented at `:1037`), whose `Display` at `room_lifecycle.rs:54-56` renders `peer_not_in_room: {room_id}/{peer_id}` unredacted. The disclosed `RedactedRoomError` adapter is applied ONLY at `room_lifecycle.rs:224-228` (site `room_lifecycle_leave`); the AC8 fixture at `tests/rtc_signal_debug_logging.rs:301` wraps the error manually and never drives `handle_leave`/`publish_disconnect_presence`, so it passes while both real sites can emit ids the ticket declares may resolve to participant PII (R8, R5a, Decision log row 2026-11-28). DEBUG-off is silent and prod+DEBUG FATAL fires before any listener/subscriber (`main.rs:41-45`); no ticket/bearer/JWT/tenant/TURN-secret/cookie in log calls; `AuthError::InvalidTicket` reasons (`auth.rs:58-71`, `:237-255`) carry no claim value; no new dependency. **D Production-grade:** hermetic scoped subscriber + in-memory capture is the dev/test mode; no venue by scope — the change owns no datastore and forbids service start, and the only prod-specific behavior is the deterministic pre-listener FATAL verified at `main.rs:41-44`; reasoning stated, accepted. **E Testability:** eight deterministic named fixtures with negative controls (`:252-262`, `:264-330`), but the PII bar proves the wrapper, not the two production call sites (see C). **F Goal & Scope:** console+JSON subscriber, `debug,signal=trace` filter, 19 site tokens, 3-arg signature and unchanged wire/security surface are all delivered; the C finding is an R8 conformance gap. **G Hygiene:** `cargo fmt --check`/`cargo check --tests`/scoped clippy clean at static HEAD `cfc0c40a`; two pre-existing foreign warnings disclosed (`auth.rs:167`, `rtc_presence_bridge.rs:312-313`); two pre-existing env reads under `rtc/**` blamed to `3dfe9c28e` (TKT-207k) and `efcef4071`, none added here; AC10/AC11 landed bars RED only on foreign edits (ADR-022, mediasoup), superseded evidence used. **EXACT REPAIRS:** (1) `endpoint.rs:1089` wrap as `&RedactedRoomError(e)`; (2) `endpoint.rs:1136` wrap as `&RedactedRoomError(&e)`, adding the import of `RedactedRoomError` in that module; (3) extend the hermetic fixture or add a source-level guard so every `debug_cause` site receiving a `RoomLifecycleError` is proven redacted (drive `handle_leave`/`publish_disconnect_presence`, or assert no raw `RoomLifecycleError` reaches `debug_cause`); then re-run test → static → independent re-review before any close. Status, AC boxes and README index left untouched by this review. |
| 2026-11-28 | backend-lead | **Code review (QA stage, re-file) — PASS, grade A**; verdict HEAD `166d209b1`, fix commit reviewed `166d209b1` (full `166d209b15956add0bed51a1e0d9458f9297cd0c`, footer `Refs: TKT-412`), original commits `6ed11020c`, `5efb46cf8`, `0ea8c30f6` | Independent re-read of the current tree, NOT a carry-forward of the `cfc0c40a` REQUESTED-CHANGES verdict. The prior C blocker is cured at all three PII-bearing sites: `endpoint.rs:1089` now `debug_cause("disconnect_disposal", &RedactedRoomError(e), debug_enabled)`, `endpoint.rs:1136` now `debug_cause("leave_disposal", &RedactedRoomError(e), debug_enabled)`, and `room_lifecycle.rs:224-228` retains `&RedactedRoomError(&err)`. The other raw `&e` debug_cause sites are out of the PII path: `join_room_lifecycle` at `:805` receives only `CreateFailed` (`room_lifecycle.rs:150-165` cannot produce `PeerNotInRoom` from `join`), `:1097`/`:1152` carry presence-publish errors, and teardown `:247`/`:384` pass a string literal. The brief's `&RedactedRoomError(&e)` vs implemented `&RedactedRoomError(e)` difference is ACCEPTED, not a defect: `e` is already `&RoomLifecycleError`, the wrapper type and redaction output are identical, and the implemented form avoids a clippy `needless_borrow` warning (zero new warnings). The AC8 fixture now drives the real `handle_leave` and `publish_disconnect_presence` through a `RefusingLifecycle` double and asserts both `cause` values equal `peer_not_in_room: <redacted>/<redacted>`, plus an `include_str!` source pin across all three sites; all six sentinel classes and both PII ids are absent from capture text and every field value. Executed evidence: eight named fixtures each `1 passed; 0 failed` with its marker and the verbatim AC8 bar `OK`; aggregate `8 passed; 0 failed` with all eight markers; `cargo fmt --check -p signal` exit 0; `cargo check -p signal --tests` exit 0 (Finished dev in 0.82s); scoped `cargo clippy -p signal --all-targets` exit 0 with exactly the two recorded pre-existing foreign warnings (`auth.rs:167` manual_contains, `rtc_presence_bridge.rs:312-313` doc_lazy_continuation), both in untouched files; `node scripts/gate-doc-integrity.mjs --quiet` `REGRESSION=0`, `VERDICT: PASS`, exit 0. Seven criteria: A Quality A (minimal additive fix; fmt/check/clippy clean; no removed warn or error lines); B Pragmatic A (smallest repair of the three-site gap, no drive-by or scope creep); C Secure A (all three id-bearing sites redacted, prod fail-closed gate intact, no secrets or PII in logs); D Production-grade A (hermetic no-infra doubles are the exercised dev/test mode, real Loco boot is the prod mode; this change owns no datastore and service start is forbidden by scope, leaving the deterministic pre-listener FATAL as the only prod-specific behavior — reasoning accepted); E Testability A (eight deterministic fixtures with negative controls; AC8 asserts real handler behavior and pins source); F Goal and Scope conformance A (R8 gap closed, no out-of-scope work, no stub, wire and security surface unchanged); G Hygiene and currency A (no deprecated API in touched paths, zero new warnings, doc gate clean). Status, AC boxes and README index untouched by this review. |
| 2026-11-28 | devops-qa | **Doc-integrity gate (FINAL gate, read-only)** — `node scripts/gate-doc-integrity.mjs` and `node scripts/gate-doc-integrity.mjs --quiet` | Both forms exit 0. `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=308  PLACEHOLDER=1  UNDATED=1`; `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` No REGRESSION finding to attribute to any file; the 308 HISTORICAL-DISCLOSED and 1 UNDATED findings are reported only, never rewritten. Status remains `open`; no AC box, decision row, session file or prior Audit row touched. |
| 2026-11-28 | backend-dev | Implementation — Signal live-session stage indicators | Implementer evidence in `## Verification`; slice commit `df40098ad54fa100db32e5cb9e223f80622e5340` (short `df40098ad5`, `Refs: TKT-412`). AC17–AC24 ticked on their own bars and AC25 on its static guard; eight named fixtures 8/0 with all markers, every AC17–AC24 bar exit 0; pure `live_session_stage` with six success tokens and six exact `_FAILED` counterparts, raw cause retained at every failure; toolchain, doc-integrity, done-ac-ticked, audit-placeholder, uniqueness and index-order gates green. No grade — implementer row, not an independent `-lead` code review; `Status` remains `open`. |
| 2026-11-28 | backend-testing | Testing gate — live-session indicator suite and AC17–AC25 | PASS at verdict HEAD `9135daec22bc3a7f27bd65596771d8a00ac961e0` (delivered slice `df40098ad54fa100db32e5cb9e223f80622e5340`, footer `Refs: TKT-412`); aggregate `cargo test -p signal --test rtc_live_session_indicators -- --nocapture` → 8 passed; 0 failed with all eight markers; each of the eight named cases individually 1 passed; 0 failed, one exact-line marker and `OK`, exit 0; AC17–AC24 bars verbatim exit 0 with `OK`, AC25 static guard `OK` exit 0; AC21 drives both leave and disconnect paths, AC22 pairs all six `_FAILED` indicators with raw causes at every failure branch, AC23 silent under DEBUG=0, AC24 nine sentinel classes absent with the disclosed `<redacted>` exception intact; scoped lib suite 71 passed; 0 failed; scoped clippy exit 0 with exactly the two pre-existing foreign findings at `auth.rs:167` and `rtc_presence_bridge.rs:312-313`; doc-integrity `--quiet` REGRESSION=0 PASS, done-ac-ticked REGRESSION=0 PASS, audit-placeholder REGRESSION=0 PASS, uniqueness 0 duplicates PASS, index-order VIOLATIONS=0 PASS. Full verbatim evidence in the testing-gate subsection of `## Verification`. No code-review grade filed — testing lane, not the independent `-lead` review; no Status change, `Status` remains `open`. |
| 2026-11-28 | project-manager | Evidence — ERROR-level root-cause logging | Implementer evidence pasted in `## Verification`; landing commit `2cf9364df171ec8b030ee135fef91387c1d07852` (`Refs: TKT-412`, two paths: `debug_cause.rs`, `rtc_live_session_indicators.rs`). AC26/AC27/AC28 ticked on their own bars (each `OK`, exit 0); all ten hermetic cases `10 passed; 0 failed` with all ten markers; 28/28 ACs ticked. ERROR-level `cause`/`site`/`stack`/`root_cause` field facts, DEBUG=0 silence, function-scoped AC28 guard, prod FATAL and redaction rules all verified; fmt/check/clippy (two disclosed foreign findings), doc-integrity, done-ac-ticked, audit-placeholder, uniqueness and index-order gates green. Stale "DEBUG record" doc comment above `debug_cause` disclosed to the reviewer; foreign Cargo/ADR/media-negotiation/gate-script edits untouched; no live venue. No grade — implementer evidence row, not an independent `-lead` code review; `Status` remains `open`. |
| 2026-11-28 | backend-dev | Implementation — WS handler and plain-text file logging | Implementer evidence in `## Verification`; commits `fd800e9ca`, `45f00eea1`, `74817bcaf` and `bd1964d225` (all footer-verified `Refs: TKT-412`). AC29–AC38 ticked on their own bars (38/38 total); six WS cases plus four file-sink cases green with all ten markers; AC38 reads raw file bytes and proves zero ANSI escapes with the root-cause line intact; AC2/AC13, AC28 and AC11 static guards re-run green; fmt/check/clippy green with two disclosed foreign findings; doc-integrity, done-ac-ticked, audit-placeholder, uniqueness and index-order PASS. No grade — implementer row, not an independent `-lead` code review; `Status` remains `open`; CLOSE STOP LINE unresolved. |
| 2026-11-28 | backend-testing | Testing gate — WS/file slices and AC29–AC38 | PASS at verdict HEAD `250415c26d4e9b96113d17f79d43ec724b197838` (delivered slices `fd800e9ca`, `45f00eea1`, `74817bcaf`, `bd1964d225`, all footer-verified `Refs: TKT-412`); aggregate suites 6/0 WS, 4/0 file sink, 10/0 live indicators, 8/0 signal debug logging with all markers; AC29–AC38 ten verbatim bars each `OK` exit 0; AC1–AC28 spot-check green (18 fixture bars plus AC11-scoped/AC13/AC14/AC15/AC16/AC25/AC28 static bars), three superseded landed bars RED only from disclosed foreign ADR-022/Cargo.toml edits and the if/else structure; AC38 source proves zero `0x1b` bytes and ANSI sequences with the plain-text root-cause line intact; fmt/check green; scoped clippy green with two disclosed foreign findings; doc-integrity `REGRESSION=0`, done-ac-ticked/audit-placeholder/uniqueness/index-order PASS. No grade filed — testing lane, not independent `-lead` review; `Status` stays `open`; CLOSE STOP LINE unresolved (no real-join `root_cause` line supplied); no live venue. |
| 2026-11-28 | project-manager | Evidence — remove pre-negotiation connect deadlock | Implementer evidence pasted in `## Verification`; landing commit `90000feb8b8d95f0c92b5965caa218ee8147d8ca` (`fix(web): remove pre-in-call connect gate and no-op DTLS helper`, footer `Refs: TKT-412`, five web paths: `page.tsx`, `media-negotiation.ts`, `transport.ts`, `real-media-negotiation.spec.tsx`, `real-transport-connect.spec.tsx`). AC41 and AC42 ticked on their own bars, both reported green with exit 0 + `OK`; scoped web suite 5 suites / 23 tests green, tsc/eslint clean; AC42's three byte halves (`61e990d4…`, `e1884b0d…`, `19715e77…`) unchanged and `.connect(` / `connect.call(` counts both 0, re-verified read-only by this pass. Root cause and fix recorded with `file:line`: gate removed at `page.tsx:881`, honest ack-based assertion at pre-fix `:926-929` (landed `:921-936`), no-op helper removed from `media-negotiation.ts`, optional `connect` removed from `transport.ts`, mediasoup-client 3.24.5 has no public `connect()` (`Transport.d.ts:110,209,230`), dev fixture masking via `media-negotiation.ts:263-273`. Foreign `console.log('ack value:', value)` line at `media-negotiation.ts:535` left uncommitted and byte-identical; stale `/mint` stub failure in `room.callscreen.spec.tsx` disclosed, not repaired; no live venue. No grade — implementer evidence row filed by `project-manager`, not an independent `-lead` code review; `Status` remains `open`; CLOSE STOP LINE requires QA review and the final doc-integrity gate before close. |
| 2026-11-28 | frontend-testing | Testing gate — TKT-412 web deadlock fix | PASS at verdict HEAD `380a3a98788f32b61d9108b0ec1a068557b5300b` (delivered slice `90000feb8b8d95f0c92b5965caa218ee8147d8ca`, footer `Refs: TKT-412`, five web paths); AC41 and AC42 verbatim bars each exit 0 with `OK`; scoped web suites 5 / 5 suites and 23 / 23 tests green with `REAL_TRANSPORT_NO_PRECONNECT_DEADLOCK=1` counted once; `tsc --noEmit` and scoped eslint clean; five gates REGRESSION=0 / 0 violations PASS. Precondition disclosure: the foreign uncommitted `console.log('ack value:', value)` at `media-negotiation.ts:535` is NOT part of the delivered diff and blocks the code-review precondition; the stale `/mint` stub failure in `room.callscreen.spec.tsx` is disclosed out of scope; no live venue. No grade filed — testing lane, not an independent `-lead` review; `Status` stays `open`; CLOSE STOP LINE unresolved. |
| 2026-11-28 | project-manager | By-addition ticket record (PM cutter only): ack diagnostic removed from the working tree by the Supervisor; no code commit, zero production diff at HEAD `542b6ae535d8364e60ad5d32a2c6c3ae0c114627` | Record — user-directed removal of ack debug line |

**Fix-pass pin (2026-11-28, by addition; landed rows unchanged).** The code-review row's owner token is a concrete `-lead` role — for this ticket `backend-lead` — never the literal `<team lead>` placeholder. That row is a **CLOSE** gate enforced by `scripts/gate-doc-integrity.mjs` check `L8` for tickets created on/after 2026-10-26; it does not exist as a graded row at `draft` and is NOT a promotion bar. AC12's embedded audit-row bar is superseded for promotion by AC15 and AC16. The `<team lead>` and `<short SHA>` cells above are close-time placeholders, not promotion bars.

## Files touched (TKT-412)

Every file landed under a `Refs: TKT-412` footer, verified against `git log --name-only --format='COMMIT %H %s' --grep='Refs: TKT-412'` (21 commits). One row per file; the Commit cell is the file's first landing under this footer, with later touch commits enumerated in `## Audit`. Short SHAs are 10 characters throughout.

| File | Date | Commit |
| ---- | ---- | ------ |
| apps/signal/src/bin/main.rs | 2026-11-28 | `6ed11020c0` |
| apps/signal/src/rtc/signaling/debug_cause.rs | 2026-11-28 | `6ed11020c0`, `2cf9364df1` |
| apps/signal/src/rtc/signaling/mod.rs | 2026-11-28 | `6ed11020c0` |
| apps/signal/src/rtc/signaling/endpoint.rs | 2026-11-28 | `5efb46cf83` |
| apps/signal/src/rtc/signaling/jetstream_lifecycle.rs | 2026-11-28 | `5efb46cf83` |
| apps/signal/src/rtc/signaling/room_lifecycle.rs | 2026-11-28 | `5efb46cf83` |
| apps/signal/src/rtc/signaling/turn_mint.rs | 2026-11-28 | `5efb46cf83` |
| apps/signal/tests/rtc_signal_debug_logging.rs | 2026-11-28 | `0ea8c30f61` |
| apps/signal/tests/rtc_live_session_indicators.rs | 2026-11-28 | `df40098ad5`, `2cf9364df1` |
| docs/tickets/TKT-412-signal-debug-cause-logging.md | 2026-11-28 | `5770e1b4bd` |
| docs/tickets/README.md | 2026-11-27 | `9a80d16fb4` |
| docs/sessions/2026-11-28.md | 2026-11-28 | `8fbbf282f8` |
| docs/tickets/TKT-412-signal-disconnect-presence.md | 2026-11-27 | `9a80d16fb4` |
| apps/signal/src/bin/main.rs | 2026-11-28 | `74817bcaf`, `bd1964d225` |
| apps/signal/src/rtc/signaling/endpoint.rs | 2026-11-28 | `fd800e9ca` |
| apps/signal/tests/rtc_debug_file_sink.rs | 2026-11-28 | `74817bcaf`, `bd1964d225` |
| apps/signal/tests/rtc_ws_event_logging.rs | 2026-11-28 | `fd800e9ca`, `45f00eea1` |
| apps/web/src/app/session/[roomId]/page.tsx | 2026-11-28 | `90000feb8b` |
| apps/web/src/lib/rtc/media-negotiation.ts | 2026-11-28 | `90000feb8b` |
| apps/web/src/lib/rtc/transport.ts | 2026-11-28 | `90000feb8b` |
| apps/web/src/app/session/real-media-negotiation.spec.tsx | 2026-11-28 | `90000feb8b` |
| apps/web/src/app/session/real-transport-connect.spec.tsx | 2026-11-28 | `90000feb8b` |

**Files-touched by-addition note (2026-11-28):** the four rows above are additions recording the WS-handler and plain-text file-sink landings; every existing row is byte-identical and the first-landing SHAs above remain the first landing for `main.rs` and `endpoint.rs`.

**Files-touched by-addition note — web fix (2026-11-28):** the five `apps/web/` rows above are additions recording the pre-negotiation connect-deadlock fix landed by `90000feb8b8d95f0c92b5965caa218ee8147d8ca` (short `90000feb8b`, footer `Refs: TKT-412`); every pre-existing row is byte-identical and the "21 commits" count in the section preamble is the landed count at the time that preamble was written, not a recount after this addition.

`docs/tickets/TKT-412-signal-disconnect-presence.md` is the superseded sibling cut from `9a80d16fb4`; it is listed because it landed under this footer and `git log --name-only` shows no omission. Files touched by several commits (`debug_cause.rs`, `endpoint.rs`, `rtc_signal_debug_logging.rs`, both ticket docs and the session file) carry only their first landing SHA here; every subsequent SHA is in the `## Audit` close-verdict row.

## Risks / open questions

- The old numeric-412 ticket file is deleted only in the working tree at cut; until that foreign deletion lands, the committed tree transiently carries two numeric-412 files. Escalated to the Supervisor at cut, not repaired here.
- `git diff HEAD --exit-code -- apps/signal/Cargo.toml` in AC11 is a whole-file byte guard: a concurrent lane editing that file would make the bar red without this ticket adding a dependency. Re-run at close and record any foreign change as a disclosure, never repair it.
- **RESOLVED by addition (2026-11-28 fix pass):** the first risk above (old numeric-412 file deleted only in the working tree) is closed by `d024ef19`, which landed the old TKT-412/413/414 deletions. `git ls-tree -r --name-only HEAD docs/tickets/ | grep TKT-412` and the working tree each now resolve to exactly one numeric-412 file; `gate-ticket-uniqueness.mjs` reports 0 duplicates. The prior row is retained as history and no longer blocks.
- **AC11 guard superseded by addition (2026-11-28 fix pass):** the second risk above is real but no longer operative. The scoped "no NEW `tracing-error`/`anyhow`/third-party-backtrace dependency line" guard in AC11 is the promotion bar and is green at cut against the dirty tree; the foreign mediasoup `=0.28.1` → `=0.33.1` bump is disclosed evidence, not a defect to repair. The landed whole-file guard stays as history.
- If a backtrace is not symbolized in the test profile, AC5 needs a recorded limitation rather than a synthesized stack string; the helper must still capture a real `std::backtrace::Backtrace`.
- The two pre-existing foreign clippy findings at `apps/signal/src/rtc/signaling/auth.rs:167` and `apps/signal/tests/rtc_presence_bridge.rs:312-313` are carried forward, not fixed here.
- No live join is reproduced by this ticket: the 15 s `JoinError` is motivation, not an AC. Live proof stays with TKT-207g.
