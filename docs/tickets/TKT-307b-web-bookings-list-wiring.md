<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Web adapter wiring — listBookings real fetch against GET /v1/bookings + pinned-entry mapping

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, booking
- **Status:** draft
- **Responsible agent:** frontend-lead (dispatch next action; implementation pending promotion)
- **Agents (lifecycle):** frontend-doc (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`

## Goal

The `/bookings` page shows the signed-in consumer's real bookings: `listBookings` in `apps/web/src/lib/booking/list-bookings.ts` stops throwing 501 `bookings_list_not_ruled` and instead fetches `GET /v1/bookings` (browser path `/api/v1/bookings` — the gateway's `api` global prefix plus the `v1/bookings` controller route ruled by [TKT-307a](TKT-307a-consumer-bookings-list-rpc.md)), follows cursor pagination to exhaustion, maps each `{ booking_id, provider_id, status, slot_start_utc, slot_end_utc }` row onto the pinned `BookingListEntry` shape from [TKT-307](TKT-307-calendar-bookings-list.md), and the page's existing loading / error / empty states render from real responses — with `provider_id` shown verbatim as the interim provider label until a display-name catalogue join lands.

## Background / context

Parent [TKT-307](TKT-307-calendar-bookings-list.md) (`open`, P3) built `apps/web/src/app/bookings/page.tsx` against the seam `listBookings(bearer: string | null): Promise<BookingListEntry[]>` in [apps/web/src/lib/booking/list-bookings.ts](../../apps/web/src/lib/booking/list-bookings.ts), whose production body fails closed with 501 `bookings_list_not_ruled` because no consumer-scoped list RPC existed. Backend sibling [TKT-307a](TKT-307a-consumer-bookings-list-rpc.md) (`draft`, P3) rules that RPC (proto `ListBookings` → `Service.List` → gRPC adapter → `GET /v1/bookings` gateway route returning `{ bookings: [{ booking_id, provider_id, status, slot_start_utc, slot_end_utc, created_at }], next_cursor }`) and explicitly leaves the web adapter wiring out of scope — but did not cut the follow-up web ticket. That gap is this ticket: the parent's Plan step 3 ("wire the real fetch once step 2 lands") with no owner. Verified at cut time: the web transport discipline is `gatewayBase()` + `/api/v1` + `JourneyApiError` mapping in [apps/web/src/lib/booking/api.ts](../../apps/web/src/lib/booking/api.ts) (`bookingRequest`, module-private) and [apps/web/src/lib/tenant-journey/api.ts](../../apps/web/src/lib/tenant-journey/api.ts) (exported `gatewayBase`); the gateway serves `@Controller('v1/bookings')` under the `api` global prefix ([apps/gateway/src/booking/booking.controller.ts](../../apps/gateway/src/booking/booking.controller.ts)), so the browser-visible URL is `/api/v1/bookings` while TKT-307a names the same route controller-relative as `GET /v1/bookings`.

## Scope

- In scope:
  - `apps/web/src/lib/booking/list-bookings.ts`: replace the fail-closed `listBookings` body with the real cursor-paginated fetch, the wire-row → `BookingListEntry` mapping, and fail-closed validation (see Implementation details). The pinned signature `listBookings(bearer: string | null): Promise<BookingListEntry[]>` and the `BookingListEntry` / `BookingFilter` / `BookingView` types stay unchanged.
  - `apps/web/src/app/bookings/page.tsx`: minimal edits only — the service badge renders only when `serviceLabel` is non-empty (interim: always empty, see Decision log). The existing loading (`role="status"`), error (`role="alert"` + Retry), and dashed empty (`aria-label="Empty state"`) states stay as built by TKT-307; this ticket proves them against real fetch outcomes and does not re-design them.
  - New spec `apps/web/src/lib/booking/list-bookings.spec.ts` (fetch-mocked: single page, cursor concatenation, loop guard, malformed-body fail-closed, unknown-status fail-closed) and page-spec additions proving error/empty/loading against the real adapter outcomes (existing stubs at the seam stay only where they pin page-only behavior).
- Out of scope / non-goals:
  - No proto, core, gateway, or any non-web change: the listing RPC and its wire shape belong entirely to [TKT-307a](TKT-307a-consumer-bookings-list-rpc.md); if the contract in TKT-307a changes, this ticket is amended by superseding decision row, never silently drifted.
  - No provider display-name / service-label catalogue join: `providerDisplayName` is the interim `provider_id` verbatim and `serviceLabel` is empty (see Decision log). A ruled catalogue source is a named follow-up with product, not invented here.
  - No pagination UI (no "Load more" button, no page-size control): the adapter follows the cursor internally and returns the full entry array, preserving the pinned seam signature.
  - No change to `filterBookings` / `statusLabel` semantics, filter/view vocabulary, or the C3 `/booking` create flow — consumed as-is.
  - No status vocabulary expansion: statuses outside the pinned `BookingStatus` set fail closed (see Implementation details).

**Boundary (interface consumed):** this ticket consumes the `GET /v1/bookings` contract ruled by [TKT-307a](TKT-307a-consumer-bookings-list-rpc.md) (request: `cursor` + `page_size` query params; response: `{ bookings: [{ booking_id, provider_id, status, slot_start_utc, slot_end_utc, created_at }], next_cursor }`, snake_case wire keys, scope server-derived from the bearer JWT). This ticket's half: the fetch, cursor loop, validation, and mapping onto `BookingListEntry`, plus the page's state rendering from real outcomes. TKT-307a's half: the RPC and every layer below the gateway. The mapping from the REST projection to `BookingListEntry` (including the interim display-name handling) is this ticket's decision, pinned below — it is not left to implementer discretion.

## Implementation details

- **Fetch (pinned):** in `list-bookings.ts`, import `gatewayBase` from `../tenant-journey/api` (the shared foundation, same import `api.ts` uses — no second origin). Request URL: `` `${gatewayBase()}/api/v1/bookings` `` plus `URLSearchParams` with `cursor` (omitted on the first page) and `page_size=100` (the TKT-307a clamp maximum; the server defaults/clamps regardless). Method GET. If `bearer` is non-null, `Authorization: Bearer <bearer>`; if null, the header is omitted (the gateway's 401 envelope then surfaces as the page error state — the client never fabricates an identity). No `Idempotency-Key` (GET; the booking discipline attaches it only to POST).
- **Error mapping (pinned, mirrors `bookingRequest` in `api.ts`):** network failure → `JourneyApiError('gateway_unreachable', ..., 0)`; non-OK status → `JourneyApiError` with the envelope `code`/`message` when present, else `unexpected_error` / `Request failed (<status>)`, carrying the envelope `request_id` when present. A 200 whose body is not `{ bookings: array, next_cursor: string }` (missing/wrong-typed `bookings`, or a row missing `booking_id` / `provider_id` / `status` / `slot_start_utc` / `slot_end_utc`) fails closed with `JourneyApiError('invalid_bookings_list_response', 'Bookings list is unavailable.', 502)` — never a partial or guessed entry list.
- **Cursor loop (pinned):** `let cursor = ''; let nextCursor = 'initial'`-style loop: fetch, append mapped entries, read `next_cursor`; stop when `next_cursor` is `''` (or absent), or when it equals the cursor just used (loop guard — a repeated cursor ends pagination instead of looping forever). Return the concatenated entries in wire order (`slot_start_utc DESC, id ASC` from the server; the client does not re-sort).
- **Mapping (pinned, wire → entry):** `booking_id` → `id`; `provider_id` → `providerDisplayName` verbatim (interim id-as-name, see Decision log); `slot_start_utc` → `slotStartUtc`; `slot_end_utc` → `slotEndUtc`; `status` → `status` after validation (next bullet); `created_at` is read but not carried (the pinned entry has no field for it). `serviceLabel` is `''` (no catalogue source on this path).
- **Status validation (pinned):** map-time, call the existing `statusLabel(status)` and discard its result: any status outside the pinned set throws `JourneyApiError('unmapped_booking_status', ...)` from `statusLabel` itself, failing the whole fetch closed. The page therefore never renders an entry whose chip it cannot label (TKT-307's fail-closed chip rule, enforced at the adapter instead of mid-render).
- **Page edit (pinned, the only `page.tsx` change):** render the service badge only when non-empty — `{entry.serviceLabel && (<span ...>{entry.serviceLabel}</span>)}` — so the interim empty label shows no empty violet pill. Filter predicates, view toggle, avatar initials (derived from the display name as today), loading/error/empty blocks, and the generic catch message stay untouched.
- **Specs (pinned):** `list-bookings.spec.ts` mocks `global.fetch` (the established booking-lane spec pattern, e.g. `create-booking.spec.ts`): (1) single page, `next_cursor: ''` → returns mapped entries, asserts URL contains `/api/v1/bookings` and `page_size=100`, bearer header present; (2) two pages (`next_cursor: 'c1'` then `''`) → concatenated in order, second request carries `cursor=c1`; (3) repeated cursor (second response echoes `c1`) → resolves without a third fetch; (4) non-array `bookings` → rejects `invalid_bookings_list_response`; (5) row with unknown status → rejects `unmapped_booking_status`; (6) `bookings: []` → resolves `[]`. Page-spec additions: fetch-rejection renders `role="alert"` (already pinned by TKT-307 B3 — extend to the real adapter rejection path), `bookings: []` renders the `Empty state` block, loading renders `role="status"`.

## Plan

1. Start gate: confirm [TKT-307a](TKT-307a-consumer-bookings-list-rpc.md) has landed (`grep -c 'ListBookings' proto/csprng/booking/v1/booking.proto` ≥ 3 and the gateway `GET /v1/bookings` route present). If the contract differs from the pinned shape, stop and amend this ticket by superseding decision row — never code against a drifted shape.
2. frontend-dev: implement per Implementation details — replace the `listBookings` body, page badge conditional, new `list-bookings.spec.ts`, page-spec additions; run the ACs verbatim and paste evidence in `## Verification`.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite (`npx jest src/lib/booking/list-bookings.spec.ts src/app/bookings/page.spec.tsx --silent` from `apps/web`), run static analysis (`npx tsc --noEmit -p tsconfig.json` from `apps/web`, `npx eslint` on touched web paths), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-11-06 | Cut as TKT-307b, the next lettered child of TKT-307; `TKT-307a` verified present, `TKT-307b` verified free (`ls docs/tickets/TKT-307*` shows only the parent + 307a), `gate-ticket-uniqueness.mjs` run at cut time | Lettered children are the binding form for children (TEMPLATE.md TICKET STRUCTURE); 307a already owns the backend half, so the web half takes the next free letter — encoding start order, not a new number. | A next free number (e.g. TKT-3xx) (rejected: breaks the child-of-parent grouping and the parent's subticket map). Wiring the fetch inside TKT-307a (rejected: 307a's decision log already rules the web body out of scope; reopening it would put a frontend lane inside a backend ticket and double-tick one close bar). |
| 2026-11-06 | Keep the pinned signature `listBookings(bearer): Promise<BookingListEntry[]>`; the adapter follows the cursor internally and returns the full array | TKT-307 pins that signature and the page consumes only it; a `{ entries, nextCursor }` return would force a signature change plus a "Load more" UI the parent never specced. Consumer histories are small and the server caps pages at 100, so internal looping is bounded and invisible to the page. | Changing the return shape + pagination UI (rejected: second surface, second close bar; paging UX is a product decision, not a wiring necessity). Returning only the first page (rejected: silently drops bookings the consumer owns — the page would lie by omission). |
| 2026-11-06 | Fetch via `gatewayBase()` + `/api/v1/bookings` in `list-bookings.ts`, importing the shared `gatewayBase` foundation; error mapping mirrors `bookingRequest` but is implemented locally | The browser-visible URL is `/api/v1/bookings` (gateway `api` prefix + `v1/bookings` controller) — TKT-307a's `GET /v1/bookings` is the same route controller-relative. `gatewayBase` is the exported shared foundation; `bookingRequest` is module-private in the booking lane's `api.ts`, whose header documents the duplication as the accepted cost of not editing the founder lane's discipline from another lane. | Editing `api.ts` to export `bookingRequest` (rejected: another lane's file; the booking `api.ts` header explicitly records why its discipline is duplicated, not shared). Hardcoding an origin (rejected: `api.ts` header forbids a second origin; the gateway is the only backend origin). |
| 2026-11-06 | Interim mapping: `providerDisplayName = provider_id` verbatim; `serviceLabel = ''` with the page badge rendered only when non-empty | TKT-307a rules that no display-name/service-label enrichment is served (`BookingView` carries only `provider_id`; there is no catalogue source on this path) and TKT-307a's decision log names the interim explicitly: "the web half maps it (interim: the id itself)". Inventing a label or a join here would be a fabricated data source; an empty badge pill would be noise. The catalogue join becomes a named follow-up with product. | A hardcoded fallback label such as `"Booking"` (rejected: fabricated data on a consumer-facing card). Fetching provider profiles per row (rejected: N+1, no ruled consumer endpoint, out of web-wiring scope). Hiding the badge via a deleted field (rejected: `BookingListEntry` is pinned by TKT-307 and stays). |
| 2026-11-06 | Validate `status` at map time by calling the existing `statusLabel` and discarding its result; an unruled status rejects the whole fetch | TKT-307 pins the chip vocabulary and fails closed on any other saga state; today that throw happens mid-render inside the page map. Enforcing it at the adapter means one bad row fails the load honestly (page error state) instead of crashing render with a half-drawn list. | Letting the page throw during render (rejected: partial render, worse failure mode). Skipping rows with unknown status (rejected: silent data loss — the consumer's booking vanishes). |
| 2026-11-06 | Null `bearer` omits the `Authorization` header; the gateway's 401 envelope surfaces as the page error state | The server owns authentication (TKT-307a: scope resolved from the JWT claim); the client must not invent an identity or a client-side pre-check that duplicates server authz. `getCachedToken()` may legitimately be null on a signed-out deep link, and the honest result is the gateway's refusal rendered by the existing error block. | Throwing client-side on null bearer (rejected: duplicates the server's 401 with a different code, and a future token-source change would drift the two). Sending a placeholder token (rejected: fabricated credential). |
| 2026-11-06 | Page keeps its existing generic catch message; no `JourneyApiError` code/detail reaches the UI | The page's current catch is already generic ("Bookings list is not available yet…") and renders Retry. Surfacing internal codes (`gateway_unreachable`, `unmapped_booking_status`) to consumers leaks implementation vocabulary and may carry request ids; debugging uses the thrown error, not the card copy. | Rendering `err.message` (rejected: internal vocabulary + request-id exposure in consumer UI). A per-code message map (rejected: unruled copy, scope creep). |
| 2026-11-06 | Index row added to `docs/tickets/README.md` by this cut; index *ownership* stays with project-manager | The doc-integrity gate reports an orphan ticket file as `L2/C6` with a GREEN BASELINE of 0 orphans, so a ticket without an index row fails the gate; the lifecycle author/cutter role carries "opened the index row" (TEMPLATE.md). Same precedent as TKT-307a's cut. | Leaving the row for PM (rejected: the ticket would land as a gate REGRESSION in the meantime). |
| 2026-11-06 | Cut as `draft` with mechanical ACs; no code implemented in this cut | The promotion loop (TKT-258) executes every AC pass bar before dispatch; a draft whose bars cannot run mechanically never enters it. This cut's job is the owned, pinned ticket — implementation follows promotion, and this ticket cannot start before TKT-307a lands (Plan step 1). | Implementing now (rejected: no ruled contract to code against yet; the fail-closed seam is the honest state until 307a lands). |

## Acceptance criteria

- [ ] AC1 — `node scripts/gate-ticket-uniqueness.mjs` exits 0 with `VERDICT: PASS` (numeric ID 307 maps to exactly one non-lettered file; TKT-307a and TKT-307b are lettered children, excluded by design).
- [ ] AC2 — `grep -c 'bookings_list_not_ruled' apps/web/src/lib/booking/list-bookings.ts` returns 0 (the fail-closed body is gone).
- [ ] AC3 — `grep -c '/api/v1/bookings' apps/web/src/lib/booking/list-bookings.ts` returns ≥ 1 (the real fetch targets the gateway route's browser path).
- [ ] AC4 — `grep -c 'nextCursor' apps/web/src/lib/booking/list-bookings.ts` returns ≥ 3 (cursor loop variable, assignment from `next_cursor`, stop condition).
- [ ] AC5 — `grep -c 'provider_id' apps/web/src/lib/booking/list-bookings.ts` returns ≥ 1 (interim display-name mapping present).
- [ ] AC6 — `grep -c 'booking_id' apps/web/src/lib/booking/list-bookings.ts` returns ≥ 1 (wire key consumed, not guessed).
- [ ] AC7 — `grep -c 'invalid_bookings_list_response' apps/web/src/lib/booking/list-bookings.ts` returns ≥ 1 (malformed-body fail-closed code pinned).
- [ ] AC8 — `grep -c 'serviceLabel &&' apps/web/src/app/bookings/page.tsx` returns 1 (service badge renders only when non-empty).
- [ ] AC9 — `cd apps/web && npx jest src/lib/booking/list-bookings.spec.ts src/app/bookings/page.spec.tsx --silent` exits 0 with `Tests:` passed and 0 failed (adapter: single page, two-page concatenation, repeated-cursor guard, malformed body, unknown status, empty list; page: loading, error+retry, empty state).
- [ ] AC10 — `npx tsc --noEmit -p tsconfig.json` exits 0 with no output from `apps/web`.
- [ ] AC11 — `npx eslint src/lib/booking/list-bookings.ts src/lib/booking/list-bookings.spec.ts src/app/bookings/page.tsx src/app/bookings/page.spec.tsx` exits 0 with no output from `apps/web`.
- [ ] AC12 — `grep -c 'role="status"' apps/web/src/app/bookings/page.tsx` returns ≥ 1 (loading state present and wired to the real load).
- [ ] AC13 — `grep -c 'aria-label="Empty state"' apps/web/src/app/bookings/page.tsx` returns 1 (dashed empty state present for the `bookings: []` outcome).
- [ ] AC14 — `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with `REGRESSION=0` against the committed tree (index row for TKT-307b present, decision-log table continuous, status `draft` in vocabulary).

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
node scripts/gate-ticket-uniqueness.mjs    → exit 0, VERDICT: PASS (at cut time: ran post-write, see Decision log)
node scripts/gate-doc-integrity.mjs --quiet → exit 0, REGRESSION=0 (at cut time)
node scripts/gate-session-stamp-order.mjs   → exit 0, PASS (at cut time, pre-append)
node scripts/gate-session-stamp-future.mjs  → exit 0, AHEAD=0 (at cut time, pre-append)
```

Migration policy: read and confirmed not engaged — read-only web adapter over an existing read contract, no schema/model/migration change (`docs/architecture/migration-policy.md` §0 out of scope).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| --- | --- | ------------- | ------------- |
| 2026-11-06 | frontend-doc | Cut: uniqueness + doc-integrity + stamp gates (draft, no code) | PASS — `gate-ticket-uniqueness.mjs` exit 0; `gate-doc-integrity.mjs --quiet` exit 0 REGRESSION=0; stamp order/future exit 0. No code-review grade claimed; ticket stays draft. |

## Files touched (TKT-307b)

| File | Change | Commit |
| --- | ------ | ------ |
| `docs/tickets/TKT-307b-web-bookings-list-wiring.md` | New draft ticket (this file): web adapter wiring (real fetch, cursor loop, pinned-entry mapping, state proofs, mechanical ACs) | `Refs: TKT-307b` (cut commit) |
| `docs/tickets/README.md` | Index mirror row for TKT-307b (cutter-opened; PM owns the index going forward — see Decision log) | `Refs: TKT-307b` (cut commit) |
| `docs/tickets/TKT-307a-consumer-bookings-list-rpc.md` | One appended decision-log row noting this follow-up was cut (additive only; no existing row touched) | `Refs: TKT-307b` (cut commit) |
| `docs/sessions/2026-11-06.md` | Session-log section for this cut | `Refs: TKT-307b` (cut commit) |

## Risks / open questions

- **307a contract drift:** this ticket codes against the wire shape as pinned in TKT-307a. If 307a amends the projection or pagination during implementation, this ticket must be amended by superseding decision row before any fetch code lands — the start gate in Plan step 1 exists for exactly this.
- **Display-name follow-up:** `providerDisplayName` shows the raw `provider_id` (interim). A ruled catalogue join (if product wants display names) is a named follow-up ticket with its own data source — not absorbed here, and the page's avatar initials will look like id fragments until it lands.
- **Internal cursor looping vs. paged UX:** the adapter returns the full history in one array. If product later wants "Load more", that is a deliberate seam-signature change plus UI — a separate ticket, not an extension smuggled into this one.
- **Unknown-status posture:** a single unruled status fails the whole list load. That is the pinned fail-closed choice; if product wants row-level tolerance later, it needs its own ruling and ticket.
