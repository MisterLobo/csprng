<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-156d — Payment port: replace devfake with the official stripe-mock harness

- **Type:** bugfix
- **Priority:** P5
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** architect
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); (pending) backend-dev (implementer); (pending) backend-testing (testing); (pending) backend-lead (QA code review); (pending) backend-lead (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-156](TKT-156-payment-live-money-movement.md) — replaces the dev-fake side of TKT-156a while preserving its port contract and test obligations.
- **Linked ADR:** [ADR-008](../adr/ADR-008-payment-provider.md) — Stripe-only pinning remains binding (reason for the swap: the only supported payment carrier is Stripe; the fake was a synthetic projection of Stripe-test mode for test fixtures).
- **Depends on:** TKT-156a (`docs/tickets/TKT-156a-payment-port-devfake.md`, `prep — landed, grade A`) — the port interface, the PAN denial, the idempotency keys, the HMAC-SHA256 webhook crypto are all kept intact; this ticket swaps the fixture backend.
- **References:** `github.com/stripe/stripe-mock` — the official simulator maintained by Stripe; the exact mode covered by this slice is described under Implementation details below. License row pinned: MIT.

<!-- Priority note: not P0/P1; the lane is not blocking the current onboard-journey ship path. P5 by analogy with 316h/316i which replace un-completed drafts. -->

## Goal

The port's dev/test path stops carrying a bespoke fake that shadows Stripe semantics with bespoke scenario prefixes (`fake:success:`, `fake:decline:`, `fake:delayed:`) and starts routing through the official `stripe-mock` binary (the same HTTP surface `test_mode` credentials would target), so the port's behavior is exercised against a sanctioned simulator at all times and drifts only when Stripe's own fixtures drift. The `devfake` module and its `//go:build devfake` selection branch are deleted; `PAYMENTS_BACKEND` still selects the `stripe` implementation, but test fixtures reach it over loopback HTTP instead of through a registered constructor branch.

## Background / context

- Stripe publishes the official simulator as `github.com/stripe/stripe-mock` (currently v0.206.0 — the version installed on this machine). It serves the real Stripe API surface over HTTP from a fixture JSON, including charge create/capture/authorize/cancel/refund and the webhook emit path. No real credential is required.
- The `devfake.go` file (`apps/core/internal/payments/devfake.go`, ~247 lines) implements a deterministic in-memory fake behind `//go:build devfake`; the test suite (`payments_test.go`) passes under that tag. The fake's `fake:success:`-style prefixes do not correspond to Stripe-test-mode behavior and give the caller a false sense of parity.
- The booking saga (`settlement.go`) and the (not yet started) Stripe adapter lane consume the same port — changing the underlying fixture backend must preserve the port shape and the Go-HTTP iteration pattern both must absorb identically.
- The `development`/`test` process env currently sets `APP_ENV=test` (per `.env`) and runs core locally; nothing in the current repo expects `PAYMENTS_BACKEND=fake` or `devfake`.

## Scope

- In scope — this ticket owns the substitution only:
  - Delete `apps/core/internal/payments/devfake.go` and the `//go:build devfake`-tagged `payments_test.go` (this lane rewires the test harness, it does not re-author the port interface).
  - Rewire `payments_test.go` (and the port lifecycle tests) to run against `stripe-mock`'s HTTP surface launched on `localhost:12111` (the default `stripe-mock` port; the exact port is pinned at Implementation details below to keep tests deterministic).
  - `PAYMENTS_BACKEND` continues to select `stripe` in all existing configurations. `devfake` is removed from the selection switch entirely (`payments.go`); an env value of `devfake` fails-closed the same way an unknown value today does.
  - `-tags=devfake` goes away.
  - Update the CI workflow / test wrapper if it explicitly passes `-tags=devfake`.
  - One evidence note in the ticket Decision log confirming the swap lands and the contract suite still gates the live adapter.
- Out of scope / non-goals:
  - No change to the port interface (`PaymentPort`, request/result/`RawEvent`/`Transition` structs) — the contract is preserved.
  - No change to the booking saga wiring (it is a consumer of the port, not part of this substitution).
  - No live Stripe credentials, no call to `api.stripe.com`, no webhook actual ingress wiring (that is 156b).
  - No reorder of adapter work or `Authorization`/`capture` semantics.
  - No edits to the `devfake` content under a new file — `devfake.go` is deleted outright by this ticket.

## Acceptance criteria

- [ ] AC1 — `apps/core/internal/payments/devfake.go` is deleted; `payments.go` selection switch keeps only `stripe`. Pass bar: `test ! -f apps/core/internal/payments/devfake.go && grep -c "devfake" apps/core/internal/payments/payments.go` returns `0`.
- [ ] AC2 — `payments_test.go` runs against `stripe-mock` on loopback HTTP (`http://localhost:12111`), no `fake:`-prefix assertions remain. Pass bar: `grep -rn "fake:" apps/core/internal/payments` returns zero hits.
- [ ] AC3 — The contract suite zero-tag invocation (`go test ./internal/payments -count=1`) exits 0 (tests that need the mock start it via `stripe-mock` in a `t.Cleanup(func())` teardown; the harness starts the binary itself via `exec.Command("stripe-mock", "-http-port", "12111")`).
- [ ] AC4 — `payments_test.go`'s first line does not reference `devfake`; `grep -c "//go:build" apps/core/internal/payments/payments_test.go` returns `0`.
- [ ] AC5 — Idempotency keys (`refund:{payment_ref}:{seq}`), PAN denial sentinel (`ErrPANRejected`), and webhook crypto (`HMAC-SHA256`, 300 s tolerance, verify-first) are unchanged from TKT-156a; the adapter lane consumes the same shapes without modification.
- [ ] AC6 — `go build ./internal/payments` exits 0; `go vet ./internal/payments` exits 0. No build tags needed.
- [ ] AC7 — `go build -tags=ci` if such a tag exists, or plain `go build ./cmd/core` exits 0 (the port is still compiled in prod; selection still fails-closed absent `PAYMENTS_BACKEND=stripe`).

## Implementation details

The revision is fixture-substitution. Nothing else settles on the `PaymentPort` seam.

1. **`stripe-mock` version pinned by package manager**: the harness requires `stripe-mock@v0.206.0` (the current `latest` at cut). The tool is fetched via `go install github.com/stripe/stripe-mock@latest`; the license MIT row is filed in `docs/architecture/license-policy.md` as PART of this ticket (one row, `MIT | github.com/stripe/stripe-mock | v0.206.0`, `libs-comparison: fixture-only`).

2. **Test harness startup** (inside `payments_test.go`):
   ```go
   func startMock(t *testing.T) (addr string, stop func()) {
       cmd := exec.Command("stripe-mock",
           "-http-port", "24211",
           "-http-addr", "127.0.0.1")
       // ... poll /v1/charges until http.OK twice, then return
   }
   ```
   Port `24211` is pinned (not `12111`) so other services on default ports are not accidentally shadowed; the value is documented in a test comment.
   Every test that calls `NewPort(t)` triggers `startMock` once (shared state per test) or once per test group; whichever matches the existing structure.

3. **Test values**: PAN `4242424242424242` is special-cased in `stripe-mock`; the PAN denial vectors must be rewritten to use an adjacent `4242424242424243` (or another non-Luhn run) and `4242424242424241` (invalid Luhn residue) for the denial-path test.

4. **The `Cert`/`charge.create` responses** are fixture-derived and deterministic across runs of the same binary/fixture version. Tests assert on SHAPE (`status == "succeeded"`) never on literal fixture bodies.

5. **Env**: tests inject `PAYMENTS_BACKEND=stripe` + `STRIPE_API_KEY=sk_test_123` + `STRIPE_MOCK_ADDR=http://127.0.0.1:24211` purely for the fixture runtime; these are not read outside the payments package.

6. **Removal of `PAYMENTS_BACKEND=devfake`**: `payments.go` `NewPort` currently has a `devfake` branch; delete it. `APP_ENV=prod` + `devfake` was a redundant double-fail-closed guard; with `devfake` gone, prod cannot reach a fake by accident.

7. **The `//go:build devfake` build tag** vanishes; zero tags anywhere in `payments/`.

## Plan

1. Cut `draft`; two read-only lanes do the pre-flight (security checks: no live credential paths leaking to test env; no `APP_ENV=prod` bypass; mock remains loopback-only; and backend-lead checks: files touched = `payments.go`, `payments_test.go`, `payments/devfake.go` (deleted), `docs/architecture/license-policy.md` (row), CI/YAML wrapper `.yml`/`.yaml` if any references `devfake`), fix→ACCEPT loop (max 10).
2. Promote `open` on ACCEPT; dispatch to `backend-dev`.
3. Implementation: delete fake, rewire tests against `stripe-mock`, verify in both dev and test-tagged mode (if any), then QA gates (go test, go vet, coverage ≥ 60% of the package).
4. Code review (backend-lead) — A-floor required; commit under `Refs: TKT-156d`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Swap `devfake.go` for the official `stripe-mock` binary | The fake shadowed Stripe semantics (`fake:success:` prefixes) instead of sharing them; the behavioral drift between devfake tests and real Stripe behavior would be rediscovered at `TKT-156b` cutover — which is the wrong place for that. Stripe maintains the mock officially; our fake was building a divergence deliberately. | Keeping devfake and diverging-accepted (rejected: hides the drift; cutover risk), writing a new fake (same category), recording HTTP fixtures (rejected: opaque fixtures rot whenever Stripe bumps fixtures; mock stays honest by tracking the real API). |
| 2026-11-12 | Deletion > feature-flagged retirement | Deleting `devfake.go` and the `devfake` branch together makes any `PAYMENTS_BACKEND=devfake` a hard unknown-value boot failure — stricter than today, and directly prevents a forgotten `devfake` env surviving deploys. | Feature flag `PAYMENTS_DEVFAKE=true` (rejected: leaves a live toggle for an already-unsupported branch; a forgotten env in prod would silently re-enable fake eligibility). |
| 2026-11-12 | Port interface unchanged | The contract suite gates the adapter (`156b`); changing the port shape now re-freezes `156b`'s shape against the fake, which has been burned before with every scope extension. | Adding optional ops now (rejected: unused surface paid for by every implementation). |
| 2026-11-12 | Loopback port pinned at `24211` (not `12111`) | Avoids socket collisions with any other service already on `12111`, including `stripe-mock` invoked by CI if any; the address is documented in a test comment so future lanes don't silently collide. | Using 12111 (rejected: drives accidental collisions with dev defaults from the broader Stripe ecosystem). |
| 2026-11-12 | Package license reference added to license-policy.md | `stripe-mock` v0.206.0 MIT row is added to the registry so the adoption remains visible to anyone reviewing license policy; this is a required step under `docs/architecture/license-policy.md`'s registry maintenance rule per adoption of any new component/module. | Omitting the row (rejected: the house license-first rule would flag the absence at pre-flight). |

## Files touched

`apps/core/internal/payments/{payments.go, devfake.go (deleted), payments_test.go}`, `docs/architecture/license-policy.md` (append MIT row), optionally CI/YAML wrapper files if they reference `-tags=devfake`, `docs/sessions/2026-11-12.md` (this lane's section).

## Verification

B. To be filled per AC3/AC4.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | Replaces TKT-156a's fake-only scope; pre-flight owed before promotion. |
