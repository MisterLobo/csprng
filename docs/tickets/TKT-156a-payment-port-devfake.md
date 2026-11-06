<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Payment port + deterministic dev-fake

- **Type:** feature
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** backend-lead
- **Created:** 2026-09-23
- **Depends on:** `docs/tickets/TKT-156-payment-live-money-movement.md` (parent phase map), `docs/adr/ADR-008-payment-provider.md` (Stripe-only semantics to mirror), `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` Phase 0 (deposit-step stub boundary being replaced)
- **Linked sessions:** `docs/sessions/2026-09-23.md`, `docs/sessions/2026-11-06.md`

## Goal

A provider port plus a deterministic, env-selected dev-fake that mirrors Stripe-testmode semantics closely enough that the contract suite written here gates the live adapter (TKT-156b) unchanged. No live credentials exist or are needed at this phase.

## Background / context

TKT-125 Phase 0 ships booking flow with a deposit-step stub. This ticket replaces that stub boundary with a real seam: a Go port interface owned by backend, one fake implementation for dev/test, and a contract suite that both the fake (here) and the Stripe adapter (156b) must satisfy.

## Scope

- In scope:
  - Port definition: `authorizeDeposit` / `captureDeposit` / `refundPayment` / `status` + webhook ingress handler with verify-first ordering.
  - Deterministic dev-fake: scenario prefixes selecting outcomes (success, decline, dispute, delayed webhook), test-clock support for timer travel (48h confirmation/payout holds).
  - Build-tag exclusion from prod, env fail-closed selection, test fingerprints distinguishing fake artifacts.
  - Contract suite executed against BOTH implementations (fake here; adapter in 156b).
  - PCI boundary rule: PAN-shaped data is rejected at every entry point.
- Out of scope / non-goals:
  - Any live Stripe credentials, SDK wiring, or network calls (156b).
  - Webhook dedup table (156b schema work).
  - Real payout scheduling (settlement workflow; consumes this port later).

## Plan

1. Define port in Go: deposit authorize (creates intent, returns opaque `payment_ref`), capture, refund (deterministic idempotency key `refund:{payment_ref}:{seq}`), status query, webhook ingress (`verify → dedup → assert → transition`, per ADR-007 A1).
2. Implement dev-fake behind `PAYMENTS_BACKEND=devfake`, compiled only under a `devfake` build tag; prod builds exclude the file entirely.
3. Fail-closed selection: unknown/missing backend value refuses to boot; `APP_ENV=prod` + `devfake` refuses to boot even if compiled in.
4. Scenario prefixes (e.g. booking refs carrying outcome markers) + injectable test clock; all fake IDs carry a `fake_` fingerprint prefix asserted by the contract suite.
5. Contract suite: authorize→capture→status lifecycle, decline path, duplicate-webhook dedup behavior, amount/currency mismatch refusal, PAN-shaped input rejection — run against fake here, reused verbatim against the adapter in 156b.

## Decision log (reasoning required)

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-09-23 | Port owns exactly 4 ops + webhook ingress, verify-first | Covers the settlement-model charge flow (PI authorize/capture, refund, status) and the A1 webhook ordering; anything larger leaks Stripe shapes into callers | Mirroring Stripe SDK surface 1:1 (rejected: couples callers to vendor types, kills fake fidelity) |
| 2026-09-23 | Dev-fake excluded from prod by Go build tag AND env fail-closed (defense in depth) | Tag removal alone is one missed flag away from fake-in-prod handling real bookings; env gate makes misconfiguration loud at boot | Tag-only exclusion (rejected: single point of failure); env-only selection (rejected: fake code ships in prod binary) |
| 2026-09-23 | Scenario prefixes + test clocks instead of recorded fixtures | Timers (48h holds) and outcome branches must be scriptable per-test; fixtures rot and cannot travel time | Golden-file fixtures (rejected: brittle, no timer travel) |
| 2026-09-23 | Reject PAN-shaped data (13–19 digit runs, Luhn-shaped) at every port entry with an error, never log it | ADR-008 PCI posture ("our servers never see PANs") must be enforced in code, not assumed from using Stripe.js upstream | Accept-and-forward (rejected: widens PCI scope to our logs/DB) |
| 2026-11-06 | Pass 1 promotion pre-flight: HOLD, impl-detail grade C (below B- floor) | ACs were compound and descriptive with no exact pass bar, and struct-level contract details (method signatures, webhook crypto, scenario values, package paths) were left to implementer invention per ticket-promotion-review.md section 2b | Promote as-is (rejected: draft whose ACs are not mechanically checkable cannot dispatch per house-rules:36) |
| 2026-11-06 | Pass 2 fix: commit struct fields, authorize idempotency derivation, delayed delay value, ctx type, fake file/tag, refusal message, and dedup/mismatch AC bars | Technical lane C+ blockers (circular authorize key, wrong booking-key claim vs settlement.go:249, build-tag vacuity, non-mechanical clauses, missing concrete values) and lifecycle blockers (impossible sk_live bar, compound AC74/AC76) must be fixed in one ticket-file pass before pass-3 re-review | Partial fix (rejected: leaving any numbered item open repeats HOLD at pass 3) |
| 2026-11-06 | Pass 3 fix: tag `payments_test.go` with `//go:build devfake` and add `-tags=devfake` to every test and vet AC pass bar and Verification command (option a) | `devfake.go` is tag-excluded under default tags, so untagged test commands cannot build or reference the fake and the contract suite could not go green as written; tagging the test file with the same tag is the smallest coherent seam and keeps prod exclusion true, since default and prod builds contain neither the fake nor its tests | Untagging the fake to run under default tags (rejected: prod exclusion depends on the `devfake` build tag) |
| 2026-11-06 | Pass 4 ACCEPT: promote Status draft → open | Both review lanes returned ACCEPT at HEAD 8e06dd50 (technical grade B+, lifecycle ACCEPT) after the pass 3 build-tag fix closed the last blocker, so the AC pass bars are now mechanically checkable and the ticket is dispatchable to backend-lead implementation | Staying draft (rejected: every pass 3 blocker is closed and both lanes ACCEPT, so a further draft cycle adds no signal and blocks dispatch) |
| 2026-11-06 | Dev implementation: `apps/core/internal/payments/{payments.go,devfake.go,payments_test.go}` (package `payments`); selection via `NewPort`/`NewPortWithOptions` rejecting missing/unknown backends and any non-stripe value under `APP_ENV=prod` with `not allowed when APP_ENV=prod` (devfake constructor registered from the tagged file via init so prod builds exclude the fake entirely); PAN helper rejects 13-19 digit Luhn runs with `ErrPANRejected` and never echoes the run; `FakeClock` + `WallClock` | Ticket Implementation details commit the exact 5-method `PaymentPort` signatures and struct fields, the `refund:{payment_ref}:{seq}` / caller-minted `deposit:{booking_id}:{seq}` key formats, HMAC-SHA256 `timestamp + "." + payload` webhook crypto with 300s tolerance and verify-first ordering, the `fake:` scenario prefixes with 24h `fake:delayed:` delivery, and the `fake_` ref fingerprint — all implemented verbatim so the contract suite can gate 156b unchanged | Inventing struct fields at build time (rejected: ticket commits them; drift would break the 156b adapter contract); importing `internal/booking` for the saga's `RefundIdempotencyKey` shape (rejected: ticket forbids booking imports; the fixed `booking:{id}:payment:deposit-refund` slot is mirrored as `BookingRefundIdempotencyKey` without the import) |

## Implementation details

- Port package: `apps/core/internal/payments/`, Go package `payments`. This is a new package; it does not live inside `apps/core/internal/booking/` and must not import booking, so there is no import cycle. File layout inside the package: `payments.go` (port interface, request/result types, sentinel, clock) holds no build tag and compiles in all builds; `devfake.go` holds the dev-fake implementation and its first line is exactly `//go:build devfake` (verified by the devfake positive-listing bar); `payments_test.go` holds the contract, clock, selection, PAN, dedup, and mismatch tests and its first line is also exactly `//go:build devfake`, matching the fake it references: under default tags the package builds with neither the fake nor its tests, so every test or vet command that exercises either must pass `-tags=devfake` (all AC pass bars and Verification commands below do).
- Port interface (commit exactly): `PaymentPort` with five methods — `AuthorizeDeposit(ctx context.Context, AuthorizeRequest) (AuthorizeResult, error)`, `CaptureDeposit(ctx context.Context, CaptureRequest) (CaptureResult, error)`, `RefundPayment(ctx context.Context, RefundRequest) (RefundResult, error)`, `Status(ctx context.Context, StatusRequest) (StatusResult, error)`, `IngestWebhook(ctx context.Context, RawEvent) (Transition, error)`. The `ctx` type on every method is `context.Context`.
- Request/result/transition fields (commit exactly; implementer must not add or remove fields):
  - `AuthorizeRequest`: `IdempotencyKey string`, `BookingRef string`, `AmountMinor int64`, `Currency string`, `CustomerRef string`
  - `AuthorizeResult`: `PaymentRef string`, `Status string`, `AmountMinor int64`, `Currency string`
  - `CaptureRequest`: `PaymentRef string`, `AmountMinor int64`, `Currency string`, `IdempotencyKey string`
  - `CaptureResult`: `PaymentRef string`, `Status string`, `AmountMinor int64`, `Currency string`
  - `RefundRequest`: `PaymentRef string`, `AmountMinor int64`, `Currency string`, `Reason string`, `IdempotencyKey string`
  - `RefundResult`: `RefundRef string`, `PaymentRef string`, `Status string`, `AmountMinor int64`, `Currency string`
  - `StatusRequest`: `PaymentRef string`
  - `StatusResult`: `PaymentRef string`, `Status string`, `AmountMinor int64`, `Currency string`
  - `RawEvent`: `ID string`, `Type string`, `Payload []byte`, `Timestamp time.Time`, `Signature string`
  - `Transition`: `PaymentRef string`, `FromStatus string`, `ToStatus string`, `At time.Time`
- Key/token transfer formats: `payment_ref` is opaque; the dev-fake emits `fake_` prefixed refs only, and the contract suite asserts the `fake_` prefix for the dev-fake implementation. The Stripe adapter (TKT-156b) emits provider-issued refs, not asserted fake-prefixed. Idempotency keys: refunds use `refund:{payment_ref}:{seq}` where `seq` is a per-`payment_ref` monotonically increasing integer starting at 1. Authorize cannot use `deposit:{payment_ref}:{seq}` because `payment_ref` is the value authorize returns; the caller mints the authorize key before the call as `deposit:{booking_id}:{seq}` where `seq` is a per-`booking_id` monotonically increasing integer starting at 1, and passes it in `AuthorizeRequest.IdempotencyKey`. Booking-scoped refund keys are not minted by this port: the booking saga's `RefundIdempotencyKey` at `apps/core/internal/booking/settlement.go:249` returns `booking:{booking_id}:payment:deposit-refund` (a fixed descriptive slot, no `seq`) and that value is passed through as `RefundRequest.IdempotencyKey` when the saga calls this port; the `booking:{id}:payment:{seq}` shape named in that file's comment is the A1 namespace aspiration, not what the code returns today.
- Webhook contract: the fake verifies `HMAC-SHA256(secret, timestamp + "." + payload)` with a 300 second timestamp tolerance. The `verify → dedup → assert → transition` ordering is the contract; the fake's dedup is in-memory here, and the persistent `event.id` dedup table belongs to TKT-156b. Stripe SDK signature verification is not implemented here.
- Scenario prefixes (functional, not data): `fake:success:`, `fake:decline:`, `fake:dispute:`, `fake:delayed:` where `fake:delayed:` delivers a success after the test clock advances past the declared delay of `24h`. Test ids carry one of these prefixes to select the outcome deterministically. Identical scenario plus identical test seed must produce identical results across runs within one process.
- PAN denial: any entry payload containing a 13 to 19 digit run that passes a Luhn check is rejected before any state change with the sentinel `ErrPANRejected`. The error message must not contain the matched digit run. The check runs at every port method entry, including `IngestWebhook`.
- Test clock: interface `Clock` with `Now() time.Time` and `Advance(d time.Duration)`. The real clock returns wall time and a nil Advance. The fake clock is mutable and drives hold expiry and `fake:delayed:` delivery without wall-clock sleep.
- Backend selection: `PAYMENTS_BACKEND` env selects `devfake` in dev/test only. Under `APP_ENV=prod` any value other than `stripe` (the 156b value) refuses to boot, including `devfake`. Missing or unknown values also refuse to boot with a loud error. The prod-plus-devfake refusal message contains exactly the substring `not allowed when APP_ENV=prod`, as part of the full message `refusing to boot: devfake backend is not allowed when APP_ENV=prod`.
- Scope boundary: this ticket owns the port, the fake, and the contract suite. It does not own the booking state machine, webhook dedup table, or provider credentials. The booking saga's `Refund`-only `PaymentPort` (saga.go:319) remains for Timer-B; an adapter maps `RefundPayment` into it. Nothing in this ticket changes booking transitions.

## Acceptance criteria

- [ ] Port defined with the 4 ops + webhook ingress — pass bar: `go test -tags=devfake ./internal/payments -run TestPaymentPort -count=1` exits 0 and asserts all five methods exist with the committed signatures.
- [ ] Webhook path verifies signature and timestamp before any state mutation (ADR-007 A1 ordering) — pass bar: `go test -tags=devfake ./internal/payments -run TestWebhookVerifyFirst -count=1` exits 0, proving a bad-signature event fails with zero state change.
- [ ] Dev-fake deterministic — pass bar: `go test -tags=devfake ./internal/payments -run TestDevFakeDeterministic -count=2` exits 0 across both runs.
- [ ] Test clock travels holds without wall-clock waits — pass bar: `go test -tags=devfake ./internal/payments -run TestFakeClockAdvance -count=1` exits 0, and `grep -rn "time.Sleep" apps/core/internal/payments/payments_test.go` exits 1 (no matches).
- [ ] Prod binary cannot contain the fake — pass bar: `go list -f '{{.GoFiles}}' -tags=prod ./internal/payments` run from apps/core exits 0 and contains no `fake` file.
- [ ] Devfake build tag lists the fake file — pass bar: `go list -f '{{.GoFiles}}' -tags=devfake ./internal/payments` run from apps/core exits 0 and lists `devfake.go`.
- [ ] `APP_ENV=prod` plus devfake selection refuses boot with a loud error — pass bar: `go test -tags=devfake ./internal/payments -run TestSelection -count=1` exits 0, proving non-zero exit plus refusal containing the exact substring `not allowed when APP_ENV=prod`, and `grep -rn "not allowed when APP_ENV=prod" apps/core/internal/payments/payments.go` exits 0.
- [ ] Contract suite green against the fake — pass bar: `go test -tags=devfake ./internal/payments -run TestContract -count=1` exits 0.
- [ ] Suite asserts `fake_` fingerprints so fake artifacts cannot be mistaken for live — pass bar: the `TestContract` run exits 0 and `grep -rn "fake_" apps/core/internal/payments/payments_test.go` exits 0 and lists at least one assertion that fails if any returned ref lacks the `fake_` prefix.
- [ ] Duplicate-webhook dedup behaviour — pass bar: `go test -tags=devfake ./internal/payments -run TestDedup -count=1` exits 0, proving a second delivery of the same `event.id` returns the same `Transition` with no second state change.
- [ ] Amount/currency mismatch refusal — pass bar: `go test -tags=devfake ./internal/payments -run TestMismatch -count=1` exits 0, proving a capture or refund whose `AmountMinor` or `Currency` differs from the authorized values is refused with an error and no state change.
- [ ] PAN-shaped input rejected at every entry point — pass bar: `go test -tags=devfake ./internal/payments -run TestDenyPAN -count=1` exits 0.
- [ ] No PAN sentinel echo — pass bar (a): `grep -rn ErrPANRejected apps/core/internal/payments/payments.go` exits 0 and lists the sentinel definition.
- [ ] No PAN echo in errors or logs — pass bar (b): `grep -rn ErrPANRejected apps/core/internal/payments/payments_test.go` exits 0 and lists the `TestDenyPAN` assertion, and that test asserts the error text contains no 13 to 19 digit run.
- [ ] No live credentials in repo code or env examples — pass bar: `grep -R sk_live apps/core` exits 1 (no matches). This scan is narrowed to apps/core (which contains `apps/core/env.example`) because a docs scan can never exit 1 — prose in tickets names `sk_live` — and no `.env.example` file exists at the repository root, so any command naming one exits 2.
- [ ] QA gate: unit tests pass — pass bar: `go test -tags=devfake ./... -coverprofile=coverage.out` run from apps/core exits 0. This command generates `coverage.out` itself for the coverage bar below.
- [ ] QA gate: static analysis clean — pass bar: `go vet -tags=devfake ./...` run from apps/core exits 0 with no findings.
- [ ] QA gate: coverage threshold — pass bar: `go tool cover -func=coverage.out` run from apps/core exits 0 and reports coverage of 60% or more for the touched `internal/payments` package.
- [ ] Schema: no new tables in this phase — pass bar: `git status --porcelain -- apps/core/internal/models apps/core/migrations` is empty, proving no model or migration file was created or modified.

## Verification

```
cd apps/core && go test -tags=devfake ./... -coverprofile=coverage.out  → exit 0 (generates coverage.out)
cd apps/core && go tool cover -func=coverage.out  → exit 0, reports >=60% for internal/payments
cd apps/core && go vet -tags=devfake ./...  → exit 0, no findings
cd apps/core && go list -f '{{.GoFiles}}' -tags=prod ./internal/payments  → exit 0, no fake file listed
cd apps/core && go list -f '{{.GoFiles}}' -tags=devfake ./internal/payments  → exit 0, devfake.go listed
cd apps/core && go test -tags=devfake ./internal/payments -run 'TestPaymentPort|TestWebhookVerifyFirst|TestDevFakeDeterministic|TestFakeClockAdvance|TestSelection|TestContract|TestDedup|TestMismatch|TestDenyPAN' -count=1  → exit 0
grep -rn "time.Sleep" apps/core/internal/payments/payments_test.go  → exit 1 (no matches)
grep -rn "fake_" apps/core/internal/payments/payments_test.go  → exit 0, lists fake_ prefix assertion
grep -rn "not allowed when APP_ENV=prod" apps/core/internal/payments/payments.go  → exit 0, lists refusal message
grep -rn ErrPANRejected apps/core/internal/payments/payments.go  → exit 0, lists sentinel definition
grep -rn ErrPANRejected apps/core/internal/payments/payments_test.go  → exit 0, lists TestDenyPAN assertion
grep -R sk_live apps/core  → exit 1 (no matches)
git status --porcelain -- apps/core/internal/models apps/core/migrations  → empty output
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-06 | Supervisor (two-lane promotion pre-flight, pass 4) | Green review at HEAD 8e06dd50 | ACCEPT on both lanes — technical grade B+, lifecycle ACCEPT. Promotion verdict: Status draft → open; review evidence recorded in `docs/sessions/2026-11-06.md` (pass 4 section). |
| 2026-11-06 | backend-lead (dev step) | `go test -tags=devfake ./internal/payments -count=1` 9/9 tests PASS; `go vet -tags=devfake ./...` exit 0; payments coverage 88.5% (>=60% bar); `go list -tags=prod ./internal/payments` = `[payments.go]` (no fake file), `-tags=devfake` lists `devfake.go`; `time.Sleep` grep exit 1; `sk_live` grep exit 1; models/migrations porcelain empty | Dev slice green for every ticket Verification bar scoped to `internal/payments`. NOTE: repo-wide `go test -tags=devfake ./...` is RED for pre-existing, out-of-slice reasons (another lane's dirty `internal/server` tests: `TestStoreWrappedKeysLiveVenue` asserts on uncommitted test edits, `TestComposedSearchWritesAuditRow` requires `CSPRNG_RLS_TEST_DATABASE_URL`); not claimed as green. Status stays open; AC ticking, testing/static stages, and close remain with their QA-gate owners. |
| 2026-11-06 | backend-testing (QA gate step 2) | Code commit `929a8b2f704a37dec635912a01cd573d538fabe9`. Per-bar verbatim runs from `apps/core`: TestPaymentPort PASS (exit 0, `--- PASS: TestPaymentPort`); TestWebhookVerifyFirst PASS (exit 0); TestDevFakeDeterministic `-count=2` PASS (exit 0, `--- PASS` x2); TestFakeClockAdvance PASS (exit 0) + `grep -rn "time.Sleep" payments_test.go` exit 1 PASS; `go list -tags=prod` = `[payments.go]` PASS (no fake); `go list -tags=devfake` = `[devfake.go payments.go]` PASS; TestSelection PASS (exit 0) + `grep "not allowed when APP_ENV=prod" payments.go` exit 0 (line 218) PASS; TestContract PASS (exit 0); `fake_` grep exit 0 (lines 81,128-129,217-218,224-225,239) PASS; TestDedup PASS; TestMismatch PASS; TestDenyPAN PASS; `grep ErrPANRejected payments.go` exit 0 (lines 118-119,185) PASS; `grep ErrPANRejected payments_test.go` exit 0 (lines 322,325,328,331,338) PASS; `grep -R sk_live apps/core` exit 1 PASS; `go vet -tags=devfake ./...` exit 0 PASS; payments coverage `go test -tags=devfake ./internal/payments -coverprofile=coverage.out` + `go tool cover -func=coverage.out` exit 0, total 88.5% (>=60%) PASS; `git status --porcelain -- apps/core/internal/models apps/core/migrations` empty PASS; repo-wide `go test -tags=devfake ./... -count=1` FAIL — foreign-red only: `internal/server` FAIL (`TestStoreWrappedKeysJWTLiveVenueStores`, `TestStoreWrappedKeysLiveVenue`, `TestComposedSearchDenialWritesOneDenyPathAuditRecord`, `TestComposedSearchWritesAuditRow`), all in dirty foreign-lane `internal/server/*_test.go` files, never waived; `internal/payments` `ok` in same run. Verdict: all payments-scoped AC bars PASS; repo-wide QA bar FAIL on foreign red. No code edited, no ACs ticked. |
| 2026-11-06 | backend-qa (QA gate step 3, static) | Code commit `929a8b2f`, prior Audit row `75e82cd9`. From `apps/core`: `go vet -tags=devfake ./...` exit 0, no output; `go vet ./...` exit 0, no output; `go build ./internal/payments/` exit 0, no output; `go build -tags=devfake ./internal/payments/` exit 0, no output. From repo root: `gofmt -l apps/core/internal/payments/` exit 0, empty (no files listed); `grep -R sk_live apps/core` exit 1, no matches. | PASS — all static bars PASS, exact outputs as stated above. No code edited, no ACs ticked. |
| 2026-11-06 | backend-lead (QA gate step 4, code review) | Code commit 929a8b2f704a37dec635912a01cd573d538fabe9; preconditions verified: git status porcelain on ticket paths empty, landing commit carries Refs: TKT-156a, toolchain re-run from apps/core — go vet -tags=devfake and default exit 0, go build both tag sets exit 0, gofmt -l empty, go test -tags=devfake ./internal/payments -count=1 ok with 88.5% coverage, go tool staticcheck -checks SA1019 exit 0, go list -tags=prod = [payments.go] only and -tags=devfake lists devfake.go | grade A — PASS at A floor; do not close (doc-integrity gate and team-lead close remain). Per-criterion findings: A Quality — committed 5-method PaymentPort (payments.go:14-20) and exact ticket structs (payments.go:24-102), mutex-guarded fake state (devfake.go:58-67), explicit sentinel errors (payments.go:119-125), no TODO/panic/sk_live in package. B Pragmatic — diff is only the three payments files plus ticket row, no drive-by refactors, no live SDK or network calls per scope. C Secure — PAN Luhn scan (payments.go:162-189) runs at every entry (devfake.go:99,145,168,198,241), sentinel error never echoes the matched run (payments.go:119), webhook verify-first with 300s tolerance and hmac.Equal (devfake.go:215-247), fail-closed selection (payments.go:212-233) with prod+devfake refusal (payments.go:217-218); the default webhook secret (payments.go:225-227) is devfake-only and unreachable in prod because the prod refusal precedes the switch and prod builds exclude devfake.go. D Production-grade — deliberately not live-production in this slice: the live Stripe adapter is explicitly out of scope for TKT-156b and the stripe case fails closed (payments.go:229-230), while the no-infra devfake mode behind the PaymentPort seam is exercised by the suite and cannot serve prod traffic by build-tag exclusion (devfake.go:1) plus env refusal, so no fake-in-prod path exists as committed. E Testability — Clock seam (payments.go:105-116), FakeClock (devfake.go:23-43), nine tests (payments_test.go:34-348) cover lifecycle, verify-first, determinism, clock travel, selection, dedup, mismatch, PAN denial; coverage 88.5%. F Goal & Scope — all in-scope items delivered verbatim against ticket Implementation details (fake_ refs devfake.go:111,189; scenario prefixes devfake.go:89-96 with 24h DelayedDelay devfake.go:20; key helpers payments.go:128-141), no stubs, no booking import, no models or migrations in the commit. G Hygiene — go vet, gofmt, build, and staticcheck SA1019 all clean for the touched package as executed above, no deprecated API in new code, no deliberate hygiene exception taken. |
| 2026-11-06 | devops-qa (QA gate step 5, doc-integrity FINAL) | `node scripts/gate-doc-integrity.mjs` (full, repo root) exit 0 | PASS — TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=288  PLACEHOLDER=1  UNDATED=0. No REGRESSION finding; historical findings reported only. No code edited, no ACs ticked, do not close. |

## Risks / open questions

- Stripe-testmode semantic drift (e.g. event names, dispute lifecycle) — contract suite mirrors today's understanding; 156b reconciles against the live API and feeds corrections back.
- Scenario-prefix encoding must stay out of anything persisted as a real idempotency key (ADR-007 A6 opacity: opaque random values, no embedded refs).
