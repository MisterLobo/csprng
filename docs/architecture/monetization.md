# Monetization & Pricing Model

> **Ownership**: G (Go backend) — owns pricing logic, fee calculation, subscription management.
> **Crossrefs**: `read.txt` §payment model, `license-policy.md` §license tiers.

---

## 1. Overview

The platform uses a **two-sided marketplace** model where Consumers pay for sessions and Providers receive earnings. Each **tenant** owns its marketplace instance (`overview.md:22`), sets the **booking fee** its Consumers pay, and keeps that fee. Platform revenue is **B2B only** — subscriptions, provisioned resources, and enterprise features (§3.3 Enterprise tier, §5).

### Core Principles

1. **Providers earn 100%** of session fees — platform does not take a cut of earnings
2. **Consumers pay per session** plus an **optional booking fee**
3. **Premium subscriptions** are a **B2B** product (tenants subscribe); who funds the C-side premium tiers is **UNRESOLVED** (§9)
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
| 6    | Tenant   | Keeps booking fee (tenant is MoR)       |
| 7    | Session  | Provider delivers service               |

---

## 3. Pricing Components

### 3.1 Session Fee

- **Definition**: The amount paid to the Provider for the service delivered
- **Ownership**: Provider sets their own session rate
- **Provider receives**: 100% of session fee
- **Platform receives**: Nothing from session fee

### 3.2 Booking Fee

- **Definition**: Booking fee added on top of the session fee on the consumer charge (corrected 2026-10-05; this line read "Platform fee")
- **Calculation**: Percentage or fixed amount per booking, set by the **tenant** inside the 0%–15% guardrail (§5)
- **Tenant receives**: 100% of the booking fee — the tenant is merchant of record (MoR) on that charge, so it sets, keeps, and refunds it
- **Platform receives**: Nothing. Purpose: **tenant revenue** on its own marketplace. *(Both lines corrected 2026-10-05 per `TKT-093`: they read "Platform receives: 100% of booking fee" and "Purpose: Platform monetization". See §9.)*

### 3.3 Premium Subscriptions (Optional)

Both Consumers and Providers can opt-in to premium subscriptions for enhanced features. ⚠ **2026-10-05 — funding of both C-side tiers is UNRESOLVED; see §9.** The `TKT-093` two-merchant-of-record ruling has the platform collecting only from the tenant, never from C-side actors, so a Consumer or Provider subscription contradicts it. Left in place deliberately, **not** rewritten into tenant-billed features: the choice between removal and rebilling to tenants is **product's**, not this document's.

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
| Premium Consumer | TBD — see §9   | Priority matching, verified reviews, unlimited bookings |
| Premium Provider | TBD — see §9   | Featured listings, analytics, verified badge            |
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
2. **Platform monetizes** via B2B subscriptions + enterprise features (no marketplace-side revenue)
3. **Premium tiers** are a B2B product; C-side premium funding is **UNRESOLVED** (§9)
4. **Tenants configure** pricing within platform guardrails
5. **All pricing logic** is tenant-scoped and owned by G

---

## 9. Corrections log and unresolved questions (dated; append-only)

Added 2026-10-05 to reconcile this doc with `TKT-093`'s decision rows (the two
merchant-of-record ruling) and with `overview.md:22`. Entries are dated and
append-only; none rewrites an earlier entry's text.

| Date | Item | What changed / what is open | Owner |
| ---- | ---- | ------------------------- | ----- |
| 2026-10-05 | **§3.2 booking fee ownership — CORRECTED** | The tenant keeps the booking fee. It previously read "Platform receives: 100% of booking fee" and "Purpose: Platform monetization". Authority: `TKT-093` decision log, 2026-10-05 row *"Booking fee goes to the TENANT, not the platform"* — whoever is merchant of record gets the fee, and the tenant is MoR on the consumer charge. The old text was incoherent with §5 (`:132`, booking fee 0%–15% per-tenant) and with §3.3's note that tenants set their own pricing: a tenant was configuring a percentage it never received, and §2 had it refunding money it never held. | — closed |
| 2026-10-05 | **§1, §2, §8 platform-revenue framing — CORRECTED** | Platform revenue is B2B subscriptions, provisioned resources, and enterprise features (§3.3 Enterprise tier). Line 10 named booking fees as a primary platform monetization line, §2 step 6 had the platform retaining the booking fee, and §8 items 2–3 repeated both. All now consistent with §3.2 as corrected. | — closed |
| 2026-10-05 | **§3.3 `Premium Provider` funding — UNRESOLVED** | The tier bills a **C-side actor**, which the 2026-10-05 ruling says does not happen: the platform collects only from the tenant. Either the tier is **removed**, or it is **rebilled to tenants** as a tenant-purchased capability for providers in its marketplace. Recorded here, deliberately **not** rewritten into a tenant-billed feature — the choice is product's. Same reading dissolves a safety concern: if provider verification were purchasable, the `TKT-103a` policy gate would sit behind a purchase. Related: §4.1's `Individual subscription` column assumes the same C-side purchase. | **product** |
| 2026-10-05 | **§3.3 `Premium Consumer` funding — UNRESOLVED** | Same conflict as the row above, and the same open choice. `TKT-093` carries this forward: the consumer/provider premium tiers priced "TBD per tenant" now need re-examination given that C-side actors do not pay the platform. The price cells now read `TBD — see §9` so a reader cannot mistake them for a decided value. | **product** |
| 2026-10-05 | **Pricing model vs pricing outcome — UNRESOLVED** | "Platform owns the pricing model and how much is charged" is ambiguous, and it bears on whether the corrected §3.2 is coherent. **Model-owned** (bands and tiers; tenant sets values, as §5 does) is coherent with `overview.md:22`. **Outcome-owned** (platform computes each charge) makes the tenant's MoR nominal and re-opens the booking-fee question this section just closed. | **product** (with `TKT-093`) |
| 2026-10-05 | **Stripe Connect shape — `verify`, UNOWNED** | `destination` charges send funds straight to the connected account; `separate charges and transfers` route them through the platform first. This decides whether provider earnings ever transit the platform's balance. `ADR-008` §3.1/§3.2 references Stripe `Transfer`/`Payout` without stating the shape. Needs an owner before `ADR-008` is amended. | **unowned** |
| 2026-10-05 | **Per-tenant Stripe credentials — processor status UNRESOLVED** | Per-tenant credentials make the platform a payment processor operating on tenants' behalf — the concrete instance of the controller/processor `verify` at `docs/research/compliance-readiness.md:23`. Facilitator obligations may attach. **`compliance-readiness.md:4` reserves that assertion to product/legal**; this doc cannot settle it. | **product + legal** |

---

_Last updated: 2026-10-05 (booking-fee ownership corrected — see §9)_
