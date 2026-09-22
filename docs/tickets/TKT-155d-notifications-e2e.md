# Ticket: Notifications display + booking e2e (client surface 155d)

- **Type:** feature
- **Tags:** frontend, testing
- **Status:** draft
- **Depends on:** TKT-155 (parent); runs last — needs TKT-155a/b surfaces + TKT-107/108 harness
- **Responsible agent:** frontend-dev
- **Created:** 2026-09-23
- **Linked sessions:** `docs/sessions/2026-09-23.md`
- **Linked ADRs:** [ADR-007 booking/scheduling engine](../adr/ADR-007-booking-scheduling-engine.md) audit appendix A1 (PaymentIntent events), A3 (transition authZ — channel binding display consequences)
- **Linked tickets:** TKT-155 (parent), TKT-155a + TKT-155b (surfaces under test), TKT-144/151 (notification transport — contract source), TKT-107/108 (e2e harness precedent — reuse, don't fork)

## Goal

Notifications display (channel-bound rendering with per-tenant sender display) plus Playwright booking e2e that reuses the TKT-107/108 harness to prove auth + booking + hold-expiry paths end-to-end against real surfaces — the last slice to close in the TKT-155 group.

## Background / context

- Notification transport (sender pinning, fail-closed behavior, template allowlist, unlinkability) is built server-side in TKT-144/151. This ticket owns only display: rendering notifications bound to their channel with the correct per-tenant sender identity, never leaking cross-tenant sender data.
- Harness precedent: TKT-107 established `apps/web-e2e/` auth flow specs (login/register, no-enumeration contracts, fail-safe hermetic rules); TKT-108 added direct WASM-contract integration tests in `login.spec.ts`. This ticket extends — not forks — that harness with booking specs.
- Runs last by design: e2e needs the 155a console, the 155b booking UX, and 155c contracts all in place.

## Scope

- In scope:
  - Notifications display UI: channel-bound rendering (which channel a notice arrived on is visible and correct), per-tenant sender display (sender identity scoped to the viewing tenant), read/unread + empty states, loading/error/retry.
  - Playwright specs (extend `apps/web-e2e/`, reusing TKT-107/108 setup/fixtures):
    - auth path (login → session, no-enumeration preserved),
    - booking path (slot select → hold → deposit → confirm rendering against real surfaces),
    - hold-expiry path (expired hold → recovery rendering).
  - Hermetic/fail-safe rules carried from TKT-107/108: dummy identities, no production mutation, graceful degradation when backend unreachable.
- Out of scope / non-goals:
  - No backend scope: contracts consumed, not built — transport, sender pinning, template allowlist, fail-closed logic, webhook handling own the server side (TKT-144/151 + engine lane).
  - No new harness: reuse TKT-107/108 config, fixtures, and vocabulary conventions; no parallel Playwright setup.
  - No reminder/cancellation/refund full-UX beyond what booking + hold-expiry paths display — file follow-ups if deferred.

## Plan

1. Wait for 155a/b/c close (sequencing gate); build display against TKT-144/151 notification contracts.
2. Server-first display slices (RSC list regions + suspense); `'use client'` only at read-state interaction boundaries.
3. Extend `apps/web-e2e/` with booking specs reusing 107/108 auth setup: `booking.spec.ts` (auth + booking + hold-expiry describes).
4. Jest: sender-scoping helper, channel-binding mapping, empty-state branching. Playwright: three paths green (or fail-safe documented where backend-gated).
5. Record any server-gated skips explicitly (as TKT-108 did) rather than weakening assertions silently.

## Decision log (reasoning required)

| Date       | Decision                                            | Reasoning                                                                                                                                                                | Alternatives rejected (and why)                                              |
| ---------- | --------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------- |
| 2026-09-23 | Runs last (after a/b/c)                             | E2E over unbuilt surfaces is fixture theater; the hold-expiry path specifically needs the real 155b countdown/recovery UI to assert against.                             | Parallel e2e against mocks (rejected: proves fixtures, not product)          |
| 2026-09-23 | Extend 107/108 harness, no new setup                | One Playwright config, one fixture vocabulary, one hermetic rulebook — a second harness doubles maintenance and splits fail-safe conventions.                            | New booking-harness setup (rejected: config drift, duplicated auth fixtures) |
| 2026-09-23 | Display is channel-bound + tenant-scoped, read-only | Channel binding and sender identity are trust-relevant (A3 authZ consequences); display must reflect the bound channel/sender exactly, never synthesize or cross scopes. | Editable/channel-agnostic notice list (rejected: masks transport misbinding) |

## Acceptance criteria

- [ ] Notifications render channel-bound (channel shown matches delivery channel per contract) with per-tenant sender display; no cross-tenant sender leakage (jest + spec assertions).
- [ ] Empty (no notifications), loading, and error/retry states render.
- [ ] Playwright auth path green (login → session, no-enumeration preserved) via reused 107/108 setup.
- [ ] Playwright booking path green (slot → hold → deposit → confirm rendering) against real 155a/b surfaces; hermetic (dummy identities, no prod mutation).
- [ ] Playwright hold-expiry path green (expired hold → recovery rendering); backend-gated skips recorded explicitly if the engine timer path is unavailable.
- [ ] Jest suite green (sender scoping, channel mapping); `web-e2e` booking specs green or explicitly backend-gated with reason.
- [ ] A11y: notification list labeled with live-region for new arrivals, read-state controls keyboard-operable.

## Verification

```bash
npx nx run @csprng/web:lint
npx nx run @csprng/web:test
npx nx run web-e2e:e2e -- --project=booking
```

## Risks / open questions

- **Risk (transport drift):** TKT-144/151 channel/sender shapes still moving — display mapping must follow their Decision logs.
- **Risk (timer availability):** hold-expiry e2e needs a real or controllable engine timer (ADR-007 Temporal-vs-NATS ruling outstanding) — may require explicit backend-gated skip with follow-up, per TKT-108 precedent.
