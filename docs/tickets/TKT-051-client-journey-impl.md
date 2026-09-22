# Ticket: Client journey implementation — signup + discovery + first booking

- **Type:** feature
- **Tags:** frontend, backend
- **Status:** draft
- **Blocked by:** TKT-050 (provider supply + availability — discovery/booking need real providers with saved blocks)
- **Responsible agent:** backend-lead
- **Created:** 2026-09-07
- **Linked sessions:** `docs/sessions/2026-09-07.md`
- **Linked ADRs:** [ADR-007 booking/scheduling engine](../adr/ADR-007-booking-scheduling-engine.md) §§1–7 (availability, state machine, workflows, conflicts, refunds, idempotency), [ADR-011 tenant provisioning](../adr/ADR-011-tenant-provisioning.md) (tenant scope)
- **Linked tickets:** TKT-044 (mockups), TKT-045 (auth pages), TKT-049 (tenant journey), TKT-050 (provider journey — supply source)

## Goal

Ship a working client onboarding journey: self-registration → provider discovery → first booking with deposit and confirmation, all against real provider supply and the ADR-007 booking engine, so a client can complete a first booking end-to-end with no mock data.

## Background / context

- **Mockups (TKT-044, done):** `docs/design/onboarding/client-signup.html` (C1: email/password or SSO signup, email-verification notice banner), `client-discovery.html` (C2: provider search/browse, provider cards with availability indicators), `client-booking.html` (C3: slot picker day view + time slots, booking confirmation, payment deposit step), `client-booking-mobile.html` (C3M), flow map in `docs/design/onboarding/README.md` (C1 → C2 → C3 → C4 confirmation; provider visible in C2 only after P3).
- **Auth pages (TKT-045, done):** `docs/design/auth/login.html`, `register.html` (Client/Provider role radio), `forgot-password.html` / `reset-password.html` (generic errors, OPAQUE loading states) — client signup must reuse these flows/patterns, not invent parallel auth.
- **ADR-007 (accepted):** block-based availability with query-time slot generation (§1.1–§1.2, 30-day max window, provider `slot_duration_minutes` default 60); booking state machine `PENDING → HELD → CONFIRMED` (+ `EXPIRED`/`CANCELLED`/`RELEASED`/`COMPLETED`/`NO_SHOW`, §2, timeouts §2.4); Temporal workflows for creation/confirmation/cancellation/expiry/reminders (§3); optimistic conflict detection via `(provider_id, start_time)` unique constraint + hold lock (§4); tiered refunds (§5); idempotency keys on booking + payment + workflow dedup (§6); schema additions (§7); industry defaults (§8, deferred unless needed).
- **Upstream dependencies:** TKT-049 provisions the tenant scope; TKT-050 produces provider supply with saved availability blocks. This ticket is last because booking a slot requires both a tenant scope and real bookable supply.

## Scope

- In scope:
  - Frontend: implement C1–C4 pages from mockups (`client-signup`, `client-discovery`, `client-booking` + mobile variant, confirmation state) as real app pages.
  - Backend: client registration wired to real auth (per TKT-045 flows; role = Client), including the email-verification notice path from the mockup.
  - Backend: discovery API (provider search/browse with availability indicators) reading TKT-050 supply.
  - Backend: slot-generation query per ADR-007 §1.2 (blocks → slots, booked/held filtered, UTC times, ≤30-day window).
  - Backend: booking creation → deposit → confirmation path per ADR-007 §§2–4/§6 (PENDING + hold lock, payment-captured → HELD, provider approve → CONFIRMED; idempotency keys; unique-constraint conflict handling with clean slot-taken UX).
  - Backend + frontend: per-tenant once-only PII collection (adopted 2026-09-23): first booking in each tenant collects consumer PII into the tenant profile (L1-encrypted per TKT-125); subsequent bookings in the same tenant reuse it with per-booking consent display (what goes to which provider, redaction allowed); never reused across tenants.
  - Frontend: slot picker + deposit step + confirmation UI (per mockup), including concurrent-taken and expiry states.
  - Backend + frontend: provisional entry ("enter now, join later", adopted 2026-09-23): email-OTP-gated read-only discovery session with no account and no persistent row; persistent Join CTA upgrades to full enrollment (password/passkey ceremony → tenant identity + membership) preserving search context; abandonment evaporates with zero residue.
  - QA gate per repo rules (`go test ./...`, `go vet ./...`, ≥60% coverage for touched `internal/` packages).
- Out of scope / non-goals:
  - Tenant journey (wizard, provisioning) — TKT-049.
  - Provider journey (invite accept, profile, availability editing) — TKT-050.
  - Real money movement beyond the deposit step's integration point (Kill Bill charge/refund wiring follows ADR-007 §5/§6 but full payment ops is a separate concern — record what is stubbed vs live).
  - Cancellation/refund full UX, reminders, waitlist, group booking (ADR-007 §5 remainders, §8, Deferred table) — unless trivially included; file follow-ups if deferred.
  - Passkey enrollment (P1 per TKT-045); i18n.

## Plan

1. **backend-lead:** define discovery + slots + booking API contracts (filters, slot shape with UTC times, booking request with idempotency key, confirmation/cancel hooks) per ADR-007 §§1–4/§6.
2. **backend-lead:** implement client registration against real auth (Client role), preserving TKT-045 privacy rules (generic errors, verification notice).
3. **backend-lead:** implement discovery + slot-generation query over TKT-050 supply (active blocks minus booked/held, ≤30-day window).
4. **backend-lead:** implement booking creation workflow (PENDING + hold lock + idempotency + unique-constraint conflict path), deposit-captured → HELD transition, and provider-approve → CONFIRMED hook (at least enough for first-booking confirmation; full saga hardening as needed).
5. **frontend-lead:** build C1–C4 real pages (signup, discovery cards, slot picker + deposit + confirmation, mobile booking) wired to the APIs above.
6. **backend-testing:** run `go test ./... -coverprofile=coverage.out` including a double-booking concurrency test, review coverage; **backend-qa:** run `go vet ./...`; fix until green.
7. **backend-lead:** record payment live-vs-stubbed boundary + any ADR-007 deltas (timeouts, refund tiers) in Decision log; close out the three-journey sequence.
8. **backend-lead + frontend-lead:** front the journey with provisional entry (OTP issue/verify against a TTL'd ephemeral store — no persistent row pre-enrollment; read-only discovery scope enforced in code, not policy; Join CTA upgrades to full enrollment preserving context; per-email/IP rate limits, generic copy, short code TTL, max-attempt void).

## Decision log (reasoning required)

| Date       | Decision                                                                                 | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                          | Alternatives rejected (and why)                                                                                                                                                                                                                                                 |
| ---------- | ---------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-07 | Sequence this ticket after TKT-050 (Blocked by 050)                                      | Client discovery and booking operate on provider supply: without real providers with saved availability blocks (TKT-050 output), slot generation (§1.2) and the booking state machine (§2) would be exercised against fixtures, hiding the exact shape/timing bugs this journey must prove out. Supply precedes booking.                                                                                                           | Client-first with fake providers (rejected: booking engine "passes" against mocks that don't match real block shapes)                                                                                                                                                           |
| 2026-09-07 | Keep Tenant → Provider → Client order end-to-end                                         | Tenant provisioning (TKT-049) creates the scope, provider onboarding (TKT-050) creates the supply, client booking (TKT-051) consumes both. Each step's output is the next step's input; any other order forces throwaway stubs at the boundary.                                                                                                                                                                                    | Any reordered/parallel build with stub boundaries (rejected: double implementation of boundaries, rework at integration)                                                                                                                                                        |
| 2026-09-07 | First booking proves PENDING → HELD → CONFIRMED only (full lifecycle deferred as needed) | The journey's shippable slice is a confirmed first booking; expiry/cancel/refund/reminder paths are ADR-007 follow-ups unless cheap to include. Scoping this way keeps the ticket closable while the engine matures.                                                                                                                                                                                                               | Full lifecycle in this ticket (rejected: balloons scope into payments/reminders/refund UX that have their own follow-ups)                                                                                                                                                       |
| 2026-09-23 | Adopt enter-now-join-later as the C-side entry pattern                                   | Defers identity to the transaction decision: browse-grade provisional sessions (OTP, read-only, no persistent row) let consumers evaluate supply without enrolling, which dissolves the second-tenant dead end (nothing to cross-attach until enrollment exists) and makes orphans unrepresentable (identity creation is last, never a side effect). Risk-appropriate auth: weak factor for weak access, strong factor at booking. | Forced upfront registration (rejected: recreates the join dead end + orphan class); guest booking without enrollment (rejected: identity-without-ceremony, unwinds the model)                                                                                                   |
| 2026-09-23 | Per-tenant once-only PII collection with per-booking consent display                     | Collecting once per tenancy removes repeat friction (the abandonment point); consent display per disclosure keeps reuse lawful (purpose attaches per disclosure); cross-tenant non-reuse follows unlinkability (TenantB must never read TenantA's profile). Profile crypto already TKT-125 `ciphertext_lt`; field requirements per vertical via TKT-103.                                                                           | Global reuse across tenants (rejected: cross-tenant PII sharing, violates unlinkability); silent reuse without display (rejected: dark pattern, regulatively fragile); re-collect every booking (rejected: friction without privacy gain — ciphertext reuse is already blinded) |

## Acceptance criteria

- [ ] C1 page live: client registration (email/password or SSO per mockup) creates a real account via auth APIs; email-verification notice shown per mockup; privacy rules hold (generic errors, no account enumeration).
- [ ] C2 page live: discovery search/browse renders real TKT-050 providers with availability indicators from API (no mock cards); empty state when no supply.
- [ ] C3 page live: slot picker shows slots generated from real provider blocks per ADR-007 §1.2 (UTC-backed, ≤30-day window); booked/held slots excluded.
- [ ] First booking completes: slot select → PENDING (hold lock) → deposit step → HELD → provider approve → CONFIRMED, with confirmation state (date/time, provider, location/link) per mockup; all transitions visible via booking status API.
- [ ] Idempotency: double-submit of booking creation with the same key returns the existing booking (no duplicate); same-key/different-payload returns conflict.
- [ ] Concurrency: two clients racing the same slot yields exactly one booking; the loser gets a clean slot-taken message (no double-charge path).
- [ ] Mobile booking flow (C3M) completes end-to-end at ≤480px.
- [ ] No mock data anywhere in the client journey (providers, slots, bookings all from APIs).
- [ ] Provisional entry: OTP-gated browse with no account; join upgrades to an enrolled session preserving context; abandoned provisionals leave zero residue (no users/anchor/membership rows); abuse controls (rate limits, generic copy, TTL, max-attempt void) verified.
- [ ] Per-tenant once-only PII: first booking in a tenant collects profile PII once; later bookings reuse the consented subset with per-booking display + redaction; no PII reused across tenants; profile view/update/delete present.
- [ ] `go test ./...` passes and `go vet ./...` is clean; coverage gate met for touched `internal/` packages.

## Verification

```bash
go test ./... -coverprofile=coverage.out
go tool cover -func=coverage.out
go vet ./...
# manual: register → discover real provider → pick slot → deposit → confirm; then re-run same-key create (idempotent) and race-two-clients test (one wins)
```

## Risks / open questions

- **Risk (blocked on TKT-049 + TKT-050):** tenant scope and provider supply are upstream outputs. Any contract drift in scope keys (TKT-048 upsert-vs-update resolution in TKT-049) or availability shapes (TKT-050 schema deltas) breaks discovery/booking — track both tickets' Decision logs.
- **Risk (availability/booking engine readiness):** full ADR-007 §§2–6 (workflows, timers, Kill Bill webhooks, refund saga) may exceed what exists when this ticket starts. Mitigation per Plan/Decision log: ship the PENDING → HELD → CONFIRMED first-booking slice against whatever engine exists, and explicitly record the payment live-vs-stubbed boundary.
- **Risk (wizard-completion trigger wiring, inherited):** if TKT-049's provisioning trigger slips, there is no live tenant scope for client signup/discovery — client journey cannot integrate until TKT-049 closes.
- **Risk (deposit/payment):** TKT-044 deferred Kill Bill PCI scope (plan selector only in mockups). If real deposit capture isn't ready, define the stub boundary (record payment intent vs capture) so confirmation isn't validated against fake payments silently.
- **Open question (from TKT-044):** email/phone verification gate timing before booking (mockup shows banner, no hard block) — decide hard vs soft gate and record it.
- **Open question:** slot-cache TTL (ADR-007 Consequences suggests 60s cache) — ship uncached first or accept stale-slot window? Decide and record; stale cache affects the race UX in ACs.
- **Per-vertical calibration (TKT-103 owns the dial):** anonymous vs OTP-gated discovery per vertical (gating sensitive discovery can itself violate minimization); enrollment-at-booking carries the vertical ceremony (consent capture with version/timestamp, KYC/conflict/age hooks); provisional exhaust TTL'd, keyed on ephemeral session ID, excluded from analytics/CRM.
