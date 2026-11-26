<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Booking detail page with fail-closed live-session affordance

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, booking
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter only); frontend-lead (pre-flight technical, from the `frontend` tag); frontend-qa (pre-flight lifecycle, from the roster); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-26
- **Linked sessions:** `docs/sessions/2026-11-26.md`

## Goal

A consumer can open a per-booking detail page from `/bookings` that shows the booking's participants, status and slot window, with a visible **Start / Join live session** affordance that is disabled and explains why: no production writer for `tenant.sessions` exists yet. No session row is fabricated, no new endpoint is called, and no backend code changes.

## Requirements

- **R1 — Detail route.** Add `apps/web/src/app/bookings/[bookingId]/page.tsx`, linked from the existing list page, using the established `getBooking` and `fetchProviderPublic` helpers. Supersedes: none
- **R2 — Participants.** Render the provider's public display name and the consumer side (the authenticated "You", with the server-derived consumer id available but not presented as a lookup surface). No client-fabricated identity. Supersedes: none
- **R3 — Status and slot.** Render the canonical status label and UTC slot window from `BookingView`; unmapped statuses fail closed as today. Supersedes: none
- **R4 — Fail-closed live-session affordance.** Show a `Start / Join live session` button that is `disabled`, with an accessible explanation that live sessions are not yet available. It MUST NOT call any endpoint, mint a session, or navigate. Supersedes: none
- **R5 — Established client only.** All data comes from `apps/web/src/lib/booking/api.ts`; no hand-rolled `fetch`, no browser bearer, no token cache. Supersedes: none
- **R6 — Client-only scope.** No proto, Core, Gateway, schema, Temporal or session-writer change; the writer is TKT-207z under ADR-051 and remains a named handoff. Supersedes: none

## Background / context

Parent: [TKT-155](TKT-155-client-surface.md), client surface for the scheduling engine; [155b](TKT-155b-consumer-booking-ux.md) owns consumer booking UX. This is `155g`.

User ruling 2026-11-26: "there should be a detail page for each booking showing the participants, etc, then a button to start or join live session"; and, on scope, "Fail-closed affordance only".

The list page ([`bookings/page.tsx`](../../apps/web/src/app/bookings/page.tsx)) renders rows with `providerDisplayName` and a checkout link; a sibling dynamic route already exists at `bookings/[bookingId]/checkout/page.tsx`. `getBooking(bookingId): Promise<BookingView>` ([`api.ts:319`](../../apps/web/src/lib/booking/api.ts#L319)) and `fetchProviderPublic(providerId): Promise<ProviderPublicView>` with `displayName` ([`api.ts:374-387`](../../apps/web/src/lib/booking/api.ts#L374)) are the read surface.

`tenant.sessions` has no production writer: ADR-051 assigns it to a `LiveSessionWorkflow` and TKT-207z is still draft; `Confirm` never creates a session row. Therefore the button is a disabled affordance, not a dead link or a fake success.

## Scope

- In scope: the detail page component, its spec, one list-page link per row, ticket evidence.
- Out of scope: session creation, live-session API, backend/Gateway/Core changes, provider-key or CRK work, styling beyond existing design tokens.
- In scope (final-ruling amendment, appended 2026-11-26, original bullets retained): Core's anonymous-interceptor exclusion for the public provider read (`jwt_tenant_interceptor.go` and its test), the Bun query placeholder fix (`provider_grpc.go` and its test), the Gateway read projection and `@Public` spec pin, and ticket evidence. This supersedes by addition the original "backend/Gateway/Core changes" exclusion for those named paths only.
- Out of scope (final-ruling amendment, appended 2026-11-26): `proto`, schema and migrations, and unrelated Core packages. No proto, migration or unrelated Core path is landed under this ticket.

### Interface boundaries consumed

- `getBooking` / `fetchProviderPublic` / `statusLabel` — **owned by the web/client lane;** consumed unchanged.
- `BookingView` / `ProviderPublicView` — **owned by the booking transport lane;** read-only.
- `tenant.sessions` writer — **owned by TKT-207z under ADR-051;** this ticket neither calls nor implements it; named handoff only.

## Implementation details

- File: `apps/web/src/app/bookings/[bookingId]/page.tsx` ('use client' at the page boundary, matching sibling routes). Resolve `bookingId` with `useParams()` — the established pattern at `checkout/page.tsx:28,211-213`; a missing/empty id renders an error state and performs no fetch. Load `getBooking` and then `fetchProviderPublic(view.provider_id)`; show a deterministic loading/error state, never a fabricated participant.
- Header: provider `displayName`; consumer label "You" plus the opaque `consumer_id` shown as its **first 8 characters** only (never a lookup input or a full identifier); `statusLabel(view.status)`; and UTC rendering of `view.slot_start`/`view.slot_end` via `Intl.DateTimeFormat('en-US', { hour: 'numeric', minute: '2-digit', timeZone: 'UTC' })`. The module-local `formatTimeRange` in the list page uses local time and is explicitly NOT reused — R3 requires UTC. The named AC4 test asserts a UTC-formatted value with `timeZone: 'UTC'`.
- Affordance: `<button type="button" disabled aria-describedby="live-session-unavailable">Start / Join live session</button>` with a sibling `<p id="live-session-unavailable">Live sessions are not available yet.</p>`. No `onClick`, no router push, no API call. Accessible name from visible text.
- List link: add a native `Link` from each row to `/bookings/${encodeURIComponent(entry.id)}` in `apps/web/src/app/bookings/page.tsx`, keeping the existing "Continue to payment" action untouched.
- Named jest cases in `apps/web/src/app/bookings/[bookingId]/page.spec.tsx`: `Booking detail shows provider and consumer participants` (asserts the masked first-8-char consumer id and NO full id in the DOM), `Booking detail shows status and UTC slot` (asserts the UTC-formatted window), `Booking detail live-session button is disabled with explanation` (asserts `disabled`, accessible name and the explanation text; no click handler). Mock `getBooking` / `fetchProviderPublic`; no network.
- Existing `page.spec.tsx` for the list must stay green; add one named case `Booking list links to detail` asserting an anchor whose href is the bare booking id path (not `/checkout`). AC8 enforces the same distinction mechanically.

## Plan

1. Cut this ticket and run the two-lane draft pre-flight (`frontend-lead` from tag, `frontend-qa` from roster); flip `draft → open` with the README mirror in the same ACCEPT commit.
2. Implement the page, list link and named tests (owner: frontend-dev); commit with `Refs: TKT-155g`.
3. QA gate: jest with coverage, `tsc`/`eslint`, team-lead code review (`A` floor) recorded in `## Audit`.
4. Lead close-out: tick all ACs, cite commits and QA, flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-26 | Detail page shows a disabled live-session affordance instead of calling a session API | ADR-051 assigns `tenant.sessions` writing to a `LiveSessionWorkflow` that does not exist; TKT-207z is draft. A live button would either fail or fabricate a session row. | Calling a not-yet-existing endpoint (rejected: dead button); creating a session client-side (rejected: no writer and tenant-scope breach). |
| 2026-11-26 | Reuse `getBooking` + `fetchProviderPublic` rather than adding a detail endpoint | Both helpers already pin the read contract and entitlement behavior; a new endpoint would duplicate transport and authz. | New REST/gRPC route (rejected: out of scope and duplicate). |
| 2026-11-26 | Applied the dual pre-flight fix set: guarded negative bars, detail-vs-checkout link bar, UTC/params/mask pins | Both lanes found AC6/AC7 vacuous on a missing file and AC8 permanently green because its substring matched the pre-existing checkout href; the technical lane also found AC2 compound and UTC rendering left to drift toward local time. Fixed with `test -f` guards, a checkout-excluding grep count, split AC2a/2b, and explicit `Intl.DateTimeFormat` with `timeZone: 'UTC'`, `useParams()`, and an 8-char consumer mask. AC1–AC5/AC11 red at cut are deliverable-absent (§2a); AC9/AC10 green at cut are honest baseline notes. | Keeping the substring bar (rejected: cannot distinguish detail from checkout); reusing the list page's local-time `formatTimeRange` (rejected: violates R3's UTC pin); editing foreign TKT-353 (rejected: its scope-clarity REGRESSION is another lane's). |
| 2026-11-26 | Promote TKT-155g from draft to open on dual pre-flight ACCEPT at HEAD 3300675a60c963eb976873f6fe0fb28a32599a40 | Both read-only pre-flight halves returned ACCEPT at the same HEAD: the technical lane was frontend-lead (from the `frontend` tag), implementation-details grade A- with no fix set; the lifecycle lane was frontend-qa, with no blockers. The guarded-bar and UTC fixes already recorded above were in place at that HEAD, so every AC is mechanically checkable (negative bars fail closed on a missing file, AC8 excludes the pre-existing checkout href, AC2 is split, and UTC rendering is pinned against drift to local time). Per the standing draft-to-open auto-promotion ruling, the ticket `Status` and its README index row flip to `open` in the same commit as this record. ACs stay unticked, dispatch remains the user's explicit ruling, and ADR acceptance stays user-only. The 155g README row was pre-landed under a foreign `Refs: TKT-155f` commit; that attribution is deliberately left untouched as another lane's. | Keeping the ticket in draft (rejected: the auto-promotion directive requires the flip on all-ACCEPT at one HEAD); re-grading the two halves (rejected: the cutter does not re-grade and the verdicts are final); reverting to the unguarded negative bars and the original substring link bar (rejected: vacuous greens and detail-vs-checkout confusion); reusing the list page's local-time `formatTimeRange` (rejected: violates R3's UTC pin); re-attributing or rewriting the pre-landed README row to this ticket (rejected: foreign lane attribution must stand). |
| 2026-11-26 | Fix the live `/providers/undefined/public` defect by extending the Gateway read projection and failing closed in the detail page | Evidence: on the running dev stack a bookings-row click opened the detail page, which did not load; the Gateway answered `GET /providers/undefined/public` 502. Cause: `BookingController.readBooking` (`apps/gateway/src/booking/booking.controller.ts:455-459`) returned only `booking_id`, `status`, `created_at`, `booking_envelope`, while the web detail page (`apps/web/src/app/bookings/[bookingId]/page.tsx:66-67`) passed `view.provider_id` to `fetchProviderPublic`; the original spec mocked a fictional full `BookingView`, so 17/17 green tests never exercised the real wire shape. The fix adds `id`, `provider_id`, `slot_start`, `slot_end` (mapped from Core's `slotStartUtc`/`slotEndUtc`) to the read body, keeps the existing keys and envelope intact, and guards the detail page against a missing or empty provider id before any provider fetch. The read contract deliberately omits `consumer_id`, so the consumer-id mask now renders an empty suffix rather than crashing the ready state. New AC13-AC15 pin the body, the real-shape mock and the negative case; AC9's no-backend guard is narrowed to `apps/core`/`proto` because the Gateway read projection is now in scope. | Narrowing the page to the old read shape (rejected: R2/R3 require provider name and slot window, neither present in the old body); inventing a provider name/title in Gateway (rejected: Core's `BookingView` carries neither); adding `consumer_id` to the read body (rejected: Core's proto BookingView omits it by D6a/D18b); leaving the original full-view mock in place (rejected: that is the exact blind spot that shipped the defect). |
| 2026-11-26 | Keep `@Public()` on the gateway provider read; exclude `ProviderReadService_GetPublicProviderProfile` from Core's JWT-claims interceptor and attach the default tenant on BOTH context keys | User's final ruling after two superseded attempts. Root cause at `jwt_tenant_interceptor.go:418-438`: the public read is deliberately outside the enforced set, so the JWT interceptor passed it through without the anonymous branch's tenant context, while the handler (`provider_grpc.go:44-51`) degrades to the dev default only through `db.TenantIDFromContext` — an RLS key that branch never populated — so the read failed closed as `provider_read_error` (502). The fix joins the existing anonymous branch with the SAME fail-closed precedence (`DefaultTenantSlug` overrides the Host slug; absent or unresolvable slug attaches nothing and the handler denies generically) and additionally attaches the db/RLS key for THIS method only, leaving the three sibling RPCs' authz-only behavior byte-identical. The method stays OUT of the enforced set — adding it there would 401 every anonymous public read. Supersedes by addition the two unlanded attempts (middleware path exemption; removing `@Public()` and adding a browser bearer). | Gateway AuthMiddleware path exemption (rejected: opens a provider path-prefix hole and duplicates the decorator's intent); removing `@Public()` and adding a browser or BFF bearer (rejected: the BFF already attaches ONE bearer at `route.ts:85-87`, pinned by `route.spec.ts:149,178,189`, so it changes nothing and contradicts the anonymous-by-design contract); adding the RPC to the enforced set (rejected: 401s anonymous callers). |
| 2026-11-26 | Fix the live `GetPublicProviderProfile` 502 by switching both bun raw SELECTs from `$1` to `?` | After the final ruling the gateway detail still returned 502 with `13 INTERNAL: provider read failed: expected 1 arguments, got 0`. Verified cause: bun `NewRaw` formats `?` arguments into the SQL text and hands the driver zero bound parameters, so a literal `$1` is passed through to pgx with no arguments and pgx rejects it. Both the provider SELECT (`apps/core/internal/server/provider_grpc.go:69`) and the provider_settings SELECT (`:84`) carried `$1`. The fix changes only those two placeholders to `?`, keeping the explicit column lists, the same `db.NewRaw(..., providerID).Scan(...)` calls, and the fail-closed NotFound and default-slot logic byte-identical. A hermetic fake-driver case (`TestPublicProviderReadQueryUsesBunPlaceholders`) rejects any `$N` left in the prepared SQL, mirroring pgx; it fails with the exact live error shape on the old form and passes on the fix. | Passing `$1` through pgx directly (rejected: abandons bun's established raw-query seam and changes the adapter contract); switching to a typed bun Select model (rejected: wider than the two-line defect and would rewrite the explicit column lists); a source-grep-only test (rejected: weaker than the fake-DB seam already present in `provider_grpc_test.go`). |
| 2026-11-26 | REQUESTED-CHANGES repair: re-amend AC9 and `## Scope` by addition after the independent review (NO grade was issued) | The independent review row (`622a9e914`) recorded that preconditions 1-2 pass but the verbatim AC9 bar `test -z "$(git log --format='%H' --grep='Refs: TKT-155g' -- apps/core proto)"` exits 1: `git log` returns the final-ruling Core commits `c3c51be8` and `ca93528f`, deliberately landed under this ticket, while `## Scope` still declared Core out of scope. No grade was issued because the gate cannot start on a stale bar. The repair appends a final-ruling amendment to AC9 whose operative bar checks only `proto` (`test -z "$(git log --format='%H' --grep='Refs: TKT-155g' -- proto)" && echo OK`), appends scope bullets putting the named Core changes in scope and `proto`/migrations/unrelated Core packages out, and leaves every prior decision row and prior AC text byte-identical. AC17's placeholder case is added and ticked only against its green bar. | Rewriting AC9's stale bar in place (rejected: decision-log and prior AC text are append-only); closing or grading the ticket with AC9 exiting 1 (rejected: the review correctly withheld a grade); reopening a separate ticket for a document-only mismatch (rejected: the code fix is already landed and the bar is the sole defect). |
| 2026-11-26 | **Reopen `done` → `in-progress` on the user ruling that the media control plane in the Signal runtime is already built and works without a Temporal workflow: enable the Start / Join live-session entry on the booking detail page.** Supersedes R4, the disabled-affordance decision row, AC5 and AC6 as operative constraints by addition; those landed rows and boxes stay byte-identical. | Read-only trace: the actual live-session media seams are `done` — Signal room create-or-get / TURN mint-revoke (`TKT-207c`), durable JetStream room state (`TKT-207r`), tenant-scoped room key (`TKT-207w`), Core `IssueSessionTicket` (`TKT-207t`), Gateway route and web BFF (`TKT-207x`/`207y`), and the web call surface at `/session/[roomId]`. The button at `apps/web/src/app/bookings/[bookingId]/page.tsx:185-200` is a literal `disabled` attribute with no data predicate; the only reason recorded is the missing `tenant.sessions` business writer (`TKT-207z`, draft, ADR-051), which is not needed to start or join media. The user explicitly ruled that Temporal is not a prerequisite. | Keep the disabled affordance (rejected: contradicts the user ruling and the landed seams); implement TKT-207z first (rejected: the user ruled the Temporal workflow is prod hardening only, not a prerequisite to start or join); invent a new room/transport (rejected: existing session route + join-ticket seam already work). |
| 2026-11-26 | Room id for the enabled entry is the server-derived booking id from the ALREADY-FETCHED `getBooking` response (`detail.view.id`), passed through `encodeURIComponent` as the `/session/<roomId>` path segment | The booking detail read is the authoritative, entitlement-carrying source and already supplies `id`/`booking_id` on the wire (`booking.controller.ts:458-467`, `api.ts:165-181`, pinned by `BOOKING_WIRE` in the spec). There is no booking-to-room field to add and no new fetch, transport or room service to invent: the durable session surface is a URL-segment route (`/session/[roomId]`). No extra admission gate is added on the media path — the page's claim-scoped read already enforces booking access, and Core's join-ticket STANDING check is tenant + roles per ADR-022b D1/D8. **Residual recorded, not eliminated:** the room id remains client-derived, so the **intra-tenant squatting** residual of ADR-022b:91 stands (a principal of the same tenant can pre-create an id another principal later uses) — bounded by the tenant's own user set and the standing check, and explicitly not claimed as fixed here. | Deriving the room id from the URL param instead (rejected: the read response's server id is authoritative; the param is user-controlled); adding a booking-to-room wire field (rejected: no such field exists and the user asked for the smallest fix); minting a room id client-side or adding a room-creation call (rejected: the media plane already creates-or-gets rooms by id); gating on Temporal/TKT-207z (rejected: the user ruled the workflow is prod hardening only). |
| 2026-11-26 | Switch `fetchJoinTicket` to the REGISTERED web BFF `POST /api/rtc/join-ticket` behind the unchanged call interface | Verified cause: `fetchJoinTicket` called the Signal dev `/mint` GET, but that route is registered only under `CSPRNG_DEV_ISSUER=1` (`apps/signal/src/initializers/initialize_socketio.rs:11-16,203-207`), so a non-dev venue has no route to call; the registered path is the web BFF (`apps/web/src/app/api/rtc/join-ticket/route.ts:122-202`), which bridges the HttpOnly cookie to the gateway mint server-side. The public signature `(roomId, signalUrl)` is retained so `/session/[roomId]` and its injected deps stay byte-identical; a third OPTIONAL `peerId` argument is a hermetic-test seam, never reused across attempts. Each call POSTs `{ room_id, peer_id }` with `cache: 'no-store'` and a fresh `crypto.randomUUID()` peer handle (ADR-022b N-b uniqueness/entropy), refuses locally on an out-of-charset room id, and fails closed when a CSPRNG is unavailable — fresh-ticket-per-attempt semantics and the empty-auth-callback refusal are unchanged. | Keeping `/mint` with a dev fallback (rejected: it defeats the non-dev fix and would silently bind the wrong venue); requiring a browser bearer (rejected: the BFF owns the cookie→bearer hop and the browser must never hold it); dropping the `signalUrl` argument (rejected: would break the existing session call sites for no benefit); weakening the peer handle to a timestamp fallback (rejected: ADR-022b N-b pins entropy). |

## Reproduction

**Steps (2026-11-26 report).** On the booking detail page for a booking with a live session, the `Start / Join live session` control renders disabled with the copy `Live sessions are not available yet.` **Expected:** an enabled entry action to the already-landed durable session surface, gated only by the booking access the page already enforces. **Actual:** a hardcoded `disabled` attribute at `apps/web/src/app/bookings/[bookingId]/page.tsx:188`, driven by no status, role, env or API field; the page spec asserts `disabled === true` (`page.spec.tsx:117-139`). No live venue is contacted by this ticket's proof. **The fix:** replace the disabled button with a real navigation to the existing session surface, using the existing server-derived booking id as the tenant-scoped room id, and update the spec to assert the enabled navigation.

## Acceptance criteria

- [x] **AC1 — Detail page exists (R1).** Pass bar: `test -f 'apps/web/src/app/bookings/[bookingId]/page.tsx' && echo OK` → exit 0, output `OK`.
- [x] **AC2a — Booking read helper used (R1, R5).** Pass bar: `grep -Fq 'getBooking' 'apps/web/src/app/bookings/[bookingId]/page.tsx' && echo OK` → exit 0, output `OK`.
- [x] **AC2b — Provider read helper used (R1, R5).** Pass bar: `grep -Fq 'fetchProviderPublic' 'apps/web/src/app/bookings/[bookingId]/page.tsx' && echo OK` → exit 0, output `OK`.
- [x] **AC3 — Participants rendered (R2).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'Booking detail shows provider and consumer participants' --silent --json | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{const i=s.indexOf("{");const r=JSON.parse(s.slice(i));process.exit(r.numPassedTests===1?0:1)})'` → exit 0.
- [x] **AC4 — Status and slot rendered (R3).** Pass bar: same form with `-t 'Booking detail shows status and UTC slot'` → exit 0 with one passed test.
- [x] **AC5 — Live-session button disabled (R4).** Pass bar: same form with `-t 'Booking detail live-session button is disabled with explanation'` → exit 0 with one passed test.
- [x] **AC6 — No session call (R4).** Pass bar: `test -f 'apps/web/src/app/bookings/[bookingId]/page.tsx' && ! grep -rEnE '/sessions?|startSession|joinSession|createSession' 'apps/web/src/app/bookings/[bookingId]/page.tsx' && echo OK` → exit 0, output `OK`. The `test -f` guard prevents a vacuous green on a missing page.
- [x] **AC7 — No hand-rolled fetch or bearer (R5).** Pass bar: `test -f 'apps/web/src/app/bookings/[bookingId]/page.tsx' && ! grep -nE 'fetch\(|Authorization|getCachedToken' 'apps/web/src/app/bookings/[bookingId]/page.tsx' && echo OK` → exit 0, output `OK`. Same guard.
- [x] **AC8 — List links to detail, not checkout (R1).** Pass bar: `grep -F '/bookings/${encodeURIComponent(entry.id)}' apps/web/src/app/bookings/page.tsx | grep -vc '/checkout'` → exit 0, output `1`. The second grep discards the pre-existing `/checkout` href at `page.tsx:363`, so a substring match cannot green this bar; at cut the count is 0 and the command exits 1.
- [x] **AC9 — No backend surface (R6).** Pass bar: `test -z "$(git log --format='%H' --grep='Refs: TKT-155g' -- apps/core apps/gateway proto)" && echo OK` → exit 0, output `OK`. **Reopened-slice amendment (2026-11-26, appended not rewritten):** the live defect requires a Gateway read projection, now owned by AC13; the no-backend guard is therefore narrowed to `apps/core proto` — `test -z "$(git log --format='%H' --grep='Refs: TKT-155g' -- apps/core proto)" && echo OK` → exit 0, output `OK`. Verified at the reopened HEAD: no TKT-155g commit touches `apps/core` or `proto`. The original bar's text stands above as the record of the pre-reopen scope. **Final-ruling amendment (2026-11-26, appended not rewritten):** the final-ruling Core commits `c3c51be8` and `ca93528f` are intentionally in scope, so the OPERATIVE bar is now `test -z "$(git log --format='%H' --grep='Refs: TKT-155g' -- proto)" && echo OK` → exit 0, output `OK`. Core is IN scope by the final ruling (interceptor exclusion plus the bun placeholder fix); `apps/web` is not part of this last ruling; only `proto` is forbidden by this bar. This supersedes by addition the stale `apps/core proto` bar above, which is kept verbatim as history.
- [x] **AC10 — Web typecheck clean (R1-R6).** Pass bar: `cd apps/web && npx tsc --noEmit -p tsconfig.json` → exit 0 (npm project-config notice allowed).
- [x] **AC11 — Web lint clean (R1-R6).** Pass bar: `cd apps/web && npx eslint --quiet 'src/app/bookings/[bookingId]/page.tsx' src/app/bookings/page.tsx` → exit 0, no errors.
- [x] **AC13 — Gateway read body carries provider id and slot fields (reopened defect).** Pass bar: `cd apps/gateway && npx jest --config jest.config.ts --runTestsByPath src/booking/booking.controller.read.spec.ts src/booking/booking.read.http.spec.ts --silent --json | node -e '<indexOf("{") JSON guard; numPassedTestSuites===2 && numPassedTests===3>'` → exit 0; both exact-body `toEqual` assertions include `id`, `booking_id`, `provider_id`, `slot_start`, `slot_end` alongside the intact `status`, `created_at` and `booking_envelope` keys.
- [x] **AC14 — Detail spec mocks the real wire shape (reopened defect).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' --silent --json | node -e '<indexOf("{") JSON guard; numPassedTests===6>' && grep -Fq 'BOOKING_WIRE' 'src/app/bookings/[bookingId]/page.spec.tsx' && ! grep -Fq 'consumer_id:' 'src/app/bookings/[bookingId]/page.spec.tsx'` → exit 0. The mock is the Gateway read projection (no fictional full `BookingView`, no consumer id, no provider display name).
- [x] **AC15 — Missing provider id fails closed (reopened defect).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'Booking detail fails closed when provider id is missing' --silent --json | node -e '<indexOf("{") JSON guard; numPassedTests===1>'` → exit 0; the named case asserts `role="alert"`, zero `fetchProviderPublic` calls, and no rendered participant card or live-session button.
- [x] **AC16 — Core excludes the public provider read; `@Public()` retained (final ruling).** Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestPublicProviderReadAnonymousBranch|TestPublicProviderReadUnresolvedDefaultFailsClosed' -count=1` → exit 0, `ok github.com/csprng/core/internal/server`; AND `cd apps/gateway && npx jest --config jest.config.ts --runTestsByPath src/provider/provider.controller.spec.ts -t 'keeps @Public on GET' --silent --json | node -e '<indexOf("{") JSON guard; numPassedTests===1>'` → exit 0. The Core case asserts the method is OUT of the enforced set, passes with no JWT under `DefaultTenantSlug` (overriding a bogus Host slug), and attaches BOTH the authz identity and the db/RLS tenant keys; the fail-closed case attaches neither. The gateway case reads the controller source and asserts `@Get(':providerId/public')` is immediately followed by `@Public()`.
- [x] **AC17 — Bun placeholders in both provider raw reads (live-502 fix).** Pass bar: `cd apps/core && go build ./internal/server/... && go vet ./internal/server/... && go test ./internal/server/ -run 'TestPublicProviderReadQueryUsesBunPlaceholders|TestAnonymousMethodsIsClosed|TestPublicProviderReadAnonymousBranch|TestPublicProviderReadUnresolvedDefaultFailsClosed|TestProviderPublic' -count=1 -v` → exit 0, all named cases PASS. The fake driver in `provider_grpc_test.go` rejects any unbound `$N` in the prepared SQL, so the named `TestPublicProviderReadQueryUsesBunPlaceholders` case fails with `code = Internal desc = provider read failed: provider fake: expected arguments for $1, got 0` if either query reverts to `$1`; it is therefore not a vacuous green.
- [x] **AC18 — Enabled live-session entry on the detail page (reopened ruling; supersedes AC5 and AC6 by addition, their text and boxes stay byte-identical).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'Booking detail live-session entry navigates to the durable session' --silent --json | node -e '<indexOf("{") JSON guard; numPassedTests===1>' && grep -Fq '/session/' 'src/app/bookings/[bookingId]/page.tsx' && grep -Fq 'encodeURIComponent(detail.view.id)' 'src/app/bookings/[bookingId]/page.tsx' && ! grep -Fq 'Live sessions are not available yet.' 'src/app/bookings/[bookingId]/page.tsx' && echo OK` → exit 0, output `OK`. The named case asserts the control is an anchor with no `disabled` attribute, `href` targets `/session/<booking id>`, the "not available yet" copy is absent, and no extra read occurs. The two superseded bars are intentionally NOT re-run as gates: AC5's name no longer exists (`numPassedTests===0`, guard exits 1) and AC6's negative grep now matches the `/session/` href at `page.tsx:188` (exits 1). Their boxes remain ticked as landed history; AC18 is the operative bar.
- [x] **AC19 — Session href encodes the server booking id (reopened ruling).** Pass bar: same JSON form with `-t 'Booking detail encodes the server booking id in the session href'` → exit 0 with one passed test. The case sets `BOOKING_WIRE.id` to `room with spaces` and asserts `href === '/session/room%20with%20spaces'`. **AC14 count amendment (appended, not rewritten):** AC14's original `numPassedTests===6` guard now exits 1 because the detail spec has seven named cases after this fix; the operative full-spec bar is `numPassedTests===7` with `BOOKING_WIRE` present and no `consumer_id:`, and its verbatim output is recorded in `## Verification`.
- [x] **AC20 — Join ticket uses the registered BFF with a fresh peer handle (non-dev venue).** Pass bar: `cd apps/web && npx jest --runTestsByPath src/lib/rtc/join-ticket.spec.ts src/lib/rtc/join-ticket-reconnect.spec.ts --silent --json | node -e '<indexOf("{") JSON guard; numPassedTestSuites===2 && numPassedTests===4>' && grep -Fq 'fetch(JOIN_TICKET_BFF_PATH' src/lib/rtc/join-ticket.ts && ! grep -Fq '/mint?room=' src/lib/rtc/join-ticket.ts && echo OK` → exit 0, output `OK`. The hermetic cases pin the POST to `/api/rtc/join-ticket`, the `{ room_id, peer_id }` body with a fresh handle per attempt, `cache: 'no-store'`, the local charset refusal and the empty-auth callback on a refusal; no Signal dev route, server or browser bearer is contacted.

- [x] **AC21 — Enabled session anchor, no stale copy (testing gate; supersedes AC5/AC6 by addition).** Pass bar: `cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'Booking detail live-session entry navigates to the durable session' --silent --json | node -e '<indexOf("{") JSON guard; numPassedTests===1>' && grep -Fq '/session/${encodeURIComponent(detail.view.id)}' 'src/app/bookings/[bookingId]/page.tsx' && ! grep -Fq 'Live sessions are not available yet.' 'src/app/bookings/[bookingId]/page.tsx' && echo OK` → exit 0, output `OK` (single outcome). The named case asserts an `A` element with no `disabled` attribute whose `href` is `/session/<booking id>` and no "not available yet" copy; the two greps pin the same facts in source. AC5's disabled-case name no longer exists and AC6's negative grep now matches the session href, so both exit 1 by design; their text and ticks stay byte-identical and this bar is the operative replacement.
- [x] **AC22 — No stale disabled assertion; registered BFF with fresh peer (testing gate; supersedes AC14's stale count by addition).** Pass bar: `cd apps/web && ! grep -Fq 'disabled === true' 'src/app/bookings/[bookingId]/page.spec.tsx' && grep -Fq 'fetch(JOIN_TICKET_BFF_PATH' src/lib/rtc/join-ticket.ts && grep -Fq 'JSON.stringify({ room_id: roomId, peer_id: peerId })' src/lib/rtc/join-ticket.ts && ! grep -Fq '/mint?room=' src/lib/rtc/join-ticket.ts && grep -Fq 'randomUUID' src/lib/rtc/join-ticket.ts && npx jest --runTestsByPath src/lib/rtc/join-ticket.spec.ts src/lib/rtc/join-ticket-reconnect.spec.ts --silent --json | node -e '<indexOf("{") JSON guard; numPassedTestSuites===2 && numPassedTests===4>' && echo OK` → exit 0, output `OK`. The detail spec no longer asserts a disabled control; `fetchJoinTicket` POSTs the registered BFF path with `{ room_id, peer_id }`, never `/mint?room=`, and the fresh-CSPRNG peer per attempt is pinned both in source (`randomUUID`) and by the reconnect case's distinct peer-1/peer-2 bodies. AC14's original `numPassedTests===6` guard is stale (the spec now has seven cases) and is kept verbatim/checked; AC14B (`===7`) plus this bar are operative.
- [x] **AC23 — Corrected toolchain check (testing gate).** Pass bar: `cd apps/web && npx tsc --noEmit -p tsconfig.json && npx eslint --quiet 'src/app/bookings/[bookingId]/page.tsx' src/app/bookings/page.tsx src/lib/rtc/join-ticket.ts && cd .. && bunx nx test @csprng/web --testPathPatterns='src/app/bookings/|src/lib/rtc/join-ticket' --runInBand --silent --skip-nx-cache && echo OK` → exit 0, output `OK` (tsc emits only the permitted npm package-config notice; `nx` 5 suites / 32 tests). Scoped eslint is applied to the three production paths only — the two join-ticket `.spec.ts` files fail the repo-wide web `projectService` fault recorded in `## Verification` and are intentionally excluded here rather than "fixed" by this ticket.

## Verification

All 12 pass bars were run verbatim on 2026-11-26 at the working tree that became
commit `0a1a77b54882623077980d2df566b7f57836171e`. Outputs:

```
AC1  test -f 'apps/web/src/app/bookings/[bookingId]/page.tsx' && echo OK
     → OK (exit 0)
AC2a grep -Fq 'getBooking' 'apps/web/src/app/bookings/[bookingId]/page.tsx' && echo OK
     → OK (exit 0)
AC2b grep -Fq 'fetchProviderPublic' 'apps/web/src/app/bookings/[bookingId]/page.tsx' && echo OK
     → OK (exit 0)
AC3  npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' -t 'Booking detail shows provider and consumer participants' --silent --json | node -e '<indexOf("{") JSON guard; numPassedTests===1>'
     → Test Suites: 1 passed, 1 total; Tests: 4 skipped, 1 passed, 5 total (exit 0)
AC4  same form, -t 'Booking detail shows status and UTC slot'
     → Test Suites: 1 passed, 1 total; Tests: 4 skipped, 1 passed, 5 total (exit 0)
AC5  same form, -t 'Booking detail live-session button is disabled with explanation'
     → Test Suites: 1 passed, 1 total; Tests: 4 skipped, 1 passed, 5 total (exit 0)
AC6  test -f <page> && ! grep -rEnE '/sessions?|startSession|joinSession|createSession' <page> && echo OK
     → OK (exit 0)
AC7  test -f <page> && ! grep -nE 'fetch\(|Authorization|getCachedToken' <page> && echo OK
     → OK (exit 0)
AC8  grep -F '/bookings/${encodeURIComponent(entry.id)}' apps/web/src/app/bookings/page.tsx | grep -vc '/checkout'
     → 1 (exit 0)
AC9  test -z "$(git log --format='%H' --grep='Refs: TKT-155g' -- apps/core apps/gateway proto)" && echo OK
     → OK (exit 0)
AC10 cd apps/web && npx tsc --noEmit -p tsconfig.json
     → exit 0 (only the npm "Unknown project config package-manager" notice)
AC11 cd apps/web && npx eslint --quiet 'src/app/bookings/[bookingId]/page.tsx' src/app/bookings/page.tsx
     → exit 0, no errors
```

Additional gates run by the implementer:

```
npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' --silent
  → Test Suites: 1 passed, 1 total; Tests: 5 passed, 5 total (exit 0)
npx jest --runTestsByPath 'src/app/bookings/page.spec.tsx' --silent
  → Test Suites: 1 passed, 1 total; Tests: 12 passed, 12 total (exit 0)
npx eslint --quiet 'src/app/bookings/[bookingId]/page.spec.tsx' src/app/bookings/page.spec.tsx
  → exit 0, no errors
node scripts/gate-doc-integrity.mjs --quiet
  → REGRESSION=0, VERDICT: PASS (baseline, before ticket edit)
```

The full `apps/web` jest run is not green at this HEAD: 12 suites / 18 tests
fail in foreign slices (`booking/booking.spec.tsx`, `onboarding/organization`,
`provisional`, `NavMenu`, `lib/auth`, `lib/crk`, `lib/provisional`,
`lib/rtc/interim`, `lib/tenant-journey/api`). None of the two TKT-155g specs is
among them; both are green in isolation and in the full run. Reported as a
pre-existing/out-of-scope baseline, not fixed here.

### Reopened-slice verification (2026-11-26, appended)

All 15 AC bars were re-run after the fix and each exited 0 at the working tree
that became commit `6a0e5515e1eae57e28e074847e6d965db2619e75`:

```
AC1   test -f <detail page> && echo OK                       → OK (exit 0)
AC2a  grep -Fq 'getBooking' <detail page> && echo OK         → OK (exit 0)
AC2b  grep -Fq 'fetchProviderPublic' <detail page> && echo OK→ OK (exit 0)
AC3   named case 'Booking detail shows provider and consumer participants'
      → 1 suite passed, numPassedTests=1 (5 skipped, 6 total; exit 0)
AC4   named case 'Booking detail shows status and UTC slot'
      → 1 suite passed, numPassedTests=1 (exit 0)
AC5   named case 'Booking detail live-session button is disabled with explanation'
      → 1 suite passed, numPassedTests=1 (exit 0)
AC6   no session-call surface in the page, with test -f guard → OK (exit 0)
AC7   no fetch(/Authorization/getCachedToken, with guard      → OK (exit 0)
AC8   checkout-excluding link count                            → 1 (exit 0)
AC9   amended: no TKT-155g commit under apps/core or proto    → OK (exit 0)
AC10  cd apps/web && npx tsc --noEmit -p tsconfig.json        → exit 0
AC11  cd apps/web && npx eslint --quiet <two ticket paths>    → exit 0
AC13  gateway read specs (controller + HTTP), numPassedTestSuites=2,
      numPassedTests=3; exact bodies include provider_id/slot_start/slot_end
      and the intact envelope                                  → exit 0
AC14  detail spec 6/6 + BOOKING_WIRE grep + no 'consumer_id:' → exit 0
AC15  named case 'Booking detail fails closed when provider id is missing'
      → 1 suite passed, numPassedTests=1 (exit 0)
```

Additional gates:

```
cd apps/gateway && npx jest --config jest.config.ts --testPathPatterns='src/booking/' --silent
  → 10 suites / 48 tests passed (exit 0)
cd apps/gateway && npx tsc --noEmit -p tsconfig.app.json      → exit 0
cd apps/gateway && npx eslint --quiet <three touched paths>   → exit 0
cd apps/web && npx jest --runTestsByPath <detail spec> <list spec> --silent
  → 2 suites / 18 tests passed (exit 0; 17 original + 1 new negative case)
node scripts/gate-doc-integrity.mjs --quiet (before doc edit) → REGRESSION=0, VERDICT: PASS
```

Pre-existing/out-of-scope, reported only: `cd apps/gateway && npx tsc --noEmit -p
tsconfig.spec.json` reports errors in untouched foreign specs
(`src/discovery/dto.spec.ts`, `src/provider-journey/provider-journey.service.spec.ts`,
`src/tenant-journey/tenant-journey.registration.spec.ts`,
`src/booking/booking.controller.spec.ts`); none is in a path this slice touched,
and the app-config typecheck plus all gateway booking suites are green.

### Final-ruling verification (2026-11-26, appended)

The middleware-exemption and auth-header attempts were reverted in full before
this slice; `git diff` over `auth.middleware.ts`,
`auth.middleware.bootstrap.spec.ts`, `provider.controller.ts` and the earlier
version of `provider.controller.spec.ts` was empty at the point the Core
exclusion was applied. No browser-side bearer was added: the web detail page
already uses `fetchProviderPublic` -> `bookingRequest` -> the same-origin
`/api/booking` BFF, which attaches ONE server-side bearer
(`apps/web/src/app/api/booking/[...path]/route.ts:85-87`, already pinned by
`route.spec.ts:149,178,189`).

```
AC16 core   cd apps/core && go test ./internal/server/ -run
            'TestPublicProviderReadAnonymousBranch|TestPublicProviderReadUnresolvedDefaultFailsClosed' -count=1
            → ok github.com/csprng/core/internal/server 0.018s (exit 0)
AC16 gw     cd apps/gateway && npx jest --config jest.config.ts
            --runTestsByPath src/provider/provider.controller.spec.ts
            -t 'keeps @Public on GET' --silent --json
            → {"numPassedTests":1,"numTotalTests":7} (exit 0)
```

Additional gates:

```
cd apps/core && go test ./internal/server/ -run
  'TestPublicProviderRead|TestAcceptRedemptionAnonymousBranch|TestAnonymous|TestProviderJourneyEnforcedSet|TestEnforcedMethodSet' -count=1 -v
  → all listed tests PASS, including the existing SubmitEvidence /
    GetIntakeRequirements / AcceptRedemption anonymous cases (exit 0)
cd apps/core && go vet ./internal/server/                  → exit 0
cd apps/core && go build ./internal/server/                → exit 0
cd apps/gateway && npx jest --config jest.config.ts
  --runTestsByPath src/provider/provider.controller.spec.ts --silent --json
  → 1 suite / 7 tests passed (exit 0)
cd apps/gateway && npx tsc --noEmit -p tsconfig.app.json   → exit 0
cd apps/gateway && npx eslint --quiet
  src/provider/provider.controller.spec.ts                  → exit 0
node scripts/gate-doc-integrity.mjs --quiet (pre-edit)     → REGRESSION=0, VERDICT: PASS
```

Probe: `curl http://127.0.0.1:3001/api/v1/providers/a9368f77-8a60-4021-8b96-322773d45d88/public`
with no bearer still returns `401 invalid_or_expired` from the gateway
AuthMiddleware; the running process was NOT restarted (no service control in
this lane), so this probe records the pre-change behavior only and the
Core/gateway unit evidence is the proof. No valid browser session bearer was
available for a post-change live probe.

Pre-existing/out-of-scope, reported only: the full
`go test ./internal/server/` run is red in four foreign tests
(`TestComposedSearchDenialWritesOneDenyPathAuditRecord` and
`TestComposedSearchWritesAuditRow` fail with `CSPRNG_RLS_TEST_DATABASE_URL is
not set`; `TestNewJourneyServiceSettleTargetsServiceStore` fails on a service
store expectation; `TestMintReadsResolvedIDMembershipsDigest` fails on
`Unauthenticated`). None exercises the provider-public method or the anonymous
branch changed here.

### Live-502 placeholder verification (2026-11-26, appended)

Code landed at commit `68af984f2e98ac5e84470dbf4a7fa14c63f50ee0`
(`fix(core): use bun placeholders for public provider reads`, `Refs: TKT-155g`).
The pre-edit `node scripts/gate-doc-integrity.mjs --quiet` exited 0 with
REGRESSION=0, VERDICT: PASS. All bars below were run at that commit.

```
cd apps/core && gofmt -l internal/server/provider_grpc.go internal/server/provider_grpc_test.go
  → no output (exit 0)
cd apps/core && go build ./internal/server/...                  → exit 0
cd apps/core && go vet ./internal/server/...                    → exit 0
cd apps/core && go test ./internal/server/ -run
  'TestPublicProviderReadQueryUsesBunPlaceholders|TestAnonymousMethodsIsClosed|TestPublicProviderReadAnonymousBranch|TestPublicProviderReadUnresolvedDefaultFailsClosed|TestProviderPublic' -count=1 -v
  → 7 named cases PASS, including TestAnonymousMethodsIsClosed,
    TestPublicProviderReadAnonymousBranch,
    TestPublicProviderReadUnresolvedDefaultFailsClosed,
    the three TestProviderPublic* cases and the new placeholder case;
    ok github.com/csprng/core/internal/server 0.026s (exit 0)
```

Negative control, run before the commit with both placeholders temporarily
restored to `$1` and immediately reverted to `?` afterwards:

```
cd apps/core && go test ./internal/server/ -run 'TestPublicProviderReadQueryUsesBunPlaceholders' -count=1
  → --- FAIL: TestPublicProviderReadQueryUsesBunPlaceholders
      rpc error: code = Internal desc = provider read failed:
      provider fake: expected arguments for $1, got 0
      FAIL github.com/csprng/core/internal/server (exit 1)
```

That failure reproduces the reported gateway detail's shape and proves the new
case fails on the old query form. This lane did not restart or probe any
running service; no MM session file was touched.

Reported only, not rewritten: AC9's original no-backend bar is stale because
the earlier final-ruling Core commits `c3c51be80086396043130b94482ad6c2c62b1bf5`
and `ca93528f758a4f2927e0753cae27ef229c4dad00` already landed under
`Refs: TKT-155g` and touch `apps/core`. AC9's text is preserved unchanged;
reconciling it with AC16/AC17 is left to the lead/PM.

### AC9 repair and full 17-bar re-run (2026-11-26, appended)

After the independent review row (`622a9e914`, **REQUESTED-CHANGES with NO grade issued** because the gate could not start on a stale bar), AC9 was re-amended by addition to a `proto`-only bar and `## Scope` gained two appended bullets: the named Core changes (anonymous-interceptor exclusion and Bun placeholder fix) are IN scope; `proto`, migrations and unrelated Core packages are OUT. Prior decision rows, prior AC text and prior scope bullets remain byte-identical. The earlier "Reported only" paragraph above is retained as history; the stale bar it describes is now superseded by this repair.

All 17 operative AC bars were re-run at the single HEAD `68af984f2e98ac5e84470dbf4a7fa14c63f50ee0` (code commit; ticket edits uncommitted during the run do not affect any bar):

```
AC1   exit 0  OK
AC2a  exit 0  OK
AC2b  exit 0  OK
AC3   exit 0  1 suite / 1 passed + 5 skipped of 6 (numPassedTests===1)
AC4   exit 0  1 suite / 1 passed + 5 skipped of 6 (numPassedTests===1)
AC5   exit 0  1 suite / 1 passed + 5 skipped of 6 (numPassedTests===1)
AC6   exit 0  OK
AC7   exit 0  OK
AC8   exit 0  1
AC9   exit 0  OK (operative proto-only bar; Core is in scope by the final ruling)
AC10  exit 0  (only the npm "Unknown project config package-manager" notice)
AC11  exit 0  (only the npm project-config notice)
AC13  exit 0  2 suites / 3 tests; exact bodies carry provider_id/slot_start/slot_end
AC14  exit 0  1 suite / 6 tests; BOOKING_WIRE present, no consumer_id:
AC15  exit 0  1 suite / 1 passed + 5 skipped of 6 (numPassedTests===1)
AC16  exit 0  Core ok github.com/csprng/core/internal/server 0.018s; gateway 1 suite / 1 passed + 6 skipped of 7
AC17  exit 0  go build + go vet clean; 7 named Core tests PASS, including the new placeholder case
```

Expected-exit-1 bars: none among the 17 operative bars. The only intentional exit-1 result is the negative control `AC9_STALE_EXPECT1` (`test -z "$(git log --format='%H' --grep='Refs: TKT-155g' -- apps/core proto)"`), which exits 1 because of the two final-ruling Core commits — the exact defect the appended AC9 amendment repairs.

### Reopened live-session-entry verification (2026-11-26, appended)

All operative bars were re-run at the working tree carrying this fix (pre-commit; ticket edits do not affect any bar). The `indexOf("{")` JSON guard selects the jest JSON object before parsing. Real outputs:

```
AC1                 OK                                              exit 0
AC2a                OK                                              exit 0
AC2b                OK                                              exit 0
AC3                 numPassedTests=1 / numTotalTests=7              exit 0
AC4                 numPassedTests=1 / numTotalTests=7              exit 0
AC5 (SUPERSEDED)    numPassedTests=0 / numTotalTests=7              exit 1  [expected: old case renamed]
AC6 (SUPERSEDED)    188: href={`/session/${encodeURIComponent(detail.view.id)}`}
                                                                    exit 1  [expected: page now links to /session/]
AC7                 OK                                              exit 0
AC8                 1                                               exit 0
AC9                 OK                                              exit 0
AC10                (only npm "Unknown project config" notice)      exit 0
AC11                (only npm project-config notice)                exit 0
AC13                gateway read specs 2 suites / 3 tests           exit 0
AC14 (OLD COUNT)    numPassedTests=6 guard                          exit 1  [expected: spec now has 7 cases]
AC14B (OPERATIVE)   OK — numPassedTests=7 + BOOKING_WIRE + no consumer_id:
                                                                    exit 0
AC15                numPassedTests=1 / numTotalTests=7              exit 0
AC16 core           ok github.com/csprng/core/internal/server 0.020s exit 0
AC16 gateway        numPassedTests=1                                exit 0
AC17                go build + go vet clean;
                    ok github.com/csprng/core/internal/server 0.031s exit 0
AC18                OK                                              exit 0
AC19                numPassedTests=1 / numTotalTests=7              exit 0
AC20                OK — join-ticket specs 2 suites / 4 tests       exit 0
```

Additional gates (real outputs):

```
bunx nx test @csprng/web --testPathPatterns='src/app/bookings/|src/lib/rtc/join-ticket' --runInBand --silent
  → Test Suites: 5 passed, 5 total; Tests: 32 passed, 32 total; NX Successfully ran (exit 0)
cd apps/web && npx jest --runTestsByPath '<detail spec>' src/app/bookings/page.spec.tsx \
  src/lib/rtc/join-ticket.spec.ts src/lib/rtc/join-ticket-reconnect.spec.ts --silent
  → Test Suites: 4 passed, 4 total; Tests: 23 passed, 23 total (exit 0)
cd apps/web && npx tsc --noEmit -p tsconfig.json
  → exit 0 (only the permitted npm "Unknown project config \"package-manager\"" notice)
cd apps/web && npx eslint --quiet 'src/app/bookings/[bookingId]/page.tsx' src/lib/rtc/join-ticket.ts
  → exit 0, no findings
cd apps/web && npx eslint --quiet 'src/app/bookings/[bookingId]/page.spec.tsx' \
  src/lib/rtc/join-ticket.spec.ts src/lib/rtc/join-ticket-reconnect.spec.ts
  → page.spec.tsx clean; join-ticket.spec.ts and join-ticket-reconnect.spec.ts FAIL parsing with
    "was not found by the project service" (exit 1). Known repo-wide web `.spec.ts` projectService
    fault (the app tsconfig excludes `src/**/*.spec.ts`): pre-existing, out of scope, disclosed here
    and NOT fixed. Both specs pass under jest, and their production counterpart lints clean.
```

No running service was started, probed or restarted by this slice; no Signal/Rust venue was touched.

### Testing-gate verification (2026-11-26, appended by frontend-testing)

Run at HEAD `59ce8e694dfd6fafbc669bbacd57a66978bf6e5d` (commit `59ce8e69`,
`feat(web): enable live-session entry and use registered join-ticket BFF`,
`Refs: TKT-155g`). The ticket file was already committed at this HEAD; the
surrounding tree carried foreign dirty/untracked work, none of which was
staged, modified or reverted by this gate. **Supersede by addition:** AC5,
AC6 and AC14's old `===6` count are stale by design; their text and `[x]`
boxes are left byte-identical and are NOT re-ticked or rewritten. AC21–AC23
are appended as the operative superseding bars and ticked only after the
executions below returned green.

Step 1 — scoped suites (both commands captured verbatim):

```
bunx nx test @csprng/web --testPathPatterns='src/app/bookings/|src/lib/rtc/join-ticket' --runInBand --silent
  → Test Suites: 5 passed, 5 total; Tests: 32 passed, 32 total; NX Successfully ran (exit 0)
    (first invocation was an Nx cache hit; genuine re-run with --skip-nx-cache:
     5 suites / 32 tests passed, Run duration 2.4s, Cache: Skipped, exit 0)
cd apps/web && npx jest --runTestsByPath 'src/app/bookings/[bookingId]/page.spec.tsx' \
  src/app/bookings/page.spec.tsx src/lib/rtc/join-ticket.spec.ts \
  src/lib/rtc/join-ticket-reconnect.spec.ts --silent
  → Test Suites: 4 passed, 4 total; Tests: 23 passed, 23 total (exit 0)
```

Step 2 — all operative AC bars re-run; each exit recorded. The three stale
bars were re-run as expected-exit-1 negative controls only:

```
AC1                 OK                                              exit 0
AC2a                OK                                              exit 0
AC2b                OK                                              exit 0
AC3                 1 suite / 1 passed + 6 skipped of 7             exit 0
AC4                 1 suite / 1 passed + 6 skipped of 7             exit 0
AC5  (STALE)        0 matched (7 skipped, 1 suite skipped)          exit 1  [expected]
AC6  (STALE)        188: href={`/session/${encodeURIComponent(detail.view.id)}`}
                                                                    exit 1  [expected]
AC7                 OK                                              exit 0
AC8                 1                                               exit 0
AC9                 OK (operative proto-only bar)                   exit 0
AC10                tsc exit 0 (only npm package-config notice)     exit 0
AC11                eslint exit 0, no findings                      exit 0
AC13                gateway read specs 2 suites / 3 tests           exit 0
AC14 (STALE ===6)   7 passed guard mismatch                         exit 1  [expected]
AC14B (OPERATIVE)   7 passed + BOOKING_WIRE + no consumer_id:       exit 0
AC15                1 suite / 1 passed + 6 skipped of 7             exit 0
AC16 core           ok github.com/csprng/core/internal/server 0.024s exit 0
AC16 gateway        numPassedTests=1 (6 skipped, 7 total)           exit 0
AC17                go build + go vet clean; 7 named cases PASS;
                    ok github.com/csprng/core/internal/server 0.027s exit 0
AC18                OK                                              exit 0
AC19                1 suite / 1 passed + 6 skipped of 7             exit 0
AC20                OK — join-ticket specs 2 suites / 4 tests       exit 0
```

Step 3 — the three appended superseding bars (each executed, then ticked):

```
AC21  OK — named navigate case 1/1 + source href pin + no stale copy  exit 0
AC22  OK — no 'disabled === true'; BFF POST {room_id,peer_id}; no /mint?room=;
      randomUUID present; join-ticket specs 2 suites / 4 tests         exit 0
AC23  OK — web tsc + scoped eslint (3 production paths) + nx 5/32     exit 0
```

The only exit-1 results in this gate are the three stale bars above, all
intentional and all left verbatim. No running service was started, probed or
restarted; no foreign path was staged or altered.

Step 4 — the three read-only gates (pre-commit evidence, all exit 0):

```
node scripts/gate-doc-integrity.mjs --quiet
  → TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1
    VERDICT: PASS — no REGRESSION-class finding (exit 0)
node scripts/gate-done-ac-ticked.mjs
  → TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=59; VERDICT: PASS (exit 0)
node scripts/gate-audit-placeholder.mjs
  → TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43; VERDICT: PASS (exit 0)
```

Status is deliberately left `in-progress` by this gate; no close verdict,
no index mirror, no push.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-26 | frontend-dev (implementer) | Implementation landing `0a1a77b54882623077980d2df566b7f57836171e` | `feat(web): add booking detail page with disabled live-session affordance`; 4 files, +370/−1; staged set verified isolated to `apps/web` by the commit gate |
| 2026-11-26 | frontend-dev (implementer) | Acceptance bars: all 12 AC commands from `## Acceptance criteria` | All exit 0; AC8 count exactly `1`; AC3–AC5 each `numPassedTests===1`; details in `## Verification` |
| 2026-11-26 | frontend-dev (implementer) | Static gates: `npx tsc --noEmit -p tsconfig.json`; `npx eslint --quiet <touched paths>` | Both exit 0, no findings; both specs green in isolation (5/5 and 12/12) |
| 2026-11-26 | devops-qa (doc-integrity gate) | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs`** | exit 0 on both the verbatim run and `--quiet`; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1; VERDICT: PASS — no REGRESSION-class finding. Re-run after this row: exit 0, REGRESSION=0. No `(est.)` stamp touched; gate is read-only and modified nothing under docs/. |
| 2026-11-26 | frontend-qa (static gate) | Static gate at HEAD `48d757e3593fc3ff90847901ddfb461c6ef32e13`: `cd apps/web && npx tsc --noEmit -p tsconfig.json`; `cd apps/web && npx eslint --quiet 'src/app/bookings/[bookingId]/page.tsx' 'src/app/bookings/[bookingId]/page.spec.tsx' src/app/bookings/page.tsx src/app/bookings/page.spec.tsx` | tsc exit 0 (only the npm "Unknown project config package-manager" notice); eslint exit 0, no findings. Scoped `git status --short` on the four web files plus this ticket is empty; each file's HEAD commit is `0a1a77b54882623077980d2df566b7f57836171e` with `Refs: TKT-155g`. Static gate PASS; no code re-grade performed. |
| 2026-11-26 | frontend-testing (testing agent) | QA gate: all 12 AC bars verbatim at HEAD 48d757e3; both ticket specs with coverage | All 12 AC exit 0: AC1/2a/2b/6/7/9 output OK; AC3-5 each 1 suite passed, 1 test passed / 4 skipped, numPassedTests===1 guard exit 0; AC8 count 1 (checkout-excluding grep); AC10 tsc and AC11 eslint exit 0 (only npm project-config notice). Coverage run `npx jest --runTestsByPath <detail spec> <list spec> --coverage --silent --json` (indexOf('{') parser): 2 suites/2 passed, 17/17 tests passed, success true. Touched-file coverage: detail page.tsx statements 33/34 (97.06%), functions 5/6 (83.33%), branches 0/7 (0.00%); list page.tsx statements 44/66 (66.67%), functions 11/21 (52.38%), branches 5/20 (25.00%). Full-suite red baseline (12 suites/18 tests in foreign slices) noted reported-only per ## Verification, not fixed. Session-log coverage for this cut is Supervisor-owned; docs/sessions/2026-11-26.md left untouched. |
| 2026-11-26 | frontend-lead (code review) | **Code review (QA stage) — grade A** (independent evidence: `scratch/tkt155g-review-toolchain.out`, `scratch/tkt155g-review-coverage.out`; reviewer is not the implementer) | Preconditions: scoped `git status --short` on the ticket + four web files empty; all four landed under `0a1a77b5` with `Refs: TKT-155g`; toolchain re-run clean (12/12 AC bars incl. AC8 checkout-excluding count 1). A Quality: `page.tsx:1-193` follows the sibling `checkout/page.tsx` 'use client' + `useParams` pattern (guard :49-62), explicit loading (`role="status"` :97-105), error (`role="alert"` :107-125) and ready states, no dead code — `formatUtcSlot`/`maskConsumerId` both used (:35-46), no debug leftovers. B Pragmatic: `0a1a77b5` is 4 files +370/-1 (detail page, spec, one list link, one list case); AC9 OK confirms no core/gateway/proto commit; no new endpoint. C Secure: AC7 OK — no `fetch(`/`Authorization`/`getCachedToken` in page; `maskConsumerId` :44-46 shows first 8 chars only and spec :81-87 asserts no full id or tail in the DOM; AC5 OK — button :173-180 is `disabled` with no onClick and spec :125-127 proves a click adds no read; reads stay on the established entitlement-carrying helpers, no authz bypass, no secrets. D Production-grade: no new adapter or infra — the seam is `@/lib/booking/api`, stubbed in jest and served by the same real helper the list page already runs in prod; the disabled affordance is the honest fail-closed prod state until TKT-207z (deliberate absence recorded at ticket :35 and :68), so no dev fake can serve prod traffic. E Testability: 5 named cases (3 AC-selected + 2 fail-closed :130-148), deterministic seam mocks, `numPassedTests===1` guards AC3-5 all exit 0; independent coverage 33/34 (97.06%) detail statements, 44/66 (66.67%) list statements, 11/21 and 5/6 functions, 2 suites/17 tests green (testing agent's fully-covered-branch method reports 0/7 and 5/20; same underlying data). F Goal & Scope: participants, `statusLabel` + UTC window (:155-169), disabled button + explanation (:172-187) and detail link (:340-346) all delivered, AC1-AC11 verified; no stub (real helper calls), no backend change. G Hygiene: `npx tsc --noEmit` exit 0 and `npx eslint --quiet <4 paths>` exit 0; `no-deprecated` is 'error' at `eslint.config.mjs:53`, so no deprecated API in touched paths; full-suite red baseline (12 suites/18 tests in foreign slices) is reported-only per `## Verification`, out of ticket scope. Implementation-details grade: A — scope boundaries name their owners (web/client helpers, transport views, TKT-207z writer) and details pin the exact file, `useParams`, UTC formatter, 8-char mask, button markup, named tests and the checkout-excluding AC8 bar; ACs agree with the stated details. Verdict: A — A floor met, no REQUESTED-CHANGES; doc-integrity (devops-qa) and close remain their owners' gates. |
| 2026-11-26 | frontend-lead | Close verdict + landing commits (promotion, code, evidence, static QA, testing QA, code review A, final doc gate) | 12/12 AC boxes ticked, zero waivers. QA rows above cited: frontend-testing all 12 AC bars exit 0 plus 17/17 tests with coverage; frontend-qa tsc and eslint exit 0; code review grade A filed by frontend-lead; final doc-integrity gate PASS, REGRESSION=0. Full SHAs: promotion 147489b77ab229f21ccd9fb3870518b261b37a11; code 0a1a77b54882623077980d2df566b7f57836171e; evidence 48d757e3593fc3ff90847901ddfb461c6ef32e13; static QA fa1668e490a449ad6d50d116df43900fcf8115a3; testing QA a827fc545b27a0839e24b219c204df631f480dfc; code review A fb5524874122e218cf8a35b4ed7427292f7330a2; final doc gate 0356548133365031e938cded8d02b029b34c9e8a. Reported-only: full apps/web jest baseline red 12 suites/18 tests in foreign slices, out of scope and not fixed here. Live-session button stays disabled until TKT-207z supplies the tenant.sessions writer under ADR-051. Status open to done. |
| 2026-11-26 | supervisor | **Back-step `done → in-progress` after live defect found post-close** | User reproduced on the running dev stack: clicking a bookings row opens the detail page, which does not load; Gateway returns `GET /providers/undefined/public` 502. Root cause: `BookingController.readBooking` ([`booking.controller.ts:455`](../../apps/gateway/src/booking/booking.controller.ts#L455)) returns only `booking_id`, `status`, `created_at`, `booking_envelope`, while the detail page reads `view.provider_id` from the full `BookingView` type ([`api.ts:165`](../../apps/web/src/lib/booking/api.ts#L165)); the 155g spec mocked that full view, so its 17/17 green suite never exercised the real wire shape. The close verdict stands as the record of what was verified; it is superseded by addition, not rewritten. Fix scope: narrow the detail page to the actual read contract OR extend the read contract with `provider_id` + slot fields — to be pinned in the next edit. Rejected: opening a new ticket for a defect in a just-closed ticket; claiming the mechanical QA was end-to-end proof. |
| 2026-11-26 | frontend-dev (implementer) | Reopened-slice code landing `6a0e5515e1eae57e28e074847e6d965db2619e75` | `fix(booking): project provider and slot fields on read`; 5 files, +74/-13; `Refs: TKT-155g`; `Gate-Override:` recorded because the single defect spans two app roots (`apps/gateway`, `apps/web`). Explicit-pathspec staging; no foreign path staged or unstaged. |
| 2026-11-26 | frontend-dev (implementer) | All 15 AC bars re-run at the reopened HEAD, plus gateway/web suites and static gates | All exit 0: AC1/2a/2b/6/7/9 OK; AC8 count 1; AC3-5 and AC15 each `numPassedTests===1`; AC10/11 tsc+eslint clean; AC13 gateway read specs 2 suites/3 tests with exact bodies carrying `provider_id`/`slot_start`/`slot_end` and the intact envelope; AC14 detail spec 6/6 with `BOOKING_WIRE` and no fictional `consumer_id:`. Gateway booking suite 10/10 suites, 48/48 tests; web ticket specs 2/2 suites, 18/18 tests; gateway app-config tsc and touched-path eslint clean. Full detail in `## Verification`. |
| 2026-11-26 | devops-qa (doc-integrity gate) | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | Both the pre-doc-edit run and the run after this ticket's reopened-slice edit: exit 0, TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1, VERDICT: PASS. Gate is read-only; nothing under `docs/` was rewritten. Closer re-runs it at close-out. |
| 2026-11-26 | frontend-qa (static gate) | Reopened-slice static gate at HEAD `dc0361158a4ec957e0faf7ace166bca2896a7de7` (fix `6a0e5515e1eae57e28e074847e6d965db2619e75`): `cd apps/gateway && npx tsc --noEmit -p tsconfig.json`; `cd apps/web && npx tsc --noEmit -p tsconfig.json`; `cd apps/gateway && npx eslint --quiet src/booking/booking.controller.ts src/booking/booking.controller.read.spec.ts src/booking/booking.read.http.spec.ts`; `cd apps/web && npx eslint --quiet 'src/app/bookings/[bookingId]/page.tsx' 'src/app/bookings/[bookingId]/page.spec.tsx'` | All four commands exit 0, zero lint/type findings. Only output on each: the AC10-permitted npm "Unknown project config \"package-manager\"" notice. Preconditions: scoped `git status --short` on the five reopened-slice touched paths plus this ticket is empty; each of the five landed under `6a0e5515e1eae57e28e074847e6d965db2619e75` with `Refs: TKT-155g` (plus a `Gate-Override:` for the two-app-root span); the ticket itself last landed under `dc0361158a4ec957e0faf7ace166bca2896a7de7` with `Refs: TKT-155g`. Static gate PASS; no code re-grade performed, as instructed. |
| 2026-11-26 | frontend-testing (testing agent) | QA re-run at current HEAD `fbbbe2ca2e8c3172b29ab0777cfaa56d9594370f` (reopened fix `6a0e5515` code / `dc036115` evidence; all 15 bars also green at `dc0361158a4ec957e0faf7ace166bca2896a7de7`) | All 15 AC bars re-run verbatim, every exit 0: AC1/2a/2b/6/7/9 output `OK`; AC3/4/5/15 each numPassedTests=1 with 5 skipped / 6 total under the indexOf("{") JSON guard; AC8 checkout-excluding count 1; AC10 web tsc and AC11 web eslint exit 0; AC13 gateway read specs 2 suites / 3 tests; AC14 detail spec 6/6 plus `BOOKING_WIRE` present and no `consumer_id:`. Coverage (`--coverage --silent --json`, indexOf("{") parser): gateway read specs success=true, 2/2 suites, 3/3 tests; `booking.controller.ts` statements 38/157 (24.20%), functions 5/13 (38.46%), branches 25/125 (20.00%). Web detail+list specs success=true, 2/2 suites, 18/18 tests; detail `page.tsx` statements 39/40 (97.50%), functions 5/6 (83.33%), branches 19/20 (95.00%) per `istanbul-lib-coverage` per-location summary. Static: gateway tsc `tsconfig.app.json` exit 0; gateway `eslint --quiet` on 3 touched files exit 0; web tsc `tsconfig.json` exit 0; web `eslint --quiet` on 4 touched files exit 0. Gateway tsc `tsconfig.spec.json` exit 2 solely in 9 foreign untouched specs (incl. `booking.controller.spec.ts`); none of the 3 touched gateway paths; reported-only pre-existing baseline. Full web/gateway suites not re-run here; this row records AC-bar, scoped-suite, coverage and static evidence only. `docs/sessions/2026-11-26.md` left untouched. |
| 2026-11-26 | frontend-dev (implementer) | **Final-ruling code landing `c3c51be80086396043130b94482ad6c2c62b1bf5`** | `fix(core): exclude public provider read from JWT tenant enforcement`; 3 files, +127/−1 (`apps/core/internal/server/jwt_tenant_interceptor.go` +21/−1, `jwt_tenant_interceptor_test.go` +80, `apps/gateway/src/provider/provider.controller.spec.ts` +26); `Refs: TKT-155g`; `Gate-Override:` recorded because the single defect spans `apps/core` and `apps/gateway`. Explicit-pathspec staging; the two superseded attempts were reverted to zero diff and no middleware/web file was staged. |
| 2026-11-26 | frontend-dev (implementer) | AC16 + scoped gates at the final-ruling HEAD | AC16 both halves exit 0: Core named cases `ok github.com/csprng/core/internal/server`; gateway `@Public` source case `numPassedTests===1` (6 skipped, 7 total). Core `go vet`/`go build` on `./internal/server/` both exit 0; gateway provider spec 1 suite / 7 tests; gateway tsc `tsconfig.app.json` and eslint on the touched spec both exit 0. Full Core server package remains red in four foreign env-dependent tests (reported only, see `## Verification`); the full gateway/middleware spec was not edited. |
| 2026-11-26 | devops-qa (doc-integrity gate) | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | Pre-edit live-tree run: exit 0, TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1, VERDICT: PASS. Post-edit live-tree re-runs: exit 1, REGRESSION=2 at the first re-run and REGRESSION=8 at the attempted evidence commit — EVERY finding is on concurrent FOREIGN untracked tickets of the `TKT-405*` family (`TKT-405-adr029a-impl-family.md`, `TKT-405a-kyc-identity-carriers.md`, `TKT-405b-subscription-state-and-gate.md`, `TKT-405c-discovery-visibility-filter.md`; none indexed in README; created by another lane from 19:49 while this slice was landing), none on a TKT-155g path. Hermetic re-run on a copy with ONLY the `TKT-405*` foreign files excluded: exit 0, REGRESSION=0, VERDICT: PASS — this ticket's edits add no REGRESSION. The foreign files are deliberately untouched; the fail-closed pre-commit doc gate therefore BLOCKS the evidence commit and the slice is held on that gate (no `--no-verify`, no waiver exists for this gate). The gate is read-only and rewrote nothing under `docs/`. |
| 2026-11-26 | frontend-lead (code review) | **Code review (QA stage) — REQUESTED-CHANGES (precondition failure; NO grade issued)** | Preconditions 1-2 PASS: scoped `git status --short` on the ticket plus all 12 touched paths is empty; each in-scope file is landed with `Refs: TKT-155g` (0a1a77b5 web cut, 6a0e5515 Gateway read projection + web fix, c3c51be8 Core exclusion + gateway @Public spec, ca93528f closed-list refactor, 77f3608d ticket evidence). Precondition 3 FAILS: 15 of 16 AC bars are green at HEAD `77f3608d` including both AC16 halves, but the AC9 bar verbatim `test -z "$(git log --format='%H' --grep='Refs: TKT-155g' -- apps/core proto)"` exits 1 — that `git log` returns `ca93528f` and `c3c51be8`, the two final-ruling Core commits deliberately landed under this ticket. AC9 was narrowed to `apps/core proto` for the Gateway-only reopen and was never re-amended after the final ruling brought Core into scope; `## Scope` still lists Core as out of scope. The code toolchain itself is green: `go build`, `go vet`, `gofmt -l` and `go tool staticcheck -checks SA1019 ./internal/server/` all exit 0; AC16 Core `ok github.com/csprng/core/internal/server 0.036s` (TestPublicProviderReadAnonymousBranch, TestPublicProviderReadUnresolvedDefaultFailsClosed, TestAnonymousMethodsIsClosed, TestAcceptRedemptionAnonymousBranch) and gateway `numPassedTests:1`; AC13 2 suites / 3 tests; AC3/4/5/15 each `numPassedTests=1`; AC14 6/6 with `BOOKING_WIRE` and no `consumer_id:`; web detail+list 2 suites / 18 tests; gateway `tsconfig.app.json` and web `tsconfig.json` tsc plus eslint on all touched paths exit 0. Non-graded observations for the re-review: A Quality — `jwt_tenant_interceptor.go:140-155` is a closed four-entry `anonymousMethods` list consumed by `slices.Contains` at :445, with the only RLS attach at :460-471; minor nit at `jwt_tenant_interceptor_test.go:541-546`, the doc comment for `TestPublicProviderReadAnonymousBranch` now heads `TestAnonymousMethodsIsClosed` (:547) after the ca93528f fold, while the target test is at :561. B Pragmatic — ca93528f is a narrow 2-file refactor. C Secure — repo grep finds none of the four anonymous methods in either enforced set; `DefaultTenantSlug` precedence and the no-attach fail-closed path are intact (:448-475); gateway `@Public()` retained (`provider.controller.ts:73-74`); web detail fails closed on a missing provider id before any provider fetch (`page.tsx:71-79`); BFF bearer unchanged (`route.ts:85-87`). D/E/F/G — no new adapter or seam, named negative Core and web cases are deterministic, no stub, static instruments clean; the AC9/Scope contradiction is the F-class blocker. Required before a grade can be issued: the evidence owner supersedes AC9 (and the `## Scope` line) with a bar consistent with the final-ruling Core scope, re-runs all 16 bars green at one HEAD and records it; the reviewer then re-runs and files the code grade. |

| 2026-11-26 | backend-dev (implementer) | **Live-502 placeholder fix landing `68af984f2e98ac5e84470dbf4a7fa14c63f50ee0`** | `fix(core): use bun placeholders for public provider reads`; 2 files, +35/-2 (`apps/core/internal/server/provider_grpc.go`: `$1` to `?` in both raw SELECTs; `apps/core/internal/server/provider_grpc_test.go`: fake-driver `$N` guard and `TestPublicProviderReadQueryUsesBunPlaceholders`); `Refs: TKT-155g`; explicit pathspec staging, atomic-commit gate PASS with staged roots `apps/core` and no foreign path staged. |
| 2026-11-26 | backend-dev (implementer) | AC17 bar and negative control at HEAD `68af984f2e98ac5e84470dbf4a7fa14c63f50ee0` | `gofmt -l` clean; `go build ./internal/server/...` and `go vet ./internal/server/...` exit 0; seven named Core cases PASS including `TestAnonymousMethodsIsClosed`, both `TestPublicProviderRead*` cases and the new placeholder case; temporarily restoring `$1` fails with `code = Internal desc = provider read failed: provider fake: expected arguments for $1, got 0` (exit 1), then reverted before the commit. |
| 2026-11-26 | backend-dev (implementer) | **REQUESTED-CHANGES repair: appended AC9 amendment and scope bullets** | Review row `622a9e914` filed by frontend-lead: no grade issued; the verbatim `apps/core proto` AC9 bar exits 1 because final-ruling Core commits `c3c51be8` and `ca93528f` are intentionally under `Refs: TKT-155g`. Repair adds a `proto`-only operative bar, appends scope bullets putting the named Core changes in scope and `proto`/migrations/unrelated Core packages out, and records a dated decision row. All 17 operative AC bars re-run at HEAD `68af984f2e98ac5e84470dbf4a7fa14c63f50ee0`: every exit 0, with the stale bar as an expected-exit-1 negative control only. No prior decision row, AC text or scope bullet rewritten. |
| 2026-11-26 | backend-dev (implementer) | Pre-edit doc-integrity gate | `node scripts/gate-doc-integrity.mjs --quiet` exit 0, REGRESSION=0, VERDICT: PASS before this ticket edit; the gate is read-only and no MM session file was touched. |
| 2026-11-26 | frontend-lead (code review, re-review) | **Code review (QA stage, re-review) — grade A** (independent reviewer, not the implementer; HEAD `5d1cc49fe49eabfbf6e7c64e3e56e21bea399531`, evidence `fbd48fae`, code `0a1a77b5` / `6a0e5515` / `c3c51be8` / `ca93528f` / `68af984f`) | Preconditions all PASS: scoped `git status --short` empty on the ticket plus all 12 touched paths; all 13 in-scope files land under `Refs: TKT-155g` (no in-scope file carries `Refs: TKT-156g`; those commits belong to a separate ticket and touch none of these paths); toolchain clean — `gofmt -l` empty, `go build`/`go vet`/`go tool staticcheck -checks SA1019 ./internal/server/...` exit 0, web and gateway `tsc`/`eslint` exit 0 apart from the permitted pre-existing npm package-config notice. AC9/Scope repair verified at one HEAD: operative bar `test -z "$(git log --format='%H' --grep='Refs: TKT-155g' -- proto)" && echo OK` exits 0 with output OK and that `git log` is empty; `## Scope` lines 41-42 name the Core anonymous-interceptor exclusion, the Bun placeholder fix and the Gateway read projection as IN scope and `proto`/migrations/unrelated Core OUT. All 17 operative AC bars exit 0 (18 invocations, AC16 in two halves), zero expected-exit-1 bars among them. A Quality: `jwt_tenant_interceptor.go:140-155` closed four-entry `anonymousMethods` consumed by `slices.Contains` at :445, the single method-scoped RLS attach at :460-471 with fail-closed slug precedence; `provider_grpc.go:69,84` keep explicit column lists and intact NotFound/default-slot paths; detail page follows sibling `checkout/page.tsx` 'use client' + `useParams` with explicit loading/error/ready states (:129 is the error retry, not the live button), no dead code or debug leftovers. B Pragmatic: `68af984f` changes 2 production lines in one file (numstat 2/2), `ca93528f` is a narrow 2-file closed-list refactor, the Gateway read projection preserves every prior key and the envelope; scope repaired by addition, no drive-by work. C Secure: AC7 OK (no `fetch(`/`Authorization`/`getCachedToken`), `maskConsumerId` :48-50 reveals 8 chars and AC14 asserts no `consumer_id:` in the DOM, AC5 OK (button :187-192 `disabled`, `aria-describedby`, no `onClick`), reads stay on entitlement-carrying helpers, no secrets; the public read stays OUT of the enforced set by design while BOTH authz and RLS keys are attached only on a resolvable slug and neither on failure, gateway `@Public()` intact (`provider.controller.ts:73-74`). D Production-grade: no new adapter or infra — the seam is the existing `TenantDBOpener` and BFF helper, hermetic `providerFakeDriver` exercises the no-infra mode with no DSN while the real Bun/pgx path is the deployed adapter (the live 502 was reproduced on the running stack); dev mode cannot serve prod traffic and the disabled affordance is the honest prod state until TKT-207z. E Testability: `TestPublicProviderReadQueryUsesBunPlaceholders` (`provider_grpc_test.go:191-210`) rejects any unbound `$N` in prepared SQL mirroring pgx and fails with the exact live error on the old form; `TestAnonymousMethodsIsClosed`, both `TestPublicProviderRead*` fail-closed cases, gateway `keeps @Public on GET` and the six named web cases are deterministic with `numPassedTests===1` guards; AC13 exact-body and AC14 wire-shape assertions cover the new logic. F Goal & Scope: every in-scope item landed and verified (detail page, list link, Gateway read fields, Core exclusion, bun placeholders), no stub, no proto/migration touched, no contract drift from `getBooking`/`fetchProviderPublic`. G Hygiene: the named instruments above are clean for the touched packages, SA1019 and no-deprecated report nothing, and the npm project-config notice is permitted by AC10/AC11. Implementation-details grade A (B− floor): lines 52-57 pin file, params guard, helpers, UTC `Intl.DateTimeFormat`, 8-char mask, exact button markup and named cases; boundaries at :44-48 are true of the tree and agree with the ACs. Non-graded follow-ups, none blocking: the doc comment at `jwt_tenant_interceptor_test.go:541-546` heads `TestAnonymousMethodsIsClosed` while describing `TestPublicProviderReadAnonymousBranch` at :561 — a name/comment mismatch only (gofmt, vet, staticcheck and all named cases pass), harmless to behavior and recorded for a docs-only cleanup; and Goal line 16 'no backend code changes' remains as history while Scope and decision rows 75-77 bring the named Core and Gateway changes in scope by addition — the operative Scope, AC16 and AC17 resolve it. |
| 2026-11-26 | devops-qa (doc-integrity gate) | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs`** (verbatim) and `node scripts/gate-doc-integrity.mjs --quiet` | exit 0 on both; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1; VERDICT: PASS — no REGRESSION-class finding. No `(est.)` stamp touched; gate is read-only and modified nothing under docs/. |

| 2026-11-26 | frontend-lead (closer) | Close verdict — reopened fix slice (QA rows + grade A re-review + final doc gate) | Reopened fix slice closed: 17/17 AC boxes ticked (AC9 proto-only operative bar, AC16 both halves, AC17 bun placeholders), zero waivers. QA rows cited: frontend-testing all AC bars green with coverage (rows at 48d757e3/fbbbe2ca), frontend-qa tsc+eslint clean (static rows), REQUESTED-CHANGES row 622a9e914f5f65f23323583dec2b0ca958689486 (no grade issued), re-review grade A by frontend-lead 017008457ccdb2f5056557b487c503bc0689e36e, final doc-integrity gate PASS REGRESSION=0 e226ae879fc7d1773706a6d5cdb94a98beb51b2e. Re-verified at close: gate-doc-integrity --quiet exit 0 REGRESSION=0, gate-done-ac-ticked exit 0, gate-audit-placeholder exit 0. Two live defects fixed: (1) read projection dropped provider_id — BookingController.readBooking returned only booking_id/status/created_at/booking_envelope while the detail page read view.provider_id, producing GET /providers/undefined/public 502; fixed by projecting id/provider_id/slot_start/slot_end. (2) bun raw SELECTs used $1 placeholders though NewRaw formats ? and binds zero params, so pgx returned expected 1 arguments, got 0; both switched to ?. Full SHAs: c8018cba8264949f92849fc37a467291a30fbee6 (back-step), 6a0e5515e1eae57e28e074847e6d965db2619e75 + dc0361158a4ec957e0faf7ace166bca2896a7de7 (read contract), fbbbe2ca2e8c3172b29ab0777cfaa56d9594370f (static), 7e4ffd62967f194c029b35fadcdf584cfb5c4c69 (testing), c3c51be80086396043130b94482ad6c2c62b1bf5 + ca93528f758a4f2927e0753cae27ef229c4dad00 (Core exclusion + closed-list refactor), 68af984f2e98ac5e84470dbf4a7fa14c63f50ee0 + fbd48fae02c43a1ae72ea3afdc3a47364aaa7bdd (query fix + AC9 repair), 622a9e914f5f65f23323583dec2b0ca958689486 (REQUESTED-CHANGES), 017008457ccdb2f5056557b487c503bc0689e36e (re-review grade A), e226ae879fc7d1773706a6d5cdb94a98beb51b2e (final doc gate). Status in-progress to done; README row mirrored in the same commit. |
| 2026-11-26 | frontend-dev (implementer) | **Live-session-entry landing (this slice; commit SHA recorded by the closer at QA close)** | `feat(web): enable live-session entry and use the registered join-ticket BFF` — four files: booking detail page (disabled button and unavailable copy replaced by an enabled `/session/<booking id>` link), its spec (enabled/navigation/encoding cases), `lib/rtc/join-ticket.ts` (BFF POST with fresh peer handle), and its two hermetic specs; `Refs: TKT-155g`. Explicit-pathspec staging; no foreign path staged. Verification: all operative AC bars green (AC18/19/20 new), superseded AC5/AC6 and AC14's stale count exit 1 by design and are recorded above; nx 5 suites / 32 tests green, direct jest 4 suites / 23 tests green, tsc and production eslint clean; the two `.spec.ts` eslint projectService failures are the known pre-existing repo-wide fault, disclosed above and not fixed. Status remains `in-progress`; QA/lead close is not performed by the implementer. |
| 2026-11-26 | frontend-testing (testing agent) | **Testing gate at HEAD `59ce8e694dfd6fafbc669bbacd57a66978bf6e5d`** (code commit `59ce8e69`): `bunx nx test @csprng/web --testPathPatterns='src/app/bookings/\|src/lib/rtc/join-ticket' --runInBand --silent` (cache hit, then genuine `--skip-nx-cache` re-run); direct jest on the four touched specs; all operative AC bars; AC21–AC23 | nx 5 suites / 32 tests exit 0 (both runs); direct jest 4 suites / 23 tests exit 0. All operative bars exit 0 (AC1/2a/2b/7/9/18/20 `OK`; AC8 count `1`; AC3/4/15/19 each 1/7 with `numPassedTests===1`; AC13 2 suites / 3 tests; AC14B `===7` + `BOOKING_WIRE` + no `consumer_id:`; AC16 core `ok github.com/csprng/core/internal/server 0.024s` and gateway 1/7; AC17 build+vet clean, 7 named cases PASS; AC10 tsc and AC11 eslint clean). AC5, AC6 and AC14's old `===6` exit 1 by design and remain byte-identical/checked. AC21/22/23 executed green and ticked as the superseding bars (enabled anchor + no stale copy; no `disabled === true` + registered BFF `{room_id,peer_id}` with fresh peer; tsc + scoped production eslint + nx 5/32). **Supersede by addition** — no prior AC text or box rewritten. Full commands/outputs in `## Verification`. No foreign path staged; no status flip; no push. |
| 2026-11-26 | frontend-qa | Static gate — tsc, scoped eslint, added-line audit | Static QA only: not a test re-run, not a code re-grade, no status flip. Verbatim commands and exits: (1) `cd apps/web && npx tsc --noEmit -p tsconfig.json` → exit 0 (only the permitted npm "Unknown project config package-manager" notice); (2) `cd apps/web && bunx eslint src/app/bookings/'[bookingId]'/page.tsx src/lib/rtc/join-ticket.ts --quiet` → exit 0, no findings (bracketed path quoted, not backslash-escaped); (3) added-line audit on `59ce8e694dfd6fafbc669bbacd57a66978bf6e5d` (`feat(web): enable live-session entry and use registered join-ticket BFF`, `Refs: TKT-155g`) over the two production files: no secret, PAN or PII in added lines (the only "sensitive" hits were a CSS class and the cookie NAME in a comment, no value), no deprecated API, no dead code (`JOIN_TICKET_BFF_PATH`, `newPeerHandle`, `peerId` all used; `signalUrl` retained as a documented call-site compatibility seam); the BFF POST carries `JSON.stringify({ room_id: roomId, peer_id: peerId })` at `join-ticket.ts:97` with a fresh CSPRNG peer handle via `crypto.randomUUID()` at `:64-65` and a fail-closed throw when no CSPRNG, and no `/mint?room=` call remains; the commit touches only `apps/web` plus docs, so no new transport or backend (the fetch target is the already-registered same-origin BFF route `POST /api/rtc/join-ticket`); ADR-022b:91 intra-tenant squatting residual is recorded in the decision log (line 79) and Risks (line 545) as explicitly not fixed, not silently accepted; (4) `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, REGRESSION=0, VERDICT PASS, plus gate-ticket-uniqueness, gate-ticket-index-order, gate-session-stamp-order, gate-session-stamp-future, gate-done-ac-ticked and gate-audit-placeholder each exit 0 with REGRESSION=0. Disclosures: the repo-wide web `.spec.ts` projectService eslint fault is pre-existing and disclosed (ticket lines 385-388), not fixed and outside this two-file scoped lint; this gate ran no tests — testing evidence is frontend-testing's `08ab4c065b96d716d0e49f83d32262279ea23397` (AC21-AC23 superseding bars); status left `in-progress`, no close, no push, and no AC box, decision row or earlier Audit row touched; the foreign dirty/untracked tree was left alone and only this ticket path was staged. |

| 2026-11-26 | frontend-lead (code review, independent) | **QA-stage code review — PASS, code grade A; ticket implementation-detail grade A (B− floor met)**. Reviewer is not the implementer, testing or static QA lane. Review HEAD `0a6537c9e6b55dfcc463c4610251bd8e2dfbba2b`. | Preconditions all PASS. (1) `git status --short -- <the six ticket paths>` is empty. (2) Every in-scope file lands under `Refs: TKT-155g`: code `59ce8e694dfd6fafbc669bbacd57a66978bf6e5d` (detail page + spec, `join-ticket.ts` + two hermetic specs, plus this ticket's own session-section hunk at `docs/sessions/2026-11-26.md:687-696` — verified not a swept foreign lane), reopen `83758390173ef4329d6a4727acecd0773dc684ad`, testing evidence `08ab4c065b96d716d0e49f83d32262279ea23397`, static evidence `0a6537c9e6b55dfcc463c4610251bd8e2dfbba2b`. No swept foreign path. (3) Toolchain re-run by this reviewer: `cd apps/web && npx tsc --noEmit -p tsconfig.json` exit 0 (only the permitted npm package-config notice); `npx eslint --quiet 'src/app/bookings/[bookingId]/page.tsx' src/app/bookings/page.tsx src/lib/rtc/join-ticket.ts` exit 0; `bunx nx test @csprng/web --testPathPatterns='src/app/bookings/\|src/lib/rtc/join-ticket' --runInBand --silent --skip-nx-cache` exit 0, 5 suites / 32 tests. **A Quality:** `page.tsx:186-193` swaps the literal `disabled` button and stale copy for one `Link`; `join-ticket.ts:28-107` re-documents the seam coherently, `JOIN_TICKET_BFF_PATH` and `newPeerHandle` are used, `signalUrl` is retained with a recorded compatibility reason; explicit error paths at `:62-68` and `:90-105`; no dead code or debug leftovers. **B Pragmatic:** diff limited to the five web paths plus ticket/session evidence; smallest change that meets the Goal, no new endpoint or adapter, no drive-by refactor; the third `peerId` argument is a documented hermetic-test seam, never reused in prod. **C Secure:** no credential or PII in code or logs; the `csprng_auth_token` cookie stays server-side in the registered BFF (`apps/web/src/app/api/rtc/join-ticket/route.ts:122-202`); fail-closed on absent CSPRNG (`join-ticket.ts:62-68`), out-of-charset id (`:90-92`), non-200/empty ticket (`:99-105`) and `{}` auth callback on any refusal (`:127-129`); room id is the server-derived `detail.view.id` at `page.tsx:188`, not the URL param. ADR-022b:91 intra-tenant squatting is a KNOWN RESIDUAL bounded by the existing `(tenant, room_id)` room key (ADR-022b:89) and the tenant+roles standing check, explicitly disclosed as NOT fixed at ticket lines 79/546 — a disclosed architectural follow-up, not a new bypass and not a blocker for this UI-enabling slice. **D Production-grade:** no new infra — hermetic jest fetch mocks are the no-infra dev/test mode behind the existing BFF seam (deterministic, no venue/DSN), and the real registered same-origin BFF `POST /api/rtc/join-ticket` (TKT-207y, pinned by its own route specs) is the prod path the conference and session pages call; the dev-only Signal `/mint` flow was unregistered outside dev, so removing it is fail-closed, not a regression of the authenticated path; no dev fake can serve prod traffic; `cache: 'no-store'`, no retry, explicit error-envelope handling; deployable as committed. **E Testability:** hermetic mocked-fetch specs assert behavior (anchor tag, href, no disabled, distinct tickets/peers per attempt) with negative paths for charset, 401 envelope, empty ticket, missing booking id, read rejection and missing provider id; 5 suites / 32 tests green. **F Goal & Scope:** enabled Start/Join entry to `/session/<booking id>` delivered; public `(roomId, signalUrl)` signature preserved so `conference/[roomId]` and `session/[roomId]` call sites are untouched; BFF body `{room_id, peer_id}` matches the registered route; no stub, no new transport/backend, no contract drift. **G Hygiene & currency:** tsc, scoped eslint and nx all exit 0; no deprecated API in touched paths; the web `.spec.ts` eslint projectService fault is pre-existing and disclosed at ticket lines 385-388/509, not attributed here. **Ticket detail quality A:** decision rows 78-80 fix the room-id source/encoding, BFF path/body/peer entropy, signature preservation and rejected alternatives; AC21-AC23 are the operative bars; stale AC5/AC6/AC14 text and ticks remain byte-identical under the append-only rule and exit 1 by design, superseded by addition — no further superseding bar is needed and the closer reconciliation note at line 546 makes the ticket closeable. Verdict PASS; no pass grade withheld. Status deliberately left `in-progress`; no close, no status flip, no push.
| 2026-11-26 | devops-qa (doc-integrity gate) | **FINAL doc-integrity gate (read-only): `node scripts/gate-doc-integrity.mjs` (verbatim) and `node scripts/gate-doc-integrity.mjs --quiet`** | Both runs exit 0. TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1; VERDICT: PASS — no REGRESSION-class finding, so no REGRESSION to attribute by file. TKT-155g appears only in the L6/C11c HISTORICAL-DISCLOSED class (pre-200 ticket carrying a `Priority:` line — reported, never fixed, never blocks). The read-only gate rewrote nothing under docs/; the only edit is this one appended Audit row. Status left `in-progress`; no AC box, decision row, session file or index touched; no push. |
| 2026-11-26 | frontend-lead (closer) | **Close verdict — final live-session-entry reopen** (QA rows + grade A review + final doc gate; all AC boxes ticked, zero waivers) | Reopened live-session-entry slice closed. QA rows cited: frontend-testing testing gate at HEAD `59ce8e694dfd6fafbc669bbacd57a66978bf6e5d` (AC21–AC23 appended and ticked as the operative superseding bars, nx 5 suites / 32 tests, direct jest 4 suites / 23 tests) and frontend-qa static gate (web tsc exit 0; scoped eslint on the three production paths exit 0; added-line audit clean); **grade A code review** by frontend-lead (independent, not the implementer) with per-criterion A Quality / B Pragmatic / C Secure / D Production-grade / E Testability / F Goal & Scope / G Hygiene evidence (row filed by frontend-lead, review HEAD `0a6537c9e6b55dfcc463c4610251bd8e2dfbba2b`); **FINAL doc-integrity gate** by devops-qa PASS, REGRESSION=0, VERDICT PASS. Re-verified at close: `node scripts/gate-doc-integrity.mjs --quiet` exit 0 REGRESSION=0 (HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1), `node scripts/gate-done-ac-ticked.mjs` exit 0 REGRESSION=0, `node scripts/gate-audit-placeholder.mjs` exit 0 REGRESSION=0. Full landing SHAs (all `Refs: TKT-155g`): reopen `83758390173ef4329d6a4727acecd0773dc684ad`, code `59ce8e694dfd6fafbc669bbacd57a66978bf6e5d`, testing + AC21–23 `08ab4c065b96d716d0e49f83d32262279ea23397`, static `0a6537c9e6b55dfcc463c4610251bd8e2dfbba2b`, grade A review `37019360dbc8a04916154ab374b012af6da4c6fd`, final doc gate `f455e43ba72259a93ccd3e18d10948c8a5d41525`; the earlier original-slice SHAs (promotion, original code, reopened read-contract, Core exclusion, bun placeholder fix, prior review and close verdicts) are already cited in the Audit rows above and are not re-listed here. Final behavior: the booking detail page shows an enabled Start / Join live-session entry linking to `/session/<booking id>` from the server-derived `detail.view.id` via `encodeURIComponent`; `fetchJoinTicket` POSTs the registered web BFF `POST /api/rtc/join-ticket` with the `{ room_id, peer_id }` body and a fresh `crypto.randomUUID()` peer handle per attempt, with no Signal dev `/mint` fallback; no Temporal workflow or TKT-207z `tenant.sessions` writer is required to start or join media. Disclosed residuals, not fixed by this slice: ADR-022b:91 intra-tenant room-id squatting on client-derived ids stands; the repo-wide web `.spec.ts` eslint `projectService` fault on the two join-ticket specs is pre-existing and out of scope; superseded AC5/AC6 and AC14's stale `===6` count exit 1 by design and their text and `[x]` boxes stay byte-identical (AC18–AC23 are the operative bars); no live end-to-end e2e exercise was performed — proof is hermetic jest/nx plus source pins. Status in-progress to done; README index row mirrored in the same commit. |

## Files touched (TKT-155g)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-155g-booking-detail-page.md | 2026-11-26 | (this evidence landing; `Refs: TKT-155g`) |
| docs/tickets/README.md | 2026-11-26 | (index row pre-landed under foreign `Refs: TKT-155f`; deliberately untouched) |
| apps/web/src/app/bookings/[bookingId]/page.tsx | 2026-11-26 | `0a1a77b54882623077980d2df566b7f57836171e` |
| apps/web/src/app/bookings/[bookingId]/page.spec.tsx | 2026-11-26 | `0a1a77b54882623077980d2df566b7f57836171e` |
| apps/web/src/app/bookings/page.tsx | 2026-11-26 | `0a1a77b54882623077980d2df566b7f57836171e` |
| apps/web/src/app/bookings/page.spec.tsx | 2026-11-26 | `0a1a77b54882623077980d2df566b7f57836171e` |
| apps/gateway/src/booking/booking.controller.ts | 2026-11-26 | `6a0e5515e1eae57e28e074847e6d965db2619e75` (reopened-slice fix) |
| apps/gateway/src/booking/booking.controller.read.spec.ts | 2026-11-26 | `6a0e5515e1eae57e28e074847e6d965db2619e75` (reopened-slice fix) |
| apps/gateway/src/booking/booking.read.http.spec.ts | 2026-11-26 | `6a0e5515e1eae57e28e074847e6d965db2619e75` (reopened-slice fix) |
| apps/web/src/app/bookings/[bookingId]/page.tsx | 2026-11-26 | `6a0e5515e1eae57e28e074847e6d965db2619e75` (reopened-slice fix; supersedes the prior row without rewriting it) |
| apps/web/src/app/bookings/[bookingId]/page.spec.tsx | 2026-11-26 | `6a0e5515e1eae57e28e074847e6d965db2619e75` (reopened-slice fix; supersedes the prior row without rewriting it) |
| docs/tickets/TKT-155g-booking-detail-page.md | 2026-11-26 | (this evidence landing; `Refs: TKT-155g`) |
| apps/core/internal/server/jwt_tenant_interceptor.go | 2026-11-26 | `c3c51be80086396043130b94482ad6c2c62b1bf5` (final-ruling fix) |
| apps/core/internal/server/jwt_tenant_interceptor_test.go | 2026-11-26 | `c3c51be80086396043130b94482ad6c2c62b1bf5` (final-ruling fix) |
| apps/gateway/src/provider/provider.controller.spec.ts | 2026-11-26 | `c3c51be80086396043130b94482ad6c2c62b1bf5` (final-ruling fix; `@Public` retained in source) |
| docs/tickets/TKT-155g-booking-detail-page.md | 2026-11-26 | (this final-ruling evidence landing; `Refs: TKT-155g`) |
| apps/core/internal/server/provider_grpc.go | 2026-11-26 | `68af984f2e98ac5e84470dbf4a7fa14c63f50ee0` (live-502 placeholder fix) |
| apps/core/internal/server/provider_grpc_test.go | 2026-11-26 | `68af984f2e98ac5e84470dbf4a7fa14c63f50ee0` (live-502 fix; named hermetic test) |
| docs/tickets/TKT-155g-booking-detail-page.md | 2026-11-26 | (this live-502 fix plus REQUESTED-CHANGES repair evidence landing; `Refs: TKT-155g`) |
| apps/web/src/app/bookings/[bookingId]/page.tsx | 2026-11-26 | (this live-session-entry landing; enabled session link, `Refs: TKT-155g`) |
| apps/web/src/app/bookings/[bookingId]/page.spec.tsx | 2026-11-26 | (this live-session-entry landing; enabled/navigation/encoding cases, `Refs: TKT-155g`) |
| apps/web/src/lib/rtc/join-ticket.ts | 2026-11-26 | (this live-session-entry landing; registered BFF, `Refs: TKT-155g`) |
| apps/web/src/lib/rtc/join-ticket.spec.ts | 2026-11-26 | (this live-session-entry landing; BFF request-shape case, `Refs: TKT-155g`) |
| apps/web/src/lib/rtc/join-ticket-reconnect.spec.ts | 2026-11-26 | (this live-session-entry landing; fresh peer per attempt, `Refs: TKT-155g`) |
| docs/tickets/TKT-155g-booking-detail-page.md | 2026-11-26 | (this live-session-entry evidence landing; `Refs: TKT-155g`) |

## Risks / open questions

- The live-session writer (TKT-207z) remains a named handoff; when it lands, R4's disabled affordance should be replaced by a real action under a new ticket.
- The session section for this cut is Supervisor-owned and owed at the next commit boundary.
- The tree carries foreign uncommitted/staged work; stage by explicit pathspec only.
- Appended 2026-11-26: AC5/AC6 and AC14's count are superseded by addition but their text and boxes stay byte-identical by ruling; the QA/lead close must reconcile those stale bars against the operative AC18/AC19/AC20 bars rather than re-run them as gates. ADR-022b:91's intra-tenant squat residual on client-derived room ids is explicitly NOT fixed by this slice (recorded in the decision log). The web `.spec.ts` eslint projectService fault is disclosed, not repaired.
