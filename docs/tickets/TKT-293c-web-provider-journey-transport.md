<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293c — The web's provider-journey transport

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend
- **Status:** draft
- **Parent:** [TKT-293](TKT-293-provider-journey-transport.md) (provider-journey transport)
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** frontend-dev (implementer); frontend-lead (review); frontend-testing (testing); frontend-qa (QA); devops-qa (doc-integrity); frontend-lead (closer)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`
- **Depends on:** [TKT-293a](TKT-293a-gateway-provider-journey-transport.md) (the gateway routes this transport proxies); [TKT-293](TKT-293-provider-journey-transport.md) (the route/method table)
- **Blocks:** the provider-facing pages (profile, availability, invite-accept, self-join) that call the 16 contracts
- **Refs:** [TKT-290a](TKT-290a-web-discovery-refresh-safe-transport.md) (the same-origin bearer-proxy pattern), [TKT-115](TKT-115-dashboard-refresh-session.md) (the HttpOnly-cookie ruling)

## Goal

Make the provider journey's client reachable **after a hard refresh** by routing its calls through a **same-origin server-side proxy** that reads the `HttpOnly` `csprng_auth_token` cookie and attaches the bearer; align the client with the gateway's envelope and request-id; and **name the six deferred contracts in the client** as `NOT_YET_SERVED` with the ticket that owns each blocker. The client keeps its **16** contracts (not 17; there is no `getOverride`).

## Background / context

- **The client's bearer is in-memory.** `apps/web/src/lib/token-store.ts:11-21` caches the token in memory; a hard refresh clears it, so every authed provider call goes out header-less and the gateway's fail-closed 401 fires.
- **The cookie survives.** `csprng_auth_token` is `HttpOnly` and visible only server-side. The same-origin proxy pattern already exists twice: `apps/web/src/app/api/discovery/ranked/route.ts` and `apps/web/src/app/api/auth/session/route.ts:116` ([TKT-290a](TKT-290a-web-discovery-refresh-safe-transport.md)).
- **The client's base URL is `NEXT_PUBLIC_GATEWAY_URL ?? ''`** — empty in the same-origin deployment, which today resolves to the web origin where no route exists.
- **The client parses `{code, message, request_id?}`** (`apps/web/src/lib/provider-journey/api.ts:8-12`) and recognises four backend-absent codes (`:32-40`).
- **The client has 16 distinct `(method, path)` calls**; `GET /provider/availability/overrides/{id}` is not one of them (measured; the parent's decision log records the correction from 17 to 16).

## Scope

### In scope

- **A same-origin server-side proxy** at `apps/web/src/app/api/provider-journey/[...path]/route.ts` that: reads the `csprng_auth_token` cookie server-side; forwards the method, path, body, and `Authorization` bearer to the gateway; propagates `x-request-id` (generate if absent); and returns the gateway's envelope unchanged.
- **The client rewrite** in `apps/web/src/lib/provider-journey/api.ts`: base URL to the same-origin proxy, request-id per call, envelope alignment (no second parser), and the **six `NOT_YET_SERVED` markers** (invitations ×3, profile ×2, evidence ×1) each naming its blocker ticket.
- **The 10 wave-1 calls** wired to the proxy; the **6 deferred calls** marked, not deleted.
- Tests: `npx nx run @csprng/web:test -- --testPathPatterns='lib/provider-journey|api/provider-journey'`.

### Out of scope / non-goals

- **The gateway module and the Core service** — [TKT-293a](TKT-293a-gateway-provider-journey-transport.md), [TKT-293b](TKT-293b-core-provider-journey-grpc-service.md).
- **The six deferred contracts' server side** — they land with the ticket that owns each blocker.
- **Changing the cookie's attributes** — [TKT-115](TKT-115-dashboard-refresh-session.md)/[TKT-112](TKT-112-login-redirect-dashboard.md) own them.
- **The in-memory `token-store` on other surfaces** — dashboard, `NavMenu`, `lib/auth/api.ts`, `lib/tenant-journey/api.ts` keep it; it is only off the provider journey's path.
- **Any policy decision** — role, membership state, vertical, eligibility, bookability.

## Implementation details

### 1. The proxy

`apps/web/src/app/api/provider-journey/[...path]/route.ts` exports `GET`, `POST`, `PUT`, `PATCH`, `DELETE`. Each:
1. reads `csprng_auth_token` from `cookies()` (server-side);
2. builds the gateway URL from `gatewayBase()` + `/api/v1/provider/...` (or the explicit route path);
3. forwards the body and the bearer, and sets `x-request-id` if the caller did not;
4. returns the gateway's status and body **unchanged** (the gateway already emits the client's envelope).

A missing cookie returns the gateway's `invalid_or_expired` envelope with 401 — the client's existing path.

### 2. The client

- Replace the base URL with the same-origin proxy. Keep `process.env['NEXT_PUBLIC_GATEWAY_URL']` as an override for direct-gateway deployments, but default to the proxy.
- Generate a `request_id` per call (the gateway resolves one if absent; sending one keeps the client's correlation).
- Parse only `{code, message, request_id?}`.
- Mark the six deferred methods with `NOT_YET_SERVED` and a comment naming the blocker:
  - `getInvite` / `acceptInvite` / `declineInvite` → ceremony ruling + `x-app-slug`;
  - `getProfile` / `putProfile` → no durable provider-profile store;
  - `submitEvidence` → no `evidence_ref` column + the intake's policy (TKT-103d/103f).

### 3. Tests

- `TestProxyAttachesBearerFromCookie` — a cookie present ⇒ the upstream request carries `Authorization: Bearer …`.
- `TestProxyForwardsMethodAndBody` — PUT/PATCH/DELETE reach the upstream with the same body.
- `TestProxyNoCookieIs401` — no cookie ⇒ 401 with `invalid_or_expired`.
- `TestClientUsesSameOriginProxy` — the client's base URL is the proxy, not `/api/v1`.
- `TestSixDeferredContractsAreMarked` — six `NOT_YET_SERVED` markers, one per deferred method.
- `TestClientHasSixteenContracts` — the call-site count is 16.

## Prerequisites

- **No live infrastructure** — the proxy tests stub the upstream fetch; the client tests stub the proxy.
- **The web app's jest setup** (`@csprng/web:test`) and `tsc --noEmit`.

## Plan

1. Add the proxy route and its tests.
2. Rewrite the client's base URL, request-id and envelope.
3. Add the six `NOT_YET_SERVED` markers.
4. Run the scoped jest suite, `tsc --noEmit`, and the doc-integrity gate.
5. QA (testing + QA agents) and lead close-out.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-22 | **A same-origin server-side proxy, not a JS-readable token.** | The `HttpOnly` cookie survives a refresh and is invisible to JS; the pattern already exists twice; TKT-115 rejected making the token JS-readable. | Rehydrating the in-memory cache from a token endpoint (rejected: undoes HttpOnly); `localStorage`/`sessionStorage` (rejected: widens XSS); accepting the cookie at the gateway (rejected: a cross-origin credentials change larger than the proxy). |
| 2026-10-22 | **Mark the six deferred contracts `NOT_YET_SERVED`; do not delete them.** | The present failure is silence; a greppable marker turns an invisible 404 into an auditable fact and keeps the contract the pages are written against. | Leaving the client calling missing routes (rejected: that is the gap); deleting the methods (rejected: hides the backlog). |
| 2026-10-22 | **The client keeps 16 contracts; the per-override GET is not added.** | The client has no `getOverride`; overrides are read through `GET /provider/availability`. A 17th route/contract would be more than the measured set. | Adding a `getOverride` (rejected: no caller). |

## Acceptance criteria

- [ ] **AC1 — the proxy exists and attaches the bearer from the cookie.** Bar: `test -f 'apps/web/src/app/api/provider-journey/[...path]/route.ts'` → exit 0; `npx nx run @csprng/web:test -- --testPathPatterns='api/provider-journey' --silent` → exit 0 **with `TestProxyAttachesBearerFromCookie` and `TestProxyNoCookieIs401` present and green**.
- [ ] **AC2 — the proxy forwards method, body and request-id, and returns the envelope unchanged.** Bar: the same run includes `TestProxyForwardsMethodAndBody` green; `grep -c "export async function GET\|export async function POST\|export async function PUT\|export async function PATCH\|export async function DELETE" 'apps/web/src/app/api/provider-journey/[...path]/route.ts'` → output ≥ 5.
- [ ] **AC3 — the client uses the same-origin proxy and parses one envelope.** Bar: the same run includes `TestClientUsesSameOriginProxy` green; `grep -c "request_id" apps/web/src/lib/provider-journey/api.ts` → output ≥ 1.
- [ ] **AC4 — six deferred contracts are marked `NOT_YET_SERVED`, one per method.** Bar: `grep -c 'NOT_YET_SERVED' apps/web/src/lib/provider-journey/api.ts` → exit 0, output ≥ 6.
- [ ] **AC5 — the client carries exactly 16 contracts.** Bar: the call-site count (the parent's extraction script over `api.ts`) is `16`; the test `TestClientHasSixteenContracts` is green.
- [ ] **AC6 — static analysis and the doc-integrity gate are green.** Bar: `npx nx run @csprng/web:typecheck` (or the project's `tsc --noEmit` target) → exit 0; `node scripts/gate-doc-integrity.mjs` → exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

_(implementer pastes command outputs at close)_

## Risks / open questions

- **The proxy must not become a token endpoint** — it forwards the cookie-derived bearer upstream and never returns the token to JS.
- **The gateway's envelope is the single parser target** — a second parser would be a second contract.
- **The six deferrals are visible, not silent** — each marker names its blocker ticket.

## Audit

_(QA + doc-integrity verdicts and the close evidence are recorded here at close)_
