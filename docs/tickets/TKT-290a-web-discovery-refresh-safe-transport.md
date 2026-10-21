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
- **Upstream failure** (network error, non-2xx) — the handler forwards the upstream status and body when it has one; on a thrown network error it answers **503** with `{code: 'upstream_unavailable', message: 'Discovery service is temporarily unavailable.'}`.
- **The token never leaves the server.** The cookie value is used only as the upstream `Authorization` header. It is never echoed in the response body, never written to a header the browser can read, and never logged.

### The page's two calls

- `fetchRankedProviders` and `fetchDirectSupply` in [`apps/web/src/app/page-pipeline-demo.tsx`](../../apps/web/src/app/page-pipeline-demo.tsx) resolve to the **web-origin relative paths** `/api/discovery/ranked` and `/api/discovery/providers`. The `gatewayBase()` prefix is dropped from these two calls only.
- The `discoveryHeaders()` helper and its `getCachedToken()` import are **removed** from this file — the browser sends no `Authorization` header for these calls. The in-memory cache remains in `apps/web/src/lib/token-store.ts` for the other surfaces.
- The page's fallback behaviour is unchanged: a non-ok response on the ranked call still falls through to the direct-supply call, and both-down still renders the explicit empty state. The page's own doc comment ([`page-pipeline-demo.tsx:30-51`](../../apps/web/src/app/page-pipeline-demo.tsx#L30)) is updated to describe the server-side proxy instead of the in-memory bearer.

### The card component extraction

- New file `apps/web/src/app/discovery/components/provider-card.tsx`, exporting the card's types and its render. The rendered markup, the `data-testid` attributes (`provider-card`, `provider-name`, `provider-availability`) and the `aria-label` are **byte-identical** to today's — the page spec's existing DOM assertions must keep passing unchanged.
- The extraction is a **move**, not a rewrite: the same `'Availability unknown'` fallback, the same `EMPTY_STATE_MESSAGE`, the same card-list and empty-state markup.

### Why this is not a CSRF surface

The session cookie is `SameSite=Lax` ([`route.ts:83`](../../apps/web/src/app/api/auth/session/route.ts#L83)). A Lax cookie is **not** sent on a cross-site POST, so an attacker-hosted page cannot make the browser hit `POST /api/discovery/ranked` with the session cookie attached. The ranked route is a POST; the providers route is a GET that carries no body and no state-changing effect. The cookie's attributes are not changed by this ticket, and the implementer must not relax `SameSite` to `None` to make anything work.

## Prerequisites

None. No database, no cluster, no running service, no port-forward. The ACs are all unit-level and venue-free.

## Plan

1. Add the two route handlers under `apps/web/src/app/api/discovery/`, plus their specs.
2. Extract the card component (behavior-preserving) into `apps/web/src/app/discovery/components/provider-card.tsx`, plus its spec.
3. Switch the page's two discovery calls to the web-origin relative paths and drop the client-side `Authorization` header; update the page spec's cases (f) and (g) and the file's doc comment.
4. Scoped suite green (`npx nx run @csprng/web:test -- --testPathPatterns=...`), `tsc` clean, `eslint` clean.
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

## Acceptance criteria

- [ ] **AC1** — The ranked route handler exists at the pinned path and forwards to the gateway's ranked endpoint with the cookie's bearer attached.
  - Bar: `test -f apps/web/src/app/api/discovery/ranked/route.ts` → exit 0 AND `grep -c "api/v1/discovery/ranked" apps/web/src/app/api/discovery/ranked/route.ts` ≥ 1 AND `grep -c "csprng_auth_token" apps/web/src/app/api/discovery/ranked/route.ts` ≥ 1 AND `grep -c "Bearer" apps/web/src/app/api/discovery/ranked/route.ts` ≥ 1.
- [ ] **AC2** — The providers route handler exists at the pinned path and forwards to the gateway's providers endpoint with the cookie's bearer attached.
  - Bar: `test -f apps/web/src/app/api/discovery/providers/route.ts` → exit 0 AND `grep -c "api/v1/discovery/providers" apps/web/src/app/api/discovery/providers/route.ts` ≥ 1 AND `grep -c "csprng_auth_token" apps/web/src/app/api/discovery/providers/route.ts` ≥ 1.
- [ ] **AC3** — A request with no `csprng_auth_token` cookie is answered 401 by the ranked handler, with the generic envelope, and the gateway is never called.
  - Bar: `test -f apps/web/src/app/api/discovery/ranked/route.spec.ts` → exit 0 AND `grep -c "unauthenticated" apps/web/src/app/api/discovery/ranked/route.spec.ts` ≥ 1 AND `grep -c "401" apps/web/src/app/api/discovery/ranked/route.spec.ts` ≥ 1 AND `npx nx run @csprng/web:test -- --testPathPatterns=api/discovery/ranked --silent` → exit 0.
- [ ] **AC4** — A request **with** a cookie is forwarded with `Authorization: Bearer <cookie value>`, and the cookie value never appears in the response.
  - Bar: `test -f apps/web/src/app/api/discovery/providers/route.spec.ts` → exit 0 AND `grep -c "Bearer" apps/web/src/app/api/discovery/ranked/route.spec.ts` ≥ 1 AND `grep -c "authorization" apps/web/src/app/api/discovery/ranked/route.spec.ts` ≥ 1 AND `npx nx run @csprng/web:test -- --testPathPatterns=api/discovery --silent` → exit 0.
- [ ] **AC5** — The page calls the **web origin** and sends no `Authorization` header; the in-memory token cache is no longer on the discovery path.
  - Bar: `npx nx run @csprng/web:test -- --testPathPatterns=page-pipeline-demo --silent` → exit 0 AND `grep -c "getCachedToken" apps/web/src/app/page-pipeline-demo.tsx` = 0 AND `grep -c "/api/discovery/ranked" apps/web/src/app/page-pipeline-demo.tsx` ≥ 1 AND `grep -c "/api/discovery/providers" apps/web/src/app/page-pipeline-demo.tsx` ≥ 1.
- [ ] **AC6** — The card component is extracted, its DOM contract is unchanged, and the page spec's existing DOM assertions still pass against it.
  - Bar: `test -f apps/web/src/app/discovery/components/provider-card.tsx` → exit 0 AND `test -f apps/web/src/app/discovery/components/provider-card.spec.tsx` → exit 0 AND `npx nx run @csprng/web:test -- --testPathPatterns=provider-card --silent` → exit 0 AND `grep -c "provider-availability" apps/web/src/app/discovery/components/provider-card.tsx` ≥ 1.
- [ ] **AC7** — The whole web suite is green on the committed tree.
  - Bar: `npx nx run @csprng/web:test` → exit 0.
- [ ] **AC8** — The static gate is clean for the web app.
  - Bar: `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0 AND `npx nx run @csprng/web:lint` → exit 0.
- [ ] **AC9** — This ticket's `Status` is `done`, with the commit SHA and the QA rows cited in `## Audit`.
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-290a-web-discovery-refresh-safe-transport.md` = 1.

## Verification

- **The 401 mechanism, proved at the source.** The bearer comes from a module-level `let` that a refresh resets ([`token-store.ts:11`](../../apps/web/src/lib/token-store.ts#L11)); the gateway denies a bearer with no `tenant_id` ([`backends.ts:233-244`](../../apps/gateway/src/discovery/backends.ts#L233)). AC5's bar proves the page no longer reads that cache and no longer sends the header; AC3 and AC4 prove the server side does.
- **The HttpOnly property, preserved.** AC4's bar proves the cookie value reaches the **upstream** header and never the response body; the cookie's own attributes are untouched (Out of scope), so the property is intact by construction.
- **The regression risk, bounded.** AC7 runs the whole web suite, and AC6 requires the page spec's pre-existing DOM assertions to keep passing against the extracted component — so the extraction is proven behavior-preserving, not asserted to be.
- **Positive controls.** Before this change, `grep -c "getCachedToken" apps/web/src/app/page-pipeline-demo.tsx` returns **3** (the import at line 11, the doc comment at line 42, and the call at line 79 — the count was measured at the promotion review, not asserted from memory) and `grep -c "/api/discovery/ranked" apps/web/src/app/page-pipeline-demo.tsx` returns **0**; after it, the reverse. Those are the bars AC5 asserts, so a green AC5 is evidence the change actually landed.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-21 | supervisor (cutter) | Cut commit: `199ef5970ab65391319d78263dd82667092d82f5` | TKT-290a cut; its index row landed in the same commit; five corpus gates green for this slice |
| (pending) | testing | QA gate: `npx nx run @csprng/web:test` + coverage | (pending) |
| (pending) | QA | Static gate: `npx tsc --noEmit -p apps/web/tsconfig.json` + `npx nx run @csprng/web:lint` + impl-detail grade (A+…F, B− floor) | (pending) |
| (pending) | devops-qa | **Doc-integrity gate (FINAL gate, read-only):** `node scripts/gate-doc-integrity.mjs` | (pending) |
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
