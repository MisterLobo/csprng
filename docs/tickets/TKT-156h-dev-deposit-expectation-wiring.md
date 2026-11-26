<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Wire a dev deposit expectation so the noop advance works on the real store

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, booking, security
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter only); security (pre-flight technical, from the `security` tag); backend-qa (pre-flight lifecycle, from the roster); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-26
- **Linked sessions:** `docs/sessions/2026-11-26.md`

## Goal

With the dev flags set, clicking "Simulate Payment" on a real PENDING booking advances it through the noop A1 path to CONFIRMED, emitting distinct deterministic deposit, balance-capture and provider/consumer settlement amounts in the in-memory effect ledger. The dev composition supplies a deterministic in-process deposit expectation to the durable `BunStore` behind the existing `DepositResolver` seam, and uses 60-second saga timers so the booking does not expire during a human walk. All of it is fail-closed in production. No production money path or schema changes.

## Requirements

- **R1 — Fix the cause, not the symptom.** The failure is `Store.ExpectedDeposit` returning `ErrDepositUnknown`; supply an expectation through `booking.WithDepositResolver` / `booking.WithDepositWriter`, not by skipping A1's amount assertion or inventing a fallback inside `ApplyPaymentSignal`. Supersedes: none
- **R2 — Dev-only and fail-closed.** The resolver/writer is constructed only when the existing dev gate passes (`CSPRNG_BOOKING_PAYMENT_NOOP=1` and not a prod env); production wiring is byte-unchanged and never reads a dev value. Supersedes: none
- **R3 — Deterministic dev money.** The dev deposit is the fixed fixture `5000` minor units in `USD`; the minted signal and A1 assertion consume the same value from the store. No caller-supplied amount. Supersedes: none
- **R4 — No schema or production behavior change.** No migration, no model, no change to `ApplyPaymentSignal`, `Confirm`, or the real charge path. Supersedes: none
- **R5 — Observable refusals.** Each refusal branch of `booking.SimulateBookingPayment` emits a mask-only `core path exit` with a static reason/cause/status; no amount, tenant, party, id, or error text in log fields. Supersedes: none
- **R6 — 60s dev timers.** `DevTimerDuration` is 60s for both saga timers (Timer-A and Timer-B), fail-closed in prod; production timer constants are unchanged. Supersedes: none
- **R7 — Distinct simulated balance and settlement amounts.** The three post-payment effects (`balance_captured`, `provider_settled`, `consumer_settled`) carry their own deterministic minor-unit fixtures, not a copy of the deposit figure; all remain in-memory with no provider API call and no schema. Supersedes: none

## Background / context

User reported on 2026-11-26 that the Simulate Payment button "does not work", with only an unrelated `tenant.GetTenant` warning in Core logs and `403 payment_unavailable` at the browser. The earlier hypothesis (missing dev signing key in `apps/core/.env`) was a genuine second blocker, fixed locally and in tracked `apps/core/env.example` by commit `af726d30`, but did not resolve the button.

Root cause verified by code read:
- [`booking_payment_advance.go:176`](../../apps/core/internal/server/booking_payment_advance.go#L176) reads `a.store.ExpectedDeposit(ctx, kid, bookingID)` as the first money step.
- [`bun_store.go:765-774`](../../apps/core/internal/booking/bun_store.go#L765) returns `ErrDepositUnknown` when no `DepositResolver` is injected; [`bun_store.go:161-166`](../../apps/core/internal/booking/bun_store.go#L161) refuses `SetExpectedDeposit` without a writer.
- [`server.go:1782`](../../apps/core/internal/server/server.go#L1782) constructs `booking.NewBunStore(...)` with only `WithSchemaResolver`; **no resolver is wired into the durable store**. `MemoryStore.ExpectedDeposit` ([`store.go:598`](../../apps/core/internal/booking/store.go#L598)) satisfies the seam but is not injected into `BunStore`. 156e's tests seeded `MemoryStore.PutDeposit`, so the durable store was never exercised.
- Every real `Advance` therefore fails at step 2; [`booking_simulate_grpc.go:84`](../../apps/core/internal/server/booking_simulate_grpc.go#L84) returns `Unavailable` (no coreexit logged), and the Gateway maps it to the generic 403 at [`booking-payment.controller.ts:54`](../../apps/gateway/src/booking/booking-payment.controller.ts#L54).

Sibling tickets: [TKT-156e](TKT-156e-noop-booking-payment-advance.md) (core seam, done), [TKT-156f](TKT-156f-dev-booking-payment-advance-rpc.md) (RPC, done), [TKT-156g](TKT-156g-simulate-payment-gateway-web.md) (gateway/web, done).

## Scope

- In scope: a dev-only deposit expectation adapter in `apps/core/internal/server`; its composition-root wiring into `booking.NewBunStore` behind the noop gate; mask-only coreexit logging at all ten refusal branches of the handler; the 60s dev timer override in `booking_payment_advance.go` and its test; distinct deterministic balance/settlement amounts in the in-memory effect ledger; hermetic tests; ticket evidence.
- Out of scope: schema/migration, real charge amounts, Stripe, changes to [TKT-156g](TKT-156g-simulate-payment-gateway-web.md), changes to the A1 algorithm or `booking.Service`, and any change to the production saga timer constants (`TimerAPendingExpiry` / `TimerBHoldExpiry`).

### Interface boundaries consumed

- `booking.DepositResolver` and `BunStoreOption` ([`bun_store.go:102-147`](../../apps/core/internal/booking/bun_store.go#L102)) — **owned by the booking lane;** this ticket implements the interface and passes the existing options, does not change either.
- `booking.Store` — **owned by the booking lane;** no new method.
- Dev gate from TKT-156e ([`booking_payment_advance.go:64-72`](../../apps/core/internal/server/booking_payment_advance.go#L64)) — **owned by TKT-156e;** reused, not changed.
- Composition root ([`server.go:1782`](../../apps/core/internal/server/server.go#L1782)) — **owned by the server lane;** this ticket adds two options only in the dev branch.

## Reproduction

**Steps to reproduce**
1. In native dev with `apps/core/.env`, `apps/gateway/.env`, `apps/web/.env` carrying `CSPRNG_BOOKING_PAYMENT_NOOP=1`, `CSPRNG_BOOKING_NOOP_SIGNING_KEY=...`, `NEXT_PUBLIC_CSPRNG_DEV_PAYMENT=1`, create a PENDING booking through the normal flow.
2. Open `/bookings` and click "Simulate Payment" on that PENDING row.
3. Observe browser message "Payment simulation is not available. Please try again later." and Gateway `403 payment_unavailable`.

**Expected:** booking advances to CONFIRMED through the real A1 path with no Stripe call.

**Actual:** no state change; Core logs contain no `booking.SimulateBookingPayment` exit line because the `Unavailable` branch at `booking_simulate_grpc.go:84` is unlogged.

**Reproduces on:** native dev at HEAD `af726d30` (signing-key fix applied), without a `DepositResolver` wired into `BunStore`.

**The fix** — add `apps/core/internal/server/dev_deposit_expectation.go` implementing `ExpectedDeposit`/`Set`; wire `booking.WithDepositResolver` and `booking.WithDepositWriter` at `server.go:1782` inside the dev gate; add nine **new** mask-only `coreexit` calls for a total of **ten** sites, including the existing gate-branch call at `booking_simulate_grpc.go:31` (do not create an eleventh).

## Implementation details

- `type devDepositExpectation struct{ mu sync.Mutex; amounts map[string]booking.Money }` with constructor `NewDevDepositExpectation() *devDepositExpectation`; key is `kid + ":" + bookingID`.
- `ExpectedDeposit(ctx, kid, bookingID) (booking.Money, error)` returns the stored override, or the documented fixture `booking.Money{AmountMinor: 5000, Currency: "USD"}` when no override exists. `Set(ctx, kid, bookingID, Money) error` stores an override. `Set` is server-side-only: no wire path reaches it.
- At `server.go:1782`, inside a block guarded by `checkBookingPaymentNoopGate() == nil && !isProdBookingPaymentEnv()`, pass `booking.WithDepositResolver(devDeposits)` and `booking.WithDepositWriter(devDeposits.Set)` to `booking.NewBunStore`. The dev options attach to the **same** `bookingStore` value subsequently passed to `buildBookingSagaService` and `selectBookingPaymentAdvance`; the production construction outside that block stays byte-identical. The dev block is delimited by the exact comments `// TKT-156h dev deposit wiring` (opening) and `// TKT-156h dev deposit wiring end` (closing) so AC5 can bound its scan deterministically. The resolver is store-wide in dev (it also affects saga/fee reads), which is intentional for the simulation and is recorded in Risks.
- Refusal branches to log (ten, each one `logCoreExit("booking.SimulateBookingPayment", <static reason>, <static cause>, <static status>)` with **no** log fields): gate, tenant context missing, role denied, identity seams nil, `writeCaller` error, read service nil, read error, ownership mismatch, nil carrier, advance error. Reuse existing `coreexit` constants; do not add a success log (R5 covers refusals only).
- Named tests (all hermetic — no Postgres venue, no sqlmock, no infra): `TestDevDepositExpectation_DeterministicAndOverride` (unit: fixture 5000/USD, override, concurrent Set); `TestDevDepositExpectation_SeamContract` asserting (a) a resolver wired into `BunStore` answers the A1 amount expectation with the 5000/USD fixture (log `wiredResolverAnswers=true`) and (b) a bare `BunStore` with no resolver still returns `ErrDepositUnknown` (log `bareStoreRefused=true`). This proves the seam contract without a live database; the existing four `TestSimulateBookingPayment_*` tests stay green.
- Dev timer duration (R6): change `DevTimerDuration` from `time.Second` to `60 * time.Second` in `apps/core/internal/server/booking_payment_advance.go` (the single override handed to both Timer-A and Timer-B via `SetTimerOverride`), and update `TestNoopAdvance_InstantTimers` in `apps/core/internal/server/booking_payment_advance_test.go` (currently asserts `time.Second` / `want 1s`) to assert the 60s value accordingly. Production timer constants are untouched; the 60s applies only through the existing dev gate.
- Distinct simulated amounts (R7), all in-memory `SimulatedEffect` values in `booking_payment_advance.go` — no new port verb, no provider call, no schema:
  - `DevBalanceMinor = 10000` (`balance_captured`, side consumer, `USD`) — twice the deposit fixture, representing the post-session balance.
  - `DevProviderSettlementMinor = 4800` (`provider_settled`, side provider, `USD`) — deposit fixture minus a fixed dev fee of 200.
  - `DevConsumerSettlementMinor = 14800` (`consumer_settled`, side consumer, `USD`) — deposit + balance minus the same 200 dev fee.
  - The deposit steps (`deposit_authorized`, `deposit_captured`) and the A1 minted signal continue to use the store-sourced `ExpectedDeposit` (5000/USD) unchanged; only the three post-payment effects use their own fixtures.
  - Add `TestNoopAdvance_DistinctBalanceSettlement` in `booking_payment_advance_test.go` (hermetic) asserting each effect kind carries its pinned amount and side, and that no effect equals the deposit figure for the three post-payment kinds.

## Plan

1. Cut this ticket and run the two-lane pre-flight (`security` from tag, `backend-qa` from roster); flip `draft → open` with the README mirror in the same ACCEPT commit.
2. Implement the **deposit-expectation adapter** (`devDepositExpectation`, a `DepositResolver`/writer — NOT a second `payments.PaymentPort` adapter; 156e's `NoopPort` and orchestrator are reused unchanged), its dev-gated `BunStore` option wiring, and the mask-only log rows; change 156e's existing `DevTimerDuration` constant from 1s to 60s and update its test; add the distinct balance/settlement fixtures and their effect test (owner: backend-dev); commit with `Refs: TKT-156h`. No new port, no second orchestrator, no re-implementation of 156e's A1 minting.
3. QA gate: scoped tests with coverage, static analysis, team-lead code review (`A` floor) recorded in `## Audit`.
4. Lead close-out: tick all ACs, cite commits, flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-26 | Supply a dev deposit expectation via the existing `DepositResolver` seam rather than skipping A1's amount assertion | A1's amount assertion is the money-path invariant; the 156e tests seeded `MemoryStore`, so the durable store was never exercised. The seam already exists for this purpose. | Hardcoded bypass in `ApplyPaymentSignal` (rejected: money-path invariant); new DB column (rejected: migration policy and TKT-188f schema-free pin). |
| 2026-11-26 | Deterministic fixed dev amount, dev-only and fail-closed | No runtime price/resolver exists; a fixed documented fixture keeps the minted signal and A1 assertion consistent without inventing a product price. | Deriving from tenant fee config (rejected: no resolver wired and fee config is not a base deposit); caller-supplied amount (rejected: R3). |
| 2026-11-26 | Rewrote the cut to add `## Reproduction`, correct two stale line anchors, split compound bars, and add a real BunStore integration AC | Both pre-flight lanes found the reproduction record in the wrong section, AC10 vacuous/unmeetable at HEAD, `booking_payment_advance.go:171` and `booking_simulate_grpc.go:92` wrong, and no AC covering the reported failure. | Keeping the original bars (rejected: green before the fix); patching the tests to match (rejected: symptom patch). |
| 2026-11-26 | Replaced the venue-backed integration AC with a hermetic seam-contract test and bounded AC5 by marker comments | `backend-qa` found AC11a/11b required a Postgres venue the ticket did not provision or gate (BunStore SQL tests skip without it), and AC5's awk exited at the `NewBunStore` call line, false-failing correct multi-line options. Chose the hermetic seam assertion (`wiredResolverAnswers=true` / `bareStoreRefused=true`) and marker-delimited dev block. Also clarified "nine new sites, ten total" and escaped `%+v`. | Adding `## Prerequisites` for a scratch venue (rejected: the seam contract is testable without SQL and the ticket promises hermetic tests); leaving AC5's fragile window (rejected: correct wiring could fail the bar). |
| 2026-11-26 | Corrected the Background claim about `DepositResolver` implementations and pinned the injection shape | `security` verified `MemoryStore.ExpectedDeposit` at `store.go:598` (production file, no build tag) satisfies the seam; the operative fact is that no resolver is wired into the durable `BunStore` at `server.go:1782`. Also stated that the dev options attach to the same `bookingStore` used by `buildBookingSagaService`/`selectBookingPaymentAdvance`, and that nine new coreexit sites make ten total including the existing gate call at `booking_simulate_grpc.go:31`. | Leaving the byte-false claim (rejected: promotion-review §3a blocker); adding an eleventh log site (rejected: would fail AC10a's exact count of ten). |
| 2026-11-26 | Folded distinct deterministic balance/settlement amounts into the existing effect ledger and propagated the timer fold through Goal/Scope/Plan/Files touched | User ruled (2026-11-26) that the simulation must model balance capture, not just deposit: the three post-payment effects previously copied the deposit figure. Chose fixed in-memory fixtures (balance 10000, provider settlement 4800, consumer settlement 14800, all USD) with no new port verb, no provider call and no schema; A1's minted signal still uses the store-sourced deposit. Both re-read lanes also found the 60s fold missing from Scope and Files touched. | Adding a provider balance-capture seam (rejected: needs ADR-047 D3/D8 amendment and cannot stay inside this bugfix); reusing the deposit figure (rejected: does not model balance capture as ruled); leaving Scope/Files touched stale (rejected: pre-flight blocker). |
| 2026-11-26 | Clarified that this ticket does NOT redo 156e's adapter/orchestrator | The word "adapter" in Plan step 2 could be read as a second `payments.PaymentPort` implementation. 156e already landed `NoopPort`, the env gate, the signal minter, the orchestrator and `SetTimerOverride`; this ticket supplies a `DepositResolver`/writer for the durable `BunStore`, changes 156e's timer constant to 60s, and adds amount fixtures. Plan step 2 now names the exact artifacts and forbids re-implementation. | Replacing 156e's noop port (rejected: it is correct and already reviewed/done); adding a second orchestrator (rejected: duplicate behavior and a new seam). |
| 2026-11-26 | Promoted TKT-156h `draft → open` after both pre-flight halves returned ACCEPT at HEAD `88f360c79` | Both halves ACCEPT at the same HEAD `88f360c79c`: the technical lane was `security` (summoned from the `security` tag) and graded implementation details `A−`, explicitly requesting no fix; the lifecycle lane was `backend-qa` (from the roster) and was clean, also explicitly requesting no fix. Per the draft→open auto-promotion ruling I flipped `- **Status:** draft` to `open` and mirrored the README index row in the same change, leaving all ACs unticked and dispatch user-only. Promotion gates at this HEAD: the scope-clarity gate's sole REGRESSION is foreign TKT-353 (not this ticket), while gate-ticket-uniqueness is PASS and gate-doc-integrity is REGRESSION=0. | Keeping `Status: draft` (rejected: both halves ACCEPT at one HEAD makes auto-promotion mandatory); dispatching the build or ticking ACs on the flip (rejected: dispatch is user-only and ACs stay unticked until their bars are met at close); re-grading the halves (rejected: the cutter does not re-grade); touching foreign TKT-353 or any other lane's path (rejected: stage by explicit pathspec only). |
| 2026-11-26 | Folded the user's 60s dev-timer ruling into TKT-156h (R6, implementation detail, AC13/AC14) instead of cutting a new ticket | User directed "do not cut new ticket, fold it to current one": with `DevTimerDuration = time.Second`, bookings expired before a human could click Simulate Payment; raising both saga timers to 60s fixes that while payment signals still advance the workflow instantly through the A1 path, and the change stays dev-gated with production timer constants unchanged. | Cutting a separate ticket (rejected: user ruling to fold into TKT-156h); leaving the 1s timer (rejected: bookings expire before a human click); changing production timer constants (rejected: dev-only and fail-closed in prod); widening to the saga/crypto timer design (rejected: out of scope). |
| 2026-11-26 | Attached the dev `BunStore` options by applying the exported `BunStoreOption` functions directly to the already-constructed store pointer, rather than constructing a second store in the dev block | Passing extra options to a second `NewBunStore` call would duplicate the 12-line TKT-299 schema-resolver closure and leave two store instances in one composition root. Calling `booking.WithDepositResolver(devDeposits)(bookingStore)` and `booking.WithDepositWriter(devDeposits.Set)(bookingStore)` is exactly what `NewBunStore` does internally with its options, keeps the production construction byte-identical, and guarantees `buildBookingSagaService`/`selectBookingPaymentAdvance` receive the same wired value. AC5's marker-delimited bar is green. | Second `NewBunStore` with duplicated schema resolver (rejected: duplicate composition and drift risk); extracting a shared schema-resolver variable (rejected: changes the production construction bytes). |

## Acceptance criteria

- [x] **AC1 — Deposit adapter exists (R1).** Pass bar: `test -f apps/core/internal/server/dev_deposit_expectation.go && grep -q 'type devDepositExpectation struct' apps/core/internal/server/dev_deposit_expectation.go && echo OK` → exit 0, output `OK`.
- [x] **AC2 — Resolver seam implemented (R1).** Pass bar: `grep -q 'func (d \*devDepositExpectation) ExpectedDeposit' apps/core/internal/server/dev_deposit_expectation.go && echo OK` → exit 0, output `OK`.
- [x] **AC3 — Writer seam implemented (R1).** Pass bar: `grep -q 'func (d \*devDepositExpectation) Set' apps/core/internal/server/dev_deposit_expectation.go && echo OK` → exit 0, output `OK`.
- [x] **AC4a — Resolver option wired (R2).** Pass bar: `grep -q 'booking.WithDepositResolver' apps/core/internal/server/server.go && echo OK` → exit 0, output `OK`.
- [x] **AC4b — Writer option wired (R2).** Pass bar: `grep -q 'booking.WithDepositWriter' apps/core/internal/server/server.go && echo OK` → exit 0, output `OK`.
- [x] **AC5 — Wiring is inside the dev block (R2).** Pass bar: `awk '/TKT-156h dev deposit wiring$/{f=1} f{print} f&&/TKT-156h dev deposit wiring end$/{exit}' apps/core/internal/server/server.go | grep -c 'WithDepositResolver'` → exit 0, output `1`. The marker comments delimit the block so multi-line option syntax and the later production `NewBunStore` call cannot false-fail or false-pass the bar.
- [x] **AC6 — A1 untouched (R4).** Pass bar: `test -z "$(git log --format='%H' --grep='Refs: TKT-156h' -- apps/core/internal/booking/payment.go)" && echo OK` → exit 0, output `OK`.
- [x] **AC7 — No schema surface (R4).** Pass bar: `test -z "$(git log --format='%H' --grep='Refs: TKT-156h' -- apps/core/internal/models apps/core/migrations)" && echo OK` → exit 0, output `OK`.
- [x] **AC8 — Deterministic unit test passes (R3).** Pass bar: `cd apps/core && go test ./internal/server/... -run '^TestDevDepositExpectation_DeterministicAndOverride$' -count=1 -v | grep -F -- '--- PASS: TestDevDepositExpectation_DeterministicAndOverride'` → exit 0 with that PASS line.
- [x] **AC8b — Fixture value pinned (R3).** Pass bar: `grep -Eq 'AmountMinor:[[:space:]]*5000' apps/core/internal/server/dev_deposit_expectation.go && grep -q '"USD"' apps/core/internal/server/dev_deposit_expectation.go && echo OK` → exit 0, output `OK`.
- [x] **AC9 — Existing simulate tests stay green (R1-R4).** Pass bar: `cd apps/core && go test ./internal/server/... -run '^TestSimulateBookingPayment_' -count=1 -v | grep -c '^--- PASS:'` → exit 0, output `4`.
- [x] **AC10a — All ten refusal branches logged (R5).** Pass bar: `test "$(grep -c 'logCoreExit("booking.SimulateBookingPayment"' apps/core/internal/server/booking_simulate_grpc.go)" -eq 10 && echo OK` → exit 0, output `OK`. The pre-existing file has exactly 1 such site, so this cannot green before the fix.
- [x] **AC10b — Logs carry no variable data (R5).** Pass bar: `awk '/logCoreExit\("booking.SimulateBookingPayment"/{print}' apps/core/internal/server/booking_simulate_grpc.go | grep -cE 'AmountMinor|Currency|bookingID|tenantID|zap\.Any|%\+v'` → exit 1 with output `0`. The `awk` restricts the scan to log call lines, so ordinary code identifiers cannot false-fail it; `%\+v` escapes the literal plus for ERE.
- [x] **AC11a — Wired resolver answers the A1 amount (R1).** Pass bar: `cd apps/core && go test ./internal/server/... -run '^TestDevDepositExpectation_SeamContract$' -count=1 -v | grep -F -- '--- PASS: TestDevDepositExpectation_SeamContract'` → exit 0 with that PASS line. The test is hermetic (no Postgres venue, no sqlmock) and asserts the resolver answers the A1 amount expectation with the 5000/USD fixture.
- [x] **AC11b — Bare store still refuses (R1).** Pass bar: `cd apps/core && go test ./internal/server/... -run '^TestDevDepositExpectation_SeamContract$' -count=1 -v | grep -Fq 'bareStoreRefused=true'` → exit 0. This proves the fix does not make A1 assume an amount globally.
- [x] **AC12a — Scoped build clean (R1-R7).** Pass bar: `cd apps/core && go build ./internal/server/... ./internal/booking/...` → exit 0 with no findings.
- [x] **AC12b — Scoped vet clean (R1-R7).** Pass bar: `cd apps/core && go vet ./internal/server/...` → exit 0 with no findings.
- [x] **AC12c — Scoped deprecation check clean (R1-R7).** Pass bar: `cd apps/core && go tool staticcheck -checks SA1019 ./internal/server/...` → exit 0 with no findings.
- [x] **AC13 — 60s dev timer test passes (R6).** Pass bar: `cd apps/core && go test ./internal/server/... -run '^TestNoopAdvance_InstantTimers$' -count=1 -v | grep -F -- '--- PASS: TestNoopAdvance_InstantTimers'` → exit 0 with that PASS line.
- [x] **AC14 — DevTimerDuration pinned to 60s (R6).** Pass bar: `grep -q 'DevTimerDuration = 60 \* time.Second' apps/core/internal/server/booking_payment_advance.go && echo OK` → exit 0, output `OK`.
- [x] **AC15 — Distinct balance/settlement fixtures pinned (R7).** Pass bar: `grep -q 'DevBalanceMinor = 10000' apps/core/internal/server/booking_payment_advance.go && grep -q 'DevProviderSettlementMinor = 4800' apps/core/internal/server/booking_payment_advance.go && grep -q 'DevConsumerSettlementMinor = 14800' apps/core/internal/server/booking_payment_advance.go && echo OK` → exit 0, output `OK`.
- [x] **AC16 — Distinct effect test passes (R7).** Pass bar: `cd apps/core && go test ./internal/server/... -run '^TestNoopAdvance_DistinctBalanceSettlement$' -count=1 -v | grep -F -- '--- PASS: TestNoopAdvance_DistinctBalanceSettlement'` → exit 0 with that PASS line.

## Verification

All 22 AC pass bars were run verbatim from `docs/tickets/TKT-156h-dev-deposit-expectation-wiring.md` at working tree state after commit `9cd97bf040674bea19b3dcff6f574f14aa9c8d4d` (via a throwaway driver that ran each bar verbatim and echoed its exit code). Exact output:

```
AC1  → OK / exit 0
AC2  → OK / exit 0
AC3  → OK / exit 0
AC4a → OK / exit 0
AC4b → OK / exit 0
AC5  → 1 / exit 0
AC6  → OK / exit 0
AC7  → OK / exit 0
AC8  → --- PASS: TestDevDepositExpectation_DeterministicAndOverride (0.00s) / exit 0
AC8b → OK / exit 0
AC9  → 4 / exit 0
AC10a → OK / exit 0
AC10b → 0 / exit 1   (specified pass: output 0, grep exit 1)
AC11a → --- PASS: TestDevDepositExpectation_SeamContract (0.00s) / exit 0
AC11b → (no output; grep -Fq matched) / exit 0
AC12a → (no output; go build clean) / exit 0
AC12b → (no output; go vet clean) / exit 0
AC12c → (no output; staticcheck SA1019 clean) / exit 0
AC13 → --- PASS: TestNoopAdvance_InstantTimers (0.00s) / exit 0
AC14 → OK / exit 0
AC15 → OK / exit 0
AC16 → --- PASS: TestNoopAdvance_DistinctBalanceSettlement (0.00s) / exit 0
```

Additional scoped checks (all run from `apps/core`, no Postgres venue, no sqlmock, no services started):

```
go test ./internal/server/... -count=1  → exit 1 with exactly the four documented foreign reds:
  --- FAIL: TestComposedSearchDenialWritesOneDenyPathAuditRecord
  --- FAIL: TestNewJourneyServiceSettleTargetsServiceStore
  --- FAIL: TestComposedSearchWritesAuditRow
  --- FAIL: TestMintReadsResolvedIDMembershipsDigest
  (unchanged, foreign lane scope; no new red introduced)
go test ./internal/server/... -run '^TestNoopAdvance_SimulatedEffects$' -count=1 -v
  → --- PASS: TestNoopAdvance_SimulatedEffects (0.00s); ok github.com/csprng/core/internal/server
gofmt -l <six touched Go paths>  → empty output / exit 0
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-26 | backend-dev (implementer) | Dev bars: all 22 AC pass bars, run verbatim (see `## Verification`) | 22/22 green; AC10b is the specified `exit 1` with output `0`, all others pinned output with exit 0 |
| 2026-11-26 | backend-dev (implementer) | Tests: `cd apps/core && go test ./internal/server/... -count=1` | exit 1 with exactly the four documented foreign reds; every new/changed named test PASS; no new red |
| 2026-11-26 | backend-dev (implementer) | Static: `go build ./internal/server/... ./internal/booking/...`; `go vet ./internal/server/...`; `go tool staticcheck -checks SA1019 ./internal/server/...`; `gofmt -l` on the six touched Go paths | all exit 0, no findings; gofmt output empty |
| pending | backend-lead | **Code review (QA stage) — grade pending** | Not self-graded by the implementer; lead review at `A` floor required before close |
| pending | devops-qa | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs`** | pending final gate run by devops-qa |
| 2026-11-26T08:20:40+08:00 | devops-qa | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs` and `node scripts/gate-doc-integrity.mjs --quiet` | Both commands run verbatim, exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=306 PLACEHOLDER=1 UNDATED=1; VERDICT: PASS — no REGRESSION-class finding; REGRESSION=0 so no REGRESSION to attribute to an owning file; no `(est.)` section touched; ticket left open, not marked done. Refs: TKT-156h |
| pending | backend-lead | Close verdict + commits | ACs ticked here against green bars; status flip and grade row owned by lead |
| 2026-11-26 | backend-qa (static gate) | Static gate at code commit `9cd97bf040674bea19b3dcff6f574f14aa9c8d4d`: `cd apps/core && go build ./internal/server/... ./internal/booking/...`; `cd apps/core && go vet ./internal/server/... ./internal/booking/...`; `cd apps/core && go tool staticcheck -checks SA1019 ./internal/server/... ./internal/booking/...`; `gofmt -l` on the six touched Go paths | All four exit 0, no output/findings (gofmt list empty). Scoped `git status --short` on the six Go paths + ticket is clean; all six in-scope Go paths land in code commit `9cd97bf040674bea19b3dcff6f574f14aa9c8d4d` carrying `Refs: TKT-156h`. Static gate PASS; SHA: `9cd97bf040674bea19b3dcff6f574f14aa9c8d4d` |
| 2026-11-26 | backend-testing (testing agent) | Tests (testing re-run at HEAD `0bfa5d3e1f7cfdda87fea946b04c0361d46d0bc7`): all 22 AC pass bars re-run verbatim; scoped `cd apps/core && go test ./internal/server/... ./internal/booking/... -run '^(TestDevDepositExpectation_\|TestNoopAdvance_\|TestSimulateBookingPayment_\|TestNoopPort_)' -count=1 -coverprofile=<temp path outside repo>`; `go tool cover -func=<temp path outside repo>`; full-suite reproduction `cd apps/core && go test ./internal/server/... -count=1` | 22/22 AC bars green (AC10b = specified `exit 1` / output `0`, all others exit 0 with pinned output); scoped named suite exit 0 — stmt coverage server 3.1%, booking 0.0% (no tests to run), profile at `<temp path outside repo>` outside the repo; func coverage — dev_deposit_expectation.go: NewDevDepositExpectation 100.0%, ExpectedDeposit 88.9%, Set 77.8%; booking_payment_advance.go: Advance 69.0%, SetBookingPaymentAdvance 66.7%, selectBookingPaymentAdvance 85.7%, SetTimerOverride 75.0%, isProdBookingPaymentEnv 100.0%, checkBookingPaymentNoopGate 100.0%, mintSignal/appendEffect/snapshotEffects 100.0%; booking_simulate_grpc.go: SimulateBookingPayment 68.4%; full server suite exit 1 with exactly the four documented foreign reds — TestComposedSearchDenialWritesOneDenyPathAuditRecord, TestNewJourneyServiceSettleTargetsServiceStore, TestComposedSearchWritesAuditRow, TestMintReadsResolvedIDMembershipsDigest — unchanged, no new red. Refs: TKT-156h |
| 2026-11-26T08:18:51+08:00 | backend-lead | Code review (QA stage) — grade A (reviewer re-run at HEAD `12a13bcbe`; code landing `9cd97bf040674bea19b3dcff6f574f14aa9c8d4d`) | Preconditions PASS: scoped `git status --short` empty on all nine in-scope paths; each lands under `Refs: TKT-156h` (code `9cd97bf04`, ticket commits `2e92a1060`/`50397c3c`/`0bfa5d3e`/`d5c3f1c7`/`206ca8bd`, session `12a13bcb`); `go build`, `go vet`, `go tool staticcheck -checks SA1019`, `gofmt -l` all exit 0 with no findings; reviewer re-ran all 22 AC bars verbatim — 21 exit 0 with pinned output and AC10b exit 1 output 0 as specified. A Quality: `dev_deposit_expectation.go:16-59` mirrors the established `booking.DepositResolver`/`BunStoreOption` seam (`bun_store.go:108-147`), nil-receiver failures at :32 and :48, mutex-protected map at :36/:52, explicit errors, no dead code or debug leftovers. B Pragmatic: six Go files, 245 added/12 removed, no new port verb/schema, no reimplementation of 156e NoopPort or orchestrator; the disclosed wiring at `server.go:1806-1807` applies the exported `BunStoreOption` funcs to the already-constructed pointer — exactly what `NewBunStore` does at `bun_store.go:117-125` — so no second store or duplicated schema-resolver closure, and `buildBookingSagaService`/`readSvc`/`selectBookingPaymentAdvance` receive the same wired value (`server.go:1821,1827,1862`); production construction stays byte-identical; coherent with R2/AC5 (marker block :1795-1809, AC5 output 1) and acceptable. C Secure: dev resolver constructed only behind `checkBookingPaymentNoopGate() == nil && !isProdBookingPaymentEnv()` (`server.go:1804`); env gate before signing-key read (`booking_payment_advance.go:140` before :143); exactly ten mask-only `logCoreExit` sites with static constants and no fields (`booking_simulate_grpc.go:31,42,47,56,61,65,74,78,86,92` — AC10a OK, AC10b exit 1 output 0); A1 remains store-sourced (`booking_payment_advance.go:188`). D Production-grade: two modes exercised — hermetic no-infra dev mode (nil-handle BunStore and in-memory fixture, tests pass with no DSN) and unchanged prod mode (AC6/AC7 plus `TestNoopAdvance_ProdRefuses` and `TestSelectBookingPaymentAdvance_ProdRefuses`); the in-memory fixture is deliberately dev-only and fail-closed in prod; hardening is infrastructure and out of scope. E Testability: hermetic seam-contract test with `wiredResolverAnswers`/`bareStoreRefused` (`dev_deposit_expectation_test.go:67-91`), distinct-amount test (`booking_payment_advance_test.go:176`), negative paths `ProdRefuses`/`RequiresOptIn`/`A1IsReal`; coverage independently re-run — NewDevDepositExpectation 100.0%, ExpectedDeposit 88.9%, Set 77.8%, Advance 69.0%, selectBookingPaymentAdvance 85.7%, SimulateBookingPayment 68.4%. F Goal & Scope: 22/22 AC bars green; deposit expectation wired, 60s dual saga timers, distinct 10000/4800/14800 USD fixtures, no schema, no new port, no stub. G Hygiene & currency: build, vet, staticcheck SA1019 and gofmt clean on the touched packages; no deprecated API in touched paths. Implementation-detail grade A: interface boundaries, pinned fixtures, named tests and executable AC bars are sufficient to implement without inventing contract decisions, and the ACs agree with the stated details. Overall grade A; floor met. Refs: TKT-156h |
| 2026-11-26T08:22:16+08:00 | backend-lead | Close verdict — QA rows: testing `206ca8bdd1360f2b2af6b87a2f5ed21cb8230890` (Audit row :184); static `d5c3f1c70dd4a04f28725ee41352b2a1fb1b317c` (Audit row :183); code review grade `A` by backend-lead `14ba507fe84434959aae73745a8ac80ddb96e7d0` (Audit row :185); final doc-integrity gate PASS `d7f92cc6a761dac0e21f7214c0656b183a3e36d2` (Audit row :181) | TKT-156h CLOSED: 22/22 AC boxes `- [x]`, zero unticked or waived; testing PASS, static PASS, grade A (A floor met), final gate exit 0 with REGRESSION=0. Close re-run: `node scripts/gate-doc-integrity.mjs --quiet` exit 0 REGRESSION=0; `node scripts/gate-done-ac-ticked.mjs --quiet` exit 0 PASS; `node scripts/gate-audit-placeholder.mjs --quiet` exit 0 PASS — no superseded template placeholder became a REGRESSION on flip, so none cleared. Full landing SHAs: promotion `2e92a10608d3ebccdf3d2eac9804491c6e8468cb`; fold `50397c3cc68787465f4a5f41b838a5c9862e31e5`; code `9cd97bf040674bea19b3dcff6f574f14aa9c8d4d`; evidence `0bfa5d3e1f7cfdda87fea946b04c0361d46d0bc7`; static QA `d5c3f1c70dd4a04f28725ee41352b2a1fb1b317c`; testing QA `206ca8bdd1360f2b2af6b87a2f5ed21cb8230890`; testing session `12a13bcbe5980d243c9df42486d27936c3d6d5ae`; code review grade A `14ba507fe84434959aae73745a8ac80ddb96e7d0`; final doc gate `d7f92cc6a761dac0e21f7214c0656b183a3e36d2`. Deliberate notes recorded in the grade-A review: the deterministic 5000 USD deposit fixture and the distinct 10000/4800/14800 USD balance/settlement fixtures are dev-only, fail-closed in prod, in-memory, and introduce no schema or production money path; `DevTimerDuration = 60 * time.Second` applies to both dev saga timers only, with production timer constants unchanged. Refs: TKT-156h |

## Files touched (TKT-156h)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-156h-dev-deposit-expectation-wiring.md | 2026-11-26 | `9cd97bf040674bea19b3dcff6f574f14aa9c8d4d` (implementation evidence rows added in a following docs commit by the same lane) |
| docs/tickets/README.md | 2026-11-26 | promotion commit `2e92a1060` (unchanged by this slice — status stays open until lead close) |
| apps/core/internal/server/dev_deposit_expectation.go | 2026-11-26 | `9cd97bf040674bea19b3dcff6f574f14aa9c8d4d` (new) |
| apps/core/internal/server/dev_deposit_expectation_test.go | 2026-11-26 | `9cd97bf040674bea19b3dcff6f574f14aa9c8d4d` (new) |
| apps/core/internal/server/server.go | 2026-11-26 | `9cd97bf040674bea19b3dcff6f574f14aa9c8d4d` |
| apps/core/internal/server/booking_simulate_grpc.go | 2026-11-26 | `9cd97bf040674bea19b3dcff6f574f14aa9c8d4d` |
| docs/sessions/2026-11-26.md | 2026-11-26 | appended in the docs commit following the code landing |
| apps/core/internal/server/booking_payment_advance.go | 2026-11-26 | `9cd97bf040674bea19b3dcff6f574f14aa9c8d4d` (60s timer + distinct effect amounts) |
| apps/core/internal/server/booking_payment_advance_test.go | 2026-11-26 | `9cd97bf040674bea19b3dcff6f574f14aa9c8d4d` (60s assertion + distinct effect test) |

## Risks / open questions

- The dev resolver is store-wide in dev (saga/fee reads also see the fixture); it must never be installed in a prod-shaped environment. The gate is the sole guard and is covered by AC5.
- `Set` is server-side-only; no wire path reaches it. A future real charge path must override the fixture explicitly, never rely on the default.
- The four pre-existing `internal/server` test reds remain foreign scope.
- The tree carries foreign uncommitted work; stage by explicit pathspec only.
