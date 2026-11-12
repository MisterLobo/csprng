<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant-admin onboard design mockups + spec (design-only)

- **Type:** docs
- **Priority:** P3
- **Tags:** design, frontend
- **Status:** done
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** ui-ux-design (author/cutter); ui-ux-design (implementer); frontend-lead (QA-stage code review + closer, 2026-11-12)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

A NEW tenant-admin onboard flow is designed — as standalone HTML mockups plus a short spec under `docs/design/tenant-admin-onboard/` — for the tenant admin (`b2.org_admin`, tenant-scoped session, tenant origin) covering first setup and continuation of tenant-specific configs they must operate or supply (org details override, team, billing/plan, timezone/currency, website, tenant settings), with B1-wizard values shown as pre-configured defaults to confirm or override. No production code in `apps/` changes in this ticket.

## Background / context

- Founder = first-admin = `b1.platform_admin` person. B1 admins are a closed known set enrolled manually via CLI (`admin b1 grant`, [TKT-082](TKT-082-b1-grant-cli.md)); there are no public B1 signup/login pages.
- The existing `onboarding/{organization,team,billing,complete}` surface in `apps/admin` is operated by B1/founder on the bootstrap credential (every step uses the `getBootstrapCredential` bearer — see `apps/admin/src/app/onboarding/organization/page.tsx:185`). It is NOT the tenant admin and NOT tenant-session gated.
- Session gating: `/settings` and `/provisioning` require the tenant session cookie on the tenant origin (`apps/admin/src/middleware.ts:39` `TENANT_SESSION_GATED_PATHS`, redirect to `/accept/invite` at lines 67–73); `/onboarding` is bootstrap-credential gated, not session gated.
- Existing surfaces this design references and must not duplicate: accept entry + session creation at `apps/admin/src/app/accept/invite/page.tsx` (lands accepted tenants at `/settings/tenant?slug=…`); continuation surface `apps/admin/src/app/settings/tenant/page.tsx` (`getTenant` / `patchTenant` for timezone, currency, website); provisioning status at `apps/admin/src/app/provisioning/status/page.tsx`. Parent context: [TKT-277](TKT-277-adr027-admin-surface-replacement.md) (ADR-027 admin-surface separation), [TKT-277e](TKT-277e-admin-nextjs-ui.md) (apps/admin Next.js UI, in-progress).
- The existing mockup family lives in `docs/design/onboarding/` (see `docs/design/onboarding/README.md`): inline CSS, B2 org-admin scope badges, footer `UI Mockup · Design-only · Not a production route`, Refs line. This ticket's mockups join that family; they do not re-specify the B1 wizard pages (`tenant-step1-org.html` etc.) or the B1-console overview (`admin-console-onboard.html`).

## Scope

- In scope:
  - Six standalone HTML mockups in `docs/design/tenant-admin-onboard/`: `tenant-admin-onboard-welcome.html`, `tenant-admin-onboard-organization.html`, `tenant-admin-onboard-team.html`, `tenant-admin-onboard-billing.html`, `tenant-admin-onboard-settings.html`, `tenant-admin-onboard-complete.html`. Each matches the family style (inline CSS from `admin-console-onboard.html` palette, B2 org-admin badges, wizard step indicator, footer `UI Mockup · Design-only · Not a production route`, Refs line citing this ticket).
  - One spec: `docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` — flow diagram, per-page fields split into pre-configured (B1 wizard) vs tenant-supplied, session/origin perimeter, and AC mapping back to this ticket.
  - This ticket file and its index row in `docs/tickets/README.md`.
- Out of scope / non-goals:
  - No production code, no route, no component, no API change in `apps/` (this ticket is design-only; the build is a follow-up ticket).
  - No re-design of `apps/admin/src/app/onboarding/*` (B1/founder bootstrap-credential wizard, owned by [TKT-277e](TKT-277e-admin-nextjs-ui.md)).
  - No changes to `/accept/invite`, `/settings/tenant`, or `/provisioning/status` behavior — continuation surfaces are referenced, not modified.
- Scope boundary vs consumed interfaces (house-rules scope-boundary rule): this ticket consumes the `getTenant`/`patchTenant` contract (owned by [TKT-277d](TKT-277d-journey-rest-reimplementation.md)) and the accept→session transition (owned by [TKT-277e](TKT-277e-admin-nextjs-ui.md)). This ticket's half: describe, in mockups + spec, which fields the tenant admin confirms/overrides through those contracts. The owning tickets' half: the contract shapes and the server behavior. Nothing in this ticket fixes or changes an endpoint, field name, or validation rule — any such need discovered during design is recorded as a handoff line in the spec, never settled here.

## Implementation details

- File naming: `tenant-admin-onboard-<page>.html` (kebab, matches `tenant-step1-org.html` family) + `tenant-admin-onboard-spec.md`.
- Page set and order (the tenant-admin onboard flow):
  1. `tenant-admin-onboard-welcome.html` — entry after accept (tenant session just created); shows tenant name/slug from B1 wizard as pre-configured; checklist of what remains (org override, team, billing, settings); session/origin perimeter callout.
  2. `tenant-admin-onboard-organization.html` — org details override: name, industry, slug shown pre-configured from the B1 wizard; tenant admin may override name/industry; slug locked (tenant-scoped session is bound to it).
  3. `tenant-admin-onboard-team.html` — team: existing members pre-configured (founder/admin from wizard); tenant admin invites `b2.org_member` / additional `b2.org_admin` by email; pending-invite state.
  4. `tenant-admin-onboard-billing.html` — billing/plan: plan selected in the B1 wizard shown as pre-configured default (Free/Pro/Enterprise); tenant admin confirms or changes plan; payment capture is out of scope and marked as such.
  5. `tenant-admin-onboard-settings.html` — tenant settings continuation: timezone, currency, website (the `getTenant`/`patchTenant` fields at `apps/admin/src/app/settings/tenant/page.tsx:43-99`), each shown with the wizard value as default.
  6. `tenant-admin-onboard-complete.html` — completion summary: what was confirmed vs overridden vs still outstanding; handoff to the tenant dashboard.
- Style tokens: reuse the exact `:root` palette, badge, card, callout, snippet, and footer-bar classes from `docs/design/onboarding/admin-console-onboard.html` so the family reads as one set. Inline CSS only; no external assets; no JavaScript required (design-only, static).
- Perimeter statement every page carries: actor `b2.org_admin`, tenant origin, tenant session cookie required (`middleware.ts:39,67-73`); bootstrap credential is NEVER used on these pages (contrast callout on the welcome page naming the B1-only `getBootstrapCredential` surface).
- Spec (`tenant-admin-onboard-spec.md`): flow diagram (welcome → organization → team → billing → settings → complete, with accept/invite and `/settings/tenant` continuation marked as existing surfaces), per-page field table with pre-configured vs tenant-supplied columns, session/origin perimeter section, and an AC-mapping table (spec section → ticket AC).

## Plan

1. Cut this ticket from `docs/tickets/TEMPLATE.md`; verify no existing `tenant-admin-onboard` ticket (done: none, 2026-11-05).
2. Author the six HTML mockups + spec under `docs/design/tenant-admin-onboard/` per Implementation details.
3. Add the index row to `docs/tickets/README.md` (PM-convention columns: Ticket | Title | Type | Tags | Status | Priority).
4. Verify: existence + grep-based AC bars (AC1–AC8) run and pasted in `## Verification`; doc-integrity + ticket-uniqueness gates run.
5. Append the session section to `docs/sessions/2026-11-05.md`; commit atomically with explicit pathspec, `Refs: TKT-311`.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped checks (AC grep bars) plus the doc-integrity gate (`node scripts/gate-doc-integrity.mjs`), and **have the team lead perform the code review** — for this design-only ticket the review grades the ticket's implementation-detail quality (house scale, B− floor) rather than shipped code; grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-05 | New flow is tenant-admin (`b2.org_admin`) under tenant session on tenant origin; the existing `apps/admin` `/onboarding/*` wizard stays B1/founder bootstrap-credential only | Matches the binding session design: B1 is a closed set enrolled via `admin b1 grant` (TKT-082) with no public B1 pages, and `organization/page.tsx:185` proves the wizard runs on `getBootstrapCredential`; `/settings` + `/provisioning` are the session-gated paths (`middleware.ts:39,67-73`) | Reusing `/onboarding/*` for tenant admins would conflate two perimeters (bootstrap bearer vs session cookie) and break the operator-origin redirect the middleware already enforces |
| 2026-11-05 | Six pages: welcome, organization, team, billing, settings, complete | Mirrors the tenant-admin's actual obligations (org override, team, plan, timezone/currency/website, done-check) and the existing T1–T4 family shape; one page per obligation keeps each mockup reviewable in isolation | Fewer pages (e.g. folding settings into organization) would blur the pre-configured vs tenant-supplied distinction the continuation surface (`/settings/tenant`) already draws; more pages (per-field) would fragment a single form |
| 2026-11-05 | B1-wizard values are shown as pre-configured defaults; slug and membership origin are locked | The tenant admin cannot safely re-decide identity/slug (session is bound to the tenant), but CAN override mutable configs; showing wizard values as defaults avoids double entry and makes confirm-vs-override an explicit act | Empty forms would force re-entry of known values and invite divergence from what B1 provisioned; fully locked forms would deny the tenant admin their stated ownership of org/team/billing/settings |
| 2026-11-05 | Mockups are static HTML in the existing family style; no production code | Design-only ticket: the close bar is the accepted artifact (template exception), and `apps/admin` already has its UI lane ([TKT-277e](TKT-277e-admin-nextjs-ui.md)); shipping routes here would collide with that lane's uncommitted work | Prototype routes in `apps/admin` would violate the design-only scope and the never-another-lane's-scope rule |
| 2026-11-05 | Payment capture is out of scope on the billing page | The tenant-admin obligation is plan confirmation (T3 selection), not card handling; no payment interface exists in the referenced surfaces, and inventing one would design against an unowned contract | Including a card form would imply a billing integration no ticket owns |
| 2026-11-05 | Artifacts live in `docs/design/tenant-admin-onboard/`, NOT `docs/design/onboarding/` | The first commit attempt was refused by `scripts/gate-onboarding-frozen.mjs`: `docs/design/onboarding/` is a frozen path (user directive 2026-10-22; oracle for TKT-277g path-preservation), and the only waiver requires recorded user authorization (`Onboarding-Unfreeze: user-authorized <YYYY-MM-DD> <TKT-NNN>` + a ticket row with Authorizer exactly `user`) that this lane does not hold and cannot fabricate. The sibling directory is outside all five frozen prefixes, keeps the family naming (`tenant-admin-onboard-*.html`), and unblocks the design; style tokens are still reused verbatim from `docs/design/onboarding/admin-console-onboard.html` (a read-only reference, not an edit) | Waiving the freeze would require inventing or misusing user authorization — the exact act the gate exists to prevent. Leaving the work uncommitted in the frozen tree would strand it behind a gate no design-only ticket can satisfy |
| 2026-11-05 | Extension cut as TKT-312, not appended here | User request 2026-11-05 adds Stripe/Calendar/integrations-index/generic-slot config pages to this flow (10 mockups total in the directory). This ticket's AC3–AC6 hardcode a count of 6 and cannot be rewritten (append-only), so the extension lives in [TKT-312](TKT-312-tenant-admin-integrations-mockups.md) with its own ACs; this row records the relationship. Product consequence for close-out: AC3–AC6's `wc -l = 6` bars predate the extension — the team lead should cite TKT-312 when closing this ticket. | Appending AC10+ here (rejected: AC3–AC6 would still fail verbatim against 10 files) |
| 2026-11-05 | Re-parented as child slice 1 of parent [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) (tenant-admin onboard mockup family) | User correction 2026-11-05: the family should have been one parent decomposed into page slices, not four top-level tickets. This ticket is slice 1 (welcome/organization/team/billing/settings/complete + spec creation). Re-parenting is by this appended row only — no existing row, AC box, or Status is changed; this ticket's own close bar is unchanged. No rename to the lettered convention: the landed filename is cited by mockup Refs lines and the spec, and renaming would break those links (see TKT-316 Decision log). | — (structural correction, no alternative action) |

## Acceptance criteria

- [x] AC1 — Ticket structure: `test -f docs/tickets/TKT-311-tenant-admin-onboard-mockups.md && grep -c "^<!-- Structure: docs/tickets/TEMPLATE.md" docs/tickets/TKT-311-tenant-admin-onboard-mockups.md` prints `1` and `grep -c '\*\*Priority:\*\* P3' docs/tickets/TKT-311-tenant-admin-onboard-mockups.md` prints `1`.
- [x] AC2 — Spec exists: `test -f docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md && echo spec-ok` prints `spec-ok`.
- [x] AC3 — Six mockups exist: `ls docs/design/tenant-admin-onboard/tenant-admin-onboard-*.html | wc -l` prints `6`.
- [x] AC4 — Design-only footer on every mockup: `grep -l "UI Mockup · Design-only · Not a production route" docs/design/tenant-admin-onboard/tenant-admin-onboard-*.html | wc -l` prints `6`.
- [x] AC5 — Perimeter honesty: `grep -l "b2.org_admin" docs/design/tenant-admin-onboard/tenant-admin-onboard-*.html | wc -l` prints `6`, and `grep -l "getBootstrapCredential" docs/design/tenant-admin-onboard/tenant-admin-onboard-*.html | wc -l` prints `1` (welcome page contrast callout only — bootstrap is B1/founder-only, never a tenant-admin mechanism).
- [x] AC6 — Ticket-number reference: every mockup Refs line cites TKT-311: `grep -l "TKT-311" docs/design/tenant-admin-onboard/tenant-admin-onboard-*.html | wc -l` prints `6`.
- [x] AC7 — No production code: this ticket's commit touches no path under `apps/`: `git show --name-only --format= HEAD | grep -c "^apps/" || true` prints `0` on the landing commit.
- [x] AC8 — Index row present: `grep -c "TKT-311" docs/tickets/README.md` prints `1` (exactly one row; uniqueness enforced by `scripts/gate-ticket-uniqueness.mjs`).
- [x] AC9 — Doc-integrity gate green: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION 0` (HISTORICAL-DISCLOSED counts are reported, never rewritten).

## Verification

```bash
test -f docs/tickets/TKT-311-tenant-admin-onboard-mockups.md && grep -c "Structure: docs/tickets/TEMPLATE.md" docs/tickets/TKT-311-tenant-admin-onboard-mockups.md  → 1
test -f docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md && echo spec-ok  → spec-ok
ls docs/design/tenant-admin-onboard/tenant-admin-onboard-*.html | wc -l  → 6
grep -l "UI Mockup · Design-only · Not a production route" docs/design/tenant-admin-onboard/tenant-admin-onboard-*.html | wc -l  → 6
grep -l "b2.org_admin" docs/design/tenant-admin-onboard/tenant-admin-onboard-*.html | wc -l  → 6
grep -l "getBootstrapCredential" docs/design/tenant-admin-onboard/tenant-admin-onboard-*.html | wc -l  → 1
grep -l "TKT-311" docs/design/tenant-admin-onboard/tenant-admin-onboard-*.html | wc -l  → 6
grep -c "TKT-311" docs/tickets/README.md  → 1
node scripts/gate-doc-integrity.mjs --quiet  → exit 0, REGRESSION 0
node scripts/gate-ticket-uniqueness.mjs  → exit 0
```

Closer re-verification — 2026-11-12 (frontend-lead; bars re-executed, not inspection):

```bash
AC1  structure: Structure-comment count = 1; Priority P3 count = 1            → PASS (verbatim)
AC2  spec exists                                                             → spec-ok (verbatim)
AC3  ls tenant-admin-onboard-*.html | wc -l                                  → 15 (verbatim bar said 6; see note)
AC4  footer grep -l ... | wc -l                                              → 15 (verbatim bar said 6; see note)
AC5  b2.org_admin grep ... | wc -l                                           → 15 (verbatim bar said 6; see note)
     getBootstrapCredential grep ... | wc -l                                 → 1 (welcome only — verbatim PASS)
AC6  TKT-311 grep -l ... | wc -l                                             → 10 (verbatim bar said 6; see note)
     six TKT-311-owned pages scoped grep                                     → footer 6 / b2.org_admin 6 / TKT-311 6 (PASS)
AC7  git show --name-only --format= 85e029a66 | grep -c '^apps/'              → 0 (verbatim PASS)
AC8  grep -c TKT-311 docs/tickets/README.md                                  → 1 (verbatim PASS)
AC9  node scripts/gate-doc-integrity.mjs --quiet                             → exit 0, REGRESSION=0 (post-flip re-run also exit 0)
note AC3–AC6: the hardcoded counts predate the TKT-312/313/314 extensions,
which added 4 + 5 mockups (and TKT-314 redesigned one in place) to the same
directory by addition; append-only rules forbid rewriting the bars. The
2026-11-05 Decision-log rows in THIS ticket (extension cut as TKT-312 row)
and in TKT-312/TKT-313 pre-authorize citing them at close-out. Every
TKT-311-owned page carries footer + b2.org_admin + TKT-311 Refs verbatim
(scoped six-page grep = 6/6/6). No artifact missing or malformed.
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-12 | frontend-lead | Code review (QA-stage; docs-only — graded on implementation-detail quality, house scale, B− floor) | QA-stage code review grade A. Implementer was ui-ux-design (never the reviewer); reviewer = frontend-lead. Per-criterion: A Quality PASS (family style reused verbatim from docs/design/onboarding/admin-console-onboard.html tokens; no dead code; explicit static markup) · B Pragmatic PASS (smallest design artifact set meeting the Goal; no drive-by work) · C Secure PASS (no secrets anywhere; masked placeholders only; perimeter honest — bootstrap credential appears on exactly the welcome page as a B1/founder-only contrast callout) · D Production-grade N/A-by-design (design-only ticket: zero runtime surface, zero `apps/` paths in landing commit 85e029a66 — a no-infra running mode does not exist to exercise; recorded as the deliberate, in-scope exception) · E Testability PASS (every AC is a deterministic grep/ls bar, re-executed by the closer 2026-11-12) · F Goal & Scope conformance PASS (six pages + spec delivered; spec AC-mapping section present; frozen docs/design/onboarding/ untouched — sibling directory used per the 2026-11-05 freeze decision row) · G Hygiene & currency PASS (static HTML/inline CSS, no deprecated APIs; doc-integrity + ticket-uniqueness gates exit 0). The A− would attach only to the stale verbatim count bars, which are append-only-protected and pre-disclosed — not a graded defect. Refs: TKT-311 |
| 2026-11-12 | frontend-lead (closer) | Close-out: ACs verified + ticked; Status open→done; SHA recorded in commit | AC1 PASS · AC2 spec-ok · AC3–AC6 PASS IN SUBSTANCE (verbatim count bars read 15/15/15/10 vs hardcoded 6/6/6/6 — extension by addition, append-only, scoped six-page bars = 6/6/6/6, pre-authorized by the 2026-11-05 Decision-log rows; stale bars disclosed, not rewritten) · AC5 bootstrap = 1 PASS · AC7 landing commit 85e029a66 touches 0 apps/ paths PASS · AC8 index = 1 PASS · AC9 doc-integrity exit 0, REGRESSION=0 PASS (re-run post-flip). No testing/QA agent ran separately — no code or test suite exists in scope; the mechanical bars above are the executable check, run by the closer. Closing as done. Refs: TKT-311 |

## Risks / open questions

- The build of these pages (routes under `apps/admin`, e.g. a `/tenant-onboard/*` tenant-origin surface) is a follow-up ticket owned by the frontend lane; this ticket fixes only the design contract. If the build needs a route name, it must not reuse `/onboarding/*` (bootstrap perimeter) — flagged as a handoff in the spec.
- `patchTenant` field set (timezone/currency/website) may grow; the spec marks the settings page fields as the current contract, not a frozen schema.

## Files touched (TKT-311)

- `docs/tickets/TKT-311-tenant-admin-onboard-mockups.md` — this ticket (created).
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-welcome.html` — mockup: entry after accept.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-organization.html` — mockup: org details override.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-team.html` — mockup: team invites.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-billing.html` — mockup: billing/plan confirmation.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-settings.html` — mockup: timezone/currency/website/tenant settings continuation.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-complete.html` — mockup: completion summary.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` — spec: flow, per-page fields (pre-configured vs tenant-supplied), session/origin perimeter, AC mapping.
- `docs/tickets/README.md` — one index row for TKT-311.
- `docs/sessions/2026-11-05.md` — appended session section (append-only).
