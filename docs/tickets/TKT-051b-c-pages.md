# Ticket: TKT-051b — Client-journey C1–C4 pages (signup + discovery + booking + confirmation)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); devops-qa (doc-integrity, pending); frontend-lead (closer, pending)
- **Created:** 2026-10-09
- **Linked sessions:** `docs/sessions/2026-10-09.md`
- **Parent:** [TKT-051 Client journey implementation](TKT-051-client-journey-impl.md) (`draft`, blocked by TKT-050 — this is `TKT-051b`, a lettered slice of that parent).
- **Depends on:** [TKT-051a backend APIs](TKT-051a-backend-apis.md) (`draft` — discovery/slots/booking endpoint contracts); [TKT-106m C2 discovery wiring](TKT-106m-c2-search-wiring.md) (`draft` — owns the C2 page file this slice renders into).
- **References:** [TKT-051](TKT-051-client-journey-impl.md) (parent goal + C1–C4 scope); [TKT-051a](TKT-051a-backend-apis.md) (endpoint contracts consumed); [TKT-106m](TKT-106m-c2-search-wiring.md) (C2 page-path contract); [TKT-044 onboarding mockups](TKT-044-onboarding-ux.md) (C1/C2/C3/C3M visual source).

## Goal

Build the real C1–C4 client pages from the TKT-044 mockups — signup, discovery, slot picker + deposit + confirmation (including the mobile booking variant) — wired to the live TKT-051a endpoints with real provider supply, so a client can complete a first booking end-to-end with no mock data anywhere in the journey.

## Background / context

Parent [TKT-051](TKT-051-client-journey-impl.md) (`draft`, blocked by TKT-050) spans ≥4 lanes — this slice owns the frontend-pages lane only. Grounding at cut time (verified by glob, 2026-10-09): NO C-pages exist under `apps/web/src/app` (no `discovery`, `booking`, or client-signup surface; the pages present are `dashboard`, `auth/*`, `onboarding/*`); the auth reuse source exists (`apps/web/src/app/auth/register/page.tsx` with the Client/Provider role pattern per TKT-045). Per supervisor ruling 3, [TKT-106m](TKT-106m-c2-search-wiring.md) (`draft`) creates `apps/web/src/app/discovery/page.tsx` as THE C2 page — this slice renders the C2 direct-supply cards into that same file and creates no second discovery surface. ACs cite existing files as pre-existing and new pages as implementer-created, never as pre-existing.

## Scope

- In scope:
  - C1 signup page (implementer creates `apps/web/src/app/signup/page.tsx` — no such file at cut time), reusing the `auth/register` flows/patterns (Client role, generic errors, email-verification notice path).
  - C2 discovery cards rendered into `apps/web/src/app/discovery/page.tsx` — THE C2 page, created by [TKT-106m](TKT-106m-c2-search-wiring.md); this slice adds the direct-supply card render (real TKT-051a providers with availability indicators, empty state when no supply) and creates no second surface (supervisor ruling 3).
  - C3 booking page (implementer creates `apps/web/src/app/booking/page.tsx` — no such file at cut time): slot picker from real 051a slots (UTC-backed, ≤30-day window), deposit step, confirmation state (date/time, provider, location/link), concurrent-taken and expiry states.
  - C3M mobile booking variant completing end-to-end at ≤480px (responsive Tailwind per the theming precedent).
  - No-mock-data bar across the journey (providers, slots, bookings all from APIs).
- Out of scope / non-goals:
  - Backend endpoints (owned by [TKT-051a](TKT-051a-backend-apis.md) — consumed contracts, re-pinned at implement time).
  - NL search-box wiring inside the C2 page (owned by [TKT-106m](TKT-106m-c2-search-wiring.md)).
  - Provisional entry OTP (owned by [TKT-051c](TKT-051c-provisional-entry.md)); PII wiring (owned by [TKT-051d](TKT-051d-pii-wiring.md)).
  - Cancellation/refund full UX, reminders, waitlist; passkey enrollment; i18n.

## Plan

1. frontend-dev: re-pin the 051a endpoint contracts (discovery/slots/booking shapes) and the 106m C2 page contract from [TKT-051a](TKT-051a-backend-apis.md) and [TKT-106m](TKT-106m-c2-search-wiring.md) as read at implement time (both still `draft` — never transcribe on trust).
2. frontend-dev: build C1 signup (`apps/web/src/app/signup/page.tsx`) on the `auth/register` patterns plus C3 booking (`apps/web/src/app/booking/page.tsx`: slot picker + deposit + confirmation + taken/expiry states) wired to the 051a endpoints.
3. frontend-dev: render the C2 direct-supply cards into `apps/web/src/app/discovery/page.tsx` (the 106m-owned file — coordinate, no second surface) with the empty-supply state.
4. frontend-dev: add implementer-created specs (`apps/web/src/app/booking/booking.spec.tsx`, mobile variant coverage) proving render + confirmation + responsive markers (offline/stubbed endpoints, no network).
5. QA gate (owner: testing + QA agents): run the ticket's scoped suite (`npx jest src/app/booking src/app/signup --silent` from `apps/web`, `npx tsc --noEmit -p tsconfig.json` from `apps/web`, `npx prettier --check` on touched files); record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-10-09 | Split C-pages into 051b as its own one-lane ticket | Pages are a frontend lane with a distinct close bar (rendered surfaces + component specs) from the backend endpoints they consume. Merging them forces one QA gate to judge Go handlers and TSX pages together and one closer to sign both. | Keep pages inside a combined ticket (rejected: two lanes, one close bar, violates one-ticket-one-lane) |
| 2026-10-09 | Status `draft`: work cannot be dispatched yet | Both consumed contracts are unlanded: 051a is `draft` (endpoint shapes may move) and the C2 file owner 106m is `draft` (page shape may move), behind the still-`draft` TKT-050 supply. `open` would overclaim settled scope. | Status `open` (rejected: implies agreed scope, but neither consumed contract is settled) |
| 2026-10-09 | Render C2 into the 106m-owned `discovery/page.tsx`, no second surface | Two discovery pages for one C2 step would fork the journey and its QA bars across two owners. Supervisor ruling 3 fixes the collision: 106m creates the file, 051b renders the direct-supply cards into it. | Separate 051b-owned C2 page (rejected: duplicate surface, split ownership of one journey step, page-path collision) |

## Acceptance criteria

- [ ] AC1: C1 signup page exists at `apps/web/src/app/signup/page.tsx` (implementer creates this file — verified absent at cut time). Pass bar: `test -f apps/web/src/app/signup/page.tsx && echo EXISTS` → exit 0, output `EXISTS`.
- [ ] AC2: C3 booking page exists at `apps/web/src/app/booking/page.tsx` (implementer creates this file — verified absent at cut time). Pass bar: `test -f apps/web/src/app/booking/page.tsx && echo EXISTS` → exit 0, output `EXISTS`.
- [ ] AC3: C2 direct-supply cards render in THE C2 page `apps/web/src/app/discovery/page.tsx` (file created by [TKT-106m](TKT-106m-c2-search-wiring.md); this slice adds the card render, no second surface). Pass bar: `grep -c "availability" apps/web/src/app/discovery/page.tsx` → exit 0, output an integer >= 1.
- [ ] AC4: booking pages render + confirm against stubbed 051a endpoints (specs implementer creates at `apps/web/src/app/booking/booking.spec.tsx`). Pass bar: `npx jest src/app/booking --silent` run from `apps/web` → exit 0, all tests pass.
- [ ] AC5: mobile booking variant carries responsive markers for ≤480px. Pass bar: `grep -Ec "480|max-sm|sm:" apps/web/src/app/booking/page.tsx` → exit 0, output an integer >= 1.
- [ ] AC6: no mock data in the journey pages — providers, slots, bookings all come from API calls. Pass bar: `grep -rEi "mock|fixture|hardcod" apps/web/src/app/signup/page.tsx apps/web/src/app/booking/page.tsx; test $? -eq 1 && echo NO_MOCKS` → exit 0, output `NO_MOCKS`.
- [ ] AC7: static gates green on all touched files. Pass bar: `npx tsc --noEmit -p tsconfig.json` run from `apps/web` → exit 0; `npx prettier --check src/app/signup/page.tsx src/app/booking/page.tsx src/app/booking/booking.spec.tsx` run from `apps/web` → exit 0, `All matched files use Prettier code style!`.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```bash
test -f apps/web/src/app/signup/page.tsx && echo EXISTS
test -f apps/web/src/app/booking/page.tsx && echo EXISTS
grep -c "availability" apps/web/src/app/discovery/page.tsx
npx jest src/app/booking --silent
grep -Ec "480|max-sm|sm:" apps/web/src/app/booking/page.tsx
grep -rEi "mock|fixture|hardcod" apps/web/src/app/signup/page.tsx apps/web/src/app/booking/page.tsx; test $? -eq 1 && echo NO_MOCKS
npx tsc --noEmit -p tsconfig.json
npx prettier --check src/app/signup/page.tsx src/app/booking/page.tsx src/app/booking/booking.spec.tsx
node scripts/gate-doc-integrity.mjs
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | frontend-testing | QA gate: `npx jest src/app/booking --silent` (from `apps/web`) | <exit 0 + pass count> |
| <YYYY-MM-DD> | frontend-qa | Static gate: `npx tsc --noEmit -p tsconfig.json` + `npx prettier --check` (from `apps/web`) | <exit 0, no findings> |
| <YYYY-MM-DD> | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | frontend-lead | Close verdict + commits: `<full SHA> <subject>` | <ACs x/7 ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- **C2 shape tracks 106m:** the C2 file is owned by [TKT-106m](TKT-106m-c2-search-wiring.md) (`draft`) — its structure may move under this slice. Re-pin at implement time and reconcile any drift in the shared file by coordinating with the 106m lane; never fork a second surface.
- **051a endpoint drift:** 051a is `draft` — slot/booking shapes must be re-pinned at implement time from [TKT-051a](TKT-051a-backend-apis.md) as read then, never transcribed on trust from this ticket's prose.
- **Workspace is dirty with other slices' work; stage only owned files.**
