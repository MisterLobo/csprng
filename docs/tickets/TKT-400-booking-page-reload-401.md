<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-400 — `/booking` page returns 401 after a hard reload (four gateway calls still ride the in-memory token cache)

- **Type:** bugfix
- **Priority:** P0
- **Tags:** frontend, booking, security
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) implementer; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-24
- **Linked sessions:** `docs/sessions/2026-11-24.md`

## Goal

The `/booking` create-booking page works on first navigation **and** after a hard browser refresh: all four of its gateway calls (availability slots, provider public profile, provider public key, booking create) go through one same-origin catch-all BFF route that reads the durable HttpOnly `csprng_auth_token` cookie **server-side**, attaches exactly one upstream bearer, and relays only the gateway's status and body. No token is exposed to JavaScript, no browser-supplied `Authorization`/`Cookie`/`x-consumer-id` is forwarded upstream, and the POST carries the raw body, `Content-Type`, and the gateway's `idempotency-key` header (never `x-idempotency-key`). Wire validation, `JourneyApiError` mapping, and the create page's own behavior (slot loading, provider public profile, sealed-envelope/Phase-0 create, countdown/hold, and error rendering) stay unchanged. `statusLabel` and `filterBookings` are symbols of the separate `/bookings` list page, not this create page; that page and the [TKT-399](TKT-399-bookings-reload-401.md) `/api/bookings` list route are out of scope and byte-identical (enforced by AC6).

## Requirements

- **R1 — One catch-all BFF route with server-side durable-cookie read and no token exposure.** A single same-origin catch-all Next.js route reads the durable `csprng_auth_token` HttpOnly cookie server-side via `request.cookies.get(SESSION_COOKIE)?.value`; the cookie value/token is never echoed in a response body, response header, or log; the browser never sends `Authorization` for any of these calls because the adapter calls a relative same-origin route. `Supersedes: none`. Traced by AC1, AC2.
- **R2 — All four page calls go through the BFF; no in-memory cache on this path.** The BFF reaches `GET /api/v1/availability/slots`, `GET /api/v1/providers/:providerId/public`, `GET /api/v1/providers/:providerId/pubkey`, and `POST /api/v1/bookings`. Neither `apps/web/src/app/booking/page.tsx` nor `apps/web/src/lib/booking/api.ts` references `getCachedToken()` / `@/lib/token-store`. `Supersedes: none`. Traced by AC1, AC4.
- **R3 — Exact upstream request shape, one bearer, safe headers.** The BFF attaches exactly one upstream `Authorization: Bearer <token>` header; it does not forward the browser's `Cookie`, `Authorization`, or `x-consumer-id` (the gateway stamps `x-consumer-id` from the verified bearer's `sub`). A POST forwards the raw body bytes verbatim, `Content-Type: application/json`, and the idempotency value as `idempotency-key` — never as `x-idempotency-key` (the provider-journey proxy's remap is wrong for this controller). `Supersedes: none`. Traced by AC2, AC3.
- **R4 — Fail-closed envelopes and honest relay.** No cookie → generic 401 without calling the gateway; gateway unreachable → generic 503; 2xx with a non-JSON body → generic 502; non-OK upstream → its own status and body relayed; only status and body are forwarded (no upstream response headers copied); no booking, slot, or provider response is fabricated. `Supersedes: none`. Traced by AC2, AC3.
- **R5 — Adapter/page behavior unchanged.** The adapter keeps its wire validation, `JourneyApiError` / `ErrorEnvelope` mapping, body, signal, and idempotency handling; the `/booking` create page keeps its own behavior — slot loading, provider public profile, sealed-envelope/Phase-0 create, countdown, hold, and error rendering. `statusLabel` and `filterBookings` are behaviors of the separate `/bookings` list page, which is out of scope and byte-identical (enforced by AC6). The BFF does not change any response shape the create page consumes. `Supersedes: none`. Traced by AC4, AC5.
- **R6 — Narrow fix with explicit boundaries.** Production changes are confined to the new booking BFF route, `apps/web/src/lib/booking/api.ts`, and `apps/web/src/app/booking/page.tsx` (plus their affected specs and these two ticket docs). The [TKT-399](TKT-399-bookings-reload-401.md) `/api/bookings` list route is byte-identical; no gateway/Core, proto/model/migration/schema, token-store, or other-page change; no auth/crypto implementation change. `Supersedes: none`. Traced by AC6, AC7.

## Background / context

All line citations below were confirmed read-only at HEAD `efc52eac0ff311481dfbf653dcf22d663ed5a346` (HEAD at cut).

**Root cause.** `apps/web/src/app/booking/page.tsx:20` imports `getCachedToken` from `@/lib/token-store`, and passes it at `:399` (`fetchProviderPubkey(providerId, getCachedToken() ?? '')`) and at `:440` (`createBooking(..., { idempotencyKey, bearer: getCachedToken() }, ...)`). The underlying `apps/web/src/lib/booking/api.ts:205 bookingRequest` defaults `const bearer = opts.bearer ?? getCachedToken()` at `:212`, attaches `headers['Authorization'] = \`Bearer ${bearer}\`` at `:213` when non-null, and fetches `${gatewayBase()}/api/v1${path}` **directly from the browser** at `:222`. `apps/web/src/lib/token-store.ts:1-6` states the cache "survives page navigation but not hard refreshes"; `:11` is module-level `let cachedToken: string | null = null` and `:19-21` returns it. A hard reload creates a fresh module instance, so the bearer is `null`, the header is omitted, and the gateway fails closed with 401. Calls: `querySlots` (`:291-309`, path `/availability/slots?...`), `createBooking` (`:310-319`, `/bookings`), `getBooking` / `confirmBooking` / `rejectBooking` (`:322` / `:331` / `:340`), `fetchProviderPublic` (`:373-397`, `/providers/:id/public`), `fetchProviderPubkey` (`:417-424`, `/providers/:id/pubkey`).

**Verified endpoint auth map — all four are bearer-required at the gateway edge.** A read-only investigation confirmed the global path-based `AuthMiddleware` (`apps/gateway/src/auth/auth.middleware.ts:154-177`) requires the JWT for every one of these paths; the `@Public()` decorator is inert because no guard reads it. None may be left direct:

1. `GET /api/v1/availability/slots` — Core enforced set at `apps/core/internal/server/jwt_tenant_interceptor.go:172-175`; [TKT-336](TKT-336-availability-bearer-threading.md) forbids adding it to `publicPaths`.
2. `GET /api/v1/providers/:providerId/public` — `@Public()` at `apps/gateway/src/provider/provider.controller.ts:72` does **not** make it anonymous; it must be proxied.
3. `GET /api/v1/providers/:providerId/pubkey` — gateway 401 at `apps/gateway/src/provider/provider.controller.ts:164-178`; Core `FetchProviderPubkey` validates the bearer at `apps/core/internal/server/auth_grpc.go:1316-1336`.
4. `POST /api/v1/bookings` — the gateway stamps `x-consumer-id` from the verified bearer's `sub` (`apps/gateway/src/auth/auth.middleware.ts:214-229`) and forwards the bearer as gRPC metadata (`apps/gateway/src/booking/booking.controller.ts:151-162`); Core identity is `claims.Subject`.

`bookingRequest` also serves confirm/reject/cancel (`api.ts:322/331/340`) — routing it through the BFF makes those reload-safe too (desirable). Blast radius is contained: read-only grep showed `apps/web/src/app/booking/page.tsx:17` is the only production import of `@/lib/booking/api` (the other affected files are specs).

**Provisional-guest flow is not affected.** The provisional `session_token` lives in `sessionStorage` and is read only to set a boolean (`apps/web/src/app/booking/page.tsx:159`, `apps/web/src/lib/booking/guest-hook.tsx`); the gateway provisional controller is a stub (`apps/gateway/src/provisional/provisional.controller.ts:12-25`), and that token is never used as a bearer anywhere. Proxying these four calls does not break a working anonymous flow — there is none for these calls.

**Precedent and distinctness.** [TKT-399](TKT-399-bookings-reload-401.md) fixed the **different** `/bookings` page (list read) with `GET /api/bookings`; it is `done`, grade A, and its route `apps/web/src/app/api/bookings/route.ts` is the GET cookie→bearer shape to mirror. This ticket covers the **distinct** `/booking` page and its `api.ts bookingRequest` family; it must leave that route byte-identical.

**USER RULING (2026-11-24, binding):** scope = "Create + all bearer-required calls". Since all four are bearer-required, proxy all four via **one catch-all BFF route**. Full pipeline; dispatch authorized after pre-flight/promotion.

[migration-policy §0](../architecture/migration-policy.md#0-scope) is explicitly **out of scope**: no new table, column, constraint, index, default, RLS policy, seed/backfill, or stored-shape change; no path under `apps/core/internal/models/`, `apps/core/migrations/`, or tenant-schema DDL is touched, so the Go-first chain (§1) does not bind and no policy-citation AC is required (§0's pure-read carve-out).

**Cut-time baseline disclosure (for pre-flight).** At cut, `create-booking.spec.ts`, `provider-pubkey.spec.ts`, and `get-booking.spec.ts` are RED at HEAD because they pin relative `/api/v1/...` URLs while `api.ts:222` builds an absolute `gatewayBase()` URL (verified: `2 failed / 17 passed`, `1 failed / 2 passed`, `1 failed / 1 total`). `slots.spec.ts` and `apps/web/src/app/booking/page.spec.tsx` are untracked in the shared tree (another lane's work) and `page.spec.tsx` did not finish within a 5-minute probe. These are the affected specs this ticket updates; AC4/AC5 are post-fix bars, not claims that the baseline is green. Full `bunx nx lint @csprng/web` is a disclosed pre-existing red baseline (TKT-399 measured 104 problems), so AC7 pins tsc plus scoped eslint.

## Scope

- In scope:
  - New file `apps/web/src/app/api/booking/[...path]/route.ts` — one catch-all BFF route exporting `GET` and `POST`, reading `csprng_auth_token` server-side, forwarding the four path families with exactly one bearer, POST body/idempotency handling, and fail-closed status+body relay.
  - New file `apps/web/src/app/api/booking/[...path]/route.spec.ts` — offline (global `fetch` stubbed) proxy contract spec with the six named cases in `## Implementation details`.
  - `apps/web/src/lib/booking/api.ts` — `bookingRequest` fetch target becomes the relative BFF base; drop `getCachedToken` import, the bearer default, and the client `Authorization` header; keep `Content-Type`, `Idempotency-Key`, body, `signal`, and `JourneyApiError` mapping byte-faithful. `fetchProviderPubkey` drops its `token` parameter and callers pass none.
  - `apps/web/src/app/booking/page.tsx` — drop the `getCachedToken` import (`:20`) and both bearer arguments (`:399`, `:440`).
  - Affected booking specs, as needed: `apps/web/src/lib/booking/create-booking.spec.ts`, `apps/web/src/lib/booking/slots.spec.ts`, `apps/web/src/lib/booking/provider-pubkey.spec.ts`, `apps/web/src/lib/booking/get-booking.spec.ts`, `apps/web/src/app/booking/page.spec.tsx`. Update URL/header/seam assertions to the BFF; keep case intent and coverage.
  - This ticket file and the single `docs/tickets/README.md` index row.
- Out of scope / non-goals:
  - Gateway and Core: **no change**. The availability gRPC-metadata gap is a pre-existing backend concern — record it as a residual, do **not** fix it here.
  - [TKT-399](TKT-399-bookings-reload-401.md) `/api/bookings` list route: **byte-identical**; mirrored as the pattern, never edited.
  - `apps/web/src/lib/token-store.ts` (kept for other pages), discovery, discovery/ranked, provider-journey/[...path], rtc/join-ticket, provisional, dashboard, and all other pages/adapters.
  - Shared jest config (`apps/web/jest.config.cts`), root `eslint.config.mjs`, `apps/web/tsconfig.json`, `apps/web/src/lib/tenant-journey/api.ts` (`RequestOptions` / `JourneyApiError` / `gatewayBase` definitions): consumed unchanged.
  - Proto, generated code, models, migrations, schema DDL, lockfiles. No auth/crypto implementation change.
- Explicit interface boundaries (which half is this ticket's work, per interface consumed):
  - Gateway booking/availability/provider REST contracts — **read-only consumed**: paths, query params, request body, and response/envelope shapes are owned by the gateway lane; this ticket only forwards them from the new route. No gateway byte changes.
  - Session cookie `csprng_auth_token` — **read-only consumed**: this ticket reads it server-side; its `HttpOnly`/`Path=/`/`SameSite=Lax` attributes and the login path that sets it belong to the auth lane and are untouched.
  - `JourneyApiError` / `ErrorEnvelope` (`apps/web/src/lib/booking/api.ts`, `apps/web/src/lib/tenant-journey/api.ts`) — **read-only consumed**: the adapter keeps using the shared class and envelope shape; definitions unchanged. The BFF route defines its own local generic `{code, message}` envelope exactly as the TKT-399/TKT-290a route does.
  - `gatewayBase` (`apps/web/src/lib/auth/api.ts`) — **read-only consumed**: used only inside the new BFF route on the server; removed from the client adapter. Definition untouched.
  - TKT-399 `GET /api/bookings` route — **precedent, not edited**: supplies the cookie read, one-bearer, status+body-only relay shape; its own file is byte-identical.
  - Availability gRPC metadata — **owned by the backend lane, residual**: not a carrier this ticket wires.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. At HEAD `efc52eac` (HEAD at cut), sign in so the durable HttpOnly `csprng_auth_token` cookie is set and the `token-store.ts:11` in-memory cache is warm.
2. Navigate to `/booking` via in-app navigation: with a warm cache the four calls carry a bearer and the page works.
3. Hard-reload the page (Ctrl/Cmd+R or F5). A fresh JS module instance resets `cachedToken` to `null` (`apps/web/src/lib/token-store.ts:11`).
4. `apps/web/src/app/booking/page.tsx:399` calls `fetchProviderPubkey(providerId, getCachedToken() ?? '')` with `''`, and `:440` passes `bearer: getCachedToken()` = `null`. `api.ts:212-213` yields no `Authorization` header; `:222` fetches `${gatewayBase()}/api/v1/...` directly from the browser.
5. The gateway's path-based `AuthMiddleware` (`apps/gateway/src/auth/auth.middleware.ts:154-177`) fails closed with 401 on the first such call; the page shows its error state instead of the booking form.

**Expected:** after a hard reload, `/booking` loads availability, provider public data, and pubkey, and a create posts successfully — identical to first navigation — with no token readable by JavaScript.

**Actual:** 401 on the booking page's gateway calls after hard reload. Deterministic from source: null bearer ⇒ no `Authorization` header ⇒ gateway 401. (The HTTP-only cookie survives the reload, but the browser never uses it for these calls.)

**Reproduces on:** commit `efc52eac` (HEAD at cut), web app in a browser with a valid session; no gateway or DB change needed to observe the header omission.

**The fix** — narrow, cause-level, no symptom patch:

- NEW `apps/web/src/app/api/booking/[...path]/route.ts` — modeled on `apps/web/src/app/api/bookings/route.ts:76-124` (cookie read, one bearer, status+body-only relay, generic envelopes) and `apps/web/src/app/api/provider-journey/[...path]/route.ts:115-187` (catch-all `params`, body/idempotency handling). Read `csprng_auth_token` server-side; build upstream `${gatewayBase()}/api/v1${clientPath}${request.nextUrl.search}`; attach exactly one bearer; for POST forward `await request.text()` verbatim with `Content-Type` and `idempotency-key`; relay status+body only; no upstream headers, no logging.
- `apps/web/src/lib/booking/api.ts:42` drop the `getCachedToken` import; `:36` drop the `gatewayBase` import; `:205-227` fetch the relative BFF base and drop `:212-213` bearer default/`Authorization`; keep `:210-211` `Content-Type`, `:214-218` idempotency, `:225` body, `:228-265` error mapping. `:417-424` `fetchProviderPubkey(providerId)` loses its `token` parameter and `bearer: token` opt.
- `apps/web/src/app/booking/page.tsx:20` drop the `getCachedToken` import; `:399` drop the `getCachedToken() ?? ''` argument; `:440` drop `bearer: getCachedToken()` from the opts object.
- NEW `apps/web/src/app/api/booking/[...path]/route.spec.ts`, plus the five affected booking specs updated to the BFF seam (test-only).

Why this is the cause, not a symptom: the reload wipes an in-memory cache by design; the durable HttpOnly cookie survives it. Reading that cookie **server-side** in a same-origin BFF removes the cache from all four paths, so the gateway always gets exactly one bearer without JS ever seeing it. Re-sending a stale state endpoint, storing the token in `sessionStorage`, or relaxing HttpOnly would leave the root cause intact.

## Implementation details

- Route file: `apps/web/src/app/api/booking/[...path]/route.ts`. Export `GET` and `POST` via one shared `forward(request: NextRequest, context: RouteContext, method: 'GET' | 'POST')` handler. `interface RouteContext { params: Promise<{ path: string[] }> }`; `const { path } = await context.params; const clientPath = '/' + path.join('/')` (Next 15 async params, as in `provider-journey/[...path]/route.ts:115-133`). Constants: `const SESSION_COOKIE = 'csprng_auth_token'` and a local generic envelope interface `{ code: string; message: string }`.
- Upstream URL: `fetch(`${gatewayBase()}/api/v1${clientPath}${request.nextUrl.search}`, ...)` — the incoming query string (e.g. `provider_id`, `start_date`, `end_date`, `cursor` for slots) is appended verbatim; no other query param or header is forwarded.
- Generic envelopes (local to the route, same shape as the TKT-399/TKT-290a route): `{code:'unauthenticated', message:'Session expired or invalid. Please sign in again.'}` → 401; `{code:'upstream_unavailable', message:'Booking service is temporarily unavailable.'}` → 503; `{code:'upstream_error', message:'Booking service returned an unexpected response.'}` → 502. No token, cookie, request id, or raw body in any envelope, header, or log; no `console.*` call in the route.
- Exactly one upstream bearer: `headers: { Authorization: \`Bearer ${token}\` }` for the GET path. For POST, build the header object as `{ Authorization: \`Bearer ${token}\`, 'Content-Type': 'application/json' }` plus `['idempotency-key'] = request.headers.get('idempotency-key') ?? ''` when present; forward the raw body from `await request.text().catch(() => '')` unchanged (do not parse/re-stringify). **Never** emit `x-idempotency-key`, `x-consumer-id`, browser `Cookie`, or browser `Authorization`; never spread `request.headers`; never read `x-consumer-id` from the browser.
- Relay: `const raw = await upstream.text().catch(() => '')`; `parseJsonBody(raw)` (local try/catch `JSON.parse` returning `undefined`). `!upstream.ok` → relay `upstream.status` with the parsed JSON (or plain text with `Content-Type: text/plain; charset=utf-8` when not JSON). `upstream.ok && parsed === undefined` → generic 502. Otherwise `NextResponse.json(parsed, { status: upstream.status })`. No upstream response headers are copied; no response is fabricated.
- Adapter: introduce `const BOOKING_BFF_BASE = '/api/booking'` in `apps/web/src/lib/booking/api.ts`; `bookingRequest` fetches `${BOOKING_BFF_BASE}${path}` (path values already start with `/`), with no `gatewayBase`, no `Authorization`, no `getCachedToken`. Keep `Content-Type` on body requests, `Idempotency-Key` on POST, `signal`, the request body, and the existing `JourneyApiError` mapping (`:228-265`) byte-identical. `fetchProviderPubkey(providerId: string)` takes one argument and passes no `bearer` opt. `RequestOptions` remains defined in `apps/web/src/lib/tenant-journey/api.ts` and is consumed unchanged.
- Page: `apps/web/src/app/booking/page.tsx:20` import removed; `:399` becomes `fetchProviderPubkey(providerId)`; `:440` opts become `{ idempotencyKey }`. No other page line changes.
- New proxy spec `apps/web/src/app/api/booking/[...path]/route.spec.ts`: carry a per-file `/** @jest-environment node */` docblock exactly like `apps/web/src/app/api/bookings/route.spec.ts:1-3` (app jest environment is jsdom; `next/server` extends `Request` at import time). Stub global `fetch`; never reach a real gateway. Exactly six top-level named cases, with these literal names:
  1. `no cookie returns 401 with a generic envelope without calling the gateway`
  2. `all four GET paths are proxied with exactly one bearer and no browser Cookie or Authorization`
  3. `POST bookings forwards raw body bytes Content-Type and idempotency-key`
  4. `upstream non-OK status and body are relayed verbatim`
  5. `2xx non-JSON body returns 502 and an unreachable gateway returns 503`
  6. `never echoes the token or forwards x-consumer-id`
- Affected specs: update URL assertions from `/api/v1/...` to the relative `/api/booking/...` and drop `Authorization` header assertions; `provider-pubkey.spec.ts` calls `fetchProviderPubkey` with one argument. Keep the existing case intent (`create-booking.spec.ts`: `no plaintext, private key, or shared secret on the wire`, `two bookings with identical inputs carry DISTINCT fresh material`; `get-booking.spec.ts`: `returns the booking with its envelope`; `slots.spec.ts`: `enforces 30-day cap`, `excludes taken slots`, `withinWindow`; `page.spec.tsx`: its current named cases).
- Consumed-interface boundaries are as stated in `## Scope`; no interface signature, struct field, envelope definition, shared jest config, or tsconfig change is made. No live infra, no DB, no service restart, and no credentials are needed — the proxy spec stubs global `fetch` and runs offline.

## Plan

1. Cut the new catch-all BFF route `apps/web/src/app/api/booking/[...path]/route.ts` from the TKT-399 GET shape plus the provider-journey catch-all/POST shape; add its six-case spec with the `@jest-environment node` docblock.
2. Repoint `bookingRequest` to the relative BFF base, drop the `getCachedToken`/`gatewayBase`/`Authorization` plumbing and the `fetchProviderPubkey` token parameter; keep idempotency, body, and error mapping unchanged.
3. Drop the `getCachedToken` import and both bearer arguments in `apps/web/src/app/booking/page.tsx`; update the five affected booking specs to the BFF seam.
4. Run AC1–AC7 verbatim from the repository root (fail-closed guards, logs under repo-root `tmp/`), paste evidence into `## Verification`.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suites (`bunx nx test @csprng/web --testPathPatterns=... --runInBand --skip-nx-cache`), the type gate (`cd apps/web && bunx tsc --noEmit -p tsconfig.json`) and scoped lint, and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. **Full review is mandatory regardless of line count**: the change introduces the server-side bearer attach point and touches the auth/cookie and wire-header paths (house-rules risk escalation).
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed under `Refs: TKT-400`, QA green and the `grade A`/`A+` review row cited from `## Audit`; record the close verdict + commit SHAs and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. Rows are append-only: new dated rows supersede, never rewrite existing rows.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-24 | Cut one P0 bugfix ticket at `draft`, all ACs unticked, for the `/booking` reload-401 only | The four gateway calls on the create-booking page still ride the module-level in-memory cache (`token-store.ts:11`, `page.tsx:399`, `:440`, `api.ts:212-222`), so a signed-in user cannot create a booking after a hard reload. P0 is the user-reported live blocker. Cutting at `draft` keeps the promotion loop separate per the standing pre-flight rule. | Sweeping all direct-bearer client calls (rejected: user ruling 2026-11-24 limits scope to the booking page and its api adapter); flipping to `open` or dispatching now (rejected: no dual-lane ACCEPT yet); ticking ACs at cut (rejected: no bars have run against a built slice). |
| 2026-11-24 | Proxy **all four** paths, not just create | A read-only auth-map check confirmed every one of the four calls requires the JWT at the gateway edge: global `AuthMiddleware` (`auth.middleware.ts:154-177`), Core slots enforcement (`jwt_tenant_interceptor.go:172-175` plus TKT-336's publicPaths prohibition), pubkey 401 (`provider.controller.ts:164-178`, `auth_grpc.go:1316-1336`), and bearer-derived `x-consumer-id` on create (`auth.middleware.ts:214-229`, `booking.controller.ts:151-162`). `@Public()` on provider public (`provider.controller.ts:72`) is inert — no guard reads it. Leaving any one direct keeps a 401 on reload. | Proxying only `POST /bookings` (rejected: the page still 401s on slots/public/pubkey before it can post); treating `@Public()` as anonymous (rejected: verified inert); adding slots to `publicPaths` (rejected: TKT-336 forbids it and it weakens fail-closed auth). |
| 2026-11-24 | Use **one** catch-all BFF route instead of four narrow routes | All four calls share the same cookie read, bearer attach, relay, and envelope contract, and all already flow through one adapter function `bookingRequest` (`api.ts:205`). One route mirrors the established `provider-journey/[...path]` catch-all and keeps the allowlist/path-set AC small and auditable. | Four separate routes (rejected: four copies of the same security-sensitive cookie/header logic and four specs); one route per HTTP method only (rejected: the four paths differ, not the methods); changing the gateway to accept the cookie directly (rejected: gateway/Core out of scope and would weaken fail-closed auth). |
| 2026-11-24 | Forward POST idempotency as `idempotency-key`, not `x-idempotency-key` | The booking controller reads `idempotency-key` (`apps/gateway/src/booking/booking.controller.ts:130-132`). The provider-journey proxy remaps the browser key to `x-idempotency-key` (`provider-journey/[...path]/route.ts:164-167`); copying that here would fail with `IDEMPOTENCY_KEY_REQUIRED`. The raw body and `Content-Type` must also pass through verbatim because the gateway validates the envelope bytes. | Copying the provider-journey remap (rejected: wrong header name for this controller, verified); letting the BFF mint its own key (rejected: the page mints one per intent at `page.tsx:164-192` and the gateway dedupes on it); dropping the header (rejected: `IDEMPOTENCY_KEY_REQUIRED`). |
| 2026-11-24 | Provisional-guest flow is unaffected by the proxy | The provisional `session_token` lives in `sessionStorage`, is read only to set a boolean (`page.tsx:159`, `guest-hook.tsx`), and is never used as a bearer; the gateway provisional controller is a stub (`provisional.controller.ts:12-25`). There is no working anonymous path for these four calls to break. | Treating the boolean as a bearer source (rejected: no code path consumes it as one); proxying provisional calls too (rejected: different flow, out of scope, gateway stub). |
| 2026-11-24 | This ticket is distinct from [TKT-399](TKT-399-bookings-reload-401.md) and leaves its route byte-identical | TKT-399 fixed the `/bookings` **list** page via `GET /api/bookings` (`apps/web/src/app/api/bookings/route.ts`, done, grade A). This ticket covers the `/booking` **create** page and the `api.ts bookingRequest` family. The list route is the pattern to mirror, not an artifact to edit; AC6 forbids its path. | Merging into TKT-399 (rejected: already closed and a different page/route); editing `apps/web/src/app/api/bookings/route.ts` to be a catch-all (rejected: would break the closed ticket and widen blast radius). |
| 2026-11-24 | Availability gRPC-metadata gap is a recorded residual, not a fix here | The slots endpoint's Core metadata gap is a pre-existing backend concern owned by the backend lane; this ticket is a web transport fix with no gateway/Core change. Recording it preserves the boundary without leaving a silent known issue. | Fixing the interceptor/metadata in this ticket (rejected: R6, gateway/Core out of scope); omitting the residual (rejected: no-surprise principle — it must be visible to the reader). |
| 2026-11-24 | Pin verified toolchain commands; full-project lint and the pre-fix red specs are disclosed baselines, not cut-time bars | Measured at cut: `bunx nx show projects` contains `@csprng/web`; Jest 30 rejects singular `--testPathPattern` (exit 1) and accepts `--testPathPatterns` (slots spec: exit 0, 3 tests); `create-booking.spec.ts` / `provider-pubkey.spec.ts` / `get-booking.spec.ts` are red at HEAD on absolute-vs-relative URL assertions; `slots.spec.ts` and `page.spec.tsx` are untracked; `bunx nx lint @csprng/web` is a disclosed pre-existing red baseline. AC4/AC5 are post-fix bars; AC7 pins green tsc plus scoped eslint (verified exit 0 on analogous existing files, including a bracketed path). | `bunx nx test web ...` (rejected: wrong project name); `--testPathPattern` (rejected: verified Jest 30 error); full `nx lint @csprng/web` (rejected: red baseline); treating the red specs as cut-time failures of this ticket (rejected: they are the artifacts the implementer updates). |
| 2026-11-24 | Full QA-stage code review required regardless of line count | The change introduces the server-side bearer attach point and touches auth/authz and serialization/wire-header handling; house rules risk-escalate these regardless of the production line count. The review must be by `frontend-lead`, never the implementer, `A` floor, with a `## Audit` grade row for `L8`. | Narrow ≤5-line path (rejected: risk escalation overrides the count); implementer self-review (rejected: independence is the point). |
| 2026-11-24 | Migration policy §0 out of scope; no ADR authored | Pure web transport fix: no schema, model, migration, RLS, seed/backfill, or stored-shape change; the §0 Go-first chain does not bind. ADR authorship belongs to the architect lane and no architecture decision is being made — the cookie→bearer BFF pattern is already established by TKT-290a/TKT-399. | Adding a migration or ADR (rejected: out of scope; nothing to decide beyond this ticket's log). |
| 2026-11-24 | This slice is ticket docs only; no session-log edit, no code, no AC ticks, no status flip beyond `draft`, no dispatch, no push | The brief scopes the slice to the new ticket and the README index row; the linked session file already exists and coverage is the Supervisor's call. Staging is by explicit pathspec to protect the many other lanes' uncommitted work in the shared tree. | Appending a session section here (rejected: outside "ticket docs only" — flagged as a coverage follow-up for the Supervisor); `git add -A` / `git add .` (rejected: would sweep other lanes' work); `git push` (rejected: unconditional hard rule). |
| 2026-11-24 | Correct AC3's test-path pattern by addition before promotion: the bracketed catch-all directory must be backslash-escaped | Measured after the cut commit (`f948eaf3`) against the existing sibling spec: Jest 30 treats `--testPathPatterns` values as **regex**, so the raw string `booking/[...path]/route.spec.ts` is a character class and selects zero tests (`provider-journey` probe: `No tests found`, exit 1). The escaped form `'provider-journey/\[\.\.\.path\]/route.spec.ts'` selects 1 suite / 16 passing tests (exit 0). AC3's command, the verification evidence line, and the cut-time probe record are updated to the escaped form so the bar selects the named spec; the `Test Suites: 1 passed, 1 total` + positive `Tests:` + `Ran all test suites` guards would already have failed the raw form closed, but a permanently unsatisfiable bar is a class-2 defect. This row supersedes the raw-pattern command in the prior cut text by addition; the decision log is append-only and no earlier row is rewritten. | Keeping the raw bracket pattern (rejected: verified zero-test selection, unsatisfiable bar); dropping the named-case guards to make the raw pattern pass (rejected: would remove the non-vacuous-green protection); using a broad pattern that also matches other suites (rejected: would break the `Test Suites: 1 passed, 1 total` guard); editing the earlier decision row in place (rejected: append-only). |
| 2026-11-24 | Correct AC5's wrong-file greps and the Goal/R5 statusLabel/filterBookings claims by addition (technical pass-1 HOLD fix) | Technical pass-1 returned HOLD (classes 3/6/9) solely on AC5's final two greps: they asserted statusLabel and filterBookings exist in apps/web/src/app/booking/page.tsx (the /booking create page). Read-only verification at HEAD confirmed neither symbol is in that file; they are imported and used in the /bookings list page apps/web/src/app/bookings/page.tsx (:6, :8, :156, :279) and defined in apps/web/src/lib/booking/list-bookings.ts (:70, :100). The fix scope forbids touching the list page, so a correct implementation leaves AC5 permanently red while a hack such as unused imports or comments in the create page could turn it green. The lifecycle lane ACCEPTed; only this technical defect blocked promotion. Fix: remove the two misfired greps from AC5 (the named-case guards against apps/web/src/app/booking/page.spec.tsx remain and already cover the create page's real behavior) and rephrase Goal and R5 to state that the create page's own behavior (slots, provider profile, sealed create, countdown) is unchanged while the list page is out of scope and byte-identical (AC6). A correct implementation touching the create page only for the three in-scope deletions (the getCachedToken import at :20 and the two bearer arguments at :399 and :440) satisfies the corrected AC5; the removed greps were the only wrong-file bars. Tracked, NOT fixed here: the lane's two low-priority disclosures (AC7 scope-clarity --staged check is vacuous post-commit; AC5 page spec took more than 4 minutes at HEAD, so QA must run it with an adequate timeout). | Adding unused imports or comments to the create page to satisfy the greps (rejected: symptom hack that greens the bar with dead code); moving or duplicating the symbols by touching the list page (rejected: out of scope, AC6 forbids it, and the TKT-399 list route must stay byte-identical); leaving the bar in place (rejected: permanently unmeetable for any correct implementation, a class-2/3 defect); rewriting any earlier decision row in place (rejected: the decision log is append-only). |
| 2026-11-24 | Promote TKT-400 `draft → open` on pass-2 dual-lane ACCEPT at HEAD `13211c329` (auto-promotion) | Per the standing 2026-11-14 auto-promotion ruling, when the two read-only pre-flight lanes both return ACCEPT at the same HEAD the ticket flips `draft → open` in the same change as the flip record, the README index row flips with it, and no separate dispatch instruction is needed for the flip itself. Pass 2 re-read at HEAD `13211c329fae38fd7c9733b31f4c0088e16c3f26` (`13211c329fae3`): technical lane `frontend-qa` ACCEPT — all 7 AC bars (AC1–AC7) executable, non-vacuous and fail-closed; lifecycle lane `project-manager` ACCEPT — 13/13 checks PASS. Pass history: pass-1 technical HOLD on AC5's two wrong-file greps (statusLabel/filterBookings asserted as present in the `/booking` create page, where neither symbol exists); fixed by addition at `13211c32` by removing those greps and rephrasing Goal/R5; lifecycle ACCEPTed at pass 1 and again at pass 2. The TKT-400 ticket file is byte-identical between `13211c329fae3` and current HEAD `66180849` (only a foreign TKT-307b index row changed since), so the all-ACCEPT-at-one-HEAD flip still holds and no later fold re-read is owed. This flip does NOT authorize implementation (dispatch remains the user's explicit ruling), does NOT tick any AC (all 7 stay unticked), and does NOT move any ADR status. Carry-forward disclosures (non-blocking; recorded only, NO action taken in this slice): D1 — AC5 `page.spec.tsx` has a non-terminating loop from an unstable `useSearchParams` mock (the `page.tsx` effect re-runs on a fresh object each render); the implementer must stabilize the mock test-only — raising the timeout will NOT green AC5. D2 — use one shared `headers` object with a single bearer literal. D3 — scope-clarity `--staged` check is vacuous post-commit. D4 — stale AC5 closing prose. D5 — `page.spec.tsx` / `slots.spec.ts` are untracked other-lane work whose case-name changes need guard adjustment by addition. Coverage probe was reports-only (no gate action). | Holding at `draft` pending a separate dispatch instruction (rejected: the 2026-11-14 ruling makes the flip automatic on dual-ACCEPT at one HEAD); dispatching the implementation lane in this change (rejected: dispatch is a separate user ruling, not authorized here); ticking ACs now (rejected: bars are met at close on a built slice — promotion certifies checkability only); re-running pre-flight at current HEAD `66180849` (rejected as out of scope: both halves ACCEPTed at one HEAD `13211c329fae3` and the reviewed ticket bytes are unchanged). |
| 2026-11-24 | Implement TKT-400: one booking BFF route, adapter/page repoint, and test-only spec stabilization | The cause is a reload-wiped in-memory cache, so the new catch-all route reads the durable HttpOnly cookie server-side and attaches exactly one bearer upstream; one shared headers object with a single bearer literal (D2) keeps the attach point auditable, POST forwards the raw body with Content-Type and idempotency-key (the header the booking controller reads), and no browser header, upstream response header, token echo, or log survives the relay. The adapter fetches the relative /api/booking base with no client bearer and fetchProviderPubkey takes one argument; page.tsx drops only the import and the two bearer arguments. Test-only: stabilized the untracked page.spec.tsx useSearchParams mock (a fresh object each render re-fired the carry-slot effect forever), repaired its populatedEntry fixture to wrap the own-data key with the real ceremony so the sealed path reaches the POST, updated URL assertions in the four adapter specs, and left slots.spec.ts untouched. page.spec.tsx now terminates in ~1s with Test Suites: 1 passed, 1 total and Tests: 4 passed, 4 total; AC1-AC5 and AC7 were run verbatim and are green; AC6 is run after the commits land. No AC was ticked and Status was not flipped. | Reusing the provider-journey idempotency remap (rejected: wrong header name for this controller); four separate routes (rejected: four copies of the same security-sensitive logic); raising the page-spec timeout (rejected: D1 proved a loop, not slowness); renaming page or slots case names (rejected: the AC greps pin them byte-for-byte); editing the TKT-399 list route, gateway/Core, token-store, session logs, or an ADR (rejected: out of scope by R6 and the brief). |

## Acceptance criteria

All AC shell blocks below assume `set -euo pipefail` and run from the repository root (the path printed by `git rev-parse --show-toplevel`) unless a `cd` is shown. Every `grep -c` count is captured with `|| true` and compared to an exact integer so a zero count cannot pass by grep's exit 1; `test -f` fails a missing file explicitly. Every test run writes a nonempty log under repo-root `tmp/` and is guarded by the exact `Test Suites: 1 passed, 1 total` line, a positive `Tests: <n> passed, <n> total` line, and `Ran all test suites` — so "0 tests selected, exit 0", a missing spec, a renamed case, and a silently skipped suite all fail the bar. Jest's ANSI color codes are stripped into a shell variable before those greps.

- [x] **AC1 — Catch-all BFF route exists and is reload-safe (R1, R2).** Evidence: testing lane green (route present; cookie=csprng_auth_token, cache refs 0/0, four path families present) + grade A review (fe4bc501). Pass bar:
  ```
  R='apps/web/src/app/api/booking/[...path]/route.ts'
  test -f "$R"
  grep -qF 'request.cookies.get' "$R"
  grep -qF "const SESSION_COOKIE = 'csprng_auth_token'" "$R"
  grep -qF 'Authorization: `Bearer ${token}`' "$R"
  grep -qF 'const { path } = await context.params' "$R"
  grep -qF "path.join('/')" "$R"
  grep -qF '/api/v1' "$R"
  grep -qF 'export async function GET' "$R"
  grep -qF 'export async function POST' "$R"
  g=$(grep -cF 'getCachedToken' "$R" || true); test "$g" -eq 0
  t=$(grep -cF 'token-store' "$R" || true); test "$t" -eq 0
  grep -qF '/availability/slots' apps/web/src/lib/booking/api.ts
  grep -qF '/providers/' apps/web/src/lib/booking/api.ts
  grep -qF '/pubkey' apps/web/src/lib/booking/api.ts
  grep -qF "'/bookings'" apps/web/src/lib/booking/api.ts
  test -f 'apps/web/src/app/api/booking/[...path]/route.spec.ts'
  echo "AC1: route present; cookie=csprng_auth_token; cache refs=$g/$t; four path families present"
  ```
  The token is read from the durable cookie server-side, the route derives the upstream path from the catch-all segments, and no in-memory token-cache symbol appears. A differently named cookie, a missing method export, or a missing path family fails closed.

- [x] **AC2 — No token leakage and no browser header forwarding (R1, R3, R4).** Evidence: testing lane green (leak=0 quoted-cookie=0/0 bearer-attaches=1 header-reads=1 consumer-id=0; no token echo, no x-consumer-id) + grade A review (fe4bc501). Pass bar:
  ```
  R='apps/web/src/app/api/booking/[...path]/route.ts'
  test -f "$R"
  leak=$(grep -cE 'console\.(log|error|warn)|Set-Cookie|response\.headers|upstream\.headers' "$R" || true); test "$leak" -eq 0
  ck1=$(grep -cF "'cookie'" "$R" || true); test "$ck1" -eq 0
  ck2=$(grep -cF '"cookie"' "$R" || true); test "$ck2" -eq 0
  b=$(grep -cF 'Authorization: `Bearer ${token}`' "$R" || true); test "$b" -eq 1
  fh=$(grep -cE 'request\.headers|\.\.\.request\.headers' "$R" || true); test "$fh" -eq 1
  xc=$(grep -cF 'x-consumer-id' "$R" || true); test "$xc" -eq 0
  grep -qF 'upstream.status' "$R"
  grep -qF 'NextResponse.json' "$R"
  grep -qF 'never echoes the token or forwards x-consumer-id' 'apps/web/src/app/api/booking/[...path]/route.spec.ts'
  echo "AC2: leak=$leak quoted-cookie=$ck1/$ck2 bearer-attaches=$b header-reads=$fh consumer-id=$xc"
  ```
  `leak=0` forbids logging, `Set-Cookie` echo, and upstream response-header copying; `quoted-cookie=0` forbids a browser `Cookie` header literal while `request.cookies.get` (AC1) is the only cookie access. `bearer-attaches=1` pins exactly one upstream bearer attach, and `header-reads=1` allows the single `request.headers.get('idempotency-key')` read while forbidding any spread or other header read. `x-consumer-id` is never read from the browser; the named spec case pins the no-echo/no-forward assertion.

- [x] **AC3 — POST forwarding is exact and the proxy spec is green with all six named cases (R3, R4).** Evidence: testing lane green (proxy spec 1 suite, six named cases; idempotency-key present, x-idempotency-key=0) + grade A review (fe4bc501). Pass bar:
  ```
  R='apps/web/src/app/api/booking/[...path]/route.ts'
  test -f "$R"
  grep -qF "'idempotency-key'" "$R"
  grep -qF "'Content-Type'" "$R"
  grep -qF 'request.text()' "$R"
  x=$(grep -cF 'x-idempotency-key' "$R" || true); test "$x" -eq 0
  mkdir -p tmp
  bunx nx test @csprng/web --testPathPatterns='booking/\[\.\.\.path\]/route.spec.ts' --runInBand --skip-nx-cache 2>&1 | tee tmp/tkt400-ac3.out
  test -s tmp/tkt400-ac3.out
  c=$(sed -E 's/\x1B\[[0-9;]*[mK]//g' tmp/tkt400-ac3.out)
  grep -qF 'Test Suites: 1 passed, 1 total' <<<"$c"
  grep -qE 'Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' <<<"$c"
  grep -qF 'Ran all test suites' <<<"$c"
  S='apps/web/src/app/api/booking/[...path]/route.spec.ts'
  grep -qF '@jest-environment node' "$S"
  for n in 'no cookie returns 401 with a generic envelope without calling the gateway' \
           'all four GET paths are proxied with exactly one bearer and no browser Cookie or Authorization' \
           'POST bookings forwards raw body bytes Content-Type and idempotency-key' \
           'upstream non-OK status and body are relayed verbatim' \
           '2xx non-JSON body returns 502 and an unreachable gateway returns 503' \
           'never echoes the token or forwards x-consumer-id'; do
    grep -qF "$n" "$S"
  done
  echo "AC3: idempotency-key present, x-idempotency-key=$x; proxy spec six named cases green"
  ```
  A missing `idempotency-key`, a stray `x-idempotency-key`, a missing/renamed spec, a zero-test selection, or any missing named case fails closed.

- [x] **AC4 — Adapter and page use the BFF with no client bearer; affected adapter specs green (R2, R5).** Evidence: testing lane green (four adapter specs green; gatewayBase/Authorization/cache refs 0; relative /api/booking URLs) + grade A review (fe4bc501). Pass bar:
  ```
  A='apps/web/src/lib/booking/api.ts'
  P='apps/web/src/app/booking/page.tsx'
  grep -qF '/api/booking' "$A"
  g=$(grep -cF 'gatewayBase' "$A" || true); test "$g" -eq 0
  a=$(grep -cF 'Authorization' "$A" || true); test "$a" -eq 0
  t=$(grep -cF 'getCachedToken' "$A" || true); test "$t" -eq 0
  c=$(grep -cF 'getCachedToken' "$P" || true); test "$c" -eq 0
  br=$(grep -cF 'bearer:' "$P" || true); test "$br" -eq 0
  for spec in create-booking.spec.ts slots.spec.ts provider-pubkey.spec.ts get-booking.spec.ts; do
    mkdir -p tmp
    bunx nx test @csprng/web --testPathPatterns="$spec" --runInBand --skip-nx-cache 2>&1 | tee "tmp/tkt400-ac4-${spec%.ts}.out"
    test -s "tmp/tkt400-ac4-${spec%.ts}.out"
    o=$(sed -E 's/\x1B\[[0-9;]*[mK]//g' "tmp/tkt400-ac4-${spec%.ts}.out")
    grep -qF 'Test Suites: 1 passed, 1 total' <<<"$o"
    grep -qE 'Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' <<<"$o"
    grep -qF 'Ran all test suites' <<<"$o"
  done
  grep -qF '/api/booking' apps/web/src/lib/booking/create-booking.spec.ts
  grep -qF '/api/booking' apps/web/src/lib/booking/provider-pubkey.spec.ts
  grep -qF '/api/booking' apps/web/src/lib/booking/get-booking.spec.ts
  ha=$(grep -cF 'Authorization' apps/web/src/lib/booking/provider-pubkey.spec.ts || true); test "$ha" -eq 0
  hb=$(grep -cF 'Authorization' apps/web/src/lib/booking/get-booking.spec.ts || true); test "$hb" -eq 0
  for n in 'no plaintext, private key, or shared secret on the wire' 'two bookings with identical inputs carry DISTINCT fresh material'; do
    grep -qF "$n" apps/web/src/lib/booking/create-booking.spec.ts
  done
  for n in 'enforces 30-day cap' 'excludes taken slots' 'withinWindow'; do
    grep -qF "$n" apps/web/src/lib/booking/slots.spec.ts
  done
  for n in 'fetchProviderPubkey decodes a 32-byte pubkey' 'fetchProviderPubkey throws typed error on miss' 'fetchProviderPubkey throws typed error on auth failure'; do
    grep -qF "$n" apps/web/src/lib/booking/provider-pubkey.spec.ts
  done
  grep -qF 'returns the booking with its envelope' apps/web/src/lib/booking/get-booking.spec.ts
  echo "AC4: gatewayBase=$g Authorization=$a cache=$t page-cache=$c page-bearer=$br; four adapter specs green"
  ```
  A direct gateway call, any client bearer, a missing relative-BFF assertion, or a renamed/dropped case fails closed. The four specs are run by exact filename with the pinned `@csprng/web` project and `--testPathPatterns` flag.

- [x] **AC5 — Booking page spec stays green; rendering/filter/status behavior unchanged (R5).** Evidence: testing lane green (booking page spec green, terminates ~1s after D1 stable-mock fix; named cases present) + grade A review (fe4bc501). Pass bar:
  ```
  mkdir -p tmp
  bunx nx test @csprng/web --testPathPatterns=booking/page.spec.tsx --runInBand --skip-nx-cache 2>&1 | tee tmp/tkt400-ac5.out
  test -s tmp/tkt400-ac5.out
  c5=$(sed -E 's/\x1B\[[0-9;]*[mK]//g' tmp/tkt400-ac5.out)
  grep -qF 'Test Suites: 1 passed, 1 total' <<<"$c5"
  grep -qE 'Tests:[[:space:]]+[1-9][0-9]* passed, [1-9][0-9]* total' <<<"$c5"
  grep -qF 'Ran all test suites' <<<"$c5"
  test -f apps/web/src/app/booking/page.spec.tsx
  for n in '(a) populated store + pubkey resolves ⇒ sealed envelope on the wire (not Phase-0)' \
           '(c) empty store ⇒ no pubkey fetch attempted, Phase-0 body'; do
    grep -qF "$n" apps/web/src/app/booking/page.spec.tsx
  done
  ```
  All named page cases must remain and the suite must report a positive passing count; a renamed or dropped case, a dropped status/filter code path, or a missing spec fails closed.

- [x] **AC6 — Commit path set is the narrow allowlist (R6).** Evidence: testing lane green (Refs: TKT-400 path set = exact allowlist, out-of-scope empty, forbidden 0; TKT-399 list route byte-identical) + grade A review (fe4bc501). Pass bar (run after this ticket's commits exist; no self-matching ADDED greps used):
  ```
  paths=$(git log --format='%H' --grep='Refs: TKT-400' | while read s; do git show --pretty=format: --name-only "$s"; done | sed '/^$/d' | sort -u)
  printf '%s\n' "$paths" | grep -qF 'apps/web/src/app/api/booking/[...path]/route.ts'
  printf '%s\n' "$paths" | grep -qF 'apps/web/src/lib/booking/api.ts'
  printf '%s\n' "$paths" | grep -qF 'apps/web/src/app/booking/page.tsx'
  out=$(printf '%s\n' "$paths" | grep -vE '^apps/web/src/app/api/booking/\[\.\.\.path\]/(route\.ts|route\.spec\.ts)$|^apps/web/src/lib/booking/(api\.ts|create-booking\.spec\.ts|slots\.spec\.ts|provider-pubkey\.spec\.ts|get-booking\.spec\.ts)$|^apps/web/src/app/booking/(page\.tsx|page\.spec\.tsx)$|^docs/tickets/(README\.md|TKT-400-booking-page-reload-401\.md)$|^docs/sessions/2026-11-24\.md$' || true); test -z "$out"
  bad=$(printf '%s\n' "$paths" | grep -cE '(^|/)apps/(core|gateway|admin|ops|signal|ai|parser|web-e2e)/|\.proto$|apps/core/internal/models/|apps/core/migrations/|^eslint\.config\.|^apps/web/jest\.config|^apps/web/tsconfig|^apps/web/src/app/api/bookings/' || true); test "$bad" -eq 0
  echo "AC6: paths=$(printf '%s\n' "$paths" | wc -l); out-of-scope=$out; forbidden=$bad"
  ```
  The three `grep -qF` guards make an empty path set fail closed. The `grep -vE` allowlist-inverse is a true allowlist: the two new BFF files, the adapter, the five affected specs, the page and its spec, and exactly three docs paths — `docs/tickets/README.md`, `docs/tickets/TKT-400-booking-page-reload-401.md`, and `docs/sessions/2026-11-24.md` — are the **only** permitted paths. The forbidden-path guard additionally rejects every other app tree, proto, models, migrations, shared config, and `apps/web/src/app/api/bookings/` (the TKT-399 list route). Paths are derived only from commit messages carrying `Refs: TKT-400`, never from AC text (class-3-safe).

- [x] **AC7 — Toolchain and documentation gates are green (R6).** Evidence: testing lane green (tsc + scoped eslint clean; doc-integrity REGRESSION=0; required-sections, scope-clarity, uniqueness, index-order, stamp order/future PASS) + grade A review (fe4bc501). Pass bar:
  ```
  (cd apps/web && bunx tsc --noEmit -p tsconfig.json)
  lint=$(cd apps/web && bunx eslint 'src/app/api/booking/[...path]/route.ts' src/lib/booking/api.ts src/app/booking/page.tsx 2>&1); test -z "$lint"
  dri=$(node scripts/gate-doc-integrity.mjs --quiet 2>&1); echo "$dri" | grep -qF 'REGRESSION=0'
  node scripts/gate-ticket-required-sections.mjs
  node scripts/gate-ticket-scope-clarity.mjs --staged
  node scripts/gate-ticket-uniqueness.mjs
  node scripts/gate-ticket-index-order.mjs
  node scripts/gate-session-stamp-order.mjs
  node scripts/gate-session-stamp-future.mjs
  ```
  Commands were verified at cut (or on the analogous existing files for the not-yet-created bracketed route): tsc exits 0; scoped eslint exits 0 with empty output on a bracketed `provider-journey/[...path]/route.ts` plus `api.ts`/`page.tsx`; doc-integrity reports `REGRESSION=0`; required-sections, uniqueness, index-order (VIOLATIONS=0), and both stamp gates exit 0. Full-project `bunx nx lint @csprng/web` is a disclosed RED baseline and is deliberately NOT a bar; the new `route.spec.ts` is likewise not eslint-linted because of the pre-existing `.spec.ts` projectService fault recorded in the Decision log. No new compiler warning, lint error, console output, or deprecated API may appear in the touched production files.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1  route file present; cookie=csprng_auth_token; cache refs=0/0; four path families present
AC2  leak=0 quoted-cookie=0/0 bearer-attaches=1 header-reads=1 consumer-id=0
AC3  bunx nx test @csprng/web --testPathPatterns='booking/\[\.\.\.path\]/route.spec.ts' --runInBand --skip-nx-cache → tmp/tkt400-ac3.out, 1 suite + six named cases; idempotency-key present, x-idempotency-key=0 (brackets escaped: Jest treats the pattern as regex)
AC4  bunx nx test @csprng/web --testPathPatterns=<four adapter specs> → four logs, positive counts, relative /api/booking URLs, no client bearer
AC5  bunx nx test @csprng/web --testPathPatterns=booking/page.spec.tsx → tmp/tkt400-ac5.out, named cases
AC6  Refs: TKT-400 path set = true allowlist (grep -vE inverse empty); forbidden count = 0
AC7  tsc --noEmit, scoped eslint, doc-integrity REGRESSION=0, required-sections, scope-clarity --staged, uniqueness, index-order, stamp order/future → exit 0
```

Cut-time verification (ticket docs only, no code):

```
HEAD = efc52eac0ff311481dfbf653dcf22d663ed5a346
bunx nx show projects                                  → @csprng/web present (project name pinned)
bunx nx test @csprng/web --testPathPatterns=slots.spec.ts --runInBand --skip-nx-cache → exit 0; 1 suite, 3 tests passed
bunx nx test @csprng/web --testPathPattern=slots.spec.ts --runInBand --skip-nx-cache → exit 1 (Jest 30: option replaced by --testPathPatterns)
bunx nx test @csprng/web --testPathPatterns='provider-journey/[...path]/route.spec.ts' ... → exit 1 (No tests found: Jest treats the pattern as regex; raw brackets are a character class)
bunx nx test @csprng/web --testPathPatterns='provider-journey/\[\.\.\.path\]/route.spec.ts' ... → exit 0; 1 suite, 16 tests passed (escaped pattern selects the bracketed directory)
bunx nx test @csprng/web --testPathPatterns=create-booking.spec.ts ... → exit 1 (2 failed, 17 passed; absolute-vs-relative URL baseline)
bunx nx test @csprng/web --testPathPatterns=provider-pubkey.spec.ts ... → exit 1 (1 failed, 2 passed; same baseline)
bunx nx test @csprng/web --testPathPatterns=get-booking.spec.ts ... → exit 1 (1 failed, 1 total; same baseline)
bunx nx test @csprng/web --testPathPatterns=booking/page.spec.tsx ... → untracked spec; probe did not complete within 5 min (disclosed)
(cd apps/web && bunx tsc --noEmit -p tsconfig.json)     → exit 0
(cd apps/web && bunx eslint 'src/app/api/provider-journey/[...path]/route.ts' src/lib/booking/api.ts src/app/booking/page.tsx) → exit 0, empty
node scripts/gate-doc-integrity.mjs --quiet             → REGRESSION=0, exit 0
node scripts/gate-ticket-required-sections.mjs          → PASS
node scripts/gate-ticket-uniqueness.mjs                 → PASS, 0 duplicates
node scripts/gate-ticket-index-order.mjs                → VIOLATIONS=0, PASS
node scripts/gate-session-stamp-order.mjs               → PASS, 0 violations
node scripts/gate-session-stamp-future.mjs              → PASS, AHEAD=0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-24 | project-manager (cut) | Ticket cut from TEMPLATE (draft); no QA yet | — |
| 2026-11-24 | frontend-lead | Code review (QA stage, non-implementer) of `f92fd48f` (fix: route create-booking calls through reload-safe cookie BFF) + `f520f46a` (decision row); HEAD at review `f520f46a`. Seven criteria, `A` floor. | **grade A — PASS.** Preconditions verified: `git status --short` over the 9 code/spec paths + ticket empty; every in-scope file's last commit is `f92fd48f` (ticket file `f520f46a`) with `Refs: TKT-400` footer; toolchain re-run clean — `cd apps/web && bunx tsc --noEmit -p tsconfig.json` exit 0, scoped `bunx eslint` on the three production files exit 0 empty, `node scripts/gate-doc-integrity.mjs --quiet` REGRESSION=0 exit 0, stamp-order/future PASS (0 violations / AHEAD=0). **A Quality:** one shared `forward()` (`route.ts:69-132`), ONE headers object (`:85`) and ONE bearer literal (`:86`, grep=1); generic envelopes (`:38-53`), `parseJsonBody` helper, no dead code, `console.`=0; mirrors the sibling TKT-399 route. **B Pragmatic:** one catch-all for four bearer-required paths (user ruling), no drive-by — production diff confined to the new `route.ts`, `api.ts`, `page.tsx` (exactly 3 logical deletions; numstat 2 added/6 removed); AC6 path set = exact allowlist, out-of-scope empty, forbidden=0; TKT-399 `/api/bookings/route.ts` untouched (last commit `a9b1bb003`, TKT-399). **C Secure:** cookie read server-side only (`request.cookies.get`, `:74`), HttpOnly token never reaches JS; exactly one upstream `Authorization: Bearer` (`:86`, grep=1); NO browser Cookie/Authorization/x-consumer-id forwarded — sole `request.headers` read is `idempotency-key` (`:92`, grep=1; spread=0, quoted 'cookie'=0, x-consumer-id=0, x-idempotency-key=0); POST body verbatim (`await request.text()`, `:97`) with `idempotency-key` (`:94`) NOT `x-idempotency-key`; no token echo in body/headers/logs (`console.`/`response.headers`/`upstream.headers`/`Set-Cookie` all 0; spec `:290-310` asserts no echo); generic 401/503/502; non-OK status+body relayed with no upstream response headers copied (spec `:225-260` asserts `x-upstream-only` absent); GET body-less + HttpOnly SameSite=Lax cookie + per-intent idempotency key ⇒ no CSRF surface. **D Production-grade:** reload-safe by construction — durable-cookie read replaces the reload-wiped in-memory cache on all four paths; one real production path via `gatewayBase()` from env, no env-conditional dev mode or prod mock; hermetic fetch-stub spec. NON-BLOCKING residual: no live-session re-drive (no credentials available) — proxy contract verified offline only. **E Testability:** proxy spec's 6 named cases (`route.spec.ts:121/137/198/225/262/290`) with positive assertions, re-run fresh at HEAD → 1 suite / 6 tests green; adapter specs 19+3+3+1 and page spec 4 green (36 tests across 6 suites, all exit 0); page.spec terminates ~1s after D1 stable-mock fix (`:32-55`), test-only. **F Goal & Scope:** root cause fixed at the right seam (BFF cookie→bearer), not a symptom patch; all four bearer-required endpoints proxied; provisional stub confirmed no anonymous flow broken; bookings-only, no stub, no gateway/Core change. **G Hygiene:** tsc/eslint clean, no deprecated API, US English, no new warnings; D1 change test-only; full `nx lint @csprng/web` red baseline disclosed (not a bar). Verdict: grade A; proceed to doc-integrity gate (devops-qa, final) then lead close. |
| 2026-11-24 | frontend-lead | Close-out verdict (team lead) — cites the grade A code review row at `fe4bc501` | **done**: all 7 ACs ticked with testing-lane + grade A evidence; the 2026-11-24 frontend-lead **grade A** review row at `fe4bc501c57081c602425034b17eaeb3e30ef18d` (7 criteria all A) satisfies L8. Landing commits (all carry `Refs: TKT-400`): cut `f948eaf319a3c728381a649d10569fcd86d1a052`, preflight correction `77c1a00ecdc865bceee5297a6e46a115b94acc86`, pass-1 fix `13211c329fae38fd7c9733b31f4c0088e16c3f26`, promote `0c89ea4b9caf41aafb4bc0d3439af29fe3854837`, fix `f92fd48f9219644669d6ca1085e09ffbe9d0788d`, decision row `f520f46a5df7e400686059fcd718a3023f82e946`, review `fe4bc501c57081c602425034b17eaeb3e30ef18d`. Final gates: doc-integrity REGRESSION=0 (L8 satisfied), adr-review-integrity exit 0, done-ac-ticked exit 0, audit-placeholder exit 0, ticket-index-order exit 0, session stamp order/future exit 0. Residuals (non-blocking, recorded): pre-existing full-lint red baseline (not this diff); availability gRPC-metadata gap (backend-owned, recorded in this ticket); reports-only coverage probe; no live-session gateway re-drive (no credentials — proxy contract verified offline only); D5 `page.spec.tsx`/`slots.spec.ts` were untracked other-lane work included whole with test-only changes. ACs, status and code untouched by this close-out beyond the ticked boxes, status flip, README row and this appended row. |

## Files touched (TKT-400)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-400-booking-page-reload-401.md | 2026-11-24 | <short SHA at cut> |
| docs/tickets/README.md | 2026-11-24 | <short SHA at cut> |

## Risks / open questions

- **Pre-flight is separate.** This ticket is `draft` with every AC unticked. The Supervisor runs the two-lane promotion review loop (max 10 passes); no implementation lane is dispatched before all-ACCEPT, and that acceptance does not tick ACs or flip status by itself.
- **Red spec baseline at cut.** Three tracked adapter specs fail at HEAD on absolute-vs-relative URL assertions and two affected specs are untracked; AC4/AC5 are post-fix bars. The implementer must update these specs, not weaken the guards to match the red baseline.
- **`page.spec.tsx` probe did not finish.** The untracked booking page spec did not complete within a 5-minute cut-time probe; its named cases are pinned from the current tree. If another lane changes those case names before implementation, the implementer records the guard adjustment by addition in the Decision log — never by silent rewrite.
- **Full-project lint is red at HEAD.** `bunx nx lint @csprng/web` is a pre-existing baseline; AC7 pins tsc plus scoped eslint over the three production files. The new `route.spec.ts` is excluded from lint because of the pre-existing `.spec.ts` projectService fault; its contract is covered by AC3's named Jest cases.
- **Live re-drive needs a real session.** The browser reproduction uses a valid `csprng_auth_token` cookie; the proxy spec is fully offline (global `fetch` stubbed). No service restart, credential, or push is performed by this ticket-cutting slice.
- **Session-log coverage is the Supervisor's call.** `docs/sessions/2026-11-24.md` exists; this slice is ticket docs only and writes no session section.
- **Availability gRPC-metadata gap is a residual**, recorded above and deliberately not fixed here (backend-owned).
- **No code, no DB, no services.** Ticket docs only at cut; no schema/migration, no gateway/Core edit, no AC ticks, no status flip beyond `draft`, no dispatch, no push.
