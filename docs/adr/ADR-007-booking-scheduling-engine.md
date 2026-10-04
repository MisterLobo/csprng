# ADR-007: Booking and Scheduling Engine

- **Status:** accepted
- **Tags:** backend, database, workflow
- **Date:** 2026-09-06

## Context

The CSPRNG platform is B2B2C: B1 platform operators host B2 service providers (tutors, recruiters, coaches, counselors) who offer time-slotted services to C consumers. [Actor wording superseded by ADR-025 §1: B2 = tenant, providers/consumers are C-side.] Each booking requires:

- Provider availability definition (recurring patterns, ad-hoc blocks)
- Slot selection with double-booking prevention
- Deposit collection before confirmation (Stripe integration)
- Long-running state management with configurable timeouts
- Cancellation with tiered refund policy
- Idempotent operations throughout (consumer double-click safety)

The platform's multi-tenant isolation model (ADR-004), schema-per-tenant architecture (ADR-003), and Temporal saga patterns (ADR-002) are preconditions. This ADR designs the engine on top of those foundations.

---

## Decision

### 1. Availability Model

#### 1.1 Block-Based Availability

Providers define availability using **availability blocks** — named time windows that recur on a weekly pattern. Individual slots are generated from these blocks at query time (not stored individually).

```
availability_block
├── id              UUID PK
├── provider_id     TEXT NOT NULL
├── org_id         TEXT NOT NULL
├── day_of_week    SMALLINT NOT NULL  -- 0=Sunday, 6=Saturday
├── start_local    TIME NOT NULL       -- local time, e.g. "09:00"
├── end_local      TIME NOT NULL       -- local time, e.g. "17:00"
├── timezone       TEXT NOT NULL       -- IANA timezone, e.g. "America/New_York"
├── buffer_minutes INTEGER NOT NULL DEFAULT 0  -- gap between sessions
├── is_active      BOOLEAN NOT NULL DEFAULT true
├── created_at     TIMESTAMPTZ NOT NULL
└── updated_at     TIMESTAMPTZ NOT NULL
```

**Why block-based (not slot-based):**

- Providers think in terms of "I'm available Monday 9-17", not individual 60-minute slots
- Slot generation is deterministic: same block → same slots on every occurrence
- Ad-hoc exceptions use **override blocks** (see §1.3)
- Storage is O(blocks) not O(slots × weeks), easier to edit

#### 1.2 Slot Generation

Slots are generated on demand at query time using the algorithm:

```
generate_slots(block, date, slot_duration_minutes):
  local_start = make_datetimetz(date, block.start_local, block.timezone)
  local_end   = make_datetimetz(date, block.end_local, block.timezone)
  slots = []
  while local_start + slot_duration_minutes <= local_end:
    slots.push({ start: local_start, end: local_start + slot_duration_minutes })
    local_start += slot_duration_minutes + block.buffer_minutes
  return slots
```

**Default slot duration** is provider-configurable (stored in `provider_settings.slot_duration_minutes`, default `60`). Slot duration must divide the block window evenly.

**Generated slots are not stored.** On availability query, the system:

1. Collects all active blocks for the provider
2. Generates slots for the requested date range (max 30 days ahead)
3. Filters out slots already booked or held (see Conflict Detection §4)
4. Returns available slots with their UTC start/end times

#### 1.3 Override Blocks

For ad-hoc availability changes (vacation, one-off meetings), providers create **override blocks** that supersede the weekly pattern for a specific date range:

```
availability_override
├── id              UUID PK
├── provider_id     TEXT NOT NULL
├── org_id         TEXT NOT NULL
├── start_date     DATE NOT NULL
├── end_date       DATE NOT NULL
├── start_local    TIME NOT NULL   -- NULL means full-day block
├── end_local      TIME NOT NULL   -- NULL means full-day block
├── timezone       TEXT NOT NULL
├── is_blocking    BOOLEAN NOT NULL  -- true = blocked (vacation), false = extra availability
├── reason         TEXT             -- optional, not exposed to consumers
├── created_at     TIMESTAMPTZ NOT NULL
```

**Conflict resolution:**

- An override with `is_blocking=true` on a day removes all generated slots for that day
- An override with `is_blocking=false` adds slots (used to extend a day beyond the weekly pattern)

#### 1.4 Buffer Time

`buffer_minutes` on the block defines the gap between consecutive sessions. The buffer is:

- **Not** a held slot — it is invisible to consumers
- **Added** after each generated slot in the iteration algorithm above
- Useful for providers who need prep time between sessions (e.g., legal consultations, therapy)

#### 1.5 Timezone Handling

| Concern           | Rule                                                                                                                                              |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| Storage           | All times stored as TIMESTAMPTZ (UTC) in the database                                                                                             |
| Provider timezone | Stored on the provider record; used to interpret weekly block times                                                                               |
| Consumer timezone | Passed in API requests; used only for display; never stored                                                                                       |
| Block definition  | `start_local`/`end_local` are interpreted in the block's timezone                                                                                 |
| DST transitions   | Handled by the IANA timezone library; a block "Monday 9-17 America/New_York" means the consumer sees 9-17 in that zone at the time of the session |

---

### 2. Booking State Machine

#### 2.1 States

| State       | Meaning                                                                  |
| ----------- | ------------------------------------------------------------------------ |
| `PENDING`   | Slot selected by consumer; awaiting deposit payment; slot is soft-locked |
| `EXPIRED`   | PENDING timeout fired; slot released back to availability                |
| `HELD`      | Deposit payment captured; awaiting provider confirmation                 |
| `CONFIRMED` | Provider approved; booking is active                                     |
| `COMPLETED` | Session occurred; mark attendance as present                             |
| `NO_SHOW`   | Session time passed without attendance record; trigger refund assessment |
| `CANCELLED` | Consumer or provider cancelled within refund window                      |
| `RELEASED`  | Provider rejected HELD booking; full refund issued                       |

#### 2.2 State Diagram

```
                         ┌─────────────────────────────────────────┐
                         │                                         │
                         ▼                                         │
   ┌──────────┐  15min   ┌──────────┐  payment     ┌──────────┐  │
   │ PENDING  │─────────►│  EXPIRED  │◄─────────────│   HELD   │  │
   └──────────┘  timeout └──────────┘   captured   └────┬─────┘  │
        │                     ▲                48h timeout │        │
        │ cancel              │                    ┌──────┴──────┐  │
        ▼                     │                    │             │  │
   ┌──────────┐               │                    ▼             ▼  │
   │CANCELLED │               │              ┌───────────┐  ┌───────────┐
   └──────────┘               │              │ CONFIRMED │  │ RELEASED  │
                              │              └─────┬─────┘  └───────────┘
                              │                    │    provider reject
                    provider approve               │
                              │                    ├──────┬───────────┐
                              │                    ▼      ▼           ▼
                              │              ┌──────────┐ ┌──────────┐
                              │              │COMPLETED │ │CANCELLED │
                              │              └──────────┘ └──────────┘
                              │                              cancel
                              │                    ┌──────────────────┐
                              │                    │  NO_SHOW (silent │
                              └────────────────────│  state, via timer│
                                                   └──────────────────┘
```

#### 2.3 Transition Definitions

| From        | To           | Trigger                                              | Actions                                                                |
| ----------- | ------------ | ---------------------------------------------------- | ---------------------------------------------------------------------- |
| `PENDING`   | `EXPIRED`    | 2-hour Temporal timer fires                          | Release slot hold; emit `BookingExpired` event                         |
| `PENDING`   | `HELD`       | Stripe payment webhook: `charge.succeeded`           | Record payment; start 48h confirmation timer                           |
| `PENDING`   | `CANCELLED`  | Consumer explicitly cancels before payment           | None (slot was soft-locked only)                                       |
| `EXPIRED`   | — (terminal) | —                                                    | —                                                                      |
| `HELD`      | `CONFIRMED`  | Provider approves via API                            | Cancel confirmation timer; schedule reminders; emit `BookingConfirmed` |
| `HELD`      | `RELEASED`   | Provider rejects via API                             | Full refund via Stripe; emit `BookingReleased`                         |
| `HELD`      | `EXPIRED`    | 48-hour confirmation timer fires                     | Full refund via Stripe; emit `BookingExpired`                          |
| `CONFIRMED` | `COMPLETED`  | Both parties join session or provider marks attended | Emit `BookingCompleted`                                                |
| `CONFIRMED` | `NO_SHOW`    | Session end time passed + no attendance record       | Assess refund policy; emit `NoShowRecorded`                            |
| `CONFIRMED` | `CANCELLED`  | Cancellation request; refund assessed                | Full or partial refund per policy; emit `BookingCancelled`             |
| `CANCELLED` | — (terminal) | —                                                    | —                                                                      |
| `RELEASED`  | — (terminal) | —                                                    | —                                                                      |
| `NO_SHOW`   | `CANCELLED`  | No-show processed (refund decision made)             | Emit `NoShowProcessed`                                                 |
| `COMPLETED` | — (terminal) | —                                                    | —                                                                      |

#### 2.4 Timeout Constants

| Timeout                          | Default                     | Configurable by                                      |
| -------------------------------- | --------------------------- | ---------------------------------------------------- |
| PENDING → EXPIRED                | 2 hours                     | Org admin (`org.booking_pending_timeout_minutes`)    |
| HELD → EXPIRED (confirmation)    | 48 hours                    | Org admin (`org.booking_confirmation_timeout_hours`) |
| Session start → NO_SHOW recorded | 15 minutes after `slot_end` | Platform-wide (`platform.no_show_grace_minutes`)     |

---

### 3. Temporal Workflow Design

All workflows live in the `csprng-saga` Temporal namespace (ADR-002 §4). Workflow IDs encode the tenant scope for auditability.

#### 3.1 Booking Creation Workflow

**Workflow ID:** `{tenant_id}:booking:create:{booking_id}`

```go
// Pseudo-code; actual Go implementation in services/g/workflow/
func BookingCreationWorkflow(ctx workflow.Context, req BookingCreateRequest) (*Booking, error) {
    // Step 1: Idempotency check
    existing := fetchBookingByIdempotencyKey(ctx, req.IdempotencyKey)
    if existing != nil {
        return existing, nil // Idempotent return
    }

    // Step 2: Validate slot availability (idempotent check)
    slot, err := validateSlotAvailable(ctx, req.ProviderID, req.SlotStart, req.SlotEnd)
    if err != nil {
        return nil, err // Slot taken → workflow fails, no compensation needed
    }

    // Step 3: Create PENDING booking record
    booking, err := createBookingRecord(ctx, Booking{
        Status:         PENDING,
        ProviderID:     req.ProviderID,
        ConsumerID:     req.ConsumerID,
        SlotStart:      req.SlotStart,
        SlotEnd:        req.SlotEnd,
        IdempotencyKey: req.IdempotencyKey,
    })
    if err != nil {
        return nil, err
    }

    // Step 4: Soft-lock the slot (mark as 'held' in slots table)
    err = holdSlot(ctx, slot.ID, booking.ID)
    if err != nil {
        // Slot was taken concurrently — compensate: delete booking
        deleteBooking(ctx, booking.ID)
        return nil, ErrSlotUnavailable
    }

    // Step 5: Start booking-expiry timer (2 hrs, configurable)
    timerOpts := workflow.WithTimerOptions(ctx, TimerOptions{
        TimerID: booking.ID + ":expiry",
    })
    workflow.NewTimer(ctx, timerOpts, 2*time.Hour)

    // Step 6: Wait for payment signal OR expiry signal
    var signal BookingSignal
    selector := workflow.NewSelector(ctx)
    selector.AddReceive(bookingPaymentCh, func(ch workflow.ReceiveChannel, ok bool) {
        ch.Receive(ctx, &signal)
    })
    selector.AddTimer(2*time.Hour, func() {}) // Fires on timeout
    selector.Select(ctx) // Blocks until either signal arrives

    if signal.Type == "payment_received" {
        // Step 7a: Payment received → transition to HELD
        err = transitionBookingStatus(ctx, booking.ID, PENDING, HELD)
        if err != nil {
            // Log and emit failure event; refund handled by payment webhook
            emitBookingPaymentFailed(ctx, booking.ID)
        }
        return booking, nil
    } else {
        // Step 7b: Timer fired (timeout)
        err = transitionBookingStatus(ctx, booking.ID, PENDING, EXPIRED)
        releaseSlot(ctx, slot.ID)
        emitBookingExpired(ctx, booking.ID)
        return booking, nil
    }
}
```

**Compensation (on activity failure):** The booking record is already in PENDING. If the slot hold fails, the booking creation is rolled back by deleting the record.

#### 3.2 Booking Confirmation Workflow

**Workflow ID:** `{tenant_id}:booking:confirm:{booking_id}`

Triggered by provider approval API call. Runs as a short-lived workflow (no long timers).

```go
func BookingConfirmationWorkflow(ctx workflow.Context, req BookingConfirmRequest) (*Booking, error) {
    // Step 1: Validate booking is in HELD state
    booking, err := getBooking(ctx, req.BookingID)
    if booking.Status != HELD {
        return nil, ErrInvalidStateTransition
    }

    // Step 2: Cancel the confirmation timeout timer (HELD → EXPIRED timer)
    workflow.CancelTimer(ctx, booking.ID+":confirm-expiry")

    // Step 3: Transition to CONFIRMED
    err = transitionBookingStatus(ctx, booking.ID, HELD, CONFIRMED)
    if err != nil {
        return nil, err
    }

    // Step 4: Schedule reminder notifications
    scheduleReminders(ctx, booking) // 24h before + 1h before

    // Step 5: Emit BookingConfirmed event
    emitBookingConfirmed(ctx, booking)

    return booking, nil
}
```

#### 3.3 Booking Cancellation Workflow

**Workflow ID:** `{tenant_id}:booking:cancel:{booking_id}`

Saga pattern with compensation (refund processing).

```go
func BookingCancellationWorkflow(ctx workflow.Context, req BookingCancelRequest) (*CancelResult, error) {
    // Step 1: Validate current state allows cancellation
    booking, err := getBooking(ctx, req.BookingID)
    if !isCancellable(booking.Status) {
        return nil, ErrCannotCancel
    }

    // Step 2: Calculate refund amount based on cancellation policy
    refundAmount, fullRefund := calculateRefund(booking, req.CancelledBy) // actor: consumer | provider

    // Step 3: If refund > 0, process refund via Stripe
    var refundRecord *Payment
    if refundAmount > 0 {
        refundRecord, err = processRefund(ctx, RefundRequest{
            BookingID:       booking.ID,
            OriginalPayment: booking.PaymentID,
            Amount:          refundAmount,
            IdempotencyKey:  booking.ID + ":refund:" + req.CancelledBy,
        })
        if err != nil {
            // Refund failure → saga retry
            return nil, err
        }
    }

    // Step 4: Release the slot back to availability
    err = releaseSlot(ctx, booking.SlotID)
    if err != nil {
        // Slot release failure is logged but does not block cancellation
        log.Error("slot release failed", "booking", booking.ID, "error", err)
    }

    // Step 5: Transition booking to CANCELLED (or RELEASED if provider reject)
    newStatus := CANCELLED
    if booking.Status == HELD && req.CancelledBy == "provider" {
        newStatus = RELEASED // Provider rejection always means full refund
    }
    err = transitionBookingStatus(ctx, booking.ID, booking.Status, newStatus)
    if err != nil {
        log.Error("status transition failed", "booking", booking.ID, "error", err)
    }

    // Step 6: Emit cancellation event
    emitBookingCancelled(ctx, booking, req.CancelledBy, refundAmount, fullRefund)

    return &CancelResult{
        BookingID:   booking.ID,
        RefundID:    refundRecord.ID,
        RefundAmount: refundAmount,
        FullRefund:  fullRefund,
    }, nil
}
```

#### 3.4 Booking Expiry Workflow

**Workflow ID:** `{tenant_id}:booking:expire:{booking_id}`

Triggered by the Temporal timer attached to the booking. No compensation needed (PENDING booking has no payment captured).

```go
func BookingExpiryWorkflow(ctx workflow.Context, req BookingExpireRequest) error {
    // Step 1: Re-check booking is still PENDING (timer may have fired after payment)
    booking, err := getBooking(ctx, req.BookingID)
    if err != nil {
        return err
    }
    if booking.Status != PENDING {
        return nil // Already transitioned (payment arrived just before timer)
    }

    // Step 2: Transition to EXPIRED
    err = transitionBookingStatus(ctx, booking.ID, PENDING, EXPIRED)
    if err != nil {
        return err
    }

    // Step 3: Release slot
    err = releaseSlot(ctx, booking.SlotID)
    if err != nil {
        log.Error("slot release on expiry failed", "booking", booking.ID, "error", err)
    }

    // Step 4: Emit BookingExpired event (consumer notification triggered by subscriber)
    emitBookingExpired(ctx, booking.ID)

    return nil
}
```

#### 3.5 Notification Workflow

Reminders are scheduled as separate workflow runs triggered by Temporal timers.

**Workflow ID:** `{tenant_id}:booking:remind:{booking_id}:{reminder_type}`

```
reminder_type = "24h" | "1h"
```

```go
func BookingReminderWorkflow(ctx workflow.Context, req BookingRemindRequest) error {
    // Verify booking is still CONFIRMED (not cancelled)
    booking, err := getBooking(ctx, req.BookingID)
    if err != nil || booking.Status != CONFIRMED {
        return nil // Booking cancelled or completed; skip notification
    }

    // Send notification to consumer
    err = sendNotification(ctx, Notification{
        Type:       "booking_reminder",
        ConsumerID: booking.ConsumerID,
        ProviderID: booking.ProviderID,
        SlotStart:  booking.SlotStart,
        SlotEnd:    booking.SlotEnd,
        Message:    req.ReminderType == "24h" ? "Your session is in 24 hours" : "Your session starts in 1 hour",
    })
    if err != nil {
        log.Error("reminder notification failed", "booking", booking.ID, "error", err)
    }

    return nil
}
```

---

### 4. Conflict Detection Strategy

**Approach: Optimistic with unique constraint — slot-level pessimistic lock only during payment processing.**

#### 4.1 Slot Constraint

```sql
-- In tenant_{tid}.slots
CONSTRAINT no_double_booking UNIQUE (provider_id, start_time)
```

A unique index on `(provider_id, start_time)` prevents two bookings for the same provider at the same instant. This is the last line of defense.

#### 4.2 Hold Lock (Soft Lock)

During PENDING state, the slot is marked `status = 'held'` in the `slots` table:

```sql
UPDATE tenant_t9f3k.slots
SET status = 'held', hold_id = $hold_id
WHERE id = $slot_id AND status = 'available'
RETURNING id;
-- If 0 rows returned → slot was taken concurrently
```

The `UPDATE ... WHERE status = 'available'` is the lock acquisition. It succeeds exactly once per slot.

#### 4.3 Concurrent Payment Race

Two consumers select the same slot simultaneously and both reach payment:

1. Both see the slot as available (pre-payment)
2. Both initiate `booking-creation` workflow
3. **First** workflow to execute `holdSlot` wins: `status` becomes `'held'`
4. **Second** workflow's `holdSlot` returns 0 rows → `ErrSlotUnavailable` → booking creation fails → consumer told slot no longer available

No double-charge possible because payment is only captured after the hold succeeds.

#### 4.4 Post-Hold Conflict

If a held slot's timer fires (PENDING → EXPIRED) while the consumer is mid-payment:

- The payment webhook (`charge.succeeded`) arrives after the timer
- `BookingExpiryWorkflow` checks `booking.Status != PENDING` before transitioning
- Payment arrival transitions PENDING → HELD; expiry timer is a no-op

The payment always wins over the expiry timer because the timer fires asynchronously and the DB transition is the source of truth.

---

### 5. Cancellation and Refund Policy

#### 5.1 Refund Tiers

| Scenario                       | Time until session start | Refund             |
| ------------------------------ | ------------------------ | ------------------ |
| Consumer cancellation          | ≥ 48 hours               | 100% of deposit    |
| Consumer cancellation          | 24–48 hours              | 50% of deposit     |
| Consumer cancellation          | < 24 hours               | 0% (no refund)     |
| Provider cancellation          | Any time                 | 100% (full refund) |
| No-show (consumer)             | Session end + grace      | 0% (no refund)     |
| Platform cancellation (outage) | Any time                 | 100% (full refund) |

#### 5.2 Policy Evaluation

```go
func calculateRefund(booking *Booking, cancelledBy string) (refundAmount float64, fullRefund bool) {
    sessionStart := booking.SlotStart
    now := time.Now().UTC()
    hoursUntilSession := sessionStart.Sub(now).Hours()

    if cancelledBy == "provider" || cancelledBy == "platform" {
        // Provider or platform cancellation: always full refund
        return booking.DepositAmount, true
    }

    // Consumer cancellation
    if hoursUntilSession >= 48 {
        return booking.DepositAmount, true  // Full refund
    } else if hoursUntilSession >= 24 {
        return booking.DepositAmount * 0.5, false  // 50% refund
    } else {
        return 0, false  // No refund
    }
}
```

#### 5.3 Org-Level Policy Override

Org admins can set stricter (but not looser) refund policies:

```sql
-- org_settings table
org.consumer_cancel_refund_48h = true/false   -- default true
org.consumer_cancel_refund_24h = true/false   -- default true
org.consumer_cancel_no_refund_under_24h = true -- default true
```

---

### 6. Idempotency Strategy

#### 6.1 Booking Idempotency Key

Every booking creation request carries a client-generated idempotency key:

```json
{
  "idempotency_key": "consumer_123-booking-abc456",
  "provider_id": "p_9f3k",
  "slot_start": "2026-09-15T14:00:00Z",
  "slot_end": "2026-09-15T15:00:00Z"
}
```

The key is stored on the booking record with a unique constraint:

```sql
ALTER TABLE tenant_t9f3k.bookings ADD CONSTRAINT bookings_idempotency_key_unique UNIQUE (idempotency_key);
```

**Behavior:**

- First request: creates booking, returns 201
- Retry (same key, same payload): returns existing booking, 200
- Retry (same key, different payload): returns 409 Conflict

#### 6.2 Payment Idempotency

Stripe payments are idempotent at the payment processor level. The platform passes:

```
Stripe: {
  "idempotency_key": "booking:{booking_id}:payment:{payment_sequence}",
  "amount": 50.00,
  "currency": "USD"
}
```

If the Stripe webhook fires twice (network retry), Stripe returns the original charge, not a new one.

#### 6.3 Temporal Workflow Idempotency

Workflows use the Temporal-provided `workflow.RunID` for deduplication. The booking creation workflow also checks the `idempotency_key` at entry (see §3.1 Step 1) before any state mutation, making it safe to signal a workflow more than once.

---

### 7. Data Model Additions

The following tables are added to the tenant schema (ref: `table-schemas.md`):

```sql
-- Availability block (weekly recurring pattern)
CREATE TABLE tenant_{tid}.availability_blocks (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id     TEXT NOT NULL,
    day_of_week     SMALLINT NOT NULL CHECK (day_of_week BETWEEN 0 AND 6),
    start_local     TIME NOT NULL,
    end_local       TIME NOT NULL,
    timezone        TEXT NOT NULL,
    buffer_minutes  INTEGER NOT NULL DEFAULT 0,
    is_active       BOOLEAN NOT NULL DEFAULT true,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ON tenant_{tid}.availability_blocks (provider_id, is_active);

-- Availability override (ad-hoc/vacation)
CREATE TABLE tenant_{tid}.availability_overrides (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    provider_id     TEXT NOT NULL,
    start_date      DATE NOT NULL,
    end_date        DATE NOT NULL,
    start_local     TIME,  -- NULL = full day
    end_local       TIME,  -- NULL = full day
    timezone        TEXT NOT NULL,
    is_blocking     BOOLEAN NOT NULL DEFAULT true, -- true=vacation, false=extra slots
    reason          TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX ON tenant_{tid}.availability_overrides (provider_id, start_date, end_date);

-- Provider settings (per-provider booking preferences)
CREATE TABLE tenant_{tid}.provider_settings (
    provider_id             TEXT PRIMARY KEY,
    slot_duration_minutes   INTEGER NOT NULL DEFAULT 60,
    booking_pending_timeout_minutes INTEGER NOT NULL DEFAULT 15,
    confirmation_timeout_hours     INTEGER NOT NULL DEFAULT 48,
    timezone                TEXT NOT NULL,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Org booking policies (refund tiers, defaults)
CREATE TABLE tenant_{tid}.org_booking_policies (
    org_id                           TEXT PRIMARY KEY,
    consumer_cancel_refund_48h       BOOLEAN NOT NULL DEFAULT true,
    consumer_cancel_refund_24h       BOOLEAN NOT NULL DEFAULT true,
    consumer_cancel_no_refund_under_24h BOOLEAN NOT NULL DEFAULT true,
    no_show_grace_minutes            INTEGER NOT NULL DEFAULT 15,
    created_at                       TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at                       TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

---

## Consequences

### Positive

1. **No double-booking:** Unique constraint + hold lock ensures a slot can only be held by one consumer at a time, even under concurrent payment attempts.
2. **Idempotent throughout:** Payment idempotency keys, booking idempotency keys, and Temporal's built-in deduplication together eliminate every class of double-operation risk (double-click, network retry, Temporal replay).
3. **Flexible availability:** Block-based definition maps to how providers actually think ("I'm free Monday 9-5") while supporting arbitrarily complex patterns via override blocks.
4. **Configurable timeouts:** Org-level timeout settings allow different verticals (e.g., regulated counseling vs. casual tutoring) to enforce appropriate booking windows.
5. **Saga-based refunds:** Every cancellation goes through the `BookingCancellationWorkflow` saga, guaranteeing that refunds are processed before the booking is marked cancelled — no orphaned payments.
6. **Auditability:** All state transitions are recorded in the audit log (tenancy-data.md §6). Temporal workflow histories (with L2-enveloped payloads only — ADR-002 §4) provide an additional durable record.
7. **Timezone correctness:** IANA timezone storage + UTC internal representation prevents DST bugs that plague epoch-integer systems.

### Negative

1. **Slot generation is CPU-bound at query time:** For high-volume providers with many blocks, generating slots on every availability query adds latency. Mitigation: cache generated slots with a short TTL (60 seconds) in Redis.
2. **Override blocks require cache invalidation:** A provider modifying vacation dates must invalidate any cached slot generation for affected dates.
3. **Confirmation timeout is long (48h):** A held slot is locked for up to 48 hours if the provider never acts. This is a business decision (providers may want time to review bookings) but means a slot can be unavailable for extended periods. Monitoring alerts on HELD bookings approaching the timeout threshold are recommended.
4. **No real-time slot release visibility:** If a PENDING booking expires, the slot becomes available, but a consumer browsing availability might see it for up to 60 seconds (cache TTL) before the cache invalidates. Acceptable for the use case; not acceptable for high-frequency trading-style booking.
5. **Timezone display is consumer-side responsibility:** The API returns UTC times; the consumer's client must convert to their local timezone. This is standard (ISO 8601) but requires correct client implementation.

---

## References

- [tenancy-data.md](../../architecture/tenancy-data.md) — tenancy key, booking state machine overview
- [session-durations.md](../../research/session-durations.md) — industry benchmarks for tutoring, legal, consulting, telehealth
- [temporal-workflows.md](../../architecture/temporal-workflows.md) — saga pattern rationale, journey inventory
- [ADR-002](./ADR-002-temporal-workflows.md) — Temporal namespace topology, history privacy
- [ADR-003](./ADR-003-data-layer.md) — Percona schema layout, tenant isolation
- [ADR-004](./ADR-004-rbac-rls.md) — RBAC roles, schema isolation enforcement
- [table-schemas.md](../../architecture/table-schemas.md) — booking, slot, hold, payment table definitions
- [crypto-layers.md](../../architecture/crypto-layers.md) — L2 envelope discipline for booking fields
- [security.md](../../architecture/security.md) — trust boundaries, disclosure rule

---

## 8. Industry-Specific Configuration

Based on session duration research across tutoring, legal, consulting, and telehealth verticals, the following industry-specific defaults are recommended. These are org-level defaults, overridable per provider.

### 8.1 Industry Profiles

| Industry   | Slot Duration | Min Notice | Max Advance | Buffer | No-Show Rate |
| ---------- | ------------- | ---------- | ----------- | ------ | ------------ |
| Tutoring   | 60 min        | 2 hours    | 14 days     | 5 min  | 15-25%       |
| Legal      | 45 min        | 24 hours   | 30 days     | 10 min | 20-30%       |
| Consulting | 60 min        | 4 hours    | 30 days     | 5 min  | 5-15%        |
| Telehealth | 15 min        | 15 min     | 7 days      | 0 min  | 20-35%       |
| Therapy    | 60 min        | 2 hours    | 30 days     | 10 min | 25-35%       |

**Sources:** Wyzant, Preply, Attorney at Work, McKinsey Telehealth Report, FAIR Health

### 8.2 Rationale

| Setting                 | Purpose                           | Research Basis                                                 |
| ----------------------- | --------------------------------- | -------------------------------------------------------------- |
| `slot_duration_minutes` | Default slot size per industry    | Telehealth 10-15 min (quick consults); therapy/legal 45-60 min |
| `min_notice_minutes`    | Advance booking requirement       | Telehealth can book same-day; legal typically requires 24h+    |
| `max_advance_days`      | How far ahead slots are generated | Telehealth 7 days; others 14-30 days                           |
| `buffer_minutes`        | Gap between sessions              | Legal/therapy need 10 min prep; telehealth back-to-back        |
| `reminder_tiers`        | Notification schedule             | High no-show industries benefit from same-day morning reminder |

### 8.3 Per-Service Slot Durations

Providers offering multiple service types need different durations:

```sql
-- Provider settings extended
provider_settings.service_slot_durations JSONB DEFAULT '{"default": 60}'
-- Example: {"default": 60, "telehealth": 15, "therapy": 60}
```

### 8.4 Tiered Reminder Strategy

Based on no-show rates, industries with >20% no-show should receive additional reminders:

```go
// reminder_tiers JSONB structure
// {"24h": true, "1h": true, "15min": true, "morning_of": true}

var DefaultReminderTiers = map[string]bool{
    "telehealth": {"24h": true, "1h": true, "15min": true, "morning_of": true},
    "therapy":    {"24h": true, "1h": true, "morning_of": true},
    "tutoring":   {"24h": true, "1h": true},
    "legal":      {"24h": true, "morning_of": true},
    "consulting": {"24h": true, "1h": true},
}
```

### 8.5 Org-Level Policy Defaults

```sql
-- Extend org_booking_policies
org_booking_policies JSONB DEFAULT '{
    "consumer_cancel_refund_48h": true,
    "consumer_cancel_refund_24h": true,
    "consumer_cancel_no_refund_under_24h": true,
    "no_show_grace_minutes": 15,
    "min_booking_notice_minutes": 60,
    "max_advance_book_days": 30,
    "industry": "consulting",
    "reminder_tiers": {"24h": true, "1h": true}
}'
```

---

## Deferred

| Item                                                           | Owner | Blocking | Notes                                      |
| -------------------------------------------------------------- | ----- | -------- | ------------------------------------------ |
| Slot cache implementation (Valkey TTL)                         | G     | No       | Performance optimization; can ship without |
| Provider conflict settings (max concurrent holds per provider) | G     | No       | Business rule; configurable later          |
| Waitlist / auto-rebook on cancellation                         | G     | No       | Future enhancement                         |
| Group booking (multiple consumers same slot)                   | G     | No       | Different schema; not in v1                |

---

## Accepted delta — 2026-09-22 audit appendix (appendix; decision above unchanged)

Audit source: `docs/sessions/2026-09-22.md` § "2026-09-22T20:15:00+08:00 (est.) — ADR-007
accepted-ADR audit". Status stays **accepted**; the notes below refine without altering the
decision. Follow-ups: TKT-142..TKT-148.

### A1. Webhook: PaymentIntent events + verification + amount assertion

- PENDING → HELD listens for PaymentIntent lifecycle events (`payment_intent.succeeded` /
  `payment_intent.payment_failed`), superseding the `charge.succeeded` shorthand in §2.3.
- Verify before any state mutation: Stripe signature + timestamp tolerance + dedup on `event.id`.
- Amount assertion: assert event amount/currency equals the booking deposit before transitioning;
  mismatch → no transition + alert.
- Idempotency keys stay namespaced `booking:{booking_id}:payment:{seq}` (§6.2) and never contain PII.

### A2. Temporal payload discipline

- Workflow/activity args carry opaque L2 envelopes only (ADR-002 §4). The plaintext structs in the
  §3 pseudo-code are illustrative tech debt, tracked to Phase-3 blinding (TKT-125) — not permission
  to ship plaintext.

### A3. Transition authZ preconditions

- Every §2.3 row additionally requires: caller == owning party of the action + role permits it +
  tenant scope matches (ADR-004).
- `cancelledBy` is server-derived from the authenticated caller, never client-supplied.
- Denied transitions emit denial audits (emitter matrix owned by TKT-143, signing via TKT-126).

### A4. Blinding baseline note

- Phase-0 booking PII plaintext is the labeled baseline per TKT-125; Phase 3 blinds the named
  booking columns under L2 purpose=`booking` with blind indexes (TKT-125 / TKT-139). This ADR takes
  no new crypto position.

### A5. Normativity and naming

- §7 DDL is normative where it conflicts with §1 sketches (sketches illustrative; column
  reconciliation incl. `org_id` owned by TKT-142).
- §8 industry profiles are non-normative defaults, subordinate to the TKT-103 vertical-policy engine.
- Deferred cache row: "Redis" renamed Valkey (adopted cache).

### A6. Idempotency / workflow-ID opacity rules

- Idempotency keys are opaque random values; the `consumer_123-booking-…` pattern in §6.1 is
  illustrative only and must not embed user refs.
- Workflow IDs use the opaque `tid`, never the tenant slug; no PII in keys or IDs.
- Rejected: human-readable keys embedding emails/user-ids (leak via logs and workflow histories).

### A7. Session scope: built for 1-1, seamed for multi-party (multi-party deferred)

- Engine behavior, money movement, crypto, and UX target one provider and one consumer (product scope per `read.txt`: live 1-1 sessions). Multi-party (group classes, cohorts, open houses, webinars) is deferred — no group payment splits, multi-party consent ceremonies, DHKE-combine recording, or group waitlists in this design.
- Seams (land via TKT-157 before flow code): participants as a 1-N association (N=1 enforced), capacity on blocks defaulting 1, per-peer attendance/audit. No scalar assumptions in new queries.
- Trigger: the first group-vertical ticket with a real motion, plus a `read.txt` scope-sentence amendment (multi-party rewrites the product definition and ships only deliberately).
- Rejected: building group scheduling speculatively (concurrency-plus-money is the worst place for speculative complexity); scalar 1-1 schema with no seams (guarantees a rewrite later).

### Ruled outstanding (not applied here)

- Timeout-default value — 15min diagram vs 2h text/code vs 15min DDL self-contradiction unresolved.
- Temporal-vs-NATS timer home — needs architect ruling.
- Availability-shape choice — blocks vs JSONB vs overrides/settings coexistence, owned by TKT-142.
- Identity-guard delta — tenant-local opaque refs / no global-sub FK, conditional on ADR-025 acceptance.

---

## Amendment 2026-10-04 — single-winner slot booking as a TABLE invariant (partial `EXCLUDE USING gist`, `btree_gist`)

- **Appended by:** architect, 2026-10-04T08:00+08:00 · **Normative for:** the storage-level
  single-winner guarantee, replacing §4.1's constraint. Implementation is owned by
  `docs/tickets/TKT-213-bookings-slot-exclusion-constraint.md` (`draft`); this amendment
  authorizes the INVARIANT, not the ticket's close.
- **Authorization basis:** direct, final user decision, 2026-10-04 — *"go with db exclusion
  constraint"*, with scope *"while a booking occupies its slot, no two rows for the same
  provider may claim overlapping time."* The user is the acceptor of record for this
  amendment (`accepted` is user-only per `AGENTS.md`); **no agent set any status**, and none
  was needed to be set here.
- **Lifecycle:** ADR-007 remains **`accepted`** and its header block is unchanged — see M2
  Method. This amendment does NOT reopen ADR-007 and does NOT downgrade it to `draft`. The
  2026-09-22 audit appendix above is the additive precedent for this file's shape; this
  amendment is the same pattern applied to §4 rather than to the appendix.
- **Amendment, not a new ADR — architect's judgment, with reasoning:** see M2. The
  alternative instrument was considered and rejected on the record rather than by omission.

### M1. Citation verification (read before trusting any claim below)

The ticket and the discussion this amendment records cited ADR-007 by section. Every citation
was re-read at HEAD. **Four failed verification: two misquotes, one stale fact, and one
defect that is not a citation at all but blocks the ticket's ACs** (see the note after the
table). The remaining twenty-odd references checked out exactly and are listed as CORRECT so
a later reader knows they were verified rather than assumed.

| Cited as | Claimed to say | Verified against HEAD | Verdict |
| --- | --- | --- | --- |
| `TKT-213` decision log (2026-10-04 row), citing **ADR-007 §2.2** | "ADR-007 §2.2 has no slots table" | §2.2 is the ASCII **State Diagram** (`ADR-007:135-163`). It mentions no table of any kind. | **MISQUOTE.** Correct citation for "generated slots are not stored" is **§1.2 at `ADR-007:69`** (algorithm `:56-65`; `provider_settings.slot_duration_minutes`, default 60, at `:67`). |
| Same row, by implication | — (it inherits the §2.2 misquote) | **§3.1 contradicts the claim.** §3.1 Step 2 (`:212`), Step 4 (`:230-231`, `:234`) and §4.1/§4.2 (`:446-465`) all assume a stored `tenant_{tid}.slots` table carrying `slot.ID`. | **ADR-007 is internally contradictory on this point.** "ADR-007 has no slots table" is TRUE of §1.2 and FALSE of §3.1/§4. The landed system has no slots table, so §1.2 describes reality and §3.1/§4 do not. |
| §1.2 and §3.1 as the ticket's own citations | (the brief asserted the ticket cites these) | The ticket cites **§2.2 only** — neither §1.2 nor §3.1. | Both sections are real and are adopted below as this amendment's authority anchors, but the attribution was wrong. Corrected, not repeated. |
| `apps/core/internal/booking/status.go:140` | "ADR-007 §2.2 describes a soft-lock" | §2.2 does not describe a soft-lock. The soft-lock wording lives in §2.1's `PENDING` row (`ADR-007:126`), the hold mechanics in §3.1 Step 4 (`:230`) and §4.2 (`:455-465`). | **Same misquote propagated into code comments.** Recorded here; **not** edited by this amendment (out of its scope). Correction is owed by the booking lane as a comment-only change, and it should cite §1.2 + §3.1 + §4.2, not §2.2. |
| `000001_init.up.sql:93` (`provider_id TEXT NOT NULL`), as the type the `WITH =` term must satisfy | "provider_id is TEXT" | True at `:93` — but **stale as the effective type.** `000021_entity_id_uuid_convergence.up.sql:43-44` runs `ALTER TABLE tenant_template.bookings ALTER COLUMN provider_id TYPE UUID`, and `models/tenant.go` `Booking.ProviderID` is `uuid.UUID` (`bun:"provider_id,notnull,type:uuid"`). | **CORRECTED.** The effective type is `UUID NOT NULL`. `btree_gist` is still required (it supplies `uuid_ops`, not `text_ops`), so the dependency in M4 is unchanged — but DDL written against the template's original `TEXT` will not apply to the shape the chain leaves behind. |
| `status.go:147-153` (`OccupiesSlot`) | true for Pending/Held/Confirmed | exact | **CORRECT** |
| `status.go:139-146` (`availability.BookingMarker` doc) | the read path derives "occupied" from booking rows | `:142` names `availability.BookingMarker` | **CORRECT** |
| `status.go:178-187` (`storedVocabulary`) | renders lowercase `pending`/`held`/`confirmed`/`cancelled` | exact; the full map is 8 entries | **CORRECT** |
| `000001_init.up.sql:107-108` (`bookings_provider_slot_idx`) | plain btree on `(provider_id, slot_start)` | `CREATE INDEX` (no `USING gist`, no `EXCLUDE`) | **CORRECT** |
| `000001_init.up.sql:96-99` | `status` / `idempotency_key` / `slot_start` / `slot_end` | exact | **CORRECT** |
| no `CREATE EXTENSION` / no `EXCLUDE` anywhere in `apps/core/migrations/` | scan | confirmed — the only `excluded` hit is prose in `000013` | **CORRECT** |
| `bun_store.go:299`, `:132-133`, `:323-338`, `:747-755`(≈`:744-760`) | `RunInTx(ctx, nil, …)`; `providerLockQuery`; `mapStoreError` with `23505`; the election comment | exact | **CORRECT** |
| `service.go:394`, `saga.go:950` | `(*Service).Create`; `(*SagaService).ReserveSlot` | exact | **CORRECT** |
| `models/tenant.go:216`, `:436-448`, `:466-497`, `:387-428`, `:89-102` | bookings in `TenantModels()`; single-source registry; idempotent appliers; `EnsureTenantSchema`; the `Booking` struct | exact | **CORRECT** |
| `availability.go:18-21`, `:133-156` | Bun v1.2.18 cannot render CHECK/index from tags; `AvailabilityChecks`/`AvailabilityIndexes` single-source + parity tests | exact | **CORRECT** |
| `errors.go` — `StatusConflict = 409`, `CodeIdempotencyKeyConflict` | existing conflict vocabulary | `:91`, `:66` | **CORRECT** |

**Correction that is NOT a citation but blocks AC 1 / AC 2 as written.** Post-`000021`, the
effective `tenant_template.bookings` shape is `org_id TEXT NOT NULL`, `provider_id UUID NOT
NULL`, `consumer_id UUID NOT NULL`, `session_id UUID NULL` (`:76` of `000028`). TKT-213's AC 1
and AC 2 both seed rows with `provider_id`/`consumer_id` values `'p1'`/`'c1'`. Against a
`UUID` column those literals cannot coerce, so both ACs would fail with `22P02 invalid input
syntax for type uuid` **before the exclusion constraint is ever exercised**. The ACs need
UUID literals (or `gen_random_uuid()`-derived values). This amendment records the correction;
rewriting TKT-213's acceptance criteria is the owning lane's call, not this amendment's, and
was not done here.

### M2. Method and instrument choice

**Method: append-only.** Nothing above this line was edited, reordered, or renumbered,
including the header block at `:1-5`. That is binding, not stylistic: ADR-007 is cited **by
line number** from outside this file — `TKT-188b-creation-saga-timers.md:93` (→ `ADR-007:825`),
`TKT-142-availability-schema-reconciliation.md:51-95` (→ `:30-43`, `:67`, `:80-93`, `:167-182`,
`:531-536`, `:593-644`, `:685-752`, `:801-820`), `TKT-143-booking-audit-emitters.md:48,70,79,86`
(→ `:167-182`, `:773-780`, `:788-793`, `:810-813`),
`docs/architecture/crypto-layers.md:345` (→ `:194-196`), and
`docs/architecture/rating-and-reviews.md:79,111` (→ `:176`, `:181`). A one-line edit anywhere
above would silently repoint every one of those. Superseding text therefore lives below and
reaches up by reference only — the same rule `ADR-023`'s `Amendment 2026-10-02` adopted and
recorded at its own `:159`.

**Why an amendment and not a separate ADR — architect's judgment:**

1. **The subject is already this ADR's.** §4 is titled *Conflict Detection Strategy*; the
   clause being replaced is §4.1. An amendment is the instrument the lifecycle provides for
   exactly this. A new ADR would have to restate §1.2 (why there are no slot rows), §2 (the
   status vocabulary) and §4 to be self-contained — manufacturing a second source of truth
   for one invariant, which is the precise failure M8 exists to prevent.
2. **There is no new context to establish and no new party to satisfy.** The user ruled on a
   mechanism for a decided subject. An ADR earns its weight from Context + Alternatives +
   Consequences; here the context is 800 lines of existing context and the alternatives are
   already on the record.
3. **The `ADR-028` precedent is not analogous in kind.** There, `ADR-028` carried a
   *self-contained normative contract* — a changed port signature
   `Incr(ctx, CounterKey, Window)`, a new key namespace, D1–D10 — that could not be hosted as
   a delta on one rate-limit row. Here the delta is one clause-replacement plus its dependency,
   its deferral posture and its layering rule. It fits.
4. **The detail does not need ADR elevation and would only duplicate.** Which migration number,
   the Go constant registry, the `23P01`→409 fold, the venue script — all of it is already
   carried, with acceptance criteria, by TKT-213. An ADR restating it would be a second thing
   to keep in sync with a ticket that is still `draft`.

**Where a new ADR becomes correct:** if the exclusion ever grows a second enforcement
dimension — capacity > 1 for group bookings (A7's seam), or a resource other than
`provider_id` (a room, a device) — a partial `(provider_id WITH =, tstzrange WITH &&)` no
longer describes the invariant, and the instrument must change. Recorded as ruled-outstanding
in M9 rather than pre-empted here.

### M3. Why a CONSTRAINT, not only application logic — the structural rationale

The landed store already guarantees single-winner, and it does so **as an election, not as a
constraint**. `bun_store.go:299` runs the reservation inside
`s.db.RunInTx(ctx, nil, …)`; the `nil` opts mean the driver's default isolation, i.e. READ
COMMITTED. Inside it, `SELECT id FROM providers WHERE id = ? FOR UPDATE`
(`bun_store.go:132-133`) takes the provider row lock, re-checks the overlap, then inserts
(`bun_store.go:744-760` and its comment). At READ COMMITTED this is sound.

**It is sound only at READ COMMITTED, and nothing states that.** Under REPEATABLE READ the
transaction snapshot is fixed at its first statement. The provider row is *locked*, not
*updated*, so a racer's `SELECT … FOR UPDATE` finds no new row version, raises no
`40001 could not serialize access`, and simply blocks until the holder commits. The
post-`FOR UPDATE` re-read is an ordinary `SELECT` under the old snapshot and **cannot see the
winner's committed row**. It finds no overlap, inserts, and commits. **Every racer wins, and
nothing reports an error.** SERIALIZABLE fails differently — `40001`, retryable, no silent
double-booking — which is precisely why the failure mode worth naming is REPEATABLE READ.

The architectural defect is therefore not "the lock is wrong". It is that **a
money-adjacent correctness property is held by an unstated, untested, per-transaction
configuration default.** One line — passing `sql.TxOptions{Isolation: …}` to `RunInTx`, or a
`SET TRANSACTION ISOLATION LEVEL` anywhere above it — converts a guarantee into silent
data corruption with no failing test, no error, and no metric. No test in the tree can catch
it, because every test runs at the same default that makes it work.

**An index cannot substitute.** `bookings_provider_slot_idx` (`000001_init.up.sql:107-108`) is
a plain btree on `(provider_id, slot_start)`. A btree makes the *detection query* fast; it
carries no semantics. It permits any number of rows sharing a `(provider_id, slot_start)` pair
and permits arbitrarily overlapping windows with different starts. It accelerates the check —
it cannot *be* the check. An index is not a weaker version of a constraint; it is not a
version of it at all.

**What a constraint buys that no application protocol can.** The guarantee moves from *a
property of one code path's transaction options* to *a property of the table*. It then holds
for every writer, present and future: `booking.Service.Create` (`service.go:394`),
`SagaService.ReserveSlot` (`saga.go:950`), the journey-embedded creator that
`TKT-051-client-journey-impl.md:31,:48` sanctions and that **does not exist yet**, any
migration or backfill, any admin repair script, and any future second process. None of those
can be enumerated today; a constraint is the only statement all of them inherit for free. This
is the user's stated scope — a database-level guarantee precisely so no future writer can skip
it.

### M4. The verified constraint shape (normative)

```sql
CREATE EXTENSION IF NOT EXISTS btree_gist;   -- per-database; see M5

ALTER TABLE <tenant_schema>.bookings
  ADD CONSTRAINT bookings_slot_no_overlap
  EXCLUDE USING gist (
    provider_id WITH =,
    tstzrange(slot_start, slot_end) WITH &&
  )
  WHERE (status IN ('pending','held','confirmed'));
```

**Evidence class — read this before citing it.** The shape, the partial-predicate behaviour,
the half-open adjacency rule, and `btree_gist`'s availability at 1.8 with `trusted` set were
**measured by the user against the live RLS venue on 2026-10-04** and reported into TKT-213's
ACs. They are recorded here as **measured evidence with attribution**, not as this amendment
author's assertion. This author had **no armed venue** when writing it
(`CSPRNG_RLS_TEST_ADMIN_DATABASE_URL` / `CSPRNG_RLS_TEST_DATABASE_URL` unset at
2026-10-04T08:00+08:00) and did **not** re-measure; per TKT-213's own STOP LINE, no access was
improvised and no shared dev database was touched. The static claims (column types, existing
DDL objects, code citations) were verified by reading the tree at HEAD — see M1.

**Why each term, with reasoning:**

- **`WHERE (status IN ('pending','held','confirmed'))` — partial, and it must be partial.**
  `Status.OccupiesSlot()` (`status.go:147-153`) returns true for exactly
  `StatusPending, StatusHeld, StatusConfirmed`. A **blanket** `EXCLUDE` would let a single
  `CANCELLED` booking permanently block its own window forever: nothing would ever be able to
  rebook it, because the cancelled row itself is the conflicting row. That is not a
  degradation, it is an unrecoverable denial of the provider's inventory — and cancellation is
  a required transition (`ADR-007:171`, `:178`). The predicate therefore mirrors
  `OccupiesSlot()` and nothing more.
- **Lowercase tokens, not the canonical UPPER_SNAKE.** `bookings.status` is free `TEXT` with no
  `CHECK` (`000001_init.up.sql:96`) and the whole repository writes lowercase for tenant tables;
  `storedVocabulary` (`status.go:178-187`) is the declared single boundary between the canonical
  vocabulary and the lowercase a row holds. The SQL predicate must carry the **lowercase** form.
  An UPPER_SNAKE predicate would silently never match, and a non-matching partial predicate
  enforces nothing at all — the constraint would be present, introspectable, and inert.
- **Violation surfaces as SQLSTATE `23P01`** (`exclusion_violation`), **not** `23505`. Callers
  must map `23P01` to a **409**. `23505` remains the dedupe-key violation with its existing
  meaning; conflating them would make a slot conflict indistinguishable from a key replay.
  Folding point: `mapStoreError` (`bun_store.go:323-338`), where `23505` is already mapped.
  **Sentinel ruling:** `23P01` maps to **`ErrSlotUnavailable`** (`saga.go:101`), *not* to
  `ErrDuplicateKey`. `ErrDuplicateKey`'s documented remedy is to re-read by key and return the
  original row (`bun_store.go:339-341`) — for an exclusion violation there is no key to re-read
  and the loser must be told the slot is gone. `ErrSlotUnavailable` is already the pass-through
  sentinel in `mapStoreError`'s list (`bun_store.go:331`), is already what `ReserveSlot`
  returns on a lost race (`saga.go:1006`), and is already the sentinel ADR-007 §3.1 Step 2's
  documented failure path is written against (`saga.go:98-99`). Mapping there lands on the
  existing 409 vocabulary (`errors.go:91`) with no new code and no new HTTP contract.
- **Adjacent slots are legal — half-open `[)`.** `tstzrange(slot_start, slot_end)` without a
  third bound argument is `[)` canonical, and `&&` on half-open ranges does not treat
  `[10:00,11:00)` and `[11:00,12:00)` as overlapping. **11:00–12:00 does not conflict with
  10:00–11:00.** Back-to-back booking is the normal case, and it must not be a violation.
  Do **not** "fix" this with a third bound argument or an inclusive upper bound — that would
  make every consecutive pair of slots on a provider's day mutually exclusive.
- **Scoped per `provider_id`.** The `WITH =` term is part of the exclusion key, so the same
  window claimed by a *different* provider is legal. That is correct: the invariant is about
  one provider's inventory, not about wall-clock time in general.
- **Effective column type is `UUID`, not `TEXT`** (M1 correction). `btree_gist` supplies
  `uuid_ops`, so the DDL term is unaffected — but the constraint text must be written against
  the shape `000021` leaves behind.

**Where it must land — both shapes, or the guarantee is theatre.** `tenant_template.bookings`
(`000001_init.up.sql:90-105`) is the template; `EnsureTenantSchema`
(`models/tenant.go:387-428`) materialises every per-tenant schema from the same constants. Both
paths must carry the constraint. The single-source mechanism already exists and is the
sanctioned precedent — `AvailabilityChecks` / `AvailabilityIndexes`
(`availability.go:133-156`), consumed by both the migration SQL and `EnsureTenantSchema`, with
parity tests pinning the exact constant strings on both sides. Bun v1.2.18 cannot render
`EXCLUDE USING gist`, a `tstzrange(…)` expression, or a partial `WHERE` from struct tags
(`availability.go:18-21`), so this is a Go-owned constant set registered through
`tenantExtraChecks()` / `tenantExtraIndexes()` (`tenant.go:436-448`) — **not** a hand-written
string in a migration, and never hand-written dev SQL (`docs/architecture/migration-policy.md` §1).

**Pre-existing rows.** `ALTER TABLE … ADD CONSTRAINT` validates every existing row. If any
tenant already holds two overlapping occupying rows, the migration fails. That is the correct
behaviour — fail loudly, remediate explicitly — and the decision on remediation belongs to
`database-lead` at implementation time (TKT-213 Risks), recorded there, not assumed here.

### M5. The `btree_gist` dependency (normative, and it is a real dependency)

- **`btree_gist` is REQUIRED.** `provider_id` is `UUID NOT NULL` on the effective shape
  (`000021:43-44`; originally `TEXT NOT NULL` at `000001_init.up.sql:93`). GiST has **no
  native opclass for `uuid`** and none for `text`, so the `provider_id WITH =` term has no
  operator class to bind to and the `EXCLUDE` cannot be created at all.
- **The range-overlap term needs NO extension.** `tstzrange(…) WITH &&` is **core GiST** —
  `range_ops` is in `pg_catalog` and is not contributed by any extension. Installing
  `btree_gist` is necessary for the equality term and irrelevant to the overlap term. Recorded
  so a future reader does not go looking for a range extension, or assume the exclusion depends
  on `btree_gist` end-to-end.
- **Availability and trust — measured 2026-10-04 on the live venue, by the user:**
  `btree_gist` is offered at **version 1.8** and is marked **`trusted`**. PostgreSQL's rule
  follows directly: a *trusted* extension may be installed by any role holding **CREATE on the
  database**; an untrusted one requires superuser. **A NOSUPERUSER database owner can install
  it** — which the RLS venue role is by construction (`provision-rls-venue.sh` header: a
  NOSUPERUSER NOBYPASSRLS role that OWNS the database). This **closes** the open risk recorded
  in TKT-213 ("availability is settled; install rights are not"): install rights are now
  settled too, by trust, not by privilege escalation.
- **Two obligations that follow, and both are easy to miss:**
  1. **Extensions are per-DATABASE, not per-instance.** `btree_gist` must be present in *each*
     database that will hold a tenant schema — every venue, every tenant-side test database,
     every production database. An extension installed in `postgres` does nothing for
     `csprng_prod`.
  2. **The installing role needs CREATE on that database.** For the chain-driven path this is
     the migration role; for a freshly provisioned venue it is the venue owner. A chain-only
     `CREATE EXTENSION` is *too late* for a venue that has just been created and whose first
     action is the `EXCLUDE`, because the operator class must exist when the constraint is
     created — hence TKT-213's two install sites (the migration chain and
     `provision-rls-venue.sh`).
- **License — GREEN, no new dependency.** `btree_gist` ships inside the PostgreSQL
  distribution's `contrib/` under the **PostgreSQL Licence**, an explicit GREEN tier
  (`docs/architecture/license-policy.md:26`), the same licence as the already-cleared Percona
  and `pg_tde` rows (`:54-55`). No new binary, no new build, no new runtime, no new download.
  A registry row is still owed by the adopting ticket's owner (`research-lead` /
  `backend-lead` per the policy's Audience) — flagged `verify` there rather than asserted here,
  because the policy requires the row to be written from a primary source by the research lane,
  not by the architect.

### M6. `NOT DEFERRABLE` — recorded as considered and declined

**Decision: immediate, per-statement checking.** Recorded here so a later reader can tell
"considered and declined" from "never thought about".

Why immediate:

- Every reservation in this system is **a single-statement write inside one transaction**
  (`bun_store.go:299` wraps exactly one insert). Deferral buys nothing: there is no second
  statement that would need to be temporarily inconsistent.
- Immediate checking is what converts an overlap into a `23P01` **at the statement the caller
  can attribute to a specific booking attempt**. Deferred checking moves the error to `COMMIT`,
  far from the write, where the error carries no information about which of a batch's writes
  conflicted.
- Deferral would also let a racer insert a *temporarily* overlapping row that another
  transaction can read under READ COMMITTED. Deferring does not weaken the constraint at
  commit; it widens the window in which the table violates its own invariant to concurrent
  readers. For an invariant that exists to stop double-booking, that window is the whole risk.

Rejected: `DEFERRABLE INITIALLY DEFERRED` (error moves to `COMMIT`, unattributable, and
temporarily admits the violation it exists to prevent); a deferred follow-up ticket (no
present caller needs it — speculation). **If a caller ever needs deferral, the correct route is
a new dated decision row, not a silent `ALTER TABLE`.**

### M7. Layering — the provider-row lock STAYS (both mechanisms, explicitly)

**This amendment does NOT remove the provider-row lock.** Both mechanisms ship. They are not
alternatives; they answer different questions.

| Mechanism | Question it answers | Depends on |
| --- | --- | --- |
| Provider-row lock (`SELECT id FROM providers WHERE id = ? FOR UPDATE`, `bun_store.go:132-133`) | *"Who lost the race, and what do we tell them?"* | Transaction isolation and lock ordering — **not portable** (M3) |
| `EXCLUDE` constraint (M4) | *"Can the table ever hold two overlapping occupying rows?"* | Nothing. The table's own definition. |

The lock earns its keep on two things a constraint cannot do:

1. **A clean "slot taken" answer, with attribution.** The re-read returns
   `SlotCheck{Available: false, ConflictBookingID: id}` (`saga.go:909`) — the loser is told
   *which* booking won and compensation runs as designed. A constraint violation reports a
   row-level conflict with no service-level identity attached.
2. **Loser compensation runs under the lock's serialisation.** `ReserveSlot` owns nothing on
   failure — no row, no lock, nothing to compensate (`saga.go:945-947`); that is §3.1 Step 4's
   documented path. The constraint is what makes the *insert* safe; the lock is what makes the
   *loser's answer* good.

Deleting the lock would be a **regression**, not a simplification: the error would degrade from
a 409-with-attribution to a 409-without-it, and two bookings for the same provider over
*disjoint* windows would stop serialising needlessly. Conversely, keeping only the lock leaves
the invariant contingent on a configuration default (M3). **Both stay. Their order does not
matter: the lock is taken first, the constraint is checked at the insert.**

**Do not confuse the two locks.** ADR-007 §4.2's `UPDATE … WHERE status = 'available'` hold
lock targets a `slots` table **that does not exist**. It is a design-paper mechanism that never
landed; the provider-row election is what §4.2's *role* devolved into. A reader deleting "the
lock" must delete the wrong one. This is recorded because M1 shows the ADR is genuinely
confusable on the point.

### M8. The single-home rule — the SQL predicate is DERIVED, never hand-maintained

`status.go` declares itself the stored status vocabulary's only home (`storedVocabulary`,
`status.go:178-187`), and `OccupiesSlot()` (`status.go:147-153`) is the ruling on which states
occupy a slot. A hand-written `WHERE (status IN (...))` is a **second copy of that ruling**,
and a second copy is invisible to every test that exists today.

**Rule: the SQL status list is rendered from the Go constants, and a test binds it to
`OccupiesSlot()`.** Concretely — the Go side owns the vocabulary; the constraint constant is
derived from it (never typed out twice); and a parity test fails on any mismatch, **including a
status added to one side only**. Anti-vacuity is part of the bar: temporarily adding a fourth
occupying constant must turn the test RED, proving it is not vacuously green.

Why this is an architecture rule and not a testing preference: a predicate that drifts from
`OccupiesSlot()` fails in one of two directions, and **both are silent**. Too narrow — a
`CONFIRMED` booking stops blocking its slot and the provider is double-booked. Too wide — a
`CANCELLED` booking blocks its window forever and the inventory is unrecoverable (M4). Neither
raises an error; the second is a denial of service against the provider's own calendar. The
only defence that scales with the state machine is binding the two representations together
mechanically.

### M9. Supersedes / extends — by reference only, nothing above rewritten

| Clause above | Status after this amendment |
| --- | --- |
| **§4.1 `no_double_booking UNIQUE (provider_id, start_time)` (`:444-451`)** | **SUPERSEDED.** Its stated guarantee is **false**, which is a stronger reason to replace it than mere weakness. Slot length is provider-configurable (`slot_duration_minutes`, default 60, §1.2 `:67`; §8 profiles run 15–60 min, `:691-698`), so two genuinely overlapping bookings — 10:00–11:00 and 10:30–11:30 — carry **different `slot_start` values** and **both satisfy the unique**. The constraint catches the overlap; the unique does not. Keeping it "as well" would be harmless but would keep a clause that over-promises. `bookings_provider_slot_idx` (`:107-108`) stays — it is a read-path index, which is a legitimate thing for an index to be. |
| **§4.2 slots-table hold lock (`:453-465`)** | **NEVER LANDED and superseded by reality, not by this amendment.** The `slots` table does not exist; §1.2 `:69` is the shape that shipped. The mechanism's *role* is carried by the provider-row lock (M7). Recorded, not edited — the `slots` table's removal is a pre-existing documentation debt, not something this amendment creates. |
| **§3.1 Steps 2 and 4 (`:212`, `:230-234`)** | **EXTENDED and CONFIRMED.** §3.1 Step 2's contract — *"Slot taken → workflow fails, no compensation needed"* — is now backed by a storage-layer guarantee instead of an optimistic pre-check, and `ErrSlotUnavailable` (`saga.go:98-99`) is defined by reference to this exact step. The step-2 check becomes a **fast-path hint**, not the enforcement point; it still runs, and a caller that skips it still cannot double-book. |
| **§1.2 `:69` "Generated slots are not stored"** | **CONFIRMED, and load-bearing.** With no slot rows, the only place a slot's occupancy can be recorded is the booking row — which is exactly why the invariant has to live on that row and why a separate `slots` table was rejected. |
| **§2 state machine (`:120-190`) / `OccupiesSlot` predicate** | **UNCHANGED.** No state is added, removed, or re-scoped. `OccupiesSlot()`'s existing ruling stands; this amendment renders it into SQL (M8). |
| **Consequences §Positive 1 "No double-booking" (`:653`)** | **UPGRADED IN FORCE, text unchanged.** The claim was already true at READ COMMITTED; it becomes true **unconditionally**. §Negative 4 (60-second cache TTL after release) is untouched — this amendment says nothing about read-path caching. |
| **Migration chain and extensions** | **EXTENDED.** `apps/core/migrations/` gains its first `CREATE EXTENSION` and its first `EXCLUDE` (verified absent at HEAD). Both are `database-modeling`'s to land under `docs/architecture/migration-policy.md` §1, via TKT-213. |

**Ruled outstanding after this amendment (recorded, not resolved):**

- Pre-existing overlapping occupying rows — `database-lead`'s call at implementation time.
- Deferral — declined for now (M6); revisitable only by a new dated decision row.
- Exclusion scope beyond `(provider_id, tstzrange)` — a fresh ADR if capacity > 1 (A7's
  multi-party seam) or a second resource dimension ever lands (M2).
- `§2.2` / `status.go:140` citation debt — M1 records the correction; the booking lane owns
  the comment edit.
- The `TEXT` → `UUID` template/runtime divergence that made the `provider_id` type claim stale
  (M1). Pre-existing, from `000021`; relevant here only because the exclusion term must be
  written against the effective type.
- **Not decided by this amendment, and explicitly out of its scope:** which migration number,
  the Go constant names, the tenant/ACL plumbing for `btree_gist`, and HTTP reachability of
  the booking surface. All belong to TKT-213 and its lanes.

---

## References (amendment 2026-10-04)

- [TKT-213](../tickets/TKT-213-bookings-slot-exclusion-constraint.md) — the implementing ticket; carries the ACs, the migration-policy chain, and the venue prerequisites.
- [TKT-051](../tickets/TKT-051-client-journey-impl.md) — the second sanctioned creation consumer (`:31`, `:48`); its "unique-constraint conflict path" becomes true at the storage layer here.
- [TKT-188b](../tickets/TKT-188b-creation-saga-timers.md) — `:94`, the parent's own booking slice disclaiming ownership of this gap.
- [migration-policy.md](../architecture/migration-policy.md) — §1, the Go-first chain this DDL must travel.
- [license-policy.md](../architecture/license-policy.md) — §Rule and the registry row owed for `btree_gist` (GREEN, PostgreSQL Licence).
- [ADR-023](./ADR-023-valkey-service-cache.md) — the append-only amendment method and its `:159` note on why line numbers above are frozen.
- [ADR-003](./ADR-003-data-layer.md) — the PostgreSQL/Percona data layer the extension attaches to.
- `btree_gist` upstream — <https://github.com/pgsql/postgres/tree/master/contrib/btree_gist> (bundled contrib, PostgreSQL Licence).
