# Feature: Booking and scheduling engine design + ADR

- **Type:** feature
- **Tags:** backend, database, workflow
- **Status:** in-progress
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Design the booking and scheduling engine: availability, reservation, confirmation, cancellation, refund, and reminder flows. Produce an ADR capturing the design decision.

## Background / context

The platform connects B1 consumers with B2 service providers. A booking involves:

1. Provider sets availability windows
2. Consumer browses available slots
3. Consumer reserves a slot (with deposit payment)
4. Provider confirms or cancels
5. Session occurs (live or booking)
6. Refund policy applies on cancellation

This involves state machines, Temporal sagas, and financial invariants.

## Scope

- In scope:
  - Availability model (provider slots, recurring availability)
  - Booking state machine (requested → held → confirmed → completed/cancelled/expired)
  - Payment reservation (deposit hold, refund on cancellation)
  - Conflict detection (double-booking prevention)
  - Cancellation policy (consumer vs provider cancellation, partial refunds)
  - Reminder notifications (via Temporal)
  - Graceful expiry (unconfirmed bookings released after timeout)
- Out of scope:
  - Calendar sync (Google/Apple Calendar) — future work
  - Waitlist — future work
  - Recurring appointments — v2

## Plan

1. Research: examine existing architecture docs (tenancy-data, crypto-layers, temporal-workflows)
2. Design: architect the booking state machine, data model, and Temporal workflow
3. ADR: produce `ADR-007-booking-scheduling-engine`
4. Update architecture docs if needed

## Design questions to answer

1. **Availability**: Provider blocks of time or individual slots? Recurring availability?
2. **Reservation**: Optimistic lock on slot, or saga-based reservation?
3. **Expiry**: Unpaid/unconfirmed bookings — Temporal cron or in-process timer?
4. **Cancellation**: Who can cancel? Refund schedule (full/partial/no refund)?
5. **State machine**: What are the terminal states? What triggers each transition?
6. **Payment integration**: Deposit via Kill Bill? Pre-authorization?
7. **Idempotency**: Consumer double-clicks — how to prevent duplicate bookings?

## Decision log

| Date | Decision | Reasoning |
| ---- | -------- | --------- |

## Acceptance criteria

- [ ] ADR-007 exists and is accepted
- [ ] Booking state machine fully specified
- [ ] Temporal workflow design captured
- [ ] Data model (tables) referenced or created
- [ ] Cancellation/refund policy specified
