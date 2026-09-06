# Onboarding Flow Documentation

Complete onboarding flow diagram connecting all three user journeys: **Tenant**, **Provider**, and **Client**.

---

## Quick Reference: File Inventory

| Journey  | Step | File                                | Description                                       |
| -------- | ---- | ----------------------------------- | ------------------------------------------------- |
| Tenant   | T1   | `tenant-step1-org.html`             | Organization setup (industry, timezone, currency) |
| Tenant   | T2   | `tenant-step2-team.html`            | Team invites (Provider/Admin roles)               |
| Tenant   | T3   | `tenant-step3-billing.html`         | Plan selection (Free/Pro/Enterprise)              |
| Tenant   | T4   | `tenant-complete.html`              | Success screen with next steps                    |
| Provider | P1   | `provider-invite.html`              | Invite link landing from tenant admin             |
| Provider | P2   | `provider-profile.html`             | Profile setup (bio, avatar, service types)        |
| Provider | P3   | `provider-availability.html`        | Block-based availability (ADR-007 §1)             |
| Provider | P3M  | `provider-availability-mobile.html` | Mobile availability editing                       |
| Client   | C1   | `client-signup.html`                | Registration (OAuth or email)                     |
| Client   | C2   | `client-discovery.html`             | Browse/search providers                           |
| Client   | C3   | `client-booking.html`               | Book slot with deposit                            |
| Client   | C3M  | `client-booking-mobile.html`        | Mobile booking flow                               |

---

## Complete Flow Diagram

```
┌─────────────────────────────────────────────────────────────────────────────────┐
│                           TENANT JOURNEY (T1 → T4)                               │
│                     Primary actor: Organization Admin                            │
│                    Ref: ADR-011 (Tenant Provisioning)                           │
└─────────────────────────────────────────────────────────────────────────────────┘

        ┌──────────────────────────────────────────────────────────────────────┐
        │  T1: Organization Setup                                             │
        │  File: tenant-step1-org.html                                        │
        │                                                                       │
        │  ┌─────────────┐  ┌─────────────┐  ┌─────────────┐                  │
        │  │  Industry   │  │  Timezone   │  │  Currency   │                  │
        │  │  Selection  │  │  Settings   │  │  Preference │                  │
        │  └──────┬──────┘  └──────┬──────┘  └──────┬──────┘                  │
        │         └────────────────┼────────────────┘                          │
        │                          ▼                                            │
        │                   [Validate & Continue]                               │
        └──────────────────────────┬───────────────────────────────────────────┘
                                   │
                                   ▼
        ┌──────────────────────────────────────────────────────────────────────┐
        │  T2: Team Invites                                                   │
        │  File: tenant-step2-team.html                                       │
        │                                                                       │
        │  ┌─────────────────┐     ┌─────────────────┐                        │
        │  │  Invite Provider │────▶│  Invite Admin   │                        │
        │  └────────┬────────┘     └────────┬────────┘                        │
        │           │                       │                                 │
        │           │  [Sends invite link]  │                                 │
        │           │                       │                                 │
        │           ▼                       ▼                                 │
        │  ┌──────────────────────────────────────────────────────┐          │
        │  │  Email/SMS invite → Provider P1 or Admin receives    │          │
        │  └──────────────────────────────────────────────────────┘          │
        └──────────────────────────┬───────────────────────────────────────────┘
                                   │
                                   ▼
        ┌──────────────────────────────────────────────────────────────────────┐
        │  T3: Plan Selection (ADR-012 Premium Gating)                         │
        │  File: tenant-step3-billing.html                                    │
        │                                                                       │
        │  ┌──────────┐   ┌──────────┐   ┌──────────┐                         │
        │  │   FREE   │   │   PRO    │   │ENTERPRISE│                        │
        │  │   $0/mo  │   │  $49/mo  │   │  Custom  │                        │
        │  └────┬─────┘   └────┬─────┘   └────┬─────┘                         │
        │       │              │              │                                │
        │       ▼              ▼              ▼                                │
        │  [Basic features] [Premium feats] [SLA + SSO]                       │
        └──────────────────────────┬───────────────────────────────────────────┘
                                   │
                                   ▼
        ┌──────────────────────────────────────────────────────────────────────┐
        │  T4: Success / Next Steps                                           │
        │  File: tenant-complete.html                                         │
        │                                                                       │
        │  ┌─────────────────────────────────────────────────────────┐        │
        │  │  ✓ Tenant provisioned (ADR-011 async provisioning)      │        │
        │  │  ✓ Team members invited                                 │        │
        │  │  ✓ Plan selected                                        │        │
        │  │                                                          │        │
        │  │  NEXT: Monitor provider onboarding, configure settings   │        │
        │  └─────────────────────────────────────────────────────────┘        │
        └──────────────────────────────────────────────────────────────────────┘


                         ═══════════════════════════════════════
                              CROSS-JOURNEY NAVIGATION
                         ═══════════════════════════════════════


┌─────────────────────────────────────────────────────────────────────────────────┐
│                          PROVIDER JOURNEY (P1 → P4)                              │
│                    Primary actor: Service Provider                               │
│                    Ref: ADR-007 §1 (Block-Based Availability)                   │
└─────────────────────────────────────────────────────────────────────────────────┘

        ┌──────────────────────────────────────────────────────────────────────┐
        │  P1: Invite Landing                                                 │
        │  File: provider-invite.html                                          │
        │                                                                       │
        │  ┌───────────────────────────────────────────────────────┐          │
        │  │  Invited by: {Tenant Org Name}                        │          │
        │  │  Role: Provider                                       │          │
        │  │  [Accept Invite] ──────────────────────────────┐     │          │
        │  └───────────────────────────────────────────────┘     │          │
        │                                                        │          │
        │                          [Enters email to verify]      │          │
        └─────────────────────────────┬─────────────────────────────────────────┘
                                      │
                    T2 invite link    ▼
        ┌──────────────────────────────────────────────────────────────────────┐
        │  P2: Profile Setup                                                  │
        │  File: provider-profile.html                                        │
        │                                                                       │
        │  ┌─────────────┐  ┌─────────────┐  ┌─────────────────┐              │
        │  │  Bio/Intro  │  │   Avatar    │  │  Service Types  │              │
        │  │   Editor    │  │   Upload    │  │   Selection     │              │
        │  └──────┬──────┘  └──────┬──────┘  └────────┬────────┘              │
        │         └────────────────┼─────────────────┘                         │
        │                          ▼                                            │
        │                   [Save & Continue]                                    │
        └──────────────────────────┬───────────────────────────────────────────┘
                                   │
                                   ▼
        ┌──────────────────────────────────────────────────────────────────────┐
        │  P3: Availability Setup (ADR-007 §1 Block Model)                    │
        │  File: provider-availability.html                                  │
        │                                                                       │
        │  ┌──────────────────────────────────────────────────────────┐       │
        │  │  Weekly Availability Blocks                               │       │
        │  │                                                           │       │
        │  │  ┌─────────────────────────────────────────────────────┐  │       │
        │  │  │ Day      Start    End      Timezone    Buffer     │  │       │
        │  │  ├─────────────────────────────────────────────────────┤  │       │
        │  │  │ Monday   09:00   17:00   America/NY    15 min     │  │       │
        │  │  │ Tuesday  09:00   17:00   America/NY    15 min     │  │       │
        │  │  │ ...                                                    │  │       │
        │  │  └─────────────────────────────────────────────────────┘  │       │
        │  │                                                           │       │
        │  │  [Add Block]  [Edit Block]  [Delete Block]               │       │
        │  └──────────────────────────────────────────────────────────┘       │
        │                                                                       │
        │  Mobile: provider-availability-mobile.html                            │
        └──────────────────────────┬───────────────────────────────────────────┘
                                   │
                                   ▼
        ┌──────────────────────────────────────────────────────────────────────┐
        │  P4: Provider Dashboard (Post-Onboarding)                            │
        │                                                                       │
        │  ┌─────────────────────────────────────────────────────────┐        │
        │  │  ✓ Profile complete        ✓ Availability set             │        │
        │  │  ✓ Visible to clients      ✓ Accepting bookings            │        │
        │  └─────────────────────────────────────────────────────────┘        │
        └──────────────────────────────────────────────────────────────────────┘


        ◀═══════════════════════════════════════════════════════════════════════
        Back-link: Tenant T2 can view pending provider invitations
        ◀═══════════════════════════════════════════════════════════════════════


┌─────────────────────────────────────────────────────────────────────────────────┐
│                           CLIENT JOURNEY (C1 → C4)                              │
│                     Primary actor: End Consumer                                 │
│                    Ref: ADR-007 (Booking Engine)                                │
└─────────────────────────────────────────────────────────────────────────────────┘

        ┌──────────────────────────────────────────────────────────────────────┐
        │  C1: Registration                                                    │
        │  File: client-signup.html                                           │
        │                                                                       │
        │       ┌─────────────────┐         ┌─────────────────┐                │
        │       │   Continue with │         │   Sign up with  │                │
        │       │   Google OAuth  │         │   Email/Password│                │
        │       └────────┬────────┘         └────────┬────────┘                │
        │                │                            │                         │
        │                └──────────────┬─────────────┘                         │
        │                              ▼                                        │
        │                    [Verify Email]                                    │
        └─────────────────────────────┬─────────────────────────────────────────┘
                                      │
                                      ▼
        ┌──────────────────────────────────────────────────────────────────────┐
        │  C2: Discovery                                                       │
        │  File: client-discovery.html                                         │
        │                                                                       │
        │  ┌─────────────────────────────────────────────────────────┐          │
        │  │  🔍 Search Providers                                    │          │
        │  │  ─────────────────────────────────────────────────────  │          │
        │  │  Filter by: [Service Type ▼] [Availability ▼] [Rating] │          │
        │  │                                                         │          │
        │  │  ┌─────────────────────────────────────────────────┐    │          │
        │  │  │ Provider Card                                    │    │          │
        │  │  │ ┌─────┐  Dr. Jane Smith                          │    │          │
        │  │  │ │ AVA │  Cardiologist • 15 yrs exp              │    │          │
        │  │  │ └─────┘  ★★★★☆ (124 reviews)                     │    │          │
        │  │  │           Next available: Tomorrow 2pm           │    │          │
        │  │  │           [View Profile]  [Book Now]            │    │          │
        │  │  └─────────────────────────────────────────────────┘    │          │
        │  └─────────────────────────────────────────────────────────┘          │
        └──────────────────────────┬───────────────────────────────────────────┘
                                   │
                                   ▼
        ┌──────────────────────────────────────────────────────────────────────┐
        │  C3: Booking (ADR-007 §2 Slot Generation)                           │
        │  File: client-booking.html                                           │
        │                                                                       │
        │  ┌─────────────────────────────────────────────────────────────┐     │
        │  │  Provider: Dr. Jane Smith                                   │     │
        │  │  Service: Initial Consultation (60 min)                      │     │
        │  │  ────────────────────────────────────────────────────────   │     │
        │  │                                                             │     │
        │  │  📅 Select Date: [September 2026 ▼]                         │     │
        │  │                                                             │     │
        │  │  Available Slots (generated from ADR-007 blocks):          │     │
        │  │  ┌─────────┐ ┌─────────┐ ┌─────────┐ ┌─────────┐          │     │
        │  │  │  9:00   │ │ 10:00   │ │ 11:00   │ │ 14:00   │          │     │
        │  │  │  AM     │ │  AM     │ │  AM     │ │  PM     │          │     │
        │  │  └─────────┘ └─────────┘ └─────────┘ └─────────┘          │     │
        │  │                                                             │     │
        │  │  💳 Deposit Required: $25.00                                │     │
        │  │  [Kill Bill integration - ADR-008]                          │     │
        │  │                                                             │     │
        │  │  [Confirm Booking]                                          │     │
        │  └─────────────────────────────────────────────────────────────┘     │
        │                                                                       │
        │  Mobile: client-booking-mobile.html                                  │
        └─────────────────────────────┬─────────────────────────────────────────┘
                                      │
                                      ▼
        ┌──────────────────────────────────────────────────────────────────────┐
        │  C4: Confirmation / Booking Details                                  │
        │  File: (confirmation state in client-booking.html)                  │
        │                                                                       │
        │  ┌─────────────────────────────────────────────────────────┐        │
        │  │  ✓ Booking Confirmed!                                    │        │
        │  │                                                           │        │
        │  │  📅 Sept 15, 2026 at 10:00 AM                            │        │
        │  │  👤 Dr. Jane Smith                                       │        │
        │  │  📍 Video Call (link sent via email)                      │        │
        │  │                                                           │        │
        │  │  [Add to Calendar]  [View My Bookings]  [Find Another]    │        │
        │  └─────────────────────────────────────────────────────────┘        │
        └──────────────────────────────────────────────────────────────────────┘

---

## Cross-Journey Navigation Map

```

                              TENANT JOURNEY
                              ──────────────
                    T1 ──▶ T2 ──▶ T3 ──▶ T4
                         │
                         │ invite link (T2)
                         ▼
                   ╔════════════════════════════╗
                   ║   PROVIDER JOURNEY         ║
                   ║   ─────────────────       ║
                   ║   P1 ◀── invite link ── T2 ║
                   ║   │                        ║
                   ║   P2                       ║
                   ║   │                        ║
                   ║   P3                       ║
                   ║   │ (after onboarding)     ║
                   ║   ▼                        ║
                   ║   Provider visible in      ║
                   ║   Client discovery (C2)    ║
                   ╚════════════════════════════╝

                   ╔════════════════════════════╗
                   ║    CLIENT JOURNEY         ║
                   ║   ──────────────          ║
                   ║   C1 (signup)             ║
                   ║   │                        ║
                   ║   C2 (discovery)          ║
                   ║   │                       ║
                   ║   │ selects provider       ║
                   ║   ▼                       ║
                   ║   C3 (booking)            ║
                   ║   │                       ║
                   ║   C4 (confirmation)       ║
                   ╚════════════════════════════╝

```

### Navigation Triggers

| From | To | Trigger | File Reference |
|------|-----|---------|----------------|
| T1 (Tenant) | T2 (Tenant) | "Continue" button after org setup | `tenant-step1-org.html` → `tenant-step2-team.html` |
| T2 (Tenant) | P1 (Provider) | Invite email link sent to provider | `tenant-step2-team.html` sends invite → `provider-invite.html` |
| T2 (Tenant) | T3 (Tenant) | "Continue" after sending invites | `tenant-step2-team.html` → `tenant-step3-billing.html` |
| T3 (Tenant) | T4 (Tenant) | Plan selected & payment processed | `tenant-step3-billing.html` → `tenant-complete.html` |
| P1 (Provider) | P2 (Provider) | "Accept Invite" + email verification | `provider-invite.html` → `provider-profile.html` |
| P2 (Provider) | P3 (Provider) | Profile saved | `provider-profile.html` → `provider-availability.html` |
| P3 (Provider) | Dashboard | Availability saved | `provider-availability.html` → Provider Dashboard |
| C1 (Client) | C2 (Client) | Registration complete | `client-signup.html` → `client-discovery.html` |
| C2 (Client) | C3 (Client) | Select provider slot | `client-discovery.html` → `client-booking.html` |
| C3 (Client) | C4 (Client) | Booking confirmed | `client-booking.html` → Confirmation state |

---

## Mobile Variant Locations

Mobile-optimized screens provide the same core flows with responsive layouts for smaller viewports.

| Desktop Screen | Mobile Screen | Key Differences |
|----------------|---------------|----------------|
| `provider-availability.html` (P3) | `provider-availability-mobile.html` (P3M) | Stacked block editor, swipe-to-delete |
| `client-booking.html` (C3) | `client-booking-mobile.html` (C3M) | Full-screen slot picker, bottom sheet for deposit |

### Mobile Navigation Path

```

Provider Availability (Mobile):
┌────────────────────────────────────────────────────┐
│ P3M: provider-availability-mobile.html │
│ │
│ ┌──────────────────────────────────────────────┐ │
│ │ 📅 Monday [EDIT] │ │
│ │ 09:00 – 12:00 | America/New_York │ │
│ │ 14:00 – 17:00 | 15 min buffer │ │
│ └──────────────────────────────────────────────┘ │
│ │
│ ┌──────────────────────────────────────────────┐ │
│ │ 📅 Tuesday [EDIT] │ │
│ │ 09:00 – 12:00 | America/New_York │ │
│ └──────────────────────────────────────────────┘ │
│ │
│ [+ Add Day Block] │
└────────────────────────────────────────────────────┘

```

---

## ADR References

| ADR | Section | Topic | Relevant to |
|-----|---------|-------|-------------|
| ADR-007 | §1 | Block-Based Availability Model | P3, P3M (Provider availability) |
| ADR-007 | §2 | Slot Generation Algorithm | C3 (Client booking slot display) |
| ADR-008 | — | Kill Bill Payment Integration | T3 (Plan selection), C3 (Deposit collection) |
| ADR-011 | §1 | Async Provisioning Flow | T1–T4 (Tenant lifecycle) |
| ADR-012 | §1 | Per-Org Tiered Subscription | T3 (Plan selection: Free/Pro/Enterprise) |

---

## State Transitions

### Tenant States (ADR-011)
```

[provisioning] → [active] → [suspended] → [deleted]
│ ↑
│ │
└── (on T4 complete) ─────────┘

```

### Booking States (ADR-007)
```

[slot_selected] → [deposit_pending] → [confirmed] → [completed]
↓
[cancelled] → [refunded]

```

### Provider Onboarding States
```

[invited] → [email_verified] → [profile_started] → [profile_complete]
↓
[availability_set] → [active]

```

---

## File Dependencies

```

docs/design/onboarding/
├── README.md # This file
├── tenant-step1-org.html # T1: Org setup
├── tenant-step2-team.html # T2: Team invites
├── tenant-step3-billing.html # T3: Plan selection
├── tenant-complete.html # T4: Success
├── provider-invite.html # P1: Invite landing
├── provider-profile.html # P2: Profile setup
├── provider-availability.html # P3: Desktop availability
├── provider-availability-mobile.html # P3M: Mobile availability
├── client-signup.html # C1: Registration
├── client-discovery.html # C2: Browse providers
├── client-booking.html # C3: Desktop booking
└── client-booking-mobile.html # C3M: Mobile booking

```

---

## Testing Checklist

- [ ] Tenant can complete T1→T4 without provider invites
- [ ] Provider receives email invite and can complete P1→P3
- [ ] Client can register (C1) and discover providers (C2)
- [ ] Client can book a slot and see confirmation (C3→C4)
- [ ] Mobile availability editor (P3M) saves blocks correctly
- [ ] Mobile booking flow (C3M) completes end-to-end
- [ ] Cross-journey: Tenant invite triggers Provider P1
- [ ] ADR-007 slots generated correctly from block model
- [ ] ADR-012 plan selection gates features appropriately
```
