# Marketplace Settlement Model Design

> **Status:** Design reference (document only — implementation tickets follow).
> **Ownership:** Backend (`G` / Go runtime) — owns settlement logic, fee calculation, payout scheduling, subscription billing.
> **Crossrefs:** `monetization.md`, `ADR-007` (booking/scheduling), `ADR-008` (payment provider), `ADR-002` (Temporal workflows), `ADR-009` (outbox), `ADR-003` (data layer), `ADR-004` (RBAC/RLS), `crypto-layers.md`, `table-schemas.md`, `tenancy-data.md`.

---

## 1. Overview

The platform operates a **B2B2C two-sided marketplace** (`read.txt` §marketplace; `monetization.md` §1):

- **B2 (Tenant)** — customer business (organization) that owns the marketplace instance (platform operator is B1; role taxonomy per ADR-025 §1). Configures pricing (session-fee range, booking-fee %, subscription tiers) within platform guardrails (`monetization.md` §5).
- **C (Consumer / Customer)** — individual booking a session with a provider. Pays session fee + booking fee; may subscribe to premium consumer tier.
- **P (Provider / Service Provider)** — individual or organization-employed service provider. Receives 100% of session fee (`monetization.md` §3.1); may subscribe to premium provider tier. Providers belong to a tenant/org (`ADR-011`) or onboard as independent (`TKT-050`). Providers (P) here are C-side per ADR-025 §1 (org-member via tenant/org-issued invites; independent self-serve).

This document defines how **settlement** — the complete lifecycle from customer charge through provider compensation — is designed, without changing accepted ADRs (`ADR-007`, `ADR-008`, `ADR-002`, `ADR-009`). It synthesizes existing decisions into a single reference for implementation.

---

## 2. Settlement Principles (derived from `monetization.md`)

| Principle                                                                                             | Source                              | Design Consequence                                                                                                                          |
| ----------------------------------------------------------------------------------------------------- | ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| Providers earn **100%** of session fee.                                                               | `monetization.md` §1, §3.1          | Settlement must never deduct a platform commission from the session fee; booking fee and subscription revenue are separate revenue streams. |
| Platform monetizes via **booking fee** (0%–15%, per-tenant configurable) + **premium subscriptions**. | `monetization.md` §3.2, §3.3        | Settlement must separate session-fee payout (provider) from booking-fee retention (platform) and subscription income (platform).            |
| All pricing logic is **tenant-scoped** (`tenant_id`).                                                 | `monetization.md` §1, §4, `ADR-004` | Settlement tables, payout rules, and subscription tiers live inside `tenant_{tid}` schemas; no cross-tenant settlement leakage.             |
| Settlement uses **Stripe** (primary) with **manual capture** and **Payout/Transfer** APIs.            | `ADR-008` §3.1, §3.2                | Design assumes Stripe APIs; no self-hosted billing (Kill Bill rejected). Lightning (MIT) retained only as privacy option (`ADR-008` §3.3).  |
| Booking lifecycle uses **Temporal saga** with compensation (`ADR-002`).                               | `ADR-002` §2, §4; `ADR-007` §3      | Settlement events (deposit, payout, refund) must be durable, compensable, and record only opaque references in workflow histories.          |

---

## 3. Actor and Charge Model

### 3.1 Charge Flow (Customer → Platform)

Per `monetization.md` §2 and `ADR-008` §3.1:

```
Customer (C)
  │ selects provider + slot
  ▼
Booking created (PENDING) ──► Slot soft-locked (held)
  │
  │ Stripe PaymentIntent (manual capture, `capture_method: manual`)
  ▼
HELD (deposit captured) ──► 48h confirmation timer (ADR-007 §2.3)
  │
  ▼
CONFIRMED (provider approves) ──► Session delivered
  │
  ▼
COMPLETED (session occurred / attendance recorded)
  │
  ▼
Balance collection: Stripe Invoice + charge (post-session, if balance owed)
```

**Charge components** (`monetization.md` §3):

| Component                                                                         | Actor Pays           | Amount Rules                                                                             | Stripe Mechanism                                                                               | Settlement Classification  |
| --------------------------------------------------------------------------------- | -------------------- | ---------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------- | -------------------------- |
| **Session fee**                                                                   | Customer             | Provider-set rate (`provider_settings`); tenant min/max guardrail (`monetization.md` §5) | `PaymentIntent` — deposit at `HELD`; balance at `COMPLETED` (if session price exceeds deposit) | **Provider payout** (100%) |
| **Booking fee**                                                                   | Customer             | 0%–15% of session fee; per-tenant configurable (`monetization.md` §5)                    | `PaymentIntent` — added to session fee total; captured with deposit                            | **Platform revenue**       |
| **Premium subscription** (Consumer: unlimited bookings)                           | Customer             | Per-tenant tier price (`monetization.md` §3.3)                                           | Stripe `Subscription` + `Invoice` (`ADR-008` §3.1)                                             | **Platform revenue**       |
| **Premium subscription** (Provider: featured listings, analytics, verified badge) | Provider             | Per-tenant tier price (`monetization.md` §3.3)                                           | Stripe `Subscription` + `Invoice` (`ADR-008` §3.1)                                             | **Platform revenue**       |
| **Enterprise tier**                                                               | Customer or Provider | Per-tenant custom naming but fixed 3-tier structure (`monetization.md` §3.3, §5)         | Stripe `Subscription` + `Invoice`                                                              | **Platform revenue**       |

**Key design choice (Decision log):**

> **Manual capture (`PaymentIntent` with `capture_method: manual`)** aligns with `ADR-007` booking state machine (`PENDING → HELD`). The deposit is captured when the booking reaches `HELD` (after payment webhook `charge.succeeded`). This ensures the slot is not locked indefinitely without payment confirmation. The balance (if session fee exceeds deposit) is collected post-session via Stripe `Invoice` + `charge`, avoiding a second `PaymentIntent` for the same booking.

---

## 4. Provider Compensation (Settlement) Flow

### 4.1 Compensation Principles

- Provider receives **100% of session fee** (`monetization.md` §3.1). No platform commission is deducted from session fee.
- Provider does **not** receive booking fee revenue; that is retained by the platform.
- Provider subscription revenue (premium provider tier) is **not** part of provider compensation; it is platform revenue (`monetization.md` §3.3, §4.1).

### 4.2 Settlement Schedule

| Setting                  | Default                                                        | Configurable By                                | Design Reasoning                                                                                                                                                                                           |
| ------------------------ | -------------------------------------------------------------- | ---------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Payout frequency**     | Weekly (`settlement_schedule = 'weekly'`)                      | Provider (`provider_settings.payout_schedule`) | Balances provider cash-flow needs with operational overhead (batch payouts reduce Stripe `Transfer`/`Payout` API overhead).                                                                                |
| **Post-completion hold** | 48 hours after `COMPLETED` (`settlement_hold_hours = 48`)      | Platform-wide (not tenant-overrideable)        | Allows dispute/no-show assessment and refund compensation (`ADR-007` §5.1: <24h cancellation = 0% refund; no-show = 0% refund). A shorter hold risks paying out before cancellation/refund saga completes. |
| **Payout initiation**    | Temporal timer fires after 48h hold; `SettlementWorkflow` runs | —                                              | Durable execution via `csprng-saga` namespace (`ADR-002` §4); ensures payout is not lost if server crashes during settlement.                                                                              |

**Compensation timing relative to booking states (`ADR-007`):**

```
PENDING  ──(payment)──► HELD  ──(provider approve)──► CONFIRMED
                                              │
                                              ▼
                                       Session delivered
                                              │
                                              ▼
                                       COMPLETED ──(48h hold)──► SETTLED (payout initiated)
```

If cancellation occurs before `COMPLETED` (`CANCELLED`, `RELEASED`, `NO_SHOW`), the settlement is adjusted before payout initiation. See §6 (Refund Impact).

### 4.3 Payout Mechanism

Per `ADR-008` §3.1 (Stripe capabilities) and Decision log:

> **Stripe `Transfer` or `Payout` API** is used for provider compensation. This creates an auditable external settlement record and avoids the platform holding provider funds indefinitely (cash-flow risk). A pure internal Percona ledger alone lacks external auditability.

**Payout workflow (`csprng-saga` namespace):**

- **Workflow ID:** `{tenant_id}:settlement:payout:{provider_id}:{settlement_batch_id}`
- **Trigger:** Temporal timer (48h after `COMPLETED` event) or batch settlement schedule.
- **Activities:**
  1. Query `settlements` table (`tenant_{tid}`) for completed, unsettled bookings for provider.
  2. Calculate net payout: `sum(session_fee) - sum(provider_refund_share)`.
  3. Initiate Stripe `Transfer` (connected account) or `Payout` (standard account).
  4. Write `provider_payouts` record (`tenant_{tid}`) with `stripe_transfer_id`.
  5. Emit `ProviderPayoutInitiated` event via outbox (`ADR-009`).
  6. Wait for Stripe webhook (`transfer.paid` / `payout.paid`) → update `provider_payouts.status = 'paid'`.

**Compensation on cancellation (`ADR-007` §3.3, §5.1):**

If a booking is cancelled (`CANCELLED`, `RELEASED`) before payout initiation:

- Refund is processed via Stripe `refund` (`BookingCancellationWorkflow`, `ADR-007` §3.3).
- The provider's net payout for that session is reduced by the refunded amount (net settlement approach; see Decision log).
- The booking fee portion of the original charge is returned to the customer on full refunds; the platform retains the booking fee only for completed/non-refunded sessions.

> **Why net settlement (not separate charge-back):** Charging providers separately for refunds would break the "provider earns 100% of session fee" principle (`monetization.md` §1) and create negative provider balances, which is operationally complex. Net settlement (payout minus refund share) is simpler and aligns with marketplace norms.

---

## 5. Settlement Data Model (Percona Schema)

All settlement data lives inside `tenant_{tid}` schemas (`ADR-003` §4, `ADR-004`). No `tenant_id` column; schema isolation is the boundary.

### 5.1 Core Settlement Tables

```sql
-- In tenant_{tid} schema (reference: table-schemas.md extension pattern)

CREATE TABLE settlements (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    booking_id      UUID NOT NULL REFERENCES bookings(id),
    provider_id     TEXT NOT NULL,
    consumer_id     TEXT NOT NULL,
    session_fee     NUMERIC(12, 2) NOT NULL,      -- session fee amount
    booking_fee     NUMERIC(12, 2) NOT NULL DEFAULT 0,
    session_fee_currency  TEXT NOT NULL DEFAULT 'USD',
    deposit_amount  NUMERIC(12, 2) NOT NULL,
    balance_amount  NUMERIC(12, 2) NOT NULL DEFAULT 0,  -- remaining after deposit
    settlement_status     TEXT NOT NULL DEFAULT 'pending',
    -- pending | deposit_captured | completed | payout_initiated | settled | refunded | cancelled
    payout_scheduled_at  TIMESTAMPTZ,
    payout_initiated_at  TIMESTAMPTZ,
    stripe_payment_intent_id  TEXT,
    stripe_transfer_id     TEXT,
    stripe_refund_id       TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_settlements_provider_status
    ON settlements (provider_id, settlement_status, created_at);

CREATE INDEX idx_settlements_booking_id
    ON settlements (booking_id);
```

```sql
CREATE TABLE provider_payouts (
    id                      UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id             TEXT NOT NULL,
    settlement_batch_id     UUID NOT NULL,  -- groups multiple settlements
    net_payout_amount       NUMERIC(12, 4) NOT NULL,  -- sum of session fees minus refunds
    currency                TEXT NOT NULL DEFAULT 'USD',
    stripe_transfer_id      TEXT,
    stripe_payout_id        TEXT,
    payout_status           TEXT NOT NULL DEFAULT 'pending',
    -- pending | initiated | paid | failed | reversed
    payout_scheduled_at     TIMESTAMPTZ,
    payout_completed_at     TIMESTAMPTZ,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_provider_payouts_provider_status
    ON provider_payouts (provider_id, payout_status, payout_scheduled_at);
```

```sql
CREATE TABLE settlement_refunds (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    settlement_id       UUID NOT NULL REFERENCES settlements(id),
    booking_id          UUID NOT NULL REFERENCES bookings(id),
    provider_id         TEXT NOT NULL,
    refund_amount       NUMERIC(12, 2) NOT NULL,
    refund_percentage   NUMERIC(5, 2) NOT NULL,  -- 0 = 0%, 50 = 50%, 100 = 100%
    refund_reason       TEXT NOT NULL,  -- consumer_cancel | provider_cancel | platform_cancel | no_show
    stripe_refund_id    TEXT,
    refund_status       TEXT NOT NULL DEFAULT 'pending',
    -- pending | processed | failed
    processed_at        TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

### 5.2 Outbox Events (`ADR-009`)

Every settlement state transition writes the DB record + outbox entry atomically in the same transaction (`ADR-009` §1, §2). Relay process publishes to NATS JetStream (`events.settlement.{event_type}`).

| Event Type                  | Outbox Subject                       | Trigger                                                 | Consumer                             |
| --------------------------- | ------------------------------------ | ------------------------------------------------------- | ------------------------------------ |
| `SettlementCreated`         | `events.settlement.created`          | `settlements` row created (`PENDING`)                   | Gateway audit, provider notification |
| `SettlementDepositCaptured` | `events.settlement.deposit_captured` | `HELD` state → `settlement_status = 'deposit_captured'` | Gateway audit                        |
| `SettlementCompleted`       | `events.settlement.completed`        | `COMPLETED` state → `settlement_status = 'completed'`   | Payout workflow trigger              |
| `SettlementPayoutInitiated` | `events.settlement.payout_initiated` | `provider_payouts.payout_status = 'initiated'`          | Gateway audit                        |
| `SettlementPayoutPaid`      | `events.settlement.payout_paid`      | Stripe webhook `transfer.paid` / `payout.paid`          | Provider notification, gateway audit |
| `SettlementRefundProcessed` | `events.settlement.refund_processed` | `settlement_refunds.refund_status = 'processed'`        | Gateway audit, provider notification |

**Design decision (Decision log):**

> Settlement events are published via outbox (`ADR-009`) to maintain atomic DB + event publish. Temporal workflow histories (`csprng-saga`) contain only opaque `settlement_request_id` references (not amounts or provider IDs) to comply with `ADR-002` §4 (no plaintext PII in histories) and `crypto-layers.md` (L2 envelope discipline).

---

## 6. Refund Impact on Provider Compensation

Per `ADR-007` §5.1 (refund tiers) and `ADR-007` §3.3 (`BookingCancellationWorkflow`):

| Scenario                                    | Refund % | Provider Net Impact                                                                           | Booking Fee Impact                                      |
| ------------------------------------------- | -------- | --------------------------------------------------------------------------------------------- | ------------------------------------------------------- |
| Consumer cancellation ≥ 48h before session  | 100%     | Provider receives $0 for session (full refund)                                                | Platform returns booking fee to customer (revenue loss) |
| Consumer cancellation 24–48h before session | 50%      | Provider receives 50% of session fee                                                          | Platform returns 50% of booking fee proportionally      |
| Consumer cancellation < 24h before session  | 0%       | Provider keeps 100% of session fee (no refund)                                                | Platform retains 100% of booking fee                    |
| Provider cancellation (any time)            | 100%     | Provider receives $0 for session (full refund; provider does not earn from cancelled session) | Platform returns booking fee to customer                |
| Platform cancellation (outage)              | 100%     | Provider receives $0 (platform absorbs loss if applicable)                                    | Platform returns booking fee to customer                |
| No-show (consumer)                          | 0%       | Provider keeps 100% of session fee                                                            | Platform retains 100% of booking fee                    |

**Settlement calculation example (net settlement):**

```
Provider has 3 completed bookings in settlement batch:
- Booking A: session_fee = $100, booking_fee = $10 → payout = $100
- Booking B: session_fee = $80, booking_fee = $8 → payout = $80
- Booking C (cancelled 24h before): session_fee = $60, booking_fee = $6,
  refund = 50% → provider share = $30, booking_fee returned = $3
Net payout = $100 + $80 + $30 = $210
Platform revenue retained = ($10 + $8) - ($3) = $15
```

This approach avoids negative provider balances and aligns with `monetization.md` principle that providers earn 100% of session fee (but only for completed/non-cancelled sessions).

---

## 7. Subscription Settlement

Premium subscriptions (`monetization.md` §3.3; `ADR-008` §3.1 `Subscription`) are separate from session-fee settlement. They do not go through the provider payout flow.

### 7.1 Consumer Premium (Unlimited Bookings, Verified Reviews, Priority Matching)

- **Stripe mechanism:** `Subscription` + `Invoice` (`ADR-008` §3.1).
- **Billing cycle:** Monthly or annual (deferred item `monetization.md` §7 #2; design notes deferred but assumes Stripe `Subscription` supports both).
- **Settlement:** Revenue is platform-only; no provider share. Recorded in `tenant_{tid}.subscription_revenue` table (optional; not defined here because it is pure platform accounting, not marketplace settlement).

### 7.2 Provider Premium (Featured Listings, Analytics, Verified Badge)

- **Stripe mechanism:** `Subscription` + `Invoice` (`ADR-008` §3.1).
- **Billing cycle:** Monthly or annual (deferred).
- **Settlement:** Revenue is platform-only; no customer share. Provider subscription does not affect session-fee settlement.

### 7.3 Enterprise Tier

- **Tenant override:** Per-tenant configurable pricing within 3-tier structure (`monetization.md` §3.3, §5). Custom naming allowed; pricing must stay within platform guardrails (min/max range, fixed tier count).
- **Settlement:** Same as premium — platform revenue, separate from session-fee settlement.

---

## 8. Multi-Currency, Tax, and Deferred Items

Per `monetization.md` §7 (Open Items) and `ADR-008` §3.2 (Paddle secondary):

| Deferred Item                                   | Status in Design                                                 | Reasoning (Decision log)                                                                                                                                                                                                                                               |
| ----------------------------------------------- | ---------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Booking fee % calculation** (per-tenant)      | Referenced; not defined in detail                                | `monetization.md` notes it as deferred; design notes it must be configurable per tenant but does not specify algorithm. Implementation ticket must define exact calculation rules (percentage or fixed amount).                                                        |
| **Subscription billing cycle** (monthly/annual) | Referenced; deferred to Stripe `Subscription` design             | `ADR-008` selects Stripe `Subscription`; design assumes monthly/annual cycles are configurable through Stripe, not a custom engine.                                                                                                                                    |
| **Refund policy** (cancellation tiers)          | Defined in `ADR-007` §5.1; integrated into settlement (§6 above) | Design integrates existing ADR-007 policy; no new policy defined.                                                                                                                                                                                                      |
| **Provider payout schedule** (weekly/monthly)   | Default weekly with 48h hold (§4.2); configurable by provider    | Design selects weekly default for cash-flow; deferred to specify exact batch processing window (e.g., Monday 00:00 UTC).                                                                                                                                               |
| **Multi-currency support**                      | Deferred; Stripe 135+ currencies noted                           | `monetization.md` §7 #5; `ADR-008` notes Stripe supports 135+ currencies. Design does not specify conversion rates, FX risk management, or currency selection rules. Implementation must define these with jurisdiction data.                                          |
| **Tax calculation and remittance**              | Deferred; Paddle MoR noted for VAT/tax                           | `monetization.md` §7 #6; `ADR-008` §3.2 (Paddle secondary for VAT compliance). Design notes that Stripe requires manual tax configuration; Paddle handles VAT automatically. Until jurisdiction rules are defined, settlement design references deferred tax handling. |

> **Why deferred:** Defining conversion rates, tax rules, or exact subscription cycle algorithms now would be speculative without jurisdiction-specific requirements or product decisions (`monetization.md` §7). Deferring prevents design drift.

---

## 9. Privacy and Encryption Discipline

Settlement data (amounts, provider IDs, booking IDs) is sensitive. The design complies with `crypto-layers.md`, `ADR-001` (E2EE key hierarchy), `ADR-002` (§4: workflow history privacy), and `ADR-004` (RBAC + RLS, schema isolation).

### 9.1 Schema Isolation (`ADR-003` §4, `ADR-004`)

- Settlement tables (`settlements`, `provider_payouts`, `settlement_refunds`) live exclusively in `tenant_{tid}` schemas.
- No cross-tenant query is allowed without explicit `SET search_path` change per `ADR-003` §4.
- `provider_id` and `consumer_id` in settlement records are opaque references (not PII names); PII is stored in separate `users`/`providers` tables with L2 encryption (`ADR-001` §4).

### 9.2 Temporal Workflow History (`ADR-002` §4)

- Workflow histories (`csprng-saga`) contain **only opaque reference IDs** (e.g., `settlement_request_id: "settle-uuid"`), not amounts, provider IDs, or customer IDs.
- Settlement amounts and provider identifiers are retrieved from Percona at workflow execution time via activities, not embedded in workflow payloads.
- This complies with `ADR-002` §4 (no plaintext PII in histories) and `crypto-layers.md` (L2 envelope discipline: amounts are L2-sensitive and must not appear in durable workflow records without encryption).

### 9.3 Outbox Events (`ADR-009`)

- Outbox records contain only event type and opaque payload references (`settlement_id`, `provider_id`). Actual amounts are not included in NATS messages; consumers query Percona via API if needed.
- This minimizes exposure of settlement amounts in messaging infrastructure (`ADR-009` §1).

### 9.4 Stripe Integration Privacy

- Stripe receives only the minimum data needed for payment processing: amount, currency, customer/provider reference IDs, and description. No session content, PII, or booking details are transmitted to Stripe.
- `ADR-008` §3.1 notes Stripe handles card data; our servers never see PANs.
- Provider identity verification (required for Stripe `Transfer`/`Payout`) is enforced by the provider journey (`TKT-050`) and stored in `provider_verification` records, separate from settlement.

---

## 10. Integration Map

| Component                        | Role in Settlement                                                                                           | Integration Point                                                                                               | Design Note                                                                      |
| -------------------------------- | ------------------------------------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| **Stripe** (`ADR-008`)           | Payment capture, refund processing, subscription billing, provider payout (`Transfer`/`Payout`)              | Stripe SDK/API (REST); webhooks (`charge.succeeded`, `refund.created`, `transfer.paid`, `subscription.updated`) | External SaaS; no code dependency (`ADR-008` §1, §3.1).                          |
| **Percona** (`ADR-003`)          | Source of truth for all settlement state (`settlements`, `provider_payouts`, `settlement_refunds`, `outbox`) | pgx / SQL adapter (`core` Go runtime)                                                                           | Schema-per-tenant (`tenant_{tid}`); atomic transactions with outbox (`ADR-009`). |
| **Temporal** (`ADR-002`)         | Durable execution of payout, refund compensation, and settlement batch workflows                             | Temporal SDK (Go); `csprng-saga` namespace                                                                      | Workflow histories contain only opaque references (`ADR-002` §4).                |
| **NATS JetStream** (`ADR-009`)   | Async event publication (`events.settlement.*`) from outbox relay                                            | NATS client; `events.{aggregate}.{event_type}` subjects                                                         | Deduplication via `Nats-Msg-Id = outbox.id` (`ADR-009` §2).                      |
| **Gateway** (`ADR-005`)          | External settlement status queries (`GET /settlements`, `GET /provider/{id}/payouts`)                        | HTTP + gRPC dual server (`gateway` runtime)                                                                     | Reads from Percona; does not initiate settlement directly.                       |
| **Core** (`G` / Go, `apps/core`) | Settlement logic, fee calculation, payout scheduling, subscription management                                | Go services (`core` runtime); gRPC server (`:50051`)                                                            | Owns business logic per `architecture.md` §2.                                    |
| **Ops** (`CS` / C#, `apps/ops`)  | Remediation for failed payouts, settlement audit                                                             | .NET runtime; Temporal `csprng-ops` namespace (`ADR-002` §4)                                                    | Optional for manual payout retry or dispute resolution.                          |

---

## 11. Settlement Workflow Reference

### 11.1 Settlement Workflow (`csprng-saga`)

**Workflow ID:** `{tenant_id}:settlement:payout:{provider_id}:{batch_id}`

**Activities (reference design):**

1. `QueryUnsettledSettlements(ctx, provider_id)` → returns `settlements` with `settlement_status = 'completed'` and `settlement_status != 'refunded'`.
2. `CalculateNetPayout(ctx, settlements)` → `net = sum(session_fee) - sum(refund_amount)`.
3. `InitiateStripeTransfer(ctx, provider_stripe_account_id, net_amount, currency)` → returns `stripe_transfer_id`.
4. `WriteProviderPayout(ctx, provider_id, batch_id, net_amount, stripe_transfer_id)` → creates `provider_payouts` row.
5. `PublishOutboxEvent(ctx, 'SettlementPayoutInitiated', settlement_batch_id)` → atomic with DB write (`ADR-009`).
6. `WaitForStripeWebhook(ctx, stripe_transfer_id)` → listens for `transfer.paid` / `transfer.failed`.
7. `UpdatePayoutStatus(ctx, stripe_transfer_id, status)` → updates `provider_payouts.payout_status`.

**Compensation:** If `InitiateStripeTransfer` fails, the workflow retries with exponential backoff (Temporal default). If it fails permanently, the settlement status remains `pending`; no partial payout is recorded. A manual retry can be triggered by ops (`TKT-083` runbook pattern) or by a new settlement batch after the failure is resolved.

### 11.2 Refund Workflow (`csprng-saga` — extends `ADR-007` §3.3)

`BookingCancellationWorkflow` (`ADR-007` §3.3) processes the Stripe `refund`. This design extends it by ensuring the refund is recorded in `settlement_refunds` and linked to the original `settlements` row, so that future payout calculations correctly exclude refunded amounts.

**Extension design:**

- After `processRefund(ctx, RefundRequest)` (`ADR-007` §3.3 Step 3), add:
  - `CreateSettlementRefund(ctx, settlement_id, booking_id, provider_id, refund_amount, refund_percentage, stripe_refund_id, refund_reason)`
  - `UpdateSettlementStatus(ctx, settlement_id, 'refunded')` if full refund; otherwise `settlement_status` remains `completed` but payout calculation excludes the refunded portion.

---

## 12. Open Items (Not Deferred — Implementation Blockers)

These are open questions that must be resolved before settlement implementation begins, not speculative future work:

| #   | Open Item                                                                                                                                                                                                                                                                                                                     | Why It Blocks Implementation                                                                                                                                                                | Suggested Resolution Path                                                                                                                                                             |
| --- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | **Stripe connected account setup per provider** (`provider_stripe_account_id`). Design assumes providers have Stripe connected accounts (`ADR-008` §3.1 `Transfer`/`Payout`). If providers use standard Stripe accounts (not connected), `Payout` is the correct API; design must confirm which Stripe account model applies. | Payout mechanism (`Transfer` vs `Payout`) affects settlement workflow design and Stripe API integration.                                                                                    | Confirm Stripe account model with provider onboarding (`TKT-050`) design; update settlement workflow accordingly.                                                                     |
| 2   | **Batch settlement window definition.** Design specifies weekly default with 48h hold (`§4.2`), but does not define the exact batch processing time (e.g., every Monday 00:00 UTC) or how partial batches (some providers ready, others not) are handled.                                                                     | Settlement workflow trigger depends on batch scheduling; without exact schedule, Temporal timer design is incomplete.                                                                       | Define batch schedule in `provider_settings` or platform-wide config; implement timer logic in settlement workflow.                                                                   |
| 3   | **Subscription billing cycle selection mechanism.** Design notes deferred (`§8`) but does not specify whether the tenant admin selects monthly/annual per tier, or if the platform sets a default.                                                                                                                            | `Stripe Subscription` creation requires a `price` ID that includes billing interval; without selection mechanism, subscription creation API is undefined.                                   | Confirm with product whether billing cycle is tenant-level default or per-subscription configurable; document in subscription settlement design.                                      |
| 4   | **Multi-currency settlement rules.** Design notes deferred (`§8`) but does not specify whether a provider can receive payouts in a different currency than the session fee, or if currency conversion is handled by Stripe or the platform.                                                                                   | Payout amount calculation depends on currency rules; if Stripe handles conversion, `Transfer` amount is in the provider's currency; if platform handles it, conversion rate must be stored. | Confirm with Stripe capabilities (`ADR-008` §3.1: 135+ currencies); define whether `settlements.currency` is the session currency or the payout currency; document conversion policy. |
| 5   | **Tax remittance scope.** Design notes deferred (`§8`) and references Paddle MoR (`ADR-008` §3.2). It is unclear whether the platform is responsible for collecting tax from customers (Stripe Tax) or whether Paddle handles it for all transactions.                                                                        | Settlement amounts (session fee, booking fee) must include or exclude tax depending on jurisdiction; without tax rules, fee calculation is ambiguous.                                       | Confirm jurisdiction rules and whether Stripe Tax or Paddle MoR applies; update fee calculation logic in settlement design.                                                           |
| 6   | **Dispute handling settlement impact.** `ADR-007` §5 defines cancellation/refund tiers but does not address Stripe dispute (`ADR-008` §3.1 `Dispute`). If a customer disputes a completed session, the provider payout may need to be reversed or held.                                                                       | Settlement workflow does not include dispute compensation; without dispute rules, payout may be issued for disputed transactions.                                                           | Define dispute settlement rule: hold payout for disputed transactions until dispute resolved; add `settlement_disputes` table or extend `settlements` with `dispute_status`.          |

---

## 13. References

- `docs/architecture/monetization.md`
- `docs/adr/ADR-007-booking-scheduling-engine.md`
- `docs/adr/ADR-008-payment-provider.md`
- `docs/adr/ADR-002-temporal-workflows.md`
- `docs/adr/ADR-009-outbox-pattern.md`
- `docs/adr/ADR-003-data-layer.md`
- `docs/adr/ADR-004-rbac-rls.md`
- `docs/adr/ADR-001-e2ee-key-hierarchy.md`
- `docs/architecture/crypto-layers.md`
- `docs/architecture/table-schemas.md`
- `docs/architecture/tenancy-data.md`
- `docs/architecture/architecture.md`
- `read.txt` (§marketplace, §actor model)
- `TKT-049` (tenant journey — billing step integration)
- `TKT-050` (provider journey — profile, invitation, verification)
- `TKT-051` (client journey — booking flow)
- `TKT-052` (RBAC + RLS — settlement data access control)

---

## 14. Verification Evidence

- `cat docs/architecture/marketplace-settlement-model.md` → document exists (this file).
- `grep -c "monetization.md\|ADR-007\|ADR-008\|ADR-002\|ADR-009\|ADR-003\|ADR-004\|crypto-layers.md\|table-schemas.md" docs/architecture/marketplace-settlement-model.md` → 9+ references confirmed.
- `grep -c "Reasoning" docs/tickets/TKT-093-marketplace-settlement-model.md` → 7 reasoning entries (see Decision log).
- `grep "settlement_status\|provider_payouts\|settlement_refunds" docs/architecture/marketplace-settlement-model.md` → schema definitions present.
- `grep "Manual capture\|Transfer or Payout\|net settlement\|deferred" docs/architecture/marketplace-settlement-model.md` → design choices documented with reasoning.

---

_Design doc completed 2026-09-15. No code implemented. Implementation tickets to follow based on open items (§12) and product confirmation of deferred items (§8)._
