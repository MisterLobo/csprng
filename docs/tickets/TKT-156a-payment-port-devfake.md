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

## Acceptance criteria

- [ ] Port defined with the 4 ops + webhook ingress; webhook path verifies signature/timestamp before any state mutation (ADR-007 A1 ordering).
- [ ] Dev-fake deterministic: same seed + scenario prefix ⇒ same outcome; test clock travels holds without wall-clock waits.
- [ ] Prod binary cannot contain the fake (`go list` with prod tags shows no devfake files) AND `APP_ENV=prod` + devfake selection refuses boot with a loud error.
- [ ] Contract suite green against the fake; suite asserts `fake_` fingerprints so fake artifacts can never be mistaken for live.
- [ ] PAN-shaped input rejected at every entry point (unit-tested, including no-PAN-echo in errors/logs).
- [ ] No live credentials in repo, env examples, or testdata (grep-verified).
- [ ] QA gate: `go test ./...` green + `go vet ./...` clean + coverage ≥60% for touched `internal/` packages.
- [ ] Schema: no new tables in this phase — migration policy not triggered (any later schema need goes through the Go-first chain).

## Verification

<`go test ./...`, `go vet ./...`, `go tool cover -func=coverage.out` outputs; prod-tag `go list` showing fake exclusion; boot-refusal log for prod+devfake; grep proving no live keys.>

## Risks / open questions

- Stripe-testmode semantic drift (e.g. event names, dispute lifecycle) — contract suite mirrors today's understanding; 156b reconciles against the live API and feeds corrections back.
- Scenario-prefix encoding must stay out of anything persisted as a real idempotency key (ADR-007 A6 opacity: opaque random values, no embedded refs).
