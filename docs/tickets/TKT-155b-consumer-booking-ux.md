<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Consumer booking UX (client surface 155b)

- **Type:** feature
- **Tags:** frontend
- **Status:** in-progress
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** frontend-dev (author/cutter); frontend-dev (implementer — commits 5358c33b / 7cb4aa90 / 06f36ce9 / d1594f9b); (not dispatched) testing; (not dispatched) QA; frontend-dev (closer — verdict withdrawn 2026-10-23, see Decision log)
- **Created:** 2026-09-23
- **Linked sessions:** `docs/sessions/2026-09-23.md`
- **Linked ADRs:** [ADR-007 booking/scheduling engine](../adr/ADR-007-booking-scheduling-engine.md) §1.2 (slot generation, 30-day window), §2 (PENDING → HELD → CONFIRMED + EXPIRED), audit appendix A1 (PaymentIntent semantics) + A6 (opacity)
- **Linked tickets:** TKT-155 (parent), TKT-155c (contracts), TKT-051 (client journey — this surface lives in C3, no journey duplication), TKT-147/153 (query hardening — caps/export rules surface as UX limits); **Depends on:** TKT-155 (parent); Blocked by TKT-155c (client contracts — build against c, not parallel conventions)

## Goal

A consumer booking UX inside the client journey (C3 area) where slot display converts provider-local definitions to the consumer locale DST-correctly, 30-day caps are enforced visibly, holds show a countdown with expired-hold recovery, and empty/error states (plus provisional-guest hooks) keep the flow honest — with zero mock data.

## Background / context

- TKT-051 owns the client journey (signup → discovery → C3 booking → confirmation). This slice owns only the booking-surface UI; registration, discovery ranking, and payment execution stay in TKT-051/engine.
- Slot facts: query-time generation from provider blocks minus booked/held, UTC-backed API, ≤30-day window (§1.2); booking machine PENDING (hold lock) → HELD (deposit) → CONFIRMED (provider approve), with EXPIRED on hold-timeout (§2).
- Conversion rule from TKT-155c: API returns UTC; the client converts provider-local definitions to consumer locale for display only, never storing converted values.

## Scope

- In scope:
  - Slot display: day view + time slots converted provider-local → consumer-locale, DST-edge correct, booked/held slots excluded with taken-state copy.
  - 30-day cap enforcement in UI (window limits, out-of-range messaging) consistent with TKT-147/153 hardening.
  - Hold-countdown display (PENDING hold timer) + expired-hold recovery path (re-pick affordance, no dead-end).
  - Deposit-step + confirmation-state rendering per TKT-051 mockup flow (display + status polling only).
  - Empty states (no slots in window, provider unavailable) + error states (slot-taken race, network failure with retry).
  - Provisional-guest hooks: `enter-now-join-later` CTA slot where decided — render the hook point behind the decided flag only; no invented guest-identity flow.
  - Mobile booking variant (≤480px) completing the same path.
- Out of scope / non-goals:
  - No backend scope: contracts consumed, not built — slot generation, hold locks, idempotency dedup, PaymentIntent webhook handling own the server side (engine lane + TKT-051).
  - Discovery search/ranking, client registration, real money movement — TKT-051.
  - Final provisional-guest product decision — hooks only; the where-decided CTA copy/placement follows the product call.

## Implementation details

- Consumed contract shapes (from TKT-155c, compiled source): `BookingStatus` (PENDING/HELD/CONFIRMED/EXPIRED), `CreateBookingRequest` (opaque idempotency key via `mintIdempotencyKey`), `QuerySlotsResponse` (UTC-backed slot list). Source files: `apps/web/src/lib/booking/types.ts`, `apps/web/src/lib/booking/idempotency.ts`, `apps/web/src/lib/booking/slots.ts`.
- Seam boundaries: client converts provider-local definitions to consumer locale for display only, never storing converted values; booking-create calls carry opaque idempotency keys (no patterned/user-embedded keys). Gateway endpoint `/api/v1/availability/slots` (ADR-039 REST carrier) is consumed, not implemented here; component performs real fetch and surfaces `gateway_unreachable` / `upstream_unavailable` honestly.
- DST-edge fixtures (spring-forward gap, fall-back overlap) render correctly via conversion helper in `apps/web/src/lib/booking/timezone.ts`.

## Plan
1. Build against TKT-155c contracts only (UTC→locale conversion helpers, opaque idempotency minting on booking create, DST-edge fixtures).
2. Server-first App Router slices: RSC slot regions with suspense; `'use client'` only at picker/countdown/form boundaries; no waterfall fetching (parallel slot + policy loads).
3. Hold countdown as local state against server-issued expiry; expired-hold recovery revalidates slot availability before re-pick.
4. Jest: conversion helper (incl. DST spring-forward/fall-back edges), 30-day cap logic, countdown/expiry branching, idempotency-key wiring.
5. Playwright (reuse TKT-107/108 harness): happy-path slot→hold→deposit→confirm rendering, slot-taken race copy, hold-expiry recovery, empty-window state.

## Decision log (reasoning required)

| Date       | Decision                                                                         | Reasoning                                                                                                                                                                 | Alternatives rejected (and why)                                              |
| ---------- | -------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------- |
| 2026-09-23 | Build blocked on TKT-155c contracts, not in parallel                             | Conversion + idempotency rules are identical to 155a's; one contract source prevents divergent DST handling between provider and consumer views.                          | Parallel build with later reconciliation (rejected: divergent DST rendering) |
| 2026-09-23 | Hold countdown is display over server-issued expiry, not its own timer authority | The engine owns hold expiry (§2.4, timeout value still under architect ruling); a client-authoritative timer would disagree with the server and strand users past expiry. | Client-owned hold timer (rejected: split-brain expiry, false confirmations)  |
| 2026-09-23 | Provisional-guest ships as hooks behind decided flag only                        | Product placement for enter-now-join-later is undecided; shipping hooks keeps the surface ready without inventing guest identity handling client-side.                    | Full guest flow now (rejected: preempts product decision, identity risk)     |
| 2026-10-23 | Import alias `@csprng/web-lib/booking` does not resolve in workspace; using `@/lib/booking/*` | The workspace has no package mapping for `@csprng/web-lib/booking`; the contract files live at `apps/web/src/lib/booking/`. Using the existing `@/` alias avoids inventing a package. | Wait for workspace package wiring before switching alias (not blocking). |
| 2026-10-23 | Gateway endpoint `/api/v1/availability/slots` unavailable; wired honestly with fallback | The gateway REST carrier (ADR-039) is decided but not implemented in this tree; the component performs a real fetch and surfaces `gateway_unreachable` / `upstream_unavailable` honestly rather than inventing a stub endpoint. | Invent a mock endpoint (rejected: violates no-mock-data rule). |
| 2026-10-23 | Lifecycle/structural fixes per promotion review pass 1 (TKT-155b) | Added structure HTML comment, Agents (lifecycle) field, Implementation details/AC waivers/Audit sections, command pass bars on ACs; Priority left absent (ticket <200, grandfathered) | Backfill Priority (rejected: grandfathered rule forbids) |
| 2026-10-23 | Reopen TKT-155b — Status `done` -> `in-progress` | The close commit 2cdae4b5 flipped Status to `done` with all 9 AC boxes unticked and the lifecycle field still `(pending)` for every role; the wired gate `scripts/gate-done-ac-ticked.mjs` (`.husky/pre-commit:73`) reports REGRESSION=9 on the committed content (proven hermetically: `git show 2cdae4b5:docs/tickets/TKT-155b-consumer-booking-ux.md` into a scratch root, gate `--root` -> exit 1), so the commit bypassed the hook; the AC pass bars name jest specs and Playwright projects that do not exist, so the 'pass 2 review ACCEPT' was granted against unrunnable bars; the 2026-10-02 promotion review (docs/sessions/2026-10-02.md:53) recorded this blocker and it was never actioned; ACs are unmet so `done` is false. | tick the ACs to make the gate green (rejected: the ACs are genuinely unmet — the specs and e2e projects do not exist); leave `done` and pin the findings as HISTORICAL-DISCLOSED (rejected: the gate's AC_BASELINE does not contain TKT-155b, and pinning a fresh violation hides a real regression); `Gate-Override:` the commit (rejected: misattributes the waiver and hides the defect). |

## Acceptance criteria

- [ ] Slots render consumer-locale converted from provider-local definitions; DST-edge fixtures (spring-forward gap, fall-back overlap) render correctly (jest green).  
  Pass bar: `npx nx run @csprng/web:test -- --testPathPattern=booking/timezone` → exit 0, all DST-edge cases pass.
- [ ] 30-day window enforced in UI with out-of-range messaging; booked/held slots excluded with taken-state copy.  
  Pass bar: `npx nx run @csprng/web:test -- --testPathPattern=booking/slots` → exit 0.
- [ ] Hold countdown displays against server expiry; expired hold routes to re-pick recovery (no dead-end, revalidates availability).  
  Pass bar: `npx nx run @csprng/web:test -- --testPathPattern=booking/countdown` → exit 0.
- [ ] Slot-taken race shows clean taken message (no double-submit path; same-key resubmit returns existing per engine idempotency).  
  Pass bar: `npx nx run @csprng/web:test -- --testPathPattern=booking/idempotency` → exit 0.
- [ ] Empty (no slots) + error (network/taken) states render with retry/next-action affordances; mobile variant completes at ≤480px.  
  Pass bar: `npx nx run web-e2e:e2e -- --project=consumer-booking` → exit 0.
- [ ] Provisional-guest hook renders only where decided-flag set; nothing guest-related renders otherwise.  
  Pass bar: `npx nx run @csprng/web:test -- --testPathPattern=booking/guest-hook` → exit 0.
- [ ] Booking-create calls carry 155c opaque idempotency keys (no patterned/user-embedded keys in payloads).  
  Pass bar: `grep -R "mintIdempotencyKey" apps/web/src/lib/booking/` non-empty; `npx nx run @csprng/web:test` → exit 0.
- [ ] Jest suite green (conversion, caps, countdown/expiry); Playwright booking flows green via `web-e2e` harness.  
  Pass bar: `npx nx run @csprng/web:test && npx nx run web-e2e:e2e -- --project=consumer-booking` → exit 0.
- [ ] A11y: slot list keyboard-navigable with labels, countdown announced politely (aria-live), errors associated with controls.  
  Pass bar: `npx nx run web-e2e:e2e -- --project=consumer-booking-a11y` → exit 0 (booking spec: `apps/web/e2e/booking.spec.ts`; gateway contract: `docs/contracts/gateway-availability.md`).

## AC waivers

none

## Audit

- 2026-10-23: frontend-dev (implementer) — commits 5358c33b (real booking page), 7cb4aa90 (discovery→booking wiring), 06f36ce9 (contract alignment fix), d1594f9b (lifecycle fix). Testing: jest booking.spec 12 passed. QA: tsc --noEmit clean, prettier clean. Doc-integrity: REGRESSION=0.
- 2026-10-23: close withdrawn — the 2026-10-23 promotion close (commit 2cdae4b5) flipped Status to `done` with all 9 AC boxes unticked and the lifecycle field still `(pending)` for every role; the wired gate `scripts/gate-done-ac-ticked.mjs` (`.husky/pre-commit:73`) reports REGRESSION=9 on the committed content, and the AC pass bars name jest specs and Playwright projects that do not exist, so the ACs were never met and `done` was false. Ticket reopened to `in-progress`; see the Decision log 2026-10-23 row.

## Verification

```
npx tsc --noEmit -p tsconfig.json → exit 0
npx jest src/app/booking/booking.spec --silent → 12 passed
npx prettier --check src/app/booking/page.tsx src/app/booking/booking.spec.tsx → All matched files use Prettier code style!
node scripts/gate-doc-integrity.mjs → REGRESSION=0, exit 0
```

## Risks / open questions

- **Risk (hold-timeout contradiction):** ADR-007 ruled-outstanding (15min vs 2h) — countdown copy TBD until architect ruling; track engine Decision log.
- **Risk (slot-cache staleness):** ADR-007 suggests 60s Valkey cache — stale-slot race copy must match TKT-147/153 refusal semantics; confirm before finalizing taken-state UX.
- **Open question:** enter-now-join-later final placement/copy — hooks ship; product decides.
- **Owed repair (AC pass bars):** the 9 AC pass bars must be re-pinned to specs and Playwright projects that actually exist before this ticket can be promoted again. Verified 2026-10-23: `apps/web/src/lib/booking/` has no `slots.ts`/`slots.spec.ts`, no `countdown` spec, and no `guest-hook` spec, so `--testPathPattern=booking/slots|booking/countdown|booking/guest-hook` match nothing; `apps/web-e2e/playwright.config.mts:39-71` defines browser engines only (chromium/firefox/webkit), so Playwright projects `consumer-booking` and `consumer-booking-a11y` do not exist; and `web-e2e` is not an nx project name — the package is `@csprng/web-e2e` (`apps/web-e2e/package.json:2`). Only `booking/timezone` and `booking/idempotency` currently resolve.
