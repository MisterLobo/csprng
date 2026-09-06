# Ticket: Onboarding UX — Tenant/Provider/Client Journey

- **Type:** feature
- **Tags:** frontend, ux, onboarding
- **Status:** done
- **Closed:** 2026-09-07 (commit `c9784b4`)
- **Responsible agent:** frontend-lead
- **Created:** 2026-09-07
- **Linked sessions:** `docs/sessions/2026-09-07.md`
- **Linked ADRs:** [ADR-011 tenant provisioning](../adr/ADR-011-tenant-provisioning.md), [ADR-007 booking engine](../adr/ADR-007-booking-scheduling-engine.md), [ADR-012 premium gating](../adr/ADR-012-premium-feature-gating.md)

## Goal

Create UI/UX mockups for the complete onboarding journey covering three user types:

- **Tenant** (organization admin) — creates org via async provisioning (ADR-011), sets up billing
- **Provider** (service professional) — joins org via invite link, sets availability via block-based system (ADR-007)
- **Client** (consumer) — registers, discovers providers, completes first booking

The mockups must establish visual patterns consistent with existing design mockups in `docs/design/sessions/`, `docs/design/conference/`, and `docs/design/session/`.

## Background / context

Based on ADR-011 (tenant provisioning), ADR-007 (booking engine with block-based availability), and ADR-012 (premium feature gating with Kill Bill). The onboarding flow must support:

- **Self-service tenant signup** with industry selection (tutoring, consulting, legal, coaching, healthcare). Async provisioning creates Temporal namespace, Postgres schema, OpenBao/Valkey prefixes per ADR-011.
- **Team invites for providers/admins** — providers receive invite links to join the tenant's org.
- **Provider availability setup** using block-based availability (ADR-007 §1): weekly recurring blocks, override blocks for vacations.
- **Client self-registration and discovery** — clients sign up, browse providers, book slots.
- **Premium feature gating introduction** (ADR-012) — introduce feature tiers during onboarding without hard-sell.

**Existing work:** 4 tenant onboarding mockups already exist in `docs/design/onboarding/` (tenant-step1-org.html through tenant-complete.html).

## Scope

### In scope:

- **Tenant onboarding** (4-step wizard: Org → Team → Billing → Complete). 4 mockups already exist in `docs/design/onboarding/`.
- **Provider onboarding** (invite link landing → profile setup → availability blocks). Must cover invite acceptance flow.
- **Client onboarding** (signup → provider discovery → first booking confirmation).
- **Mobile responsive views** for each key screen (tenant step 1, provider availability setup, client booking flow).
- State transition diagrams showing step-by-step navigation.

### Out of scope / non-goals:

- Backend API implementation (contracts defined in ADRs)
- Actual code/scaffolding
- Payment processing UI (Kill Bill integration handled separately)
- Feature flag admin UI

## Plan

### Phase 1 — Tenant Onboarding (in progress, 4/4 mockups exist)

1. ~~Create `docs/design/onboarding/` directory structure~~
2. ~~Build Tenant Onboarding mockups (4 steps)~~ — **DONE** (tenant-step1-org.html, tenant-step2-team.html, tenant-step3-billing.html, tenant-complete.html)
3. Add mobile view for tenant step 1 (or most representative step)

### Phase 2 — Provider Onboarding

4. Create provider invite link landing page (`provider-invite.html`)
5. Create provider profile setup mockup (`provider-profile.html`)
6. Create provider availability blocks mockup (`provider-availability.html`) — must align with ADR-007 block model
7. Add mobile view for availability setup

### Phase 3 — Client Onboarding

8. Create client signup/sign-in mockup (`client-signup.html`)
9. Create provider discovery mockup (`client-discovery.html`) — shows provider cards with availability
10. Create first booking flow mockup (`client-booking.html`) — slot selection → confirmation
11. Add mobile view for booking flow

### Phase 4 — Documentation

12. Create `docs/design/onboarding/README.md` with flow diagram connecting all journeys

## Decision log (reasoning required)

| Date       | Decision                              | Reasoning                                                                                      | Alternatives rejected                                                    |
| ---------- | ------------------------------------- | ---------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| 2026-09-07 | 4-step tenant wizard                  | Breaks complex setup into digestible chunks; reduces abandonment                               | Single-page form would overwhelm users                                   |
| 2026-09-07 | Inline CSS only                       | Matches existing design mockups (sessions/, conference/, session/); no external dependencies   | Tailwind requires build step; existing mockups use CSS variables pattern |
| 2026-09-07 | Separate flows per role               | Different info needs per user type; cleaner UX                                                 | Unified flow would confuse with conditional branches                     |
| 2026-09-07 | Provider invite link first            | Providers don't self-register; they receive tenant-admin invites (per ADR-011 namespace model) | Self-service provider signup would break tenant isolation model          |
| 2026-09-07 | Mobile-first for key screens          | Onboarding often starts on mobile; critical path screens need mobile mockups                   | Desktop-only delays mobile QA                                            |
| 2026-09-07 | Soft premium upsell during onboarding | ADR-012 paywall appears post-onboarding; introduce tiers without hard-sell                     | Aggressive upsell during setup increases abandonment                     |

## Acceptance criteria

### Tenant Onboarding

- [x] `tenant-step1-org.html` — Org name, industry selector (tutoring/consulting/legal/coaching/healthcare/other), timezone, currency, website ✅
- [x] `tenant-step2-team.html` — Invite by email, role selector (Provider/Admin), invited list with pending status ✅
- [x] `tenant-step3-billing.html` — Kill Bill plan selector (Free/Pro/Enterprise), billing info capture ✅
- [x] `tenant-complete.html` — Success state with next steps, tenant dashboard link ✅
- [x] `tenant-step1-mobile.html` — Mobile view for tenant step 1 ✅ (c9784b4)
- [x] All 13 onboarding HTML files use consistent `--color-*` CSS custom properties ✅ (c9784b4)
- [x] `provider-invite.html` — Premium upsell ("Pro Features" callout) ✅ (c9784b4)
- [x] `client-signup.html` — Email verification notice banner ✅ (c9784b4)

### Provider Onboarding

- [x] `provider-invite.html` — Invite link landing: org name, role acceptance, initial profile capture ✅ (c9784b4)
- [x] `provider-profile.html` — Display name, bio, avatar, service types, timezone ✅
- [x] `provider-availability.html` — Block-based availability grid (Mon–Sun, time ranges), buffer minutes, timezone display — aligns with ADR-007 §1.1 ✅
- [x] `provider-availability-mobile.html` — Mobile view for block editing ✅

### Client Onboarding

- [x] `client-signup.html` — Email/password or SSO signup, email verification notice ✅ (c9784b4)
- [x] `client-discovery.html` — Provider search/browse, provider cards with availability indicators ✅
- [x] `client-booking.html` — Slot picker (day view, time slots), booking confirmation, payment deposit step ✅
- [x] `client-booking-mobile.html` — Mobile booking flow ✅ (c9784b4)

### Cross-cutting

- [x] `docs/design/onboarding/README.md` — Flow diagram connecting all three journeys (tenant → provider → client), step numbering, navigation paths ✅
- [x] All mockups use consistent CSS variables from existing design mockups (`--color-primary-600`, `--color-gray-*`, etc.) ✅ (c9784b4)
- [x] All mockups include `<meta name="viewport">` for responsive behavior ✅
- [x] Premium tier introduction appears on tenant step 3 (billing) and provider invite — soft upsell only, no hard block ✅

## Verification

```bash
# All 12 mockups exist
ls docs/design/onboarding/*.html | wc -l  # 12

# All use consistent purple gradient header
grep -l "667eea" docs/design/onboarding/*.html | wc -l  # 12

# Flow diagram README exists
ls docs/design/onboarding/README.md  # exists

# Commits
f04826b docs: add onboarding UX mockups (TKT-044)
7bdf463 docs: add onboarding flow diagram README (TKT-044)
```

**Verification evidence:** All 12 mockups created, README committed, ticket closed.

## Risks / open questions

| Item                                           | Owner         | Decision needed                                               | Status                                                                                             |
| ---------------------------------------------- | ------------- | ------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| Provider invite link expiration                | frontend-lead | Design invite link UX with expiration indicator               | **Deferred** — mockup shows "pending invite" state only                                            |
| Client email/phone verification before booking | frontend-lead | Confirm verification gate timing                              | **Deferred** — mockup shows "verify email" banner but no hard block                                |
| Premium feature upsell timing                  | frontend-lead | Soft during onboarding vs hard post-onboarding                | **Decision:** soft upsell only; no paywall blocks during setup (ADR-012 applies post-onboarding)   |
| Kill Bill PCI compliance scope                 | backend-lead  | Billing form fields vs redirect to Kill Bill hosted page      | **Deferred** — mockup shows plan selector only; actual payment flow out of scope                   |
| Industry-specific onboarding branches          | frontend-lead | Do tutoring/legal/healthcare need different onboarding steps? | **Decision:** single flow with industry as metadata; industry-specific defaults applied post-setup |
