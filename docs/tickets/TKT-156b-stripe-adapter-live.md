# Ticket: Stripe adapter live (testmode)

- **Type:** feature
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-09-23
- **Depends on:** `docs/tickets/TKT-156a-payment-port-devfake.md` (port contract + suite to satisfy), `docs/adr/ADR-008-payment-provider.md` (Stripe-only decision), `docs/tickets/TKT-156-payment-live-money-movement.md` (parent sequencing)
- **Linked sessions:** `docs/sessions/2026-09-23.md`

## Goal

The port from TKT-156a is implemented against live Stripe APIs (testmode in staging): manual-capture PaymentIntents, deterministic refunds, provider payouts, dispute holds, and a signature-verified webhook endpoint with persistent event dedup — with the contract suite green against BOTH the dev-fake and this adapter.

## Background / context

- Port + contract suite exist (156a). This ticket is the second implementation of that contract, against Stripe testmode, per ADR-008 (PaymentIntent `capture_method: manual`, refund via cancellation saga, dispute webhooks).
- Settlement expectations: `docs/architecture/marketplace-settlement-model.md` (Transfer-vs-Payout open item 1, amount/currency rules, 48h hold, net settlement).
- Transition safety: ADR-007 A1 (verify → dedup on `event.id` → amount/currency assertion → transition; mismatch = no transition + alert), A6/§6.2 (opaque namespaced idempotency keys `booking:{id}:payment:{seq}`, never PII).

## Scope

- In scope:
  - Provider onboarding: Stripe connected-account setup per provider; resolves Transfer vs Payout (settlement §12 item 1) and records the choice.
  - `PaymentIntent` manual-capture wiring (authorize at PENDING, capture at HELD per A1 PI events `payment_intent.succeeded` / `payment_intent.payment_failed`).
  - Refund execution with deterministic idempotency keys (`refund:{payment_ref}:{seq}`), safe to retry through the cancellation saga.
  - Payouts via Transfer/Payout per the onboarding decision; dispute webhook (`charge.dispute.*`) holds payout for disputed transactions.
  - Live webhook endpoint: signature + timestamp-tolerance verification, persistent `event.id` dedup table, amount/currency assertion before transition, idempotent CAS (compare-and-swap on status) transitions.
  - Staging runs on live-testmode creds; dev-fake is never selected outside dev/test.
- Out of scope / non-goals:
  - Cutover, secret rotation, stub deletion (156c).
  - Subscription billing, tax/FX (deferred per settlement-model §8).
  - Real-funds transactions (156c first-live-transaction).

## Plan

1. Resolve connected-account model (Transfer vs Payout) with provider onboarding (TKT-050 interface); record decision + reasoning in this ticket's log.
2. Implement adapter: authorize/capture/refund/status + Stripe-Idempotency-Key pass-through derived from the deterministic refund/payment keys.
3. Webhook endpoint: verify signature + timestamp → dedup insert on `event.id` (unique constraint wins races) → assert amount/currency equals booking deposit → CAS status transition; mismatch/deny paths emit alerts, never transitions.
4. New `webhook_events` (or equivalent) dedup table via the Go-first chain: Bun model → register in `PublicModels()`/`TenantModels()` → `migrate diff` SQL (+ `.down.sql`) → model + SQL in the same commit.
5. Run the 156a contract suite unchanged against the adapter; add adapter-only tests (signature fixtures, timestamp-skew refusal, dispute-hold).
6. Stage with live-testmode keys; prove fake-unreachable in staging (env audit).

## Decision log (reasoning required)

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-09-23 | Adapter is a second port implementation, no port changes to accommodate Stripe | Contract stability is the whole point of 156a; bending the port to the vendor re-couples callers | Port extensions "just for Stripe" (rejected: breaks fake/adapter interchangeability) |
| 2026-09-23 | Dedup is a persistent table with unique `event.id`, checked after verify, before mutate | In-memory dedup loses races across restarts/replicas; A1 orders verify-first so attackers cannot pollute the table | In-memory dedup (rejected: lost on restart, racy); dedup-before-verify (rejected: unauthenticated writes) |
| 2026-09-23 | Status transitions are CAS on expected-previous-state | Webhook redelivery + saga retries converge on the same transition; CAS makes double-delivery a no-op instead of a double-charge | Blind UPDATE (rejected: redelivered events could double-apply) |
| 2026-09-23 | Staging uses live-testmode creds, never the dev-fake | Staging must prove the real integration; fake-in-staging would green-light an untested adapter | Fake allowed in staging (rejected: false confidence at the cutover gate) |

## Acceptance criteria

- [ ] Contract suite from 156a green against the adapter WITHOUT modification (plus adapter-only webhook/dispute tests green).
- [ ] Manual-capture flow proven in testmode: authorize → `payment_intent.succeeded` → capture → HELD; failure event → no HELD.
- [ ] Webhook endpoint: bad signature / stale timestamp refused before any DB write; replayed `event.id` deduped (unique-violation path tested); amount/currency mismatch → no transition + alert.
- [ ] Refund retry-safe: same deterministic key returns the original refund, never a second one (testmode proof).
- [ ] Disputed transaction holds payout until dispute resolves (unit + testmode webhook proof or documented testmode gap with fake-covered logic).
- [ ] Transfer-vs-Payout resolved, recorded, and wired to provider onboarding.
- [ ] Staging env audit: `PAYMENTS_BACKEND=stripe`, testmode keys only, dev-fake unreachable.
- [ ] QA gate: `go test ./...` green + `go vet ./...` clean + coverage ≥60% for touched `internal/` packages.
- [ ] Migration-policy chain (dedup table): Bun model struct → registered in `PublicModels()`/`TenantModels()` → `migrate diff` SQL (NOT handwritten, WHY comment, `.down.sql` present) → model + SQL same commit → model fields ≡ SQL columns.

## Verification

<`go test ./...`, `go vet ./...`, coverage output; contract-suite runs against both backends; testmode dashboard refs for PI/refund/dispute events; `migrate status` showing the dedup migration applied + rollback dry-run.>

## Risks / open questions

- Settlement §12 items 2 (batch window) and 6 (dispute rule detail) may force payout-hold-by-default if product does not rule in time.
- Stripe testmode gaps (test-clock coverage of 48h holds, dispute simulation fidelity) — gaps documented, logic covered against the fake.
- Webhook endpoint needs rate-limiting/authZ review with security before staging exposure.
