<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Temporal LiveSessionWorkflow — session lifecycle as the sessions-table writer

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, workflow, booking
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-04
- **Linked sessions:** `docs/sessions/2026-11-04.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)

## Goal

A Go `LiveSessionWorkflow` in Core (`csprng-saga`) supervises the durable session lifecycle create → join → grace/no-show → end → settle and is the first writer of `tenant.sessions`, so a confirmed booking that reaches its slot materialises a session row (`lobby` → `live` → `ended` with `lobby_entered_at`, `live_started_at`, `ended_at`, `end_reason`) instead of leaving lifecycle timestamps producer-less, while signal room state (JetStream `RoomLifecyclePort`, TKT-207r) and the socket.io hot path stay exactly where ADR-022a D1/D2 put them.

## Background / context

- **Deferred, not rejected.** ADR-022 D6 (Temporal drives lifecycle via gRPC) is superseded by ADR-022a D1/D3; ADR-022a's Context records the 2026-10-14 session ruling: control/lifecycle plane YES but NOT in MVP (correct seam is a Go `LiveSessionWorkflow` in `csprng-saga` supervising create→join→grace/no-show→end→settle; MVP withdrew Temporal-as-caller), signaling hot path NO (in-process socket.io per D2), media path NO, forbidden. Re-entry needs a real caller (ADR-022a Deferred row 6).
- **Scope tension, surfaced not hidden.** ADR-022a says no caller exists; the user directed cutting this work on 2026-11-04 ("cut the tickets for temporal session workflow"). That directive is recorded here as the re-entry authorisation, and it does not waive Deferred row 6's bar: the first AC below names the real caller and its SLO, and implementation stops if that caller cannot be named in code. This ticket does not re-litigate ADR-022a; it builds the deferred seam under the user's trigger and keeps the ADR's boundaries (no hot path, no media path, no `rtc.proto` resurrection — ADR-022a D3).
- **The named follow-up.** TKT-207's Handoffs name the Temporal `LiveSessionWorkflow` follow-up (ADR-022 D6; saga design in temporal-workflows.md §1.6), owner backend-dev (Go/G lane), project-manager cuts. Its recorded entry state ("the `Rtc` service exists once TKT-207d closes") is superseded: TKT-207d closed by removing the contract (ADR-022a D3), so the follow-up calls no `Rtc` service; its re-entry trigger is ADR-022a Deferred row 6.
- **No workflow exists.** `rg -n 'LiveSessionWorkflow' apps` at cut time returns exactly one hit — a comment in `apps/signal/src/rtc/signaling/jetstream_lifecycle.rs:42` stating it is NOT implemented there. There is no Go workflow definition, activity, or caller.
- **The missing writer.** Booking create writes `bookings.session_id` NULL (`apps/core/internal/booking/bun_store.go:606`, insert mentions `session_id` at `:243`); `tenant.sessions` (`apps/core/internal/models/tenant.go:170-185`, `Session` model: `status` `lobby|live|ended`, `lobby_entered_at`, `live_started_at`, `ended_at`, `end_reason` `completed|cancelled|no-show|timeout`, `consent_receipt`) has no producer. TKT-207q (W1, grace-period teardown) records this: the sessions table is a booking-domain record with NO writer.
- **The pattern to mirror.** `apps/core/internal/booking/workflow.go` (`BookingCreationWorkflow`, `WorkflowTypeCreate = "BookingCreation"`, `WorkflowTypeCreate` as task queue, deterministic body, activities by string name via `CreationActivities`, signals `PaymentVerified`/`HoldResolved` re-verified against the store, timers as the only waiting) + `apps/core/internal/booking/saga.go` (domain layer separate from the workflow, ports as interfaces, nil port fails closed). `ExecuteWorkflow` is called from `apps/core/internal/server/booking_grpc.go:159` with `booking.WorkflowTypeCreate` as both task queue and workflow argument.
- **Adjacent, not replaced.** TKT-207r (W2, landed) implements `JetStreamRoomLifecycle` behind `RoomLifecyclePort` (`apps/signal/src/rtc/signaling/mod.rs:47`) — durable room state across signal restarts. That is the signal layer's room state; this ticket owns the Core booking/session control plane. The two layers meet at the session identity, not at the room map.
- **Migration policy.** Read `docs/architecture/migration-policy.md`; concluded not engaged at cut time: this ticket writes existing `tenant.sessions` columns only (no new table/column), so the Go-first chain is not triggered. If implementation needs a new column, the chain engages in that commit and an AC citing it must be added first.
- **2026-11-27 — H2 discharged by addition (PM cutter only).** ADR-052 is now `accepted` (user ruling 2026-11-27, recorded at `docs/adr/ADR-052-live-session-ownership.md:271`), and TKT-207ae / TKT-207aa / TKT-207ab are `done`. TKT-207ab landed the real async-job caller `apps/core/internal/server/live_session_trigger.go` (commits `bd8a08ca`, `ba9d8de4`, `cea2ed58`; closed at `0bb0cb534`): `startLiveSessionWorkflow` calls `starter.ExecuteWorkflow` with the deterministic ID `{tenant}:session:lifecycle:{session_id}` and treats `WorkflowExecutionAlreadyStarted` as success, with one v4 `session_id` minted and recorded on `live_session_trigger_job` before the start. H2 (ADR-052:80) is therefore discharged at the caller anchor: AC10/AC11 below re-point the superseded AC1/AC2 at that landed caller by addition, leaving every original line byte-identical. This note does not tick an AC, promote the ticket, or dispatch the workflow build.

## Scope

- In scope:
  - Go `LiveSessionWorkflow` (function `LiveSessionWorkflow`, workflow type name `LiveSession`) in Core, in the `csprng-saga` namespace, supervising create → join → grace/no-show → end → settle per temporal-workflows.md §1.6 (pre-session → active → post-session, on no-show notify + trigger refund flow).
  - The `tenant.sessions` writer half: insert the row on session create (`status=lobby`, `lobby_entered_at`), update on join (`status=live`, `live_started_at`), and on end (`status=ended`, `ended_at`, `end_reason`), including the no-show edge that resolves the overlap between booking-domain no-show and `sessions.end_reason='no-show'`.
  - End/settlement triggering from the workflow (the post-session compensation), and the recording-consent trigger (§1.6 post-session: close room, trigger recording consent — the consent saga itself, §1.8, is a separate journey; this ticket only triggers it).
  - Signals for join/leave/end (named in Implementation details), timers for grace and no-show, activities via ports mirroring `workflow.go`/`saga.go`, worker registration mirroring `RegisterBookingCreationWorker`, and the Core caller that starts the workflow mirroring `booking_grpc.go:159`.
  - Boundary for every consumed interface: this ticket consumes (a) the booking row (confirmed booking identity + slot window) — the booking lane owns the booking state machine, this ticket only reads the confirmed state and writes the session row; (b) the sessions store — this ticket owns the session write points, no other lane writes `tenant.sessions`; (c) the signal layer's room state via the session identity only — signal owns `RoomLifecyclePort`/JetStream room state (TKT-207r), this ticket never writes it; (d) the payment/refund seam — the payment lane owns money movement, this ticket only triggers the existing refund path on the no-show edge, never calls the port directly.
  - Overrun handling: at slot_end the workflow enforces end-of-session (signal teardown trigger + sessions row end_reason timeout/overrun + settlement input), owning the deadline that signal currently lacks.
- Out of scope / non-goals:
  - The signaling hot path (socket.io offer/answer, ICE, join/leave transport) — ADR-022a D1/D2, forbidden to this ticket.
  - The media path (WebRTC transport, SFU, TURN minting/revocation) — forbidden, not deferred.
  - Resurrecting `proto/csprng/rtc/v1/rtc.proto` or any `Rtc` gRPC service as the executor contract — removed by ADR-022a D3; the frozen proto stays an inert historical artifact.
  - Replacing JetStream room state (`RoomLifecyclePort`, TKT-207r) — adjacent layer, not replaced; no change to `apps/signal/` is in this ticket's close bar.
  - The recording-consent saga body (§1.8) and settlement/payout journeys (§1.4) — triggered only.
  - Any schema change (no new column/table) — see migration-policy conclusion above.

## Reproduction

This is a feature ticket (no defect), so the reproduction is the cut-time probe that the capability is absent; it is run at cut and re-run at implementation as the RED baseline:

**Probe (cut time, repo root):**

```bash
rg -n 'LiveSessionWorkflow' apps
```

**Expected at implementation start:** exit 1 (no workflow definition, activity, or caller).
**Actual (measured 2026-11-04):** exit 0 with exactly one comment hit, `apps/signal/src/rtc/signaling/jetstream_lifecycle.rs:42` ("`LiveSessionWorkflow` (ADR-022 D6) is NOT implemented here"). The comment records the deferral; no Go implementation exists. The brief's expected exit 1 is superseded by this measurement — the absence claim is unchanged (one deferral comment is not a workflow).

## Implementation details

- **Workflow identity (pinned, mirroring `workflow.go`).** Function `LiveSessionWorkflow`; workflow type name constant `WorkflowTypeLiveSession = "LiveSession"` (mirrors `WorkflowTypeCreate = "BookingCreation"`); task queue is the workflow type name, as `booking_grpc.go:159` passes `booking.WorkflowTypeCreate` for both. Go function `LiveSessionWorkflow` (mirrors `BookingCreationWorkflow`). Workflow ID builder `LiveSessionWorkflowID(tenantScope, sessionID)` returning `{tenant_id}:session:lifecycle:{session_id}` per temporal-workflows.md §3 (tenant first, opaque ids only, `:`-bearing scope refused via the existing `ValidateTenantScope`). Registration mirrors `RegisterBookingCreationWorker`: `RegisterWorkflowWithOptions(LiveSessionWorkflow, workflow.RegisterOptions{Name: WorkflowTypeLiveSession})` + `RegisterActivityWithOptions(&LiveSessionActivities{Sessions: sessions}, activity.RegisterOptions{Name: ActivityNamePrefix})` with `ActivityNamePrefix = "LiveSession"`.
- **Stages (pinned from §1.6, mapped to the brief's chain).** Pre-session → `CreateSession` activity (insert `tenant.sessions`, `status=lobby`); Active → wait for the join signal, then `MarkLive` activity (`status=live`, `live_started_at`); grace/no-show → one grace timer and one no-show timer (below); Post-session → `EndSession` activity (`status=ended`, `ended_at`, `end_reason`) then `SettleSession` (trigger refund on the no-show edge via the existing booking settlement seam; trigger recording consent via the §1.8 seam). On no-show: notify + trigger refund flow, per §1.6.
- **Signals (pinned, mirroring `PaymentVerified`/`HoldResolved`).** `SignalSessionJoined = "SessionJoined"`, `SignalSessionLeft = "SessionLeft"`, `SignalSessionEnded = "SessionEnded"`. Each signal carries opaque references only (`TenantScope`, `SessionID`, `BookingID`) — no status, no amount, no PII — and the workflow re-reads the sessions row via `LoadSessionState` before acting, so a forged/replayed signal cannot start/stop anything the store does not confirm (same discipline as `workflow.go` phase A/B).
- **Timers (pinned).** Grace timer: armed when the last participant leaves before `live` (or on leave during `live`), delay `GracePeriod` from the existing `GRACE_PERIOD_DURATION_SECONDS` config value (TKT-207q; `u32`, product-owned, no value invented here — the workflow reads it, never hardcodes it). No-show timer: armed at session create, delay from the booking's slot start + the product no-show bound (named `NoShowBound`, product-owned; never hardcoded). Both are Temporal timers (`workflow.NewTimerWithOptions`), never `time.After`, and a non-advancing signal re-waits on the SAME timer (mirrors Timer-A's re-arm refusal in `workflow.go`).
- **Activities (pinned, mirroring `ActivityXxx` constants).** `LiveSessionCheckIdempotency`, `LiveSessionCreateSession`, `LiveSessionMarkLive`, `LiveSessionLoadSessionState`, `LiveSessionEndSession`, `LiveSessionSettleSession`, `LiveSessionTriggerRecordingConsent` — each a `LiveSessionActivities` method delegating to a `LiveSessionService` domain layer (mirrors `SagaService`), each with `ActivityTimeout = time.Minute` and `ActivityMaxAttempts = 3` (same pins as `workflow.go`). Domain layer takes no Temporal type, so it is testable without a Temporal environment.
- **Sessions-table write points (pinned).** `CreateSession`: insert one row per confirmed booking, `status=lobby`, `lobby_entered_at=workflow.Now`, `booking_id`/`provider_id`/`consumer_id` from the booking row (never invented). `MarkLive`: `status=live`, `live_started_at` (only from `lobby`). `EndSession`: `status=ended`, `ended_at`, `end_reason` ∈ {`completed`,`cancelled`,`no-show`,`timeout`} (the model's existing vocabulary, `tenant.go:183`). Idempotent: a replayed create returns the existing row and starts no timer (mirrors `CheckIdempotency`).
- **Executor seam (pinned boundary).** The workflow's executor seam is Core's own store (sessions writes) plus the existing signal layer's room state keyed by the same session identity. The workflow does NOT call `RoomLifecyclePort` (a Rust trait in `apps/signal/`) and does NOT call any `Rtc` gRPC service. `rtc.proto` is not compiled, registered, or referenced by the new code; `rg -n 'rtc/v1|RtcClient|RtcServer' apps/core/internal` over the new paths returns exit 1.
- **Determinism.** No wall clock, no randomness, no unsorted map iteration over a decision, no direct I/O in the workflow body (mirrors `BookingCreationWorkflow`'s determinism contract). All time reads are `workflow.Now(ctx)`.

## Plan

1. Confirm the caller-naming obligation (AC1): the Core session-start caller that starts this workflow is named in code with its SLO, or implementation stops — no workflow code lands first.
2. Build the domain layer (`LiveSessionService`) mirroring `saga.go`: ports (`SessionStore`, event sink, settlement trigger), the seven activities as methods, nil-port fails closed.
3. Build the workflow body mirroring `workflow.go`: idempotency, create, join-signal wait, mark-live, grace + no-show timers, end, settle, recording-consent trigger; `LiveSessionWorkflowID` + `LiveSessionTimerID` builders.
4. Wire the caller mirroring `booking_grpc.go:159` (`ExecuteWorkflow` with the workflow type name as task queue) and register the worker mirroring `RegisterBookingCreationWorker`; run `go test ./... -coverprofile=coverage.out` in `apps/core` and confirm exit 0.
5. Run `go vet ./...` in `apps/core` and confirm exit 0.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | One parent workflow-design+build ticket (TKT-207z), not a lettered family | No second ticket exists to mirror; the booking precedent (`BookingCreationWorkflow`) is one workflow + one domain layer + one caller, so one ticket carrying all three is the smallest unit with one close bar. A split (workflow build vs sessions-table writer) would put the writer's write points in a ticket whose workflow could not exist without them. | Split into workflow-build + sessions-writer children — rejected: two tickets for one saga, and the writer is the workflow's first activity, not an independent slice. |
| 2026-11-04 | Parentless (no TKT-207 parent) | TKT-207's Handoffs record the follow-up as "Not a TKT-207 child" and Deferred row 6 is an ADR-022a deferral, not a TKT-207 subticket; parenting it under TKT-207 would reopen a parent whose subticket map is closed on the RTC loop. Standalone follow-up, linked by citation. | Parent under TKT-207 — rejected: contradicts the Handoffs' recorded classification and would hold the parent's close hostage to a deferred seam. |
| 2026-11-04 | P3 with band reasoning | README band P3 = "enabling work on an accepted decision — the repo has decided (accepted ADR, user directive) and this ticket builds it while other work waits, but nothing is currently broken." ADR-022a records the deferral as accepted, the user directed the cut on 2026-11-04, and nothing is live-broken (sessions rows are absent, not wrong). P1/P2 would require a live wrong answer or data risk, neither of which holds. | P1/P2 — rejected: no live caller receives a wrong answer today; the absence is the deferral working as recorded. P5+ — rejected: a user-directed re-entry on an accepted seam is not low/no-action work. |
| 2026-11-04 | User directive recorded as re-entry authorisation; caller-naming kept as AC1, not waived | ADR-022a Deferred row 6 requires "a committed caller exists with a named SLO". The user's 2026-11-04 directive authorises cutting (and therefore building) the deferred seam, but it is a directive to cut, not a caller; waiving row 6 would silently reverse the ADR's bar. So the directive authorises the work and AC1 still names the caller/SLO in code, or stops. | Treating the directive as the caller itself — rejected: it would satisfy the letter of "named" with no code behind it. Ignoring the tension — rejected: the brief requires surfacing it. |
| 2026-11-04 | Executor seam is Core's store + signal room state by session identity; `rtc.proto` explicitly not resurrected | ADR-022a D3 removed the `Rtc` contract and D1/D2 moved room lifecycle + TURN minting to socket.io signaling. The workflow's job is the Core control plane (sessions row, timers, settle triggers), which needs no typed RTC contract; the signal layer already owns room state behind `RoomLifecyclePort`. | Resurrecting `rtc.proto` as the executor contract — rejected: reverses ADR-022a D3 and rebuilds a control plane for a caller the schema does not need. Calling `RoomLifecyclePort` from Go — rejected: it is a Rust trait; the cross-language seam is the session identity in the store, not a function call. |
| 2026-11-04 | Reproduction probe records exit 0 (one deferral comment), superseding the brief's expected exit 1 | Measured 2026-11-04: `rg -n 'LiveSessionWorkflow' apps` returns one hit at `jetstream_lifecycle.rs:42`, a comment stating the workflow is NOT implemented. The brief's exit-1 expectation predates that comment landing. The absence claim is unchanged; the honest baseline is one comment, zero Go implementation. | Repeating the brief's exit 1 — rejected: it would put a false baseline in the ticket that the first implementation lane would fail to reproduce. |
| 2026-11-04 | Lifecycle roster uses only defined roles; no supervisor entry | The brief pins the roster (author/cutter project-manager, implementer backend-dev, testing backend-testing, QA backend-qa, closer backend-lead). The Supervisor does not cut or implement; adding it would fabricate attribution. | Adding a supervisor entry — rejected: no supervisor act happened on this ticket. |
| 2026-11-04 | Renamed TKT-309 → TKT-207z under TKT-207 (user ruling 2026-11-04, "the tickets should be under 207"), superseding the standalone TKT-309 cut and the parentless decision above | Lettered children share the parent's numeric ID by design (uniqueness gate excludes them), so the LiveSessionWorkflow — named as TKT-207's Temporal follow-up in its Handoffs — belongs in the 207t-y wave-1 family as the next free letter z (a-y all exist, verified), not as a standalone number. Parent set to TKT-207 with family reasoning; status stays draft. | Keeping standalone TKT-309 — rejected: contradicts the user ruling. |
| 2026-11-04 | Flag slot_end enforcement for overrunning sessions on this ticket (user directive 2026-11-04) | Prevention at booking time is not enforcement at session time: `bookings_slot_no_overlap` stops creating an overlapping booking but does not end a session already live, the join-ticket TTL (600s) is admission freshness not a session deadline, and the grace timer starts only after the last leave — so today nothing auto-terminates a live session at slot_end. The workflow must own overrun handling: at slot_end it enforces end-of-session (signal teardown trigger + `sessions` row `end_reason` `timeout`/`overrun` + settlement input). An unattended overrun is a provider-attention collision with the next booking's separate room, even though the rooms themselves are distinct ids. | Relying on booking-create-time prevention alone — rejected: it prevents a new overlap but never ends the running session. Treating the join-ticket TTL as the deadline — rejected: it bounds admission, not session lifetime. Relying on the grace timer — rejected: it fires only after last leave, so a session with a peer still present never reaches it. |
| 2026-11-27 | Discharge ADR-052 H2 on this draft by addition; AC10/AC11 supersede AC1/AC2 at the close bar, with no status or AC-box change | ADR-052 is `accepted` (user ruling at `ADR-052-live-session-ownership.md:271`) and TKT-207ae/aa/ab are `done`; TKT-207ab landed the real caller at `apps/core/internal/server/live_session_trigger.go` (`bd8a08ca`, `ba9d8de4`, `cea2ed58`), so H2's re-pointing is verifiable state, not future work. By-addition keeps AC1/AC2 and every earlier row byte-identical while AC10/AC11 carry the executable bars and the close-bar supersession (TKT-155g precedent). The minting responsibility split is preserved: the caller mints one v4 `session_id`, records it on `live_session_trigger_job` before `ExecuteWorkflow`, and formats the deterministic workflow ID; the workflow's `CreateSession` consumes that supplied id and writes the first `tenant.sessions` row (ADR-052 D2 steps 3–4, ADR-051 D1 intact). | Leaving stale AC1/AC2 — rejected: they still describe a missing caller and leave H2 open against an accepted ADR. Rewriting AC1/AC2 in place — rejected: it breaks append-only record discipline and destroys the cut-time evidence. Promoting `draft → open` without re-flight — rejected: H2 was a pre-flight trigger and the two read-only lanes must still re-read at one HEAD; this edit only records state and neither promotes nor dispatches. |

## Acceptance criteria

- [ ] AC1 — The real caller and its SLO are named in code: `rg -n 'LiveSessionWorkflow' apps/core/internal/server` returns the `ExecuteWorkflow` call site that starts `LiveSessionWorkflow`, and the call site's comment names the SLO (idempotent start on confirmed-booking slot reach, workflow ID `{tenant}:session:lifecycle:{session_id}`). Command: `rg -n 'ExecuteWorkflow' apps/core/internal/server | rg -i 'session'` → exit 0, ≥1 hit. If no caller can be named, implementation stops and the ticket records the stop.
- [ ] AC2 — The sessions writer exists and is the only writer: `rg -n 'func \(.*LiveSession.*\) (CreateSession|MarkLive|EndSession)' apps/core/internal` returns the three write-point methods. Command: `rg -n 'func \(.*LiveSession.*\) (CreateSession|MarkLive|EndSession)' apps/core/internal` → exit 0, ≥3 hits.
- [ ] AC3 — No hot path: the new Go code imports no socket.io, mediasoup, or TURN surface. Command: `rg -n 'socket\.io|mediasoup|turn_' apps/core/internal/session apps/core/internal/booking --glob '*.go' | rg -v '_test\.go'` → exit 1 (no hits in the new paths).
- [ ] AC4 — No `rtc.proto` resurrection: `rg -n 'rtc/v1|RtcClient|RtcServer|CreateRoom|DestroyRoom' apps/core/internal --glob '*.go' | rg -v 'pb/'` → exit 1 over the new session paths (pre-existing generated stubs under `pb/` excluded by the glob).
- [ ] AC5 — Workflow tests are hermetic: `go test ./apps/core/internal/... -run 'LiveSession' -count=1` → exit 0, ≥1 test passing, with no Temporal server and no database (test environment only).
- [ ] AC6 — Determinism: `rg -n 'time\.After|time\.Sleep|time\.Now\(\)' apps/core/internal/session --glob '*.go' | rg -v '_test\.go'` → exit 1 (the workflow body reads only `workflow.Now`; the domain layer's clock is the injected seam, mirroring `saga.go`'s `clock()`).
- [ ] AC7 — No-show resolves to `end_reason='no-show'`: the domain test for the no-show edge asserts the ended row carries `no-show` and the refund trigger fired. Command: `go test ./apps/core/internal/... -run 'TestLiveSessionNoShow' -count=1 -v` → exit 0, test name present in output.
- [ ] AC8 — JetStream room state untouched by the close bar: `git diff --stat HEAD -- apps/signal` over the implementation commits is empty. Command: `git log --format='%H' --grep='Refs: TKT-207z' | xargs -I{} git diff --stat {}^! -- apps/signal` → exit 0, empty output.
- [ ] AC9 — Slot_end overrun enforcement without peer action: a session still live at slot_end transitions to `ended` with the recorded `end_reason` (`timeout`/`overrun`) and no leave/join signal from any peer. Command: `go test ./apps/core/internal/session -run 'TestLiveSessionSlotEndOverrun' -count=1 -v` → exit 0, test name present in output (test to be created by the implementer in `apps/core/internal/session/live_session_test.go`, advancing the workflow clock past slot_end with no peer signal and asserting `status=ended` plus the recorded `end_reason`).
- [ ] AC10 — Real caller + SLO, **SUPERSEDES AC1 at the close bar** (TKT-155g precedent; AC1 stays byte-identical as history). The landed caller `apps/core/internal/server/live_session_trigger.go` starts `LiveSessionWorkflow` through `starter.ExecuteWorkflow` with `ID: LiveSessionWorkflowID(tenant, sessionID)` = `{tenant}:session:lifecycle:{session_id}` (ADR-051 D4) on the workflow-type task queue `LiveSession`, and classifies `WorkflowExecutionAlreadyStarted` as success: the ADR-051 D3 SLO of an idempotent start on confirmed booking slot reach. State bar: `cd apps/core && rg -n 'LiveSessionWorkflow|WorkflowExecutionAlreadyStarted' internal/server/live_session_trigger.go | head -5` → exit 0, pinned output (4 hits at HEAD):
  ```
  9:// opaque session_id, and starts LiveSessionWorkflow by its deterministic
  429:	if err := startLiveSessionWorkflow(ctx, deps.workflows, workflowID, ch.TenantID.String(), bookingID, sessionID); err != nil {
  448:func startLiveSessionWorkflow(ctx context.Context, starter workflowStarter, workflowID, tenantID string, bookingID, sessionID uuid.UUID) error {
  475:	var exists *serviceerror.WorkflowExecutionAlreadyStarted
  ```
  The requested pattern matches the wrapper name at `:448/:429` and the classifier at `:475`; the literal call is the next line, pinned by companion `cd apps/core && rg -n 'ExecuteWorkflow|WorkflowExecutionAlreadyStarted' internal/server/live_session_trigger.go` → exit 0, pinned output:
  ```
  449:	_, err := starter.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
  475:	var exists *serviceerror.WorkflowExecutionAlreadyStarted
  ```
- [ ] AC11 — Job-supplied `session_id`, **SUPERSEDES AC2 at the close bar** (AC2 stays byte-identical as history). The caller takes the id from the job row instead of minting it at start. State bars (all executed GREEN at HEAD):
  - (a) `cd apps/core && rg -n 'sessionID' internal/server/live_session_trigger.go | rg 'session:lifecycle|SessionID:'` → exit 0, pinned output:
    ```
    257:	workflowID := fmt.Sprintf("%s:session:lifecycle:%s", tenantID, sessionID)
    262:			SessionID:     sessionID,
    455:		SessionID: sessionID.String(),
    ```
  - (b) `cd apps/core && rg -n 'bun:"session_id' internal/models/live_session_trigger_job.go` → exit 0, pinned output:
    ```
    34:	SessionID     uuid.UUID  `bun:"session_id,notnull,type:uuid"`
    ```
  - (c) `cd apps/core && rg -n 'SessionID: sessionID.String\(\)' internal/server/live_session_trigger.go` → exit 0, pinned output `455:		SessionID: sessionID.String(),`.
  The minting split is pinned: the caller mints one v4 id (`uuid.New()`, live_session_trigger.go:256), records it on `live_session_trigger_job` before `ExecuteWorkflow`, and formats the workflow ID; the workflow's `CreateSession` must consume the supplied `liveSessionStartInput.SessionID` for the `tenant.sessions` insert and must never mint a new id at create (ADR-052 D2 steps 3–4, ADR-052 D1 and ADR-051 D1 preserved). Workflow-side close bar (deliverable, not a state claim): `cd apps/core && rg -n 'func \(.*\) CreateSession\(' internal --glob '*.go'` → exit 0 with ≥1 hit plus a negative mint check in that file; at HEAD it is exit 1 because the workflow body is this ticket's build.

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |

## Verification

Cut-time baseline probes actually run (2026-11-04, repo root):

```
rg -n 'LiveSessionWorkflow' apps  → exit 0, 1 hit: apps/signal/src/rtc/signaling/jetstream_lifecycle.rs:42 (deferral comment only)
ls docs/tickets/TKT-207z*  → exit 1 (No such file or directory; TKT-207z free, max existing TKT-308)
rg -n 'session_id' apps/core/internal/booking/bun_store.go  → insert writes session_id NULL (:606), mentioned at :243
node scripts/gate-ticket-uniqueness.mjs  → exit 0 (466 files / 300 IDs, at cut)
node scripts/gate-session-stamp-order.mjs  → exit 0 (1466 stamps, 0 violations)
node scripts/gate-session-stamp-future.mjs  → exit 0 (AHEAD=0)
node scripts/gate-session-filename.mjs  → exit 0
node scripts/gate-ticket-scope-clarity.mjs  → exit 0 (REGRESSION=0)
node scripts/gate-doc-integrity.mjs --quiet  → exit 0 (REGRESSION=0, HISTORICAL-DISCLOSED=287)
```

Migration policy read and concluded not engaged (no schema change; §0 out of scope). Gates re-run after the ticket + README + session edits land; final exit codes are recorded in `## Audit`.

H2 re-pointing bars executed 2026-11-27 at HEAD `0bb0cb5346ec3e5c5da65f394bc13e4219d24419` (state bars — they prove the landed caller, not a completed TKT-207z build; no AC box is ticked and the ticket stays `draft`):

```
AC10 primary  cd apps/core && rg -n 'LiveSessionWorkflow|WorkflowExecutionAlreadyStarted' internal/server/live_session_trigger.go | head -5  → exit 0, GREEN — 4 pinned hits (9, 429, 448, 475)
AC10 pin      cd apps/core && rg -n 'ExecuteWorkflow|WorkflowExecutionAlreadyStarted' internal/server/live_session_trigger.go  → exit 0, GREEN — 2 pinned hits (449 literal starter.ExecuteWorkflow, 475 WorkflowExecutionAlreadyStarted)
AC11a         cd apps/core && rg -n 'sessionID' internal/server/live_session_trigger.go | rg 'session:lifecycle|SessionID:'  → exit 0, GREEN — 3 pinned hits (257 workflow-ID format, 262 job insert SessionID, 455 input SessionID)
AC11b         cd apps/core && rg -n 'bun:"session_id' internal/models/live_session_trigger_job.go  → exit 0, GREEN — 1 pinned hit (34, notnull uuid column)
AC11c         cd apps/core && rg -n 'SessionID: sessionID.String\(\)' internal/server/live_session_trigger.go  → exit 0, GREEN — 1 pinned hit (455)
AC11d (workflow-side close bar)  cd apps/core && rg -n 'func \(.*\) CreateSession\(' internal --glob '*.go'  → exit 1, RED at HEAD — the workflow body is TKT-207z's own deliverable, not a state bar; AC11's create-with-supplied-id clause stays open until that build lands
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | project-manager | Cut: ticket + README row + session section authored, Status draft, P3 | AC1–AC8 written with command pass bars; 7 Decision rows seeded; baseline probes above |

## Files touched (TKT-207z)

- `docs/tickets/TKT-207z-live-session-workflow.md` — the ticket itself (cut 2026-11-04; commit SHA recorded at close)
- `docs/tickets/README.md` — index row for TKT-207z (draft, P3; commit SHA recorded at close)
- `docs/sessions/2026-11-04.md` — cut session section (commit SHA recorded at close)

## Risks / open questions

- **Caller-naming risk (the load-bearing one).** If the Core session-start caller cannot be named with an SLO in code, AC1 stops implementation by design — that is Deferred row 6 working, not a failure. The risk is a ticket that stays draft indefinitely; the mitigation is that the caller is a small, already-patterned seam (`booking_grpc.go:159`).
- **No-show overlap.** Booking-domain no-show vs `sessions.end_reason='no-show'` must resolve to one writer (this workflow). If the booking lane later writes `end_reason` independently, the two writers collide; the Scope boundary names this ticket as the sessions writer to prevent it.
- **Grace/no-show bound values are product-owned.** `GRACE_PERIOD_DURATION_SECONDS` and the no-show bound are named parameters, never hardcoded; inventing a numeric value here would repeat the ADR-022:326 "exact value at implementation" defect.
- **Stale mirrors.** `temporal-workflows.md` §1.6 still scopes pre-session as "setup room" (ADR-022a Deferred row 3 names it); this ticket's Implementation details supersede that phrasing by reference without editing the mirror.
- **Overrun-while-ording.** A session still live at slot_end leaves the provider double-booked in attention terms; the next booking is unaffected mechanically since rooms are distinct ids, so the collision is attention, not room state.
