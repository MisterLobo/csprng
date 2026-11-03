<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Produce ownData in the booking page ceremony

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, booking, crypto
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-11-03
- **Linked sessions:** `docs/sessions/2026-11-03.md`

## Goal

Call `wrapEphemeralConsumerPrivkey` (TKT-051n) in the booking page ceremony while the ephemeral handle is active, and pass the resulting `ownData` triplet into `createBooking` (TKT-051w) so the sealed path runs in production instead of degrading to Phase-0.

## Scope

In scope: `apps/web/src/app/booking/page.tsx`.
Out of scope: ceremony module, wrap primitive (051n), persistence (051m).

## Implementation details

- In `handleCreateBooking` (or the ceremony step before it), invoke `wrapEphemeralConsumerPrivkey` with the active ephemeral handle + booking context.
- Pass `{ ownData: { wrappedKey, nonce, salt, ... } }` into `createBooking`.
- Degrade to Phase-0 only when the handle is absent (per 051p AC7).

## Acceptance criteria

- [ ] **AC1.** `grep -n "wrapEphemeralConsumerPrivkey\|ownData" apps/web/src/app/booking/page.tsx` returns ≥1 match.
- [ ] **AC2.** `npx tsc --noEmit -p apps/web/tsconfig.json` exits 0.
- [ ] **AC3.** `create-booking.spec.ts` suite green (17/17).

## Files touched

- `apps/web/src/app/booking/page.tsx`
- `docs/tickets/TKT-051x-produce-owndata-in-page-ceremony.md`

## Risks / open questions

- Requires the ephemeral handle to be active at create time; if not, Phase-0 degradation is acceptable.

## Audit

_(none yet — pending implementation)_

## Decision log

| Date       | Decision | Reasoning |
| ---------- | -------- | --------- |
| 2026-11-03 | Cut as draft follow-up | 051n landed the primitive but page-level production of ownData did not; 051w wired the call site but page passes no ownData. |
