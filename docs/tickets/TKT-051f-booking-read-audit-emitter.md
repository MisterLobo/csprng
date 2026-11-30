<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051f — Booking read-audit emitter (the signed sink for `booking.ReadAuditSink`)

- **Type:** feature
- **Priority:** P4
- **Tags:** security, backend
- **Status:** qa
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, done); backend-testing (testing, done); backend-qa (QA, done); devops-qa (doc-integrity, done); backend-lead (code-review, pending; closer, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-051a](TKT-051a-backend-apis.md) (port owner), [TKT-051g](TKT-051g-core-booking-read-transport.md) (read-path call site), [TKT-051h](TKT-051h-booking-caller-identity-seam.md) (identity seam), [TKT-051i](TKT-051i-gateway-booking-read-leg.md) (gateway read leg), [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) (D30/D30a–D30e)

## Goal

Emit a signed `booking.read` audit record through a concrete `booking.ReadAuditSink` implementation, so the port landed by TKT-051a has a production emitter behind it. This ticket delivers the emitter and its sink only — no read-path wiring, no gRPC service registration, no gateway change, and no tenant or identity resolution.

## Background / context

[ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) splits the read-audit seam explicitly: **the PORT lands in TKT-051a; the EMITTER lands here** (D30d). TKT-051a landed `booking.ReadAuditSink` and `booking.ReadAuditRecord` in `apps/core/internal/booking/identity_port.go:21-32`. The emitter — a signed record producer and a concrete sink — does not exist. `internal/audit/emitter.go` exports `EmitBookingTransition` and `EmitBookingDenied`, and its action list (`:44-53`) has ten booking actions but no `booking.read`.

The observed failure that motivated the original cut is **not** a core refusal code. `BOOKING_READ_AUDIT_UNAVAILABLE` does **not** exist anywhere in `apps/core` (`grep -rn BOOKING_READ_AUDIT_UNAVAILABLE apps/core` returns nothing). It is a **gateway-level mislabel**: `apps/gateway/src/availability/availability.controller.ts` and `apps/gateway/src/booking/booking.controller.ts` translate any upstream failure into that one browser code. The booking read leg (`readBooking`, `booking.controller.ts:272-303`) never calls gRPC at all; it refuses with `BOOKING_NOT_LIVE` or the mislabel. Correcting the gateway is [TKT-051i](TKT-051i-gateway-booking-read-leg.md)'s scope, not this ticket's.

The read path itself — registering `BookingJourneyService`, resolving the tenant scope and caller identity, and calling `booking.Service.Get` — is [TKT-051g](TKT-051g-core-booking-read-transport.md)'s scope. This ticket stops at a sink that provably emits exactly one signed record for a well-formed `ReadAuditRecord` and refuses a record with no actor sub.

Constraints from ADR-039:
- **D30a:** the port is error-returning, so the adapter compiles before the emitter exists and can fail closed. The record carries the action, the server-resolved `Kid`, the causing actor's tenant-local `Sub`, and the `ResourceID` — no PII, no slot instants, no amount.
- **D30c:** `booking.read` is a new action constant. It is **not** a transition: a read has no from/to state, so it must not go through `EmitBookingTransition` (`lookupTransition`, `:113`; out-of-matrix refusal at `:453`).
- **D30d:** the PORT lands in TKT-051a; the EMITTER lands here.
- **D30e:** the refusal is decided before the row is served, and it is the same answer whether or not the row exists. The call-site ordering is TKT-051g's; this ticket's emitter must preserve the property that a missing sub refuses rather than silently emitting an unattributed record.

There is **no relay topic** to add. `audit_log_outbox.event_type` is the fixed literal `"audit.record_created"` (`apps/core/internal/audit/logger.go:419`); the action rides the signed payload, not the outbox event type. The earlier draft's "relay topic" was a defect (blocker T4).

## Scope

- In scope:
  - **(a) Record shape.** Extend `booking.ReadAuditRecord` (`apps/core/internal/booking/identity_port.go:27-32`) with the actor's tenant-local `Sub` that D30a requires, and document that `TenantScope` is the server-resolved `Kid`. **Boundary:** `identity_port.go` is a TKT-051a file. This ticket amends it **additively** (a new field and comments) and does not redefine the port. TKT-051a owns the port declaration; this ticket owns the emitter half.
  - **(b) Action + emitter.** Add `ActionBookingRead = "booking.read"` to the booking action list (`apps/core/internal/audit/emitter.go:44-53`) and add `EmitBookingRead` in the same file. It validates fully before its single `Log` call and derives the actor through `ResolveBookingActorID`.
  - **(c) Concrete sink.** Implement `booking.ReadAuditSink` in **`apps/core/internal/booking/`**, beside `SignedAuditTransitionSink` (`apps/core/internal/booking/audit_adapter.go:135`). It must **not** live in `internal/audit`: `internal/booking` already imports `internal/audit` (`audit_adapter.go:11`), so the reverse import would be a cycle (blocker T6).
  - **(d) Tests.** Unit tests proving the sink emits exactly one signed record with the right action, actor and resource, and refuses a record with an empty sub before any signing call.
- Out of scope / non-goals:
  - `GetBooking` success path, service registration, the read-service field, the tenant-scope resolver, the identity resolver, the D30e call-site ordering, and the production `NewBunStore`/`NewService` composition — all [TKT-051g](TKT-051g-core-booking-read-transport.md).
  - The gateway read leg and its error mapping — [TKT-051i](TKT-051i-gateway-booking-read-leg.md).
  - `bookingconfig.SelectRole` and a concrete `CallerIdentityResolver` — [TKT-051h](TKT-051h-booking-caller-identity-seam.md).
  - Any schema, migration, proto, or frontend change.
  - Any change to `EmitBookingTransition`, `EmitBookingDenied`, the transition matrix, or the outbox `event_type`.

## Implementation details

- **`ReadAuditRecord` (amended, TKT-051a-owned file):**
  - `Action string` — set to `booking.ActionBookingRead` by the caller or by the sink.
  - `ResourceID string` — the booking opaque id.
  - `TenantScope string` — the server-resolved `Kid` (this is the D30a `Kid`; the field name is retained for compatibility).
  - `Sub string` — **new**: the causing actor's tenant-local sub. Empty is a refusal, never a silent unattributed record.
  - No other field is added. No PII, slot instant, amount, provider id, org id, or slug enters the record.
- **`ActionBookingRead`:** `const ActionBookingRead = "booking.read"` in the existing booking action block (`audit/emitter.go:44-53`). It is **not** added to `transitionMatrix`; `EmitBookingTransition` must keep refusing it as out-of-matrix.
- **`EmitBookingRead`:** exported function in `audit/emitter.go` with a validated params shape:
  - `ReadAuditParams{Action string, Kid string, Sub string, ResourceID string}`.
  - Validation order, all before the single `logger.Log`: non-nil logger; `Action == ActionBookingRead`; non-empty `ResourceID`; non-empty `Kid`; non-empty `Sub`.
  - Actor: `ResolveBookingActorID(Kid, Sub)` (`audit/emitter.go:254`) → `Actor{Type: ActorTypeUser, ID: actorID}`.
  - Call: `logger.Log(ctx, ActionBookingRead, actor, Resource{Type: "booking", ID: ResourceID}, WithOutcome("success"))` — **no metadata map**. Passing metadata would enter the closed transition allowlist and is not required by D30a.
  - It does **not** call `EmitBookingTransition` and does **not** emit `booking.read.denied` (`booking/authz.go:133`), which is the denial action.
- **Concrete sink:** `SignedReadAuditSink` in `apps/core/internal/booking/read_audit_sink.go`:
  - `type SignedReadAuditSink struct { Logger audit.AuditLogger }`.
  - `Record(ctx context.Context, rec ReadAuditRecord) error` validates `rec.Sub`, `rec.TenantScope` and `rec.ResourceID` non-empty, defaults `rec.Action` to `audit.ActionBookingRead` when empty, then calls `audit.EmitBookingRead`.
  - Compile-time pin: `var _ ReadAuditSink = (*SignedReadAuditSink)(nil)`.
  - A nil logger or an empty sub returns an error and makes **zero** `Log` calls.
- **Boundary summary:** the emitter and sink are this ticket's. The port declaration and `identity_port.go` are TKT-051a's; the adapter that constructs `SignedReadAuditSink` and calls `Record` before the store read is TKT-051g's. No call site is wired here.
- **Test seams:** use a recording `audit.AuditLogger` (the same pattern the existing audit contract tests use) rather than a live signer or database. Assert the number of `Log` calls, the action string, the derived actor id, and the resource id.

## Plan

1. **backend-dev:** extend `booking.ReadAuditRecord` with `Sub` and the `TenantScope`/`Sub` doc comments in `apps/core/internal/booking/identity_port.go` (additive amendment to a TKT-051a file).
2. **backend-dev:** add `ActionBookingRead` and `EmitBookingRead` to `apps/core/internal/audit/emitter.go`, with full pre-`Log` validation and `ResolveBookingActorID` actor derivation.
3. **backend-dev:** add `SignedReadAuditSink` in `apps/core/internal/booking/read_audit_sink.go` and the compile-time port pin.
4. **backend-dev:** add `TestEmitBookingRead`, `TestReadAuditSinkEmitsExactlyOneSignedRecord`, and `TestReadAuditSinkRefusesEmptySub`.
5. **backend-testing + backend-qa + backend-lead:** QA gate — run the scoped suite with coverage (`cd apps/core && go test ./internal/audit/ ./internal/booking/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`cd apps/core && go vet ./...`), and have the team lead perform the seven-criterion code review (`A` floor) with the grade and per-criterion findings recorded in `## Audit`.
6. **backend-lead:** lead close-out — verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict and commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-10-27 | Cut a dedicated ticket rather than leave the emitter as an unnamed lane deliverable | ADR-039 D30d assigns the emitter to "the booking/audit lane" but no ticket existed, so the work was untracked and the sink stayed unpopulated. A ticket makes it dispatchable and auditable. | Leave unnamed (rejected: the deliverable is invisible to the index and cannot be dispatched or gated) |
| 2026-10-27 | **Pre-flight pass 1 of max 10: HOLD** (two read-only lanes + Supervisor re-verification). Impl-details graded **C−**, below the B− floor. Technical blockers T1–T9 and lifecycle blockers L1–L6 recorded in the next two rows. | Promoting would dispatch a lane whose close bar is a lottery: four of seven ACs have no executable bar and two are unmeetable by construction. Every blocker was re-verified by the Supervisor with executed commands (`grep`, `git show`, `go test`), not taken on a lane's report. | Promote anyway (rejected: bars unsound); fix in-lane (rejected: delegation mandate — a fix lane owns it); silently narrow the scope (rejected: it changes the deliverable the user asked to begin). |
| 2026-10-27 | **Technical blockers (each Supervisor-re-verified):** T1 AC3 unmeetable — `GetBooking` has no success path (`SagaService` has no `Get`; `booking.Service.Get` is unwired), so "served (not refused)" cannot be produced in scope. T2 AC5 unobservable — the adapter holds no store/row-resolution seam. T3 AC4 and `## Verification` vacuous — `TestBookingReadAuditRefused` calls `NewBookingGRPCServer(nil)` and exits at the nil-service branch. T4 AC2 "relay topic" does not exist — `audit_log_outbox.event_type` is the fixed literal `"audit.record_created"` (`logger.go:419`), not the action. T5 AC1 DI path does not exist — `NewBookingGRPCServerWithSeams` has zero callers and `BookingJourneyService` is never registered on the core gRPC server. T6 sink location `internal/audit` is an import cycle — `internal/booking` already imports `internal/audit` (`booking/audit_adapter.go:11`). T7 actor contract unpinned — `AuditLogger.Log` requires `Actor`, `ReadAuditRecord` carries no actor/sub, and ADR-039 D30a names Kid+Sub. T8 one executable bar per AC is missing. T9 Background is false of the tree (next row). | Each bar was run against HEAD where cheap; the module-wide suite was not claimed green. The defect classes are promotion-protocol §2 taxonomy items 3, 5, 7 and 8, not "deliverable absent at HEAD" (§2a). | Checking boxes on partial evidence (rejected: vacuous green). |
| 2026-10-27 | **Observed-error premise falsified.** `BOOKING_READ_AUDIT_UNAVAILABLE` is a gateway-level mislabel of ANY gRPC failure, not a core code: `grep -rn BOOKING_READ_AUDIT_UNAVAILABLE apps/core` returns no hits; the string is emitted by `availability.controller.ts:89` and `booking.controller.ts:138/287`; the booking read leg (`readBooking`) never calls gRPC and refuses with `BOOKING_NOT_LIVE`; availability has no read-audit sink. | The Background's claim that TKT-051a landed "the refusal (`BOOKING_READ_AUDIT_UNAVAILABLE`, 503)" in core is false. Completing this ticket as written would not fix the observed 05:50 error, whose real shape is a gateway error-mapping collapse (transport failure and domain error both become one misleading code). | Keep the false Background (rejected: false of the tree); claim this ticket fixes the observed error (rejected: it does not); quietly re-scope to the gateway mapping without a ticket (rejected: separate deliverable, needs its own record). |
| 2026-10-27 | **Lifecycle blockers:** L1 missing `## Plan` (`TEMPLATE.md:215`, must end with the QA gate + lead close-out), `## Files touched` (`TEMPLATE.md:372`, "MUST include from the outset"), and `## Risks / open questions` (`TEMPLATE.md:408`). L2 `Agents (lifecycle)` is a single owner, not the binding LIST with `(pending)` roles (`TEMPLATE.md:16-20`). L3 no AC carries its own pass bar and four are compound (`TEMPLATE.md:262-269`). L4 tags `audit` and `booking` are outside the README vocabulary (`README.md:5`). L5 parent `TKT-051` is unlinked and absent from its child map. L6 the `TKT-298 → TKT-051f` renumber decision is unrecorded (`AGENTS.md:134`). | Structural gate exits were green only because `TKT-051*` is number-grandfathered (`gate-ticket-required-sections.mjs` skips num<200), so green is not evidence of template compliance. | Treat grandfathering as an exemption (rejected: the AGENTS-IN-LIFECYCLE and AC-standard rules are binding on new tickets regardless of number). |
| 2026-10-27 | **Next step (fix list, pass 2):** (1) user ruling on scope — narrow to the sink + audit decision, or expand to the full booking read path; (2) retarget AC3/AC5 to what is observable in the chosen scope; (3) replace "relay topic" with the action constant name + insertion point; (4) pin the sink package (`internal/booking`, beside `SignedAuditTransitionSink`) and forbid `internal/audit` importing `internal/booking`; (5) pin the actor/record contract and its owner (a TKT-051a file); (6) add `## Plan`, `## Files touched`, `## Risks / open questions`; (7) rewrite the lifecycle roster; (8) fix tags; (9) link parent `TKT-051` and add the child-map row; (10) record the renumber; (11) give every AC one executable pass bar. Promotion (`draft → open`) rides the same commit as the fixes after pass 2 returns ACCEPT. | The fix set has internal dependencies (the AC text depends on the scope ruling), so it is one fix lane's slice, not two. | Dispatch the fix before the user's scope ruling (rejected: the ruling changes the deliverable). |
| 2026-10-27 | **Retarget to AUDIT-ONLY.** The deliverable is now the read-audit sink and emitter only; the served read, transport registration, tenant-scope resolution, identity resolution and the call site are TKT-051g/h/i's scope. | The user authorised the retarget on 2026-10-27. ADR-039 D30d already splits the seam: the PORT is TKT-051a's, the EMITTER is this lane's. The full read path needs three seams that do not exist (a registered `BookingJourneyService`, a tenant-scope resolver, and a concrete identity resolver), so bundling them made AC3 unmeetable and AC5 unobservable in this slice. One ticket = one lane, one close bar. | Keep the full read path in this ticket (rejected: three lanes in one close bar, and the ACs cannot be observed without them); close the ticket instead (rejected: the emitter is a real, independently landable slice). |
| 2026-10-27 | **Technical blockers T1–T9 cleared (pass 2 fix set).** T1/T2 AC3 and AC5 removed; the served-read and ordering ACs move to TKT-051g where the transport exists. T3 the vacuous `TestBookingReadAuditRefused` reference is replaced by `TestReadAuditSinkEmitsExactlyOneSignedRecord` and `TestReadAuditSinkRefusesEmptySub`. T4 "relay topic" removed; the action rides the signed payload and `event_type` stays the fixed literal `"audit.record_created"` (`logger.go:419`). T5 DI/adapter wiring is out of scope and owned by TKT-051g. T6 the sink is pinned to `internal/booking`, beside `SignedAuditTransitionSink` (`audit_adapter.go:135`), because `internal/booking` already imports `internal/audit` (`audit_adapter.go:11`). T7 the actor contract is pinned: `ReadAuditRecord` gains `Sub`, and `EmitBookingRead` derives the actor through `ResolveBookingActorID`. T8 every AC now carries one executable pass bar. T9 the false Background is corrected in place. | Each fix names the blocker it clears, so pass 2 can be re-reviewed against the same list rather than a new narrative. The sink-location and actor-contract fixes are the two that would otherwise produce a wrong or non-compiling implementation. | Leave any blocker unaddressed (rejected: the pass-1 HOLD stands); narrow only the ACs while leaving the old Scope (rejected: Scope and ACs must agree). |
| 2026-10-27 | **Lifecycle blockers L1–L6 cleared (pass 2 fix set).** L1 added `## Plan` ending with the QA gate and lead close-out, `## Files touched (TKT-051f)`, and `## Risks / open questions`. L2 the roster is the full list with `(pending)` roles. L3 every AC is single-outcome with its own command and expected result. L4 tags are `security, backend`, both in the README vocabulary. L5 the parent `TKT-051` is linked and its child map is updated in the same cut. L6 the `TKT-298 → TKT-051f` renumber is recorded in the existing rows and the parent map. | The structural gate's green was grandfathering, not compliance. These six classes are the TEMPLATE's own checklist, and each is now satisfied by construction rather than by prose. | Treat number-grandfathering as a template exemption (rejected: the lifecycle and AC-standard rules bind new tickets regardless of number). |
| 2026-10-27 | **Priority kept at P4, with the pre-200 tension disclosed.** | TKT-051f is numbered below 200, so the 2026-10-03 directive grandfathers it and a `Priority:` line is technically out of scope; the line was carried at the original cut. It is kept at P4 rather than silently re-levelled, because a level change needs its own dated row naming the old level. The sibling tickets carry P3. The doc-integrity gate reports this as HISTORICAL-DISCLOSED, non-blocking. | Delete the line (rejected: it would erase a recorded level without a superseding row); re-level to P3 silently (rejected: the directive forbids a silent retype). |

## Acceptance criteria

- [x] **AC1 — the `booking.read` action constant is declared.** Pass bar: `cd apps/core && grep -nE '^[[:space:]]*ActionBookingRead[[:space:]]*=[[:space:]]*"booking\.read"$' internal/audit/emitter.go` → exit 0, printing the matching line.
- [x] **AC2 — `EmitBookingRead` emits exactly one signed record with the derived actor and resource id.** Pass bar: `cd apps/core && out=$(go test ./internal/audit/ -run 'TestEmitBookingRead' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestEmitBookingRead'` → exit 0 and the PASS line printed.
- [x] **AC3 — `booking.ReadAuditRecord` carries the actor sub D30a requires.** Pass bar: `cd apps/core && grep -nE '^[[:space:]]*Sub[[:space:]]+string' internal/booking/identity_port.go` → exit 0, printing the field line.
- [x] **AC4 — the concrete sink emits exactly one signed record with the right action, actor and resource.** Pass bar: `cd apps/core && out=$(go test ./internal/booking/ -run 'TestReadAuditSinkEmitsExactlyOneSignedRecord' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestReadAuditSinkEmitsExactlyOneSignedRecord'` → exit 0 and the PASS line printed.
- [x] **AC5 — the sink refuses an empty actor sub before any signing call.** Pass bar: `cd apps/core && out=$(go test ./internal/booking/ -run 'TestReadAuditSinkRefusesEmptySub' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestReadAuditSinkRefusesEmptySub'` → exit 0 and the PASS line printed.
- [x] **AC6 — the concrete sink type is declared in `internal/booking`.** Pass bar: `cd apps/core && grep -nE '^type SignedReadAuditSink struct' internal/booking/*.go` → exit 0, printing the declaration line.
- [x] **AC7 — static analysis is clean.** Pass bar: `cd apps/core && go vet ./...` → exit 0, no findings.
- [x] **AC8 — the touched packages' full suites pass.** Pass bar: `cd apps/core && go test ./internal/audit/ ./internal/booking/ -count=1` → exit 0 with an `ok` line for each package.

## AC waivers

None — no acceptance criterion is waived.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```bash
cd apps/core && grep -nE '^[[:space:]]*ActionBookingRead[[:space:]]*=[[:space:]]*"booking\.read"$' internal/audit/emitter.go
cd apps/core && go test ./internal/audit/ -run 'TestEmitBookingRead' -count=1 -v
cd apps/core && grep -nE '^[[:space:]]*Sub[[:space:]]+string' internal/booking/identity_port.go
cd apps/core && go test ./internal/booking/ -run 'TestReadAuditSink' -count=1 -v
cd apps/core && go vet ./...
cd apps/core && go test ./internal/audit/ ./internal/booking/ -count=1
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-27 | supervisor | Pre-flight pass 1 (promotion review): HOLD | Impl-details graded C−; blockers T1–T9 and L1–L6 recorded in the decision log. Not a QA gate. |
| 2026-10-27 | supervisor | Pre-flight pass 2 fix cut (this commit): retarget to audit-only | All T1–T9 and L1–L6 cleared in the decision log; `Status` stays `draft` for the pass-2 review. |
| 2026-10-28 | supervisor | Pre-flight pass 2 review (promotion): ACCEPT | Lane 1 (ACs mechanically checkable): all 8 AC pass bars reference real files/packages, commands valid. Lane 2 (claims): all load-bearing claims confirmed against HEAD 5817d804 (ReadAuditSink/ReadAuditRecord identity_port.go:24-27; 10 booking actions emitter.go:44-53, no ActionBookingRead; event_type "audit.record_created" at logger.go:419; ResolveBookingActorID at emitter.go:254; SignedAuditTransitionSink at audit_adapter.go:137; booking imports audit at audit_adapter.go:11). AC7 `go vet ./...` exit 0; AC8 both pkgs pass. |
| 2026-10-28 | supervisor | Promotion commit | Status draft→open; README index draft→open (README.md:487); parent TKT-051 subticket table draft→open (line 25). |
| 2026-10-28 | backend-dev (sa-0-28afa1cb) | Implementation commit `9cccd5ba` | ActionBookingRead + EmitBookingRead (emitter.go), Sub field (identity_port.go), SignedReadAuditSink (read_audit_sink.go), 3 tests. go test audit 62.2% + booking 82.3% (both ≥60%); go vet exit 0; all 8 ACs PASS. |

## Files touched (TKT-051f)

- `docs/tickets/TKT-051f-booking-read-audit-emitter.md` — retargeted to audit-only, ACs and lifecycle rewritten (this cut; commit SHA recorded at close).
- `docs/tickets/TKT-051g-core-booking-read-transport.md` — cut alongside this retarget (commit SHA recorded at close).
- `docs/tickets/TKT-051h-booking-caller-identity-seam.md` — cut alongside this retarget (commit SHA recorded at close).
- `docs/tickets/TKT-051i-gateway-booking-read-leg.md` — cut alongside this retarget (commit SHA recorded at close).
- `docs/tickets/TKT-051-client-journey-impl.md` — parent map updated for the 051a–051i state (commit SHA recorded at close).
- `docs/tickets/README.md` — index rows added/updated (commit SHA recorded at close).
- **Production code changes (commit 9cccd5ba):** `apps/core/internal/audit/emitter.go` (ActionBookingRead + EmitBookingRead), `apps/core/internal/booking/identity_port.go` (Sub field on ReadAuditRecord), `apps/core/internal/booking/read_audit_sink.go` (new SignedReadAuditSink), `apps/core/internal/audit/read_emitter_test.go` + `apps/core/internal/booking/read_audit_sink_test.go` (3 tests). go test coverage: audit 62.2%, booking 82.3% (≥60%). go vet clean.

## Risks / open questions

- **Risk (shared file).** `apps/core/internal/booking/identity_port.go` is a TKT-051a file. The amendment is additive (one field plus comments), but TKT-051g and TKT-051h also read the same port. Any concurrent edit must be reconciled before the sink lands; the port declaration stays TKT-051a's.
- **Risk (actor sub shape).** `ResolveBookingActorID` refuses email-shaped and canonical-UUID subs (`audit/emitter.go:254-272`). If the platform-admin same-kid read carries a global UUID sub, the emitter refuses — fail-closed and correct per D30a, but TKT-051g must supply the tenant-local sub or the read stays refused.
- **Risk (metadata).** `EmitBookingRead` deliberately passes no metadata. Adding a map would enter the closed transition allowlist and could be refused at runtime; a future need for read metadata must be a separate decision with an allowlist row.
- **Risk (action confusion).** `booking.read` is not a transition and must not be routed through `EmitBookingTransition`; `booking.read.denied` (`booking/authz.go:133`) is the denial action and must not be reused for a successful read.
- **Risk (not wired yet).** This ticket lands a sink, not a read path. Until TKT-051g constructs `SignedReadAuditSink` and calls `Record` before the store read, no production read emits `booking.read`. That is deliberate and is not a defect of this ticket.
- **Open question (gateway mislabel).** The browser-visible `BOOKING_READ_AUDIT_UNAVAILABLE` collapse is real but belongs to TKT-051i. If TKT-051i slips, the observed error remains even after this ticket closes.
