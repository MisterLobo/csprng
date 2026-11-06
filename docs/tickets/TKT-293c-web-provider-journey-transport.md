<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293c — The web's provider-journey transport

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend
- **Status:** open
- **Parent:** [TKT-293](TKT-293-provider-journey-transport.md) (provider-journey transport)
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** frontend-dev (implementer); frontend-testing (pending); frontend-qa (pending — QA gate + code review); frontend-lead (pending — review + close-out)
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

1. reads `csprng_auth_token` via `request.cookies.get()` (precedent `apps/web/src/app/api/discovery/ranked/route.ts:87`);
2. builds the gateway URL as `gatewayBase()` + `/api/v1` + the client path (the client's `request<T>(path)` already carries the `/provider/...` path; e.g. `getSettings` → `GET {gatewayBase()}/api/v1/provider/settings`);
3. forwards the method, path, body, and the cookie-derived `Authorization: Bearer` (forward `Idempotency-Key` if present), and sets `x-request-id` if the caller did not — the gateway's `x-request-id` response value passes back to the client (both directions);
4. **unwraps** the gateway's wrapped payload per route to the client's expected shape (verified against `apps/gateway/src/provider-journey/dto.ts`): `GET /provider/settings` and `PUT /provider/settings` return `{settings}` → unwrap to `ProviderSettings` for `getSettings`/`saveSettings`; `POST /provider/availability/blocks` (`{block}`, 201), `GET/PATCH .../blocks/{id}` (`{block}`) → unwrap to `AvailabilityBlock` for `createBlock`/`getBlock`/`updateBlock`; `DELETE .../blocks/{id}` (`{deleted}`) already matches `deleteBlock`; `POST /provider/availability/overrides` (`{override}`, 201) and `PATCH .../overrides/{id}` (`{override}`) → unwrap to `AvailabilityOverride` for `createOverride`/`updateOverride`; `DELETE .../overrides/{id}` (`{deleted}`) already matches `deleteOverride`; `GET /provider/availability` returns `ListAvailabilityResponse` `{blocks, overrides, settings?}` which already matches the client's `AvailabilityList` — no unwrap. The client stays untouched (it is the established contract; parent AC5 pins agreement).

Deferred paths (invitations `/invitations/...`, evidence `/providers/join/evidence`, profile `/provider/profile`): the proxy returns a 404 not-yet-served envelope **without forwarding** — no gateway route exists (verified by controller grep: `apps/gateway/src/provider-journey/provider-journey.controller.ts` registers only the ten wave-1 routes; no `invitations`, `evidence`, or `provider/profile` route). Missing cookie returns 401 with the `invalid_or_expired` envelope — the client's existing path.

### 2. The client

- Replace the base URL with the same-origin proxy. Keep `process.env['NEXT_PUBLIC_GATEWAY_URL']` as an override for direct-gateway deployments, but default to the proxy.
- Generate a `request_id` per call (the gateway resolves one if absent; sending one keeps the client's correlation).
- Parse only `{code, message, request_id?}`.
- Mark the six deferred methods with `NOT_YET_SERVED` and a comment naming the blocker (verified method names in `api.ts:170` `getInviteContext`, `api.ts:203` `saveProfile`):
  - `getInviteContext` / `acceptInvite` / `declineInvite` → ceremony ruling + `x-app-slug`;
  - `getProfile` / `saveProfile` → profile store LANDED via TKT-050b, parent P22 — deferred as a wave-2 **scope choice**, not absence of a store;
  - `submitEvidence` → no `evidence_ref` column + the intake's policy (TKT-103d/103f).

### 3. Tests

Spec filenames pinned: `apps/web/src/app/api/provider-journey/[...path]/route.spec.ts` (proxy) and `apps/web/src/lib/provider-journey/api.spec.ts` (client). Test names live in the spec source, checked by `grep` on the spec; the jest run must be green (no `--silent` name claim).

- `TestProxyAttachesBearerFromCookie` — a cookie present ⇒ the upstream request carries `Authorization: Bearer …`.
- `TestProxyForwardsMethodAndBody` — PUT/PATCH/DELETE reach the upstream with the same body.
- `TestProxyNoCookieIs401` — no cookie ⇒ 401 with `invalid_or_expired`.
- `TestClientUsesSameOriginProxy` — the client's base URL is the proxy, not `/api/v1`.
- `TestSixDeferredContractsAreMarked` — six `NOT_YET_SERVED` markers, one per deferred method.
- `TestClientHasSixteenContracts` — the call-site count is 16.
- `TestProxyUnwrapsSettings` — `GET /provider/settings` gateway `{settings}` ⇒ proxy returns `ProviderSettings` for `getSettings`.
- `TestProxyUnwrapsBlock` — `POST /provider/availability/blocks` gateway `{block}` ⇒ proxy returns `AvailabilityBlock` for `createBlock`.
- `TestProxyUnwrapsOverride` — `POST /provider/availability/overrides` gateway `{override}` ⇒ proxy returns `AvailabilityOverride` for `createOverride`.
- `TestProxyDeferredPathIs404WithoutForwarding` — invitations/evidence/profile paths ⇒ 404 not-yet-served envelope, no upstream call.

## Prerequisites

- **No live infrastructure** — the proxy tests stub the upstream fetch; the client tests stub the proxy.
- **The web app's jest setup** (`@csprng/web:test`) and `tsc --noEmit`.

## Plan

1. Add the proxy route and its tests.
2. Rewrite the client's base URL, request-id and envelope.
3. Add the six `NOT_YET_SERVED` markers.
4. Run the scoped jest suite, `tsc --noEmit`, and the doc-integrity gate.
5. QA gate: run the scoped jest suite and `tsc --noEmit`, then the frontend-qa QA gate (including the A-floor code review).
6. Lead close-out: frontend-lead records the verdict + commit SHAs in `## Audit`, mirrors status in `docs/tickets/README.md`, and flips `Status` to `done` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-22 | **A same-origin server-side proxy, not a JS-readable token.** | The `HttpOnly` cookie survives a refresh and is invisible to JS; the pattern already exists twice; TKT-115 rejected making the token JS-readable. | Rehydrating the in-memory cache from a token endpoint (rejected: undoes HttpOnly); `localStorage`/`sessionStorage` (rejected: widens XSS); accepting the cookie at the gateway (rejected: a cross-origin credentials change larger than the proxy). |
| 2026-10-22 | **Mark the six deferred contracts `NOT_YET_SERVED`; do not delete them.** | The present failure is silence; a greppable marker turns an invisible 404 into an auditable fact and keeps the contract the pages are written against. | Leaving the client calling missing routes (rejected: that is the gap); deleting the methods (rejected: hides the backlog). |
| 2026-10-22 | **The client keeps 16 contracts; the per-override GET is not added.** | The client has no `getOverride`; overrides are read through `GET /provider/availability`. A 17th route/contract would be more than the measured set. | Adding a `getOverride` (rejected: no caller). |
| 2026-11-06 | **PASS 1 PROMOTION VERDICT — technical HOLD (B1-B6); lifecycle HOLD (B1-B5); impl-detail grade C+ (below the B− floor). Fix set C1-C6 below discharges the pass-1 findings in one commit.** | Both lanes held: wire-contract unwrap direction unsettled, proxy mapping underspecified, compound ACs with vacuous bars, wrong method names + stale profile premise, lifecycle defects (missing `## Files touched`, compound Plan step 5, roster naming undefined/duplicate roles). C+ is below the B− floor, so the ticket is not promotable until this fix set lands and a fresh pass returns ACCEPT. | Promoting without the mechanical fix set (rejected: dispatching on compound ACs and a falsified profile premise repeats the earlier HOLD failure); recording the verdict only in cache (rejected: verdicts must land in the decision log). |
| 2026-11-06 | **Settled C1 (technical B3, wire contract): the PROXY unwraps.** The proxy returns the gateway's unwrapped payload per route to match the client's expected shape (`getSettings` → `ProviderSettings`, `createBlock` → `AvailabilityBlock`, etc.), using the gateway DTO field names verified in `apps/gateway/src/provider-journey/dto.ts` (`{settings}`, `{block}`, `{override}`; `{deleted}` and `ListAvailabilityResponse` already match). The client stays untouched — it is the established contract; parent AC5 pins agreement. Unwrap is stated per route in Implementation details §1, with pinned spec test names `TestProxyUnwrapsSettings`, `TestProxyUnwrapsBlock`, `TestProxyUnwrapsOverride`. Verified 2026-11-06 by reading `dto.ts` and `provider-journey.controller.ts`.** | The gateway wraps single-object responses while the client expects the bare object; someone must unwrap, and the client is the pinned contract. | Client-side unwrap (rejected: touches the established contract and breaks parent AC5 agreement); proxy passthrough (rejected: client type mismatch on every single-object route). |
| 2026-11-06 | **Settled C2 (technical B4, proxy mapping): fixed mapping for the wave-1 ten; deferred paths 404 without forwarding.** Mapping is `gatewayBase()` + `/api/v1` + client path for the ten wave-1 calls. Deferred paths (invitations, evidence, profile) → proxy returns a 404 not-yet-served envelope WITHOUT forwarding (no gateway route exists — verified by controller grep: only the ten wave-1 routes are registered in `provider-journey.controller.ts`). Cookie read via `request.cookies.get()` (precedent `discovery/ranked/route.ts:87`). Forward `Authorization` (from cookie) and `Idempotency-Key` if present. `request_id` passes as the gateway `x-request-id` header, and the gateway's response `x-request-id` passes back (both directions).** | An explicit single mapping removes the implementer's guesswork; forwarding deferred paths to nonexistent routes would produce misleading gateway 404s instead of an auditable not-yet-served envelope. | Forwarding deferred paths to the gateway (rejected: no route exists, verified by grep); reading the cookie via `cookies()` (rejected: precedent uses `request.cookies.get()`). |
| 2026-11-06 | **Settled C3 (technical B1/B2/B6 + lifecycle B3/B4, AC bars): AC1/AC2/AC3 split into single-outcome lettered boxes; spec filenames pinned; test names checked by grep on spec source; AC6 exact command; AC5 exact count; AC4 marker bar.** Spec filenames: `apps/web/src/app/api/provider-journey/[...path]/route.spec.ts` + `apps/web/src/lib/provider-journey/api.spec.ts`. The `--silent` name claim is dropped — test names are checked by `grep` on the spec source and green is checked in the jest run. AC6 bar is the exact command `npx tsc --noEmit -p apps/web/tsconfig.json` (verified to exist and run: exit 0 pre-implementation, no pre-existing errors). AC5 bar counts `16` via `grep -c "return request<\|return await request<" apps/web/src/lib/provider-journey/api.ts` (verified: 16). AC4 marker bar is `grep -c 'NOT_YET_SERVED.*TKT-'` ≥ 6. Verified 2026-11-06 by execution.** | Compound ACs pass when only one branch is true; lettered single-outcome boxes make each bar independently checkable, and pinned filenames close the vacuous-regex gap. | Keeping compound ACs (rejected: unsound per ticket-promotion-review §3a); asserting test names from `--silent` output (rejected: vacuous name claim). |
| 2026-11-06 | **Settled C4 (technical B5, method names + profile): `getInviteContext` + `saveProfile` verified in `api.ts` (`api.ts:170`, `api.ts:203`); profile blocker corrected to a scope choice.** The durable profile store LANDED via TKT-050b and parent P22 records the profile deferral as a wave-2 scope choice (wave-1 is availability/settings), NOT absence of a store. Marker text per C3 (`NOT_YET_SERVED.*TKT-`). Verified by execution 2026-11-06: `grep -n getInviteContext/saveProfile apps/web/src/lib/provider-journey/api.ts`; parent TKT-293 P22 row.** | The cut-time "no durable store" premise is falsified by TKT-050b; keeping it would dispatch the implementer on a false blocker. | Retaining the store-absence premise (rejected: false of the tree); adding profile work to wave 1 (rejected: out of scope for this doc-fix lane, prep-settled as a scope choice). |
| 2026-11-06 | **Settled C5 (lifecycle B1/B2/B5): `## Files touched (TKT-293c)` added after `## Audit`; Plan step 5 split into QA gate (step 5) + lead close-out (step 6); roster rewritten to defined roles only with `(pending)` on unrun roles.** Roster is now `frontend-dev (implementer); frontend-testing (pending); frontend-qa (pending); frontend-lead (pending)` — every role is a defined agent; the duplicated `frontend-lead` closer and the non-lifecycle `devops-qa` entries are removed. Verified against `docs/tickets/TEMPLATE.md` header/section rules 2026-11-06.** | Template compliance requires the Files-touched section and a lifecycle roster of defined roles; a merged QA/close-out step hides the A-floor code-review gate. | Keeping the merged step 5 (rejected: conflates QA gate with close-out); leaving duplicate/undefined roster entries (rejected: lifecycle HOLD). |
| 2026-11-06 | **Settled C6: Status `draft` → `open` + `docs/tickets/README.md` mirror in the same commit (this commit).** The fix set is what makes the ticket dispatchable, so promotion rides with the fixes, never in a separate commit, per ticket-promotion-review §6.** | Promotion and fixes land atomically so no dispatched lane ever sees the pre-fix ticket. | Separate promotion commit (rejected: §6 forbids it). |

## Acceptance criteria

- [ ] **AC1a — the proxy route file exists.** Bar: `test -f 'apps/web/src/app/api/provider-journey/[...path]/route.ts'` → exit 0.
- [ ] **AC1b — the proxy attaches the bearer from the cookie.** Bar: `grep -c 'TestProxyAttachesBearerFromCookie' 'apps/web/src/app/api/provider-journey/[...path]/route.spec.ts'` → output ≥ 1; `grep -c 'TestProxyNoCookieIs401' 'apps/web/src/app/api/provider-journey/[...path]/route.spec.ts'` → output ≥ 1; `npx nx run @csprng/web:test -- --testPathPatterns='api/provider-journey'` → exit 0.
- [ ] **AC2a — the proxy forwards method, body and request-id.** Bar: `grep -c 'TestProxyForwardsMethodAndBody' 'apps/web/src/app/api/provider-journey/[...path]/route.spec.ts'` → output ≥ 1; the AC1b jest run is green.
- [ ] **AC2b — the proxy exports all five handlers.** Bar: `grep -c "export async function GET\|export async function POST\|export async function PUT\|export async function PATCH\|export async function DELETE" 'apps/web/src/app/api/provider-journey/[...path]/route.ts'` → output ≥ 5.
- [ ] **AC2c — the proxy unwraps the gateway payload per route.** Bar: `grep -c 'TestProxyUnwrapsSettings\|TestProxyUnwrapsBlock\|TestProxyUnwrapsOverride' 'apps/web/src/app/api/provider-journey/[...path]/route.spec.ts'` → output ≥ 3; the AC1b jest run is green.
- [ ] **AC2d — deferred paths return 404 without forwarding.** Bar: `grep -c 'TestProxyDeferredPathIs404WithoutForwarding' 'apps/web/src/app/api/provider-journey/[...path]/route.spec.ts'` → output ≥ 1; the AC1b jest run is green.
- [ ] **AC3a — the client uses the same-origin proxy.** Bar: `grep -c 'TestClientUsesSameOriginProxy' 'apps/web/src/lib/provider-journey/api.spec.ts'` → output ≥ 1; `npx nx run @csprng/web:test -- --testPathPatterns='lib/provider-journey'` → exit 0.
- [ ] **AC3b — the client sends a per-call request_id.** Bar: `grep -c "request_id" apps/web/src/lib/provider-journey/api.ts` → output ≥ 1.
- [ ] **AC4 — six deferred contracts are marked `NOT_YET_SERVED`, one per method, each naming its blocker ticket.** Bar: `grep -c 'NOT_YET_SERVED.*TKT-' apps/web/src/lib/provider-journey/api.ts` → output ≥ 6.
- [ ] **AC5 — the client carries exactly 16 contracts.** Bar: `grep -c "return request<\|return await request<" apps/web/src/lib/provider-journey/api.ts` → output `16`; `grep -c 'TestClientHasSixteenContracts' 'apps/web/src/lib/provider-journey/api.spec.ts'` → output ≥ 1; the AC3a jest run is green.
- [ ] **AC6 — static analysis and the doc-integrity gate are green.** Bar: `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0; `node scripts/gate-doc-integrity.mjs` → exit 0.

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

## Files touched (TKT-293c)

- `apps/web/src/app/api/provider-journey/[...path]/route.ts` (new — same-origin bearer proxy with per-route unwrap).
- `apps/web/src/app/api/provider-journey/[...path]/route.spec.ts` (new — proxy specs incl. `TestProxyUnwraps*`).
- `apps/web/src/lib/provider-journey/api.ts` (client rewrite: same-origin proxy base, per-call `request_id`, six `NOT_YET_SERVED.*TKT-` markers).
- `apps/web/src/lib/provider-journey/api.spec.ts` (new — client specs).
