<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-051 — LiveSessionWorkflow: session lifecycle orchestration as the `tenant.sessions` writer

- **Status:** draft
- **Tags:** backend, security — max 3, most-specific first
- **Date:** 2026-11-23
- **Linked ticket:** `docs/tickets/TKT-207z-live-session-workflow.md` (this ADR must be `accepted` before that ticket implements it)
- **Author:** architect · **Reviewers:** backend-lead, security — the tags name `backend`/`security`; the author is the architect and may not review its own ADR, so `backend-lead` carries the structural/buildability half. No reviewer verdict is recorded at draft; `accepted` is the user's decision alone.

## Purpose

`tenant.sessions` has a schema but no runtime writer: booking creation inserts `bookings.session_id` as NULL (`apps/core/internal/booking/bun_store.go:606-608`), so a confirmed booking that reaches its slot never materializes a lifecycle row and the `lobby` → `live` → `ended` timestamps stay producer-less. Signal holds live room state in JetStream (`RoomLifecyclePort`, TKT-207r), but that is room state, not the tenant's session business record. ADR-022a deferred Temporal for durable RTC sessions with a named re-entry trigger — a real caller (`docs/adr/ADR-022a-rtc-control-plane.md:42`) — and the user's 2026-11-04 directive cut TKT-207z to build that seam. This ADR settles where the durable lifecycle runs, what that orchestrator owns, and exactly where it stops.

## Audience

- **architect:** owns this ADR — the orchestration seam, the ownership boundary against signal and the money seams, and the decision record. Author; cannot review its own ADR.
- **backend-lead:** reviews the `backend` half (buildability) and carries the structural half in place of the authoring architect: the Go workflow shape against `booking/workflow.go`, the worker registration, and the caller/SLO obligation in TKT-207z AC1.
- **security:** reviews the `security` half (exposure and tenant scope): tenant-scoped workflow identity, opaque signal references, re-verification against the sessions row, nil-port fail-closed behavior, and the explicit refusal to reopen join authorization.
- **backend-dev:** implements TKT-207z once this ADR reaches `accepted`.
- **product:** owns the deferred values — the no-show bound, the grace-versus-TURN-TTL interaction, and the overrun `end_reason` vocabulary.
- **project-manager:** owns the ADR index row and its future status mirroring.

## Context

**The table exists; the writer does not.** `apps/core/migrations/000001_init.up.sql:115-127` creates `tenant_template.sessions` with `booking_id`, `provider_id`, `consumer_id`, `status`, `lobby_entered_at`, `live_started_at`, `ended_at`, `end_reason`, `consent_receipt`, and `created_at`. The current Bun model is `apps/core/internal/models/tenant.go:174-188`; its comment at `:171-173` records that the four ID fields are `uuid.UUID` under TKT-148 (the 000001 DDL predates that widening). The model pins `status` to `lobby|live|ended` (`:181`) and `end_reason` to the closed vocabulary `completed|cancelled|no-show|timeout` (`:185`), with `consent_receipt` at `:186`. Booking creation's `insertBooking` writes `session_id` NULL explicitly (`apps/core/internal/booking/bun_store.go:606-608`) because pre-session states have no session row (migration 000028). TKT-207q (W1) records the same fact from the signal side: `tenant.sessions` is a booking-domain record with no writer.

**Absence is measured, not assumed.** `rg -n 'LiveSessionWorkflow' apps` returns exactly one hit, the deferral comment at `apps/signal/src/rtc/signaling/jetstream_lifecycle.rs:42`; there is no Go workflow definition, activity, or caller. This is the cut-time RED baseline recorded in TKT-207z's `## Reproduction`, not an inference from a missing file listing.

**The layering rule is already accepted.** `docs/architecture/temporal-workflows.md:152` states: "Temporal owns the coordination layer; services own the data. Workflow state is minimal … actual domain data lives in Postgres/G, accessed by activities." The same architecture document's §1.6 sketches the pre-session → active → post-session saga, including the no-show notify/refund branch. Signal's `JetStreamRoomLifecycle` behind the Rust trait `RoomLifecyclePort` (`apps/signal/src/rtc/signaling/mod.rs:51`; TKT-207r) makes room state durable across signal restarts, but it holds room state — not the tenant's `sessions` row.

**Authority and re-entry.** ADR-022 D6/D7 (Temporal drives lifecycle through an `Rtc` gRPC control plane) were superseded by ADR-022a D1/D3. `docs/adr/ADR-022a-rtc-control-plane.md:42` records that "Temporal for durable RTC sessions is deferred, not rejected", that the preserved seam is a Go `LiveSessionWorkflow` in `csprng-saga` supervising create → join → grace/no-show → end → settle, and that "re-entry needs a real caller". ADR-022a's Deferred row 6 sharpens that into a committed caller with a named SLO. TKT-207z is the draft implementation ticket; its AC1 turns the row-6 bar into a hard mechanical stop: the Core caller and its SLO must be named in code, and implementation stops if they cannot be. The user's 2026-11-04 directive authorised cutting the work; it is not itself a caller and waives no ADR bar.

**The pattern to mirror is landed code, not a sketch.** `apps/core/internal/booking/workflow.go` carries `BookingCreationWorkflow` (`:351`), the string-name constant `WorkflowTypeCreate = "BookingCreation"` (`:107`), string-named registration (`:94`), a deterministic body whose only clock is `workflow.Now` and only waits are timers or signals (`:29`, `:345`, `:424`), and signals re-verified against the store before acting. Its domain layer `saga.go` declares ports as interfaces and fails closed on a nil port. `apps/core/internal/server/booking_grpc.go:159` calls `ExecuteWorkflow` with `booking.WorkflowTypeCreate` as both the task queue and the workflow argument.

## Decision

**D1 — Build a Go `LiveSessionWorkflow` in Core `csprng-saga` as the first writer of `tenant.sessions`.** It supervises create → join → grace/no-show → end → settle. Reason: the table has a closed schema and no producer (Context), and `docs/architecture/temporal-workflows.md:152` puts durable coordination in Temporal while the domain row stays in Postgres behind activities. The booking saga supplies a proven shape, so this is an extension of an accepted pattern, not a new architecture.

**D2 — Ownership boundary: the workflow owns the `tenant.sessions` row and its lifecycle timers/triggers, and nothing else.** It does not own room lifecycle, TURN mint/revocation, or the socket.io signaling hot path; it meets signal's JetStream room state at the session identity only. No `Rtc` gRPC service is resurrected. Reason: ADR-022a D1/D2 put room lifecycle and TURN with socket.io signaling, and D3 removed the `Rtc` contract; `RoomLifecyclePort` is a Rust trait in `apps/signal/`, so the cross-language seam is the identity in the store, never a Go-to-Rust function call. The workflow writes only `tenant.sessions`; it never calls `RoomLifecyclePort` and never calls an `Rtc` client.

**D3 — Authority: deferred, not rejected; re-entry requires a real caller.** ADR-022a supersedes ADR-022 D6/D7; Temporal for durable RTC sessions remains deferred rather than rejected; the preserved seam is the Go workflow in `csprng-saga`; the re-entry trigger is a committed caller with a named SLO (`docs/adr/ADR-022a-rtc-control-plane.md:42`, Deferred row 6). TKT-207z is a draft implementation ticket under that trigger, and its AC1 must name the caller and SLO in code or implementation stops. This ADR does not waive, reinterpret, or satisfy that bar: no caller exists in code at this draft's date.

**D4 — Identity and idempotency are pinned.** The workflow ID is `{tenant_id}:session:lifecycle:{session_id}` — tenant scope first, opaque ids only, a `:`-bearing scope refused through the existing `ValidateTenantScope`. Registration is string-named, mirroring `apps/core/internal/booking/workflow.go:94,107`. An idempotency check runs at create so a replay returns the existing row and starts no timer. Reason: tenant-first opaque keying is the repo convention, and a replay that re-armed a grace or no-show timer could fire a refund twice.

**D5 — The seven stages and their coverage today.**

| # | Step | State transition / effect | Coverage at this ADR's date |
| - | ---- | ------------------------- | --------------------------- |
| 1 | create / start | workflow started behind idempotency gate | NEW |
| 2 | lobby row insert | `status=lobby`, `lobby_entered_at` | NEW |
| 3 | `SessionJoined` → live | `status=live`, `live_started_at` | PARTIAL — join-ticket mint, signal verification, and room create already exist |
| 4 | grace timer + rejoin via `SessionLeft`/`SessionJoined` | session survives a transient last-leave | MOSTLY COVERED in signal (`GRACE_PERIOD_DURATION_SECONDS` ships as `0` at `apps/signal/env.example:48`, which TKT-207q records as a product-owned TBD meaning immediate teardown); Core timer and signal binding NEW |
| 5 | no-show timer → end | `status=ended`, `end_reason=no-show`, refund trigger | NEW |
| 6 | `SessionEnded` / `slot_end` overrun → end | `status=ended`, `ended_at`, recorded `end_reason` | PARTIAL/NEW — signal teardown and TURN revocation are already signal-owned; the Core end write and the overrun deadline are NEW |
| 7 | settle | trigger recording-consent saga and settlement through existing ports | NEW trigger over existing seams |

**D6 — Mechanics are pinned, and the workflow body stays pure.** All waiting uses Temporal timers (`workflow.NewTimerWithOptions`), never `time.After`; the body uses `workflow.Now` only and performs no direct I/O. Signals carry opaque references only (`TenantScope`, `SessionID`, `BookingID` — no status, amount, or PII) and are re-verified against the sessions row through a load activity before any state change, so a forged or replayed signal cannot start or stop what the store does not confirm. Registration and activities mirror `booking/workflow.go`: string-named workflow and activity registration, `ActivityTimeout = time.Minute`, three attempts, expected-state writes with idempotency keys, and nil ports that fail closed. The domain layer takes no Temporal type so it is testable without a Temporal environment. The namespace is `csprng-saga`. No new column or migration is in scope; if implementation needs one, the Go-first migration policy engages in that commit and an AC citing it must be added first.

**D7 — Settlement is a trigger, never a money call.** At settle the workflow triggers the recording-consent saga (§1.8) and the existing settlement/refund seam (§1.4) through ports; the payment lane owns all money movement. Same boundary on the no-show edge: the workflow records `end_reason=no-show` and triggers the existing refund path, it never calls a payment port directly. The recording-consent saga body and the payout journeys remain separate.

**D8 — Scope boundary: this decides the orchestration seam, not authorization.** It does not reopen ADR-022b or change the join-ticket mint check: the STANDING check remains the only mint-time gate until a separate session-binding decision is made (Deferred row 3). It records no claim that implementation has landed; the ticket is `draft` and no code exists at this date.

## Alternatives rejected

- **JetStream as the orchestrator.** Wrong layer: the KV store holds signal's live room state and cannot run a cross-service saga with compensation and timers. JetStream is not a business-session authority.
- **Resurrect ADR-022 D6/D7's `Rtc` gRPC control plane.** There is no consumer — ADR-022a D3 removed the contract after TKT-207d withdrew the Temporal client and the e2e harness substitute. Rebuilding it would reverse an accepted ruling to reach a `Router` handle the signaling handler already holds in-process.
- **Extend signal/Rust lifecycle to write `tenant.sessions`.** Cross-language ownership violation: signal should not own booking-domain data, and `RoomLifecyclePort` is a Rust trait Core cannot call. It would also split the sessions writer across runtimes.
- **Make `tenant.sessions` a live roster for join authorization.** The table has no room id or participant set and Core has no live roster; ADR-022b's STANDING check is a deliberate mint-time gate, not an accidental gap. Using a lifecycle row as an authz source would invent a roster the schema cannot express.
- **Build a full roster/membership schema in Core.** It duplicates signal's room state and introduces sync failure modes; every divergence becomes an authorization or teardown bug with two competing owners.

## Consequences

**What becomes true.** `tenant.sessions` gains a single writer; a confirmed booking that reaches its slot becomes observable and auditable through `lobby`/`live`/`ended` timestamps and a closed `end_reason`. Workflow history holds minimal state while Postgres holds the domain data, per `docs/architecture/temporal-workflows.md:152`. Booking/session execution gains an operational surface — timers, a worker, and three signals — and a new failure mode: stale session state if signal writes room state but the workflow never observes the corresponding signal. The trust assumption is that signal emits join/leave/end signals truthfully; the workflow re-verifies each against the store but cannot see an unreported room transition.

**What becomes harder.** Every stage now has two owners at a boundary: booking owns the confirmed booking row (the workflow only reads it), signal owns room state, and the payment lane owns money. The no-show edge must resolve to one `end_reason` writer — this workflow — or a second booking-side writer will collide with it. The caller/SLO named in TKT-207z AC1 is a hard prerequisite, so an implementation lane that cannot name it must stop rather than invent one.

**Enforcement surfaces.** The decision is carried mechanically by TKT-207z's acceptance criteria: AC1 (named caller + SLO), AC2 (the sessions-writer methods), AC3 (no signaling hot path), AC4 (no `rtc.proto` resurrection), AC5 (hermetic workflow tests), AC6 (determinism — no `time.After`/`time.Sleep`/`time.Now` in the workflow body), AC7 (no-show `end_reason`), AC8 (signal tree untouched by the close bar), and AC9 (`slot_end` overrun with no peer signal). Migration policy is the guard for D6's no-new-column bound: if a column is needed, the Go-first chain and a new AC land in the same commit.

**Disclosed gate scope.** `scripts/gate-doc-integrity.mjs` parses `docs/sessions/` and `docs/tickets/`, not `docs/adr/`; its green says nothing about this ADR's body. `scripts/gate-adr-review-integrity.mjs` checks the rubric's mechanical half and, for a `draft`, adds no grading requirement. No reviewer verdict or user acceptance has been recorded.

## Deferred

| # | Item | Owner | What it blocks | Trigger to revisit |
| - | ---- | ----- | -------------- | ------------------ |
| 1 | No-show bound value (product-owned; never a hardcoded workflow literal) | product | Pinning the no-show timer delay | Product assignment of the bound |
| 2 | Grace-period versus TURN-TTL ownership (who wins when the grace window overlaps credential expiry) | architect + product | The grace interaction rule | TURN-LIFECYCLE TTL finalization |
| 3 | Session-bound mint authorization (whether a join ticket may be bound to a session identity) | security + backend-lead | Roster binding; any change to ADR-022b's STANDING check | A product decision on the cross-session join threat |
| 4 | Settlement/billing read-model authority — `docs/adr/ADR-048-platform-cqrs-and-billing-read-model.md` is still `draft` and defines no billing read model | product + backend-lead | Which read model the settle trigger may consume | ADR-048 acceptance or a product ruling on the read model |
| 5 | Overrun `end_reason` vocabulary (`timeout` versus a distinct `overrun` value) | backend-lead + product | The D5 step-6 end write | First slot_end overrun implementation |
| 6 | Named real caller and its SLO | backend-lead | TKT-207z AC1 — a hard stop, not a soft deferral | TKT-207z implementation start |

## References

- `docs/tickets/TKT-207z-live-session-workflow.md` — draft implementation ticket; AC1 carries the real-caller/SLO stop, AC2–AC9 carry the boundary's mechanical checks.
- `docs/adr/ADR-022a-rtc-control-plane.md` — supersession authority; `:42` records deferred-not-rejected and the real-caller re-entry; Deferred row 6 names the SLO bar.
- `docs/adr/ADR-022-webrtc-sfu-signaling.md` — the D6/D7 provisions superseded by ADR-022a.
- `docs/adr/ADR-022b-join-ticket-mint-authority.md` — the STANDING join-ticket check this ADR leaves untouched.
- `docs/adr/ADR-048-platform-cqrs-and-billing-read-model.md` — draft; no billing read model yet (Deferred row 4).
- `docs/architecture/temporal-workflows.md:152` — the coordination/data split; §1.6 sketches the pre-session → active → post-session stages.
- `apps/core/migrations/000001_init.up.sql:115-127` — the `sessions` table's original DDL and vocabulary.
- `apps/core/internal/models/tenant.go:171-188` — the Bun `Session` model, UUID widening note, and closed `status`/`end_reason` vocabularies.
- `apps/core/internal/booking/bun_store.go:606-608` — the explicit NULL `session_id` insert.
- `apps/core/internal/booking/workflow.go:29,94,107,351,424` — the workflow pattern mirrored by D4/D6.
- `apps/core/internal/server/booking_grpc.go:159` — the `ExecuteWorkflow` caller pattern mirrored by the D3 caller bar.
- `apps/signal/src/rtc/signaling/jetstream_lifecycle.rs:42` — the recorded deferral comment; no Go implementation.
- `apps/signal/src/rtc/signaling/mod.rs:51` — the Rust `RoomLifecyclePort` trait; the boundary D2 refuses to cross.
- `apps/signal/env.example:48` — the shipped `GRACE_PERIOD_DURATION_SECONDS=0` value (product-owned TBD).
- `docs/tickets/TKT-207q-durable-session.md` and `docs/tickets/TKT-207r-jetstream-adapter.md` — the signal-side grace and room-state owners adjacent to this seam.

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades the ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, with **`B−` as the floor**. Each reviewer grades its own domain's half and names that half; the overall grade is the lowest half grade. Cells are empty pending review; the author does not fill them.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context | <pending review> | <pending review> |
| B — Goal | <pending review> | <pending review> |
| C — Substance | <pending review> | <pending review> |
| D — Alternatives | <pending review> | <pending review> |
| E — Deferred | <pending review> | <pending review> |
| F — Exposure | <pending review> | <pending review> |

**Halves and the overall grade:** backend-lead — buildability half — <pending review>; security — exposure/tenant-scope half — <pending review>. **Overall: <pending review>** (the lowest half grade; the floor is `B−`).

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-23 | architect (author) | Draft cut submitted | Draft submitted to `backend-lead` (buildability half) and `security` (exposure/tenant-scope half) per tags + Audience. No reviewer verdict is recorded; Status stays `draft`. `reviewed` requires ACCEPT rows here; `accepted` is the user's decision alone. |

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-23 | Number this ADR **ADR-051** | ADR-050 is the highest existing ADR. A scan for `ADR-051`/`ADR-051a` across `docs/` returned no claim; the `TKT-051a` hits are a ticket number, not an ADR reservation. Taking 051 disturbs no reservation. | Taking a lower number — collides with an existing ADR. Taking 051a — a lettered suffix is for a verdict-level amendment to an accepted parent, which does not exist here. |
| 2026-11-23 | Tags `backend, security`; reviewers `backend-lead` and `security` | The decision's load-bearing halves are buildability of a Core Go workflow and the tenant-scope/fail-closed posture. The author is the architect and may not review its own ADR, so `backend-lead` carries the structural half; no `architecture` tag therefore routes to the author. | Naming `architect` as a reviewer — forbidden: author may not be its own reviewer. Dropping `security` — the signal-reference and identity boundaries would have no independent reviewer. |
| 2026-11-23 | D1–D2: a Go `LiveSessionWorkflow` in `csprng-saga` as the sole `tenant.sessions` writer; no room lifecycle, TURN, hot path, or `Rtc` gRPC | The table has no writer, the coordination/data split is accepted, and the booking saga supplies a proven shape. ADR-022a D1/D2/D3 locates room state and TURN in signal; `RoomLifecyclePort` is a Rust trait, so the seam is the session identity. | JetStream-as-orchestrator, resurrecting the `Rtc` control plane, extending Rust to write sessions, and a Core roster schema — each rejected with its reason under Alternatives rejected. |
| 2026-11-23 | D3: deferral preserved; the re-entry trigger stays a real caller with an SLO, enforced by TKT-207z AC1 | ADR-022a:42 and Deferred row 6 are the authority. The user's 2026-11-04 directive authorizes cutting the deferred seam but is not a caller; treating it as one would satisfy the letter of "named" with no code behind it. | Waiving row 6 on the strength of the directive — rejected: it silently reverses an ADR bar. Declaring Temporal rejected outright — rejected: ADR-022a defers it explicitly. |
| 2026-11-23 | D5–D7: seven-stage lifecycle with named coverage labels; Temporal-only timers, opaque re-verified signals, idempotent expected-state writes, nil ports fail closed, settlement as a trigger only | The labels are honest about what exists today (join/room create and signal grace already live; the sessions writer, no-show timer, Core bindings, and settle trigger are new). Mirroring `booking/workflow.go` keeps determinism and the caller pattern checkable, and the money boundary stays with the payment lane. | Hardcoding product-owned bounds — rejected: it repeats the ADR-022 "exact value at implementation" defect. Calling a payment port from the workflow — rejected: money movement belongs to the payment lane. |
| 2026-11-23 | D8: this ADR does not reopen ADR-022b or redesign join authorization | The STANDING mint check is deliberate and lives at the signal/Core mint boundary; a lifecycle row is not a roster. Mixing the authz redesign into an orchestration seam would put two decisions in one review. | Reopening ADR-022b in this ADR — rejected: out of scope and owned by a separate decision with a named trigger (Deferred row 3). |
| 2026-11-23 | Add a minimal `draft` index row for ADR-051 in `docs/adr/README.md`, appended without rewriting existing rows or notes | The index is the discovery surface; an ADR absent from it is unreachable by the path a reader uses. The row mirrors the file's own `- **Status:** draft` and sets nothing: `reviewed` needs ACCEPT rows, and `accepted` is the user's alone. | Promoting the row on the author's own submission — rejected: no reviewer verdict exists. Rewriting or reordering existing index rows — rejected: append-only drift discipline. |
