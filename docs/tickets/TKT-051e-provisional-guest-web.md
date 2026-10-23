<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051e — Provisional guest web activation (enter-now-join-later on the client surface)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) implementer; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-10-23
- **Linked sessions:** `docs/sessions/2026-10-23.md`
- **Parent:** [TKT-051 Client journey implementation](TKT-051-client-journey-impl.md) (`draft`, blocked by TKT-050 — this is `TKT-051e`, a lettered slice of that parent).
- **Depends on:** [TKT-051c](TKT-051c-provisional-entry.md) (done — backend provisional substrate: OTP issue/verify, TTL'd ephemeral store, Join upgrade). Consumes the core provisional package via gateway REST (no direct core calls, ADR-005).
- **References:** [TKT-051](TKT-051-client-journey-impl.md) (parent goal); [TKT-051b](TKT-051b-c-pages.md) (C-pages, done — booking page carries the `ProvisionalGuestHook` stub); [TKT-051c](TKT-051c-provisional-entry.md) (backend substrate); [TKT-045](TKT-045-auth-login-pages.md) (auth flows the Join upgrade reuses).

## Goal

Activate the provisional-guest entry on the client: a web page that mints a provisional session (email-OTP-gated, read-only discovery) and flips the `ProvisionalGuestHook` `decided` flag to `true` on the booking surface, so "enter now, join later" is exercisable end-to-end. Today the hook is hardcoded off and no page initiates the flow.

## Background / context

TKT-051c delivered the backend substrate (`apps/core/internal/provisional/` — OTP issue/verify, TTL'd ephemeral store, Join upgrade, abuse controls) and TKT-051b shipped the booking page with a `ProvisionalGuestHook` component gated behind a `decided` boolean that is hardcoded `false` with no setter. The hook renders nothing, so the provisional flow is unreachable from the browser. The core substrate is exposed via gateway REST (TKT-051a, done); the web leg was never cut. This ticket is that leg.

## Scope

- In scope:
  - A web entry page/route (e.g. `/provisional` or a modal on discovery) that collects an email, calls the gateway OTP-issue endpoint, collects the OTP, calls verify, and on success stores the provisional session token (ephemeral, no persistent row).
  - Flip `guestHookDecided` to `true` on the booking page when a provisional session is active, rendering the `ProvisionalGuestHook` with its Join CTA.
  - Join CTA upgrade to full enrollment preserving search context (reuses TKT-045 auth flows — no parallel auth).
  - Abuse-control copy: generic enumeration posture (no "account exists" leaks), short code TTL display, max-attempt void messaging.
  - Zero-residue proof: abandoning the provisional flow leaves no client-side persisted state (sessionStorage/localStorage cleared on expiry).
- Out of scope / non-goals:
  - Backend OTP/substrate (owned by TKT-051c, done).
  - Booking page core (owned by TKT-051b, done).
  - Full enrollment ceremony internals (owned by TKT-045, consumed not rebuilt).
  - Analytics/CRM capture of provisional sessions (excluded by design).

## Plan

1. frontend-dev: add provisional entry route + email/OTP collection UI wired to gateway OTP endpoints.
2. frontend-dev: wire provisional session token into booking page state, flip `guestHookDecided` when active.
3. frontend-dev: implement Join CTA upgrade to TKT-045 enrollment preserving search context.
4. frontend-dev: add client-side expiry cleanup (sessionStorage/localStorage) on TTL expiry.
5. frontend-testing: spec for OTP flow, hook render when decided, zero-residue cleanup.
6. frontend-qa: tsc + jest + prettier + a11y keyboard/aria check.
7. frontend-lead: close with commit SHAs + QA evidence.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-10-23 | Cut as TKT-051e (web leg of provisional entry) | The provisional guest flow has no web activation point — the `ProvisionalGuestHook` is hardcoded off and no page initiates the flow. The backend substrate (TKT-051c) is done; the client leg was never cut. Naming it 051e keeps it as a lettered slice of the 051 parent, parallel to 051c (backend). | Fold into 155d (rejected: 155 is the scheduling-engine client surface, not the client journey; 051 owns the journey) |

## Implementation details

- Consumed contract: gateway OTP endpoints (issue/verify) from TKT-051a (done). Gateway base URL via `gatewayBase()` from `@/lib/auth/api`. No direct core calls (ADR-005).
- `ProvisionalGuestHook` component at `apps/web/src/app/booking/page.tsx` — `decided: boolean` prop; renders only when true. The web leg must set this flag from provisional-session state.
- Session token storage: ephemeral (sessionStorage), cleared on expiry. No persistent row.
- Join CTA: links to TKT-045 enrollment with search context preserved via query params.
- No second auth system — reuses existing auth surface.

## Acceptance criteria

- [ ] Web route exists for provisional entry (email + OTP collection) wired to gateway OTP endpoints.
- [ ] On successful OTP verify, provisional session token stored ephemerally.
- [ ] Booking page renders `ProvisionalGuestHook` when provisional session is active (`decided = true`).
- [ ] Join CTA upgrades to TKT-045 enrollment preserving search context.
- [ ] Abandoning the flow leaves no client-side persisted state (sessionStorage/localStorage cleared).
- [ ] Generic copy — no account-enumeration leaks.
- [ ] Spec covers OTP flow, hook render, and zero-residue cleanup.

## AC waivers

none

## Audit

pending landing SHAs

## Verification

```
npx tsc --noEmit -p tsconfig.json → exit 0
npx jest src/app/... → all pass
npx prettier --check → clean
```

## Risks / open questions

- Gateway OTP endpoints may not be fully wired yet (TKT-051a delivered backend APIs but web-facing REST routes need verification).
- Provisional session TTL must match core substrate (600s code, 24h session per TKT-051c).
- Abuse controls (rate limits) are backend-owned; client only displays generic copy.
path">
/mnt/EXTRA/dev/csprng-project/csprng/docs/tickets/TKT-051e-provisional-guest-web.md