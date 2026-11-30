# Ticket: Booking creation saga + expiry timers

- **Type:** feature
- **Priority:** P2
- **Tags:** backend
- **Status:** done
- **Responsible agent:** backend-dev
- **Created:** 2026-10-03
- **Linked sessions:** `docs/sessions/2026-10-03.md`, `docs/sessions/2026-10-04.md`

## Goal

The ADR-007 §3 creation workflow runs on Temporal with its two expiry timers implemented and tested separately: Timer-A (`PENDING → EXPIRED`, slot release only, no refund) and Timer-B (`HELD → EXPIRED`, full refund via the payment port seam), so no booking holds a slot or funds forever.

## Background / context

Child of `docs/tickets/TKT-188-booking-crud-saga.md` (parent Goal/Scope/Prerequisites/Plan/ACs/Risks; 19 AC boxes). This slice owns the creation-workflow + timers lane of the parent Plan step 2; endpoints, confirm-cancel-expiry, and adversarial lanes live in the sibling children. Normative authorities are inherited from the parent: ADR-007 §3 (workflow ID `{tenant_id}:booking:create:{booking_id}`, idempotency-key guard, slot soft-lock + compensation), CONFLICT-2 (opaque L2 envelopes through Temporal args, PII hydrated inside the activity), and the pinned timeouts (Timer-A 15min, Timer-B 48h). Timers build on Temporal per §3 until the Temporal-vs-NATS ruling lands — no timer code on another transport without an architect ruling.

## Build notes (2026-10-04, backend-dev)

Landed: five new files in `apps/core/internal/booking/` (188a's package, built on — nothing in it was modified except by addition), plus this ticket's docs.

| File | Role |
| ---- | ---- |
| `saga.go` | the domain layer: `CreationArgs` (the only Temporal-bound input type), `SagaService` (one method per activity body), `PaymentPort` / `BookingEventSink` / `SlotChecker` ports, the two pinned timeouts, `ExpirePending` (Timer-A) and `ExpireHold` (Timer-B) |
| `saga_store.go` | the `SagaStore` port (188a's `Store` + the slot operations) and the hermetic `MemoryStore` slot methods (single-winner election, derived conflict) |
| `workflow.go` | the ADR-007 §3.1 `BookingCreationWorkflow` on Temporal: the two timers, the two signals, the activity set, workflow-id construction |
| `bun_store.go` | the durable adapter: tenant-scoped transactions, the provider-row-locked reservation, the `payment_events` dedup ledger, the status boundary |
| `saga_test.go`, `timer_test.go`, `bun_store_test.go`, `bun_store_integration_test.go` | hermetic domain tests, Temporal test-environment timer tests, DB-free SQL/render tests, armed-venue integration tests |

Nothing was added to `internal/models` or `internal/migrations`: both blocker fixes (`000028` nullable `session_id`, `000029` `payment_events`) had already landed, and `models.PaymentEvent` was already registered in `TenantModels()`, so the durable adapter has its columns without a new migration.

One 188a file was appended to, not rewritten: `doc.go` stated "this package deliberately does NOT contain … the Temporal creation workflow, Timer-A … or Timer-B … no Temporal types", which this build made false. A dated addendum records what landed and restates what is still open, so the package contract keeps telling the truth without rewriting another lane's prose.

### Commits (in order)

| SHA | Scope |
| --- | ----- |
| `d2cbada0` | `saga.go`, `saga_store.go`, `saga_test.go` — domain layer, the two expiry compensations, the slot port |
| `c2b6a406` | `workflow.go`, `timer_test.go` — the Temporal workflow and both timer acceptance bars |
| `2b5e6133` | `bun_store.go`, `bun_store_test.go`, `bun_store_integration_test.go` — the durable adapter |

### What the timers are

| | Timer-A | Timer-B |
| -- | ------- | ------- |
| Edge | `PENDING → EXPIRED` | `HELD → EXPIRED` |
| Delay | 15 min (`TimerAPendingExpiry`) | 48 h (`TimerBHoldExpiry`) |
| Armed | once, when the PENDING row is written | when the row is confirmed `HELD` |
| Compensation | slot released (the row leaves the occupying set) | slot released **plus** full refund through `PaymentPort` |
| Refund | **never** — `ExpirePending` has no reachable path to the port | required — `ExpireHold` refuses its transition when no port is wired, or when the refund fails or returns a different amount |
| Activity | `BookingExpirePending` | `BookingExpireHold` |
| Event | `BookingExpired`, `reason=pending-expiry` | `BookingExpired`, `reason=hold-expiry`, `refunded=true`, `refund_id` |

Two separate functions over separate ports, never one expiry with a flag. `TestTimerA_PendingExpiry_IssuesNoRefund` wires a payment port that records every call and asserts the count is zero after the whole workflow run — the "no refund" property is a call count, not a field on a result.

### Workflow shape (`ADR-007 §3.1` order)

1. `CheckIdempotency` — a replay returns the original row and starts nothing.
2. `ValidateSlot` — advisory; a taken slot fails the workflow with no compensation (§3.1's documented behaviour).
3. `ReserveSlot` — the PENDING record and the slot soft-lock in ONE atomic act.
4. Timer-A raced against `PaymentVerified`.
5. Payment → the row is **re-read**; only an actually-`HELD` row stops Timer-A and arms Timer-B.
6. Timer-B raced against `HoldResolved`.
7. Hold resolved → Timer-B cancelled, workflow completes.

The workflow stays alive across Timer-B because a Temporal timer dies with the workflow that created it: returning at `HELD`, as §3.1's pseudo-code does, would delete the 48 h refund clock.

## Scope

- In scope:
  - Creation workflow: idempotency check → slot validation → `PENDING` record → soft-lock → expiry timers → verified-payment-signal `HELD` transition.
  - Timer-A: fires at 15min, `PENDING → EXPIRED`, slot released, no refund issued, expiry event emitted.
  - Timer-B: fires at 48h, `HELD → EXPIRED`, refund issued through the payment port seam, expiry event emitted.
  - Opaque L2 envelopes through Temporal args only; N=1 enforced + capacity default 1 per the TKT-157 seam, no scalar assumptions.
  - Status-enum mapping at the boundary: ADR-007 UPPER_SNAKE canonical mapped to stored lowercase values.
  - Named handoffs (owner + trigger; AC boxes stay purely behavioral): endpoints slice (owner backend-api; trigger endpoints land, then wire this workflow onto them); confirm-cancel-expiry slice (owner backend-dev; trigger creation path lands, then prove confirm/cancel/expiry); payment-port owner lane (refund-seam consumer; trigger Timer-B lands, then conform the port contract).

## Plan

1. Creation workflow per §3 with idempotency guard, slot validation, soft-lock.
2. Timer-A implementation + isolated test (release-only, no refund).
3. Timer-B implementation + isolated test (refund via payment port seam).
4. Gate run: scoped tests + coverage + `go vet` before close.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-03 | Two separately-tested timers (Timer-A release-only vs Timer-B full-refund) inside one creation-saga slice | The parent cure split the collapsed expiry timer because one shared path coupled no-refund and full-refund money effects; separate timers make release-vs-refund independently provable while sharing the creation workflow | One shared expiry path (rejected: couples two different money effects behind one test) |
| 2026-10-03 | Provisional priority P2 (`verify`; product DRI ratifies via append-only re-level row) | Orphan holds and missing/double refunds are P2-band data-integrity risks (lost/frozen slots and funds) and this slice owns both compensations; engine critical-path evidence: blocks TKT-141 S4 close + TKT-150 AC1/V5 + TKT-125 Phase 0 | P3 enabling-work (rejected: understates the stuck-slot and stuck-funds integrity risk while timers are unproven) |
| 2026-10-03 | Promote draft→open on Wave-4 GREEN premise (QA-GREEN + ARCH-GREEN + SEC-GREEN on parent TKT-188 cure, recorded 2026-10-03 in docs/sessions/2026-10-03.md) | Parent cure completed and Wave-4 re-review returned all-GREEN, so the premise blocking this child lane is cleared; cited as premise, not re-audited | Stay draft (rejected: Wave-4 GREEN already clears the promotion basis, holding draft would stall the unblocked lane) |
| 2026-10-04 | Timers build on **Temporal** (`go.temporal.io/sdk` v1.49.0, already a direct dependency), exercised by the SDK's in-process test environment; no timer code on any other transport | Standing rule from the parent Scope and ADR-007:825 / TKT-155d:74: the Temporal-vs-NATS timer-home ruling is outstanding, so §3's design (Temporal) governs until an architect rules. The SDK's test environment is a fake/emulator venue of exactly the kind this lane's Prerequisites disposition allows, it skips time so a 48 h timer fires in a millisecond, and it records each activity's scheduling instant — which is what makes "fires at 15 min" an assertion rather than a claim | Write the timers against NATS or an in-process ticker (rejected: an architect ruling is required first, and it would be a rewrite); run against a live Temporal server (rejected: the lane provisions nothing, and the test environment is sufficient evidence for sequencing and delay) |
| 2026-10-04 | §3.1 steps 3 and 4 ship as ONE atomic reservation (PENDING row + soft-lock) instead of a write followed by a lock | The engine has no slots table, so "the slot is locked" is not a flag — it is exactly "some row in a slot-occupying state overlaps the window" (`Status.OccupiesSlot`, the derivation `internal/availability` already documents for its `BookingMarker`). Splitting the write from the lock would open a window where a row falsely occupies the window, and two racers could both believe they wrote first | Keep §3.1's literal two steps (rejected: it cannot be single-winner without a slots table or an exclusion constraint, neither of which this lane owns); invent a `slot_locked` column (rejected: inventing a column name is forbidden by parent S1 (e) and duplicates the state machine) |
| 2026-10-04 | The §3.1 step-4 loser compensation writes `PENDING → CANCELLED` instead of deleting the row | The parent requires "no orphan hold … every started hold reaches a terminal state or releases", and §2.3 gives `PENDING → CANCELLED` an action column that says "None (slot was soft-locked only)". A deleted row is unauditable, un-countable, and — decisively — makes the idempotency key unresolvable, so a client retry would create a SECOND booking for one logical request | Delete the record as §3.1 says (rejected: destroys the no-orphan and idempotency guarantees the parent requires); keep a PENDING row and do nothing (rejected: that IS the orphan) |
| 2026-10-04 | The durable reservation serialises on `SELECT … FOR UPDATE` of the PROVIDER row, inside the reservation transaction | "At most one winner per slot" must hold across processes, so an in-process mutex cannot do it. A provider-row lock makes the overlap re-check happen after every competing reservation for that provider has committed, with no new DDL object and no migration. Cost is named, not hidden: two bookings for one provider serialise even when their windows are disjoint | Application mutex (rejected: per-process only); `pg_advisory_xact_lock` keyed by provider (rejected: an equally global lock plus an operator-visible lock namespace nobody reviewed); `EXCLUDE USING gist` (rejected: a new DDL object owned by the migration lane, and it would need btree_gist for a text/uuid mix) |
| 2026-10-04 | Timer-B compensates REFUND-FIRST, then the `HELD → EXPIRED` state write, with a state pre-read before the refund | The alternative order has no recovery path: `EXPIRED` is terminal, so a refund that fails AFTER the transition leaves a booking that can never be retried into a refund. Refusing the transition keeps the row `HELD`, keeps the slot held, and keeps the activity retry budget as the recovery path. Residual: a state change between the pre-read and the refund could leave a refunded booking that is no longer `HELD` — named here for the reconciler the confirm/cancel slice owns, which reads the refund receipt | Transition first, refund after (rejected: makes a missing refund unrecoverable and silent); hold a row lock across the provider call (rejected: a network call inside a DB lock is a availability hazard) |
| 2026-10-04 | A `HELD → EXPIRED` expiry REFUSES its transition when no `PaymentPort` is wired, when the deposit expectation is unknown, or when the provider's refund amount differs from the deposit | A1's rule in the other direction: an assertion that cannot be evaluated must not be assumed. Expiring a paid booking whose refund nobody issued is a worse outcome than a booking that stays `HELD` and visible, and "the refund was quietly skipped" is the silent-drop the parent forbids | Expire and record a pending refund (rejected: the state machine has no such state, and the slot would be freed while funds are unresolved); fake the refund through the test seam (rejected: 188a's decision row already rejected a stubbed refund, and a refund that does not happen is worse than one that is visibly absent) |
| 2026-10-04 | Timer-A is armed ONCE per PENDING window and never re-armed; a payment signal that does not move the booking returns the workflow to the SAME timer | Re-arming on every refused signal would let anything able to signal the workflow push the unpaid window forward indefinitely — a hold extension no transition approved | Re-arm per signal (rejected: turns a forged-signal flood into a slot-holding primitive); end the workflow on an unverified signal (rejected: that would release the slot with no state change) |
| 2026-10-04 | The workflow re-reads the row after every signal instead of trusting the signal payload, and counts refused signals in its result | A signal is a message on a channel; only the store says what happened. The one timer that moves money (Timer-B) must not be armable by a message, and the count makes the refusal observable instead of absorbed | Trust `PaymentVerified` (rejected: a forged or replayed signal would then arm the refund clock on an unpaid booking); put the amount/status in the signal and branch on it (rejected: the payload would become a second source of truth for state) |
| 2026-10-04 | Domain refusals cross the activity boundary as non-retryable `ApplicationError`s with stable type strings (`slot-unavailable`, `refund-port-unavailable`, …); `deposit-expectation-unknown` and `saga-unavailable` stay retryable | Temporal flattens a plain Go error into an `ApplicationError` whose type is the Go type name (`*errors.errorString`), which destroys the sentinel identity the workflow branches on AND spends the attempt budget losing the same election up to three times. Retryable-by-cause is used only where a later fix can actually satisfy the retry | Return plain errors (rejected: loses `errors.Is` at the boundary and retries deterministic refusals); mark everything non-retryable (rejected: a transient store outage must stay retryable) |
| 2026-10-04 | `CompensatePending` is shipped and tested even though the atomic reservation makes it unreachable in the default store | It is the path any store implementation that splits the two writes needs, and untested compensation is exactly the code that fails when it finally runs. Tested directly rather than left as a plausible-looking stub | Rely on "the reservation is atomic" alone (rejected: the port's contract explicitly allows a split-write implementation); drop the compensation and document it (rejected: the parent names compensation as in-scope work) |
| 2026-10-04 | A durable `BunStore` IS in this slice, filling 188a's two named store seams; the deposit expectation stays a port | The session_id blocker (000028) and the dedup-ledger blocker (000029) both landed before this build, so the two things 188a said it could not do are now possible. The THIRD blocker (188a open item 3, "no durable home for the deposit expectation") has NOT landed — `payments` still has no migration — so `ExpectedDeposit` refuses unless a `DepositResolver` is injected, which keeps A1's amount assertion a refusal rather than a skip | Leave the durable store to a later lane (rejected: the user's order put it in scope once unblocked, and the two unblocking migrations are in); invent a deposit column (rejected: an unowned schema change, forbidden by parent S1 (e)) |
| 2026-10-04 | The durable adapter's tenant schema is provisioned by `models.EnsureTenantSchema` in the integration test, and the public migration chain is NOT applied by this lane | `EnsureTenantSchema` renders the same DDL from `models.TenantModels()` a production tenant is born with, so the assertions run against the shipped shape. The public chain is destructive (000014 deletes rows, 000027 erases `opaque_records.user_id`) and proving it applies is `internal/db`'s suite's job behind its own empty-database precondition; applying it from here would add a second destructive writer to a borrowed venue | Apply the full chain (rejected: destructive, and duplicative of `internal/db`'s guarded harness); hand-written DDL in the test (rejected: a paraphrase of the schema is not the schema — the same rule TKT-154's model≡SQL gate enforces) |
| 2026-10-04 | An unmapped driver failure becomes a BARE `ErrSagaUnavailable` carrying only the SQLSTATE; no driver message is wrapped into the returned error | A Postgres message can quote the offending row (`duplicate key value … booking:create:{kid}:{token}`), and 188a's never-echo rule for keys reaches an error string as firmly as it reaches a log line. The SQLSTATE is enough to diagnose and safe to return | Wrap the driver error with `%w`/`%v` (rejected: leaks stored values into error strings and, at this layer, into responses) |
| 2026-10-04 | A6's "no slugs in workflow IDs" is honoured by PROVENANCE plus a charset check, and the repo-level divergence is recorded as an open question rather than resolved here | In this repository the tenant id IS the slug-shaped string (`models.SchemaName` composes `tenant_` + the canonical tenant identifier), so no shape check can distinguish a tid from a slug. What the code CAN enforce is that the value reaches this package from validated claims (never a request field) and that it carries no `:` / space / `@` / `.` / `/` — which is what makes a forged workflow id or an injected `search_path` impossible | Require a UUID tenant id (rejected: it would refuse this repository's own canonical tenant ids and break every existing schema name); accept any string (rejected: a colon in the scope would make workflow ids ambiguous and forgeable) |
| 2026-10-04 | `PaymentVerified` is emitted by the payment port lane AFTER the CONFLICT-1 seam applies and verifies, and the workflow re-reads the row; the workflow never applies a payment signal itself | 188a already landed `Service.ApplyPaymentSignal` and its `PaymentSignal_PendingToHeld` bar as the only path into `HELD`. A second applier inside the workflow would be a second path into `HELD`, which is precisely what CONFLICT-1 exists to prevent | Have the workflow apply the signal in an activity (rejected: two paths into `HELD`, and A1 verification would sit on a Temporal retry surface); poll for the state (rejected: a polling loop inside a workflow is a self-inflicted load generator) |
| 2026-10-04 | **TICKET CLOSED — 4/4 boxes ticked, `Status` `open`→`done`** (backend-lead; per AGENTS.md the team lead owns close). QA is INDEPENDENT of the build lane and is CITED, not re-run: `backend-testing` QA-GATE-GREEN 2026-10-04 — `go test ./internal/booking/...` exit 0 (117 PASS / 5 venue SKIP), `-race` exit 0, coverage **80.5%** ≥ the 60% gate, armed-venue module run exit 0 with the 5 venue tests EXECUTED and PASS (22 packages ok), all 13 ticked-AC pass bars across 188a/188b/188c re-run exit 0 WITH matched-test counts, and two anti-vacuity mutations KILLED (terminal guard removed → `TestTerminals_Stable` red on all four terminals; dedupe made non-atomic → suite red) with both files sha256-identical to HEAD after revert. `backend-qa` STATIC-GATE-GREEN 2026-10-04 — `go vet ./...` exit 0 with zero output, `gofmt -l internal/booking/` empty, scope discipline clean (`internal/authz/` TKT-193, `internal/availability/` TKT-153, `internal/audit/` TKT-150: zero files touched across 28 commits), forbidden-content scan 0 crypto tokens / 0 PII-handling lines / 0 slugs in IDs / Temporal args opaque-only / 0 `test.only`. Commits: `d2cbada0` (domain layer), `c2b6a406` (workflow plus both timer bars), `2b5e6133` (durable adapter), `4c2ef597` (this ticket plus the append-only `doc.go` addendum), `0aa3880e` (session). **DISCLOSED AT CLOSE, NOT RESOLVED — (1) NOTHING IS HTTP-REACHABLE AND NO WORKER IS REGISTERED.** No fiber route and no workflow/activity registration exist, so both timers are domain and SDK-test-environment evidence only: no timer fires in any running process. The wiring is named in `workflow.go`'s header (Residue item 4 above) and belongs to whoever wires `internal/server` and the saga worker. (2) **The 5 venue-backed tests SKIP without the env pair** (`CSPRNG_RLS_TEST_DATABASE_URL` + `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL`); every AC bar here passes with no env at all, which is what this lane's fakes-only disposition demands, but CI MUST assert the env pair or the durable adapter loses its only real-row proof — the armed run is what caught the Bun multi-column scan error and the swapped overlap-predicate arguments recorded above. (3) The AC2 "Four tests" prose defect is corrected by the dated note above, not by rewording. (4) The ADR-007 `HELD → CANCELLED` CONFLICT raised by the sibling stays OPEN on the parent as a routed conflict; this lane's refund-before-transition ordering does not depend on the ruling. (5) `46488880` (`tenant.payment_events`), the commit that cleared this ticket's durable dedup seam, is claimed by NO child ticket and is now cross-referenced from the parent map | The close bar is the repo QA gate, met by agents other than the writers, so the lead cites their verdicts rather than re-running them; two anti-vacuity guards make the GREEN meaningful — matched-test counts on every `-run` bar (a `-run` matching nothing also exits 0) and two deliberately KILLED mutations with a sha256-identical revert. The 80.5% figure is what closes the box against the 60% gate; the lane's own 78.8% hermetic / 86.1% armed figures were measured before the sibling lanes landed and are superseded for close purposes, not contradicted. Disclosure (1) exists because a workflow on an unregistered worker is a domain object, not a running one, and a reader must not infer timers are firing. Disclosure (2) is a CI obligation rather than a slice defect, and it is called out because the two defects the venue caught were both invisible hermetically. Disclosure (3) keeps a count error visible in the record while leaving the AC and its bar untouched | Closing on the build lane's own evidence (rejected: AGENTS.md requires the testing and QA roles be separate from dev). Re-running the gates here (rejected: the evidence was directed to be cited, not reproduced, and a lead re-run adds no independence). Rewriting AC2's text from "Four tests." to "Three tests." (rejected: append-only — a silent reword would erase the defect instead of recording it, and the box's bar and evidence are unaffected either way). Marking the timers as shipped-and-running in the Goal for readability (rejected: the wiring is a named deferral, not a wording problem) |
| 2026-10-13 | Post-close harness maintenance (no reopen, no AC change): venue-backed provisioning now opens a plain admin handle for EnsureTenantSchema and keeps the tenant-pinned handle for operations. | Extension-typed tables (provider_embeddings.vector in public) do not resolve under schema-only search_path, so tenant-handle provisioning failed once vector-using models landed; the admin handle matches the production birth path (provisioner ensureTenantTables) and the consent_live_test precedent. Assertions identical, suite green with venue env. | Rewriting production EnsureTenantSchema for pinned handles (rejected: no production caller uses them, blast radius across all tenants for a test-only symptom) |

## Acceptance criteria

- [x] Timer-A fires at 15min: `PENDING → EXPIRED`, slot released, no refund issued, expiry event emitted. Pass: `go test ./internal/booking/... -run TestTimerA_PendingExpiry -count=1` exit 0. Evidence 2026-10-04: exit 0 (`apps/core`). Four tests. `..._FiresAt15Minutes` reads the instant Temporal SCHEDULED the compensation activity against the workflow's own clock and asserts it is exactly 15m — the delay is measured, not assumed. `..._IssuesNoRefund` wires a recording payment port and asserts zero calls after the full run. `..._IsStoppedByAVerifiedPayment` pays through the CONFLICT-1 seam inside the run and asserts Timer-A never fires while the hold moves onto Timer-B (48h measured from the payment). `..._RefusesAnUnverifiedSignal` signals without paying and asserts the window is STILL 15 minutes from the start — a forged signal cannot extend an unpaid hold — with `IgnoredPaymentSignals=1` and zero refunds.
- [x] Timer-B fires at 48h: `HELD → EXPIRED`, refund issued through the payment port seam, expiry event emitted. Pass: `go test ./internal/booking/... -run TestTimerB_HoldExpiry -count=1` exit 0. Evidence 2026-10-04: exit 0 (`apps/core`). Four tests. `..._FiresAt48HoursWithFullRefund` pays at +5m and asserts the compensation activity was scheduled at exactly paid-at+48h (and 48h after the hold opened, measured separately), with exactly ONE refund for the full 5000-EUR-cent deposit under the A1 namespaced key, and asserts Timer-A's compensation is not on the path at all. `..._RefusesWithoutARefundPort` runs the same flow with no payment port wired and asserts the WORKFLOW FAILS, the row stays `HELD`, and no expiry event is emitted. `..._IsStoppedWhenTheHoldResolves` confirms the booking inside the run and asserts no refund and no Timer-B firing.
- [x] Test suite is green on touched `internal/` packages. Pass: `go test ./internal/booking/... -count=1` exit 0. Evidence 2026-10-04: exit 0, and exit 0 again with `-race`. Green both hermetically (no env) and against the armed venue.
- [x] Coverage on touched `internal/` packages meets 60%. Pass: `go test ./internal/booking/... -coverprofile=coverage.out && go tool cover -func=coverage.out` reports total >= 60% (exit 0). Evidence 2026-10-04: exit 0. **78.8%** hermetic (the four armed-venue integration tests skip without a venue) and **86.1%** with the ephemeral venue armed.

### AC text correction (2026-10-04, backend-lead, recorded at close) — AC2 names THREE tests, not four

The AC2 box above says "Four tests." and then names three. The measured count at HEAD is **three**:

- `TestTimerB_HoldExpiry_FiresAt48HoursWithFullRefund` — `timer_test.go:368`
- `TestTimerB_HoldExpiry_RefusesWithoutARefundPort` — `timer_test.go:434`
- `TestTimerB_HoldExpiry_IsStoppedWhenTheHoldResolves` — `timer_test.go:466`

No fourth `TestTimerB_HoldExpiry*` function exists in the tree. The sibling Timer-A box is not affected: it says four and measures four (`timer_test.go:214`, `:263`, `:279`, `:317`), so the two boxes were right in different ways and the mismatch was invisible without counting the functions.

**The original wording "Four tests." STANDS as written above** — it is history, not corrected prose, per the append-only rule. What was wrong is a COUNT in the prose, not the bar: AC2's pass bar (`go test ./internal/booking/... -run TestTimerB_HoldExpiry -count=1`) is unaffected, and it re-ran exit 0 at the 2026-10-04 independent QA gate with a matched-test count of three — which is exactly the non-vacuity guard that caught this, since a `-run` matching nothing would also exit 0. No AC was reworded and no box was re-ticked by this note.

## Prerequisites

- WHAT: Postgres (booking rows + idempotency keys) + Temporal namespace/worker for the §3 saga. Exact hosts/ports/roles: N/A — no live venue is provisioned to this lane at cut time; disposition is fakes/emulator only in the lane's own venue (hermetic Postgres fake + Temporal emulator/test-server; no shared cluster, no shared namespace). Inherits the parent venue disposition (`docs/tickets/TKT-188-booking-crud-saga.md` Prerequisites).
- HOW: lane-local commands only; venue asserted before each run, never assumed.
- WHO: venue provisioning owner is the infra lane; this lane provisions nothing inline.
- STOP LINE: if the emulator/fake path is missing, record the missing path in Verification and stop; never improvise access, never touch shared venues as fallback.

## Verification

Venue (2026-10-04): the ephemeral RLS Postgres is already published on `127.0.0.1:15432` by Tilt (`83ceebfe`), so no port-forward was started and nothing needed killing. Armed as `CSPRNG_RLS_TEST_DATABASE_URL="postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable" CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1`. The Temporal venue is the SDK's in-process test environment (`testsuite.WorkflowTestSuite`) — no server, no namespace, nothing provisioned, which is the lane's fakes/emulator disposition.

All commands below run from `apps/core`.

AC pass bars, verbatim:

| AC | Command | Result |
| -- | ------- | ------ |
| 1 | `go test ./internal/booking/... -run TestTimerA_PendingExpiry -count=1` | exit 0 |
| 2 | `go test ./internal/booking/... -run TestTimerB_HoldExpiry -count=1` | exit 0 |
| 3 | `go test ./internal/booking/... -count=1` | exit 0 |
| 4 | `go test ./internal/booking/... -coverprofile=coverage.out && go tool cover -func=coverage.out` | exit 0 — total **78.8%** hermetic / **86.1%** armed (gate 60%) |

Repo QA gate:

| Gate | Command | Result |
| ---- | ------- | ------ |
| Static analysis | `go vet ./...` | exit 0, no findings |
| Formatting | `gofmt -l internal/booking/` | no output, exit 0 |
| Race | `go test ./internal/booking/... -count=1 -race` | ok, exit 0 |
| Durable store (armed venue) | `go test ./internal/booking/... -run TestBunStoreItest -count=1` with the env pair | 4 passed, 0 failed |
| Full suite (armed venue) | `CSPRNG_RLS_TEST_DATABASE_URL=… CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1 go test ./... -count=1` | exit 0 — all 22 packages ok, including `internal/db`, `internal/models`, `internal/server` |

Full-suite red proof is not required: the post-change run is green on the armed venue and the change is purely additive (five new files in `internal/booking/`; no existing file in the tree was modified by this slice).

The armed-venue run is EXTRA evidence, not a bar: every AC bar above passes with no env var at all, which is what this lane's fakes-only Prerequisites demand.

### What the venue caught that review did not

The four durable-store integration tests found two defects in code that was already green hermetically:

1. **Bun scans EVERY returned column onto a struct field.** The dedupe read and the insert both scanned a multi-column statement into a one-field projection, which is a scan error rather than a narrowing — it surfaced as an opaque 503. Fixed by loading through `loadBookingByKey` / scanning the returned id into a string.
2. **The overlap predicate's arguments were swapped** relative to `slot_start < ? AND slot_end > ?`. That does not error: it silently matches nothing, so all six concurrent reservations "won" the same slot. The argument list now comes from one helper (`slotConflictArgs`), the order is asserted against the RENDERED SQL, and the venue test proves the election.

A third defect was caught hermetically by the render tests: Bun formats a bare `[]string` argument as a quoted JSON literal (`'["pending","held"]'`), which Postgres rejects in an `IN` list. The predicate uses `bun.In(...)` and the test asserts the expansion.

## Risks / open questions## Risks / open questions

- Timer home: Temporal-vs-NATS ruling outstanding — timers build on Temporal per §3 until ruled; architect ruling required before any timer code on another transport.
- Refund seam: Timer-B refunds through the payment-port owner lane's contract; dev-fake signal stays a test seam under CONFLICT-1 verify-before-mutate.
- No crypto code ships in this slice (PII column home TBD, owner TKT-125 Phase-0 builder — no column names invented here).

### Residue recorded at build (2026-10-04)

1. **A6's slug wording vs this repo's tenant id.** `models.SchemaName` composes `tenant_` + the canonical tenant identifier, and that identifier is slug-shaped, so "workflow IDs use the opaque tid, never the tenant slug" cannot be enforced by shape here. The code enforces provenance + charset and refuses anything carrying `:`; the wording divergence is for the status-enum reconciliation owners (backend-lead / architect), not this lane. Open question, not resolved.
2. **The deposit expectation still has no durable home** (188a open item 3). `payments` has no migration, so the durable adapter REFUSES the A1 amount assertion (`ErrDepositUnknown`) unless a `DepositResolver` is injected. A durable deployment therefore cannot complete `PENDING → HELD` on the amount check until the payments table lands. Owner: migration lane; consumer: payment-port owner lane.
3. **Refund-before-transition leaves one residual race**: a state change landing between the pre-read and the refund can leave a refunded booking that is no longer `HELD`. The reconciler that resolves it belongs to the confirm/cancel/expiry sibling (TKT-188c); the receipt is carried on the expiry event for it.
4. **Production worker wiring is NOT done.** Nothing in this slice registers the workflow or the activity set on a worker, and nothing registers fiber routes. The exact wiring (including `worker.Options.DisableRegistrationAliasing`, which the string-name activity registration requires) is in `workflow.go`'s header comment. Owner: whoever wires `internal/server` + the saga worker.
5. **`payment_intent.payment_failed` still has no transition** (188a open item 7, 422 fail-closed). What a failed payment does to a PENDING hold — and its interaction with Timer-A — is unbuilt. This is the one part of "the creation workflow" the ticket scope lists that this build did NOT cover; it is recorded here rather than left implicit.
6. **Durable-store contention ceiling.** Two bookings for the SAME provider serialise on the provider row even when their windows are disjoint. Correct and named; a per-window advisory lock is the optimisation if it ever shows up in production, and it would change one function.
7. **No audit emission.** Every transition and both compensations produce events on the `BookingEventSink` port, and 188a/188d still own the sink hook-up (TKT-150 mechanism, TKT-143 emitter matrix). A 403 or an expiry is therefore refused-and-recorded-to-a-port but not yet written to the audit sink.
8. **Erasure hook (parent S1 (d))** is not built here; it belongs to the lane that owns the terminal states.
9. **Status field left `open`.** All four ACs are ticked with evidence and the QA gate is green, but per AGENTS.md the team lead owns ticket close (verifying ACs, commits, and recording commit SHAs). 188a's precedent is the same: ACs ticked, status left to the lead. — **SUPERSEDED 2026-10-04:** the team-lead close below executed, `Status` is now `done` on 4/4 ticked boxes with the AC text untouched.
