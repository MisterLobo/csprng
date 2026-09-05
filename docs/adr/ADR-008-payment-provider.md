# ADR-008: Payment Provider

- **Status:** accepted
- **Tags:** backend, security, database
- **Date:** 2026-09-06

## Context

The platform requires a payment provider that satisfies the following constraints:

- **OSS licensing:** Self-hostable, no SaaS-only vendors
- **Booking flows:** Deposit capture, balance collection, refund processing, subscription billing
- **Privacy:** GDPR-compliant by architecture; minimal PII collection
- **Self-hosted:** Full control over payment data; no vendor lock-in
- **Chargebacks:** Built-in dispute handling

Evaluated providers and reasons for rejection:

| Provider      | Reason rejected                             |
| ------------- | ------------------------------------------- |
| Stripe        | SaaS only, not self-hostable                |
| Paddle        | Merchant of Record model, not self-hostable |
| Lemon Squeezy | Merchant of Record model, not self-hostable |
| UniPayment    | Proprietary, no OSS                         |
| Corbado       | Auth platform, not payments                 |
| ACH/SWIFT     | Too slow for booking flows                  |
| Monero alone  | No booking semantics, XMR volatility        |

---

## Decision

### Primary: Kill Bill (Apache-2.0)

Kill Bill is adopted as the primary payment platform for all booking-related payment flows:

| Capability           | Implementation                                                          |
| -------------------- | ----------------------------------------------------------------------- |
| Deposit capture      | Kill Bill plugin triggers `charge.succeeded` webhook on deposit payment |
| Refund processing    | Kill Bill `refund` endpoint via `BookingCancellationWorkflow` saga      |
| Subscription billing | Kill Bill subscriptions for recurring service providers                 |
| Invoice generation   | Kill Bill invoice API for balance collection post-session               |
| Chargeback handling  | Built-in Kill Bill dispute workflow                                     |
| Currencies           | 135+ supported currencies                                               |
| PCI scope            | Merchant controls via plugin; card data never touches our servers       |

Kill Bill is Java-based and requires a custom payment gateway plugin (e.g., Stripe Gateway or Adyen plugin) for actual card processing. The platform operates as the merchant; Kill Bill provides the billing engine, invoice management, and subscription state machine.

### Hybrid: Lightning Network (MIT)

For privacy-conscious users, Lightning Network via `lnd` provides an optional anonymous payment channel:

| Capability  | Implementation                           |
| ----------- | ---------------------------------------- |
| License     | MIT                                      |
| Self-hosted | Full control via own `lnd` node          |
| PII         | None collected                           |
| Chargebacks | Not applicable (no-chargeback by design) |
| Currency    | BTC only                                 |

Lightning is used for anonymous top-up into a platform wallet balance. It does **not** provide native booking semantics (no deposit hold, no refund workflow, no invoice generation). The booking engine treats Lightning wallet balance as a pre-paid credit instrument.

### Responsibility Matrix

| Feature              | Kill Bill | Lightning               |
| -------------------- | --------- | ----------------------- |
| Deposit capture      | ✅        | ❌                      |
| Balance collection   | ✅        | ❌ (wallet top-up only) |
| Refund processing    | ✅        | ❌                      |
| Subscription billing | ✅        | ❌                      |
| Invoice generation   | ✅        | ❌                      |
| Dispute handling     | ✅        | ❌                      |
| Anonymous payment    | ❌        | ✅ (BTC only)           |
| Pre-paid wallet      | ❌        | ✅                      |

---

## Consequences

### Positive

1. **Full control over payment data:** Self-hosted Kill Bill means card data flows through our infrastructure via the gateway plugin, not a third-party SaaS.
2. **OSS compliance:** Apache-2.0 for Kill Bill, MIT for Lightning — both are permissive OSS licenses with no copyleft implications.
3. **GDPR-compliant by architecture:** PII is minimized; Lightning path collects no PII; Kill Bill provides data export/erasure APIs.
4. **No vendor lock-in:** Both components are self-hostable. If Kill Bill is decommissioned, invoices and transactions are exportable.
5. **Privacy-preserving hybrid:** Users who refuse to provide card details can use Lightning for wallet top-up; no booking semantics lost.
6. **Mature platform:** Kill Bill has 10+ years of production use, 5.7k GitHub stars, and an active contributor community.

### Negative

1. **Kill Bill is Java:** Operations complexity is higher than a Go-based service. JVM tuning, monitoring, and deployment require Java expertise.
2. **Card gateway plugin required:** Kill Bill does not process cards directly. A plugin (Stripe, Adyen, Braintree) must be integrated and maintained. This adds a third-party dependency for the actual card processing.
3. **Booking semantics custom-built on top:** Kill Bill provides the billing engine, not a booking-specific state machine. Deposit holds, cancellation workflows, and refund tier logic (ADR-007 §5) are implemented on top of Kill Bill's invoice/payment APIs.
4. **Lightning BTC volatility:** Wallet balance is denominated in satoshis; USD equivalent fluctuates. Booking deposits collected via Lightning must be converted to stable value promptly or the platform bears exchange risk.
5. **No native multi-currency pricing in Lightning:** Lightning wallet is BTC-denominated; FX conversion for non-BTC bookings must be handled outside the Lightning integration.

---

## References

- [ADR-007: Booking and Scheduling Engine](./ADR-007-booking-scheduling-engine.md) — booking state machine, refund tier implementation
- [ADR-002: Temporal Workflows](./ADR-002-temporal-workflows.md) — saga pattern for payment compensation
- [ADR-004: RBAC and RLS](./ADR-004-rbac-rls.md) — tenant isolation for payment data
- [Kill Bill Documentation](https://docs.killbill.io/) — plugin architecture, invoice API, subscription state machine
- [lnd Documentation](https://lightning.engineering/) — Lightning Network node operation

---

## Deferred

| Item                                                | Owner   | Blocking | Notes                                             |
| --------------------------------------------------- | ------- | -------- | ------------------------------------------------- |
| Card gateway plugin selection (Stripe vs Adyen)     | Backend | Yes      | Blocks payment capture; must decide before launch |
| BTC/USD exchange rate handling for Lightning wallet | Backend | Yes      | Fluctuation risk; need FX policy                  |
| Lightning invoice generation for wallet top-up      | Backend | No       | Can ship with Kill Bill only, add Lightning later |
| Kill Bill high-availability deployment              | Ops     | No       | Single-node acceptable for v1                     |
