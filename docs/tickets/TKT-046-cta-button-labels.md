# Ticket: Two-Phase Tenant Onboarding Model — Landing Page & Wizard Copy

- **Type:** feature
- **Tags:** frontend, ux, docs
- **Status:** done
- **Commit:** 02e6afed
- **Responsible agent:** ui-ux-design
- **Created:** 2026-09-07
- **Linked sessions:** `docs/sessions/2026-09-07.md`
- **Linked ADRs:** [ADR-011 tenant provisioning](../adr/ADR-011-tenant-provisioning.md)

## Goal

Tenant onboarding follows a **two-phase model**:

1. **Phase 1 — Resource Provisioning** (async, invisible to tenant admin)
   - Sales-assisted OR self-service triggers async provisioning
   - Temporal namespace, Postgres schema, OpenBao/Valkey prefixes created per ADR-011
   - Tenant admin never sees provisioning details; they proceed to Phase 2

2. **Phase 2 — Org Configuration** (self-service wizard, tenant admin visible)
   - 4-step wizard: Organization → Team → Billing → Complete
   - Tenant admin sets up info, branding, team, billing

This ticket ensures landing page sets correct expectations and wizard step 1 header copy reflects that provisioning already happened.

## Background / context

TKT-044 (Onboarding UX mockups) established the 4-step wizard mockups. TKT-045 (Auth/login pages) covered auth flows. ADR-011 defines the async provisioning model with Temporal namespaces, Postgres schemas, and OpenBao/Valkey prefixes per tenant.

**Key clarification from product (2026-09-07):**
The 4-step wizard (tenant-step1-org.html through tenant-complete.html) is **Phase 2** — the tenant admin never sees provisioning details. The landing page must set expectations that provisioning happens first, then the wizard.

## Scope

### In scope:

1. **`docs/design/landing.html`** — Update to make two-phase model clear:
   - "Start Free Trial" button → note that provisioning happens first, then wizard
   - "Book a Demo" → Sales provisions for enterprise, then sends tenant admin to wizard
2. **`docs/design/onboarding/tenant-step1-org.html`** — Update header copy to clarify this is "Configure your organization" not "Create organization" (since provisioning already happened)
3. **Decision log update** — Record the two-phase model decision

### Out of scope / non-goals:

- Layout or structural redesign of existing mockups (copy changes only)
- Backend flow changes
- Functionality changes
- Changes to wizard steps 2-4 (step 1 header copy only)

## Plan

1. **ui-ux-design** updates `docs/design/landing.html`:
   - SMB card: add note that "provisioning takes a moment, then you'll configure your org"
   - Enterprise card: note that sales provisions, then tenant admin uses the same wizard
2. **ui-ux-design** updates `docs/design/onboarding/tenant-step1-org.html` header:
   - Change h1 from "Set Up Your Organization" to "Configure Your Organization"
   - Change subtext from "Create your platform tenant in minutes" to "Set up your platform org details"
3. **ui-ux-design** records decision in decision log
4. **frontend-lead** reviews and confirms copy changes align with two-phase model

## Decision log (reasoning required)

| Date       | Decision                                    | Reasoning                                                                                                                                                                                        | Alternatives rejected (why)                                                                                                                                    |
| ---------- | ------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-07 | Two-phase onboarding model                  | Provisioning (Temporal namespace, Postgres schema, OpenBao/Valkey prefixes) is async and invisible to tenant admin. Showing provisioning UI would leak implementation details and add confusion. | Direct-to-wizard was rejected — tenant must understand why they're being asked to "configure" an org that technically doesn't exist yet from their perspective |
| 2026-09-07 | "Configure Your Organization" on step 1     | Provisioning already created the tenant; step 1 is configuring the org record, not creating it                                                                                                   | "Create Organization" was misleading — the tenant was already provisioned in Phase 1                                                                           |
| 2026-09-07 | Landing page sets provisioning expectations | Tenant admins should not be surprised when they hit a "configure" wizard rather than a "create" flow                                                                                             | No expectations set = confused users thinking they skipped a step                                                                                              |
| 2026-09-07 | Enterprise uses same wizard as SMB          | After sales provisions, tenant admin configures via identical wizard — one training/docs path                                                                                                    | Separate enterprise-only wizard would double maintenance and create UI inconsistency                                                                           |

## Acceptance criteria

- [x] `docs/design/landing.html` — SMB card notes that provisioning happens first, then wizard
- [x] `docs/design/landing.html` — Enterprise card notes that sales provisions, then sends tenant admin to wizard
- [x] `docs/design/onboarding/tenant-step1-org.html` — Header reads "Configure Your Organization" (not "Set Up")
- [x] `docs/design/onboarding/tenant-step1-org.html` — Subtext reads "Set up your platform org details" (not "Create your platform tenant")
- [ ] Decision log records two-phase model with reasoning
- [ ] No layout or functionality changes beyond copy labels

## Verification

```bash
# Check landing page has provisioning context
grep -n "provisioning\|wizard\|configure" docs/design/landing.html

# Check step 1 header copy
grep -n "Configure Your Organization\|Set up your platform org details" docs/design/onboarding/tenant-step1-org.html
```

## Risks / open questions

- **Risk:** Landing page copy may need further refinement by product — current changes are directional. Escalate to product if full copy deck is needed.
- **Open question:** Should there be a "provisioning in progress" loading state between clicking "Start Free Trial" and reaching the wizard? Currently the async provisioning happens server-side before the wizard loads — confirm this flow with backend team.
- **Open question:** Does the enterprise flow from "Book a Demo" → wizard require an invite email link or is the tenant admin directed straight to the wizard? Confirm with sales/onboarding process.

## Notes on TKT-044 AC check

**TKT-044 AC:** "Async provisioning creates Temporal namespace, Postgres schema, OpenBao/Valkey prefixes per ADR-011"

✅ **Confirmed:** The mockups do NOT show provisioning UI (correct — Phase 1 is invisible). Landing page now sets expectations that provisioning happens before the wizard. No provisioning UI mockup is needed per the two-phase model decision.

(End of file - total 132 lines)
