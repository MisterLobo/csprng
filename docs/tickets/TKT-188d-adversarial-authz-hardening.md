# Ticket: Booking adversarial + authZ hardening

- **Type:** feature
- **Priority:** P3
- **Tags:** backend
- **Status:** in-progress
- **Responsible agent:** backend-qa
- **Created:** 2026-10-03
- **Linked sessions:** `docs/sessions/2026-10-03.md`

## Goal

The booking engine is proven under attack and under the wrong caller: concurrent creates and slot races settle cleanly, per-timer compensations hold, illegal transitions are rejected, read views isolate by caller, and every denial and transition calls the audit sink — so the sibling slices cannot close green on happy paths alone.

## Background / context

Child of `docs/tickets/TKT-188-booking-crud-saga.md` (parent Goal/Scope/Prerequisites/Plan/ACs/Risks; 19 AC boxes). This slice owns the adversarial lane of the parent Plan step 3 plus the denial-sink hook-up and read views; happy-path endpoints, creation timers, and confirm/cancel/expiry depth live in the sibling children. Normative authorities are inherited from the parent: A3 caller authZ with the booking-instance matrix skeleton (rows consumer/provider/platform × actions × scope own/other/cross-tenant), read views own-only with other-party keys omitted and platform same-scope access audit-logged, and the emitter-matrix call sites for denials and transitions.

## Scope

- In scope:
  - Concurrent double-create: exactly one row wins the idempotency key under race.
  - Slot race: single-winner election, loser compensates (hold released, slot freed, terminal recorded), no orphan holds.
  - Per-timer expiry compensation: release-only vs refund effects hold per timer.
  - Illegal transitions rejected with regression tests (e.g. confirming a `PENDING` / `EXPIRED` booking).
  - Read views: caller sees only its own booking data, other-party keys omitted; cross-tenant access denied with 403.
  - Denial-sink hook-up: every 403/422 denial and every state transition calls the audit sink call sites named in the parent Risks.
  - No crypto code ships in this slice (PII column home TBD, owner TKT-125 Phase-0 builder — no column names invented here; absence scan owned by the endpoints slice).
  - Named handoffs (owner + trigger; AC boxes stay purely behavioral): endpoints slice (owner backend-api; trigger endpoints land, then attack them here); creation-saga-timers slice (owner backend-dev; trigger timers land, then prove per-timer compensation here); confirm-cancel-expiry slice (owner backend-dev; trigger paths land, then prove illegal-transition rejection here).

## Plan

1. Concurrent-create and slot-race proofs (winner election, loser compensation, no orphans).
2. Per-timer compensation asserts (release-only vs refund).
3. Illegal-transition regression plus read-view isolation (own-only, cross-tenant 403).
4. Denial-sink hook-up asserts plus no-crypto scan; gate run before close.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-03 | Adversarial + authZ + sink hook-up in one QA-owned slice with prefix/regex suite commands | Race, compensation, illegal-transition, view-isolation, and sink proofs share one venue and one attacker mindset; suite-scoped `-run` prefixes keep each box to a single command and a single green-suite outcome | Scatter negative proofs across the happy-path slices (rejected: lets each slice close green without ever running its attacker) |
| 2026-10-03 | Provisional priority P3 (`verify`; product DRI ratifies via append-only re-level row) | Accepted ADR-007 A3 plus the emitter matrix are decided and other work waits on the sink hook-up (blocks TKT-141 S4 close + TKT-150 AC1/V5), but nothing is currently broken — the P3 enabling-work band | P4 hardening-with-no-exposure (rejected: understates that downstream closes wait on the sink hook-up this slice owns, not merely on hardening depth) |
| 2026-10-03 | Promote draft→open on Wave-4 GREEN premise | Parent TKT-188 cure completed and Wave-4 re-review returned QA-GREEN (lane 19/19 + 5/4/4/5 pass) + ARCH-GREEN + SEC-GREEN on 2026-10-03 per `docs/sessions/2026-10-03.md`, cited as premise without re-audit; slice actionable as scoped | Stay draft (rejected: Wave-4 GREEN premise already satisfies the promotion basis) |
| 2026-10-04 | **(Supervisor) DISPATCH `open` -> `in-progress` at work start, owner-executor backend-qa.** Dispatched under user directive "resume 188" as the last TKT-188 child and the one carrying TKT-141's S4-D1 (denial-sink seam hook-up) and S4-D2 (`*-at`/`*-count` key naming), plus the concurrent dedupe-race proof the sibling QA ruled was owed here. Siblings 188a/b/c are built, QA-gated and closed; this lane builds on `internal/booking/` and must not weaken anything they pin. **Recorded because the same flip was OMITTED for 188a/188b/188c** — all three sat at `open` through their entire build and went straight to `done`, so their history carries no `in-progress` state. The convention followed here is `TKT-141:140` and `TKT-150:47`, both of which record `DISPATCH open->in-progress`. | Flipping at dispatch rather than at close is what makes work started legible in a ticket history, and it is the only signal distinguishing a stalled `open` from an active one. Recording the omission here rather than silently reconstructing it in the three closed siblings keeps the append-only record honest. | Dispatch leaving `open` and flip only at close (rejected: reproduces the omission); retroactively insert dispatch rows into 188a/b/c (rejected: they are closed, and a back-dated dispatch row would assert a decision never taken at that time). |

| 2026-10-04 | **(backend-qa) READ-VIEW OMISSION MADE STRUCTURAL: `viewOf` takes the `Caller`, and the other-party keys are omitted by construction rather than by a branch.** `View.OrgID` and `View.CreatedBy` gain `omitempty`; the entitlement is `viewEntitledToOrg`, which is deny-by-default and returns false for an unauthenticated or identity-less caller. `created_by` is omitted UNCONDITIONALLY rather than conditionally: it is a tenant-local identity, the only reader entitled to it already knows it, and a conditional rule is a rule that eventually ships another party's sub. | The parent's read-view rule (TKT-188:42) is "other-party keys OMITTED", and TKT-145:190 gives the reason omission beats nulling: omission is provable by a key scan of the response, while nulling ships the bytes to every client and trusts each to ignore them. Making the CALLER a parameter is what makes the rule unfalsifiable — there is no code path that renders a view without deciding who it is for, so "forgot to omit" is not a state the package can reach. `platform:admin` is NOT entitled to `org_id`: ADR-004 gives support a read-only, audit-logged access, and widening its field set would leak one org's structure to another with no rule of its own. The payment seam passes the zero `Caller` (a signature is not a tenant-local sub), so it is entitled to nothing by default. | Omit `org_id` for consumers only, via a role switch at the read call site (rejected: the switch would have to be re-derived at each new read surface, and the next one would get it wrong); null the field instead (rejected: TKT-145:190's unenforceable-bytes problem); leave `View` un-shaped and shape it in the transport (rejected: the exclusion would live outside the package that owns the rows, and the test would have nothing to assert against). |
| 2026-10-04 | **(backend-qa) THE AUDIT SEAM IS A PORT PLUS A MAPPING, AND THE PACKAGE DOES NOT IMPORT internal/audit.** `audit_seam.go` declares one TKT-143 matrix row per edge this package performs, exposes `AuditTransitionSink`, and requires a `TidResolver` — because the signed emitters REFUSE metadata without an opaque non-slug-shaped `tid` and this repository's kid IS slug-shaped (saga.go `ValidateTenantScope`). No tid → no record + one alert. The mapping is proven against the REAL emitters from a test-only import. | Two reasons, both structural. LAYERING: every other seam here is a port whose implementation another lane owns (BookingEventSink, PaymentPort, HoldResolver, DenialSink), and the denial hook-up already proved the shape — this package CALLS, TKT-150 SIGNS. THE tid: a guessed or substituted tid produces a signed row attributed to a slug, which is the exact failure the negative rule exists to prevent, so the residual is made loud (alert) rather than papered over with a value. The mapping-as-data decision is what lets the contract test compare this package's output with the sink's validators key by key instead of trusting prose. | Call `audit.EmitBookingTransition` directly from the domain layer (rejected: the domain would depend on the signing layer for a type it does not own, and could not be tested without it); mint a tid from the kid (rejected: it is slug-shaped here, so internal/audit's `validateTid` refuses it — that refusal is measured in a test); leave the transitions unaudited and record the gap (rejected: the seam is the deliverable, and a port plus a proven mapping is what the wiring lane needs). |
| 2026-10-04 | **(backend-qa) THE `*-at`/`*-count` ENUMERATION IS DEFINED HERE AND THE ALLOWLIST EDIT IS A NAMED HANDOFF.** Seven keys: five `*-at` (`unpaid_hold_expires_at`, `paid_hold_expires_at`, `sampled_at`, `sample_window_start_at`, `sample_window_end_at`) and two `*-count` (`sample_every_count`, `aggregated_event_count`). `internal/audit` is TKT-150's file and is NOT edited: the two keys this package can populate ride two timer seams, the five sampling keys are named-and-validated here but populated by the sink at aggregation time, and `idempotency_key_ref` plus any refund count are deliberately NOT named (see the alternatives). | TKT-150:60 (H2) requires explicit enumeration with NO OPEN CATEGORIES, and internal/audit enforces exactly that: a non-enumerated `*-at` key is refused with a clearer error than the generic unknown-key rejection. Product's 2026-10-04 D3/S4-D3 ruling left the sampling-provenance NAMES to V3/TKT-188, so naming them here is the assignment, not an intrusion. Widening another lane's closed set from inside a different lane is how two owners end up believing the other changed it — so the edit is handed over with the insertion point per key, and the handoff is EXECUTABLE: the contract test shows the record is accepted today minus the deadline key and refused BY NAME with it. | Name the keys inside `internal/audit` (rejected: not this lane's file, and it would leave TKT-150's owner believing their allowlist grew); pattern-match `*-at` (rejected: that is the open category H2 forbids, and it turns a typo into a signed row); add `refund_attempt_count` (rejected: this package holds no attempt ledger — settlement.go deliberately keeps one refund key per deposit and the durable home is the unmigrated `payments` table, so the count is the PORT's to keep and this package cannot compute it); add `idempotency_key_ref` (rejected: no ticket names it as a requirement, and emitting it would put a key fingerprint on rows with no stated need). |
| 2026-10-04 | **(backend-qa) THE CONTENTION INVARIANT IS "EXACTLY ONE TERMINAL OUTCOME", NOT "EXACTLY ONE TRANSITION", AND TWO OF ITS COSTS ARE STATED INSTEAD OF ASSERTED NAIVELY.** (a) A provider CONFIRM is the one racer that does not end a booking — CONFIRMED has three outgoing §2.3 edges — so the assertion is "one terminal outcome" plus "the slot state agrees with the winner". (b) A refunding edge that LOSES can still have settled its refund: every refunding path refunds BEFORE its write (settlement.go's refund-first ordering), so a loser that pre-read a HELD row refunds and then discovers it lost. | Both were found by running the race rather than by writing the assertion first, and both are properties of the sibling design rather than defects introduced here — settlement.go names (b) itself as "the one case where a settled refund and an un-transitioned row coexist", reported and alerted. Asserting "one transition" would have been a false AC that failed intermittently (it did, 3 of 8 `-race` runs, and the fix was to state the real invariant). (b) is asserted as: at most one refund APPLIED (the per-deposit key), plus the `refund-settled-before-state-write` alert when a refund settled while a non-refunding edge won. | Asserting exactly one transition and "no refund on a confirm winner" (rejected: both are false, and a test that is false 3 runs in 8 is a flaky test, which is worse than a weaker one); making the cancel path's read-and-dispatch atomic (rejected for now: it would turn a legitimate cancel into a 409 and is a re-decision of 188c's dispatch — recorded as residual R-B); ordering the refund AFTER the state write (rejected: that is 188c's recorded refusal-first-decision reversed, and it strands a paid booking's money in EXPIRED with no retry path). |
| 2026-10-04 | **(backend-qa) THE 4 UNMAPPED EDGES ARE MEASURED AGAINST THE REAL EMITTER AND THE TWO GAPS ARE DISTINGUISHED BY HOW THEY FAIL.** `HELD → CANCELLED` has no matrix row at all, so the emitter refuses it for every actor. `PENDING → CANCELLED` driven by the SYSTEM does have a row (matrix row 3) but that row permits a USER actor only, so the emitter ACCEPTS it with a sub and REFUSES it with none — which is precisely why the compensation cannot be recorded: filing it with a sub would attribute a system action to a consumer. | The distinction is the finding, and asserting only "the emitter refuses it" would have been false for the second case (it accepts it when handed a sub). Measuring both directions is what makes the recorded gap precise instead of approximate: one owes an ADR-007 §2.3 ROW, the other owes a matrix ACTOR rule. Both are refused and alerted here rather than guessed into a neighbouring row, and both are handed to the matrix/ADR lane with the measurement attached. | Emit `booking.cancelled` for the paid cancel with `from_state: HELD` (rejected: 188c's own header rejects it — it would claim a `PENDING → CANCELLED` edge with the wrong from-state); attribute the compensation to the consumer (rejected: false attribution in a signed record); add a `slot_lost` trigger (rejected: the closed-12 vocabulary is the matrix lane's, and inventing a token is the open-category failure in a different place). |

| 2026-10-04 | **(backend-lead, TKT-213) FINDING 1 IS SUPERSEDED BY THE STORAGE CONSTRAINT, AND FINDING 2 (the dedupe-before-lock race) IS FIXED. NEITHER CLOSES THIS TICKET.** | Both findings were recorded by `backend-qa`'s static gate as safe-but-wrong; TKT-213 changed the facts under both, so this ticket's own wording is now historical and is superseded by dated cross-reference rather than edited. **Finding 1 — `booking.Service.Create` → `BunStore.Insert` is a bare insert with no provider-row lock and no slot election.** Migration `000030_bookings_slot_exclusion` makes `tenant_template.bookings` and every materialised tenant schema carry `bookings_slot_no_overlap` (`EXCLUDE USING gist (provider_id WITH =, tstzrange(slot_start, slot_end) WITH &&) WHERE status IN ('pending','held','confirmed')`, requiring `btree_gist` 1.8), so **the DB is now the enforcement point, not the missing election**: that path can no longer create an overlapping occupying row, whichever code path wrote it and whatever the isolation level is. What the path still owns is the caller-visible meaning of the refusal, and that is implemented — `mapStoreError` folds SQLSTATE `23P01` to `ErrSlotUnavailable` (NOT `ErrDuplicateKey`, whose documented remedy is to re-read by key and return the original row — the wrong behaviour for a lost slot), and `storeError` answers **409 `SLOT_UNAVAILABLE`** rather than falling through to the fail-closed `default` → 503 `BOOKING_STORE_UNAVAILABLE`. **Finding 2 — the dedupe read ran before the provider lock.** Fixed: `ReservePending` now reads the idempotency key a SECOND time inside `SELECT … FOR UPDATE`, and once a racer holds that lock the winner has committed, so under READ COMMITTED the re-read sees the winner's committed row and a duplicate is handed its original booking instead of being told it lost the slot. The pre-lock read is KEPT, so a replay that already resolved still returns without taking the lock; the cost is that a racer that actually raced pays for the lock. With `000030` live this matters more than it did: a genuine duplicate that missed both reads would hit `23P01` and be misreported as a slot loss. **This ticket's own bar for finding 2 was RAISED** — `TestConcurrent_DupeKeyElectsOneRow/the_saga_converges_every_racer_on_one_row` moved from "refused > 0 is acceptable, log it" to "`refused` must be 0 and every racer must converge", and the raised bar is mutation-proven (deleting the in-lock read turns it red with 5 of 6 racers refused). | Rewriting this ticket's finding text (rejected: it is `backend-qa`'s record, its wording was not wrong at the time, and append-only is the instrument for supersession); marking the findings RESOLVED (rejected: only `database-lead`/QA may close this ticket, and only after its own gates — a `backend-lead` row recording what was implemented is not a close); adding a provider-row election to `Insert` (rejected: the constraint is the enforcement point and a second mechanism there buys nothing a caller can observe); retrying the reservation on `23P01` (rejected: retries a write that was correctly refused and doubles loser traffic on the contended row); dropping the pre-lock dedupe read (rejected: every pure replay would serialise behind the provider row, turning a lock-free fast path into a hot-row queue for the commonest case) |

| 2026-10-04 | **(backend-lead, QA RE-GATE F-1) `bun_store.go:948-957` WAS DEAD TO THE ENTIRE SUITE. IT IS NOW GUARDED BY A LIVE ARMED TEST PLUS A HERMETIC STRUCTURAL ONE, AND NO PRODUCTION CODE CHANGED** | The independent re-gate returned BLOCKED on exactly this, and coverage is the proof rather than an assertion: `bun_store.go:947.3,948.50 numstmt=2 count=1` (the `if` is entered) against `bun_store.go:956.4,957.1 numstmt=1 count=0` — `return lost, nil` was reached by NO test in the package. Deleting the block outright left 6 consecutive armed runs, `go test ./... -count=1` (22/22 ok) and `-race` all green. `TestLostElectionOutcomeReadsOnlyA23P01AsALostSlot` pins the FUNCTION and kills a widening mutation, which is precisely why the gap survived: a function-level guard cannot notice that its call site stopped being called. The branch decides whether a caller refused by the constraint receives `ReserveOutcome{SlotUnavailable: true}` with a NIL error or `ErrSlotUnavailable` as an ERROR — two spellings of one fact, and the `SagaStore` promise ("a lost election is `SlotUnavailable`, not an error") true on one path and false on the other. **MECHANISM: reach the refusal for real, at the DEFAULT isolation level, using a writer that takes no provider lock.** `Service.Create` writes through `BunStore.Insert`, which has no lock and runs no election, so an occupying row can exist for a provider the reservation's own serialisation never waited on; an UNCOMMITTED row is invisible to the in-transaction overlap re-check at any isolation level, so the re-check reads the window free and the insert is the statement the constraint refuses. Ordering is forced rather than timed: the third party commits only after the reservation has parked inside the constraint's wait — observed through its own tagged `application_name` in `pg_stat_activity` — or returned, so both shapes of PostgreSQL's exclusion check are covered and neither passes vacuously. Measured: with `bun_store.go:948-957` deleted, `TestBunStoreItest_ReservePendingReportsAThirdPartyRefusalAsOneLostSlot` fails with "a reservation refused by the constraint reported an ERROR (booking: slot is not available)" and it is one of exactly TWO failures in the armed package; `sha256sum -c` OK, `bun_store.go` = `630f21ef3c33cb9c5bb61a19f9ac23db5b40c978d605dbe5c83262e41a81f53c` before and after. With the block present the same line is `count=1`. A second, hermetic test asserts the fold is WIRED IN, because every venue-backed test in this package SKIPs when no venue is armed and a live-only guard would leave the branch dead on a plain `go test ./...` | Raising the isolation level above READ COMMITTED via a production `sql.TxOptions` field (rejected: TKT-213's rejection of that field STANDS and is not reversed here — the third-party writer reaches the same branch with no seam at all, so the isolation default stays implicit and the design decision stays `database-lead`'s; TKT-213's narrower "unreachable at READ COMMITTED" claim is corrected there by its own dated row); `ALTER ROLE … SET default_transaction_isolation` (rejected: already rejected on the record — affects NEW sessions only, so a pooled connection may or may not pick it up, and a leaked setting would poison sibling tests in one process); a hermetic fake `database/sql` driver feeding a synthetic `23P01` (rejected: it would measure the fake's own plumbing and the ~80 lines of driver it needs, and the branch's real content is that a REAL constraint refusal reaches a real caller); inlining the fold's result (rejected: it makes the loss indistinguishable from a reworded copy of the same logic, and this package's rule is that a named seam with a widening mutation is what keeps the fold narrow); one live test and no hermetic companion (rejected: the venue contract makes every armed test skip, so an unarmed gate would still accept a deleted branch — the structural test is labelled structural in its own doc comment, and it is what closes that gap) |
| 2026-10-04 | **(backend-lead, QA RE-GATE F-2) CORRECTION TO THE MUTATION TABLE ABOVE — ROWS #1 AND #3 NO LONGER SAY WHAT THEY SAY. THE CONSTRAINT ABSORBED THE SLOT-RACE KILL; THE DEDUPE BARS ARE WHAT PROVE THE PROVIDER LOCK** | Supersedes the ATTRIBUTION in anti-vacuity row #1 (which credits the slot-race bars with killing a dropped `FOR UPDATE`) and the REVERT DIGEST in row #3 (`status.go` = `18ac38af…`, which is no longer the file). Neither row is edited; this row names what it replaces. **Measured by QA on 2026-10-04 against the current tree:** dropping `FOR UPDATE` with the constraint present now SURVIVES 60 of 60 runs — `TestConcurrent_SlotRaceElectsExactlyOneWinner` and `TestBunStoreItest_ReservePendingElectsOneWinner` both stay green across 3 × `-count=20`; dropping it AND emptying `models.BookingSlotExclusions` fails in only 2 of 6 batches of 20 (e.g. "8 winners for one slot (losers=0)"), i.e. probabilistically, not deterministically. **What that means is a strengthening, not a gap:** single-winner is now OVER-DETERMINED, enforced by the exclusion constraint AND by the provider-row lock, which is the intended outcome of TKT-213's first decision row ("independent of WHICH code path writes and independent of the isolation level in force"). What it costs is DISCRIMINATING POWER: the slot-race bars have ~0 power against lock removal in isolation, because the constraint catches the overlap they were written to catch. The mutation is still killed, deterministically, by the DEDUPE bars — `TestConcurrent_DupeKeyElectsOneRow` and `TestBunStoreItest_DuplicateIdempotencyRaceReturnsTheOriginalBooking`, 3 of 3 — because the lock is what makes the winner VISIBLE to the in-lock key re-read, and no constraint stands in for that: `23505` is checked while index entries are built and reports the ORIGINAL row, which is a different remedy entirely. So row #1's kill is real and its attribution is now wrong, and the honest statement is "the lock is proven by the dedupe bars; the slot-race bars now measure the invariant as a whole". **The digest:** `status.go` is `dcc85d1cd480e83564c54dfe214d25bc8aae7a04a6c2e416a1a8a200e82cb44f` at HEAD (re-measured by this lane today), not the `18ac38af…` row #3 records; it changed when TKT-213's lane corrected the `OccupiesSlot` doc's ADR-007 citation from §2.2 to §1.2, a comment-only edit that left the ruling untouched. QA re-ran mutation #3 against the current file and it still kills, so only the revert proof is stale, never the finding. Independently confirmed by this lane today: `models.BookingSlotExclusions` carries exactly one entry, which is the mechanical reason every materialised tenant schema has `bookings_slot_no_overlap` and therefore the reason the slot-race bars stopped discriminating | Editing row #1 to name the dedupe bars (rejected: rewriting a proof row is the exact failure the append-only rule exists to prevent — a reader must be able to see that a bar's power changed and when); re-raising the slot-race bars to kill lock removal on their own (rejected: they cannot, and no bar can — with the constraint present the overlap is refused whichever writer got there first, which is the mechanism TKT-213 chose deliberately; a bar that asserted "the LOCK caused this" would be asserting an implementation detail the constraint has legitimately absorbed); leaving row #3's stale digest in place unremarked (rejected: two tickets would carry a revert proof that no longer matches the file, and a later reader would conclude a mutation had leaked); recording F-2 as a defect (rejected: the invariant is genuinely covered and over-determined; only the evidence table's attribution was misleading) |

## Acceptance criteria

- [x] Concurrent creation settles cleanly: one row wins the idempotency key and the slot race elects exactly one winner with loser compensation and no orphan holds. Pass: `go test ./internal/booking/... -run TestConcurrent -count=1` exit 0. **CHECKED 2026-10-04 (backend-qa):** exit 0, **4 top-level tests / 8 subtests, 0 SKIP**, armed venue. `TestConcurrent_SlotRaceElectsExactlyOneWinner` drives 8 goroutines at one window through `SagaService.ReserveSlot` on the ARMED venue with separate connections: 1 winner, 7 `ErrSlotUnavailable`, exactly 1 row in `bookings`, the losers' proposed ids absent (compensating a loser reports `Absent` + released), and the window re-winnable after the winner's `PENDING → CANCELLED` compensation. `TestConcurrent_DupeKeyElectsOneRow` is the sibling-QA obligation (AC-188a-1 does not pin dedupe atomicity — `Service.Create`'s `FindByIdempotencyKey` pre-check satisfies a sequential test): at the STORE, 8 concurrent `Insert`s with one namespaced key give exactly 1 success + 7 `ErrDuplicateKey` (never a 503); at the SAGA, 6 racers with one token converge on one row; at the SERVICE, 6 concurrent creates replay the original row with 0 denials, and another caller's same token is a 409 whose message leaks no id. `TestConcurrent_MemoryDedupeIsAtomicUnderGoroutines` is the `-race` counterpart on the store the rest of the suite uses.
- [x] Per-timer expiry compensation holds: release-only effects on the pending timer and refund effects on the hold timer. Pass: `go test ./internal/booking/... -run TestTimer -count=1` exit 0. **CHECKED 2026-10-04 (backend-qa):** exit 0, **11 top-level tests / 13 subtests, 0 SKIP** (7 of the 11 are 188b's, 4 new). `TestTimerExpiryRacesResolveToExactlyOneTerminalOutcome` races Timer-B against both provider edges AND the consumer cancel on one HELD booking, and Timer-A against the payment signal AND the cancel on one PENDING booking, then asserts exactly one TERMINAL outcome per booking, one lifecycle event per (booking, state), at most one refund APPLIED, and the alert when a refund settled while a non-refunding edge won. `TestTimerANeverRefundsUnderContention` (5 rounds) proves Timer-A's side moves no money even when it races a payment signal; `TestTimerBRefundsExactlyOnceUnderContention` (5 rounds) proves the per-deposit key holds when Timer-B and the reject both try to refund one deposit; `TestTimerExpiryVenueRaceSettlesOneTerminal` repeats the Timer-B race on the ARMED venue across separate transactions. **Two properties needed stating rather than asserting naively, both recorded below:** a provider CONFIRM is the one racer that does not end the booking, and a losing refunding edge can still settle its refund first (settlement.go's refund-first ordering names that cost and alerts it).
- [x] Illegal transitions are rejected with regression tests. Pass: `go test ./internal/booking/... -run TestIllegalTransitions -count=1` exit 0. **CHECKED 2026-10-04 (backend-qa):** exit 0, **5 top-level tests / 91 subtests, 0 SKIP**. `TestIllegalTransitions_PathSweepRefusesEveryUndeclaredEdge` sweeps all 8 §2.3 states × 7 paths with a FRESH fixture per case (sharing one made the sweep lie, because the legal path moves the row) and asserts the one 409 shape, that the message never names the row's state, that the row did not move, and that a refusal touched no seam. `…StoreGuardRefusesNonCanonicalSelfAndTerminalSource` proves the three guard rules in BOTH adapters, hermetic and armed-venue, seeding each row in the source state so the only reason to refuse is the guard. `…EdgeLegalityIsDeclaredByTheDomainPaths` is the honest boundary pin (see residual R-A). `…AbsentRowsAre404NotStateConflicts` keeps 404 and 409 distinct. `…RefusedSeamsAreSilent` re-proves terminal silence across seven paths with the audit sink wired.
- [x] Read views isolate by caller and cross-tenant access is denied with 403. Pass: `go test ./internal/booking/... -run 'Test(ReadViews_OwnOnly|CrossTenant_Forbidden)' -count=1` exit 0. **CHECKED 2026-10-04 (backend-qa):** exit 0, **2 top-level tests / 23 subtests, 0 SKIP**. Omission is asserted on the MARSHALLED BODY's key set, not on the struct — `viewOf` is now caller-shaped (`viewOf(rec, caller)`), so a view cannot be rendered without deciding who it is for, and `org_id` / `created_by` carry `omitempty`: absent for a consumer, another org's admin and platform support; present for the owning provider and its org admin. One subtest asserts the key is absent rather than `"org_id":null`/`""` (TKT-145:190's reasoning, cited). `created_by` is omitted unconditionally — it is an identity and the only entitled reader already knows it. Cross-tenant is proven in three distinct shapes: the enforcer's 403 + exactly one denial payload (all 3 cells × 6 callers); the SERVICE with a store that leaks another tenant's row → 403 `FORBIDDEN_CROSS_TENANT` + exactly one denial and zero refund-port reach; and the correct store → 404 with a body identical to an absent booking and ZERO denials (a denial naming a possibly-absent id is an existence oracle). A create by a foreign-tenant caller is proved to land in the CALLER's own scope and never in the tenant it read.
- [x] Every 403/422 denial and every state transition calls the audit sink call sites. Pass: `go test ./internal/booking/... -run TestAuditSink_CalledOnDenialAndTransition -count=1` exit 0. **CHECKED 2026-10-04 (backend-qa):** exit 0, **1 top-level test / 36 subtests, 0 SKIP**. Eight seam cases (matrix rows 1, 2, 3, 5, 6, 7 and both row-F trigger sources) each drive the real path and assert exactly ONE record carrying the right row/action/trigger/actor-class/coords/opaque tid, the declared deadline key and nothing else. The same records are then measured against `audit.EmitBookingTransition` itself through a recording `audit.AuditLogger` (the interface, so no DB and no Transit): the shape minus its `*-at` key is ACCEPTED, and the `*-at` key is REFUSED BY NAME — the executable form of the S4-D2 handoff. Fail-closed cases: no tid resolver → 0 records + 1 alert; a slug-shaped tid (the kid) → 0 records; a failing sink → 1 alert and the transition still lands; an unwired sink → silence. Denial cardinality is re-asserted over the paths 188c did not cover, and `TestAuditSink_CoreReasonMapping` measures which of this package's 17 reason codes the real emitter accepts today (4 of 17 — the core-4).

## Prerequisites

- WHAT: Postgres (booking rows + idempotency keys) + Temporal namespace/worker reference for race and compensation asserts. Exact hosts/ports/roles: N/A — no live venue is provisioned to this lane at cut time; disposition is fakes/emulator only in the lane's own venue (hermetic Postgres fake + Temporal emulator/test-server; no shared cluster, no shared namespace). Inherits the parent venue disposition (`docs/tickets/TKT-188-booking-crud-saga.md` Prerequisites).
- HOW: lane-local commands only; venue asserted before each run, never assumed.
- WHO: venue provisioning owner is the infra lane; this lane provisions nothing inline.
- STOP LINE: if the emulator/fake path is missing, record the missing path in Verification and stop; never improvise access, never touch shared venues as fallback.

## S4-D1 — the TKT-141 seam list, seam by seam

TKT-141:166 names eight seams. This table is the answer for each: WIRED with the
call site and the test that measures it, NOT APPLICABLE with the evidence, or
BLOCKED with the owner and the trigger.

| TKT-141 seam | Disposition | Evidence / call site |
| --- | --- | --- |
| payment-signal (`PENDING → HELD`, matrix row 2) | **WIRED** | `payment.go` `ApplyPaymentSignal`, after the state write and before the ledger write; `SeamPaymentSignalHeld` carries Timer-B's deadline. Measured by `TestAuditSink_CalledOnDenialAndTransition/row_2…`. |
| confirm / reject (`HELD → CONFIRMED` / `HELD → RELEASED`, rows 5+6) | **WIRED** | `service.go` `providerTransition`, after the state write and before the lifecycle event; the seam is declared on `providerAction` beside the edge, not derived at the call site. |
| timers — Timer-A (`PENDING → EXPIRED`, row 1) and Timer-B (`HELD → EXPIRED`, row 7) | **WIRED** | `saga.go` `ExpirePending` / `ExpireHold`, each AFTER its state write. Every refusal branch (already-terminal, pre-read elsewhere, no refund port, write refused after the refund) reaches no sink — which is what "terminal states emit zero" means for these paths. |
| cancel paths (`PENDING → CANCELLED`, row 3) | **WIRED** | `cancel.go` `cancelFromPending`. |
| cancel paths — the PAID one (`HELD → CANCELLED`) | **BLOCKED — no matrix row** (owner: ADR lane for the §2.3 row, TKT-143/TKT-150 for the matrix row; trigger: the row lands, then the mapping follows) | `cancel.go` `cancelFromHeld` CALLS the seam with the edge it performed, so the miss is refused and alerted (`audit-seam-unmapped`) rather than being silently absent. Measured by `…the_unmapped_edges_are_unrepresentable_in_the_real_matrix/HELD_→_CANCELLED_is_refused_for_every_actor`: the real emitter refuses the pair for any actor. 188c recorded the §2.3 gap; this slice measured its cost. |
| slot-lost compensation (`PENDING → CANCELLED`, system-driven) | **BLOCKED — no actor rule** (owner: TKT-143/TKT-150 matrix lane; trigger: row 3 gains a system actor, or a new row is added) | `saga.go` `CompensatePending` calls the seam with its edge; refused + alerted. Measured: the emitter ACCEPTS the pair with a user sub and REFUSES it with none, so there is no truthful representation — attributing it to the consumer would be false. |
| row-8 quorum-completer + corroborator metadata (`CONFIRMED → COMPLETED`) | **NOT APPLICABLE — not a booking-flow seam** | Three independent proofs in `TestSeamMatrix_Row8QuorumCompleterIsNotABookingFlowSeam`: (1) no seam in the exhaustive mapping declares an edge touching COMPLETED; (2) `transitionEventName(COMPLETED)` returns `""` — the SECOND, independent mapping in this package also has no name for it, while `transitionEventName(CONFIRMED)` does, so the check is not vacuous; (3) COMPLETED is in the closed vocabulary and IS terminal, so the engine can hold such a row and refuse every outgoing edge from it (TKT-143 row 14 is a no-emit row, consistent). The corroborator is a second joiner's id — ADR-007 A7 defers multi-party and TKT-157 owns the 1-N seam, so no corroborator key was invented; a test asserts the enumeration contains none. |
| row-13 human-approver branch (`NO_SHOW → CANCELLED`) | **NOT APPLICABLE — not a booking-flow seam, and the edge is REFUSED** | `TestSeamMatrix_Row13HumanApproverBranchIsNotABookingFlowSeam`: (1) `Service.Cancel` on a NO_SHOW row answers 409 and touches no seam (no money, no event, no audit row) — §2.3 gives the edge but pairs it with a refund ASSESSMENT this package does not apply, and 188c's header says so; (2) no seam claims a NO_SHOW edge and `lookupAuditSeam(SeamConsumerCancel, NO_SHOW, CANCELLED)` yields nothing; (3) no approver key was invented — A3 makes the approver an ACTOR (a tenant-local sub), never metadata. TKT-143:102 is the cite for the row itself. |
| row-F trigger source | **WIRED — derived, not defaulted** | `payment.go`: a VERIFIED `payment_intent.payment_failed` files `payment_intent.payment_failed`; an A1 amount OR currency mismatch on an authenticated success signal files `amount_mismatch`. Measured by `TestSeamMatrix_RowFTriggerSourceIsDerived`, which also pins the three things that must NOT become row F: an UNAUTHENTICATED failure (a forgery, not a provider statement), a MISSING deposit expectation (a platform-side gap, alert-only), and a DUPLICATE delivery (a provider retry is the same fact). |
| cancelledby-forged server derivation | **WIRED (mapped) + structurally unreachable** | `cancelledby-forged` is a core-4 code the real emitter accepts (`TestSeamMatrix_CancelledByForgedIsMappedAndStructurallyUnreachable`), and no call site in this package can raise it: `ServerDerivedCanceller`'s entire input surface is the authenticated `Caller`, and a test re-asserts over every exported request type that no authority field exists. Enforcement is structural, which is the strongest available form; the mapping exists so a future forgery detector has its code. |
| **the signed adapter itself** | **BLOCKED — needs the opaque tid** (owner: TKT-141 wiring lane; trigger: an opaque, non-slug-shaped tenant id is available per scope) | `internal/audit`'s signed emitter requires `metadata.tid` to be present and NOT slug-shaped, and in this repository a kid IS slug-shaped (`saga.go ValidateTenantScope`). So this package defines the port + the mapping and refuses to mint a tid. Measured fail-closed: a wired sink with no resolver emits 0 records + 1 alert; a resolver answering with the kid (`tid-alpha`) emits 0. |

### S4-D1 residuals

- **R-1 (BLOCKED, owner TKT-141 wiring lane):** no `TidResolver` implementation and
  no `AuditTransitionSink` adapter exist yet, so every transition record is
  skipped-and-alerted in a real deployment. Note also that
  `audit.SignedDenialSink` implements `bookingconfig.DenialSink`, NOT this
  package's `DenialSink` — the booking denial adapter is unwritten for the same
  reason (both need the tid).
- **R-2 (BLOCKED, owner TKT-143/TKT-150 matrix lane + ADR lane):** two edges have
  no honest row (`HELD → CANCELLED`; the system-driven compensation). Both are
  refused + alerted, never guessed.
- **R-3 (BLOCKED, owner TKT-150's owner):** the `*-at` allowlist edit. The exact
  insertion point is `allowedAtKeys` in `internal/audit/emitter.go` — it becomes
  `paid_hold_expires_at`, `sample_window_end_at`, `sample_window_start_at`,
  `sampled_at`, `unpaid_hold_expires_at`. `allowedCountKeys` becomes
  `aggregated_event_count`, `sample_every_count`. The contract test inverts from
  "refused by name" to "accepted" when it lands.
- **R-4 (BLOCKED, owner product + security, TKT-150 V2):** 13 of this package's
  17 denial reason codes are EXTENDED codes the emitter does not yet accept
  (`TestAuditSink_CoreReasonMapping` measures the 4 that are). A validation 422
  is therefore deliberately NOT audited: it is a malformed request rather than a
  refused caller, and the codes that would describe it are the ones V2 holds.

## Verification

All commands run from `apps/core` with the ARMED venue
(`CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`
+ `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1`) on 2026-10-04.

### The five AC bars, each with its matched-test count

A `-run` pattern that matches nothing exits 0, so the count is reported with
every bar. **Before this slice, four of the five bars matched ZERO tests** —
measured, not assumed: `TestConcurrent` 0, `TestTimer` 7, `TestIllegalTransitions`
0, `Test(ReadViews_OwnOnly|CrossTenant_Forbidden)` 0,
`TestAuditSink_CalledOnDenialAndTransition` 0.

| Bar | Top-level tests matched | Subtests run (PASS/FAIL/SKIP) | Exit |
| --- | --- | --- | --- |
| `-run TestConcurrent` | 4 | 8 / 8 / 0 / 0 | 0 |
| `-run TestTimer` | 11 (7 from 188b) | 13 / 13 / 0 / 0 | 0 |
| `-run TestIllegalTransitions` | 5 | 91 / 91 / 0 / 0 | 0 |
| `-run 'Test(ReadViews_OwnOnly\|CrossTenant_Forbidden)'` | 2 | 23 / 23 / 0 / 0 | 0 |
| `-run TestAuditSink_CalledOnDenialAndTransition` | 1 | 36 / 36 / 0 / 0 | 0 |

### Gates

- `go test ./internal/booking/... -count=1` (armed venue) — `ok`, 0 SKIP.
- `go test ./internal/booking/... -count=1 -race` (armed venue) — `ok`. Repeated
  **12 times**, all exit 0. The first run failed, and the failure was a real
  over-strong assertion (below), not flakiness left in place.
- `go test ./internal/booking/... -count=1` with NO venue armed — `ok`, 3
  consecutive runs, so the hermetic half stands alone.
- `go test ./... -count=1` (armed venue) — **22/22 packages ok, 0 FAIL**, exit 0.
- `go vet ./...` — exit 0, no output.
- `gofmt -l internal/booking/` — empty.
- Coverage: `go test ./internal/booking/... -coverprofile` + `go tool cover -func`
  → **88.4%** total statements (gate ≥60%).
- Absence scans (both `rg`, exit 1 = zero hits): no crypto primitive in
  `internal/booking/` (`crypto/aes|rsa|ecdsa|argon2|bcrypt|scrypt|ed25519`); no
  invented PII column name in any file this slice added or edited. The one `rg`
  hit for `"email"`/`"phone"`/`"address"`/`"notes"` is
  `audit_meta_keys.go`'s mirrored NEVER-LIST — the banned substrings themselves,
  which is the rule, not a column.
- Files touched: `apps/core/internal/booking/` only, plus this ticket and the
  session log. **Zero files** in `internal/authz/`, `internal/availability/` or
  `internal/audit/` (confirmed against `git status`).

#### Re-measured 2026-10-04 (backend-lead) — after the F-1 fix

The numbers above are the original lane's and are left as written. This is the
re-measurement on the tree that carries `lost_election_call_site_test.go`, so
that a reader comparing the two sees the delta rather than having to recompute
it. Venue: the dedicated scratch cluster on **port 15432**
(`postgres://csprngtest_app@localhost:15432/csprngtest?sslmode=disable`,
asserted `NOSUPERUSER` + `NOBYPASSRLS`), armed via
`CSPRNG_RLS_TEST_DATABASE_URL` + `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1`.

| Gate | Result |
| --- | --- |
| `go build ./...` / `go vet ./...` | clean, no output |
| `gofmt -l internal/booking/` | empty |
| `go test ./internal/booking/... -count=1` (armed) | `ok` — **163 top-level / 497 subtests, 0 SKIP, 0 FAIL** (was 161/497: the delta is exactly the two new tests, which add no subtests) |
| `go test ./internal/booking/... -race -count=1` (armed) | `ok`, **0 `DATA RACE`** |
| the two new tests alone, `-count=20` (armed) | `ok` — 20 consecutive passes, so the ordered third-party handshake is not timing-flaky |
| the two new tests alone, unarmed | armed one SKIPs (the venue contract), hermetic one PASSES — which is the point of shipping both |
| `go test ./... -count=1` (armed) | **22/22 packages ok**, exit 0 |
| `npx nx run core:test` | **green** on the 5432 default-provisioning path (`Successfully ran target test for project core`, 22.2s). The new armed test also passes `-count=3` against that venue, so it is not venue-specific |
| Coverage `internal/booking` | **89.1%** (was 88.9% at QA's re-gate, 88.4% in the list above) — gate ≥60% |
| Coverage `internal/models` | **81.6%** — gate ≥60% |
| **The call site, the thing F-1 is about** | `bun_store.go:956.4,957.1 numstmt=1 count=1` — was `count=0`. Its `if` block `947.3,948.50` is `count=2`, the post-branch fallback `958.3,958.34` is `count=1`, and `lostElectionOutcome` itself is **83.3%** of statements |

### Anti-vacuity: five mutations, each reverted with a sha256-identical proof

A concurrency test that cannot fail is the failure mode this repo exists to
prevent, so each load-bearing invariant was mutated and the suite re-run. Row 6
below was added on 2026-10-04 and is a correction + one new mutation, so the
heading's count is the original lane's, not the table's length.

| # | Mutation | Test that went red | Revert proof |
| --- | --- | --- | --- |
| 1 | `bun_store.go`: drop `FOR UPDATE` from `providerLockQuery` | `TestConcurrent_SlotRaceElectsExactlyOneWinner` — **5 winners for one slot**. 188b's own store-level test also goes red (6 winners), which is the control that the mutation is real. | `sha256sum -c` OK, `bun_store.go` = `dc633a5edbf71fd48e6437a745a7c536b1c2c62accf62cc5da5173823d2b9baa` before and after |
| 2 | `bun_store.go`: `mapStoreError` no longer folds SQLSTATE `23505` to `ErrDuplicateKey` | `TestConcurrent_DupeKeyElectsOneRow/the_store_refuses_a_duplicate_key_under_concurrency` — **0 of 7 losers told "duplicate"**, all 8 became `503 database error 23505` | `sha256sum -c` OK, same digest as #1 |
| 3 | `status.go`: remove the terminal-source arm of `CheckTransitionLegality` | `TestIllegalTransitions_StoreGuard…` — all four terminal sources ACCEPTED their outgoing edge; `…EdgeLegalityIsDeclaredByTheDomainPaths` — 32 terminal→X pairs accepted | `sha256sum -c` OK, `status.go` = `18ac38af501d1e992e7ec1ad1769071c2c77044097116f8cd5c57fb6c283385d` before and after |
| 4 | `audit_seam.go`: assemble the record and never call the sink | `TestAuditSink_CalledOnDenialAndTransition` — **0 records for all 8 seam cases** | `sha256sum -c` OK on `audit_seam.go` |
| 5 | `service.go`: `viewEntitledToOrg` returns true unconditionally | `TestReadViews_OwnOnly` — `org_id` present for a consumer, in the payment seam's view, and in the marshalled body | `sha256sum -c` OK on `service.go` |
| 6 | **(backend-lead, 2026-10-04) CORRECTION ROW — supersedes the ATTRIBUTION in #1 and the DIGEST in #3, and adds the mutation this lane ran.** Neither #1 nor #3 is edited; see the decision log's F-2 row for the reasoning and the rejected alternatives. | **#1 (drop `FOR UPDATE`):** with `bookings_slot_no_overlap` present it now **SURVIVES 60/60** (`TestConcurrent_SlotRaceElectsExactlyOneWinner`, `TestBunStoreItest_ReservePendingElectsOneWinner`, 3 × `-count=20`) — the constraint catches the overlap the bars were written to catch. Removing the lock AND emptying `models.BookingSlotExclusions` fails in **2 of 6** batches of 20 (probabilistically, e.g. "8 winners for one slot"). The mutation is still killed **deterministically by the DEDUPE bars** — `TestConcurrent_DupeKeyElectsOneRow`, `TestBunStoreItest_DuplicateIdempotencyRaceReturnsTheOriginalBooking`, **3/3** — because the lock is what makes the winner visible to the in-lock key re-read and no constraint substitutes for that (`23505` returns the original row; a different remedy). **#3 (`status.go`):** the file is `dcc85d1cd480e83564c54dfe214d25bc8aae7a04a6c2e416a1a8a200e82cb44f` at HEAD, not the `18ac38af…` recorded there — changed by TKT-213's comment-only ADR-007 citation fix, ruling untouched. QA **re-ran #3 against the current file and it still kills**; only the revert proof was stale. **New, this lane:** delete `bun_store.go:948-957` (the `23P01` → lost-election call site) — was **undetectable** (6 armed runs, 22/22 module, `-race` all green; coverage `count=0`) — now kills **2 tests**: `TestBunStoreItest_ReservePendingReportsAThirdPartyRefusalAsOneLostSlot` ("a reservation refused by the constraint reported an ERROR (booking: slot is not available)") and `TestReservePendingFoldsAMappedExclusionRefusalAtTheCallSite`. They are the ONLY two failures in the armed package under the mutation. | `sha256sum -c` OK, `bun_store.go` = `630f21ef3c33cb9c5bb61a19f9ac23db5b40c978d605dbe5c83262e41a81f53c` before and after; `sha256sum -c` OK on `status.go` at the current digest |

### What the runs actually found (not asserted beforehand)

1. **Four of the five AC bars were vacuous** before this slice (counts above).
2. **The dedupe read runs BEFORE the provider lock**, so a racer that passed it
   before the winner committed is told `ErrSlotUnavailable` instead of being
   handed its own booking back. Safe (no duplicate row, no leak) but it is not
   the "a replay returns the original row" behaviour `ReservePending`'s own
   comment claims, and a client whose first response was lost would learn
   "slot unavailable". **Not fixed here** — the fix is a second dedupe read after
   the lock, which changes a sibling's pinned ordering and makes a replay take the
   provider lock it currently avoids. Named for TKT-188b's owner; the test pins
   the current behaviour so the residual cannot change silently.
   - **SUPERSEDED AND IMPLEMENTED 2026-10-04 (backend-lead, TKT-213).** The
     second dedupe read now runs inside the provider-row lock, so the residual is
     fixed and this ticket's saga-dedupe bar was RAISED from "log the refusals" to
     "every racer converges" — the wording above stands as the record of what the
     runs found, and the raised bar lives in
     `concurrent_test.go`'s `the_saga_converges_every_racer_on_one_row`. See the
     decision log's 2026-10-04 `backend-lead` row.
3. **A provider CONFIRM is not a terminal outcome**, so "exactly one transition"
   was false as an AC. Restated as "exactly one terminal outcome" (Decision log).
4. **A losing refunding edge can still settle its refund** — settlement.go's
   refund-first ordering. Reported and alerted by the design; asserted as "at most
   one applied + the lost-write alert fired".
5. **`audit.EmitBookingTransition` accepts `PENDING → CANCELLED` when handed a
   sub**, so the compensation's gap is an actor rule rather than a missing row —
   measured both ways.
6. **The read-view omission required a production change**, not just a test:
   `View` carried every key for every caller before this slice.

### Not built here (and why)

- Fiber routes and Temporal worker registration — 188a recorded the route
  deferral; a worker needs the seams measured against a real server. Out of scope.
- A signed audit adapter and a `TidResolver` — the opaque tid is TKT-141's
  (R-1).
- The `*-at`/`*-count` allowlist edit — TKT-150's file (R-3).
- Edge-pair legality inside the stores — see residual **R-A** below.

### Residual R-A — where edge legality lives (recorded, not re-decided)

`Store.Transition` is an expected-state write plus the terminal-stability guard,
and it will accept an UNDECLARED pair from a non-terminal source (`PENDING →
CONFIRMED` on a PENDING row succeeds). That is status.go's recorded decision
("the guard does not enumerate the legal EDGES … the remaining pair legality
belongs to §2.3's table, which the ADR lane owns"), and the domain paths declare
each edge — which the path sweep measures. The exposure is an internal caller
inventing a pair, i.e. a review control rather than an attacker (nothing is
HTTP-reachable yet). Moving pair legality into the store would re-decide a
sibling's scope and would need the no-show and completed edges enumerated too.
`TestIllegalTransitions_EdgeLegalityIsDeclaredByTheDomainPaths` pins the current
boundary so a future move is visible here rather than silent. **Owner:
backend-lead + the ADR lane, on their next pass.**

### Residual R-B — the cancel path's origin dispatch (recorded)

`Service.Cancel` reads the row, then dispatches on the state it read. When the
payment signal wins between the two, the cancel legitimately takes the PAID
branch (refunds, `HELD → CANCELLED`) — which is coherent and self-consistent
(the booking ends CANCELLED, one terminal, one refund) but means a caller's
cancel can be reported as applied against a booking that had just been paid, and
the payment seam's own `Applied: true` describes an intermediate state. Making
the read-and-dispatch atomic would return 409 for a cancel the client is entitled
to, so it is a product/API decision rather than a QA fix. **Owner: backend-lead,
with the endpoints lane.**



## Risks / open questions

- Emitter design and sink mechanism stay with their owner lanes; this slice owns CALLING the sink at the named seams only.
- Cancel-vs-expiry race resolution to exactly one terminal is proven here, not in the transition slice.
- Platform same-scope access stays audit-logged; unknown keys rejected, never silently dropped.
- **CHANGED 2026-10-04 (backend-lead, TKT-213): finding 1's exposure is
  re-characterised.** `Service.Create` → `BunStore.Insert` takes no provider-row
  lock and runs no slot election, and that path can no longer create an
  overlapping occupying row: `bookings_slot_no_overlap` (migration `000030`) is
  the enforcement point, and the refusal is mapped to `ErrSlotUnavailable` /
  409 `SLOT_UNAVAILABLE`. The finding's residual is therefore a MAPPING
  obligation rather than a race, and it is discharged. This ticket stays
  `in-progress`: the remaining ACs and R-1/R-2/R-3/R-4 are untouched.
- **The tid remains the whole of R-1.** Until an opaque, non-slug-shaped tenant
  id is resolvable per scope, every transition this package performs is
  unaudited-but-alerted. That is fail-closed and it is loud, but it is not
  compliance evidence, and TKT-141's S4 close should not read this slice as
  closing the hook-up end to end.
- **CLOSED 2026-10-04 — the dedupe-before-lock ordering (finding 2 in
  Verification) was a sibling's decision, and it has been taken.** A client whose
  first create response was lost can no longer be told "slot unavailable" instead
  of receiving its own booking: `ReservePending` reads the key again inside the
  provider-row lock. The lock-traffic trade named above was accepted (the pre-lock
  read is kept, so only racers that actually raced pay for the lock). Owner of the
  change: `backend-lead` under TKT-213; see that ticket's decision log.
- **`cancelledby-forged` has no call site and cannot acquire one** while no
  request type carries an actor. The mapping is in place for a future forgery
  detector; nothing in this package should be read as "the detector exists".
- **STILL OPEN 2026-10-04 (backend-lead) — an earlier `npx nx run core:test`
  non-zero exit was NOT reproduced, and stays OPEN rather than closed.** QA
  re-ran it 27 times green before returning BLOCKED on F-1: **6 runs on the
  15432 venue, 6 on the 5432 default-provisioning path** (the configuration the
  failure actually occurred on), plus a **15× hammer of `./internal/booking/...`**
  — 27 green runs and **no captured diagnosis**, so nothing here names a cause
  and no cause may be guessed at. It is deliberately left open because the
  condition that triggered it is **consumed**: it was a destructive
  FIRST-application failure, and recreating it would mean provisioning a
  throwaway venue to destroy, which AGENTS.md's venue rules forbid improvising
  and which would leave residue on a durable cluster. This lane's own
  `npx nx run core:test` was green (`Successfully ran target test for project
  core`, 22.2s, 22/22 ok), which is one more green run and **not** a closure.
  **Owner: whoever next touches the RLS lane's first-application path.** The
  trigger for closing it is a captured failing output — not elapsed time and not
  a green run. Recording it here rather than in the session log alone is
  deliberate: the session log is where a reader looks for what happened, and the
  ticket is where a reader looks for what is still owed.
