<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-290a — Web: refresh-safe discovery transport (server-side bearer proxy)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend
- **Status:** draft
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** author/cutter supervisor; implementer(s) (pending); testing (pending); QA (pending); closer (pending)
- **Created:** 2026-10-21
- **Linked sessions:** `docs/sessions/2026-10-21.md`
- **Parent:** [TKT-290](TKT-290-discovery-refresh-safe-search-availability.md)

## Goal

When this ticket is done, a logged-in user who hard-refreshes the landing page can search providers again: the page's discovery calls reach the gateway with a valid session bearer, so the gateway's fail-closed 401 no longer fires — while the Core JWT stays unreadable by JavaScript and the `csprng_auth_token` cookie stays `HttpOnly`.

## Background / context

Child of [TKT-290](TKT-290-discovery-refresh-safe-search-availability.md) (parent Goal / Scope / Implementation details / the card contract). This slice owns the **web transport** lane of the parent's Plan step 1: it is the fix for symptom 1 ("logs in, searches — ok; refreshes the page, searches again — 401").

The mechanism, in full:

- The page reads the bearer from the TKT-070 **in-memory** cache: [`apps/web/src/app/page-pipeline-demo.tsx:78-81`](../../apps/web/src/app/page-pipeline-demo.tsx#L78) → [`apps/web/src/lib/token-store.ts:11`](../../apps/web/src/lib/token-store.ts#L11) (`let cachedToken: string | null = null;`). Its own header comment states the design: the cache "survives page navigation but not hard refreshes".
- A hard refresh re-evaluates the module, so `cachedToken` is `null`, and the page's fetch goes out **header-less**.
- The gateway fails closed on a bearer with no `tenant_id` claim: [`apps/gateway/src/discovery/backends.ts:233-244`](../../apps/gateway/src/discovery/backends.ts#L233) → `HttpException(…, HttpStatus.UNAUTHORIZED)`.
- The durable `csprng_auth_token` cookie **does** survive the refresh, and it is `HttpOnly` ([`apps/web/src/app/api/auth/session/route.ts:14-16`](../../apps/web/src/app/api/auth/session/route.ts#L14)) — invisible to JS by construction.

So the bearer has to be attached **server-side**. [TKT-115](TKT-115-dashboard-refresh-session.md) established the pattern (`GET /api/auth/session` reads the cookie server-side, re-validates against the gateway, and returns session state **without echoing the token**) and already rejected the alternatives ("making the token JS-readable e.g. localStorage/cookie echo (rejected: undoes TKT-112's HttpOnly property)"). This slice applies that same discipline to the discovery calls.

## Scope

### In scope

- Two Next.js route handlers on the **web origin**, under `apps/web/src/app/api/discovery/`:
  - `ranked/route.ts` — `POST`, forwards to the gateway's `POST /api/v1/discovery/ranked`.
  - `providers/route.ts` — `GET`, forwards to the gateway's `GET /api/v1/discovery/providers`.
- Each handler reads the `csprng_auth_token` cookie **server-side**, attaches `Authorization: Bearer <cookie value>`, and forwards the request to the gateway.
- The page's two discovery calls move to the **web origin** at the relative paths `/api/discovery/ranked` and `/api/discovery/providers`; the browser no longer resolves the gateway origin for them and no longer sends an `Authorization` header.
- The **card component extraction**: the provider-card rendering moves out of `page-pipeline-demo.tsx` into a new `apps/web/src/app/discovery/components/provider-card.tsx`, behavior-preserving. This is an enabling refactor, not a behavior change — its purpose is to give [TKT-290c](TKT-290c-web-provider-card-availability-render.md) a file of its own so the two lanes never edit the same lines.
- The specs for all of the above, including the rewritten page-spec cases (f) and (g).

### Out of scope / non-goals

- **The card's availability rendering.** The extracted component renders exactly what it renders today. That is [TKT-290c](TKT-290c-web-provider-card-availability-render.md)'s slice.
- **Making the JWT readable by JS** — no `localStorage`, no `sessionStorage`, no non-HttpOnly cookie, no token echo from any endpoint. Rejected by [TKT-115](TKT-115-dashboard-refresh-session.md).
- **Changing the cookie's attributes.** `HttpOnly`, `Path=/`, `SameSite=Lax`, `Max-Age` and the host-only `Domain` policy are **not** touched by this ticket ([`apps/web/src/app/api/auth/session/route.ts:13-26`](../../apps/web/src/app/api/auth/session/route.ts#L13)).
- **The other surfaces that read the in-memory cache** — the dashboard ([`apps/web/src/app/dashboard/page.tsx:47`](../../apps/web/src/app/dashboard/page.tsx#L47)), `NavMenu`, [`apps/web/src/lib/auth/api.ts:333`](../../apps/web/src/lib/auth/api.ts#L333) and [`apps/web/src/lib/provider-journey/api.ts:163`](../../apps/web/src/lib/provider-journey/api.ts#L163). The cache stays; it is simply **off the discovery path**.
- **The gateway and core.** This slice changes no backend file. The gateway's fail-closed 401 is correct behaviour and stays.

## Implementation details

### The two route handlers

Both live under `apps/web/src/app/api/discovery/` and export the Next.js route-handler signature. The contract, fixed here:

| Aspect | `ranked/route.ts` | `providers/route.ts` |
| --- | --- | --- |
| Method | `POST` | `GET` |
| Upstream | `${gatewayBase()}/api/v1/discovery/ranked` | `${gatewayBase()}/api/v1/discovery/providers` |
| Body | forwarded verbatim from the request | none |
| Headers set on the upstream call | `Content-Type: application/json` (ranked only), `Authorization: Bearer <cookie>` | `Authorization: Bearer <cookie>` |
| Response | the upstream status and JSON body, unchanged | the upstream status and JSON body, unchanged |

- **`gatewayBase()`** — the existing helper at [`apps/web/src/lib/auth/api.ts:53-55`](../../apps/web/src/lib/auth/api.ts#L53) (`process.env['NEXT_PUBLIC_GATEWAY_URL'] ?? ''`). The same env var and the same server-side read the existing session route already uses ([`apps/web/src/app/api/auth/session/route.ts:116`](../../apps/web/src/app/api/auth/session/route.ts#L116)). No new env var is introduced.
- **Cookie read** — `request.cookies.get('csprng_auth_token')?.value`, exactly as the session route reads it ([`route.ts:104`](../../apps/web/src/app/api/auth/session/route.ts#L104)). The cookie name is the literal `csprng_auth_token`.
- **Missing or empty cookie** — the handler answers **401** with the **gateway's** generic error envelope shape, `{code, message}` — the same shape the gateway's own `ErrorEnvelope` uses — and the body is `{code: 'unauthenticated', message: 'Session expired or invalid. Please sign in again.'}`. It does **not** carry the session route's own `authenticated: false` field: that is a different endpoint's response shape, and this handler is not the session endpoint. It does not fabricate a token and does **not** call the gateway.
- **Upstream failure** (network error, non-2xx) — the handler forwards the upstream status and body when it has one; on a thrown network error it answers **503** with `{code: 'upstream_unavailable', message: 'Discovery service is temporarily unavailable.'}`. A 2xx upstream whose body is **not JSON** (an ingress HTML error page, say) is a **502** with `{code: 'upstream_error', message: 'Discovery service returned an unexpected response.'}` — never an unhandled throw out of the handler.
- **Only the upstream's STATUS and BODY are forwarded.** The upstream's **response headers are NOT copied** to the browser — not `Set-Cookie`, not `Content-Type`, nothing. The response the browser receives is constructed by this handler with its own content type. (The gateway sets no cookies on this path, so the risk is theoretical today, but a rule that is only implicit is a rule that gets implemented differently.)
- **The token never leaves the server.** The cookie value is used only as the upstream `Authorization` header. It is never echoed in the response body, never written to a header the browser can read, and never logged.

### The page's two calls

- `fetchRankedProviders` and `fetchDirectSupply` in [`apps/web/src/app/page-pipeline-demo.tsx`](../../apps/web/src/app/page-pipeline-demo.tsx) resolve to the **web-origin relative paths** `/api/discovery/ranked` and `/api/discovery/providers`. The `gatewayBase()` prefix is dropped from these two calls only.
- The `discoveryHeaders()` helper and its `getCachedToken()` import are **removed** from this file — the browser sends no `Authorization` header for these calls. The in-memory cache remains in `apps/web/src/lib/token-store.ts` for the other surfaces.
- The page's fallback behaviour is unchanged: a non-ok response on the ranked call still falls through to the direct-supply call, and both-down still renders the explicit empty state. The page's own doc comment ([`page-pipeline-demo.tsx:30-51`](../../apps/web/src/app/page-pipeline-demo.tsx#L30)) is updated to describe the server-side proxy instead of the in-memory bearer.

### The card component extraction

- New file `apps/web/src/app/discovery/components/provider-card.tsx`, exporting the card's types and its render. The rendered markup, the `data-testid` attributes (`provider-card`, `provider-name`, `provider-availability`) and the `aria-label` are **byte-identical** to today's — the page spec's existing DOM assertions must keep passing unchanged.
- The extraction is a **move**, not a rewrite: the same `'Availability unknown'` fallback, the same `EMPTY_STATE_MESSAGE`, the same card-list and empty-state markup.

### The route specs' jest environment — a required implementation decision

**Both route specs run under the `node` jest environment, via a per-file `@jest-environment node` docblock.**

The app's jest configuration is `testEnvironment: 'jsdom'` with **no** `setupFiles` and no polyfills ([`apps/web/jest.config.cts`](../../apps/web/jest.config.cts)). jsdom does not expose the Web `Request` global, and `next/server` extends it at import time — so **any** spec that imports the handler (`import { NextRequest, NextResponse } from 'next/server'`, exactly as [`apps/web/src/app/api/auth/session/route.ts:1`](../../apps/web/src/app/api/auth/session/route.ts#L1) does) dies at import time under jsdom with `ReferenceError: Request is not defined`. This was measured at the promotion review, not assumed: a probe spec importing the handler under the default environment fails to run with that exact error, and the same spec with a `@jest-environment node` docblock passes and exposes `Request`, `Response`, `Headers`, `fetch` and `crypto` as globals.

**`apps/web/jest.config.cts` is NOT in this slice's scope.** Editing the shared jest config would change the environment for all 56 web suites, and there is no precedent in the repo for a `route.spec.ts` (the search for one returns empty), so the per-file docblock is the narrow route.

### The upstream request's header set — exactly two headers, and no forwarded cookie

The upstream call is built with **exactly** these headers and nothing else:

- `Content-Type: application/json` (the ranked route only), and
- `Authorization: Bearer <cookie value>`.

**The browser's own `Cookie` header is NOT forwarded upstream.** An implementer who built the upstream request from `new Headers(request.headers)` would ship the raw `csprng_auth_token` cookie to the gateway origin alongside the bearer. The exposure is not new (same value, same recipient, and the gateway has no cookie parser), but the rule is written rather than assumed.

### The card component's public surface

The extracted component owns the **list**, not just a card: the `<ul data-testid="provider-cards" aria-label="Providers">`, the card `<li data-testid="provider-card">`, the name and availability divs, the empty state, `EMPTY_STATE_MESSAGE`, the `ProviderCard` **type**, **and the parser** `toProviderCards`. The page imports the parser and the component from it; [TKT-290c](TKT-290c-web-provider-card-availability-render.md) then edits the parser and the render inside that file without touching the page. The card's own DOM contract (`provider-card`, `provider-name`, `provider-availability`, the `aria-label`) is unchanged by the extraction.

### Why this is not a CSRF surface

The session cookie is `SameSite=Lax` ([`route.ts:83`](../../apps/web/src/app/api/auth/session/route.ts#L83)). A Lax cookie is **not** sent on a **cross-site** POST, so an attacker-hosted page cannot make the browser POST to `/api/discovery/ranked` with the session cookie attached. The ranked route is a POST; the providers route is a GET that carries no body and no state-changing effect. The cookie's attributes are not changed by this ticket, and the implementer must not relax `SameSite` to `None` to make anything work.

**The limit of that argument, stated honestly:** `SameSite=Lax` blocks a **cross-site** POST. It does not block a **same-site** sibling-subdomain POST — a host under the same registrable domain could make the browser POST to the proxy with the cookie attached. The impact is bounded: the ranked endpoint is semantically a read, and its response is not readable cross-origin. The argument is recorded so a later reader does not read "Lax" as "no CSRF at all".

### The browser-side request the page makes

The page's ranked POST keeps `Content-Type: application/json` — the gateway's boundary validator needs it, and the page spec's case (d) reads the posted body. The page spec's case (f) is rewritten to assert the **web origin's** relative path, and case (g) is rewritten to assert the **positive** new behaviour — that the browser sends **no** `Authorization` header, because the bearer is now attached server-side. A suite that merely deleted those two cases would still be green, so AC5 anchors the rewrite with two greps on the spec file.

## Prerequisites

None. No database, no cluster, no running service, no port-forward. The ACs are all unit-level and venue-free.

## Plan

1. Add the two route handlers under `apps/web/src/app/api/discovery/`, plus their specs.
2. Extract the card component (behavior-preserving) into `apps/web/src/app/discovery/components/provider-card.tsx`, plus its spec.
3. Switch the page's two discovery calls to the web-origin relative paths and drop the client-side `Authorization` header; update the page spec's cases (f) and (g) and the file's doc comment.
4. Scoped suite green (`npx nx run @csprng/web:test -- --testPathPatterns=...`), `eslint` clean, and `tsc` clean **apart from the three pre-existing `TS2339` errors in `apps/web/src/app/booking/booking.spec.tsx`** (AC8 states the tolerated set exactly).
5. QA gate (owner: testing + QA agents): run the web suite with coverage and the static analysis; record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-21 | **The bearer is attached by a same-origin Next.js route handler, not by the browser.** | The browser cannot read the `HttpOnly` cookie, so the only way for the page to send a bearer after a refresh without weakening the cookie is for a server-side handler to attach it. [TKT-115](TKT-115-dashboard-refresh-session.md) already settled this shape and already rejected the token-echo alternative. A same-origin proxy also removes the gateway from the browser's origin set for these two calls, which is a side benefit rather than the motive. | **A new endpoint that returns the token so the page can cache it in memory** (rejected: it undoes the HttpOnly property, by TKT-115's own recorded reasoning — and it re-creates exactly the in-memory-only state this ticket removes); **`localStorage` / `sessionStorage`** (rejected: same, and it widens the XSS exposure of a bearer that outlives the tab); **the gateway accepting the `csprng_auth_token` cookie directly** (rejected: the gateway is a separate origin, so CORS-with-credentials would make the cookie a cross-origin credential — a larger and riskier change than a same-origin proxy, and it would need a gateway-side cookie parser); **making the landing page a protected route** (rejected: the proxy guard authenticates the *page*; the discovery call still needs its own bearer, and the landing page is deliberately public). |
| 2026-10-21 | **The card component is extracted here, so [TKT-290c](TKT-290c-web-provider-card-availability-render.md) never touches `page-pipeline-demo.tsx`.** | This slice changes the page's fetch targets; 290c changes the card's rendering. Two lanes editing the same lines of the same file in one shared tree is the irreconcilable-interleave hazard the concurrency protocol exists to prevent. Extracting the card is behavior-preserving, gives the card contract a named and independently testable unit, and matches the repo's own shape — the discovery surface already has `apps/web/src/app/discovery/components/degraded-notice.tsx`. | **Both slices own `page-pipeline-demo.tsx`** (rejected: concurrent same-file edits in a shared tree — an interleave, not a merge); **merging 290a and 290c into one web child** (rejected: it would make the P1 auth fix wait on the proto/core/gateway work, inverting the parent's priority order). |
| 2026-10-21 | **The upstream gateway origin is resolved with the existing `gatewayBase()` / `NEXT_PUBLIC_GATEWAY_URL`, exactly as the session route already does.** | The session route reads the same env var server-side ([`route.ts:116`](../../apps/web/src/app/api/auth/session/route.ts#L116)), so the value is already present in every deployment that has a working session. A new env var would be a second name for the same origin, and a deployment that set only the existing one would silently proxy to the empty origin. | **A new server-only env var (`CSPRNG_GATEWAY_URL`) with a fallback** (rejected: two names for one origin invites the half-configured deployment where the proxy targets `''`; the existing name is already wired and already proven in this file's sibling route). |
| 2026-10-21 | **A missing cookie answers 401 with the generic envelope, rather than the handler forwarding a header-less request to the gateway.** | Failing closed at the edge keeps the gateway's contract untouched and keeps the failure indistinguishable to the browser from the gateway's own 401 — one error shape instead of two. The body is the session route's existing unauthenticated body, so no new error text is introduced. | **Forwarding the request anyway and letting the gateway 401** (rejected: it spends a gateway round trip on a request that cannot succeed, and it makes the web's error surface depend on the gateway's — two shapes for one failure). |
| 2026-10-21 | **The 401 body is the GATEWAY's `{code, message}` envelope shape, not the session route's `{authenticated: false, code, message}`.** | The promotion review's technical lane found the parent ticket and this one describing the same body two different ways. The session route's `authenticated` field is **that endpoint's** response shape — a session-state answer; the web discovery proxy is not the session endpoint, and copying a field that says "the session is not authenticated" into a per-request proxy response would assert a session fact the proxy does not own. The gateway's `ErrorEnvelope` (`{code, message, request_id?}`) is the shape a discovery error already takes on this path, so reusing it keeps **one** error shape for one failure regardless of which layer produced it. | **Reusing the session route's body verbatim** (rejected: it carries a field the proxy does not own, and it makes the two endpoints' responses indistinguishable); **a bespoke proxy error shape** (rejected: a third shape for the same failure). |
| 2026-10-21 | **This slice's ownership of `apps/web/src/app/page-pipeline-demo.spec.tsx` is the TRANSPORT cases only; 290c owns the same file's CARD FIXTURES afterwards.** | The promotion review's technical lane proved that the page spec's card fixtures carry `availability` as a **string** (`page-pipeline-demo.spec.tsx:86,87,91,92`) and that lines 214, 215 and 237 assert those strings render. 290c's fail-safe parse treats a non-object as malformed, so those fixtures must change shape when the parser changes — a change that belongs to the slice that owns the parser. The two lanes are **sequential** (290c starts only after this slice has landed), so their two edits to the same file are not a concurrent interleave, which is the hazard the extraction was for. | **Converting the card fixtures in this slice** (rejected: this slice's extraction is behavior-preserving by contract, and the new card contract is not this slice's to land); **leaving the file unowned for 290c** (rejected: 290c's close bar would then depend on an edit outside its scope). |
| 2026-10-21 | **AC7 and AC8 are re-anchored to the files this slice owns, and the route specs' jest environment is pinned to a per-file `@jest-environment node` docblock.** | The promotion review's technical lane measured AC7's whole-project web run red at HEAD on **four** committed-tree suites outside this slice, and AC8's `tsc` clause red on **three** `TS2339` errors in `apps/web/src/app/booking/booking.spec.tsx` — a committed, clean file whose cause is that `apps/web/tsconfig.json` excludes `src/**/*.spec.ts` but **not** `*.spec.tsx`. Both bars therefore demanded an outcome no artifact in this slice produces, which is the promotion procedure's own "a close bar a slice cannot meet is not a close bar" ruling that the parent's pass-1 fix already applied to the parent. The bars are now scoped, and the foreign reds are **named** so a reader can tell them apart from a regression. Separately, the lane measured that the route specs **cannot run** under the app's default `jsdom` environment — `next/server` extends the Web `Request` global at import time and jsdom does not provide it — so the per-file `@jest-environment node` docblock is now part of the contract, and `apps/web/jest.config.cts` is explicitly out of scope because changing it would move the environment for all 56 web suites. | **Keeping the whole-project runs** (rejected: the family is not gated on suites it cannot produce); **editing `apps/web/jest.config.cts`** (rejected: shared config, blast radius over every web suite, and a per-file docblock is the narrow route — the lane verified it works); **writing the route specs without importing the handler** (rejected: then they would not test the handler). |
| 2026-10-21 | **The upstream request carries EXACTLY two headers — `Content-Type` (ranked only) and `Authorization` — and the browser's `Cookie` header is NOT forwarded upstream.** | The promotion review's technical lane noted that the upstream header set was pinned, but nothing stopped an implementer building the request from `new Headers(request.headers)`, which would ship the raw `csprng_auth_token` cookie to the gateway origin alongside the bearer. The exposure is not new — same value, same recipient, and the gateway has no cookie parser — but a rule that is only implicit is a rule that gets implemented differently. Written out, it costs one line. | **Forwarding every header** (rejected: it ships the session cookie as a second copy of the same credential, for no gain); **adding a second upstream credential scheme** (rejected: no other caller needs one). |
| 2026-10-21 | **The 401 bodies are the same SHAPE, not the same VALUES — superseding the earlier row's "indistinguishable" wording.** | The earlier row said the proxy's 401 keeps the failure "indistinguishable to the browser from the gateway's own 401 — one error shape instead of two". The **shape** is identical (`{code, message}`); the **values** are not: the proxy answers `unauthenticated` / "Session expired or invalid. Please sign in again." while the gateway answers `invalid_or_expired` / "Authentication failed" ([`backends.ts:236-241`](../../apps/gateway/src/discovery/backends.ts#L236)). The earlier row's wording is not rewritten — decision logs are append-only — and this row states the accurate version. | **Making the proxy's 401 byte-identical to the gateway's** (rejected: the gateway's body carries a `request_id` the proxy has no request for, and its `invalid_or_expired` code would misdescribe a missing cookie); **carrying a third body shape** (rejected: two shapes for one failure is what the earlier row already ruled out). |
| 2026-10-21 | **AC5's rewrite anchor is now TWO NEGATIVE clauses plus one case-insensitive positive clause, and AC5's `getCachedToken` clause anchors on the IMPORT — the pass-5 lane measured the old `Authorization` clause at 9 hits, 2 of them in the page spec's own stale case-list header, so it could not distinguish a rewritten case (g) from a deleted one.** | The promotion review's pass-5 technical lane measured the old bar's premise to be **false in one half and hollow in the other**: deleting cases (f) and (g) together leaves the `/api/discovery/ranked` clause at 0 (so that clause IS fail-closed), but the `Authorization` clause sits at **9** today — and **2 of those 9 are in the spec's header comment** at `page-pipeline-demo.spec.tsx:32,34`, which still describes the OLD behaviour. That stale text is exactly what kept the clause green after the (g) blocks were deleted. The bar now carries **two negative clauses** — the old case title must be gone (`= 0`, measured 1 today) and the old gateway-origin assertion must be gone (`grep -cE "/api/v1/discovery"` `= 0`, measured 2 today) — plus a **case-insensitive** positive clause (`grep -ci "authorization"`), because the repo's web specs spell the header with a capital A and a rewritten case title may not. The `getCachedToken` clause now anchors on the **import** rather than the raw symbol, so a rewritten doc comment that explains the change by naming the symbol cannot false-red a correct implementation. The page spec's own case-list header is now REQUIRED to be updated. | **Keeping the bare `Authorization` grep** (rejected: 9 hits today, 2 of them in stale prose — it cannot tell a rewrite from a delete); **anchoring on `SESSION_JWT = 0` or `setCachedToken = 0`** (rejected: both would false-red a correct implementation that KEEPS the fixture to prove the page now ignores the in-memory cache); **anchoring on the raw `getCachedToken` symbol** (rejected: it would false-red a rewritten doc comment that names the symbol while explaining its removal). |

## Acceptance criteria

- [ ] **AC1** — The ranked route handler exists at the pinned path and forwards to the gateway's ranked endpoint with the cookie's bearer attached.
  - Bar: `test -f apps/web/src/app/api/discovery/ranked/route.ts` → exit 0 AND `grep -c "api/v1/discovery/ranked" apps/web/src/app/api/discovery/ranked/route.ts` ≥ 1 AND `grep -c "csprng_auth_token" apps/web/src/app/api/discovery/ranked/route.ts` ≥ 1 AND `grep -c "Bearer" apps/web/src/app/api/discovery/ranked/route.ts` ≥ 1.
- [ ] **AC2** — The providers route handler exists at the pinned path and forwards to the gateway's providers endpoint with the cookie's bearer attached.
  - Bar: `test -f apps/web/src/app/api/discovery/providers/route.ts` → exit 0 AND `grep -c "api/v1/discovery/providers" apps/web/src/app/api/discovery/providers/route.ts` ≥ 1 AND `grep -c "csprng_auth_token" apps/web/src/app/api/discovery/providers/route.ts` ≥ 1.
- [ ] **AC3** — A request with no `csprng_auth_token` cookie is answered 401 by the ranked handler, with the generic envelope, and the gateway is never called.
  - Bar: `test -f apps/web/src/app/api/discovery/ranked/route.spec.ts` → exit 0 AND `grep -c "unauthenticated" apps/web/src/app/api/discovery/ranked/route.spec.ts` ≥ 1 AND `grep -c "401" apps/web/src/app/api/discovery/ranked/route.spec.ts` ≥ 1 AND `npx nx run @csprng/web:test -- --testPathPatterns=api/discovery/ranked --silent` → exit 0.
- [ ] **AC4** — A request **with** a cookie is forwarded with `Authorization: Bearer <cookie value>`, and the cookie value never appears in the response.
  - Bar: `test -f apps/web/src/app/api/discovery/providers/route.spec.ts` → exit 0 AND `grep -c "Bearer" apps/web/src/app/api/discovery/ranked/route.spec.ts` ≥ 1 AND `grep -ci "authorization" apps/web/src/app/api/discovery/ranked/route.spec.ts` ≥ 1 AND `grep -c "not.toContain" apps/web/src/app/api/discovery/ranked/route.spec.ts` ≥ 1 AND `npx nx run @csprng/web:test -- --testPathPatterns=api/discovery --silent` → exit 0. The `not.toContain` clause is the **no-echo** assertion: it is the only mechanical proof that the cookie value never reaches the response body, and the spec must apply it to that body.
- [ ] **AC5** — The page calls the **web origin** and sends no `Authorization` header; the in-memory token cache is no longer on the discovery path, and the page spec's cases (f) and (g) assert the **positive** new behaviour rather than merely the absence of the old.
  - Bar: `npx nx run @csprng/web:test -- --testPathPatterns=page-pipeline-demo --silent` → exit 0 AND `grep -cE "^import .*getCachedToken" apps/web/src/app/page-pipeline-demo.tsx` = 0 AND `grep -c "/api/discovery/ranked" apps/web/src/app/page-pipeline-demo.tsx` ≥ 1 AND `grep -c "/api/discovery/providers" apps/web/src/app/page-pipeline-demo.tsx` ≥ 1 AND `grep -c "/api/discovery/ranked" apps/web/src/app/page-pipeline-demo.spec.tsx` ≥ 1 AND `grep -c "the discovery calls carry the session Core JWT as Authorization Bearer" apps/web/src/app/page-pipeline-demo.spec.tsx` = 0 AND `grep -cE "/api/v1/discovery" apps/web/src/app/page-pipeline-demo.spec.tsx` = 0 AND `grep -ci "authorization" apps/web/src/app/page-pipeline-demo.spec.tsx` ≥ 1.
  **What each clause catches.** The `/api/discovery/ranked` clause catches a **deleted** case (f). The two **negative** clauses catch the page spec's own **case-list header and the old gateway-origin assertions** — the header at `page-pipeline-demo.spec.tsx:26-36` still describes the OLD behaviour today ("(g) authorization — the ranked POST carries `Authorization: Bearer <token>` when the session's Core JWT is in the TKT-070 in-memory token cache"), and that stale text is exactly what keeps a bare `Authorization` grep green: the file carries **9** hits today, **2 of them in that header comment**. The positive `Authorization` clause is therefore **case-insensitive** (`-ci`), because the repo's web specs spell the header with a capital A and a rewritten case title may not; it is the weakest of the four and is deliberately not the load-bearing one.
- [ ] **AC6** — The card component is extracted, its DOM contract is unchanged, and the page spec's existing DOM assertions still pass against it.
  - Bar: `test -f apps/web/src/app/discovery/components/provider-card.tsx` → exit 0 AND `test -f apps/web/src/app/discovery/components/provider-card.spec.tsx` → exit 0 AND `npx nx run @csprng/web:test -- --testPathPatterns=provider-card --silent` → exit 0 AND `grep -c "provider-availability" apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1 AND `grep -c "aria-label" apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1 AND `grep -c "provider-cards" apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1. The last two clauses are load-bearing for the SIBLING: [TKT-290c](TKT-290c-web-provider-card-availability-render.md) owns the card's contents but may not edit `page-pipeline-demo.tsx`, so if the `<ul data-testid="provider-cards" aria-label="Providers">` stayed in the page, 290c's own `aria-label` clause would be unmeetable. Pinning the ownership at the PRODUCING slice is what makes it enforceable.
- [ ] **AC7** — This slice's own web suites are green on the committed tree.
  - Bar: `npx nx run @csprng/web:test -- --testPathPatterns='page-pipeline-demo|provider-card|api/discovery' --silent` → exit 0. **Known baseline, recorded so a reader can tell a regression from a foreign red:** the web project has **four** committed-tree suites red at HEAD that this slice cannot produce — `apps/web/src/app/booking/booking.spec.tsx` (3 failures, `toBeInTheDocument` with no `jest-dom` setup), `apps/web/src/lib/auth/search-pipeline/hf-intent-parser.spec.ts` (2), `apps/web/src/lib/crk/login-unwrap-wiring.spec.ts` (1), `apps/web/src/lib/rtc/interim.spec.ts` (1). The parent's Decision log records the same baseline and the ruling that this family is not gated on suites it cannot produce.
- [ ] **AC8** — The static gate is clean for the files this slice owns.
  - Bar: `(cd apps/web && npx eslint src)` → exit 0 AND `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0 **or** exit 1 with **exactly** the three `TS2339` errors in `apps/web/src/app/booking/booking.spec.tsx` and no other diagnostic. **The lint clause carries its own working directory on purpose**: `src` does not exist at the repo root, so a root-relative `npx eslint src` exits 2 with "No files matching the pattern"; and `npx eslint apps/web/src` from the root is NOT equivalent, because the root `eslint.config.mjs` does not carry the web project's plugin set — measured: the root form reports 29 warnings against the web form's 26. (`apps/web/tsconfig.json` excludes `src/**/*.spec.ts` but not `*.spec.tsx`, so that committed, foreign file is type-checked; the lint bar is scoped to `src` because the whole-app lint also picks up untracked `wasm-pack` output under `apps/web/public/pkg/`, which is another lane's build artifact.)
- [ ] **AC9** — This ticket's `Status` is `done`, with the commit SHA and the QA rows cited in `## Audit`.
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-290a-web-discovery-refresh-safe-transport.md` = 1.

## Verification

- **The 401 mechanism, proved at the source.** The bearer comes from a module-level `let` that a refresh resets ([`token-store.ts:11`](../../apps/web/src/lib/token-store.ts#L11)); the gateway denies a bearer with no `tenant_id` ([`backends.ts:233-244`](../../apps/gateway/src/discovery/backends.ts#L233)). AC5's bar proves the page no longer reads that cache and no longer sends the header; AC3 and AC4 prove the server side does.
- **The HttpOnly property, preserved.** AC4's bar has two halves: the `Bearer` / `authorization` greps are the mechanical proof that the cookie value reaches the **upstream** header, and the `not.toContain` clause is the mechanical proof that it never reaches the **response body**. The cookie's own attributes are untouched (Out of scope), so the property is intact by construction.
- **The regression risk, bounded.** AC7 runs this slice's own suites, and AC6 requires the page spec's pre-existing DOM assertions to keep passing against the extracted component — so the extraction is proven behavior-preserving, not asserted to be.
- **The rewrite is proven, not assumed.** AC5's last two clauses grep the page spec for the new relative path and for `Authorization` — a suite that deleted cases (f) and (g) instead of rewriting them would still be green, and those clauses close that gap.
- **Positive controls.** Before this change, `grep -c "getCachedToken" apps/web/src/app/page-pipeline-demo.tsx` returns **3** (the import at line 11, the doc comment at line 42, and the call at line 79 — the count was measured at the promotion review, not asserted from memory) and `grep -c "/api/discovery/ranked" apps/web/src/app/page-pipeline-demo.tsx` returns **0**; after it, the reverse. AC5's own clause anchors on the **import** (`grep -cE "^import .*getCachedToken"`) rather than on the raw symbol, so a rewritten doc comment that *explains* the change by naming `getCachedToken` does not false-red a correct implementation. Those are the bars AC5 asserts, so a green AC5 is evidence the change actually landed.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-21 | supervisor (cutter) | Cut commit: `199ef5970ab65391319d78263dd82667092d82f5` | TKT-290a cut; its index row landed in the same commit; five corpus gates green for this slice |
| (pending) | testing | QA gate: `npx nx run @csprng/web:test -- --testPathPatterns='page-pipeline-demo|provider-card|api/discovery' --coverage` | (pending) |
| (pending) | QA | Static gate: `(cd apps/web && npx eslint src)` + `npx tsc --noEmit -p apps/web/tsconfig.json` (exit 0, or exit 1 with exactly the three `TS2339` errors in `booking.spec.tsx`) + impl-detail grade (A+…F, B− floor) | (pending) |
| (pending) | devops-qa | **Doc-integrity gate (FINAL gate, read-only):** `node scripts/gate-doc-integrity.mjs` | (pending) (REGRESSION-class findings from `TKT-291`'s missing index row are that lane's — `grep -c 'TKT-290' <gate output>` = 0 — and this family's close is gated on that row existing; owner: project-manager with the TKT-291 lane) |
| (pending) | team lead | Close verdict + commits | (pending — ACs x/y ticked, Status → done) |

## Risks / open questions

- **The page spec's cases (f) and (g) change meaning and must be rewritten, not deleted.** Case (f) currently asserts that both discovery calls resolve under the gateway origin; case (g) asserts the browser sends `Authorization: Bearer <token>`. After this change both are false by design. The rewritten cases must assert the **positive** new behaviour — the web-origin relative path, and no `Authorization` header from the browser — not merely that the old assertion no longer holds. A green suite that only proves the absence of the old behaviour proves nothing.
- **The gateway is now reached server-side, so the browser's CORS story changes for these two calls.** The gateway's `CORS_ORIGIN` configuration still matters for the other browser-facing surfaces; nothing here relaxes it, and nothing here requires it to change.
- **A session that has genuinely expired (the cookie is gone) still produces the empty state**, because the page's fallback chain treats a 401 like any other failure. That is the pre-existing page behaviour and this slice does not change it — but it means "the search returned nothing" and "the session expired" still look alike to the user. Named follow-up in the parent's Risks.
- **A shared tree is in use.** Other lanes have uncommitted work in this repo. Stage by explicit pathspec; no blanket add, no stash, no restore.

## Files touched (TKT-290a)

- `apps/web/src/app/api/discovery/ranked/route.ts` — the ranked server-side proxy (`199ef597` is the ticket cut; the code lands in this slice's own commit)
- `apps/web/src/app/api/discovery/ranked/route.spec.ts` — its spec
- `apps/web/src/app/api/discovery/providers/route.ts` — the providers server-side proxy
- `apps/web/src/app/api/discovery/providers/route.spec.ts` — its spec
- `apps/web/src/app/discovery/components/provider-card.tsx` — the extracted card component
- `apps/web/src/app/discovery/components/provider-card.spec.tsx` — its spec
- `apps/web/src/app/page-pipeline-demo.tsx` — the transport switch and the extraction
- `apps/web/src/app/page-pipeline-demo.spec.tsx` — the rewritten cases (f) and (g), plus the proxy cases. **290c later rewrites this same file's CARD FIXTURES** (the two lanes are sequential, so this is not a concurrent interleave — see the parent's child map).
- `docs/tickets/TKT-290a-web-discovery-refresh-safe-transport.md` — this ticket (`199ef597`; this edit)
- `docs/tickets/README.md` — index row (`199ef597`)
- `docs/sessions/2026-10-21.md` — the cut session section (`199ef597`)
