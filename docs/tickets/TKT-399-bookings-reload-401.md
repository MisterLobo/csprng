<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-399 — Bookings page returns 401 after a hard reload (in-memory token wiped; no BFF route)

- **Type:** bugfix
- **Priority:** P0
- **Tags:** frontend, booking, security
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) implementer; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-24
- **Linked sessions:** `docs/sessions/2026-11-24.md`

## Goal

The `/bookings` page loads bookings successfully both on first navigation and after a hard browser refresh: the Next.js web tier reads the durable `csprng_auth_token` HttpOnly session cookie **server-side** in a new BFF route, attaches `Authorization: Bearer <token>` to the upstream gateway call, and relays only the gateway's status and body. The client adapter calls that relative BFF route with no bearer and no direct gateway call, so no JWT is ever exposed to JavaScript and the in-memory token cache is no longer on the bookings read path. The TKT-398 backend 503 fix stays byte-identical and working; wire-row validation, status labels, filters, and all other pages are unchanged.

## Requirements

- **R1 — Server-side durable-cookie read with no token exposure.** A new BFF GET route reads the durable `csprng_auth_token` HttpOnly cookie server-side via `request.cookies.get(SESSION_COOKIE)?.value`; the cookie value/token is never echoed in the response body, any response header, or any log; the browser never sends an `Authorization` header for this call (the client calls a relative same-origin route). `Supersedes: none`. Traced by AC1, AC2, AC3.
- **R2 — Reload-safe: no in-memory token cache on the bookings path.** Neither the BFF route nor the bookings page nor the bookings adapter reads `getCachedToken()` / `@/lib/token-store`; a full page reload cannot break the read because the credential comes from the durable cookie, not module memory. `Supersedes: none`. Traced by AC1, AC4.
- **R3 — Exact upstream request shape.** The route forwards the `cursor` and `page_size` query parameters to the gateway verbatim/safely, attaches **exactly one** upstream header (`Authorization: Bearer <token>`), and does **not** forward the browser's `Cookie` header upstream. `Supersedes: none`. Traced by AC1, AC3.
- **R4 — Fail-closed relay contract.** No cookie → 401 with a generic `{code, message}` envelope; unreachable gateway → 503 generic envelope; non-OK upstream → its own status and body relayed; 2xx with non-JSON body → 502 generic envelope; only upstream status and body are forwarded (no upstream response headers); no partial bookings list is ever fabricated. `Supersedes: none`. Traced by AC2, AC3.
- **R5 — Client adapter uses the BFF; behavior unchanged.** `listBookings` / `fetchBookingsPage` call the relative `/api/bookings` route with no bearer parameter or `Authorization` header and no `gatewayBase()`; the bookings page drops the `getCachedToken()` import and argument; existing wire-row validation, `statusLabel`, `filterBookings`, pagination, and error-state behavior stay unchanged. `Supersedes: none`. Traced by AC4, AC5.
- **R6 — Narrow fix, bookings only.** Production changes are confined to the new bookings BFF route, the bookings adapter, and the bookings page; no other page or adapter, no gateway/Core, no proto/models/migrations/schema, and no auth/crypto implementation change. `Supersedes: none`. Traced by AC6, AC7.

## Background / context

At HEAD `2b83e56e` (HEAD at cut, verified read-only; its parent `c0c862e4` is the pre-cut code state — docs-only session delta, all cited code bytes identical) the bookings read path is browser-direct and rides an in-memory bearer:

- `apps/web/src/app/bookings/page.tsx:144` — `setEntries(await listBookings(getCachedToken()));`; `getCachedToken` is imported at `:13` from `@/lib/token-store`.
- `apps/web/src/lib/token-store.ts:1-6` — the module doc states the cache "survives page navigation but not hard refreshes"; `:11` is module-level `let cachedToken: string | null = null`, and `:19-21` returns it. A hard reload creates a fresh module instance, so it returns `null`.
- `apps/web/src/lib/booking/list-bookings.ts:146-162` — `fetchBookingsPage(cursor, bearer)` builds `headers` with `Authorization: Bearer <bearer>` **only when bearer is non-null** (`:154-155`), then fetches `${gatewayBase()}/api/v1/bookings?...` **directly from the browser** (`:159`). With `null` bearer the header is omitted, the gateway fails closed with 401, and the page renders its error state. The literal comment at `:235-236` confirms "a null bearer omits the header so the gateway's 401 envelope surfaces as the page's error state" — this behavior was deliberate while the in-memory cache was assumed available.
- `apps/web/src/app/dashboard/page.tsx:65` — `GET /api/auth/session` returns only session STATE (`authenticated` / subject / roles), never the token: the cookie is `HttpOnly` by design. Rehydrating dashboard state is therefore **not** a fix for this path — the client cannot rebuild the bearer from it.
- The repo's established reload-safe pattern is TKT-290a: `apps/web/src/app/api/discovery/providers/route.ts:86-124` (mirrored in discovery/ranked, provider-journey/[...path], rtc/join-ticket). It reads `request.cookies.get(SESSION_COOKIE)?.value` at `:87`, fails closed with a generic 401 envelope at `:88-90`, sends exactly one upstream header (`Authorization: \`Bearer ${token}\``, `:96-98`), never forwards the browser `Cookie` header, relays only status and body (`:104-124`), and forwards no upstream response headers. It is a GET with no body, so it adds no CSRF surface.
- `find apps/web/src/app/api -iname '*booking*'` is empty at HEAD: **no bookings BFF route exists**. That is the gap this ticket fills.

User report (2026-11-24): "works at first but after page reload 401 / bookings page 401 after page reload." First navigation succeeds because the cache is warm and because TKT-398's backend fix now gets the read past the store; the reload wipes the cache and the header-less gateway call 401s.

USER RULING (2026-11-24, binding): scope is **bookings only** — not a sweep of all direct-bearer calls. The fix is a cookie→bearer BFF proxy following the TKT-290a pattern. The TKT-398 backend 503 fix is WORKING and must not be touched.

Migration policy §0 (`docs/architecture/migration-policy.md#0-scope`) is explicitly OUT OF SCOPE: no new table, column, constraint, index, default, RLS policy, seed/backfill, or stored-shape change; no path under `apps/core/internal/models/`, `apps/core/migrations/`, or tenant-schema DDL is touched, so the Go-first chain (§1) does not bind and no policy-citation AC is required (§0's pure-read carve-out).

## Scope

- In scope:
  - New file `apps/web/src/app/api/bookings/route.ts` — GET BFF proxy, TKT-290a shape, cookie name `csprng_auth_token`, upstream `GET /api/v1/bookings` with `cursor`/`page_size`, status+body relay only.
  - New file `apps/web/src/app/api/bookings/route.spec.ts` — offline (global `fetch` stubbed) proxy contract spec with the five named cases in `## Implementation details`.
  - `apps/web/src/lib/booking/list-bookings.ts` — `fetchBookingsPage` fetch target becomes the relative `/api/bookings` route; drop the bearer parameter, the `Authorization` header, and the `gatewayBase()` import; `listBookings` drops its `bearer` argument. Wire-row validation, `isWireRow`, `mapWireRow`, `statusLabel`, `filterBookings`, pagination loop, and `JourneyApiError` mapping stay byte-identical.
  - `apps/web/src/lib/booking/list-bookings.spec.ts` — update the `global.fetch` mock/assertions to the relative route and no `Authorization` header; cases and coverage unchanged.
  - `apps/web/src/app/bookings/page.tsx` — drop the `getCachedToken` import (`:13`) and pass no argument to `listBookings()` (`:144`).
  - `apps/web/src/app/bookings/page.spec.tsx` — only if a mock must be adjusted to the new seam; rendering/filter/status behavior and its five named cases stay unchanged.
  - This ticket file and the single `docs/tickets/README.md` index row.
- Out of scope / non-goals:
  - Gateway and Core: **no change** — the TKT-398 backend fix stays byte-identical; no gateway controller, gRPC handler, store, or mapper path is touched.
  - Discovery, discovery/ranked, provider-journey/[...path], rtc/join-ticket BFF routes — mirrored as the pattern, never edited.
  - Dashboard, NavMenu, start/landing page, `token-store.ts` (kept for the other pages that still use it), and all other client direct-bearer calls (out of scope per the user ruling 2026-11-24).
  - Shared jest config (`apps/web/jest.config.cts`), root `eslint.config.mjs`, and `apps/web/tsconfig.json` — consumed unchanged; a pre-existing `.spec.ts` lint/project-service fault is recorded in the Decision log, not repaired here.
  - Proto, generated code, models, migrations, schema DDL, lockfiles.
- Explicit interface boundaries (which half is this ticket's work, per interface consumed):
  - `GET /api/v1/bookings` gateway contract — **read-only consumed**: props `cursor` and `page_size`; wire body `{bookings, next_cursor}`; error envelopes. The gateway team owns it; this ticket only calls it from the new route. No gateway byte changes.
  - Session cookie `csprng_auth_token` — **read-only consumed**: this ticket reads it server-side; its attributes (`HttpOnly`, `Path=/`, `SameSite=Lax`) and the login path that sets it belong to the auth lane and are untouched.
  - `JourneyApiError` / `ErrorEnvelope` (`apps/web/src/lib/booking/api.ts`, `apps/web/src/lib/tenant-journey/api.ts`) — **read-only consumed**: the adapter keeps using the shared class and envelope shape; this ticket does not change either definition. The BFF route defines its own local generic `{code, message}` envelope exactly as TKT-290a does (no shared-shape change).
  - `gatewayBase` — **read-only consumed**: used only inside the new BFF route on the server; removed from the client adapter. Definition untouched.
  - TKT-290a BFF pattern (`apps/web/src/app/api/discovery/providers/route.ts`) — **pattern reference only**; mirrored, never edited.
  - TKT-398 backend read path — **read-only, works**; no change under any circumstance in this ticket.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. At commit `2b83e56e` (HEAD at cut), sign in so the durable HttpOnly `csprng_auth_token` cookie is set and the TKT-070 in-memory token cache is warm.
2. Navigate to `/bookings` via in-app navigation (NavMenu link, TKT-393): the page loads bookings (cache is warm; TKT-398 backend fix gets the read past the store).
3. Hard-reload the page (Ctrl/Cmd+R or F5). A fresh JS module instance resets `cachedToken` to `null` (`apps/web/src/lib/token-store.ts:11`).
4. `load()` (`apps/web/src/app/bookings/page.tsx:144`) calls `listBookings(getCachedToken())` → `null` bearer. `fetchBookingsPage` (`apps/web/src/lib/booking/list-bookings.ts:154-155`) omits `Authorization` and fetches `${gatewayBase()}/api/v1/bookings?...` from the browser at `:159`.
5. The gateway's fail-closed auth returns 401; the page shows its error state instead of the list. The dashboard's `GET /api/auth/session` (`apps/web/src/app/dashboard/page.tsx:65`) cannot help — it returns only session state, never the HttpOnly token.

**Expected:** after a hard reload, `/bookings` returns 200 with the tenant's bookings (or an empty list), identical to first navigation, with no token readable by JavaScript.

**Actual:** 401 on `/bookings` after hard reload; user symptom (2026-11-24): "works at first but after page reload 401 / bookings page 401 after page reload." Deterministic from source: null bearer ⇒ no `Authorization` header ⇒ gateway 401.

**Reproduces on:** commit `2b83e56e` (HEAD at cut), web app in a browser with a valid session; no gateway or DB change needed to observe the header omission.

**The fix** — narrow, cause-level, no symptom patch:

- NEW `apps/web/src/app/api/bookings/route.ts` — modeled on `apps/web/src/app/api/discovery/providers/route.ts:86-124`: `const token = request.cookies.get(SESSION_COOKIE)?.value ?? ''` where `SESSION_COOKIE = 'csprng_auth_token'`; no cookie → generic 401; build the upstream URL from the incoming `cursor` / `page_size` params; `fetch(gatewayBase() + '/api/v1/bookings?' + params, { method: 'GET', headers: { Authorization: \`Bearer ${token}\` } })`; no browser `Cookie` forwarded; catch network error → generic 503; non-JSON 2xx → generic 502; non-OK → relay upstream status + body; OK → relay upstream status + JSON body; no upstream response headers copied; no logging of token or body.
- `apps/web/src/lib/booking/list-bookings.ts:159` — fetch target `${gatewayBase()}/api/v1/bookings?...` → relative `/api/bookings?...`; `:148` drop the `bearer` argument; `:154-155` drop the `headers` object and `Authorization` assignment; `:238-249` `listBookings()` no longer takes/passes a bearer. All validation/mapping code stays byte-identical.
- `apps/web/src/app/bookings/page.tsx:13` — remove `import { getCachedToken } ...`; `:144` — `listBookings(getCachedToken())` → `listBookings()`.
- NEW `apps/web/src/app/api/bookings/route.spec.ts` and update `apps/web/src/lib/booking/list-bookings.spec.ts`'s fetch mock (test-only).

Why this is the cause, not a symptom: the reload wipes an in-memory cache by design; the durable HttpOnly cookie survives it. Reading that cookie **server-side** in a same-origin BFF removes the cache from the path entirely, so the upstream always gets exactly one bearer without JS ever seeing it. Patching the client to "remember" the token, or re-sending a stale state endpoint, would leave the root cause (browser-held bearer) intact.

## Implementation details

- Route file: `apps/web/src/app/api/bookings/route.ts`, exporting a single `export async function GET(request: NextRequest)`. Constants: `const SESSION_COOKIE = 'csprng_auth_token'` and `const BOOKINGS_UPSTREAM_PATH = '/api/v1/bookings'`, mirroring TKT-290a's `SESSION_COOKIE` / `PROVIDERS_UPSTREAM_PATH` naming.
- Generic envelopes (local to the route, same shape as TKT-290a): `{code: 'unauthenticated', message: 'Session expired or invalid. Please sign in again.'}` → 401; `{code: 'upstream_unavailable', message: 'Bookings service is temporarily unavailable.'}` → 503; `{code: 'upstream_error', message: 'Bookings service returned an unexpected response.'}` → 502. No token, cookie, upstream request ID, or raw body is placed in any envelope, header, or log.
- Query forwarding: read `request.nextUrl.searchParams.get('cursor')` and `('page_size')`; set them on a new `URLSearchParams` only when non-null; the adapter always sends `page_size=100` and an omitted/empty `cursor` on page 1. The upstream URL is `gatewayBase() + BOOKINGS_UPSTREAM_PATH + '?' + params.toString()`. No other incoming query param or header is forwarded.
- Exactly one upstream header: `headers: { Authorization: \`Bearer ${token}\` }`. No `Cookie`, no `Content-Type`, no spread of `request.headers`. The browser-side adapter sends no headers at all.
- Relay: `const raw = await upstream.text().catch(() => '')`; `parseJsonBody(raw)` (a local try/catch JSON.parse returning `undefined` on failure). `!upstream.ok` → relay with `upstream.status` (JSON parsed → `NextResponse.json(parsed, {status})`, else plain text with `Content-Type: text/plain; charset=utf-8`). `upstream.ok && parsed === undefined` → 502 generic envelope. Otherwise `NextResponse.json(parsed, {status: upstream.status})`. No upstream response headers are copied, no list is fabricated, and no `console.*` call appears in the route.
- Adapter: `async function fetchBookingsPage(cursor: string)` (bearer parameter removed) fetches `/api/bookings?${params.toString()}` with `{ method: 'GET' }` and **no headers key**. `listBookings()` takes no arguments and calls `fetchBookingsPage(requested)`. The `gatewayBase` import is removed from `apps/web/src/lib/booking/list-bookings.ts`; `gatewayBase` remains used on the server in the new route.
- Page: `apps/web/src/app/bookings/page.tsx:13` import removed; `:144` call becomes `setEntries(await listBookings());`. No other line in the page changes.
- New proxy spec `apps/web/src/app/api/bookings/route.spec.ts`: carry a per-file `/** @jest-environment node */` docblock exactly like `apps/web/src/app/api/discovery/providers/route.spec.ts:1-3` — the app jest environment is jsdom and `next/server` extends `Request` at import time (jsdom has no `Request` global). Stub global `fetch`; never reach a real gateway. Exactly five top-level named cases, with these literal names:
  1. `no cookie returns 401 with a generic envelope without calling the gateway`
  2. `cookie present sends exactly one bearer and no Cookie header upstream`
  3. `upstream non-OK status and body are relayed verbatim`
  4. `2xx non-JSON body returns 502`
  5. `never echoes the token to the browser`
- Adapter spec `apps/web/src/lib/booking/list-bookings.spec.ts`: keep all six cases; update the URL assertion to `toContain('/api/bookings')` (not `/api/v1/bookings`), remove `Authorization` header assertions, and call `listBookings()` with no argument. The `page_size=100`, cursor-loop, wire-row mapping, malformed-body, unknown-status, and empty-list assertions stay as they are.
- Page spec `apps/web/src/app/bookings/page.spec.tsx`: keep its five named cases and the mock of `@/lib/booking/list-bookings`; only the mocked call signature changes if it pins the old bearer argument.
- Consumed-interface boundaries are as stated in `## Scope`; no interface signature, struct field, envelope definition, shared jest config, or tsconfig change is made. No live infra, no DB, no service restart, and no credentials are needed — the proxy spec stubs global `fetch` and runs offline.

## Plan

1. Cut the new BFF route `apps/web/src/app/api/bookings/route.ts` from the TKT-290a pattern; add its five-case spec `route.spec.ts` with the `@jest-environment node` docblock.
2. Repoint the adapter to `/api/bookings`, drop the bearer parameter/header and `gatewayBase` import; update the adapter spec's fetch mock and assertions.
3. Drop the `getCachedToken` import and argument in the bookings page; adjust the page spec mock only if required.
4. Run AC1–AC7 verbatim from the repository root (fail-closed guards, logs under repo-root `tmp/`), paste evidence into `## Verification`.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suites (`bunx nx test @csprng/web --testPathPatterns=... --runInBand --skip-nx-cache`), the type gate (`cd apps/web && bunx tsc --noEmit -p tsconfig.json`) and scoped lint, and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. **Full review is mandatory regardless of line count**: the change touches the auth/cookie path (house-rules risk escalation).
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed under `Refs: TKT-399`, QA green and the `grade A`/`A+` review row cited from `## Audit`; record the close verdict + commit SHAs and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. Rows are append-only: new dated rows supersede, never rewrite existing rows.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-24 | Cut one P0 bugfix ticket, status `draft`, all ACs unticked, for the bookings reload-401 only | Root cause is browser-direct bearer transport from a module-level in-memory cache that a hard reload wipes (`token-store.ts:11`, `page.tsx:144`, `list-bookings.ts:154-159`). A real logged-in user cannot read bookings after refresh, and P0 is the user-reported live blocker. Cutting at `draft` keeps the promotion loop separate per the standing pre-flight rule. | Sweeping all direct-bearer client calls (rejected: user ruling 2026-11-24 limits scope to bookings); flipping to `open` or dispatching now (rejected: no dual-lane ACCEPT yet); ticking ACs at cut (rejected: no bars run against a built slice). |
| 2026-11-24 | Fix mechanism: new cookie→bearer BFF GET route following TKT-290a | `apps/web/src/app/api/discovery/providers/route.ts:86-124` already solves the identical "in-memory token lost on refresh" failure with a server-side HttpOnly cookie read, one upstream bearer, status+body-only relay, and generic fail-closed envelopes. Reusing the established pattern avoids inventing a transport and keeps the JWT away from JS. | Client-side token refresh from `/api/auth/session` (rejected: that endpoint returns only session STATE, never the HttpOnly token — `dashboard/page.tsx:65`); storing the token in localStorage/sessionStorage (rejected: exposes the JWT to JS, breaks HttpOnly); changing the gateway to accept cookie auth (rejected: gateway/Core out of scope and TKT-398 must stay byte-identical). |
| 2026-11-24 | Dashboard session-state rehydration explicitly NOT a fix | `GET /api/auth/session`(`apps/web/src/app/dashboard/page.tsx:65`) returns `authenticated`/subject/roles only. The cookie is HttpOnly by design, so the client cannot reconstruct `Authorization: Bearer <token>` from it. Any state-only rehydration still leaves a header-less gateway call and the same 401. | Reusing dashboard rehydration (rejected: no token material — the fix would be a no-op); relaxing HttpOnly (rejected: auth/security change out of scope and a credential-exposure regression). |
| 2026-11-24 | TKT-398 backend 503 fix stays byte-identical | First navigation already succeeds because TKT-398's UUID-kid + 503-mapper fix gets the read past the store. The reload failure is a web transport defect, not a backend defect; touching Core/gateway would risk reopening the just-closed live incident. User ruling 2026-11-24 explicitly says TKT-398 is working and must not be touched. | Re-opening TKT-398 or editing `booking_grpc.go` / `errors.go` (rejected: out of scope, working code); compensating in the gateway for a missing header (rejected: would weaken fail-closed auth). |
| 2026-11-24 | Scope guard is a true allowlist with a class-3-safe path derivation | AC6 derives the path set only from `git log --grep='Refs: TKT-399'` commit messages (never from grep text written in the AC itself), then applies a `grep -vE` allowlist-inverse plus a forbidden-path count guard and two presence guards. This fails closed on a novel out-of-scope path and on an empty path set. | Denylist of forbidden paths only (rejected: a novel path would slip through); deriving paths from the ticket file's own AC text (rejected: self-matching class-3 defect). |
| 2026-11-24 | Pin verified toolchain commands; full-project `nx lint` is a disclosed baseline red, not an AC | Measured at cut: `bunx nx show projects` → the project is `@csprng/web` (not `web`); Jest 30 rejects `--testPathPattern` and requires `--testPathPatterns`; `bunx nx test @csprng/web --testPathPatterns=<file> --runInBand --skip-nx-cache` exits 0 with `Test Suites: 1 passed, 1 total` / `Tests: N passed, N total`; `cd apps/web && bunx tsc --noEmit -p tsconfig.json` exits 0; `bunx nx lint @csprng/web` is RED at HEAD (104 problems: 67 errors, 37 warnings, all pre-existing/foreign). Pinning a permanently red full-lint as a pass bar would be a class-2 defect, so AC7 pins the green tsc gate plus scoped eslint over the three production files. | `bunx nx test web ...` (rejected: wrong project name); `--testPathPattern` (rejected: Jest 30 error, verified exit 1); full `nx lint @csprng/web` (rejected: red baseline); scoped eslint over `route.spec.ts` (rejected: `apps/web/tsconfig.json:43` excludes `src/**/*.spec.ts` and root `eslint.config.mjs:67-72` allowlists only two web `.spec.ts` files, so a new `.spec.ts` hits a pre-existing projectService parsing fault — recorded, not repaired here). |
| 2026-11-24 | Full QA-stage code review required regardless of line count | The change introduces the server-side bearer attach point and touches the auth/cookie path; house rules risk-escalate auth/authz and wire/header handling regardless of the production line count. The review must be by `frontend-lead`, never the implementer, `A` floor, with a `## Audit` grade row for `L8`. | Narrow ≤5-line path (rejected: risk escalation overrides the count); implementer self-review (rejected: independence is the point). |
| 2026-11-24 | Migration policy §0 out of scope; no ADR authored | Pure web transport fix: no schema, model, migration, RLS, seed/backfill, or stored-shape change; the §0 Go-first chain does not bind. ADR authorship belongs to the architect lane and no architecture decision is being made — the TKT-290a pattern is already the established one. | Adding a migration or ADR (rejected: out of scope; nothing to decide beyond this ticket's log). |
| 2026-11-24 | This slice is ticket docs only; no session-log edit, no code, no AC ticks, no dispatch, no push | The brief scopes the slice to the new ticket and the README index row; the linked session file already exists and session coverage for this cut is the Supervisor's call. Staging is by explicit pathspec to protect the many other lanes' uncommitted work in the shared tree. | Appending a session section here (rejected: outside "ticket docs only" — flagged as a coverage follow-up for the Supervisor); `git add -A` / `git add .` (rejected: would sweep other lanes' work); `git push` (rejected: unconditional hard rule). |
| 2026-11-24 | Apply pass-1 pre-flight fix set (F1 blocking, F2/F3 advisory) as ticket text only, with one new decision row | Lifecycle lane ACCEPTed; technical lane HOLDed on F1. F1: the R4 non-OK non-JSON relay mandated by this ticket's Implementation details adds a second `headers: {` block (sibling `apps/web/src/app/api/discovery/providers/route.ts` verified at 2), so the old `h -eq 1` bar failed a faithful implementation; replaced it with an exactly-one bearer-attach count plus a zero `request.headers` forward count, and aligned AC2's explanatory prose and cut-time evidence echo. F2: tightened AC6's allowlist from the whole `docs/tickets/` + `docs/sessions/` trees to the TKT-399 ticket, the README and `docs/sessions/2026-11-24.md`, keeping empty-set fail-closed and the forbidden-path count guard. F3: corrected HEAD at cut from the pre-cut parent `c0c862e4` to `2b83e56e` (`git rev-parse HEAD` and `git show --stat 2b83e56e`), keeping the parent labeled as the pre-cut code state. Ticket stays `draft`, all 7 ACs unticked; fresh dual-lane pass-2 re-review owed within the 10-pass cap. | Keeping `h -eq 1` and dropping the R4 plain-text relay (rejected: passes the AC by breaking a mandated contract — a symptom patch); keeping the broad `docs/tickets/` + `docs/sessions/` allowlist (rejected: a stray `TKT-398` edit would pass); keeping `c0c862e4` as HEAD at cut (rejected: factually wrong — it is the parent with a docs-only delta); editing code, ticking ACs, flipping status, changing the README, or pushing (rejected: pass-1 is ticket text only and dispatch is the user's ruling). |
| 2026-11-24 | Promote TKT-399 `draft → open` by addition (flip record) and mirror the README index row in the same commit, per the 2026-11-14 auto-promotion ruling | Pre-flight pass-2 returned ACCEPT from both read-only lanes at the SAME HEAD `78068a9f`: frontend-qa (technical) found all 7 AC bars executable, non-vacuous and fail-closed with implementation-detail grade A−; project-manager (lifecycle) found 13/13 PASS with the 10-row decision log append-only intact. Pass history — pass-1: lifecycle ACCEPT, technical HOLD on F1, because AC2 pinned a `headers: {` block count of 1 that a faithful R4 implementation cannot meet (the non-OK non-JSON plain-text relay mandates a second `headers: {` block; the sibling TKT-290a route has 2); fixed at `78068a9f` by replacing it with an exactly-one bearer-attach guard plus a zero `request.headers`-forward guard. F2 tightened the AC6 allowlist from the whole `docs/tickets/` + `docs/sessions/` trees down to this ticket, the README and the `docs/sessions/2026-11-24.md` session file, keeping empty-set fail-closed and the forbidden-path count guard. F3 corrected the HEAD-at-cut cite from the pre-cut parent `c0c862e4` to `2b83e56e`. Fresh pass-2 re-review at `78068a9f` returned dual ACCEPT. The 2026-11-14 standing ruling auto-promotes on all-ACCEPT at one HEAD: the ticket status, README row and this flip record change in ONE commit and need no separate dispatch instruction; all 7 ACs stay unticked; implementation dispatch remains the user's explicit ruling. Non-blocking disclosures recorded and NOT acted on: a reports-only coverage probe, plus advisory A1 (case-sensitive cookie guard), A2 (comment-fragile cache guard) and A3 (bearer literal appears in comments) — none is a pass bar. Prior decision rows are byte-identical; this row is appended only. | Flip without dual ACCEPT at one HEAD (rejected: auto-promotion requires both halves at the same HEAD); dispatch the build now (rejected: dispatch is a separate user ruling); tick ACs (rejected: no bars run against a built slice); act on A1/A2/A3 or the coverage probe (rejected: non-blocking reports only — do NOT act); rewrite a prior decision row or add an extra hunk (rejected: append-only, one-logical-change commit); touch code, sessions or push (rejected: ticket docs only, no push). |
| 2026-11-24 | Implement the bookings-only TKT-290a BFF proxy and land code plus this decision row as two scoped `Refs: TKT-399` commits after all seven AC bars passed | The hard reload wipes the module-level cache, so the durable HttpOnly cookie must be read server-side. New `apps/web/src/app/api/bookings/route.ts` mirrors `apps/web/src/app/api/discovery/providers/route.ts`: cookie name `csprng_auth_token`, exactly one upstream bearer attach, no forwarded browser cookie header, only `cursor` and `page_size` passed through, upstream status and body relayed only, generic 401/503/502 envelopes, no copied response headers and no logging. The adapter drops its bearer parameter and header and fetches the relative `/api/bookings` route; the page drops its in-memory-cache import and argument. Wire-row validation, mapping, filters, pagination and error behavior stay unchanged. AC1-AC7 all pass with the pinned fail-closed guards, including five named proxy cases, six adapter cases and five page cases. | Deferring the fix or touching the gateway/Core (rejected: user ruling 2026-11-24 limits scope to bookings and TKT-398 is working); keeping a client-held bearer or localStorage (rejected: exposes the JWT to JavaScript and leaves the reload root cause intact); a compat argument-bearing seam (rejected: the ticket pins a no-argument `listBookings()` and AC4 forbids a client bearer); sweeping other direct-bearer client calls into this ticket (rejected: out of scope per the same ruling); ticking ACs, flipping status, closing, pushing or editing session logs (rejected: implementer slice ends at code and this decision row). |

## Acceptance criteria

All AC shell blocks below assume `set -euo pipefail` and run from the repository root (the path printed by `git rev-parse --show-toplevel`) unless a `cd` is shown. Every `grep -c` count is captured with `|| true` and compared to an exact integer so a zero count cannot pass by grep's exit 1; `test -f` fails a missing file explicitly. Every test run writes a nonempty log under repo-root `tmp/` and is guarded by the exact `Test Suites: 1 passed, 1 total` line, a positive `Tests: <n> passed, <n> total` line, and a source guard naming the expected test cases — so "0 tests selected, exit 0" and a silently renamed/removed test both fail the bar. Jest's ANSI color codes are stripped into a shell variable before those greps (verified at cut: raw output carries `\x1b[...m` between the label and the count).

- [x] **AC1 — BFF route exists and is reload-safe (R1, R2, R3).** Evidence: testing lane green (route guards echoed; cookie=csprng_auth_token, cache refs 0/0) + grade A review (87eb32e5). Pass bar:
  ```
  test -f apps/web/src/app/api/bookings/route.ts
  grep -qF 'request.cookies.get' apps/web/src/app/api/bookings/route.ts
  grep -qF 'const SESSION_COOKIE = '\''csprng_auth_token'\''' apps/web/src/app/api/bookings/route.ts
  grep -qF 'Authorization: `Bearer ${token}`' apps/web/src/app/api/bookings/route.ts
  grep -qF 'api/v1/bookings' apps/web/src/app/api/bookings/route.ts
  grep -qF 'cursor' apps/web/src/app/api/bookings/route.ts
  grep -qF 'page_size' apps/web/src/app/api/bookings/route.ts
  g=$(grep -cF 'getCachedToken' apps/web/src/app/api/bookings/route.ts || true); test "$g" -eq 0
  t=$(grep -cF 'token-store' apps/web/src/app/api/bookings/route.ts || true); test "$t" -eq 0
  echo "AC1: route file present; cookie=csprng_auth_token; cache refs=$g/$t"
  ```
  The token is read from the durable cookie server-side and no in-memory token-cache symbol appears in the route. A differently named cookie or a missing header literal fails closed.

- [x] **AC2 — No token leakage and no upstream Cookie/header forwarding (R1, R4).** Evidence: testing lane green (leak=0 quoted-cookie=0 bearer-attaches=1 forwarded-headers=0) + grade A review (87eb32e5). Pass bar:
  ```
  test -f apps/web/src/app/api/bookings/route.ts
  leak=$(grep -cE 'console\.(log|error|warn)|Set-Cookie|res\.headers|response\.headers' apps/web/src/app/api/bookings/route.ts || true); test "$leak" -eq 0
  ck=$(grep -cE "['\"]cookie['\"]" apps/web/src/app/api/bookings/route.ts || true); test "$ck" -eq 0
  b=$(grep -cF 'Authorization: `Bearer ${token}`' apps/web/src/app/api/bookings/route.ts || true); test "$b" -eq 1
  fh=$(grep -cE 'request\.headers|\.\.\.request\.headers' apps/web/src/app/api/bookings/route.ts || true); test "$fh" -eq 0
  grep -qF 'upstream.status' apps/web/src/app/api/bookings/route.ts
  grep -qF 'NextResponse.json' apps/web/src/app/api/bookings/route.ts
  test -f apps/web/src/app/api/bookings/route.spec.ts
  grep -qF 'never echoes the token to the browser' apps/web/src/app/api/bookings/route.spec.ts
  echo "AC2: leak=$leak quoted-cookie=$ck bearer-attaches=$b forwarded-headers=$fh"
  ```
  `leak=0` covers logging, `Set-Cookie` echo, and response-header forwarding; `quoted-cookie=0` forbids a `Cookie` header literal while `request.cookies.get` (AC1) remains the only cookie access. `bearer-attaches=1` pins exactly one upstream bearer attach (the same literal AC1 checks), and `forwarded-headers=0` forbids any `request.headers` read or spread. The `headers: {` block count is deliberately not pinned: R4 requires the non-OK non-JSON relay to carry a second `headers: {` block with `Content-Type: text/plain; charset=utf-8` (the TKT-290a pattern — the sibling route has 2 blocks, verified), so a faithful implementation has two and the old count guard fails it. The named proxy-spec case pins the no-echo assertion.

- [x] **AC3 — Proxy contract spec is green with all five named cases (R3, R4).** Evidence: testing lane green (proxy spec 5/5 named cases) + grade A review (87eb32e5). Pass bar:
  ```
  mkdir -p tmp
  bunx nx test @csprng/web --testPathPatterns=bookings/route.spec.ts --runInBand --skip-nx-cache 2>&1 | tee tmp/tkt399-ac3.out
  test -s tmp/tkt399-ac3.out
  c=$(sed -E 's/\x1B\[[0-9;]*[mK]//g' tmp/tkt399-ac3.out)
  grep -qF 'Test Suites: 1 passed, 1 total' <<<"$c"
  grep -qE 'Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' <<<"$c"
  grep -qF 'Ran all test suites' <<<"$c"
  test -f apps/web/src/app/api/bookings/route.spec.ts
  grep -qF '@jest-environment node' apps/web/src/app/api/bookings/route.spec.ts
  for n in 'no cookie returns 401 with a generic envelope without calling the gateway' \
           'cookie present sends exactly one bearer and no Cookie header upstream' \
           'upstream non-OK status and body are relayed verbatim' \
           '2xx non-JSON body returns 502' \
           'never echoes the token to the browser'; do
    grep -qF "$n" apps/web/src/app/api/bookings/route.spec.ts
  done
  ```
  The project name and flag spelling are pinned from the verified cut-time commands (`@csprng/web`, `--testPathPatterns`). A missing/renamed spec, a zero-test selection, or any missing named case fails closed.

- [x] **AC4 — Adapter and page call the BFF with no client bearer (R2, R5).** Evidence: testing lane green (adapter spec 6/6, relative route, no bearer; AC1/2 guards) + grade A review (87eb32e5). Pass bar:
  ```
  grep -qF '/api/bookings' apps/web/src/lib/booking/list-bookings.ts
  g=$(grep -cF 'gatewayBase()' apps/web/src/lib/booking/list-bookings.ts || true); test "$g" -eq 0
  a=$(grep -cF 'Authorization' apps/web/src/lib/booking/list-bookings.ts || true); test "$a" -eq 0
  c=$(grep -cF 'getCachedToken' apps/web/src/app/bookings/page.tsx || true); test "$c" -eq 0
  grep -qF 'listBookings()' apps/web/src/app/bookings/page.tsx
  grep -qF "toContain('/api/bookings')" apps/web/src/lib/booking/list-bookings.spec.ts
  old=$(grep -cF "toContain('/api/v1/bookings')" apps/web/src/lib/booking/list-bookings.spec.ts || true); test "$old" -eq 0
  b=$(grep -cF "listBookings('bearer" apps/web/src/lib/booking/list-bookings.spec.ts || true); test "$b" -eq 0
  mkdir -p tmp
  bunx nx test @csprng/web --testPathPatterns=list-bookings.spec.ts --runInBand --skip-nx-cache 2>&1 | tee tmp/tkt399-ac4.out
  test -s tmp/tkt399-ac4.out
  c4=$(sed -E 's/\x1B\[[0-9;]*[mK]//g' tmp/tkt399-ac4.out)
  grep -qF 'Test Suites: 1 passed, 1 total' <<<"$c4"
  grep -qE 'Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' <<<"$c4"
  grep -qF 'Ran all test suites' <<<"$c4"
  for n in 'page_size=100' 'two pages' 'repeated cursor guard' 'malformed body' 'unknown status' 'empty list'; do
    grep -qF "$n" apps/web/src/lib/booking/list-bookings.spec.ts
  done
  echo "AC4: gatewayBase=$g Authorization=$a page-cache=$c old-url=$old"
  ```
  The six adapter cases stay named and green; the mock now asserts the relative route and no bearer. Any direct gateway call or client bearer in the adapter fails closed.

- [x] **AC5 — Bookings page spec stays green; rendering/filter/status behavior unchanged (R5).** Evidence: testing lane green (page spec 5/5 named cases) + grade A review (87eb32e5). Pass bar:
  ```
  mkdir -p tmp
  bunx nx test @csprng/web --testPathPatterns=bookings/page.spec.tsx --runInBand --skip-nx-cache 2>&1 | tee tmp/tkt399-ac5.out
  test -s tmp/tkt399-ac5.out
  c5=$(sed -E 's/\x1B\[[0-9;]*[mK]//g' tmp/tkt399-ac5.out)
  grep -qF 'Test Suites: 1 passed, 1 total' <<<"$c5"
  grep -qE 'Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' <<<"$c5"
  grep -qF 'Ran all test suites' <<<"$c5"
  test -f apps/web/src/app/bookings/page.spec.tsx
  for n in 'renders filter tabs' 'renders booking cards' 'filterBookings treats EXPIRED' 'renders the error state' 'renders the service badge'; do
    grep -qF "$n" apps/web/src/app/bookings/page.spec.tsx
  done
  ```
  All five named page cases must remain in the spec and the suite must report a positive passing count; a renamed or dropped case fails closed.

- [x] **AC6 — Commit path set is the narrow allowlist (R6).** Evidence: testing lane green (Refs path set 7/7 allowlisted, out-of-scope empty, forbidden 0) + grade A review (87eb32e5). Pass bar (run after this ticket's commits exist; no self-matching ADDED greps used):
  ```
  paths=$(git log --format='%H' --grep='Refs: TKT-399' | while read s; do git show --pretty=format: --name-only "$s"; done | sed '/^$/d' | sort -u)
  printf '%s\n' "$paths" | grep -qF 'apps/web/src/app/api/bookings/route.ts'
  printf '%s\n' "$paths" | grep -qF 'apps/web/src/lib/booking/list-bookings.ts'
  out=$(printf '%s\n' "$paths" | grep -vE '^apps/web/src/app/api/bookings/(route\.ts|route\.spec\.ts)$|^apps/web/src/lib/booking/list-bookings(\.spec)?\.ts$|^apps/web/src/app/bookings/page(\.spec)?\.tsx$|^docs/tickets/(README\.md|TKT-399-bookings-reload-401\.md)$|^docs/sessions/2026-11-24\.md$' || true); test -z "$out"
  bad=$(printf '%s\n' "$paths" | grep -cE '(^|/)apps/(core|gateway|admin|ops|signal|ai|parser|web-e2e)/|\.proto$|apps/core/internal/models/|apps/core/migrations/|^eslint\.config\.|^apps/web/jest\.config|^apps/web/tsconfig' || true); test "$bad" -eq 0
  echo "AC6: paths=$(printf '%s\n' "$paths" | wc -l); out-of-scope=$out; forbidden=$bad"
  ```
  The two `grep -qF` guards make an empty path set fail closed. The `grep -vE` allowlist-inverse is a true allowlist: the two new BFF files, the adapter and its spec, the page and its spec, and exactly three docs paths — `docs/tickets/README.md`, `docs/tickets/TKT-399-bookings-reload-401.md`, and `docs/sessions/2026-11-24.md` (the session record stays allowed for close) — are the **only** permitted paths; a novel path or a stray `docs/tickets/TKT-398-...md` edit fails even if the denylist misses it. The separate forbidden-path guard names the other app trees, proto, models, migrations, and shared config. Paths are derived only from commit messages carrying `Refs: TKT-399`, never from AC text.

- [x] **AC7 — Toolchain and documentation gates are green (R6).** Evidence: testing lane green (tsc + scoped eslint clean; doc-integrity REGRESSION=0; stamp gates PASS) + grade A review (87eb32e5). Pass bar:
  ```
  (cd apps/web && bunx tsc --noEmit -p tsconfig.json)
  lint=$(cd apps/web && bunx eslint src/app/api/bookings/route.ts src/lib/booking/list-bookings.ts src/app/bookings/page.tsx 2>&1); test -z "$lint"
  dri=$(node scripts/gate-doc-integrity.mjs --quiet 2>&1); echo "$dri" | grep -qF 'REGRESSION=0'
  node scripts/gate-ticket-required-sections.mjs
  node scripts/gate-session-stamp-order.mjs
  node scripts/gate-session-stamp-future.mjs
  ```
  Commands were verified at cut: the tsc command exits 0; the scoped eslint command exits 0 on the analogous existing files (`route.ts` of TKT-290a, `list-bookings.ts`, `page.tsx`) and emits no output; the doc-integrity gate reports `REGRESSION=0` and exits 0; both stamp gates exit 0. Full-project `bunx nx lint @csprng/web` is a disclosed RED baseline (104 pre-existing problems) and is deliberately NOT a bar; the new `route.spec.ts` is likewise not eslint-linted because of the pre-existing `.spec.ts` projectService fault recorded in the Decision log. No new compiler warning, lint error, console output, or deprecated API may appear in the touched production files.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1  route file present; cookie=csprng_auth_token; cache refs=0/0 (echoed by the bar)
AC2  leak=0 quoted-cookie=0 bearer-attaches=1 forwarded-headers=0; named no-echo case present in spec
AC3  bunx nx test @csprng/web --testPathPatterns=bookings/route.spec.ts --runInBand --skip-nx-cache → tmp/tkt399-ac3.out, 1 suite + named cases
AC4  bunx nx test @csprng/web --testPathPatterns=list-bookings.spec.ts --runInBand --skip-nx-cache → tmp/tkt399-ac4.out, 6 cases, relative route, no bearer
AC5  bunx nx test @csprng/web --testPathPatterns=bookings/page.spec.tsx --runInBand --skip-nx-cache → tmp/tkt399-ac5.out, 5 cases
AC6  Refs: TKT-399 path set = true allowlist (grep -vE inverse empty); forbidden count = 0
AC7  tsc --noEmit, scoped eslint, doc-integrity REGRESSION=0, required-sections, stamp order/future → exit 0
```

Cut-time verification (ticket docs only, no code):

```
bunx nx show projects                                  → @csprng/web present (project name pinned)
bunx nx test @csprng/web --testPathPatterns=list-bookings.spec.ts --runInBand --skip-nx-cache → exit 0; 1 suite, 6 tests passed
bunx nx test @csprng/web --testPathPattern=...          → exit 1 (Jest 30: option replaced by --testPathPatterns)
(cd apps/web && bunx tsc --noEmit -p tsconfig.json)     → exit 0
bunx nx lint @csprng/web                                → exit 1 (104 pre-existing problems; disclosed, not a bar)
node scripts/gate-doc-integrity.mjs --quiet             → REGRESSION=0, exit 0
node scripts/gate-ticket-uniqueness.mjs                 → PASS, 0 duplicates
node scripts/gate-session-stamp-order.mjs               → PASS, 0 violations
node scripts/gate-session-stamp-future.mjs              → PASS, AHEAD=0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-24 | project-manager (cut) | Ticket cut from TEMPLATE (draft); no QA yet | — |
| 2026-11-24 | frontend-lead | Code review — SHAs reviewed: a9b1bb0031860ee4c5055cd5bbc3628b33e4023f (implementation), f9d7d021b571352a858a0751d391598fda58478d (decision row), 4f73d55cfd338a43371a0df82f839dff3194e856 / 78068a9f4 / 2b83e56ee (ticket lifecycle) | **grade A** — PASS; A floor met. Preconditions: ticket paths clean; all 5 changed code files land under Refs: TKT-399; tsc exit 0; scoped eslint exit 0 with empty output; doc-integrity REGRESSION=0 exit 0; stamp order/future PASS. A Quality=A+ (route.ts mirrors sibling discovery/providers/route.ts:86-124 with only cursor/page_size forwarding added; explicit error paths; no dead code). B Pragmatic=A (5-file bookings-only diff; AC6 path set 7 of 7 allowlisted, out-of-scope empty, forbidden 0; wire validation/statusLabel/filters untouched). C Secure=A+ (route.ts:77 server-side cookie read; :95 the single bearer attach, grep count 1; quoted-cookie=0, request.headers=0, console/Set-Cookie/res.headers=0; generic 401/503/502; only status+body relayed, no upstream headers copied; GET no body so no CSRF surface; route.spec.ts:114-127 asserts only the Authorization header and no Cookie, :171-179 asserts no token in the body or any response header). D Production-grade=A (single production code path, no env-conditional dev mode that could serve prod traffic; gatewayBase() env-driven at lib/auth/api.ts:53-55; hermetic fetch-stub tests; durable HttpOnly cookie survives hard reload so the reload cause is removed). E Testability=A (re-run green: proxy 5 of 5, adapter 6 of 6, page 5 of 5; negative paths covered, assertions on behavior). F Goal & Scope=A (cause-level BFF seam fix, not a symptom patch; no stub; no TKT-398/core/gateway change; no contract drift). G Hygiene=A (no deprecated API, US English, no new warnings). Non-blocking residuals: full nx lint red baseline of 104 pre-existing problems (not this diff); reports-only session-coverage probe. ACs, status and code untouched by reviewer. |
| 2026-11-24 | frontend-lead | Close-out verdict (team lead) — cites grade A code review row at 87eb32e5 | **done**: all 7 ACs ticked with testing-lane + grade A evidence; the 2026-11-24 frontend-lead **grade A** review row at 87eb32e5 satisfies L8. Landing commits (all carry Refs: TKT-399): cut 2b83e56eec6b4cb89349919a071614903dcc6674, preflight fix 78068a9f42f57dec274486c9b25578ffc34bc2b6, promote 4f73d55cfd338a43371a0df82f839dff3194e856, fix a9b1bb0031860ee4c5055cd5bbc3628b33e4023f, impl decision f9d7d021b571352a858a0751d391598fda58478d, review 87eb32e549ec6f765476a50350b764317b709362. Final gates: doc-integrity REGRESSION=0 (L8 satisfied), adr-review-integrity exit 0, done-ac-ticked exit 0, audit-placeholder exit 0, ticket-index-order exit 0, session stamp order/future exit 0. Residuals (non-blocking, recorded): pre-existing full-lint red baseline of 104 problems (not this diff); reports-only session-coverage probe (6 TKT-399 commits); no live-session gateway re-drive (no credentials/infra) — fix proven by hermetic fetch-stub specs + grade A review; TKT-398 backend untouched. |

## Files touched (TKT-399)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-399-bookings-reload-401.md | 2026-11-24 | <short SHA at cut> |
| docs/tickets/README.md | 2026-11-24 | <short SHA at cut> |

## Risks / open questions

- **Pre-flight is separate.** This ticket is `draft` with every AC unticked. The Supervisor runs the two-lane promotion review loop (max 10 passes); no implementation lane is dispatched before all-ACCEPT, and that acceptance does not tick ACs or flip status by itself.
- **Full-project lint is red at HEAD.** `bunx nx lint @csprng/web` reports 104 pre-existing problems (67 errors, 37 warnings) from other lanes' files and the `.spec.ts` projectService fault. AC7 therefore pins tsc plus scoped eslint over the three production files. This is a pre-existing config fault (TKT-051e / TKT-307b allowlist), not this ticket's finding; a repo-wide lint repair is a separate ticket.
- **Spec-file lint gap.** The new `route.spec.ts` is deliberately excluded from the eslint bar: `apps/web/tsconfig.json:43` excludes `src/**/*.spec.ts` and root `eslint.config.mjs:67-72` allowlists only `provisional/api.spec.ts` and `list-bookings.spec.ts`. Its contract is covered by AC3's named Jest cases instead.
- **Live re-drive needs a real session.** The browser reproduction uses a valid `csprng_auth_token` cookie; the proxy spec is fully offline (global `fetch` stubbed). No service restart, credential, or push is performed by this ticket-cutting slice.
- **Session-log coverage is the Supervisor's call.** `docs/sessions/2026-11-24.md` exists (TKT-398 arc); this slice is ticket docs only and writes no session section. The Supervisor records coverage if it deems one owed.
- **No code, no DB, no services.** Ticket docs only at cut; no schema/migration, no gateway/Core edit, no AC ticks, no status flip beyond `draft`, no dispatch, no push.
