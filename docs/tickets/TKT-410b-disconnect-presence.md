<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-410b — Abrupt disconnect publishes a closed SessionLeft presence fact

- **Type:** fix
- **Priority:** P1
- **Tags:** backend, security, booking
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-27
- **Linked sessions:** `docs/sessions/2026-11-27.md`
- **Child of:** [TKT-410](TKT-410-live-session-peer-discovery.md) — the parent live-session work. This is a LETTERED CHILD of TKT-410 (like TKT-410a): TKT-410 owns browser join/room membership, `room:peers` discovery, and the authoritative participant operand; this ticket owns ONLY the abrupt-disconnect presence carrier.
- **Adjacent:** [TKT-410a](TKT-410a-real-media-negotiation.md) (real media, child of TKT-410 — no shared scope); [TKT-207ah](TKT-207ah-presence-bridge.md) (the bridge whose R6 exclusion this ticket supersedes by addition); [TKT-407](TKT-407-availability-slots-bearer-forwarding.md) (adjacent bearer-forwarding fix — no shared paths).

## Goal

An abrupt client disconnect publishes exactly one closed `SessionLeft` presence carrier through the existing `PresencePublisher` seam, so Core arms the live-session workflow grace timer and a subsequent same-id rejoin cancels it. The success-only rule is preserved: a refused or no-op disposal publishes nothing, and a publish failure never changes the disposal outcome. The 401 envelope, join-ticket signing, tenant isolation, and the closed four-field carrier payload stay byte-identical. All proof bars are hermetic; no live venue is required.

## Requirements

- **R1 — Ack-less disconnect emit.** `on_disconnect` publishes exactly one `PresenceKind::Leave` carrier on a real disposal, using the existing publisher seam and the same closed four-field payload as the successful `handle_leave` path; no client ack is invented and no second publish is added to `handle_leave`. Supersedes: none (the [TKT-207ah](TKT-207ah-presence-bridge.md) R6 disconnect exclusion is superseded by addition in this ticket's Decision log, never by editing that ticket).
- **R2 — Success-only rule extended, not weakened.** A `PeerNotInRoom` / no-op disposal publishes zero carriers; publish failure is logged and swallowed exactly as on `handle_leave`, with no retry and no lifecycle change. Supersedes: none.
- **R3 — Workflow consequence, unchanged verification.** Core forwards the carrier to the existing `SessionLeft` signal so grace is armed, and a following verified join cancels grace. Core's tenant context check, recorded-job check, byte-exact participant verifier, process-local replay gate, and the closed signal set are unchanged. Supersedes: none.
- **R4 — No leakage.** The carrier stays the closed four-field shape; tenant scope is used for routing only. No participant id, tenant id, claim, or token appears on any browser-visible event or in a log line added by this fix. Supersedes: none.
- **R5 — Security-surface byte identity.** The browser-visible 401 envelope, Core's unauthenticated denial string, join-ticket signing, and `(tenant, room, peer)` binding are unchanged; no new env name, credential, transport, or fourth Temporal signal is introduced. Supersedes: none.

## Background / context

All pins below were read-only verified at cut HEAD `857fde6f8` on 2026-11-27.

> **Correction by addition — Pass-1 stale-pin re-anchor (2026-11-27, current HEAD `0a0ae98d2d23b636ee406f42a1b779f0c002ebb8`).** The cut-HEAD `endpoint.rs` pins above are STALE at current HEAD; no landed sentence is edited. Re-verified with `rg -n` / `nl -ba` at current HEAD, by function name with byte evidence: `on_disconnect` is `apps/signal/src/rtc/signaling/endpoint.rs:746-771` (`:746` = `    socket.on_disconnect(`, `:749` = `dispose_peer(`, `:771` = `    );`); `dispose_peer` is `:1027-1049` (`:1027` = `pub fn dispose_peer(`, `:1040` = `let room = state.room_lifecycle.leave(...)`, `:1049` = `}`); `handle_leave` is `:1054-1102`, its publish is `:1094-1100` (`:1094` = `if let Err(e) = state`, `:1096` = `.publish(PresenceKind::Leave, tenant_id, room_id, peer_id)`, `:1099` = warn), and its `Err` branch is `:1083-1087` (`:1083` = `Err(e) => {`); the join presence publish is `:855` (`.publish(PresenceKind::Join, tenant_id, room_id, peer_id)`); `PeerDisposal` is `:1008-1015` with `pub room: Result<LeaveResult, RoomLifecycleError>` at `:1014`. Cut HEAD `857fde6f8` byte check: `socket.on_disconnect(` was at `:643` and `);` at `:654`; the leave publish was `:977-979` inside the `:973-983` paragraph. The single emit goes in the `on_disconnect` caller gated on `PeerDisposal.room.is_ok()`, NOT inside `dispose_peer`, so a real `leave` cannot double-publish. This note supersedes the stale cut-HEAD line numbers by addition only.

- `apps/signal/src/rtc/signaling/endpoint.rs:643-654`: `on_disconnect` calls the same `dispose_peer` as `leave` but publishes no presence fact.
  - SUPERSEDED BY ADDITION (2026-11-27): at current HEAD `0a0ae98d2` the same `on_disconnect` closure is `endpoint.rs:746-771`; the cut-HEAD `:643-654` pin is stale. Byte evidence: `:746` = `socket.on_disconnect(`, `:771` = `);`. Behavior is unchanged: the close still publishes no presence fact today.
- `apps/signal/src/rtc/signaling/endpoint.rs:973-983`: `handle_leave` publishes `PresenceKind::Leave` only inside its `Ok(LeaveResult::…)` branch; the `Err(PeerNotInRoom)` branch at `:943-945` emits nothing.
  - SUPERSEDED BY ADDITION (2026-11-27): at current HEAD `0a0ae98d2` `handle_leave` is `endpoint.rs:1054-1102` and its `PresenceKind::Leave` publish is `:1094-1100` (`:1096` = `.publish(PresenceKind::Leave, tenant_id, room_id, peer_id)`); the early `Err` return is `:1083-1087` (`:1083` = `Err(e) => {`, `:1084` = `return ServerMessage::Error {`). The old `:973-983` / `:943-945` pins are cut-HEAD numbers and are not current; the success-only rule itself is unchanged.
- [TKT-207ah](TKT-207ah-presence-bridge.md) R6 (`:1030`) explicitly excluded `on_disconnect` and disclosed the consequence; Risks R6/R8 recorded that an abrupt disconnect never arms workflow grace and that a same-id rejoin is then suppressed by Core's process-local presence gate.
- `apps/core/internal/server/live_session_trigger.go:554-577`: `presenceGateAccepts` admits a `SessionLeft` only for a recorded join and a join only for an unseen key; with no leave committed, the key stays present and the rejoin is refused.
- `apps/signal/src/rtc/signaling/endpoint.rs:737-738` and `:978-979` show the existing publisher call sites; `apps/signal/src/rtc/signaling/mod.rs:114-221` owns the `PresencePublisher` seam and closed carrier builder.
  - SUPERSEDED BY ADDITION (2026-11-27): at current HEAD `0a0ae98d2` the call sites are `endpoint.rs:853-859` (join, `.publish(PresenceKind::Join, ...)` at `:855`) and `endpoint.rs:1094-1100` (leave, `.publish(PresenceKind::Leave, ...)` at `:1096`); the cut pins `:737-738` / `:978-979` are stale. The `mod.rs` references still resolve: `PresencePublisher` trait `:212-220`, `build_presence_carrier` `:153-179`, four-field JSON payload `:160-165`.
- The sibling [TKT-410](TKT-410-live-session-peer-discovery.md) makes the browser actually emit `join`; this ticket does not touch that reachability work. The media leg stays with [TKT-410a](TKT-410a-real-media-negotiation.md).

## Scope

- In scope:
  - Signal: one emit call on the `on_disconnect` disposal success path only, using the existing `PresencePublisher` and closed carrier builder; no new enum variant, no new field.
  - Core: hermetic fixtures proving grace arming from the carrier and cancellation on rejoin; production code is read-only consumed.
  - Hermetic Rust and Go fixtures named in `## Implementation details`, plus this ticket's Decision log and index row.
- Out of scope / non-goals:
  - Editing [TKT-207ah](TKT-207ah-presence-bridge.md), its ACs, or its landed AC14 publish points; the supersession is by addition here only.
  - The 401 envelope, join-ticket signing, tenant isolation, Core verifier, workflow state machine, JetStream subject/headers, process-local replay gate, ADR acceptance, schema, migrations, proto, and service restarts — all byte-identical.
  - Live venue runs, Tilt/K8s, port-forwards, credentials, NATS, and any test requiring a running pod.
  - Browser join emit, `room:peers`, provider/consumer tiles (owned by [TKT-410](TKT-410-live-session-peer-discovery.md)) and mediasoup negotiation (owned by [TKT-410a](TKT-410a-real-media-negotiation.md)).
  - Join-ticket key material, `kid` refresh, `connect_error` copy, and availability bearer forwarding (owned by [TKT-410c](TKT-410c-signal-join-key-hardening.md), [TKT-410d](TKT-410d-socket-connect-error-ux.md), and [TKT-407](TKT-407-availability-slots-bearer-forwarding.md) respectively).
- Interface boundaries (which half is whose):
  - `PresencePublisher` / closed carrier builder (`apps/signal/src/rtc/signaling/mod.rs:114-221`) — **read-only consumed** for payload and subject; this ticket's half is the single ack-less call site, owned here.
  - `dispose_peer` / `handle_leave` (`endpoint.rs:910-983`) — **read-only consumed**: the success-only rule and error branches stay byte-identical; only the `on_disconnect` caller at `:643-654` changes.
   - SUPERSEDED BY ADDITION (2026-11-27): at current HEAD `0a0ae98d2` read `dispose_peer` at `endpoint.rs:1027-1049`, `handle_leave` at `:1054-1102` (publish `:1094-1100`), and the `on_disconnect` caller at `:746-771`. The boundary is unchanged, but the single new call site is the `on_disconnect` caller gated on `PeerDisposal.room.is_ok()` with `room` typed at `:1014`; `dispose_peer` stays byte-identical and a real `leave` cannot double-publish.
  - Core presence forwarder and gate (`live_session_trigger.go:554-577`, `:584-596`) — **read-only consumed**: unchanged; this ticket adds tests against its existing behavior.
  - `SessionJoined` / `SessionLeft` workflow state machine (`apps/core/internal/session/workflow.go`) — **read-only consumed**; no fourth signal.

## Reproduction

**Steps to reproduce**

1. With a real Signal socket admitted to a tenant room, complete `join` so a `SessionJoined` carrier is published and committed in Core's process-local gate.
2. Kill the transport abruptly so `on_disconnect` runs at `apps/signal/src/rtc/signaling/endpoint.rs:643-654` without a client `leave`.
   - SUPERSEDED BY ADDITION (2026-11-27): at current HEAD `0a0ae98d2` this is `on_disconnect` at `endpoint.rs:746-771` (`:746` = `socket.on_disconnect(`). The reproduction trigger is unchanged; only the line pin moves.
3. Observe the recording publisher: zero `PresenceKind::Leave` carriers are emitted, so Core never sends `SessionLeft` and never arms the workflow grace timer.
4. Reconnect with the same opaque participant id: `presenceGateAccepts` (`live_session_trigger.go:554-577`) sees the still-present key and refuses the join, so grace is not cancelled.

**Expected:** exactly one closed `SessionLeft` carrier on step 2; grace armed; step 4 accepted and grace cancelled.
**Actual:** zero carriers; grace never armed; step 4 refused by the process-local gate.
**Reproduces on:** cut HEAD `857fde6f8`, hermetic in-process publisher and gate fixture (no venue needed).

**The fix** — add the single `PresenceKind::Leave` publish on the successful `dispose_peer` result inside `on_disconnect` at `apps/signal/src/rtc/signaling/endpoint.rs:643-654`, reusing the same closed carrier builder and publish-failure warning as `handle_leave` at `:973-983`; the `Err` / no-op branch keeps publishing nothing.

> **SUPERSEDED BY ADDITION (2026-11-27, current HEAD `0a0ae98d2...`).** The emit goes in the `on_disconnect` CALLER at `endpoint.rs:746-771`, gated on `PeerDisposal.room.is_ok()`. `dispose_peer` at `:1027-1049` keeps returning its `PeerDisposal` unchanged and the publish is NOT added inside `dispose_peer`. That placement is load-bearing: `handle_leave` at `:1054-1102` already publishes at `:1094-1100` only on `Ok(LeaveResult::...)`; if a real client `leave` is followed by a socket disconnect, the disconnect's `dispose_peer` returns `Err(PeerNotInRoom)` and the `room.is_ok()` gate emits nothing, so a real `leave` cannot double-publish. The warn-on-failure shape to reuse is at `:1099` (`tracing::warn!("presence leave publish failed: {e}")`). The cut pins `:643-654` / `:973-983` are stale and are not edited here.

## Implementation details

- **Emit point (pinned).** One `presence_publisher.publish(PresenceKind::Leave, tenant_id, room_id, peer_id).await` call in the `on_disconnect` closure at `endpoint.rs:643-654`, placed only on the path where the identity extension exists and disposal returns a success; the existing warn-on-failure shape from `:979-982` is reused verbatim. No publish on missing identity, no publish on a refused/no-op disposal, no retry.
  - **SUPERSEDED BY ADDITION — emit point (2026-11-27, HEAD `0a0ae98d2...`).** Function `on_disconnect` is `endpoint.rs:746-771` now, not `:643-654`; the warn shape cited as `:979-982` is now `:1097-1100`. Capture the `PeerDisposal` returned by `dispose_peer` (`:1027-1049`; struct `:1008-1015`; `pub room: Result<LeaveResult, RoomLifecycleError>` at `:1014`) in the `on_disconnect` caller and publish only when `disposal.room.is_ok()`. Do NOT put the publish inside `dispose_peer`: that function is shared with `handle_leave` (`:1054-1102`, publish `:1094-1100`) and would double-publish on a real `leave`; the `on_disconnect` caller gate is what preserves the success-only rule. Reuse the existing leave warn verbatim at `:1099`; join publish is `:855`. No new enum variant, no new field.
- **Carrier shape (pinned).** The existing closed four-field carrier from `mod.rs:159-165` is reused unchanged: `tenant_id`, `booking_id`, `participant_id`, `kind`. No new field, no serde tag change, no uuid parse.
- **Hermetic fixture (pinned).** New `apps/signal/tests/rtc_disconnect_presence.rs` with top-level tests named exactly `abrupt_disconnect_publishes_exactly_one_session_left`, `refused_disposal_publishes_no_presence`, and `disconnect_presence_carrier_is_closed_four_field`. Each prints its marker with `println!` AFTER its assertions: `DISCONNECT_PRESENCE_PUBLISHED_ONCE=1`, `DISCONNECT_PRESENCE_PUBLISH_COUNT=0`, `PRESENCE_CARRIER_CLOSED=1`. The fixture uses the in-memory `RoomLifecyclePort` and the recording `PresencePublisher` seam from TKT-207ah; no NATS, DB, port, or credential.
- **Core fixture (pinned).** New `apps/core/internal/server/presence_grace_contract_test.go` with top-level tests named exactly `TestDisconnectPresenceArmsGrace` and `TestRejoinPresenceCancelsGrace`, using the existing fake `LiveSessionService` fixture. No DB, DSN, Temporal server, or port-forward.
  - **SUPERSEDED BY ADDITION — Core fixture name (2026-11-27, HEAD `0a0ae98d2...`).** There is NO `fake LiveSessionService` type in this tree. The reachable no-infra seam is the `fakeLiveSessionDeps(...)` helper (defined at `apps/core/internal/server/live_session_trigger_test.go:170`, used in `apps/core/internal/server/live_session_presence_test.go:102,164,292,374`) PLUS `session.NewLiveSessionService(nil, presenceBookingPort{...}, nil, nil)` fed by the `presenceBookingPort` fake defined at `live_session_presence_test.go:61-68` and constructed at `:340-341` and `:361-362`; `apps/core/internal/server/presence_bridge_contract_test.go:48-50` shows the same constructor with its own `presenceBridgeBookingPort`. The two lanes cited `live_session_presence_test.go:48,77,170` and `presence_bridge_contract_test.go:48`: at current HEAD, `:48` in that file is a JSON marshal inside `presenceCarrierMessage`, `:77` is `seededPresenceScope`, `:170` is a local `forward` closure, and only `presence_bridge_contract_test.go:48` lands on the constructor. The verified locations above supersede that citation by addition; the landed sentence is untouched.
- **Shell form for every bar (pinned).** No bare `go test | grep -q` under `pipefail`: Go output is captured first and grepped for the literal `--- PASS:` line with `grep -Fq`; Rust output is captured first and grepped for the printed marker. No history scan, no env census.

## Plan

1. Implementer adds the single disconnect emit under `Refs: TKT-410b` with explicit pathspecs; no other file in the Signal crate is reformatted.
2. Implementer adds the two hermetic fixtures above in the same logical slice and pastes outputs into `## Verification`.
3. Implementer runs AC1–AC7 locally; testing agent re-runs the scoped suites with coverage; QA runs static analysis and the non-author review.
4. QA gate (owner: testing + QA agents + team lead): run the scoped Rust and Go suites with coverage and `go vet ./...`, then have `backend-lead` (non-author) perform the QA-stage code review — seven criteria, `A` floor, grade plus per-criterion findings recorded in `## Audit`. `devops-qa` then runs `node scripts/gate-doc-integrity.mjs --quiet` as the FINAL read-only gate.
5. Lead close-out (owner: `backend-lead`): verify 100% ACs ticked, all commits landed with `Refs: TKT-410b`, QA and the `A`/`A+` review row cited from `## Audit`; record the verdict and full commit SHAs, and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. Rows are append-only: new dated rows supersede, never rewrite existing rows.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-27 | Cut as sibling `TKT-410b` (fix, P1), NOT into TKT-410 and NOT as a TKT-207 lettered child; supersede TKT-207ah R6 by addition here only | User ruling 2026-11-27: "not necessarily 410 but could be sibling ticket instead". `endpoint.rs:643-654` already calls `dispose_peer` but publishes nothing, while `handle_leave` publishes only inside its `Ok(LeaveResult::…)` branch at `:973-983`; TKT-207ah R6 (`:1030`) explicitly excluded this path and Risks R6/R8 disclosed the consequence. Core's gate at `live_session_trigger.go:554-577` then refuses a same-id rejoin because no leave was committed. P1 matches a live-path correctness defect with no money exposure. | Separate sibling rejected only in the earlier draft-folding instruction and cancelled by the user's later ruling. Folding into TKT-410 rejected: TKT-410 owns browser reachability and peer tiles, a different lane and a different close bar; the user explicitly allowed siblings. Editing TKT-207ah or its landed AC14 rejected: append-only and it would rewrite a done ticket. Silently dropping the disclosed caveat rejected: grace would still never follow abrupt disconnects. Publishing from a refusal branch rejected: would forge presence and weaken TKT-207ah AC14. |
| 2026-11-27 | Scope boundary: sibling of TKT-410, no shared AC, no Status change to TKT-410 or TKT-410a | TKT-410's implementation-detail pins own the join emit and `room:peers`; this fix only adds an ack-less emit to an already-disclosed path. Separate ownership keeps one lane and one close bar per ticket, and keeps the ADR-022b N-b STOP LINE of TKT-410 out of this fix. | Merging commit or AC renumbering in TKT-410 rejected: no folding was committed in this session and the user cancelled the folding instruction. Touching TKT-411 (the unrelated nats-nui ticket cut by another lane at `7ba83829f`) rejected: different scope and another lane's bytes. |
| 2026-11-27 | **Rename by addition — numeric ID released for reuse:** this ticket is now `TKT-410b`, a lettered child of TKT-410; the former numeric ID `TKT-412` is deliberately released for reuse under the user's 2026-11-27 ruling that "412, 413, 414 should be renamed so can be reused for other purposes" | `git mv` preserved the cut history as a rename; the only content edits are the ID/title, header cross-references and this appended row — every other landed byte is unchanged. TKT-410's reciprocal cross-reference is owned by a separate pre-flight lane during this pass and is not claimed as updated here. | Keeping a closed `TKT-412` file rejected: the uniqueness gate maps every non-lettered TKT-NNN file to an ID, so the number would stay occupied. Rewriting landed rows rejected: append-only. Editing TKT-410 rejected: another lane owns it. |
| 2026-11-27 | **Pass-1 stale-pin re-anchor, by addition (current HEAD `0a0ae98d2d23b636ee406f42a1b779f0c002ebb8`).** Re-pin by function name: `on_disconnect` `endpoint.rs:746-771`; `dispose_peer` `:1027-1049`; `handle_leave` publish `:1094-1100`; join publish `:855`; `PeerDisposal.room` `:1014` | Both pre-flight lanes graded technical impl-detail `B+` on the same stale cut-HEAD pins. Re-verified with `rg -n` and `nl -ba` at current HEAD: at `:746` `socket.on_disconnect(`, at `:771` `);`, at `:749` `dispose_peer(`, at `:1027` `pub fn dispose_peer(`, at `:1049` `}`, at `:1094` `if let Err(e) = state`, at `:1096` `.publish(PresenceKind::Leave, tenant_id, room_id, peer_id)`, at `:855` `.publish(PresenceKind::Join, tenant_id, room_id, peer_id)`, at `:1014` `pub room: Result<LeaveResult, RoomLifecycleError>`. Cut HEAD `857fde6f8` byte check: `socket.on_disconnect(` at `:643` and `);` at `:654`; the leave publish was `:977-979` inside the landed `:973-983` paragraph. The landed pins are stale, not wrong about the behavior. The single emit goes in the `on_disconnect` caller gated on `PeerDisposal.room.is_ok()`, NOT inside `dispose_peer`, so a real `leave` cannot double-publish. | Landed pins edited in place rejected: append-only, and rewriting would erase the cut evidence and break decision-row continuity. Ignoring the stale pins rejected: both lanes graded B+ and a future implementer would patch `:643-654` and miss the real call site. |
| 2026-11-27 | **Pass-1 fix set, by addition: stale-pin re-anchor, correct `Files touched` path, vacuous-green disclosure; Status stays `draft`, boxes stay unticked** | Both read-only pre-flight lanes returned HOLD (technical impl-detail `B+`, lifecycle `B+`) on the same two mechanical defects: stale `endpoint.rs` line pins and a `Files touched` row naming a nonexistent file. This pass amends by addition only in Background, Reproduction, Scope, Implementation details, Verification, Decision log and Files touched; no implementation, dispatch, promotion, QA, close or push is authorized, and no foreign path is staged. | Editing landed rows in place rejected: append-only rule and doc-integrity decision-row continuity. Ignoring the stale pins rejected: both lanes graded B+ and the emit point would be unimplementable from stale numbers. Promoting with a nonexistent pathspec (`TKT-410b-signal-disconnect-presence.md`) rejected: that file does not exist; rename commit `e6cf8c6ef` pins `docs/tickets/TKT-410b-disconnect-presence.md`. Promoting at all rejected: pre-flight has not returned ACCEPT at one HEAD. |
| 2026-11-27 | **Promoted to `open` on dual pass-2 pre-flight ACCEPT (2 of 10), by addition; no implementation, dispatch, QA, close or push.** At verdict HEAD `03c539995` the two read-only lanes returned ACCEPT on a full re-read: technical `backend-lead` ACCEPT at implementation-detail grade `A−`; lifecycle `backend-qa` ACCEPT grade `A−`. Pass 1 was dual HOLD (technical `B+`, lifecycle `B+`); the pass-1 fix set landed between passes and both lanes re-read at the new HEAD. `Status` flips `draft → open` in the same commit as this row and the README status-cell mirror; all seven AC boxes stay unticked and dispatch remains a separate user ruling. | Both lanes re-ran every AC pass bar read-only at the same HEAD `03c539995` and cleared them; neither lane grades shipped code, so `A−` here is the ticket-clarity floor (`B−`), not the QA-stage code-review `A` floor. Pass 1 defects, all cured by addition before pass 2: re-anchored Signal pins by function name (`on_disconnect` `endpoint.rs:746-771`, `dispose_peer` `:1027-1049`, `handle_leave` publish `:1094-1100`, join publish `:855`, `PeerDisposal.room` `:1014`); corrected the `Files touched` path to the real `docs/tickets/TKT-410b-disconnect-presence.md`; disclosed the vacuous cut-time `scope-clarity --staged` green and supplied a full-corpus read; corrected the Core fixture seam from a nonexistent `fake LiveSessionService` to the reachable `fakeLiveSessionDeps(...)` helper plus `session.NewLiveSessionService(nil, presenceBookingPort{...}, nil, nil)` fed by the `presenceBookingPort` fake at `live_session_presence_test.go:61-68`. Non-blocking residuals carried forward, not repaired: historical HEAD references remain inside by-addition notes (append-only evidence by design); minor line-range imprecision at edit boundaries; a multi-join count edge case in the fixture is unverified but does not change the single-emit contract; corpus counts drift as foreign lanes land files. No ADR change is made or required for this promotion. | Editing the landed pins or rows in place rejected: append-only and decision-row continuity. Promoting on the pass-1 HOLD rejected: pre-flight had not returned ACCEPT at one HEAD. Dispatch rejected here: it is the user's explicit ruling at this HEAD, independent of the `draft → open` flip; ADR acceptance remains user-only. Ticking ACs or filing an `## Audit` grade now rejected: those bars belong to the build/QA pipeline, not to pre-flight. Staging any foreign dirty path rejected: only this ticket path and the README status cell are in the promotion slice. |

## Acceptance criteria

- [x] **AC1 — A real abrupt disconnect publishes exactly one leave carrier (R1).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_disconnect_presence abrupt_disconnect_publishes_exactly_one_session_left -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'DISCONNECT_PRESENCE_PUBLISHED_ONCE=1' && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC2 — A refused or no-op disposal publishes no carrier (R2).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_disconnect_presence refused_disposal_publishes_no_presence -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'DISCONNECT_PRESENCE_PUBLISH_COUNT=0' && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC3 — The disconnect carrier is the closed four-field shape (R4).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_disconnect_presence disconnect_presence_carrier_is_closed_four_field -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'PRESENCE_CARRIER_CLOSED=1' && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC4 — Core arms grace from the disconnect carrier (R3).** Pass bar:
  ```
  out=$(cd apps/core && go test ./internal/server -run '^TestDisconnectPresenceArmsGrace$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestDisconnectPresenceArmsGrace' && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC5 — A rejoin after that carrier cancels grace (R3).** Pass bar:
  ```
  out=$(cd apps/core && go test ./internal/server -run '^TestRejoinPresenceCancelsGrace$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestRejoinPresenceCancelsGrace' && echo OK
  ```
  → exit 0, output `OK`.
- [x] **AC6 — The browser-visible 401 envelope copy is byte-identical (R5).** Pass bar: `test -s apps/web/src/app/api/rtc/join-ticket/route.ts && rg -Fq "Session expired or invalid. Please sign in again." apps/web/src/app/api/rtc/join-ticket/route.ts && echo OK` → exit 0, output `OK`.
- [x] **AC7 — Core's unauthenticated denial string is byte-identical (R5).** Pass bar: `test -s apps/core/internal/server/auth_grpc.go && rg -Fq 'status.Error(codes.Unauthenticated, "invalid or expired token")' apps/core/internal/server/auth_grpc.go && echo OK` → exit 0, output `OK`.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1–AC3 → cd apps/signal && cargo test -p signal --test rtc_disconnect_presence <case> -- --nocapture → exit 0 + marker
AC4–AC5 → cd apps/core && go test ./internal/server -run <case> -count=1 -v → exit 0 + --- PASS:
AC6–AC7 → literal source needles → exit 0 + OK
```

The two named fixture files are absent at cut by design, so AC1–AC5 are necessarily RED until the implementer creates them; that is the fail-closed anchor, not a vacuous green. Cut-time read-only gates: doc-integrity `--quiet` REGRESSION=0, ticket-uniqueness 0 duplicates, ticket-index-order 0 violations, required-sections PASS, scope-clarity `--staged --quiet` REGRESSION=0, session stamp order/future PASS. No box is ticked at cut.

> **Verification note — Pass-1 disclosure (2026-11-27, by addition).** The cut-time `scope-clarity --staged --quiet REGRESSION=0` evidence is VACUOUS at current HEAD: re-running `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` with zero staged ticket files reports `0 ticket file(s) scanned ... TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=0 ... VERDICT: PASS`, so it asserts nothing about TKT-410b. Full-corpus read `node scripts/gate-ticket-scope-clarity.mjs --quiet` at current HEAD `0a0ae98d2...` scanned 701 ticket files (353 gated) with `TOTALS REGRESSION=1 HISTORICAL-DISCLOSED=366`; the single REGRESSION is `[F4] docs/tickets/TKT-353-readonly-preconfigured-fields.md — missing implementation-details section`, a FOREIGN ticket and not TKT-410b. TKT-135, named in the pre-flight instruction, appears only in the HISTORICAL-DISCLOSED set (pre-rule violation, reported, never rewritten), not as a REGRESSION. All full-corpus findings belong to other lanes' files; none is repaired here. With this ticket's own path staged, `node scripts/gate-ticket-scope-clarity.mjs --staged --quiet` becomes the non-vacuous, ticket-scoped check.

### Implementer verification evidence (2026-11-27, by addition)

Re-run independently by `backend-dev` at HEAD `8274a9d69a648741ccccba158a7c9eafe73dea5f`, with every AC bar executed on its own terms (not merely transcribed from the implementer's report). All bars are hermetic: no NATS, DB, DSN, port, credential, or live venue. No prior decision row or prior Audit row was edited; `Status` stays `open`.

| Row | Scope | Command / check | Exit | Evidence |
| --- | ----- | --------------- | ---- | -------- |
| V1 | Landing slice | `git show --stat 8274a9d69a648741ccccba158a7c9eafe73dea5f` | 0 | Exactly 3 files: `M apps/signal/src/rtc/signaling/endpoint.rs` (38 added, 1 removed); `A apps/signal/tests/rtc_disconnect_presence.rs` (160 lines); `A apps/core/internal/server/presence_grace_contract_test.go` (173 lines). Footer carries `Refs: TKT-410b` plus `Gate-Override: cross-cutting Signal emit and Core fixture; one logical change` — DISCLOSURE: the single logical change spans Signal + Core, so the atomic-commit single-scope-root gate was explicitly waived in the commit footer; no push. |
| V2 | AC1 | `cargo test -p signal --test rtc_disconnect_presence abrupt_disconnect_publishes_exactly_one_session_left -- --nocapture` (from `apps/signal`) | 0 | Marker `DISCONNECT_PRESENCE_PUBLISHED_ONCE=1`; `test result: ok. 1 passed`. |
| V3 | AC2 | `cargo test -p signal --test rtc_disconnect_presence refused_disposal_publishes_no_presence -- --nocapture` | 0 | Marker `DISCONNECT_PRESENCE_PUBLISH_COUNT=0`; `test result: ok. 1 passed`. |
| V4 | AC3 | `cargo test -p signal --test rtc_disconnect_presence disconnect_presence_carrier_is_closed_four_field -- --nocapture` | 0 | Marker `PRESENCE_CARRIER_CLOSED=1`; `test result: ok. 1 passed`. |
| V5 | AC4 | `go test ./internal/server -run '^TestDisconnectPresenceArmsGrace$' -count=1 -v` (from `apps/core`) | 0 | `--- PASS: TestDisconnectPresenceArmsGrace`. |
| V6 | AC5 | `go test ./internal/server -run '^TestRejoinPresenceCancelsGrace$' -count=1 -v` | 0 | `--- PASS: TestRejoinPresenceCancelsGrace`. |
| V7 | AC6 | `test -s apps/web/src/app/api/rtc/join-ticket/route.ts && rg -Fq "Session expired or invalid. Please sign in again." apps/web/src/app/api/rtc/join-ticket/route.ts && echo OK` | 0 | Source needle `OK`. |
| V8 | AC7 | `test -s apps/core/internal/server/auth_grpc.go && rg -Fq 'status.Error(codes.Unauthenticated, "invalid or expired token")' apps/core/internal/server/auth_grpc.go && echo OK` | 0 | Source needle `OK`. |
| V9 | Rust static | `cargo fmt --check -p signal` (from `apps/signal`) | 0 | No diff, no output. |
| V10 | Rust static | `cargo clippy -p signal --all-targets -- -A clippy::manual_contains` | 0 | Finished, no errors. DISCLOSURE: two pre-existing `clippy::doc_lazy_continuation` warnings in untouched `tests/rtc_presence_bridge.rs:312-313`; the `manual_contains` finding is pre-existing at `src/rtc/signaling/auth.rs:167` (`.iter().any(...)`) and is explicitly ALLOWED for this scoped run — neither is introduced by TKT-410b. |
| V11 | Rust suite | `cargo test -p signal --test rtc_disconnect_presence -- --nocapture` | 0 | `running 3 tests` → `3 passed; 0 failed`; all three markers printed. |
| V12 | Go static | `go build ./...` then `go vet ./...` (from `apps/core`) | 0 | Both exit 0, no findings. |
| V13 | Gates | `node scripts/gate-doc-integrity.mjs --quiet` | 0 | `REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`. |
| V14 | Gates | `node scripts/gate-done-ac-ticked.mjs` | 0 | `REGRESSION=0 HISTORICAL-DISCLOSED=59`, `VERDICT: PASS`. |
| V15 | Gates | `node scripts/gate-audit-placeholder.mjs` | 0 | `REGRESSION=0 HISTORICAL-DISCLOSED=43`, `VERDICT: PASS`. |
| V16 | Gates | `node scripts/gate-ticket-uniqueness.mjs` | 0 | `702 ticket files, 402 unique numeric IDs, 0 duplicates`, `VERDICT: PASS`. |
| V17 | Gates | `node scripts/gate-ticket-index-order.mjs` | 0 | `SCANNED=702 SKIPPED=62 VIOLATIONS=0`, `VERDICT: PASS`. |

All seven AC pass bars, verbatim, each re-run at HEAD `8274a9d69...` with exit 0 and output `OK`:

```
AC1:
out=$(cd apps/signal && cargo test -p signal --test rtc_disconnect_presence abrupt_disconnect_publishes_exactly_one_session_left -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
printf '%s\n' "$out" | grep -Fq -- 'DISCONNECT_PRESENCE_PUBLISHED_ONCE=1' && echo OK
AC2:
out=$(cd apps/signal && cargo test -p signal --test rtc_disconnect_presence refused_disposal_publishes_no_presence -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
printf '%s\n' "$out" | grep -Fq -- 'DISCONNECT_PRESENCE_PUBLISH_COUNT=0' && echo OK
AC3:
out=$(cd apps/signal && cargo test -p signal --test rtc_disconnect_presence disconnect_presence_carrier_is_closed_four_field -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
printf '%s\n' "$out" | grep -Fq -- 'PRESENCE_CARRIER_CLOSED=1' && echo OK
AC4:
out=$(cd apps/core && go test ./internal/server -run '^TestDisconnectPresenceArmsGrace$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestDisconnectPresenceArmsGrace' && echo OK
AC5:
out=$(cd apps/core && go test ./internal/server -run '^TestRejoinPresenceCancelsGrace$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestRejoinPresenceCancelsGrace' && echo OK
AC6: test -s apps/web/src/app/api/rtc/join-ticket/route.ts && rg -Fq "Session expired or invalid. Please sign in again." apps/web/src/app/api/rtc/join-ticket/route.ts && echo OK
AC7: test -s apps/core/internal/server/auth_grpc.go && rg -Fq 'status.Error(codes.Unauthenticated, "invalid or expired token")' apps/core/internal/server/auth_grpc.go && echo OK
```

No-double-publish proof (re-run inside AC2): a real `handle_join` + `handle_leave` leaves the recording publisher at count **2** (`assert_eq!(after_leave, 2, "join + leave each publish exactly once")`); the subsequent `dispose_peer` returns `Err(PeerNotInRoom)` and a further `publish_disconnect_presence(...)` leaves the count unchanged (`assert_eq!(publisher.len(), after_leave, "no double publish after a real leave")`). A never-joined peer's refused disposal publishes nothing (`assert!(publisher.is_empty())`).

Helper placement disclosure: `rg -n 'publish_disconnect_presence|PresenceKind::Leave' apps/signal/src/rtc/signaling/endpoint.rs` shows the only call site at `endpoint.rs:759` inside `socket.on_disconnect`, the definition at `:1068`, and its single `.publish(PresenceKind::Leave, tenant_id, room_id, peer_id)` at `:1080`, gated on `disposal.room.is_ok()` via `if disposal.room.is_err() { return; }`. The other leave publish at `:1132` is the pre-existing `handle_leave` call. The helper is NOT invoked from `dispose_peer`, `handle_leave`, or the join path; a publish failure is warned and swallowed with no retry.

Byte-identity disclosure: `git diff-tree --no-commit-id --name-status -r 8274a9d69a648741ccccba158a7c9eafe73dea5f` lists only the three files in V1; `git diff 8274a9d69^ 8274a9d69` confirms `apps/signal/Cargo.toml`, `apps/web/src/app/api/rtc/join-ticket/route.ts`, `apps/core/internal/server/auth_grpc.go`, `apps/core/internal/server/live_session_trigger.go`, and `apps/core/internal/session/workflow.go` are unchanged. Therefore `dispose_peer`, `handle_leave`, the join path, the 401 envelope, join-ticket signing, tenant key, `ServerMessage`, and the closed four-field carrier builder stay byte-identical.

Additional disclosures: (1) the pre-existing `manual_contains` clippy finding at `apps/signal/src/rtc/signaling/auth.rs:167` is allowed for the scoped run, not fixed (foreign bytes, out of scope); (2) no live venue was used — all proof bars are hermetic in-process fixtures; (3) `handle_leave` error paths still emit no `SessionLeft` carrier (unchanged) — only the `on_disconnect` success path adds one.

### Testing-gate verification evidence (2026-11-27, by addition)

Re-run independently by `backend-testing` at HEAD `edb972ac0984bc536a6eb992a0f7a6ecd1719922` (delivered slice `8274a9d69a648741ccccba158a7c9eafe73dea5f`; evidence `edb972ac0...`). Every bar was executed on its own terms, with output captured before any grep. No code change, no grade, no `Status` change, no push; all proof bars hermetic — no NATS, DB, DSN, port, credential or live venue.

| Row | Scope | Command / check | Exit | Evidence (verbatim) |
| --- | ----- | --------------- | ---- | ------------------- |
| T1 | Rust full suite | `cd apps/signal && cargo test -p signal --test rtc_disconnect_presence -- --nocapture` | 0 | `Finished test profile [unoptimized + debuginfo] target(s) in 1.34s`; `running 3 tests`; markers `DISCONNECT_PRESENCE_PUBLISHED_ONCE=1`, `DISCONNECT_PRESENCE_PUBLISH_COUNT=0`, `PRESENCE_CARRIER_CLOSED=1`; `test abrupt_disconnect_publishes_exactly_one_session_left ... ok`, `test refused_disposal_publishes_no_presence ... ok`, `test disconnect_presence_carrier_is_closed_four_field ... ok`; `test result: ok. 3 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.09s`. |
| T2 | Rust cases, individually | `cargo test -p signal --test rtc_disconnect_presence <case> -- --nocapture` (from `apps/signal`), one invocation per named case | 0 each | `abrupt_disconnect_publishes_exactly_one_session_left` → `DISCONNECT_PRESENCE_PUBLISHED_ONCE=1`, `test result: ok. 1 passed; 0 failed; 2 filtered out`; `refused_disposal_publishes_no_presence` → `DISCONNECT_PRESENCE_PUBLISH_COUNT=0`, `test result: ok. 1 passed; 0 failed; 2 filtered out`; `disconnect_presence_carrier_is_closed_four_field` → `PRESENCE_CARRIER_CLOSED=1`, `test result: ok. 1 passed; 0 failed; 2 filtered out`. Each marker confirmed against its own case. |
| T3 | Go suite + coverage | `cd apps/core && go test ./internal/server -run '^TestDisconnectPresenceArmsGrace$\|^TestRejoinPresenceCancelsGrace$' -count=1 -v -coverprofile=<cover.out>` (profile written to a scratch path outside the repo, not committed) | 0 | `=== RUN   TestDisconnectPresenceArmsGrace` → `presence_grace_contract_test.go:121: DISCONNECT_PRESENCE_ARMS_GRACE` → `--- PASS: TestDisconnectPresenceArmsGrace (0.00s)`; `=== RUN   TestRejoinPresenceCancelsGrace` → `presence_grace_contract_test.go:172: REJOIN_PRESENCE_CANCELS_GRACE` → `--- PASS: TestRejoinPresenceCancelsGrace (0.00s)`; `PASS`; `ok  github.com/csprng/core/internal/server  0.037s coverage: 1.0% of statements`. |
| T4 | Coverage profile | `go tool cover -func=<cover.out>` (from `apps/core`; same scratch profile as T3) | 0 | `total: (statements) 1.0%`. DISCLOSURE — NON-REPRESENTATIVE: the narrow `-run` filter selects only 2 tests inside the large `internal/server` package, so the package-wide figure is far below the 60% `internal/` floor **by construction** and is not a coverage-gate failure; the 60% floor is asserted on full-suite runs, not this scoped one. Functions actually exercised: `resetLiveSessionPresenceGate 100.0%`, `presenceGateCommit 100.0%`, `presenceGateAccepts 80.0%`, `liveSessionBookingPrefix 75.0%`, `presenceVerifierFromService 71.4%`, `signalLiveSessionPresence 68.3%`, `processLiveSessionPresenceMessage 66.7%`, `resolveLiveSessionTenant 40.0%`. |
| T5 | AC1–AC7 bars, verbatim | The seven pinned pass bars from `## Acceptance criteria`, each run exactly as written (capture-then-`grep -Fq`) | 0 each | `AC1 OK`, `AC2 OK`, `AC3 OK`, `AC4 OK`, `AC5 OK`, `AC6 OK`, `AC7 OK` — **7/7** exit 0 with output `OK`. |
| T6 | No-double-publish fixture | Re-read of `apps/signal/tests/rtc_disconnect_presence.rs` plus the green AC2 run | 0 | `:96 assert_eq!(after_leave, 2, "join + leave each publish exactly once")`; `:101-104 assert_eq!(publisher.len(), after_leave, "no double publish after a real leave")` after `dispose_peer` returns `Err(PeerNotInRoom)`; `:82 assert!(publisher.is_empty(), "a refused disposal publishes nothing")`. AC2 green, so all three held. Helper placement: `rg -n 'publish_disconnect_presence\|PresenceKind::Leave' endpoint.rs` → only call at `:759` (in `on_disconnect`), definition `:1068`, single `.publish(PresenceKind::Leave, ...)` at `:1080`; the other leave publish at `:1132` is pre-existing `handle_leave`. |
| T7 | Gates | `node scripts/gate-doc-integrity.mjs --quiet`; `node scripts/gate-done-ac-ticked.mjs`; `node scripts/gate-audit-placeholder.mjs`; `node scripts/gate-ticket-uniqueness.mjs`; `node scripts/gate-ticket-index-order.mjs` | 0 each | doc-integrity `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`; done-ac-ticked `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59`, `VERDICT: PASS`; audit-placeholder `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43`, `VERDICT: PASS`; uniqueness `702 ticket files, 402 unique numeric IDs, 0 duplicates`, `VERDICT: PASS`; index-order `TOTALS SCANNED=702 SKIPPED=62 VIOLATIONS=0`, `VERDICT: PASS`. |
| T8 | Disclosures (no fix) | `cargo clippy -p signal --all-targets` (from `apps/signal`) + delivered-commit file list | 0 | Clippy exits 0 with warnings only: `apps/signal/src/rtc/signaling/auth.rs:167:13` `manual_contains` (`.iter().any(...)`) and two `doc_lazy_continuation` warnings in untouched `tests/rtc_presence_bridge.rs:312-313`. `git diff-tree --no-commit-id --name-only -r 8274a9d69...` lists only `apps/core/internal/server/presence_grace_contract_test.go`, `apps/signal/src/rtc/signaling/endpoint.rs`, `apps/signal/tests/rtc_disconnect_presence.rs` — `auth.rs` is foreign bytes and is **not fixed here**. No live venue; `handle_leave` error paths still emit no carrier (unchanged). |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: scoped Rust + Go suites with coverage | <exit 0 + summary> |
| <YYYY-MM-DD> | <QA agent> | Static gate: `go vet ./...` + scoped clippy | <exit 0, no findings> |
| <YYYY-MM-DD> | <backend-lead> | **Code review (QA stage) — grade A or A+** | <per-criterion findings with evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <backend-lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, Status → done> |
| 2026-11-27 | backend-dev | Implementation — abrupt-disconnect presence publish | Commit `8274a9d69a648741ccccba158a7c9eafe73dea5f` (`fix(signal): publish leave presence on abrupt disconnect`, footer `Refs: TKT-410b` + disclosed `Gate-Override`); AC1–AC7 ticked on independently re-run bars (V2–V8, 7/7 `OK`), Rust fixture 3/3, `cargo fmt --check -p signal` + scoped clippy exit 0, `go build ./...` + `go vet ./...` exit 0, all five gates PASS. Implementation evidence only, no grade: the QA-stage code-review row stays with the team lead. |
| 2026-11-27 | backend-testing | Testing gate — Rust/Go suites and all 7 AC bars | Exit 0 throughout: Rust suite 3 passed / 0 failed with all three markers, each named case individually green with its own marker; Go `--- PASS:` ×2 with coverage profile and `go tool cover -func` (1.0% package-wide, non-representative under narrow `-run`; disclosed in T4); AC1–AC7 7/7 `OK`; five gates REGRESSION=0 / PASS (doc-integrity, done-ac-ticked, audit-placeholder, uniqueness, index-order). Evidence rows T1–T8 above. No grade assigned — the QA-stage code review stays with `backend-lead`; `Status` unchanged; no code changed by this gate. |
| 2026-11-27 | backend-qa | Static gate — toolchains and added-line audit | Exit 0 throughout at HEAD `3e7dc3a8e` (shared tree carries foreign dirty paths, none staged by this gate): `gofmt -l internal/server/presence_grace_contract_test.go` clean (no output); `cd apps/core` then `go build ./...` + `go vet ./...` exit 0; scoped `go tool staticcheck -checks SA1019 ./...` reports 1 pre-existing finding `internal/provisional/imports_test.go:24` (untouched file) and `scripts/gate-go-deprecated.sh` classifies it as pinned baseline `NEW=0` `VERDICT: PASS` exit 0; `cd apps/signal` then `cargo fmt --check -p signal` exit 0; `cargo clippy -p signal --all-targets -- -A clippy::manual_contains` exit 0 with only pre-existing warnings — two `clippy::doc_lazy_continuation` in untouched `tests/rtc_presence_bridge.rs:312-313` and `auth.rs:167` `manual_contains` explicitly allowed — none introduced here and none fixed. Added-line audit: production change confined to `endpoint.rs` two hunks — the `on_disconnect` call site at `:759` inside the `:746` closure and the helper at `:1068-1085`; its single `.publish(PresenceKind::Leave, tenant_id, room_id, peer_id)` at `:1080` is reachable ONLY from `on_disconnect` and gated by `if disposal.room.is_err() { return; }` (the fail-closed equivalent of `disposal.room.is_ok()`), absent from `dispose_peer`, `handle_leave` and the join path; the warn string at `:1083` is byte-identical to `handle_leave` at `:1135`; carrier builder `mod.rs:153-179` remains the closed four-field `tenant_id`/`booking_id`/`participant_id`/`kind` shape; added lines carry no new env name, credential or PII — only routing ids passed to `publish`, and the warn logs `{e}` only. Byte identity: `8274a9d69` touches 3 files and the only Go file is test-only, so `grpcAuthDenied`, the 401 envelope, signing, tenant key, `ServerMessage`, `dispose_peer` and `handle_leave` are unchanged (the `ServerMessage`/signal-name matches in the scan come from the two new test fixtures, read-only). AC1-AC7 re-executed verbatim 7/7 `OK` exit 0. Gates: `gate-doc-integrity.mjs --quiet` `REGRESSION=0`, `gate-done-ac-ticked.mjs` `REGRESSION=0`, `gate-audit-placeholder.mjs` `REGRESSION=0`, `gate-ticket-uniqueness.mjs` 0 duplicates, `gate-ticket-index-order.mjs` `VIOLATIONS=0` — all `VERDICT: PASS` exit 0. No grade assigned — the QA-stage code review stays with `backend-lead`; `Status` unchanged `open`; no code changed; no push. |

## Files touched (TKT-410b)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-410b-signal-disconnect-presence.md | 2026-11-27 | <short SHA at landing> |
| docs/tickets/README.md | 2026-11-27 | <short SHA at landing> |
| docs/tickets/TKT-410b-disconnect-presence.md | 2026-11-27 | e6cf8c6ef |

Supersession by addition (2026-11-27): the earlier landed row naming `docs/tickets/TKT-410b-signal-disconnect-presence.md` is retained byte-for-byte, but that path does not exist. Rename commit `e6cf8c6ef` ("docs(tickets): rename caveat tickets to TKT-410b/c/d") landed the current path `docs/tickets/TKT-410b-disconnect-presence.md`. No landed row was rewritten.

## Risks / open questions

- The fix touches a presence emit and a workflow consequence but no auth, tenant isolation, schema, or wire format; the full QA-stage code review still applies because the production change may exceed 5 lines and the behavior crosses a service boundary.
- [TKT-207ah](TKT-207ah-presence-bridge.md) R8's degraded-mode disclosure stands: when NATS is unavailable the in-memory publisher does not reach Core, so grace still stops following peers in that interval; this ticket does not change that ruling.
- Foreign uncommitted paths remain in the shared tree at cut; only the two paths in `## Files touched` are staged, and any interleave is escalated rather than reverted.
- No dispatch, pre-flight promotion, ADR change, or push is authorized by this cut; Status stays `draft` and every AC stays unticked.
- Pass-1 concurrency disclosure (2026-11-27, by addition): during this fix pass another lane created the untracked foreign file `docs/tickets/TKT-410f-display-name-carrier.md` with no `docs/tickets/README.md` row. The canonical `node scripts/gate-doc-integrity.mjs --quiet` therefore reports `REGRESSION=2` — exactly two `[L2/C4]` + `[L2/C6]` findings against TKT-410f — while the hermetic read-only replay `node scripts/gate-doc-integrity.mjs --root <fixture> --quiet` with that one foreign file excluded reports `REGRESSION=0` and `VERDICT: PASS`. This ticket does not index, edit, stage or commit TKT-410f or README (foreign scope); unblock path: the owning lane adds TKT-410f's README row in its own commit, after which the canonical gate returns to REGRESSION=0. At baseline before this pass the canonical gate was REGRESSION=0, so the drift is not introduced by this ticket.
- Pass-1 concurrency resolution (2026-11-27, by addition, appended after the disclosure above): the owning lane has now added the `TKT-410f` row at `docs/tickets/README.md:762`, and re-running the canonical `node scripts/gate-doc-integrity.mjs --quiet` returns `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1` and `VERDICT: PASS`. No file outside this ticket's own path was edited, staged or committed by this pass; the README edit remains the other lane's uncommitted work.


