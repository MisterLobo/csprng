# ADR-008: Payment Provider

- **Status:** accepted
- **Tags:** backend, security, database
- **Date:** 2026-09-06
- **Amended:** 2026-09-06 — external providers adopted; Kill Bill rejected

> **Self-hosted exception:** Payment providers are **exempt from the self-hosted requirement** (per architecture decision 2026-09-06). The operational and maintenance burden of self-hosted payment infrastructure (Kill Bill JVM, plugin ecosystem, card gateway) outweighs the control benefit at this stage. External providers are adopted as primary; Lightning Network remains self-hosted for privacy-conscious users.

---

## Context

The platform requires a payment provider that satisfies the following constraints:

- **Booking flows:** Deposit capture, balance collection, refund processing, subscription billing
- **Privacy:** GDPR-compliant by architecture; minimal PII collection
- **Chargebacks:** Built-in dispute handling
- **Self-hosted exception:** Payment providers are an exception to the self-hosted rule. External SaaS providers are acceptable for payment processing.

Evaluated providers:

| Provider            | License     | Decision                                                                                                     | Notes                                                     |
| ------------------- | ----------- | ------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------- |
| **Stripe**          | Proprietary | **Primary** — adopted                                                                                        | SaaS; best booking semantics; full feature set            |
| **Paddle**          | Proprietary | **Secondary** — Merchant of Record                                                                           | SaaS; MoR model; handles VAT/tax compliance               |
| **Lemon Squeezy**   | Proprietary | **Secondary** — MoR                                                                                          | SaaS; MoR; good for indie developers                      |
| **Kill Bill**       | Apache-2.0  | **Rejected** — JVM overhead, plugin maintenance burden, operational complexity too high for stage of project |
| **Lightning (lnd)** | MIT         | **Retained** — privacy option                                                                                | Self-hosted; anonymous BTC payments; no booking semantics |
| **ACH/SWIFT**       | —           | Rejected — too slow for booking flows                                                                        |
| **Monero**          | MIT         | Rejected — no booking semantics, XMR volatility                                                              |

---

## Decision

### Primary: Stripe

Stripe is adopted as the primary payment provider for all booking-related payment flows:

| Capability           | Implementation                                             |
| -------------------- | ---------------------------------------------------------- |
| Deposit capture      | Stripe `PaymentIntent` with `capture_method: manual`       |
| Balance collection   | Stripe `Invoice` + `charge` post-session                   |
| Refund processing    | Stripe `refund` API via `BookingCancellationWorkflow` saga |
| Subscription billing | Stripe `Subscription` for recurring service providers      |
| Invoice generation   | Stripe `Invoice` API + hosted invoice pages                |
| Dispute handling     | Stripe `Dispute` webhooks + dashboard                      |
| Currencies           | 135+ supported currencies, multi-currency pricing          |
| PCI scope            | Stripe handles card data; our servers never see PANs       |

### Secondary: Paddle

Paddle is adopted as a secondary provider, specifically for:

| Capability         | Implementation                                           |
| ------------------ | -------------------------------------------------------- |
| VAT/tax compliance | Paddle handles EU VAT, US sales tax automatically        |
| Global tax filing  | Paddle files returns in supported jurisdictions          |
| MoR model          | Paddle is the merchant of record; lower PCI scope for us |

Use Paddle when tax compliance overhead outweighs Stripe's flexibility (e.g., EU-focused products).

### Retained: Lightning Network (MIT, self-hosted)

For privacy-conscious users who refuse card processing, Lightning Network via a self-hosted `lnd` node provides an anonymous payment channel:

| Capability  | Implementation                           |
| ----------- | ---------------------------------------- |
| License     | MIT                                      |
| Self-hosted | Full control via own `lnd` node          |
| PII         | None collected                           |
| Chargebacks | Not applicable (no-chargeback by design) |
| Currency    | BTC only                                 |

Lightning is used for anonymous top-up into a platform wallet balance. It does **not** provide native booking semantics (no deposit hold, no refund workflow, no invoice generation). The booking engine treats Lightning wallet balance as a pre-paid credit instrument.

### What Is Outsourced vs Retained

| Concern               | Provider                | Why                               |
| --------------------- | ----------------------- | --------------------------------- |
| Card processing       | Stripe / Paddle         | PCI DSS compliance, card networks |
| Dispute handling      | Stripe / Paddle         | Built-in, mature                  |
| Invoice generation    | Stripe / Paddle         | APIs, hosted pages                |
| Tax/VAT compliance    | Paddle                  | MoR handles this natively         |
| Booking state machine | **Platform (Temporal)** | ADR-007 owns booking semantics    |
| Refund tier logic     | **Platform (Temporal)** | ADR-007 §5 cancellation policy    |
| Anonymous BTC wallet  | **Self-hosted (lnd)**   | Privacy; no external dependency   |
| Wallet balance ledger | **Platform (Percona)**  | Percona owns all platform state   |

---

## Consequences

### Positive

1. **Zero JVM overhead:** No self-hosted Java billing engine to operate. Stripe/Paddle handle the payment state machine.
2. **Mature dispute handling:** Stripe's dispute workflow is battle-tested across millions of businesses.
3. **Tax compliance via Paddle:** EU VAT, sales tax, and global filing handled by the provider — not built from scratch.
4. **PCI scope minimization:** Card data never touches our servers. Stripe/Paddle are Level 1 PCI DSS compliant.
5. **Rapid onboarding:** Stripe's APIs and SDKs are well-documented. Integration time is days, not months.
6. **Privacy option preserved:** Lightning Network remains self-hosted for users who refuse card processing.

### Negative

1. **Vendor dependency:** Payment data flows through Stripe/Paddle. If a provider deprecates an API or changes pricing significantly, migration cost is non-trivial.
2. **SaaS cost:** Stripe charges ~2.9% + 30¢ per transaction. Paddle charges ~5% + 10¢ (includes tax handling). Kill Bill would eliminate per-transaction fees but introduces operational cost.
3. **Data residency:** Stripe/Paddle store transaction data on their infrastructure. This is standard for payment processors but may affect data residency choices.
4. **Paddle MoR trade-off:** When using Paddle, Paddle is the merchant of record. This means legal entity on the receipt differs from our platform. Some customers may find this confusing.
5. **Lightning BTC volatility:** Wallet balance is denominated in sats; USD equivalent fluctuates. Booking deposits via Lightning must be converted to stable value promptly.

### Exception Justification

The self-hosted rule is waived for payment providers because:

1. **PCI DSS complexity:** Self-hosted billing engines require maintaining PCI DSS compliance at the highest level. Stripe/Paddle handle this as their core competency.
2. **Kill Bill operational burden:** JVM tuning, plugin maintenance, card gateway integration, and billing state machine management would consume significant engineering capacity at a stage where product-market fit is still being established.
3. **Cost trade-off:** Kill Bill eliminates per-transaction fees but requires dedicated Java/Ops expertise. At early stage, per-transaction fees are preferable to operational complexity.
4. **Vendor lock-in is acceptable for payments:** Unlike data or cryptography, payment providers are inherently third-party. Even self-hosted Kill Bill would require a card gateway plugin (Stripe, Adyen) which creates the same dependency.

---

## Deferred

| Item                                           | Owner   | Blocking | Notes                                           |
| ---------------------------------------------- | ------- | -------- | ----------------------------------------------- |
| Stripe vs Paddle selection per product         | Backend | No       | Both adopted; product team chooses per offering |
| Lightning BTC/USD exchange rate handling       | Backend | Yes      | Fluctuation risk; need FX conversion policy     |
| Lightning invoice generation for wallet top-up | Backend | No       | Can ship with Stripe only, add Lightning later  |

---

## References

- [ADR-007: Booking and Scheduling Engine](./ADR-007-booking-scheduling-engine.md) — booking state machine, refund tier implementation
- [ADR-002: Temporal Workflows](./ADR-002-temporal-workflows.md) — saga pattern for payment compensation
- [ADR-004: RBAC and RLS](./ADR-004-rbac-rls.md) — tenant isolation for payment data
- [Stripe API Reference](https://stripe.com/docs/api) — PaymentIntents, Subscriptions, Disputes
- [Paddle Developer Docs](https://developer.paddle.com/) — MoR model, webhooks, invoicing
- [lnd Documentation](https://lightning.engineering/) — Lightning Network node operation
