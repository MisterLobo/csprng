<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Calendar/bookings list page — mockup + frontend build

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, booking
- **Status:** draft
- **Responsible agent:** frontend-doc
- **Agents (lifecycle):** frontend-doc (author/cutter); frontend-dev (implementer) (pending)
- **Created:** 2026-11-04
- **Linked sessions:** `docs/sessions/2026-11-04.md`

## Goal

A consumer-facing calendar/bookings list page exists at route `/bookings` that lets a signed-in consumer see their bookings at a glance — filterable by All / Upcoming / Past / Cancelled, switchable between list and calendar week/month views, each entry a card showing date/time, provider, service, and booking status — starting from the approved mockup at [docs/design/calendar-bookings-list/index.html](../design/calendar-bookings-list/index.html), and falling back to a clear empty state when a filter has no bookings. This ticket's first slice (landed with this cut) is the mockup + this ticket; the production page build is the follow-on slice owned by frontend-dev (pending), dispatched only once the list-data source blocker below is resolved.

## Background / context

The existing booking surface is the C3 book-now page at [apps/web/src/app/booking/page.tsx](../../apps/web/src/app/booking/page.tsx) (singular `booking`), built by [TKT-051b C-pages](TKT-051b-c-pages.md) (`done`): date picker, available-times slot buttons, service select, hold countdown, confirm. That page creates one booking; it is not a list of the consumer's bookings, and nothing in the tree renders the consumer's booking history. This ticket adds the adjacent list surface — route `/bookings` (plural) — which must not be confused with, or duplicate, the C3 flow: the list page's "New Booking" action links out to the existing `/booking` flow rather than re-implementing slot picking. The booking-domain model behind both surfaces is defined in [docs/architecture/smart-booking.md](../architecture/smart-booking.md) (slots, the PENDING → HELD → CONFIRMED saga states, hold/expiry semantics) and [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) (gateway REST carrier). Status vocabulary for cards (Confirmed / Pending / Cancelled badges) follows the booking statuses already rendered by the C3 page's hold state and the single-booking read leg ([TKT-051i](TKT-051i-gateway-booking-read-leg.md), `done` — `GET /api/v1/bookings/:id`). The visual language follows the existing list-page mock at [docs/design/session/index.html](../design/session/index.html) (gray-50 page, 800px max-width, filter tabs, cards, status chips, dashed empty state), per the naming/structure conventions in [docs/design/wireframes.md](../design/wireframes.md).

## Scope

- In scope:
  - This cut (frontend-doc, landed): the single self-contained HTML mockup at `docs/design/calendar-bookings-list/index.html` (inline CSS, no external dependencies, placeholder data explicitly marked as invented in an HTML comment), this ticket, its README index mirror row, and the session-log section.
  - The follow-on production build (frontend-dev, pending — NOT part of this cut): route `apps/web/src/app/bookings/page.tsx` (plural `bookings`, distinct from C3's `apps/web/src/app/booking/page.tsx`), filter tabs (All / Upcoming / Past / Cancelled), list/calendar week/month view toggle, booking cards (date block, provider, service badge, status badge, time range), dashed empty state, and a "New Booking" action linking to the existing `/booking` C3 flow.
  - A data-source adapter seam inside the web app (see Implementation details) through which the page reads booking entries — the seam is this ticket's half of that interface.
- Out of scope / non-goals:
  - No backend listing endpoint. There is no list RPC in the tree: [TKT-051](TKT-051-client-journey-impl.md) / [TKT-051a](TKT-051a-backend-apis.md) carry only the single-booking read `GET /api/v1/bookings/:id` (via [TKT-051i](TKT-051i-gateway-booking-read-leg.md)). A consumer-scoped bookings-list RPC (gateway + core + proto) is a separate backend ticket owned by backend lanes; this ticket does not invent or specify its wire shape. Until it lands, the list page is backend-blocked for real data — stated honestly here, not papered over with a fabricated API.
  - No changes to the C3 book-now flow at `apps/web/src/app/booking/page.tsx` (slot picking, hold, confirm, idempotency ceremony) — consumed as-is, linked to, never edited by this ticket.
  - No calendar provider engine integration (no FullCalendar etc.) — the week/month view in the mockup is a static placeholder grid proving layout; the engine choice is an open question below.
  - No pagination backend contract, no search, no provider-side (B2) booking management.
  - No production code and no route creation in this cut (design only).

**Boundary (interface consumed):** the bookings-list read is the interface this ticket consumes. This ticket's half: the web-side adapter seam + page rendering against whatever `BookingListEntry` shape the backend ticket rules (fields pinned below). The backend ticket's half: the listing RPC itself (gateway route, core gRPC, proto, RLS/tenant scoping) and the authoritative entry shape. Naming the dependency without that split is what this section exists to prevent.

## Implementation details

- **Mockup (landed this cut):** `docs/design/calendar-bookings-list/index.html` — one self-contained file, inline `<style>`, zero external requests. Palette and metrics copied from [docs/design/session/index.html](../design/session/index.html): `--color-gray-50` page background, `.page { max-width: 800px; margin: 0 auto; padding: 24px; }`, filter-tab underline style, 12px-radius white cards with 1px gray-200 borders, pill status badges, dashed-border empty state. All names, dates, times, and statuses are placeholder, marked by an HTML comment at the top of the file ("PLACEHOLDER DATA … invented for layout only").
- **Production route (follow-on slice, not this cut):** `apps/web/src/app/bookings/page.tsx` — plural `bookings`. The singular `apps/web/src/app/booking/page.tsx` is C3 and is untouched. "New Booking" is a `Link` to `/booking` (existing C3 flow), optionally carrying the selected provider via the existing `?provider_id=` param the C3 page already reads.
- **Filter tabs (pinned labels, in order):** `All`, `Upcoming`, `Past`, `Cancelled`. Tab semantics: Upcoming = slot start in the future and status not Cancelled; Past = slot start in the past and status not Cancelled; Cancelled = status Cancelled regardless of date; All = union. The filter is a client-side predicate over entries returned by the adapter — no per-tab network call.
- **View toggle (pinned labels):** `List`, `Week`, `Month`. List is default. Week/Month render the same entries into a calendar grid; the calendar engine is undecided (open question) — the page must not hard-depend on a library until that question closes.
- **Card shape (pinned fields):** date block (month, day-of-month, weekday), provider display name, service label, status badge (`Confirmed` / `Pending` / `Cancelled`, styled per the mockup's success/warning/danger chips), time range start–end in consumer-local time. Statuses map from the booking-domain states in [docs/architecture/smart-booking.md](../architecture/smart-booking.md) §1 (PENDING → HELD → CONFIRMED): `CONFIRMED` → Confirmed; `PENDING`/`HELD` → Pending; `CANCELLED`/`EXPIRED` → Cancelled. No other status strings may appear until the backend ticket rules them.
- **Data-source adapter seam:** a new module under `apps/web/src/lib/booking/` (e.g. `list-bookings.ts`) exporting `listBookings(bearer: string | null): Promise<BookingListEntry[]>` where `BookingListEntry = { id: string; providerDisplayName: string; serviceLabel: string; slotStartUtc: string; slotEndUtc: string; status: BookingStatus }`, reusing the existing `BookingStatus` type from `apps/web/src/lib/booking/api.ts` (the same type the C3 page imports). The page consumes only this function; the function is the seam. Its production implementation (fetch against the future listing RPC) is NOT written until the backend ticket rules the endpoint — until then the follow-on slice ships against a fake adapter behind the same seam (two-mode rule: fake for tests, real fetch for prod, never an env-branch in page logic). No invented backend URL may be committed in the adapter.
- **Empty state (pinned):** dashed-border block matching the mockup: calendar icon, "No bookings in this view", one-line description, "+ New Booking" button linking to `/booking`. Shown when the active filter yields zero entries; distinct from loading and error states (both also required but not mocked here — follow-on slice).

## Plan

1. frontend-doc (this cut): land the mockup at `docs/design/calendar-bookings-list/index.html`, cut this ticket, mirror its row in `docs/tickets/README.md`, append the session-log section, run the gates, commit atomically. (Done in the cut commit — `Refs: TKT-307`.)
2. Resolve the list-data source: backend lane cuts the listing-RPC ticket (gateway + core + proto, consumer-scoped, tenant-isolated); this ticket's `BookingListEntry` shape is confirmed or amended against the ruled contract in a new decision-log row before any page code lands.
3. frontend-dev (pending): build `apps/web/src/app/bookings/page.tsx` + the `list-bookings.ts` adapter seam + specs (filter predicates, empty state, view toggle) against the fake adapter; wire the real fetch once step 2 lands.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`npx jest src/app/bookings --silent` from `apps/web`, `npx tsc --noEmit -p tsconfig.json` from `apps/web`), run static analysis (`npx eslint` on touched paths), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-11-04 | Mockup lives at `docs/design/calendar-bookings-list/index.html` (new directory, one `index.html`) | Matches the brief's first-choice path and the existing `docs/design/session/index.html` layout (one directory per surface, `index.html` as the entry). A single self-contained file keeps the design reviewable without a build step. | `docs/design/bookings-list/` (rejected: brief prefers `calendar-bookings-list` first; the page is a calendar+list hybrid, and the longer name keeps it distinct from any future provider-side list surface). Multiple files / external CSS (rejected: `session/index.html` precedent is one inline-CSS file; external deps would break the "open the file and see it" review property). |
| 2026-11-04 | Route is `/bookings` (plural), a separate page from C3's `/booking` (singular); "New Booking" links to `/booking` | The C3 page at `apps/web/src/app/booking/page.tsx` creates one booking (slot → hold → confirm) and has no notion of history. The list surface answers a different question ("what do I have booked?"). Plural on the list route is the conventional REST shape and cannot be mistaken for the singular creation flow. | Reusing `/booking` with a list mode (rejected: would entangle list rendering with the C3 creation state machine, idempotency ceremony, and hold countdown — one page, two jobs, and a larger blast radius on the done TKT-051b surface). A new creation flow on the list page (rejected: duplicates C3; the mockup's button links out instead). |
| 2026-11-04 | No backend listing RPC is specified or invented; the page build is declared backend-blocked for real data | Verified at cut time: the booking read surface in the tree is single-booking only — `GET /api/v1/bookings/:id` via [TKT-051i](TKT-051i-gateway-booking-read-leg.md) (`done`); [TKT-051a](TKT-051a-backend-apis.md) carries create/confirm/reject/slots, no list. Inventing a list endpoint name/shape in this ticket would send the implementer against a fiction (the exact failure mode TKT-051b's decision log records for its own pre-backend period). The honest pin is the adapter seam + entry shape, with the RPC owned by a separate backend ticket. | Specifying `GET /api/v1/bookings` here (rejected: no ruled contract exists; an invented path would drift from whatever the backend ticket rules, including tenant-scoping semantics). Blocking the mockup on the RPC (rejected: layout review does not need real data; placeholder data is marked as such). |
| 2026-11-04 | Filter/view/card vocabulary pinned exactly as in the mockup (All/Upcoming/Past/Cancelled; List/Week/Month; Confirmed/Pending/Cancelled) | The ticket-clarity rule (house-rules 2026-10-15): details a ticket does not fix drift from its own ACs. Unevaluated tab labels or status strings would let the implementer invent the vocabulary the mockup already approved. Statuses map from the smart-booking saga states, so the chip set cannot grow without a backend ruling. | Leaving labels to the implementer (rejected: unreviewable drift). Deriving chips 1:1 from raw saga states (rejected: PENDING/HELD/EXPIRED are engine vocabulary; consumers see Confirmed/Pending/Cancelled, matching the C3 page's hold display). |
| 2026-11-04 | Gates run before commit: doc-integrity ran `node scripts/gate-doc-integrity.mjs` exit 0 with REGRESSION=0; ticket-uniqueness ran `node scripts/gate-ticket-uniqueness.mjs` exit 0; stamp gates `gate-session-stamp-order.mjs` exit 0 and `gate-session-stamp-future.mjs` exit 0 (AHEAD=0) before the session append | House-rules: the doc-integrity gate is the final gate and stamps must be exact and ordered; the brief requires both exit codes verbatim in this log. Recording the codes here (not only in the session log) keeps the evidence with the ticket. | Committing without the runs (rejected: committing red/unrun is forbidden). Recording codes only in the session log (rejected: the ticket must stand alone for a later closer). |
| 2026-11-04 | Production slice built against the seam only: `apps/web/src/lib/booking/list-bookings.ts` exports the pinned `BookingListEntry` shape + `listBookings(bearer: string \| null)`; the production body throws 501 `bookings_list_not_ruled` (no invented endpoint) and `apps/web/src/app/bookings/page.tsx` renders loading / error / empty / cards from the seam | The backend listing RPC is a separate ticket and not ruled; an invented fetch URL would ship a fiction (the TKT-051b failure mode). Fail-closed is the honest degraded state and matches the ticket Boundary. The spec stubs only `listBookings` (permitted pattern) while real `filterBookings` / `statusLabel` helpers run. | Real fetch to a guessed `/api/v1/bookings` list path (rejected: no ruled contract; drift guaranteed). Fake data in prod (rejected: stub violates criterion F). Env-branch in page logic (rejected: ticket two-mode rule forbids it). |
| 2026-11-04 | Status chip vocabulary pinned via `statusLabel`: CONFIRMED → Confirmed; PENDING/HELD → Pending; CANCELLED/EXPIRED → Cancelled; any other saga state throws fail-closed | Ticket Card shape pins exactly these mappings and forbids other status strings until the backend ticket rules them. A silent default chip would invent vocabulary. | Mapping COMPLETED/RELEASED/NO_SHOW to chips (rejected: unruled). Hiding them (rejected: silent data loss). |
| 2026-11-04 | Week/Month views render a hand-rolled static calendar grid (current month, booked days highlighted); no calendar library added | Scope: no FullCalendar or any new dependency; engine choice is an open question for product + frontend-lead. The grid proves layout only, matching the mockup placeholder. | Adding a library (rejected: out of scope, new dependency). Hiding the toggle (rejected: pinned view labels must exist). |
| 2026-11-04 | Ticket left OPEN (draft) after the build slice: build gates green but close blocked — no frontend-lead grade A Audit row, and the page is backend-blocked for real data (adapter-only, prod shows the honest error state) | Brief close rule: close only with every AC ticked + gates green + grade A + doc gate 0. The implementer cannot self-grade (QA-stage review owner is the lead, never the author). Claiming production readiness while data is adapter-only would be false. | Closing on green tests alone (rejected: no lead grade, L8). Ticking design-cut ACs as build ACs (rejected: build bars live in Plan step 4, not the AC list). |

## Acceptance criteria

- [ ] AC1 — `test -f docs/design/calendar-bookings-list/index.html` exits 0 (mockup file exists).
- [ ] AC2 — `grep -c "filter-tab" docs/design/calendar-bookings-list/index.html` returns ≥ 4 (one per All/Upcoming/Past/Cancelled tab).
- [ ] AC3 — `grep -c "Upcoming" docs/design/calendar-bookings-list/index.html && grep -c "Cancelled" docs/design/calendar-bookings-list/index.html` both return ≥ 1 (filter labels present verbatim).
- [ ] AC4 — `grep -c "empty-state" docs/design/calendar-bookings-list/index.html` returns ≥ 1 (dashed empty state present).
- [ ] AC5 — `grep -c "PLACEHOLDER DATA" docs/design/calendar-bookings-list/index.html` returns ≥ 1 (placeholder data explicitly marked as invented).
- [ ] AC6 — `grep -c "New Booking" docs/design/calendar-bookings-list/index.html` returns ≥ 1 (New Booking action present).
- [ ] AC7 — `test -f docs/tickets/TKT-307-calendar-bookings-list.md && grep -c "TKT-307" docs/tickets/README.md` returns 1 (ticket file exists; index row lands exactly once).
- [ ] AC8 — `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION=0 against the committed tree.
- [ ] AC9 — `node scripts/gate-ticket-uniqueness.mjs` exits 0 (307 maps to exactly one file).
- [ ] AC10 — `git log --format=%s -1` on the cut commit contains `Refs: TKT-307` (atomic commit footer).

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
node scripts/gate-doc-integrity.mjs --quiet  → exit 0, REGRESSION=0, HISTORICAL-DISCLOSED reported (baseline 287 at cut time)
node scripts/gate-ticket-uniqueness.mjs    → exit 0, PASS — 458 ticket files, 299 unique numeric IDs, 0 duplicates (post-cut count; cut-time run was 457/298)
node scripts/gate-session-stamp-order.mjs  → exit 0, PASS — all stamps ordered (1457 stamps at pre-append run; re-run after append in the cut commit)
node scripts/gate-session-stamp-future.mjs → exit 0, AHEAD=0
```

### Build slice (frontend-dev, 2026-11-04) — evidence, ticket remains OPEN

Design-cut AC bars re-run verbatim on the committed tree (all pass; boxes stay unticked because the build ACs are not in the AC list — see blockers):

```
test -f docs/design/calendar-bookings-list/index.html → exit 0 (AC1)
grep -c "filter-tab" docs/design/calendar-bookings-list/index.html → 9 (AC2 ≥ 4)
grep -c "Upcoming" → 1 ; grep -c "Cancelled" → 3 (AC3 ≥ 1 each)
grep -c "empty-state" → 2 (AC4 ≥ 1)
grep -c "PLACEHOLDER DATA" → 1 (AC5 ≥ 1)
grep -c "New Booking" → 2 (AC6 ≥ 1)
test -f docs/tickets/TKT-307-calendar-bookings-list.md && grep -c "TKT-307" docs/tickets/README.md → 1 (AC7)
node scripts/gate-doc-integrity.mjs --quiet → exit 0, REGRESSION=0, HISTORICAL-DISCLOSED=287 (AC8)
node scripts/gate-ticket-uniqueness.mjs → exit 0, PASS 458 files / 299 IDs / 0 duplicates (AC9)
git log --format=%s -1 9aa27f36 → "docs(frontend): calendar bookings list mockup + TKT-307" (AC10 — cut commit footer; build commit carries its own Refs: TKT-307 footer)
```

Build bars:

```
cd apps/web && npx jest src/app/bookings --silent → Test Suites: 1 passed, Tests: 3 passed, exit 0
npx tsc --noEmit -p apps/web/tsconfig.json → exit 0, no output
npx eslint src/app/bookings/page.tsx src/app/bookings/page.spec.tsx src/lib/booking/list-bookings.ts → exit 0, 0 problems
node scripts/gate-session-stamp-order.mjs → exit 0, PASS 1458 stamps
node scripts/gate-session-stamp-future.mjs → exit 0, AHEAD=0
node scripts/gate-doc-integrity.mjs --quiet → exit 0, REGRESSION=0 (HISTORICAL-DISCLOSED=287)
```

Migration policy: read and confirmed not engaged — read-only list page, no schema/model/migration change (`docs/architecture/migration-policy.md` §0 out of scope).

Blockers to close (precise): (1) QA-stage code review grade A / A+ Audit row by frontend-lead outstanding — implementer cannot self-grade; (2) backend listing RPC not landed — page is adapter-only and renders the honest error state in prod (deliberately not production-ready for real data); (3) build-slice ACs are not in this ticket's AC list (Plan step 4 bars) — lead must add/tick them before any close verdict.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| --- | --- | ------------- | ------------- |
| 2026-11-04 | frontend-dev | Testing gate (`npx jest src/app/bookings --silent`) + static gate (`npx tsc --noEmit -p tsconfig.json`, `npx eslint` on touched paths) for the build slice | PASS — 1 suite / 3 tests passed (tabs + view toggle + empty state + New Booking link; card rendering + client-side filter; error state + retry); tsc exit 0; eslint exit 0, 0 problems. No commit SHA yet (this commit). |
| 2026-11-04 | frontend-dev | Doc-integrity gate (read-only) `node scripts/gate-doc-integrity.mjs --quiet` + `gate-ticket-uniqueness.mjs` + stamp gates, re-run after ticket edits | PASS — doc gate exit 0 REGRESSION=0 (HISTORICAL-DISCLOSED=287); uniqueness exit 0 (458 files, 299 IDs); stamp order exit 0 (1458 stamps), stamp future exit 0 (AHEAD=0). No code-review grade claimed — review owed by frontend-lead, ticket stays OPEN. |

## Files touched (TKT-307)

| File | Change | Commit |
| --- | ------ | ------ |
| `docs/design/calendar-bookings-list/index.html` | New mockup (this cut) | `Refs: TKT-307` (cut commit) |
| `docs/tickets/TKT-307-calendar-bookings-list.md` | New ticket (this file) | `Refs: TKT-307` (cut commit) |
| `docs/tickets/README.md` | Index mirror row for TKT-307 | `Refs: TKT-307` (cut commit) |
| `docs/sessions/2026-11-04.md` | Session-log section for this cut | `Refs: TKT-307` (cut commit) |
| `apps/web/src/lib/booking/list-bookings.ts` | New adapter seam: pinned `BookingListEntry`, `listBookings` (fail-closed 501 until the listing RPC is ruled), `filterBookings`, `statusLabel` | `Refs: TKT-307` (build commit) |
| `apps/web/src/app/bookings/page.tsx` | New `/bookings` list page: filter tabs, List/Week/Month toggle, cards, dashed empty state, New Booking → `/booking` | `Refs: TKT-307` (build commit) |
| `apps/web/src/app/bookings/page.spec.tsx` | New spec: tabs + view toggle + empty state + New Booking link; card rendering + client-side filter; error state + retry (stub only at the seam) | `Refs: TKT-307` (build commit) |
| `docs/tickets/TKT-307-calendar-bookings-list.md` | Decision rows + Verification build evidence + Audit testing/static/doc rows (this build slice); Status stays draft | `Refs: TKT-307` (build commit) |
| `docs/sessions/2026-11-04.md` | Session-log section for this build slice | `Refs: TKT-307` (build commit) |

## Risks / open questions

- **List-data source owner:** no consumer-scoped bookings-list RPC exists (single `GET /api/v1/bookings/:id` only, via [TKT-051i](TKT-051i-gateway-booking-read-leg.md)). Owner needed: backend lane to cut the listing-RPC ticket (gateway route + core gRPC + proto, tenant-isolated per ADR-025). Until it lands the production page is backend-blocked for real data; the fake-adapter seam (Implementation details) is the interim path. This is the critical-path question for the follow-on build.
- **Calendar provider engine:** the mockup's week/month grid is static placeholder. Whether the production calendar is hand-rolled (consistent with the C3 page's hand-rolled slot buttons) or a library is undecided — product + frontend-lead call. The page must not hard-depend on a library until this closes.
- **List pagination:** the mockup shows 3 entries unpaginated. Whether the listing RPC is cursor-paginated (matching the slots response's `next_cursor` precedent) or returns the full consumer history is undecided; consumer histories are small, but tenant-scale consumers may not be. The adapter seam hides this from the page either way — the decision belongs to the backend ticket.
- **`Upcoming` boundary semantics:** "upcoming" is pinned to slot start in the future (Implementation details), but whether a booking whose hold is still PENDING counts as upcoming (vs. hidden until confirmed) is a product call — the mockup shows a Pending card under All; the follow-on slice must confirm Pending visibility per tab with product before dispatch.
