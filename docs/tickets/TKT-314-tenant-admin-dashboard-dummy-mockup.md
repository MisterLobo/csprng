<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant-admin dashboard — realistic dummy mockup (design-only)

- **Type:** docs
- **Priority:** P3
- **Tags:** design, frontend
- **Status:** open
- **Responsible agent:** ui-ux-design
- **Agents (lifecycle):** ui-ux-design (author/cutter); ui-ux-design (implementer); (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

Redesign the TKT-313 stub page `docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html` into a realistic-looking tenant-admin dashboard visual mockup — sidebar/topbar chrome in the mockup-family style, KPI cards, pure HTML/CSS/SVG charts, upcoming-bookings table, recent-activity list, status chips, progress bars, read-only system health — with zero functionality: no JS, no fetch, all controls inert, every invented value labeled mock data. No production code in `apps/` changes in this ticket.

## Background / context

- [TKT-313](TKT-313-tenant-admin-branding-stubs-mockups.md) created the dashboard page as a STUB with placeholder cards and an explicit no-invented-metrics rule (its Implementation details pin `—` / "no amount shown" placeholders). The user request of 2026-11-05 asks for the dashboard to *look* like an actual dashboard while staying a dummy. Because TKT-313's own stub rule and append-only ACs cannot be rewritten, the visual redesign is cut as a new ticket that supersedes the stub *presentation* by addition, leaving every TKT-313 AC and Decision-log row byte-untouched.
- Family style source: the TKT-311/312/313 pages share one inline-CSS palette (`--color-primary-600:#667eea`, `--color-primary-700:#764ba2`, gray ramp, badges, card, callout, footer) first seen in `docs/design/onboarding/admin-console-onboard.html`. This redesign reuses those tokens verbatim and adds only layout chrome (sidebar/topbar/grid) on top of them.
- Corpus grounding retained from TKT-313: dashboard earnings anonymized with exact figures on the payout page (`docs/design/wireframes.md`, earnings privacy rows); system health read-only with no tenant data accessed (wireframes system-health row); tenant-session perimeter `b2.org_admin` on the tenant origin, bootstrap credential never used (TKT-311 spec perimeter table).
- Frozen-path boundary: `docs/design/onboarding/` is fail-closed frozen by `scripts/gate-onboarding-frozen.mjs`; all writes stay under `docs/design/tenant-admin-onboard/`.

## Scope

- In scope:
  - Redesign `docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html` in place (same path, same family inline CSS tokens) into the dummy dashboard described in Goal: sidebar + topbar chrome, 4 KPI cards, 3 SVG charts (bar, area/line, donut), upcoming-bookings table, recent-activity list, progress bars, status chips, read-only system-health card.
  - Mock-data labeling: an HTML comment at the top of the page stating all values are invented mock data, plus a visible small "Mock data — dummy dashboard, no functionality" note and a top banner so nobody mistakes the page for a live surface.
  - Preserve on the page: design-only footer, Refs line (extended to cite TKT-314 alongside TKT-313), tenant-session perimeter callout, B2 org-admin badges, and the `STUB` marker TKT-313 AC6 greps for.
  - Spec updated by addition: `docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` gains a "Dummy dashboard extension (TKT-314)" section describing the visual and the mock-data rule.
  - This ticket file, its index row in `docs/tickets/README.md`, and one append-only Decision-log pointer row on TKT-313.
- Out of scope / non-goals:
  - No production code, route, component, or API change in `apps/`.
  - No JS, no `fetch`, no external assets, no real data wiring — every button/link inert (`href="#"` or `disabled`), inputs readonly/disabled.
  - No edit to any TKT-311/TKT-312/TKT-313 AC or existing Decision-log row; no edit to any other mockup page.
  - No real earnings amounts (earnings stay anonymized per wireframes); no invented compliance, pricing, or tenant facts beyond clearly-labeled sample rows.
- Scope boundary vs consumed interfaces: this ticket consumes the TKT-313 stub page and the TKT-311/312/313 inline-CSS family as read-only style grounding, and the wireframes anonymization/read-only rules as content constraints. It fixes no endpoint, field name, data source, or chart library; the build ticket owns any live dashboard. Invented sample values are presentation filler, never a contract.

## Implementation details

- Single file redesign: `docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html`, same path TKT-313 created, so TKT-313 AC2 (file existence) stays true.
- Chrome: a `.layout` flex row — fixed-width dark sidebar (brand mark, nav list with Dashboard active, user card carrying `b2.org_admin`) + main column with a topbar (readonly search input, disabled buttons). Both inherit the family `:root` tokens unchanged; no new color tokens.
- Content blocks in order: mock-data/dummy banner, page header with badges, 4 KPI cards, bar chart (bookings by day, inline SVG rects), area chart (weekly trend, inline SVG path), donut chart (booking status, inline SVG stroke-dasharray), upcoming-bookings table (5 mock rows with status chips), recent-activity list (5 mock rows), progress bars (onboarding/utilization), read-only system-health card, tenant-session perimeter callout, footer.
- Zero functionality, mechanically: zero `<script>` tags, zero `fetch(` occurrences, every `href` exactly `"#"`, every button `disabled`, every input `readonly` or `disabled`, no `http://`/`https://` external references, no external stylesheet/font/image.
- Mock-data rule on the page: HTML comment `<!-- MOCK DATA: ... -->` at the top of `<body>` (or `<head>`), a visible "Mock data" note near the KPIs, and earnings KPI shows an anonymized placeholder ("••• anonymized") rather than an invented amount.
- Preserved strings (kept verbatim so predecessor ACs stay green): `UI Mockup · Design-only · Not a production route`, `b2.org_admin`, `TKT-313`, `STUB`, the perimeter callout text, and the two B2 badges.
- Spec section: "Dummy dashboard extension (TKT-314, 2026-11-05)" appended at the end of the spec, by addition only, naming the redesign, the mock-data rule, and that the TKT-313 stub presentation is superseded as a *visual* while its perimeter/privacy rules stand.

## Plan

1. Cut this ticket from `docs/tickets/TEMPLATE.md`; verify TKT-314 is free (done: no TKT-314 file exists, 2026-11-05).
2. Redesign `tenant-admin-onboard-dashboard.html` per Implementation details; append the spec section.
3. Add the index row to `docs/tickets/README.md`; append the pointer Decision-log row to TKT-313 (append-only, existing rows untouched).
4. Verify: existence + grep-based AC bars run and pasted in `## Verification`; doc-integrity + ticket-uniqueness gates run; session stamp gates run before appending the session section.
5. Append the session section to `docs/sessions/2026-11-05.md`; commit atomically with explicit pathspec, `Refs: TKT-314`.
6. QA gate (owner: testing + QA agents + team lead): run the scoped AC bars plus the doc-integrity gate (`node scripts/gate-doc-integrity.mjs`); team lead grades the ticket's implementation-detail quality (house scale, B− floor) in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-05 | New ticket TKT-314 instead of rewriting TKT-313's stub ACs | TKT-313's Implementation details pin placeholder-only dashboard cards (no invented numbers) and its ACs are append-only; rewriting them would make TKT-313's own record false. A new ticket supersedes the presentation by addition, which is the repo's established extension pattern (TKT-312 → TKT-313). | Editing TKT-313's ACs in place (rejected: append-only rules forbid it); leaving the stub as-is (rejected: user explicitly requested a realistic-looking dummy dashboard) |
| 2026-11-05 | Invented sample values allowed, but only with triple labeling (HTML comment + visible Mock-data note + dummy banner) and earnings kept anonymized | A realistic dashboard needs numbers to be reviewable; the TKT-313 no-invented-metrics rule was a stub rule, not a corpus privacy rule. The corpus privacy rule that survives is anonymization of earnings (wireframes), so earnings show a placeholder amount while bookings/activity counts are labeled mock. Labeling in the source comment protects anyone copying the file; the visible note protects anyone viewing it. | Real-looking but unlabeled numbers (rejected: indistinguishable from live data — the exact misuse the dummy banner exists to prevent); keeping `—` placeholders everywhere (rejected: defeats the user's request for a realistic visual) |
| 2026-11-05 | Pure inline SVG/CSS charts, zero JS, zero external assets | The mockup family is single-file inline CSS with no dependencies; JS charts would introduce the first script in the family and imply interactivity the page must not have. SVG rects/paths/donut strokes are fully static and grep-verifiable. | A JS chart library (rejected: external dep + functionality in a dummy page); canvas (rejected: not grep-inspectable as markup) |
| 2026-11-05 | Sidebar/topbar chrome added on the family tokens, not a new design system | The task requires chrome "consistent with the mockup family"; the family has no sidebar yet, so the minimal consistent move is reusing its exact `:root` palette, badges, cards, and footer, adding only layout classes. | Inventing a new palette (rejected: breaks family consistency); leaving the centered-column shell (rejected: user asked for sidebar/topbar chrome) |
| 2026-11-05 | Preserved strings kept verbatim (`STUB`, `TKT-313`, footer, `b2.org_admin`) even though the stub presentation is superseded | TKT-313 AC3–AC6 grep for those strings; dropping them would turn a predecessor ticket red without touching it. Keeping them costs nothing — the page is still a stub in the "no functionality" sense, now a realistic-looking one. | Removing the STUB marker as "no longer a stub" (rejected: would break TKT-313 AC6 and the honest signal that the page is not live) |
| 2026-11-05 | Re-parented as child slice 4 of parent [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) (tenant-admin onboard mockup family) | User correction 2026-11-05: the family should have been one parent decomposed into page slices, not four top-level tickets. This ticket is slice 4 (dashboard dummy redesign, in place on the TKT-313 stub page). Re-parenting is by this appended row only — no existing row, AC box, or Status is changed; this ticket's own close bar is unchanged. | — (structural correction, no alternative action) |

## Acceptance criteria

- [ ] AC1 — Ticket structure: `test -f docs/tickets/TKT-314-tenant-admin-dashboard-dummy-mockup.md && grep -c "^<!-- Structure: docs/tickets/TEMPLATE.md" docs/tickets/TKT-314-tenant-admin-dashboard-dummy-mockup.md` prints `1` and `grep -c '\*\*Priority:\*\* P3' docs/tickets/TKT-314-tenant-admin-dashboard-dummy-mockup.md` prints `1`.
- [ ] AC2 — Dashboard chrome and widgets present: `grep -c "sidebar" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html` prints a number `>= 1`, `grep -c "topbar" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html` prints `>= 1`, `grep -c "<svg" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html` prints `>= 3`, and `grep -c "<table" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html` prints `>= 1`.
- [ ] AC3 — Zero functionality: `grep -ci "<script" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html` prints `0`, `grep -c "fetch(" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html` prints `0`, `grep -o 'href="[^"]*"' docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html | grep -vc 'href="#"'` prints `0`, and `grep -c "https\?://" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html` prints `0`.
- [ ] AC4 — Mock-data labeling: `grep -c "MOCK DATA" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html` prints `>= 1`, `grep -c "Mock data" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html` prints `>= 1`, and `grep -ci "dummy dashboard" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html` prints `>= 1`.
- [ ] AC5 — Predecessor strings preserved: `grep -l "UI Mockup · Design-only · Not a production route" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html | wc -l` prints `1`, `grep -l "b2.org_admin" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html | wc -l` prints `1`, `grep -l "TKT-313" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html | wc -l` prints `1`, `grep -l "STUB" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html | wc -l` prints `1`, and `grep -l "getBootstrapCredential" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html | wc -l` prints `0`.
- [ ] AC6 — Spec extension present: `grep -c "Dummy dashboard extension (TKT-314" docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` prints `1`.
- [ ] AC7 — No production code: this ticket's commit touches no path under `apps/`: `git show --name-only --format= HEAD | grep -c "^apps/" || true` prints `0` on the landing commit.
- [ ] AC8 — Index row present: `grep -c "TKT-314" docs/tickets/README.md` prints `1`.
- [ ] AC9 — TKT-313 pointer row appended by addition: `grep -c "TKT-314" docs/tickets/TKT-313-tenant-admin-branding-stubs-mockups.md` prints `>= 1` and TKT-313's AC boxes are unchanged (`grep -c "^- \[ \]" docs/tickets/TKT-313-tenant-admin-branding-stubs-mockups.md` prints `11`).
- [ ] AC10 — Doc-integrity gate green: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION 0` (HISTORICAL-DISCLOSED counts are reported, never rewritten).

## Verification

```bash
test -f docs/tickets/TKT-314-tenant-admin-dashboard-dummy-mockup.md && grep -c "Structure: docs/tickets/TEMPLATE.md" docs/tickets/TKT-314-tenant-admin-dashboard-dummy-mockup.md  → 1
grep -c "<svg" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html  → >= 3
grep -ci "<script" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html  → 0
grep -c "fetch(" docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html  → 0
grep -o 'href="[^"]*"' docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html | grep -vc 'href="#"'  → 0
node scripts/gate-doc-integrity.mjs --quiet  → exit 0, REGRESSION 0
node scripts/gate-ticket-uniqueness.mjs  → exit 0
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- The invented sample rows (bookings, activity) are presentation filler; if the build ticket later wires real data, none of these values should be treated as a contract or fixture.
- TKT-313's spec line describing the dashboard as "placeholder cards only, no numbers invented" now reads superseded-as-visual by this ticket's spec section; the TKT-313 text itself is not rewritten (append-only) and its close-out should cite this ticket's pointer row.
- Earnings remain anonymized by design; a build ticket that shows exact figures on the dashboard would contradict the wireframes privacy rule and needs its own justification.

## Files touched (TKT-314)

- `docs/tickets/TKT-314-tenant-admin-dashboard-dummy-mockup.md` — this ticket (created).
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html` — redesigned in place: sidebar/topbar chrome, KPI cards, 3 SVG charts, bookings table, activity list, progress bars, system health; zero JS/fetch, all controls inert, mock-data triple-labeled.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` — appended "Dummy dashboard extension (TKT-314)" section.
- `docs/tickets/TKT-313-tenant-admin-branding-stubs-mockups.md` — one appended Decision-log pointer row (append-only).
- `docs/tickets/README.md` — one index row for TKT-314.
- `docs/sessions/2026-11-05.md` — appended session section (append-only).
