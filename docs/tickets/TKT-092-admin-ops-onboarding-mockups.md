# Ticket: Admin/Ops onboarding UI mockups

- **Type:** feature
- **Tags:** frontend, ux, onboarding, docs
- **Status:** in-progress
- **Responsible agent:** supervisor (direct user instruction)
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`

## Goal

HTML design mockups for the **B2 organization admin (`b2.org_admin`)** onboarding journey — team invite acceptance, role scope within single tenant schema, tenant settings (T1/T3 references), and per-tenant audit preview (ADR-004 §2). Not B1 platform admin (`b1.platform_admin`, covered by TKT-083 / wireframes.md §6).

## Background / context

TKT-044 covered tenant/provider/client onboarding UX (T1–T4) but has no dedicated B2 admin (`b2.org_admin`) settings/onboarding mockup after T4 complete. TKT-049 covers the invite contract; this ticket provides the B2 admin-facing design companion. The admin console wireframe (`docs/design/wireframes.md` §6) is B1 platform-level; these mockups are B2 tenant-level (team, settings, audit) — clearly separated from B1 scope per user clarification.

Related: TKT-044 (onboarding UX), TKT-049 (team invite / B2 role contract), docs/architecture/auth.md (`b2.org_admin` role), docs/architecture/rbac-rls.md (ADR-004 §2 tenant audit).

## Scope

- In scope:
  - `docs/design/onboarding/admin-console-onboard.html` — B2 admin (`b2.org_admin`) onboarding: role explanation, team invite flow (T2), settings access
  - `docs/design/onboarding/admin-console-dashboard.html` — B2 admin team/member view, billing/plan, basic settings
  - `docs/design/onboarding/admin-console-keys.html` — B2 tenant settings (timezone, currency, billing — T1/T3 references)
  - `docs/design/onboarding/admin-console-audit.html` — Per-tenant audit log viewer (B2 scope, ADR-004 §2)
  - `docs/design/onboarding/README.md` update (inventory line)
- Out of scope / non-goals:
  - B1 platform admin (`b1.platform_admin`) bootstrap / admin console (covered by TKT-083, wireframes.md §6)
  - Cross-tenant audit access with dual-control ceremony (B1-only, ADR-004 §3)
  - Key management / OpenBao awareness (platform-level, B1)
  - Mobile variants (only desktop, matching wireframes.md style)

## Plan

1. Create `admin-console-onboard.html` (first admin/ops setup awareness)
2. Create `admin-console-dashboard.html` (overview: tenants, health)
3. Create `admin-console-keys.html` (key management awareness)
4. Create `admin-console-audit.html` (audit log viewer)
5. Update `docs/design/onboarding/README.md` with new inventory

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-09-15 | Four HTML mockups in docs/design/onboarding/ (not apps/web/) | Design mockups belong with existing onboarding artifacts; apps/web pages are production routes, not wireframes | Placing in apps/web/src/app (rejected: would imply production route, not design doc) |
| 2026-09-15 | Mockups reference B2 team invite (TKT-049) and tenant-level scope | Keeps UI aligned with actual B2 onboarding journey (T1–T4) per user clarification (B2, not B1) | Using B1 bootstrap references (rejected: user corrected scope to B2) |
| 2026-09-15 | B2 scope clearly separated from B1 (admin console, dual-control, OpenBao out of scope) | Avoids conflating B2 tenant admin (`b2.org_admin`) with B1 platform admin (`b1.platform_admin`) roles | Keeping B1 references in B2 mockups (rejected: incorrect scope) |
| 2026-09-15 | Use same CSS variable palette as existing onboarding files | Visual consistency across all onboarding mockups | New color scheme (rejected: breaks design-system continuity) |

## Acceptance criteria

- [x] Four HTML mockup files created with responsive layout (B2 scope: `b2.org_admin`, team invites T2, tenant settings T1/T3, per-tenant audit ADR-004 §2)
- [x] Each file references B2 onboarding context (TKT-049 team invite, T1 settings, ADR-004 §2 per-tenant audit) — not B1 bootstrap (corrected per user clarification)
- [x] `docs/design/onboarding/README.md` updated with new file inventory (`B2 Org Admin` rows)
- [x] Files verified for formatting and design-pattern alignment

## Verification

- `ls docs/design/onboarding/admin-console-*.html` → 4 files
- `grep -n "admin\|b1\|OpenBao\|audit" docs/design/onboarding/admin-console-*.html` → context references present
- `diff` style variables against `docs/design/onboarding/tenant-step1-org.html` → same palette
- `docs/design/onboarding/README.md` includes new file entries

## Risks / open questions

- Mobile admin console variants deferred (only desktop mockups per scope).
- Actual admin console routes (`/admin/*`) not yet implemented in `apps/web` — mockups are design-only.
