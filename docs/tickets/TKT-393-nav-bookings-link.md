<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-393 — Nav "Booking" link points to the unified /bookings page

- **Type:** patch
- **Priority:** P3
- **Tags:** frontend
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) frontend-dev; (pending) QA/closer
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-23.md`

<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

## Goal

Replace the navbar's `/booking` link with `/bookings` so it opens the unified bookings list (TKT-307/307b) for all C-side actors, not the singular C3 create page. Label "Booking" → "Bookings".

## Requirements

- **R1 — Link target.** Both `PUBLIC_LINKS` and `AUTHENTICATED_LINKS` in `apps/web/src/components/NavMenu.tsx` use `{ href: '/bookings', label: 'Bookings' }`.
- **R2 — Spec updated.** `NavMenu.spec.tsx` asserts the new label and, for both public and authenticated navs, that the Bookings link's `href` is `/bookings` (not `/booking`).
- **R3 — No other nav change.** Keep all other links, auth actions, theme toggle, mobile menu, and the dev-only loop-debug entry byte-identical.

## Decision log (reasoning required)

| Date | Decision | Reasoning |
|---|---|---|
| 2026-11-23 | Cut as a narrow nav patch; do not touch the /booking page itself | The unified /bookings page (TKT-307b) is the C-side list; the nav should lead there. The C3 create page remains reachable from within the flow. |

## Scope

- In scope: `apps/web/src/components/NavMenu.tsx` (two link entries) and its spec.
- Out of scope: `/booking` page, backend, other apps' nav, auth logic.

## Implementation details

Two one-line edits in `NavMenu.tsx`: `PUBLIC_LINKS` `:19` and `AUTHENTICATED_LINKS` `:29` — `{ href: '/booking', label: 'Booking' }` → `{ href: '/bookings', label: 'Bookings' }`. Add spec assertions on the `href` of the "Bookings" link in both nav states; update label expectations from "Booking" to "Bookings".

## Verification

Implementer fills: `cd apps/web && npx jest src/components/NavMenu.spec.tsx --runTestsByPath --passWithNoTests=false` exit 0; `npx tsc --noEmit -p tsconfig.json` exit 0; `npx eslint src/components/NavMenu.tsx src/components/NavMenu.spec.tsx` exit 0; `grep -c 'href: .*/booking.' apps/web/src/components/NavMenu.tsx` = 2 (no bare /booking left).

## Acceptance criteria

- [ ] AC1 — Both nav arrays carry `/bookings` / "Bookings" (grep exit).
- [ ] AC2 — Spec asserts href `/bookings` in public and authenticated states (named test PASS).
- [ ] AC3 — tsc/eslint clean; no other nav change.

## Audit

| Date | Owner | Gate / commit | Result |
| ---- | ----- | ------------- | ------ |
| 2026-11-23 | project-manager (author/cutter) | Cut | Draft cut; no QA yet. |

## Risks / open questions

- `isActive()` uses `pathname.startsWith(href)` — `/bookings` will also match a future `/bookings/...` subroute, which is intended.
