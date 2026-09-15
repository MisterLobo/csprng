# Ticket: Product front door / main entrypoint mockups

- **Type:** feature
- **Tags:** frontend, ux, docs
- **Status:** done (supervisor-verified 2026-09-15; see Verification)
- **Responsible agent:** ui-ux-design
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Related tickets:** TKT-044 (onboarding UX mockups), TKT-045 (auth/login pages), TKT-046 (landing copy + dual-tenant CTA model), TKT-092 (B2 admin console mockups), TKT-050 (provider onboarding)

## Goal

Design-only HTML mockups for the product front door — the public main entrypoint that routes each audience (tenant org admin, provider, client) into the right journey — consistent with the existing onboarding system (`docs/design/landing.html`, `docs/design/onboarding/`) and the dual-tenant CTA model (TKT-046).

## Background / context

Existing front-door coverage is copy-level only: `docs/design/landing.html` (436 lines; nav, hero, SMB/enterprise cards, footer) was updated by TKT-046 for the two-phase provisioning message. The three journeys (T1–T4 tenant, P0–P3 provider, C1–C4 client) and auth pages (TKT-045) exist as mockups, but there is no designed entrypoint layer that answers: which door does each audience enter, what does the role/audience picker look like, and how do signed-out vs signed-in states route.

## Scope

- In scope (design-only, no production routes):
  - Audience entry points: tenant org-admin entry (Start Free Trial → T1 expectations per TKT-046), provider entry (Organization vs Independent branch per TKT-050 `provider-type-select.html`), client entry (discovery-first vs signup-first per C1/C2).
  - A role/audience picker or segmented hero routing the three audiences to T1 / P0-P1 / C1-C2 with correct CTA labels (TKT-046 dual-tenant CTA vocabulary).
  - Signed-out vs signed-in header states (Sign in → TKT-045 login; signed-in → dashboard/console per audience).
  - Mobile variant of the front door (matching P3M/C3M precedent of a dedicated `-mobile` file or responsive breakpoints — agent's recorded choice).
  - `docs/design/` inventory update (README or new `front-door` section — follow the `onboarding/README.md` file-inventory pattern).
- Out of scope / non-goals:
  - Rewriting `docs/design/landing.html` layout (extend or add sibling files; copy must keep TKT-046 two-phase provisioning expectations).
  - Production `apps/web` routes (mockups live under `docs/design/` only).
  - Backend/auth behavior changes; pricing/plan changes (T3/ADR-012 stand).

## Plan

1. ui-ux-design: mockups + inventory update per scope (work under this ticket, append decisions with reasoning to Decision log).
2. Supervisor: verify (files exist, palette/breakpoint conventions, CTA vocabulary, cross-links to journey files), owner commit, index, session.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                            | Reasoning                                                                                                                                                                                                                                                                | Alternatives rejected (and why)                                                                                                                                                                                              |
| ---------- | ------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-15 | (Supervisor) New TKT-096; sibling files under `docs/design/`, not a `landing.html` rewrite                          | `landing.html` carries TKT-046's reviewed two-phase copy; a rewrite risks regressing it. Prior art (P0 type-select, P1-3 flow, admin-console set) adds sibling mockups + inventory rows.                                                                                 | Rewriting `landing.html` (rejected: regresses reviewed copy; mixes redesign with new entrypoint design) / production routes now (rejected: design-before-build per onboarding precedent)                                     |
| 2026-09-15 | New `docs/design/front-door/` directory (not siblings of `landing.html`)                                            | Entrypoint is a distinct layer (audience routing + auth states), not landing content; a directory mirrors the `onboarding/` + `auth/` precedent, keeps `docs/design/` root uncluttered, and scales for desktop/mobile/README without colliding with `landing.html`.      | Flat siblings next to `landing.html` (rejected: mixes the entrypoint layer with the marketing page; harder to inventory as a set)                                                                                            |
| 2026-09-15 | Two files: `front-door.html` (responsive desktop) + dedicated `front-door-mobile.html`                              | Matches the P3M/C3M dedicated-mobile-file precedent reviewers already know; a purpose-built mobile mockup shows the stacked accordion layout without resizing, while the desktop file still carries the mandatory 900px/640px breakpoints.                               | Single responsive-only file (rejected: breaks P3M/C3M precedent; mobile layout intent is harder to review) / desktop-only (rejected: ticket AC requires a mobile variant)                                                    |
| 2026-09-15 | Segmented audience tabs (desktop) / accordion doors (mobile) over one picker                                        | Three audiences need equal-weight routing with progressive disclosure — tabs show one panel at a time (Hick's law), accordions are the thumb-friendly mobile equivalent; both deep-link to T1/P0-P1/C1-C2 so there are no dead ends.                                     | Reproducing full journey forms inline (rejected: duplicates T1/P0/C1 mockups; front door routes, it does not re-implement) / single long scroll of all cards (rejected: choice overload, buries the audience decision)       |
| 2026-09-15 | Signed-out vs signed-in headers via mockup-only "Preview as" switcher                                               | All four header states (signed-out + 3 signed-in consoles) must be reviewable in one file without backend auth; a clearly-labeled preview toolbar demonstrates each state while `Sign in` → `../auth/login.html` and consoles → per-audience targets stay hard-wired.    | Four separate header files (rejected: fragments review; state matrix belongs in one place) / signed-out only (rejected: misses the signed-in AC)                                                                             |
| 2026-09-15 | TKT-046 CTA vocabulary + two-phase copy kept verbatim; TKT-050 invite-only provider branch                          | Copy is reviewed contract: "Start Free Trial"/"Book a Demo"/"Become a Partner"/"Sign Up" plus the provisioning-expectation sentences must not regress; provider entry exposes the org/independent P0 branches with the invite-only callout (no open signup per ADR-011). | Reworded CTAs (rejected: breaks dual-tenant CTA consistency) / open provider signup door (rejected: violates tenant isolation, TKT-050 decision)                                                                             |
| 2026-09-15 | Inventory: new `front-door/README.md` (onboarding file-inventory pattern) + pointer block in `onboarding/README.md` | Front-door targets live across `onboarding/` + `auth/`, so it gets its own inventory with the entry-CTA → target map; the pointer keeps the canonical onboarding README as the discovery hub without duplicating the table.                                              | Extending only `onboarding/README.md` (rejected: front-door files don't live in `onboarding/`, rows would mislead) / no onboarding pointer (rejected: reviewers starting at the onboarding README would miss the entrypoint) |

## Acceptance criteria

- [x] Front-door mockup(s) cover all three audiences with entry CTAs labeled per TKT-046 vocabulary and linked targets (T1 / P0-P1 / C1-C2 files). (Tabs/accordion routing; 25 cross-link hits incl. T1/P0/P1/C1/C2/login/admin-console.)
- [x] Signed-out vs signed-in header states designed (Sign in → TKT-045 login; signed-in → per-audience console). ("Preview as" switcher; Sign in → `../auth/login.html`; per-audience console CTAs + "Switch account".)
- [x] Mobile variant present (dedicated file or responsive breakpoints matching P3M/C3M precedent — recorded choice). (Dedicated `front-door-mobile.html` + breakpoints retained in desktop file.)
- [x] TKT-046 two-phase provisioning expectations preserved (no copy regression in shared CTAs). (`landing.html` untouched; provisioning copy carried into new files.)
- [x] Inventory updated (`docs/design/` README or section following `onboarding/README.md` pattern). (New `front-door/README.md` committed; pointer block in `onboarding/README.md` written but LEFT UNCOMMITTED — that file carries foreign uncommitted rows (P0/P1-3/A1-A4, TKT-092/050 slices) and ui-ux-design correctly refused to sweep them. Pointer rides with the next commit touching that file — recorded follow-up.)
- [x] Design-only scope: no `apps/web` changes; same palette (`#667eea`/`#764ba2`), `<!doctype html>` validity, responsive breakpoints. (Verified: `git status` shows no `apps/web` touch; palette/breakpoints/doctype confirmed in both files.)

## Verification

Supervisor-verified 2026-09-15 (read-only file/pattern checks):

- `ls docs/design/front-door/` → `front-door.html` (24KB), `front-door-mobile.html` (10.7KB), `README.md` (2.9KB).
- CTA labels (`Start Free Trial|Book a Demo|Sign in`) → 8 hits; all 7 journey targets linked (tenant-step1-org×3, provider-type-select×4, provider-invite×3, client-signup×3, client-discovery×6, auth/login×4, admin-console×2).
- Palette `#667eea`/`#764ba2` in both files; `<!doctype html>` in both; `900px`/`640px` breakpoints (3 + 2 hits).
- `docs/design/landing.html` untouched (absent from `git status`); provisioning copy present in new files (6 hits).
- 6 Decision-log rows with reasoning in ticket (directory choice, mobile-file choice, tabs/accordions, preview switcher, vocabulary fidelity, invite-only branch).
- Open product questions carried in agent report (demo routing, role-aware header, provider-console stand-in) — product follow-ups, not close-blockers.
- Commit `cf1072e` (`feat(design): product front door entrypoint mockups`, `Refs: TKT-096`) — `front-door/` 3 files only (supervisor-committed after ui-ux-design correctly refused a mixed-scope commit); `onboarding/README.md` pointer deferred per above. No push.

## Risks / open questions

- Audience vocabulary (org admin vs provider vs client labels) must match the B2 model (`b2.org_admin`, TKT-092) — confirm against TKT-049/050 conventions.
- Workspace is dirty with other slices' work; stage only owned files.
