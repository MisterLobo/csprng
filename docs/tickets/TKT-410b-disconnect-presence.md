<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-410b — Abrupt disconnect publishes a closed SessionLeft presence fact

- **Type:** fix
- **Priority:** P1
- **Tags:** backend, security, booking
- **Status:** draft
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

- `apps/signal/src/rtc/signaling/endpoint.rs:643-654`: `on_disconnect` calls the same `dispose_peer` as `leave` but publishes no presence fact.
- `apps/signal/src/rtc/signaling/endpoint.rs:973-983`: `handle_leave` publishes `PresenceKind::Leave` only inside its `Ok(LeaveResult::…)` branch; the `Err(PeerNotInRoom)` branch at `:943-945` emits nothing.
- [TKT-207ah](TKT-207ah-presence-bridge.md) R6 (`:1030`) explicitly excluded `on_disconnect` and disclosed the consequence; Risks R6/R8 recorded that an abrupt disconnect never arms workflow grace and that a same-id rejoin is then suppressed by Core's process-local presence gate.
- `apps/core/internal/server/live_session_trigger.go:554-577`: `presenceGateAccepts` admits a `SessionLeft` only for a recorded join and a join only for an unseen key; with no leave committed, the key stays present and the rejoin is refused.
- `apps/signal/src/rtc/signaling/endpoint.rs:737-738` and `:978-979` show the existing publisher call sites; `apps/signal/src/rtc/signaling/mod.rs:114-221` owns the `PresencePublisher` seam and closed carrier builder.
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
  - Core presence forwarder and gate (`live_session_trigger.go:554-577`, `:584-596`) — **read-only consumed**: unchanged; this ticket adds tests against its existing behavior.
  - `SessionJoined` / `SessionLeft` workflow state machine (`apps/core/internal/session/workflow.go`) — **read-only consumed**; no fourth signal.

## Reproduction

**Steps to reproduce**

1. With a real Signal socket admitted to a tenant room, complete `join` so a `SessionJoined` carrier is published and committed in Core's process-local gate.
2. Kill the transport abruptly so `on_disconnect` runs at `apps/signal/src/rtc/signaling/endpoint.rs:643-654` without a client `leave`.
3. Observe the recording publisher: zero `PresenceKind::Leave` carriers are emitted, so Core never sends `SessionLeft` and never arms the workflow grace timer.
4. Reconnect with the same opaque participant id: `presenceGateAccepts` (`live_session_trigger.go:554-577`) sees the still-present key and refuses the join, so grace is not cancelled.

**Expected:** exactly one closed `SessionLeft` carrier on step 2; grace armed; step 4 accepted and grace cancelled.
**Actual:** zero carriers; grace never armed; step 4 refused by the process-local gate.
**Reproduces on:** cut HEAD `857fde6f8`, hermetic in-process publisher and gate fixture (no venue needed).

**The fix** — add the single `PresenceKind::Leave` publish on the successful `dispose_peer` result inside `on_disconnect` at `apps/signal/src/rtc/signaling/endpoint.rs:643-654`, reusing the same closed carrier builder and publish-failure warning as `handle_leave` at `:973-983`; the `Err` / no-op branch keeps publishing nothing.

## Implementation details

- **Emit point (pinned).** One `presence_publisher.publish(PresenceKind::Leave, tenant_id, room_id, peer_id).await` call in the `on_disconnect` closure at `endpoint.rs:643-654`, placed only on the path where the identity extension exists and disposal returns a success; the existing warn-on-failure shape from `:979-982` is reused verbatim. No publish on missing identity, no publish on a refused/no-op disposal, no retry.
- **Carrier shape (pinned).** The existing closed four-field carrier from `mod.rs:159-165` is reused unchanged: `tenant_id`, `booking_id`, `participant_id`, `kind`. No new field, no serde tag change, no uuid parse.
- **Hermetic fixture (pinned).** New `apps/signal/tests/rtc_disconnect_presence.rs` with top-level tests named exactly `abrupt_disconnect_publishes_exactly_one_session_left`, `refused_disposal_publishes_no_presence`, and `disconnect_presence_carrier_is_closed_four_field`. Each prints its marker with `println!` AFTER its assertions: `DISCONNECT_PRESENCE_PUBLISHED_ONCE=1`, `DISCONNECT_PRESENCE_PUBLISH_COUNT=0`, `PRESENCE_CARRIER_CLOSED=1`. The fixture uses the in-memory `RoomLifecyclePort` and the recording `PresencePublisher` seam from TKT-207ah; no NATS, DB, port, or credential.
- **Core fixture (pinned).** New `apps/core/internal/server/presence_grace_contract_test.go` with top-level tests named exactly `TestDisconnectPresenceArmsGrace` and `TestRejoinPresenceCancelsGrace`, using the existing fake `LiveSessionService` fixture. No DB, DSN, Temporal server, or port-forward.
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

## Acceptance criteria

- [ ] **AC1 — A real abrupt disconnect publishes exactly one leave carrier (R1).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_disconnect_presence abrupt_disconnect_publishes_exactly_one_session_left -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'DISCONNECT_PRESENCE_PUBLISHED_ONCE=1' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC2 — A refused or no-op disposal publishes no carrier (R2).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_disconnect_presence refused_disposal_publishes_no_presence -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'DISCONNECT_PRESENCE_PUBLISH_COUNT=0' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC3 — The disconnect carrier is the closed four-field shape (R4).** Pass bar:
  ```
  out=$(cd apps/signal && cargo test -p signal --test rtc_disconnect_presence disconnect_presence_carrier_is_closed_four_field -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- 'PRESENCE_CARRIER_CLOSED=1' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC4 — Core arms grace from the disconnect carrier (R3).** Pass bar:
  ```
  out=$(cd apps/core && go test ./internal/server -run '^TestDisconnectPresenceArmsGrace$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestDisconnectPresenceArmsGrace' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC5 — A rejoin after that carrier cancels grace (R3).** Pass bar:
  ```
  out=$(cd apps/core && go test ./internal/server -run '^TestRejoinPresenceCancelsGrace$' -count=1 -v 2>&1) || { printf '%s\n' "$out"; exit 1; }
  printf '%s\n' "$out" | grep -Fq -- '--- PASS: TestRejoinPresenceCancelsGrace' && echo OK
  ```
  → exit 0, output `OK`.
- [ ] **AC6 — The browser-visible 401 envelope copy is byte-identical (R5).** Pass bar: `test -s apps/web/src/app/api/rtc/join-ticket/route.ts && rg -Fq "Session expired or invalid. Please sign in again." apps/web/src/app/api/rtc/join-ticket/route.ts && echo OK` → exit 0, output `OK`.
- [ ] **AC7 — Core's unauthenticated denial string is byte-identical (R5).** Pass bar: `test -s apps/core/internal/server/auth_grpc.go && rg -Fq 'status.Error(codes.Unauthenticated, "invalid or expired token")' apps/core/internal/server/auth_grpc.go && echo OK` → exit 0, output `OK`.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1–AC3 → cd apps/signal && cargo test -p signal --test rtc_disconnect_presence <case> -- --nocapture → exit 0 + marker
AC4–AC5 → cd apps/core && go test ./internal/server -run <case> -count=1 -v → exit 0 + --- PASS:
AC6–AC7 → literal source needles → exit 0 + OK
```

The two named fixture files are absent at cut by design, so AC1–AC5 are necessarily RED until the implementer creates them; that is the fail-closed anchor, not a vacuous green. Cut-time read-only gates: doc-integrity `--quiet` REGRESSION=0, ticket-uniqueness 0 duplicates, ticket-index-order 0 violations, required-sections PASS, scope-clarity `--staged --quiet` REGRESSION=0, session stamp order/future PASS. No box is ticked at cut.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: scoped Rust + Go suites with coverage | <exit 0 + summary> |
| <YYYY-MM-DD> | <QA agent> | Static gate: `go vet ./...` + scoped clippy | <exit 0, no findings> |
| <YYYY-MM-DD> | <backend-lead> | **Code review (QA stage) — grade A or A+** | <per-criterion findings with evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <backend-lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, Status → done> |

## Files touched (TKT-410b)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-410b-signal-disconnect-presence.md | 2026-11-27 | <short SHA at landing> |
| docs/tickets/README.md | 2026-11-27 | <short SHA at landing> |

## Risks / open questions

- The fix touches a presence emit and a workflow consequence but no auth, tenant isolation, schema, or wire format; the full QA-stage code review still applies because the production change may exceed 5 lines and the behavior crosses a service boundary.
- [TKT-207ah](TKT-207ah-presence-bridge.md) R8's degraded-mode disclosure stands: when NATS is unavailable the in-memory publisher does not reach Core, so grace still stops following peers in that interval; this ticket does not change that ruling.
- Foreign uncommitted paths remain in the shared tree at cut; only the two paths in `## Files touched` are staged, and any interleave is escalated rather than reverted.
- No dispatch, pre-flight promotion, ADR change, or push is authorized by this cut; Status stays `draft` and every AC stays unticked.
