# Monetization & Pricing Model

> **Ownership**: G (Go backend) — owns pricing logic, fee calculation, subscription management.
> **Crossrefs**: `read.txt` §payment model, `license-policy.md` §license tiers.

---

## 1. Overview

The platform uses a **two-sided marketplace** model where Consumers pay for sessions and Providers receive earnings. The platform monetizes through **booking fees** and **optional premium subscriptions**.

### Core Principles

1. **Providers earn 100%** of session fees — platform does not take a cut of earnings
2. **Consumers pay per session** plus an **optional booking fee**
3. **Both parties** can opt-in to **premium subscriptions** for additional features
4. **Tenant-scoped** — all pricing logic is partitioned by `tenant_id`

---

## 2. Payment Flow

```
┌─────────────┐    Session Fee + Booking Fee    ┌─────────────┐
│  Consumer   │ ──────────────────────────────▶│   Platform  │
│    (C)      │ ◀────────────────────────────── │   (G)       │
└─────────────┘         100% to Provider        └─────────────┘
                              ▲
                              │
                    ┌─────────┴─────────┐
                    │  Provider (C)     │
                    │  receives 100%    │
                    └───────────────────┘
```

### Session Payment

| Step | Actor    | Action                                  |
| ---- | -------- | --------------------------------------- |
| 1    | Consumer | Browses marketplace, selects Provider   |
| 2    | Consumer | Initiates booking for session           |
| 3    | Platform | Calculates session fee + booking fee    |
| 4    | Consumer | Pays session fee + booking fee          |
| 5    | Platform | Credits 100% of session fee to Provider |
| 6    | Platform | Retains booking fee as revenue          |
| 7    | Session  | Provider delivers service               |

---

## 3. Pricing Components

### 3.1 Session Fee

- **Definition**: The amount paid to the Provider for the service delivered
- **Ownership**: Provider sets their own session rate
- **Provider receives**: 100% of session fee
- **Platform receives**: Nothing from session fee

### 3.2 Booking Fee

- **Definition**: Platform fee added on top of session fee
- **Calculation**: Percentage or fixed amount per booking
- **Platform receives**: 100% of booking fee
- **Purpose**: Platform monetization

### 3.3 Premium Subscriptions (Optional)

Both Consumers and Providers can opt-in to premium subscriptions for enhanced features.

#### Consumer Premium Features

| Feature            | Description                          |
| ------------------ | ------------------------------------ |
| Priority matching  | Faster response from Providers       |
| Verified reviews   | Badge on verified completed sessions |
| Unlimited bookings | No per-booking fees                  |
| Premium support    | Dedicated support channel            |

#### Provider Premium Features

| Feature             | Description                         |
| ------------------- | ----------------------------------- |
| Featured listings   | Higher visibility in search results |
| Analytics dashboard | Detailed insights on bookings       |
| Verified badge      | Trust indicator for Consumers       |
| Priority support    | Faster response from platform       |

#### Subscription Pricing Model

| Tier             | Price          | Features                                                |
| ---------------- | -------------- | ------------------------------------------------------- |
| Free             | $0             | Basic booking, standard search                          |
| Premium Consumer | TBD per tenant | Priority matching, verified reviews, unlimited bookings |
| Premium Provider | TBD per tenant | Featured listings, analytics, verified badge            |
| Enterprise       | TBD per tenant | All features + dedicated support + custom integrations  |

> **Note**: Subscription pricing is **per-tenant configurable** — Tenants (B2) set their own pricing within platform guidelines.

---

## 4. Pricing by Actor Type

### 4.1 Providers (Service Providers)

Providers can be either **Org-employed** or **Independent**:

| Provider Type | Session Rate        | Platform Fee             | Subscription                   |
| ------------- | ------------------- | ------------------------ | ------------------------------ |
| Org-employed  | Set by organization | None (org pays platform) | Organization-tier subscription |
| Independent   | Set by individual   | 0% of session fee        | Individual subscription        |

### 4.2 Consumers (Service Seekers)

Consumers pay per session with optional booking fee:

| Consumer Type | Session Fee | Booking Fee | Subscription          |
| ------------- | ----------- | ----------- | --------------------- |
| Occasional    | Per-session | Per-booking | Optional premium      |
| Regular       | Per-session | Per-booking | Premium for unlimited |

> **Rationale**: Occasional users (e.g., one-time tutorial) may not need subscriptions. Regular users benefit from premium features.

---

## 5. Tenant (B2) Pricing Configuration

Tenants own the marketplace and configure their own pricing within platform guardrails:

| Configurable Item  | Platform Guardrail | Tenant Override     |
| ------------------ | ------------------ | ------------------- |
| Session rate range | Min $X, Max $Y     | Within range        |
| Booking fee        | 0% - 15%           | Per-tenant setting  |
| Subscription tiers | 3 fixed tiers      | Custom naming       |
| Currency           | Platform default   | Per-tenant currency |

---

## 6. License Considerations

All payment processing components must be OSS-compliant per `license-policy.md`:

| Component | License     | Status      | Notes                                    |
| --------- | ----------- | ----------- | ---------------------------------------- |
| Stripe    | proprietary | ✅ Accepted | Payment processor only; no code coupling |
| Braintree | proprietary | ✅ Accepted | Payment processor only                   |
| OpenPay   | proprietary | ✅ Accepted | Alternative processor                    |
| PayPal    | proprietary | ✅ Accepted | Alternative processor                    |

> **Note**: Payment processors are **external services** — the platform integrates via API, not as code dependencies.

---

## 7. Open Items

> The following items are deferred to future ADRs or tickets:

| #   | Item                                        | Owner | Blocking | Notes                            |
| --- | ------------------------------------------- | ----- | -------- | -------------------------------- |
| 1   | Booking fee percentage calculation          | G     | No       | Per-tenant configuration         |
| 2   | Subscription billing cycle (monthly/annual) | G     | No       | Integrate with payment processor |
| 3   | Refund policy for cancelled sessions        | G     | No       | Consumer protection              |
| 4   | Provider payout schedule (weekly/monthly)   | G     | No       | Cash flow management             |
| 5   | Multi-currency support                      | G     | No       | Currency conversion + FX risk    |
| 6   | Tax calculation and remittance              | G     | No       | Per-jurisdiction rules           |

---

## 8. Summary

The platform's monetization model:

1. **Providers earn 100%** of session fees
2. **Platform monetizes** through booking fees + premium subscriptions
3. **Both parties** can opt-in to premium features
4. **Tenants configure** pricing within platform guardrails
5. **All pricing logic** is tenant-scoped and owned by G

---

_Last updated: 2026-09-05_
