<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant-admin onboard — Slice D consent stub + dashboard shell build

- **Type:** feature
- **Priority:** P5
- **Tags:** frontend
- **Status:** open
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) frontend-dev (implementer); (pending) frontend-testing (testing); (pending) frontend-qa (QA); (pending) frontend-lead (closer)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

The consent stub page and the dashboard page shell exist in `apps/admin` on the tenant origin: consent receipts are a disabled stub (revocation is ADR-001-owned, not designed here), and the dashboard is the dummy visual rebuilt as a real page shell with static mock data clearly labeled — no invented metrics presented as real, no backend fetch.

## Background / context

- Parent: [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) (family governor; this ticket is build Slice D, a child of TKT-316). Mockup slice sources: [TKT-313](TKT-313-tenant-admin-branding-stubs-mockups.md) (consent stub + dashboard stub origin) and [TKT-314](TKT-314-tenant-admin-dashboard-dummy-mockup.md) (dummy dashboard redesign: dark sidebar + topbar, 4 KPI cards, 3 pure-SVG charts, upcoming-bookings table, activity list, progress bars, read-only system-health card; zero functionality, mock data labeled three ways), plus the spec's Dummy dashboard extension in [tenant-admin-onboard-spec.md](../design/tenant-admin-onboard/tenant-admin-onboard-spec.md).
- Verified at cut time: no consent, receipt, dashboard, bookings-summary, or earnings endpoint exists in the frozen tenant-journey client; the spec fixes no data source, endpoint, or chart contract for the dashboard, and consent/revocation behaviour belongs to ADR-001.
- Perimeter: same as Slices A–C — `b2.org_admin`, tenant session, tenant origin, under the `/tenant-onboard` gate (TKT-316a owns the gate). Earnings anonymization (placeholder amount; exact figures on payout page) and read-only system health are inherited rules.

## Scope

- In scope:
  - Two routes under `apps/admin/src/app/tenant-onboard/`: `consent` and `dashboard` (each `page.tsx`, client components, `wizard-ui` classes where applicable).
  - Consent receipt list (static stub entries), grant/revoke buttons in disabled state, per-artifact scope display.
  - Dashboard shell reproducing the TKT-314 dummy visual as a real page: sidebar + topbar chrome, 4 KPI cards, 3 pure-SVG charts (bookings-by-day bars, weekly-trend area, booking-status donut), upcoming-bookings table with status chips, recent-activity list, progress bars, read-only system-health card — every value static mock data, labeled.
- Out of scope / non-goals:
  - Any consent grant/revoke behaviour, receipt persistence, or ADR-001 revocation handling.
  - Any dashboard data source, endpoint, chart library, or live metric (no fetch in this slice).
  - Earnings figures beyond an anonymized placeholder; any tenant data access by the health card.
  - Branding/certifications/directory (Slice C), integrations (Slice B), core pages (Slice A).

### Per-interface boundary table

| Interface | This slice's half | Owner of the other half |
| --------- | ----------------- | ----------------------- |
| Tenant session gate (`/tenant-onboard`) | Pages render beneath the gate; no gate logic owned here | TKT-316a (Slice A) |
| Frozen tenant-journey client | Not used: no consent/dashboard field exists in the client; no read/write attempted | TKT-277d contract (frozen) |
| Consent/revocation backend | Not built: static receipt entries, buttons disabled, stub notice | ADR-001 consent/revocation ticket (future) |
| Dashboard metrics backend | Not built: all values are static constants in the page, labeled mock | Future dashboard data ticket (source/endpoint undecided per spec) |
| Chart rendering | Pure inline SVG (bars/area/donut) computed from the static constants in-component; no chart library | Future data ticket owns any live chart contract |
| System health | Static read-only card (status text only, no probe, no fetch) | Platform health surface (existing, not consumed here) |
| Earnings display | Anonymized placeholder ("•••" / "See payout page"), never a number | Payout page (existing wireframes rule) |

## Implementation details

- Routes: `apps/admin/src/app/tenant-onboard/consent/page.tsx`, `apps/admin/src/app/tenant-onboard/dashboard/page.tsx`. Client components; `fetch(` count in added files = 0; no chart dependency added to `package.json`.
- Consent: static receipt array (3 entries: artifact, scope, status, timestamp text) rendered as a table/list; grant and revoke buttons rendered `disabled` with a stub notice naming this ticket and ADR-001; per-artifact scope text from the TKT-313 mockup.
- Dashboard (committed layout, mirroring TKT-314): dark sidebar (nav items as non-link text or `href="#"`), topbar, banner at the top reading "Dummy dashboard — no functionality · Mock data" (visible label 1), an HTML comment in the page source reading `MOCK DATA` (label 2), and a "Mock data" note adjacent to the KPI cards (label 3) — the same three-way labeling as the mockup. KPI cards (4) with static values from a single `MOCK` constants object at the top of the file; charts (3) as inline SVG derived from those constants only; upcoming-bookings table (static rows, status chips), recent-activity list (static), progress bars (static widths), system-health card (static read-only text), earnings card showing the anonymized placeholder and a "See payout page" note. Every interactive element is `disabled`, `readonly`, or `href="#"`.
- No invented metrics rule (committed): no value on this page may be described as real, current, or derived from tenant data; the constants object is named `MOCK_DATA` and every label above is present.

## Plan

1. Build the consent stub page (static receipts, disabled buttons, stub notice).
2. Build the dashboard shell per the committed layout (static `MOCK_DATA`, inline SVG charts, three-way labeling, anonymized earnings, read-only health).
3. Add Jest specs under `apps/admin/src/app/tenant-onboard/` covering: disabled grant/revoke, stub notice, mock-data banner + note, `MOCK_DATA` labeling, anonymized earnings (no digit amounts), zero fetch, all buttons disabled/`href="#"`.
4. QA gate (owner: testing + QA agents + team lead): run the scoped suite with coverage (`cd apps/admin && npx jest --runInBand --coverage`), static analysis (`npx tsc --noEmit` from `apps/admin`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-05 | Dashboard visual built as a real page shell with static `MOCK_DATA`, three-way labeled | The user direction for this slice is to build the dummy visual as the real shell now, with data wiring as a later ticket; the TKT-314 mockup already proves the three-way labeling prevents the page being mistaken for live, and the spec fixes no data contract yet. | Leaving the dashboard as an HTML mockup only (rejected: the slice's purpose is the production shell; a shell with labeled static data is strictly closer to live than a mockup file). |
| 2026-11-05 | No metrics presented as real; earnings anonymized placeholder | The wireframes earnings-privacy rule and the spec's "no numbers invented" rule for the stub origin; the dummy visual's sample values are mock by construction, so the page must say so at the banner, the source comment, and the KPI note. | Plausible-looking numbers without labels (rejected: indistinguishable-from-real on a tenant surface; the exact failure TKT-314's labeling exists to prevent). |
| 2026-11-05 | Consent buttons disabled with an ADR-001 stub notice | Multi-party consent/revocation is deferred to ADR-001 (spec + tenancy-data §8); an enabled grant/revoke without that design would be a compliance surface with no semantics. | Enabled buttons with local state toggle (rejected: a toggle that does nothing legally is worse than a disabled button that says why). |
| 2026-11-05 | Inline SVG charts, no chart library | The mockup's charts are pure SVG with zero functionality; adding a chart dependency for static data would be speculative generality and a new supply-chain surface. | Installing a chart library (rejected: no live data contract exists to justify it; the future data ticket owns that choice). |

## Acceptance criteria

- [ ] AC1 — Routes exist: `test -f apps/admin/src/app/tenant-onboard/consent/page.tsx && test -f apps/admin/src/app/tenant-onboard/dashboard/page.tsx && echo routes-ok` prints `routes-ok`.
- [ ] AC2 — Zero network calls: `grep -rn "fetch(" apps/admin/src/app/tenant-onboard/consent/page.tsx apps/admin/src/app/tenant-onboard/dashboard/page.tsx | wc -l` prints `0`.
- [ ] AC3 — Consent stub: `grep -c "disabled" apps/admin/src/app/tenant-onboard/consent/page.tsx` prints `>= 2`, `grep -c "ADR-001" apps/admin/src/app/tenant-onboard/consent/page.tsx` prints `>= 1`, and `grep -rn "onClick" apps/admin/src/app/tenant-onboard/consent/page.tsx | grep -v "disabled" | wc -l` prints `0`.
- [ ] AC4 — Dashboard three-way labeling: `grep -c "Dummy dashboard" apps/admin/src/app/tenant-onboard/dashboard/page.tsx` prints `>= 1`, `grep -c "MOCK DATA" apps/admin/src/app/tenant-onboard/dashboard/page.tsx` prints `>= 1`, `grep -c "Mock data" apps/admin/src/app/tenant-onboard/dashboard/page.tsx` prints `>= 1`, `grep -c "MOCK_DATA" apps/admin/src/app/tenant-onboard/dashboard/page.tsx` prints `>= 1`.
- [ ] AC5 — Dashboard structure: `grep -c "<svg" apps/admin/src/app/tenant-onboard/dashboard/page.tsx` prints `>= 3` and `grep -c 'href="#"' apps/admin/src/app/tenant-onboard/dashboard/page.tsx` prints `>= 1`.
- [ ] AC6 — Earnings anonymized: `grep -c "payout" apps/admin/src/app/tenant-onboard/dashboard/page.tsx` prints `>= 1` and `grep -rni "earnings.*\$[0-9]\|\\$[0-9][0-9,]*" apps/admin/src/app/tenant-onboard/dashboard/page.tsx | wc -l` prints `0`.
- [ ] AC7 — No chart dependency: `grep -c "chart" apps/admin/package.json` prints `0`.
- [ ] AC8 — Scoped tests green: `(cd apps/admin && npx jest --runInBand src/app/tenant-onboard/consent src/app/tenant-onboard/dashboard)` exits `0`.
- [ ] AC9 — Typecheck green: `(cd apps/admin && npx tsc --noEmit)` exits `0`.
- [ ] AC10 — Doc-integrity gate green: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION 0`.

## Verification

```bash
test -f apps/admin/src/app/tenant-onboard/dashboard/page.tsx && echo routes-ok  → routes-ok
grep -rn "fetch(" apps/admin/src/app/tenant-onboard/consent/page.tsx apps/admin/src/app/tenant-onboard/dashboard/page.tsx | wc -l  → 0
grep -c "Dummy dashboard" apps/admin/src/app/tenant-onboard/dashboard/page.tsx  → >= 1
grep -c "MOCK_DATA" apps/admin/src/app/tenant-onboard/dashboard/page.tsx  → >= 1
grep -c "<svg" apps/admin/src/app/tenant-onboard/dashboard/page.tsx  → >= 3
(cd apps/admin && npx jest --runInBand src/app/tenant-onboard/consent src/app/tenant-onboard/dashboard)  → exit 0
(cd apps/admin && npx tsc --noEmit)  → exit 0
node scripts/gate-doc-integrity.mjs --quiet  → exit 0, REGRESSION 0
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- A labeled mock dashboard can still be screenshotted out of context; the banner text names TKT-316d so any screenshot is traceable, but the future data ticket should also consider removing the banner only when real data lands.
- Consent receipts shown statically could imply receipts exist; the stub notice and disabled buttons must stay until the ADR-001 ticket lands.

## Files touched (TKT-316d)

- `docs/tickets/TKT-316d-tenant-admin-consent-dashboard-build.md` — this ticket (created, docs-only cut; no `apps/` paths in this commit).
