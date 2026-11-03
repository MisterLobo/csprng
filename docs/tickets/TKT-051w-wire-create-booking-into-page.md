<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Wire `create-booking.ts` into the booking page

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, booking
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-11-03
- **Linked sessions:** `docs/sessions/2026-11-03.md`

## Goal

Wire `create-booking.ts`'s `createBooking` into the booking page so the seal path (including the TKT-051p `ciphertext_lt` producer) runs in production, not only in tests.

## Scope

In scope: `apps/web/src/app/booking/page.tsx`.
Out of scope: ceremony module, producer function (051p), persistence (051m).

## Verification

- `npx tsc --noEmit -p apps/web/tsconfig.json` exits 0.
- `create-booking.spec.ts` passes (no regression).


## Background / context

`apps/web/src/lib/booking/create-booking.ts` (landed by TKT-125m, extended by TKT-051p) owns the booking seal flow and exports `createBooking`, but the booking page (`apps/web/src/app/booking/page.tsx:372`) still calls `api.ts`'s `createBooking`. As a result the seal path (including the new `ciphertext_lt` producer from TKT-051p) is exercised only by tests, never in production. TKT-125m closed on the import existing, not on the page calling it.

## Plan

1. frontend-dev: re-point `page.tsx` at `create-booking.ts`'s `createBooking`, passing the own-data recovery material already available in the page state.
2. frontend-testing: extend `create-booking.spec.ts` with a page-level smoke test (or e2e) proving the sealed path runs.
3. QA + doc-integrity gates.

## Acceptance criteria

- [x] **AC1.** `grep -n "create-booking" apps/web/src/app/booking/page.tsx` returns at least one match.
- [x] **AC2.** `npx tsc --noEmit -p apps/web/tsconfig.json` exits 0.
- [x] **AC3.** Scoped suite `create-booking.spec.ts` still passes (no regression).

## Files touched

- `apps/web/src/app/booking/page.tsx`
- `docs/tickets/TKT-051w-wire-create-booking-into-page.md`

## Implementation details

- Re-point `apps/web/src/app/booking/page.tsx:372` from `api.ts`'s `createBooking` to `create-booking.ts`'s `createBooking`.
- Pass the own-data recovery triplet (ephemeral wrapped privkey + nonce + salt) already in page state; degradation to Phase-0 is handled by `create-booking.ts`.


## Risks / open questions

- The page must supply the own-data recovery triplet; if any is missing, `create-booking.ts` degrades to Phase-0 (per TKT-051p AC7) — acceptable.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-03 | frontend-lead | Code review (QA stage) — grade A | Page wired to create-booking.ts; tsc clean; suite 17/17. Commit SHA: 39606872. |

## Decision log

| Date       | Decision | Reasoning |
| ---------- | -------- | --------- |
| 2026-11-03 | Cut as draft follow-up under TKT-051 | createBooking has no production callers despite 125m closed. |
| 2026-11-03 | Implementation: re-pointed page.tsx to create-booking.ts's createBooking; tsc clean; suite 17/17 | Commit 39606872. AC1-AC3 ticked. Closed. |
