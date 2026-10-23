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
- **Depends on:** [TKT-051c](TKT-051c-provisional-entry.md) (done — backend provisional substrate: OTP issue/verify, TTL'd ephemeral store, Join upgrade). Consumes the core provisional package via gRPC; gateway REST exposure for OTP issue/verify must be added (new gateway controller or auth-proxy extension) — this is a prerequisite, not a given. No direct core calls (ADR-005).
- **References:** [TKT-051](TKT-051-client-journey-impl.md) (parent goal); [TKT-051b](TKT-051b-c-pages.md) (C-pages, done — booking page carries the `ProvisionalGuestHook` stub); [TKT-051c](TKT-051c-provisional-entry.md) (backend substrate, OTP substrate owner); [TKT-045](TKT-045-auth-login-pages.md) (auth flows the Join upgrade reuses). Note: OTP substrate is TKT-051c (core provisional package), NOT TKT-051a (slots/booking gateway) — no gateway REST OTP routes exist today.

## Goal

Activate the provisional-guest entry on the client: a web page that mints a provisional session (email-OTP-gated, read-only discovery) and flips the `ProvisionalGuestHook` `decided` flag to `true` on the booking surface, so "enter now, join later" is exercisable end-to-end. Today the hook is hardcoded off and no page initiates the flow.

## Background / context

TKT-051c delivered the backend substrate (`apps/core/internal/provisional/` — OTP issue/verify, TTL'd ephemeral store, Join upgrade, abuse controls) and TKT-051b shipped the booking page with a `ProvisionalGuestHook` component gated behind a `decided` boolean that is hardcoded `false` with no setter. The hook renders nothing, so the provisional flow is unreachable from the browser. The core substrate is exposed via gRPC (TKT-051c, done); gateway REST exposure for OTP issue/verify must be added — this is a prerequisite, not a given. The web leg was never cut. This ticket is that leg.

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
| 2026-10-23 | Corrected consumed contract attribution (051a → 051c/gateway gap) | OTP substrate is TKT-051c (core provisional package), not TKT-051a (slots/booking gateway); no gateway REST OTP routes exist in tree (grep 0 matches). Gateway REST exposure for OTP issue/verify must be added as a prerequisite. | Keep 051a attribution (rejected: false; no gateway REST OTP routes exist) |

## Implementation details

- Consumed contract: OTP substrate is TKT-051c (core provisional package) exposed via gRPC; gateway REST exposure for OTP issue/verify must be added (new gateway controller under `apps/gateway/src/provisional/` or auth-proxy extension) — this is a prerequisite, not a given. No direct core calls (ADR-005). Gateway base URL via `gatewayBase()` from `@/lib/auth/api`.
- `ProvisionalGuestHook` component at `apps/web/src/app/booking/page.tsx` — `decided: boolean` prop; renders only when true. The web leg must set this flag from provisional-session state.
- Storage key name: `csprng_provisional_session` in `sessionStorage` (ephemeral, cleared on expiry). No persistent row, no localStorage.
- TTL: 24h session token, 600s OTP code (must match core substrate TKT-051c).
- Cleanup assertion: `sessionStorage.removeItem('csprng_provisional_session')` on expiry; zero-residue proof.
- Join CTA destination: TKT-045 enrollment URL with search context params (e.g. `/signup?redirect=...&q=...`).
- Event names: `provisional:otp:issued`, `provisional:otp:verified`, `provisional:session:expired`, `provisional:join:clicked` (client-side analytics hooks, optional).
- Message shapes: issue request `{email}` → `{challenge_id, expires_in}`; verify request `{challenge_id, code}` → `{session_token, expires_at}`.
- Struct layouts: `ProvisionalSession { token: string; expiresAt: number }` stored under storage key.
- Seam boundaries: web never calls core directly (ADR-005); all OTP traffic through gateway REST once exposed.
- No second auth system — reuses existing auth surface.

## Files touched (TKT-051e)

- `apps/web/src/app/provisional/page.tsx` (new)
- `apps/web/src/app/booking/page.tsx` (modify — flip guestHookDecided)
- `apps/web/src/lib/provisional/api.ts` (new)
- `apps/gateway/src/provisional/` (new controller, if OTP REST exposure needed)

## Acceptance criteria

- [ ] Web route exists for provisional entry (email + OTP collection) wired to gateway OTP endpoints.
  - Pass bar: `npx tsc --noEmit -p tsconfig.json` → exit 0; route renders at `/provisional`; spec `npx jest src/app/provisional/page.test.tsx` → all pass.
- [ ] On successful OTP verify, provisional session token stored ephemerally.
  - Pass bar: `npx jest src/lib/provisional/api.test.ts` → all pass; asserts `sessionStorage.getItem('csprng_provisional_session')` non-null after verify.
- [ ] Booking page renders `ProvisionalGuestHook` when provisional session is active (`decided = true`).
  - Pass bar: `npx jest src/app/booking/page.test.tsx` → all pass; hook visible when session active.
- [ ] Join CTA upgrades to TKT-045 enrollment preserving search context.
  - Pass bar: `npx jest src/app/booking/page.test.tsx` → Join CTA href contains enrollment URL + search params.
- [ ] Abandoning the flow leaves no client-side persisted state (sessionStorage/localStorage cleared).
  - Pass bar: `npx jest src/app/provisional/page.test.tsx` → asserts `sessionStorage.getItem('csprng_provisional_session')` null after expiry cleanup.
- [ ] Generic copy — no account-enumeration leaks.
  - Pass bar: `npx jest src/app/provisional/page.test.tsx` → no "account exists" string in rendered output.
- [ ] Spec covers OTP flow, hook render, and zero-residue cleanup.
  - Pass bar: `npx jest src/app/...` → all pass; coverage ≥ threshold.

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

- Gateway OTP endpoints may not be fully wired yet (TKT-051c delivered the backend substrate; gateway REST exposure for OTP issue/verify must be added — no gateway OTP routes exist in the tree today).
- Provisional session TTL must match core substrate (600s code, 24h session per TKT-051c).
- Abuse controls (rate limits) are backend-owned; client only displays generic copy.
path">
/mnt/EXTRA/dev/csprng-project/csprng/docs/tickets/TKT-051e-provisional-guest-web.md