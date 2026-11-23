<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Web adapter wiring — listBookings real fetch against GET /v1/bookings + pinned-entry mapping

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, booking
- **Status:** open
- **Responsible agent:** frontend-lead (dispatch next action; implementation pending promotion)
- **Agents (lifecycle):** frontend-doc (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`

## Goal

The **one unified `/bookings` page for all C-side actors** (`c.consumer`, `c.provider`, `c.independent`) shows the signed-in actor's real bookings, with role-appropriate scoping and display inside that single surface — no separate provider page, no role-based redirect. When this ticket is done, `listBookings` in `apps/web/src/lib/booking/list-bookings.ts` stops throwing 501 `bookings_list_not_ruled` and instead fetches `GET /v1/bookings` (browser path `/api/v1/bookings` — the gateway's `api` global prefix plus the `v1/bookings` controller route ruled by [TKT-307a](TKT-307a-consumer-bookings-list-rpc.md), now `done`), follows cursor pagination to exhaustion, maps each `{ booking_id, provider_id, status, slot_start_utc, slot_end_utc }` row onto the pinned `BookingListEntry` shape from [TKT-307](TKT-307-calendar-bookings-list.md), and the page's existing loading / error / empty states render from real responses for whichever C-side actor is signed in — with `provider_id` shown verbatim as the interim provider label until a display-name catalog join lands. Actor scoping (the consumer's own rows, the provider's org rows, the independent's schema rows) is resolved **server-side from the bearer JWT** by the widened list read; this ticket adds no client-side role field and no second page. Web wiring is start-gated on the **backend list-widening child (to be cut under TKT-307 on user dispatch)** — see `## Prerequisites`.

## Background / context

Parent [TKT-307](TKT-307-calendar-bookings-list.md) (`open`, P3) built the unified `/bookings` page against the seam `listBookings(bearer: string | null): Promise<BookingListEntry[]>` in [apps/web/src/lib/booking/list-bookings.ts](../../apps/web/src/lib/booking/list-bookings.ts), whose production body fails closed with 501 `bookings_list_not_ruled` because no consumer-scoped list RPC existed at cut time. Backend sibling [TKT-307a](TKT-307a-consumer-bookings-list-rpc.md) is now **`done`** (closed at `83ad7c8bc`) and rules that RPC (proto `ListBookings` → `Service.List` → gRPC adapter → `GET /v1/bookings` gateway route returning `{ bookings: [{ booking_id, provider_id, status, slot_start_utc, slot_end_utc, created_at }], next_cursor }`). It deliberately scoped the read to `RoleConsumer` only (`Service.List` denies `c.Role != RoleConsumer` at `apps/core/internal/booking/list.go:112`; the adapter's role pick uses `pickConsumerRole` at `apps/core/internal/server/booking_grpc.go:348-354`) and explicitly left web adapter wiring out of scope — but did not cut the follow-up web ticket. On **2026-11-23** the user ruled verbatim: "the bookings list page should be unified for all C-side actors" — one page serving `c.consumer`, `c.provider`, and `c.independent` with role-appropriate data scoping and display inside it. That ruling makes the consumer-only backend read a **named prerequisite**: the **backend list-widening child (to be cut under TKT-307 on user dispatch)** must widen `ListBookings` to admit all three C-side roles with correct own-data scoping before any fetch code lands (see `## Prerequisites` and Plan step 1). The web follow-up gap is this ticket: the parent's Plan step 3 ("wire the real fetch once step 2 lands") with no owner. Verified at cut time: the web transport discipline is `gatewayBase()` + `/api/v1` + `JourneyApiError` mapping in [apps/web/src/lib/booking/api.ts](../../apps/web/src/lib/booking/api.ts) (`bookingRequest`, module-private) and [apps/web/src/lib/tenant-journey/api.ts](../../apps/web/src/lib/tenant-journey/api.ts) (exported `gatewayBase`); the gateway serves `@Controller('v1/bookings')` under the `api` global prefix ([apps/gateway/src/booking/booking.controller.ts](../../apps/gateway/src/booking/booking.controller.ts)), so the browser-visible URL is `/api/v1/bookings` while TKT-307a names the same route controller-relative as `GET /v1/bookings`.

## Scope

- In scope:
  - `apps/web/src/lib/booking/list-bookings.ts`: replace the fail-closed `listBookings` body with the real cursor-paginated fetch, the wire-row → `BookingListEntry` mapping, and fail-closed validation (see Implementation details). The pinned signature `listBookings(bearer: string | null): Promise<BookingListEntry[]>` and the `BookingListEntry` / `BookingFilter` / `BookingView` types stay unchanged. The bearer is the signed-in C-side actor's; the adapter sends it unchanged and adds no role/actor field.
  - `apps/web/src/app/bookings/page.tsx`: minimal edits only — the service badge renders only when `serviceLabel` is non-empty (interim: always empty, see Decision log). The existing loading (`role="status"`), error (`role="alert"` + Retry), and dashed empty (`aria-label="Empty state"`) states stay as built by TKT-307; this ticket proves them against real fetch outcomes for whichever C-side actor is signed in and does not re-design them.
  - New spec `apps/web/src/lib/booking/list-bookings.spec.ts` (fetch-mocked: single page, cursor concatenation, loop guard, malformed-body fail-closed, unknown-status fail-closed, empty list) and page-spec additions proving error/empty/loading against the real adapter outcomes (existing stubs at the seam stay only where they pin page-only behavior).
- Out of scope / non-goals:
  - No proto, core, gateway, or any non-web change in this ticket: the listing RPC and its wire shape belong to [TKT-307a](TKT-307a-consumer-bookings-list-rpc.md) (`done`), and widening it to all C-side roles belongs to the **backend list-widening child (to be cut under TKT-307 on user dispatch)** — a named prerequisite, not this ticket's work. If the pinned-widened contract differs from the shape below, this ticket is amended by superseding decision row, never silently drifted.
  - No second page, no per-role route, no role-based redirect: one unified `/bookings` page serves `c.consumer`, `c.provider`, and `c.independent`; role governs server-side row scoping and display *inside* the page, never which page an actor may open. Non-C-side b1/b2 admins remain out of scope (2026-11-23 ruling).
  - No provider display-name / service-label catalog join: `providerDisplayName` is the interim `provider_id` verbatim and `serviceLabel` is empty (see Decision log). A ruled catalog source is a named follow-up with product, not invented here.
  - No pagination UI (no "Load more" button, no page-size control): the adapter follows the cursor internally and returns the full entry array, preserving the pinned seam signature.
  - No change to `filterBookings` / `statusLabel` semantics, filter/view vocabulary, or the C3 `/booking` create flow — consumed as-is.
  - No status vocabulary expansion: statuses outside the pinned `BookingStatus` set fail closed (see Implementation details).

**Boundary (interface consumed):** this ticket consumes the **widened** `GET /v1/bookings` contract — TKT-307a's landed wire contract as widened by the **backend list-widening child (to be cut under TKT-307 on user dispatch)** (request: `cursor` + `page_size` query params, no caller-supplied scope; response: `{ bookings: [{ booking_id, provider_id, status, slot_start_utc, slot_end_utc, created_at }], next_cursor }`, snake_case wire keys). Scope is server-derived from the bearer JWT by the caller's C-side role: `c.consumer` → `ConsumerID`, `c.provider` → `ProviderID`/org, `c.independent` → the `ind_{provider_id}` schema. This ticket's half: the fetch, cursor loop, validation, mapping onto `BookingListEntry`, and the unified page's state rendering from real outcomes for any C-side actor. Backend half: the RPC and every layer below the gateway (TKT-307a's landed slice plus the widening child). The mapping from the REST projection to `BookingListEntry` (including the interim display-name handling) is this ticket's decision, pinned below — it is not left to implementer discretion.

## Implementation details

- **Fetch (pinned):** in `list-bookings.ts`, import `gatewayBase` from `../tenant-journey/api` (the shared foundation, same import `api.ts` uses — no second origin). Request URL: `` `${gatewayBase()}/api/v1/bookings` `` plus `URLSearchParams` with `cursor` (omitted on the first page) and `page_size=100` (the TKT-307a clamp maximum; the server defaults/clamps regardless). Method GET. If `bearer` is non-null, `Authorization: Bearer <bearer>`; if null, the header is omitted (the gateway's 401 envelope then surfaces as the page error state — the client never fabricates an identity). No `Idempotency-Key` (GET; the booking discipline attaches it only to POST). The bearer is the signed-in C-side actor's token; the server derives role and row scope from it, so no client-side role/actor field is added to the request and the fetch is identical for `c.consumer`, `c.provider`, and `c.independent`.
- **Error mapping (pinned, mirrors `bookingRequest` in `api.ts`):** network failure → `JourneyApiError('gateway_unreachable', ..., 0)`; non-OK status → `JourneyApiError` with the envelope `code`/`message` when present, else `unexpected_error` / `Request failed (<status>)`, carrying the envelope `request_id` when present. A 200 whose body is not `{ bookings: array, next_cursor: string }` (missing/wrong-typed `bookings`, or a row missing `booking_id` / `provider_id` / `status` / `slot_start_utc` / `slot_end_utc`) fails closed with `JourneyApiError('invalid_bookings_list_response', 'Bookings list is unavailable.', 502)` — never a partial or guessed entry list.
- **Cursor loop (pinned):** `let cursor = ''; let nextCursor = 'initial'`-style loop: fetch, append mapped entries, read `next_cursor`; stop when `next_cursor` is `''` (or absent), or when it equals the cursor just used (loop guard — a repeated cursor ends pagination instead of looping forever). Return the concatenated entries in wire order (`slot_start_utc DESC, id ASC` from the server; the client does not re-sort).
- **Mapping (pinned, wire → entry):** `booking_id` → `id`; `provider_id` → `providerDisplayName` verbatim (interim id-as-name, see Decision log); `slot_start_utc` → `slotStartUtc`; `slot_end_utc` → `slotEndUtc`; `status` → `status` after validation (next bullet); `created_at` is read but not carried (the pinned entry has no field for it). `serviceLabel` is `''` (no catalog source on this path). The same mapping applies to every C-side actor: the widened RPC scopes rows server-side from the bearer, so no role-specific wire field enters this entry and the unified page renders the same pinned card/filter/chip vocabulary for `c.consumer`, `c.provider`, and `c.independent`.
- **Status validation (pinned):** map-time, call the existing `statusLabel(status)` and discard its result: any status outside the pinned set throws `JourneyApiError('unmapped_booking_status', ...)` from `statusLabel` itself, failing the whole fetch closed. The page therefore never renders an entry whose chip it cannot label (TKT-307's fail-closed chip rule, enforced at the adapter instead of mid-render).
- **Page edit (pinned, the only `page.tsx` change):** render the service badge only when non-empty — `{entry.serviceLabel && (<span ...>{entry.serviceLabel}</span>)}` — so the interim empty label shows no empty violet pill. Filter predicates, view toggle, avatar initials (derived from the display name as today), loading/error/empty blocks, and the generic catch message stay untouched.
- **Specs (pinned):** `list-bookings.spec.ts` mocks `global.fetch` (the established booking-lane spec pattern, e.g. `create-booking.spec.ts`): (1) single page, `next_cursor: ''` → returns mapped entries, asserts URL contains `/api/v1/bookings` and `page_size=100`, bearer header present; (2) two pages (`next_cursor: 'c1'` then `''`) → concatenated in order, second request carries `cursor=c1`; (3) repeated cursor (second response echoes `c1`) → resolves without a third fetch; (4) non-array `bookings` → rejects `invalid_bookings_list_response`; (5) row with unknown status → rejects `unmapped_booking_status`; (6) `bookings: []` → resolves `[]`. Page-spec additions: fetch-rejection renders `role="alert"` (already pinned by TKT-307 B3 — extend to the real adapter rejection path), `bookings: []` renders the `Empty state` block, loading renders `role="status"`. Every fetch-mocked adapter case sends a bearer so server-side actor scoping is exercised through the pinned seam; no client role field exists to assert, and the page renders the same states for all three C-side actors.

## Prerequisites

- **WHAT:** the **backend list-widening child (to be cut under TKT-307 on user dispatch)** — no ticket number exists yet, so none is invented here. It widens the landed TKT-307a `ListBookings` read from consumer-only to all C-side actors: the adapter's `pickConsumerRole` at `apps/core/internal/server/booking_grpc.go:348-354` and the service's `c.Role != RoleConsumer` deny at `apps/core/internal/booking/list.go:112` must admit `c.consumer`, `c.provider`, and `c.independent`, scoping each caller to its own rows (`ConsumerID`; `ProviderID`/org; `ind_{provider_id}` schema). The REST wire shape pinned above must remain valid for the web mapper.
- **HOW:** the owning backend lane cuts/dispatches that child under TKT-307 on explicit user dispatch; this ticket does not create it. The start gate (Plan step 1) verifies the widening has landed with `grep -c 'c.Role != RoleConsumer' apps/core/internal/booking/list.go` returning 0 and the three-role gate present, plus TKT-307a's landed markers (`git log --oneline -1 83ad7c8bc` resolves, `grep -c 'ListBookings' proto/csprng/booking/v1/booking.proto` ≥ 3, gateway `GET /v1/bookings` route present).
- **WHO:** the backend lane owning the widening child (dispatched by the user under TKT-307); this ticket's frontend-dev lane consumes it, never implements it.
- **STOP LINE:** if the widening has not landed, or the wire shape differs from the pinned-widened contract, record the command output in `## Verification` and **stop** — do not write fetch code against a consumer-only or drifted contract, do not improvise a client-side role scope, and do not open a substitute ticket; amend this ticket by superseding decision row and wait for the named child.

## Plan

1. Start gate (STOP LINE): confirm [TKT-307a](TKT-307a-consumer-bookings-list-rpc.md) has landed (`git log --oneline -1 83ad7c8bc` resolves; `grep -c 'ListBookings' proto/csprng/booking/v1/booking.proto` ≥ 3; gateway `GET /v1/bookings` route present) **and** the **backend list-widening child (to be cut under TKT-307 on user dispatch)** has landed with the unified C-side contract (`grep -c 'c.Role != RoleConsumer' apps/core/internal/booking/list.go` returns 0; the role gate admits `c.consumer`, `c.provider`, and `c.independent`). If either check fails, or the pinned wire shape differs, record the output in `## Verification` and STOP — no fetch code is written against a consumer-only or drifted contract; amend this ticket by superseding decision row instead.
2. frontend-dev: implement per Implementation details — replace the `listBookings` body, page badge conditional, new `list-bookings.spec.ts`, page-spec additions; run the ACs verbatim and paste evidence in `## Verification`.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite (`cd apps/web && npx jest --runTestsByPath src/lib/booking/list-bookings.spec.ts src/app/bookings/page.spec.tsx --silent` — exact paths, so a missing adapter spec fails instead of passing behind `page.spec.tsx`), run static analysis (`cd apps/web && bunx tsc --noEmit -p tsconfig.json` and `bunx eslint <touched web paths>`, per the canonical Bun package-manager ruling), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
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
| 2026-11-23 | **One unified `/bookings` page for all C-side actors (parent TKT-307 ruling, verbatim): "the bookings list page should be unified for all C-side actors".** This supersedes the consumer-only framing of every row above: Goal, Background, Scope/Boundary, Risks and this log's rationale now describe one page serving `c.consumer`, `c.provider`, and `c.independent` with role-appropriate scoping and display inside it — not a consumer page plus a future provider page. | User ruling of 2026-11-23; product owns surface inventory and the C-side audience taxonomy (one audience — the consumer/invocation layer — per ADR-004a `matrix.go:35-44`, `:122`). One surface means one place to fix bugs and one contract to hold; a per-role page would drift in filters, cards and status vocabulary. Grounded in the tree: the landed `ListBookings` is consumer-only (`pickConsumerRole` at `booking_grpc.go:348-354`, `Service.List` `c.Role != RoleConsumer` deny at `list.go:112`), so the ruling widens the backend contract, not the surface count. The web fetch URL and wire shape are unchanged; actor scoping stays server-side from the bearer JWT. The widening is therefore a named prerequisite child under TKT-307 (dispatched by the user), with a stop line in `## Prerequisites` and Plan step 1. | Separate provider bookings page (rejected: two surfaces would drift; ruling says one). Consumer-only page (rejected: excludes `c.provider` and `c.independent`, contradicts the ruling). Role-gated page or a per-role door (rejected: role governs data scoping and display inside the one page; no C-side actor is redirected away; non-C-side b1/b2 admins remain out of scope). Backend widening inside this ticket (rejected: frontend lane, second scope and close bar — it is the named prerequisite child under TKT-307, not this ticket's work). |
| 2026-11-23 | Record the promotion pre-flight pass-1 verdict by addition: both read-only lanes returned HOLD; the merged fix set was verified at HEAD `2a6e2b47` and landed as `96490e19`, with Status left `draft` and no AC ticked. The verdict and its commands had lived only in `## Verification`. | The fix set retired the vacuous-green AC9 (existence bar AC9 + six-behavior minimum AC9a + exact-path run AC9b), re-anchored stale TKT-307a background metadata, anchored AC3 on the literal fetch expression, switched AC10/AC11 to bunx, folded the 2026-11-23 unified-page ruling by addition, and updated the parent subticket map (307a cell draft → done). Every prior Decision-log row was left byte-identical; this row only adds the lifecycle record. | Rewriting or reordering existing Decision-log rows (rejected: decision logs are append-only — new dated rows supersede, never rewrite). Flipping Status to `open` or ticking ACs here (rejected: a fresh unprimed dual-lane re-review at one HEAD is still owed; this fix set does not license promotion). |
| 2026-11-23 | **Draft-to-open auto-promotion:** flip `Status` from `draft` to `open` after promotion pre-flight pass 3 returned ACCEPT from both read-only roster lanes at HEAD `b5b13490` — frontend-qa technical lane: all 16 AC pass bars sound and non-vacuous, implementation-detail grade A; project-manager lifecycle lane: no DEFECT. Full pass history: pass 1 both lanes HOLD → merged fix verified at HEAD `2a6e2b47` and landed as `96490e19`; pass 2 technical ACCEPT, lifecycle HOLD on two doc claims → fix landed as `b5b13490`; pass 3 both lanes ACCEPT at `b5b13490`. Per the 2026-11-14 standing auto-promotion ruling, this same commit carries the flip, the README index row mirror, and this record. | Both halves ACCEPT at one HEAD is the promotion criterion (TKT-258); each half re-read the full HEAD after every fold, and pass 3 is clean. The flip changes lifecycle status only — it does not authorize implementation dispatch (the user's separate explicit ruling), does not move ADR acceptance (user-only), and does not tick ACs (close bars met at QA close). `## Requirements` is absent on this pre-2026-11-18 ticket and is owed at dispatch, not in this promotion commit. | Flipping to `in-progress` or dispatching the build here (rejected: dispatch remains the user's separate ruling, and `open` is the correct stage on all-ACCEPT with dispatch pending). Ticking ACs now (rejected: they are close bars, met and evidenced at QA close). Rewriting prior Decision-log rows or session logs (rejected: append-only). Adding `## Requirements` in this promotion commit (rejected: owed at dispatch, not promotion). |
| 2026-11-23 | **Implementation landed (frontend-dev, this row by addition).** Re-verified the start gate first (`grep -c 'c.Role != RoleConsumer' apps/core/internal/booking/list.go` = 0; `isCSideListRole` present at `list.go:95`, `ListByProvider` at `:141`). Replaced the fail-closed `listBookings` body with the real cursor-paginated `GET /api/v1/bookings` fetch via the shared `gatewayBase()` origin, `JourneyApiError` mapping mirrored from `bookingRequest`, wire-row → `BookingListEntry` mapping (`booking_id` → `id`; `provider_id` → `providerDisplayName` verbatim; `status` validated at map time via `statusLabel`), the repeated-cursor loop guard, and the `invalid_bookings_list_response` 502 body guard. The only page edit is the `{entry.serviceLabel && …}` badge conditional; loading/error/empty blocks are untouched. Added the six fetch-mocked adapter cases plus one badge-conditional page case. Extended the existing narrow TKT-051e `.spec.ts` exception list in the repo-root `eslint.config.mjs` with the new spec path. | Every behavior is pinned by the ticket's Implementation details and AC1–AC14; the fetch URL, wire keys and interim id-as-name mapping are unchanged by the widening, so no contract decision was invented. The eslint exception is the documented, established remedy for a pre-existing config fault (`apps/web/tsconfig.json` excludes `src/**/*.spec.ts`, which makes typescript-eslint's projectService fail every such spec); without it AC11 cannot pass on the required path, and the change is two path entries in an existing allow-list — no rule is weakened for any other file. Status stays `open` and no AC is ticked: dispatch, QA code review (`A` floor) and close remain with the lead per the supervisor's instruction. | Client-side role field or a second page (rejected: server derives scope from the bearer; one unified C-side surface). Partial/empty entry list on a bad row (rejected: fail-closed). Exporting `bookingRequest` or hardcoding an origin (rejected: founder/booking lane ownership and the no-second-origin rule). Renaming the spec to `.spec.tsx` to dodge the lint fault (rejected: AC9/AC9a/AC9b pin the exact `.ts` path). Editing `apps/web/tsconfig.json` to include specs (rejected: would change `tsc --noEmit` behavior for the whole app; the narrow lint allow-list is the established pattern). |

## Acceptance criteria

- [ ] AC1 — `node scripts/gate-ticket-uniqueness.mjs` exits 0 with `VERDICT: PASS` (numeric ID 307 maps to exactly one non-lettered file; TKT-307a and TKT-307b are lettered children, excluded by design).
- [ ] AC2 — `grep -c 'bookings_list_not_ruled' apps/web/src/lib/booking/list-bookings.ts` returns 0 (the fail-closed body is gone).
- [ ] AC3 — `grep -cF '${gatewayBase()}/api/v1/bookings' apps/web/src/lib/booking/list-bookings.ts` returns ≥ 1 (the actual fetch URL expression, not the header comment that matched the old grep, targets the gateway route's browser path; AC9a's adapter spec proves it executes — Specs item 1 asserts the request URL contains `/api/v1/bookings` and `page_size=100`).
- [ ] AC4 — `grep -c 'nextCursor' apps/web/src/lib/booking/list-bookings.ts` returns ≥ 3 (cursor loop variable, assignment from `next_cursor`, stop condition).
- [ ] AC5 — `grep -c 'provider_id' apps/web/src/lib/booking/list-bookings.ts` returns ≥ 1 (interim display-name mapping present).
- [ ] AC6 — `grep -c 'booking_id' apps/web/src/lib/booking/list-bookings.ts` returns ≥ 1 (wire key consumed, not guessed).
- [ ] AC7 — `grep -c 'invalid_bookings_list_response' apps/web/src/lib/booking/list-bookings.ts` returns ≥ 1 (malformed-body fail-closed code pinned).
- [ ] AC8 — `grep -c 'serviceLabel &&' apps/web/src/app/bookings/page.tsx` returns 1 (service badge renders only when non-empty).
- [ ] AC9 — `test -f apps/web/src/lib/booking/list-bookings.spec.ts` exits 0 (explicit adapter-spec existence bar: blocks the vacuous green where a missing spec is silently skipped and `page.spec.tsx` alone satisfies the run).
- [ ] AC9a — `cd apps/web && npx jest --runTestsByPath src/lib/booking/list-bookings.spec.ts --silent` exits 0 with `Tests:` ≥ 6 passed and 0 failed (positive-assertion minimum for the six adapter behaviors: single page, two-page concatenation, repeated-cursor guard, malformed body, unknown status, empty list — each must run and pass; a stubbed or empty spec cannot satisfy this).
- [ ] AC9b — `cd apps/web && npx jest --runTestsByPath src/lib/booking/list-bookings.spec.ts src/app/bookings/page.spec.tsx --silent` exits 0 with `Test Suites: 2 passed, 2 total`, `Tests:` ≥ 10 passed and 0 failed (adapter six plus the page's four existing cases: loading, error+retry, empty state, tabs/toggle).
- [ ] AC10 — `cd apps/web && bunx tsc --noEmit -p tsconfig.json` exits 0 with no TypeScript diagnostics (canonical Bun runner; the `.npmrc:1` `package-manager` warning is npx-only noise, not a diagnostic).
- [ ] AC11 — `cd apps/web && bunx eslint src/lib/booking/list-bookings.ts src/lib/booking/list-bookings.spec.ts src/app/bookings/page.tsx src/app/bookings/page.spec.tsx` exits 0 with no TypeScript/eslint diagnostics (canonical Bun runner; no npm config warning).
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

### Promotion pre-flight pass-1 fix set (2026-11-23) — lane findings re-verified at HEAD 2a6e2b47

Both read-only lanes returned HOLD on pass 1. The merged fix set was verified against HEAD before being written; no AC was ticked and Status stays `draft`.

```
# Technical fix 1 — the old AC9 was vacuous: the adapter spec does not exist at HEAD,
# yet the positional-path jest run passed on page.spec.tsx alone.
git ls-tree -r HEAD -- apps/web/src/lib/booking/list-bookings.spec.ts → empty (missing at HEAD)
cd apps/web && npx jest src/lib/booking/list-bookings.spec.ts src/app/bookings/page.spec.tsx --silent
  → Test Suites: 1 passed, Tests: 4 passed (VACUOUS GREEN — old AC9 form retired)
cd apps/web && npx jest --runTestsByPath src/lib/booking/list-bookings.spec.ts src/app/bookings/page.spec.tsx --silent
  → Test Suites: 1 failed, 1 passed; ENOENT adapter spec (NON-VACUOUS — new AC9b form)
# Fix: AC9 existence bar + AC9a six-behavior minimum + AC9b exact-path run.

# Technical fix 2 — background metadata was stale: TKT-307a is done, not draft.
git log --oneline -1 83ad7c8bc → "docs(tickets): close TKT-307a done after FINAL doc-integrity PASS"

# Technical fix 3 — old AC3 grep matched only the header comment, not the fetch.
git show HEAD:apps/web/src/lib/booking/list-bookings.ts | grep -n '/api/v1/bookings'
  → line 7 only (module header comment); no fetch expression at HEAD
# Fix: AC3 anchors on the literal '${gatewayBase()}/api/v1/bookings' fetch expression.

# Technical fix 4 — npx emits the npm noise below from .npmrc:1.
npx jest ... → npm warn Unknown project config "package-manager" ... (noise, not a diagnostic)
cd apps/web && bunx tsc --noEmit -p tsconfig.json → exit 0, no TypeScript diagnostics
# Fix: AC10/AC11 use bunx and say "no TypeScript/eslint diagnostics" (US English).

# Lifecycle fix 5/6 — one dated decision-log row records the 2026-11-23 unified-page
# ruling by addition; Goal/Background/Scope/Boundary/Risks now name one page for all
# C-side actors and the backend list-widening child as a named prerequisite with a stop line.
git show HEAD:apps/core/internal/server/booking_grpc.go | sed -n '348,354p' → pickConsumerRole gate
git show HEAD:apps/core/internal/booking/list.go | sed -n '112,116p' → c.Role != RoleConsumer deny

# Lifecycle fix 7 — AC2–AC8 re-examined against the pinned-widened contract: the URL and
# wire keys are unchanged by the widening (role scope is server-derived from the bearer),
# so only AC3 and AC9–AC11 were re-anchored; no consumer-only assertion remains.

# Lifecycle fix 9 — narrow parent-map staleness (separate file): TKT-307a cell draft → done.

# Gates at the fix HEAD (all REGRESSION=0; no new finding from either ticket path):
node scripts/gate-doc-integrity.mjs --quiet          → exit 0, REGRESSION=0, VERDICT: PASS
node scripts/gate-adr-review-integrity.mjs           → exit 0, REGRESSION=0, VERDICT: PASS
node scripts/gate-session-stamp-order.mjs            → exit 0, PASS
node scripts/gate-session-stamp-future.mjs           → exit 0, AHEAD=0
```

Migration policy: read and confirmed not engaged — read-only web adapter over an existing read contract, no schema/model/migration change (`docs/architecture/migration-policy.md` §0 out of scope).

### Implementation verification (2026-11-23, frontend-dev, all AC bars verbatim)

Start gate re-verified before code: `grep -c 'c.Role != RoleConsumer' apps/core/internal/booking/list.go` → `0`; `grep -c 'isCSideListRole' …` → `3` (`list.go:95,126`, `ListByProvider` at `:141`); widening landed at `8492850a0` (`Refs: TKT-307a`).

```
AC1  node scripts/gate-ticket-uniqueness.mjs
       → exit 0, "PASS — 645 ticket files, 377 unique numeric IDs, 0 duplicates", VERDICT: PASS
AC2  grep -c 'bookings_list_not_ruled' apps/web/src/lib/booking/list-bookings.ts       → 0 (grep exit 1 = no match; required count)
AC3  grep -cF '${gatewayBase()}/api/v1/bookings' …list-bookings.ts                     → 1
AC4  grep -c 'nextCursor' …list-bookings.ts                                            → 5
AC5  grep -c 'provider_id' …list-bookings.ts                                           → 3
AC6  grep -c 'booking_id' …list-bookings.ts                                            → 3
AC7  grep -c 'invalid_bookings_list_response' …list-bookings.ts                        → 1
AC8  grep -c 'serviceLabel &&' apps/web/src/app/bookings/page.tsx                      → 1
AC9  test -f apps/web/src/lib/booking/list-bookings.spec.ts                            → exit 0
AC12 grep -c 'role="status"' apps/web/src/app/bookings/page.tsx                        → 1
AC13 grep -c 'aria-label="Empty state"' apps/web/src/app/bookings/page.tsx             → 1

AC9a cd apps/web && npx jest --runTestsByPath src/lib/booking/list-bookings.spec.ts --silent
       → exit 0, Test Suites: 1 passed, 1 total; Tests: 6 passed, 6 total
       (six cases: single page + URL/page_size/bearer, two-page concat + cursor=c1,
        repeated-cursor guard = 2 fetches, non-array bookings → 502 invalid_bookings_list_response,
        unknown status → unmapped_booking_status, bookings: [] → [])
       npm warn "Unknown project config package-manager" is .npmrc noise, not a diagnostic (per AC10/AC11 wording).
AC9b cd apps/web && npx jest --runTestsByPath src/lib/booking/list-bookings.spec.ts src/app/bookings/page.spec.tsx --silent
       → exit 0, Test Suites: 2 passed, 2 total; Tests: 11 passed, 11 total
       (adapter six + page five: empty/tabs/toggle, filter+now boundary, error+retry, badge conditional)
AC10 cd apps/web && bunx tsc --noEmit -p tsconfig.json                                  → exit 0, no diagnostics
AC11 cd apps/web && bunx eslint src/lib/booking/list-bookings.ts src/lib/booking/list-bookings.spec.ts src/app/bookings/page.tsx src/app/bookings/page.spec.tsx
       → exit 0 after extending the existing narrow TKT-051e `.spec.ts` allow-list in root eslint.config.mjs
       (before: parsing error "not found by the project service" on the new spec — pre-existing config fault)
AC14 node scripts/gate-doc-integrity.mjs --quiet
       → exit 0, TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=302 PLACEHOLDER=1 UNDATED=1, VERDICT: PASS
       (re-run post-commit against the committed tree for the final close gate)
```

Repo-root gates at this tree (all clean):
```
node scripts/gate-adr-review-integrity.mjs      → exit 0, REGRESSION=0 HISTORICAL-DISCLOSED=31, VERDICT: PASS
node scripts/gate-session-stamp-order.mjs       → exit 0, PASS (2608 stamps pre-append / post-append ordered, 0 violations)
node scripts/gate-session-stamp-future.mjs      → exit 0, PASS (AHEAD=0)
go build ./apps/core/internal/booking/...       → exit 0 (contract source; no Go file in this slice)
go vet ./apps/core/internal/booking/...          → exit 0
go tool staticcheck -checks SA1019 ./apps/core/internal/booking/... ./apps/core/internal/server/... → exit 0
gofmt -l apps/core/internal/booking/list.go apps/core/internal/server/booking_grpc.go → empty
```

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
| `docs/tickets/TKT-307-calendar-bookings-list.md` | parent subticket map: 307a cell draft → done | `96490e19` (`Refs: TKT-307b`) |

## Risks / open questions

- **Widened-contract drift:** this ticket codes against the wire shape pinned in TKT-307a (`done`) as widened by the **backend list-widening child (to be cut under TKT-307 on user dispatch)**. If that child amends the projection, pagination, or role scoping, this ticket must be amended by superseding decision row before any fetch code lands — the start gate in Plan step 1 exists for exactly this.
- **Widening not yet cut:** no ticket number exists for the prerequisite, and none is invented here. If the user does not dispatch the backend list-widening child, this ticket stays `draft` and no fetch code is written; the stop line in `## Prerequisites` governs — no improvised client-side role scope, no substitute ticket.
- **Display-name follow-up:** `providerDisplayName` shows the raw `provider_id` (interim). A ruled catalog join (if product wants display names) is a named follow-up ticket with its own data source — not absorbed here, and the unified page's avatar initials will look like id fragments for every C-side actor until it lands.
- **Role-specific display distinctions:** the 2026-11-23 ruling puts role-appropriate display inside the one page. Any actor-specific label beyond the pinned card/filter/chip vocabulary needs its own ruling within that surface — it never becomes a second page or a per-role route.
- **Internal cursor looping vs. paged UX:** the adapter returns the full history in one array. If product later wants "Load more", that is a deliberate seam-signature change plus UI — a separate ticket, not an extension smuggled into this one.
- **Unknown-status posture:** a single unruled status fails the whole list load. That is the pinned fail-closed choice; if product wants row-level tolerance later, it needs its own ruling and ticket.
