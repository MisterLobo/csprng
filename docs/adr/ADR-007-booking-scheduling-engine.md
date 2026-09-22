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
