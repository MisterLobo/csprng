<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293c — The web's provider-journey transport

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend
- **Status:** open
- **Parent:** [TKT-293](TKT-293-provider-journey-transport.md) (provider-journey transport)
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** frontend-dev (implementer, pending); frontend-testing (pending); frontend-qa (pending — QA gate + code review); frontend-lead (pending — review + close-out)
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
- **The client parses `{code, message, request_id?}`** (`apps/web/src/lib/provider-journey/api.ts:8-12`) and recognises three backend-absent codes (`upstream_unavailable`, `gateway_unreachable`, `upstream_error`) plus statuses 502/503 (`:32-40`).
- **The client has 16 distinct `(method, path)` calls**; `GET /provider/availability/overrides/{id}` is not one of them (measured; the parent's decision log records the correction from 17 to 16).

## Scope

### In scope

- **A same-origin server-side proxy** at `apps/web/src/app/api/provider-journey/[...path]/route.ts` that: reads the `csprng_auth_token` cookie server-side; forwards the method, path, body, and `Authorization` bearer to the gateway; forwards the client's `Idempotency-Key` header value upstream as `x-idempotency-key` if present; propagates `x-request-id` (generate if absent) and emits the response `x-request-id` itself (echo of the forwarded/generated value — the gateway never sets it); and returns the unwrapped per-route payload per Implementation details §1, with the gateway's error envelope passed through unchanged.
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
3. forwards the method, path, body, and the cookie-derived `Authorization: *** (forward the client's `Idempotency-Key` header value upstream as `x-idempotency-key` if present — the gateway controller reads `@Headers('x-idempotency-key')`), and sets `x-request-id` if the caller did not — the proxy emits the response `x-request-id` itself (echo of the forwarded/generated value); the gateway never sets it;
4. **unwraps** the gateway's wrapped payload per route to the client's expected shape (verified against `apps/gateway/src/provider-journey/dto.ts`): `GET /provider/settings` and `PUT /provider/settings` return `{settings}` → unwrap to `ProviderSettings` for `getSettings`/`saveSettings`; `POST /provider/availability/blocks` (`{block}`, 201), `GET/PATCH .../blocks/{id}` (`{block}`) → unwrap to `AvailabilityBlock` for `createBlock`/`getBlock`/`updateBlock`; `DELETE .../blocks/{id}` (`{deleted}`) already matches `deleteBlock`; `POST /provider/availability/overrides` (`{override}`, 201) and `PATCH .../overrides/{id}` (`{override}`) → unwrap to `AvailabilityOverride` for `createOverride`/`updateOverride`; `DELETE .../overrides/{id}` (`{deleted}`) already matches `deleteOverride`; `GET /provider/availability` returns `ListAvailabilityResponse` `{blocks, overrides, settings?}` which already matches the client's `AvailabilityList` — no unwrap. The client stays untouched (it is the established contract; the 16-count is pinned in the parent's Verification, and parent AC5 is the child-closed bar).

Deferred paths (invitations `/invitations/...`, evidence `/providers/join/evidence`, profile `/provider/profile`): the proxy returns a 404 not-yet-served envelope **without forwarding** — no gateway route exists (verified by controller grep: `apps/gateway/src/provider-journey/provider-journey.controller.ts` registers only the ten wave-1 routes; no `invitations`, `evidence`, or `provider/profile` route). Missing cookie returns 401 with the `invalid_or_expired` envelope — the client's existing path.

### 2. The client

- Replace the base URL with the same-origin proxy. Keep `process.env['NEXT_PUBLIC_GATEWAY_URL']` as an override for direct-gateway deployments, but default to the proxy.
- Generate a `request_id` per call (the gateway resolves one if absent; sending one keeps the client's correlation).
- Parse only `{code, message, request_id?}`.
- Mark the six deferred methods with `NOT_YET_SERVED` and a comment naming the blocker (verified method names in `api.ts:170` `getInviteContext`, `api.ts:203` `saveProfile`):
  - `getInviteContext` / `acceptInvite` / `declineInvite` → ceremony ruling + `x-app-slug`; owning ticket is the parent [TKT-293](TKT-293-provider-journey-transport.md) wave-2 deferral (parent Risks open questions #1 and #2, wave 2 only);
  - `getProfile` / `saveProfile` → profile store LANDED via TKT-050b, parent P22 — deferred as a wave-2 **scope choice**, not absence of a store;
  - `submitEvidence` → no `evidence_ref` column + the intake's policy (TKT-103d/103f).

### 3. Tests

Spec filenames pinned: `apps/web/src/app/api/provider-journey/[...path]/route.spec.ts` (proxy) and `apps/web/src/lib/provider-journey/api.spec.ts` (client). Test names live in the spec source, checked by `grep` on the spec; the jest run must be green (no `--silent` name claim).

- `TestProxyAttachesBearerFromCookie` — a cookie present ⇒ the upstream request carries `Authorization: Bearer …`.
- `TestProxyForwardsMethodAndBody` — PUT/PATCH/DELETE reach the upstream with the same body.
- `TestProxyForwardsIdempotencyKey` — the client's `Idempotency-Key` header value reaches the upstream unchanged as `x-idempotency-key` (the upstream name the gateway controller reads via `@Headers('x-idempotency-key')`).
- `TestProxyForwardsRequestId` — a caller `x-request-id` reaches the upstream unchanged; absent ⇒ the proxy generates one; the proxy emits the response `x-request-id` itself (echo of the forwarded/generated value — the gateway never sets it).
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
| 2026-11-06 | **PASS 2 PROMOTION VERDICT — technical HOLD; lifecycle HOLD; impl-detail grade B- (at the floor). Fix set C7-C11 below discharges the pass-2 findings in one commit.** | Both lanes held on the vacuous AC3b request_id bar, the Scope envelope contradiction, the unnamed invitations owner, the compound AC2a and AC6, and the roster pending marker. Grade B- meets the §2b floor, but the ticket is not promotable until this fix set lands and a fresh pass returns ACCEPT. | Promoting without the mechanical fix set (rejected: dispatching on a vacuous bar and a contradictory Scope repeats the earlier HOLD failure); recording the verdict only in cache (rejected: verdicts must land in the decision log). |
| 2026-11-06 | **Settled C7 (AC3b vacuous bar): the bar now pins the header send — `grep -c 'x-request-id' apps/web/src/lib/provider-journey/api.ts` ≥ 1 — instead of the bare `request_id` envelope field.** The alternative spec name `TestClientSendsRequestId` is not used; the client-file grep is the single bar. Verified 2026-11-06: the client file exists and carries 0 `x-request-id` hits today (deliverable-absent at HEAD, sound by construction once implemented).** | The bare `request_id` grep passes on the envelope parse field alone and never proves a header is sent; the header name is the observable the AC claims. | Keeping the bare `request_id` bar (rejected: vacuous against its own claim); the `TestClientSendsRequestId` spec-name bar (rejected: pre-settled ruling picks the client-file grep as the single bar). |
| 2026-11-06 | **Settled C8 (Scope contradiction): the Scope proxy bullet now reads unwrapped per-route payload per Implementation details §1, with the gateway's error envelope passed through unchanged (one wording).** The success-payload unwrap and the error-envelope passthrough are stated together so Scope and §1 cannot drift apart again. | The old Scope bullet said the envelope is returned unchanged, directly contradicting the settled C1 unwrap in §1. | Keeping both wordings (rejected: the contradiction is the HOLD finding); saying error envelopes are also unwrapped (rejected: an error envelope has no per-route payload to unwrap). |
| 2026-11-06 | **Settled C9 (invitations blocker owner): Implementation details §2 now names the owning ticket for the invitations trio — the parent [TKT-293](TKT-293-provider-journey-transport.md) wave-2 deferral (parent Risks open questions #1 and #2, wave 2 only).** Verified 2026-11-06 against the parent Risks text: the invitations routes are wave-2 deferred on the ceremony ruling and `x-app-slug` threading, with the remaining wave-2 routes landing with the ticket that owns each blocker; no new ticket number is invented.** | A marker naming only a ruling with no owning ticket is not auditable; the parent already owns the wave-2 invitation deferral. | Inventing a new ticket number for the trio (rejected: pre-settled ruling — the parent TKT-293 wave-2 deferral is the named owner); leaving the owner unnamed (rejected: the HOLD finding). |
| 2026-11-06 | **Settled C10 (AC splits): AC2a is method/body only; new AC2b is request-id forwarding with its own probe (`TestProxyForwardsRequestId`, added to the §3 test list); the former AC2b-AC2d renumber to AC2c-AC2e. AC6 splits into AC6a (static: `npx tsc --noEmit -p apps/web/tsconfig.json`) and AC6b (doc-integrity: `node scripts/gate-doc-integrity.mjs`), each with its own bar.** | A compound AC2a passes when only one branch holds, and a compound AC6 lets one gate hide the other's red; single-outcome boxes make each bar independently checkable. | Keeping compound AC2a and AC6 (rejected: the PASS 2 HOLD findings); folding the request-id probe into the method/body test (rejected: one test name cannot grade two outcomes). |
| 2026-11-06 | **Settled C11 (roster): the lifecycle roster now reads `frontend-dev (implementer, pending)`; the other roles keep their `(pending)` markers.** No implementation has landed under this ticket yet, so the implementer role is pending like the rest of the lifecycle. | A roster claiming a non-pending implementer before any landing commit misstates the lifecycle state the gate checks. | Leaving `frontend-dev (implementer)` without `(pending)` (rejected: false of the tree — no landing commit exists under this ticket's Refs footer). |
| 2026-11-06 | **PASS 3 PROMOTION VERDICT — technical HOLD (B1/B2); lifecycle ACCEPT; impl-detail grade C+ (below the B− floor). Fix set C12-C14 below discharges the pass-3 findings in one commit.** | The technical lane held on the idempotency upstream header name and the request-id response owner; lifecycle accepted. Grade C+ is below the B− floor, so the ticket is not promotable until this fix set lands and a fresh pass returns ACCEPT. | Promoting without the mechanical fix set (rejected: dispatching on a wrong upstream header name and a mis-owned response header repeats the earlier HOLD failure); recording the verdict only in cache (rejected: verdicts must land in the decision log). |
| 2026-11-06 | **Settled C12 (technical B1, idempotency): the upstream name is `x-idempotency-key`.** The proxy forwards the client's `Idempotency-Key` header VALUE upstream under that name — the gateway controller reads `@Headers('x-idempotency-key')` (`apps/gateway/src/provider-journey/provider-journey.controller.ts`). Scope and Implementation details §1 step 3 now state this renaming explicitly, and §3 gains the spec assertion `TestProxyForwardsIdempotencyKey`; the AC2a bar is extended with `grep -c 'x-idempotency-key' 'apps/web/src/app/api/provider-journey/[...path]/route.spec.ts'` ≥ 1. Verified 2026-11-06 by grep on the controller and `backends.ts` (`metadata.set('x-idempotency-key', ...)`).** | Forwarding the literal client header name `Idempotency-Key` upstream would never be read by the gateway, so idempotent writes would silently lose their key; the rename is the observable contract. | Forwarding `Idempotency-Key` unchanged (rejected: the gateway never reads that name); adding a second rename test name without the AC2a grep bar (rejected: the bar must independently prove the header-name assertion exists in the spec). |
| 2026-11-06 | **Settled C13 (technical B2, request-id): the proxy emits the response `x-request-id` itself.** The proxy echoes the forwarded/generated value on its response; the gateway never sets it. Scope, Implementation details §1 step 3, and the §3 `TestProxyForwardsRequestId` assertion are corrected accordingly (the old "gateway response value passes back" wording is removed). Verified 2026-11-06: the gateway controller only reads `@Headers('x-request-id')` and sets no response header.** | Attributing the response header to the gateway hands the implementer a contract the gateway never fulfils; the proxy is the only component that can guarantee the echo. | Keeping "gateway response value passes back" (rejected: false of the tree); generating the response id independently of the forwarded value (rejected: the echo is the correlation contract). |
| 2026-11-06 | **Settled C14 (nits, same commit): two wording corrections.** (a) Background "four backend-absent codes" → three codes (`upstream_unavailable`, `gateway_unreachable`, `upstream_error`) plus statuses 502/503, verified in `api.ts:32-40` (three `this.code ===` comparisons plus two status checks). (b) Implementation details §1's "parent AC5 pins agreement" → the 16-count is pinned in the parent's Verification, and parent AC5 is the child-closed bar (`grep -c 'Status:\\*\\* done'` on this ticket in [TKT-293](TKT-293-provider-journey-transport.md)). Verified by execution 2026-11-06.** | Both wordings were false of the tree and would misdirect the implementer and the next review lane. | Leaving either wording with only this row as correction (rejected: the prose blocks are what a reader executes from, so the blocks themselves must carry the corrected facts). |
| 2026-11-06 | **PASS 4 PROMOTION VERDICT — technical ACCEPT B+; lifecycle HOLD B1/B2. Fix set C15 below discharges the pass-4 findings in one commit.** | The technical lane accepted with no technical blockers at grade B+, while the lifecycle lane held on B1, the compound AC2a (method/body + idempotency in one box), and B2, pre-existing and noted but not required for this HOLD fix. B1 alone sustains the HOLD, so the ticket is not promotable until this fix set lands and a fresh pass returns ACCEPT. | Promoting without the mechanical fix set (rejected: dispatching on a compound AC repeats the earlier HOLD failure); recording the verdict only in cache (rejected: verdicts must land in the decision log). |
| 2026-11-06 | **Settled C15 (pass-4 B1, compound AC2a; settled, do not relitigate): AC2a keeps method/body only, with its existing `TestProxyForwardsMethodAndBody` grep plus the AC1b jest cross-ref; new AC2b is idempotency, whose bar greps `TestProxyForwardsIdempotencyKey` ≥ 1 in `apps/web/src/app/api/provider-journey/[...path]/route.spec.ts`; the downstream boxes are renumbered from current AC2b-AC2e to AC2c-AC2f; the §3 test list already names `TestProxyForwardsIdempotencyKey` directly after `TestProxyForwardsMethodAndBody`, matching the new AC order, and stays as-is. AC1b is left as-is: B2 is noted pre-existing and is not required for this HOLD fix, keeping the diff narrow. Verified 2026-11-06 by executing the new bar command and `node scripts/gate-doc-integrity.mjs`.** | A compound AC2a passes when only one branch holds; idempotency gets its own single-outcome box so the method/body and header-forwarding assertions are independently checkable. | Keeping compound AC2a (rejected: the PASS 4 HOLD finding); splitting AC1b's no-cookie 401 leg into its own lettered box (rejected: pre-settled — B2 is pre-existing and B1 alone sustains the HOLD, so the AC1b split is not required and would widen the diff). |
| 2026-11-06 | **PASS 5 PROMOTION VERDICT — technical ACCEPT (B+); lifecycle ACCEPT; no blockers. Promotion loop complete in 5 passes; Status `open` stands; next step is frontend-dev implementation. No new fix set is required.** | Both lanes accept: the pass-4 C15 split discharged the last HOLD finding and neither lane raised a blocker, so the ticket is dispatchable as written. | Recording the verdict only in cache (rejected: verdicts must land in the decision log); opening a further pass (rejected: double ACCEPT closes the loop). |

## Acceptance criteria

- [ ] **AC1a — the proxy route file exists.** Bar: `test -f 'apps/web/src/app/api/provider-journey/[...path]/route.ts'` → exit 0.
- [ ] **AC1b — the proxy attaches the bearer from the cookie.** Bar: `grep -c 'TestProxyAttachesBearerFromCookie' 'apps/web/src/app/api/provider-journey/[...path]/route.spec.ts'` → output ≥ 1; `grep -c 'TestProxyNoCookieIs401' 'apps/web/src/app/api/provider-journey/[...path]/route.spec.ts'` → output ≥ 1; `npx nx run @csprng/web:test -- --testPathPatterns='api/provider-journey'` → exit 0.
- [ ] **AC2a — the proxy forwards method and body.** Bar: `grep -c 'TestProxyForwardsMethodAndBody' 'apps/web/src/app/api/provider-journey/[...path]/route.spec.ts'` → output ≥ 1; the AC1b jest run is green.
- [ ] **AC2b — the proxy forwards the idempotency key.** Bar: `grep -c 'TestProxyForwardsIdempotencyKey' 'apps/web/src/app/api/provider-journey/[...path]/route.spec.ts'` → output ≥ 1.
- [ ] **AC2c — the proxy forwards the request-id.** Bar: `grep -c 'TestProxyForwardsRequestId' 'apps/web/src/app/api/provider-journey/[...path]/route.spec.ts'` → output ≥ 1; the AC1b jest run is green.
- [ ] **AC2d — the proxy exports all five handlers.** Bar: `grep -c "export async function GET\|export async function POST\|export async function PUT\|export async function PATCH\|export async function DELETE" 'apps/web/src/app/api/provider-journey/[...path]/route.ts'` → output ≥ 5.
- [ ] **AC2e — the proxy unwraps the gateway payload per route.** Bar: `grep -c 'TestProxyUnwrapsSettings\|TestProxyUnwrapsBlock\|TestProxyUnwrapsOverride' 'apps/web/src/app/api/provider-journey/[...path]/route.spec.ts'` → output ≥ 3; the AC1b jest run is green.
- [ ] **AC2f — deferred paths return 404 without forwarding.** Bar: `grep -c 'TestProxyDeferredPathIs404WithoutForwarding' 'apps/web/src/app/api/provider-journey/[...path]/route.spec.ts'` → output ≥ 1; the AC1b jest run is green.
- [ ] **AC3a — the client uses the same-origin proxy.** Bar: `grep -c 'TestClientUsesSameOriginProxy' 'apps/web/src/lib/provider-journey/api.spec.ts'` → output ≥ 1; `npx nx run @csprng/web:test -- --testPathPatterns='lib/provider-journey'` → exit 0.
- [ ] **AC3b — the client sends a per-call x-request-id header.** Bar: `grep -c 'x-request-id' apps/web/src/lib/provider-journey/api.ts` → output ≥ 1.
- [ ] **AC4 — six deferred contracts are marked `NOT_YET_SERVED`, one per method, each naming its blocker ticket.** Bar: `grep -c 'NOT_YET_SERVED.*TKT-' apps/web/src/lib/provider-journey/api.ts` → output ≥ 6.
- [ ] **AC5 — the client carries exactly 16 contracts.** Bar: `grep -c "return request<\|return await request<" apps/web/src/lib/provider-journey/api.ts` → output `16`; `grep -c 'TestClientHasSixteenContracts' 'apps/web/src/lib/provider-journey/api.spec.ts'` → output ≥ 1; the AC3a jest run is green.
- [ ] **AC6a — static analysis is green.** Bar: `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0.
- [ ] **AC6b — the doc-integrity gate is green.** Bar: `node scripts/gate-doc-integrity.mjs` → exit 0.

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
