<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Payment port + deterministic dev-fake

- **Type:** feature
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-09-23
- **Depends on:** `docs/tickets/TKT-156-payment-live-money-movement.md` (parent phase map), `docs/adr/ADR-008-payment-provider.md` (Stripe-only semantics to mirror), `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` Phase 0 (deposit-step stub boundary being replaced)
- **Linked sessions:** `docs/sessions/2026-09-23.md`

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

## Implementation details

- Port package: `apps/core/internal/payments/`, Go package `payments`. This is a new package; it does not live inside `apps/core/internal/booking/` and must not import booking, so there is no import cycle.
- Port interface (commit exactly): `PaymentPort` with five methods — `AuthorizeDeposit(ctx, AuthorizeRequest) (AuthorizeResult, error)`, `CaptureDeposit(ctx, CaptureRequest) (CaptureResult, error)`, `RefundPayment(ctx, RefundRequest) (RefundResult, error)`, `Status(ctx, StatusRequest) (StatusResult, error)`, `IngestWebhook(ctx, RawEvent) (Transition, error)`.
- Key/token transfer formats: `payment_ref` is opaque; the dev-fake emits `fake_` prefixed refs only, and the contract suite asserts the `fake_` prefix for the dev-fake implementation. The Stripe adapter (TKT-156b) emits provider-issued refs, not asserted fake-prefixed. Idempotency keys: authorizations use `deposit:{payment_ref}:{seq}`, refunds use `refund:{payment_ref}:{seq}` where `seq` is a per-`payment_ref` monotonically increasing integer starting at 1. Booking-scoped keys of the form `booking:{id}:payment:{seq}` are created by the booking saga (booking/settlement.go) and passed through, not minted by this port.
- Webhook contract: the fake verifies `HMAC-SHA256(secret, timestamp + "." + payload)` with a 300 second timestamp tolerance. The `verify → dedup → assert → transition` ordering is the contract; the fake's dedup is in-memory here, and the persistent `event.id` dedup table belongs to TKT-156b. Stripe SDK signature verification is not implemented here.
- Scenario prefixes (functional, not data): `fake:success:`, `fake:decline:`, `fake:dispute:`, `fake:delayed:` where `fake:delayed:` delivers a success after the test clock advances past the declared delay. Test ids carry one of these prefixes to select the outcome deterministically. Identical scenario plus identical test seed must produce identical results across runs within one process.
- PAN denial: any entry payload containing a 13 to 19 digit run that passes a Luhn check is rejected before any state change with the sentinel `ErrPANRejected`. The error message must not contain the matched digit run. The check runs at every port method entry, including `IngestWebhook`.
- Test clock: interface `Clock` with `Now() time.Time` and `Advance(d time.Duration)`. The real clock returns wall time and a nil Advance. The fake clock is mutable and drives hold expiry and `fake:delayed:` delivery without wall-clock sleep.
- Backend selection: `PAYMENTS_BACKEND` env selects `devfake` in dev/test only. Under `APP_ENV=prod` any value other than `stripe` (the 156b value) refuses to boot, including `devfake`. Missing or unknown values also refuse to boot with a loud error.
- Scope boundary: this ticket owns the port, the fake, and the contract suite. It does not own the booking state machine, webhook dedup table, or provider credentials. The booking saga's `Refund`-only `PaymentPort` (saga.go:319) remains for Timer-B; an adapter maps `RefundPayment` into it. Nothing in this ticket changes booking transitions.

## Acceptance criteria

- [ ] Port defined with the 4 ops + webhook ingress — pass bar: `go test ./internal/payments -run TestPaymentPort -count=1` exits 0 and asserts all five methods exist with the committed signatures.
- [ ] Webhook path verifies signature and timestamp before any state mutation (ADR-007 A1 ordering) — pass bar: `go test ./internal/payments -run TestWebhookVerifyFirst -count=1` exits 0, proving a bad-signature event fails with zero state change.
- [ ] Dev-fake deterministic — pass bar: `go test ./internal/payments -run TestDevFakeDeterministic -count=2` exits 0 across both runs.
- [ ] Test clock travels holds without wall-clock waits — pass bar: `go test ./internal/payments -run TestFakeClockAdvance -count=1` exits 0, no `time.Sleep` present in the test.
- [ ] Prod binary cannot contain the fake — pass bar: `go list -f '{{.GoFiles}}' -tags=prod ./internal/payments` run from apps/core exits 0 and contains no `fake` file.
- [ ] `APP_ENV=prod` plus devfake selection refuses boot with a loud error — pass bar: `go test ./internal/payments -run TestSelection -count=1` exits 0, proving non-zero exit plus refusal message for prod+devfake selection.
- [ ] Contract suite green against the fake — pass bar: `go test ./internal/payments -run TestContract -count=1` exits 0.
- [ ] Suite asserts `fake_` fingerprints so fake artifacts cannot be mistaken for live — pass bar: the `TestContract` run exits 0 and includes a prefix assertion that fails if any returned ref lacks `fake_`.
- [ ] PAN-shaped input rejected at every entry point — pass bar: `go test ./internal/payments -run TestDenyPAN -count=1` exits 0.
- [ ] No PAN echo in errors or logs — pass bar: `grep -r ErrPANRejected apps/core/internal/payments` exits 0 and the error text asserted in `TestDenyPAN` contains no digit run.
- [ ] No live credentials in repo, env examples, or testdata — pass bar: `grep -R sk_live apps/core docs .env.example` exits 1 (no matches).
- [ ] QA gate green — pass bar: `go test ./...` exits 0, `go vet ./...` exits 0, and `go tool cover -func=coverage.out` reports coverage of 60% or more for the touched `internal/payments` package.
- [ ] Schema: no new tables in this phase — pass bar: `git status --porcelain -- apps/core/internal/models apps/core/migrations` is empty, proving no model or migration file was created or modified.

## Verification

```
cd apps/core && go test ./... -coverprofile=coverage.out  → exit 0; go tool cover -func=coverage.out shows >=60% for internal/payments
cd apps/core && go vet ./...  → exit 0, no findings
cd apps/core && go list -f '{{.GoFiles}}' -tags=prod ./internal/payments  → exit 0, no fake file listed
cd apps/core && go test ./internal/payments -run 'TestPaymentPort|TestWebhookVerifyFirst|TestDevFakeDeterministic|TestFakeClockAdvance|TestSelection|TestContract|TestDenyPAN' -count=1  → exit 0
grep -R sk_live apps/core docs .env.example  → exit 1 (no matches)
git status --porcelain -- apps/core/internal/models apps/core/migrations  → empty output
```

## Risks / open questions

- Stripe-testmode semantic drift (e.g. event names, dispute lifecycle) — contract suite mirrors today's understanding; 156b reconciles against the live API and feeds corrections back.
- Scenario-prefix encoding must stay out of anything persisted as a real idempotency key (ADR-007 A6 opacity: opaque random values, no embedded refs).
