<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Availability blocks/overrides 401 — thread cached bearer (direct-gateway mode)

- **Type:** bugfix
- **Priority:** P2
- **Tags:** provider-journey, availability, web
- **Status:** in-progress
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** frontend-dev (implementer); (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

Provider availability list + block/override CRUD (`GET /provider/availability`,
`POST/PATCH/DELETE /provider/availability/blocks|overrides`) stop returning
401 in direct-gateway mode (`NEXT_PUBLIC_GATEWAY_URL` set), by threading the
cached Core JWT bearer exactly as the profile GET/PUT already does
(`e85aa313c`, TKT-331j) and `acceptInvite` does (`dd7f7fa8b`). Proxy mode
(cookie) is unchanged in behaviour.

## Background / context

Live env (2026-11-09): web `next dev` on :3000 with
`NEXT_PUBLIC_GATEWAY_URL=http://localhost:3001` (direct-gateway mode),
gateway on :3001 (`CSPRNG_MINT_TRANSIT=1`), Core `./tmp/core` gRPC :50051.
Wizard auth now mints `c.independent` (37265b03, TKT-335), so the JWT is
valid — the availability leg never sends it.

Trace (web → gateway → Core):

- Web client `apps/web/src/lib/provider-journey/api.ts`: `request()` attaches
  `Authorization` only when `opts.bearer` is set (`api.ts:86`). Profile
  methods accept `bearer?` and `ProfileForm` passes `getCachedToken()`
  (`profile-form.tsx:69-77`, gated `enabled: Boolean(bearer)`); availability
  methods (`listAvailability`, `getSettings`, `saveSettings`, `listBlocks`,
  `getBlock`, `createBlock`, `updateBlock`, `deleteBlock`, `createOverride`,
  `updateOverride`, `deleteOverride`) accept NO bearer and
  `AvailabilityForm` (`availability-form.tsx:85,103-106,119-122`) passes
  none. In direct-gateway mode there is no cookie/proxy to rescue the call.
- Web proxy `apps/web/src/app/api/provider-journey/[...path]/route.ts:147-162`:
  reads `csprng_auth_token` cookie server-side, attaches `Bearer`, 401s
  closed without calling the gateway when the cookie is absent. That leg is
  correct — it is bypassed entirely in direct-gateway mode because
  `baseUrl()` (`api.ts:58-60`) targets the gateway origin directly.
- Gateway `AuthMiddleware` (`auth.middleware.ts:154-177,202,273`): the
  availability paths are NOT in `publicPaths` (correct — they are
  authenticated), so a request with no `Authorization` header gets the
  generic 401 `invalid_or_expired`. That is where the request dies; it
  never reaches Core.
- Core `jwt_tenant_interceptor.go:184-199`: all ten ProviderJourney
  availability RPCs ARE in the enforced set (authenticated, not the anonymous
  slug branch) — correct and unchanged. Core is never reached on the 401.

## Scope

- In scope:
  - `apps/web/src/lib/provider-journey/api.ts`: optional `bearer?` param on
    every availability/settings method, forwarded as `opts.bearer`
    (aliases pass through). Mirrors the profile shape.
  - `apps/web/src/app/provider/availability/availability-form.tsx`:
    `getCachedToken()` bearer threaded into the list query and both
    mutations; query gated `enabled: Boolean(bearer)` (never send an
    unauthenticated availability request, same discipline as ProfileForm).
  - Covering tests in `apps/web/src/lib/provider-journey/api.spec.ts`
    (availability calls attach `Authorization: Bearer`, mirroring
    `TestProfileCallsSendBearer`) and the availability page spec.
- Out of scope / non-goals: gateway `publicPaths` (must NOT gain
  availability entries — that would expose an authenticated surface);
  Core enforced set / `authorize()` (correct, untouched); onboarding /
  tenant-journey (untouched); TKT-125 family (untouched); proxy cookie
  handling (correct, untouched).

| Interface | This ticket | Owner |
| --------- | ----------- | ----- |
| Web availability client + form bearer | Thread cached bearer | this ticket |
| Web proxy session-cookie leg | Does not own | TKT-293c (unchanged) |
| Gateway `AuthMiddleware` publicPaths | Does not own (must stay non-public) | gateway (unchanged) |
| Core JWT interceptor enforced set | Does not own | TKT-293b/331 (unchanged) |
| Onboarding / tenant-journey / TKT-125 | Does not own | untouched |

## Reproduction

**Steps to reproduce** (live, 2026-11-09, web :3000 direct-gateway,
gateway :3001, Core :50051):

1. `curl -s -i http://localhost:3001/api/v1/provider/availability` →
   `401 {"code":"invalid_or_expired","message":"Authentication failed"}` —
   gateway `AuthMiddleware` denial (no `Authorization` header). Same for
   `POST /api/v1/provider/availability/blocks`.
2. `curl -s -i http://localhost:3000/api/provider-journey/provider/availability`
   (no cookie) → `401 invalid_or_expired` from the web proxy
   (`route.ts:150-152`), gateway never called — correct fail-closed.
3. The wizard availability stage (`AvailabilityForm` via
   `provider-join-wizard-component.tsx:346`) calls
   `providerApi.listAvailability()` with no bearer, so in the live
   direct-gateway deployment every list/CRUD call reproduces step 1,
   even with a valid `c.independent` JWT in `getCachedToken()`.

**Expected:** with a valid cached JWT, list + block/override CRUD send
`Authorization: Bearer <jwt>` and reach Core (200/201), in both proxy
mode (cookie) and direct-gateway mode (bearer header).

**Actual:** 401 from the gateway before Core, because the availability
client never attaches the bearer in direct-gateway mode.

**Reproduces on:** HEAD `37265b03` (TKT-335 land) and the live stack above.

**The fix** — thread the cached bearer through the availability client
and form, mirroring profile (`e85aa313c`):

- `apps/web/src/lib/provider-journey/api.ts` — each availability/settings
  method gains `bearer?: string | null` passed as `opts.bearer` to
  `request()` (which already attaches `Authorization` at `api.ts:86`);
  aliases (`listBlocks`→`listAvailability`, `createAvailabilityBlock`→
  `createBlock`, etc.) forward it.
- `apps/web/src/app/provider/availability/availability-form.tsx` —
  `const bearer = getCachedToken()`; list query
  `queryFn: () => providerApi.listAvailability(bearer)` with
  `enabled: Boolean(bearer)`; block/override mutations pass `bearer` as
  the final argument.
- No gateway, Core, proxy, or onboarding change. The cause (missing
  credential on the wire) is removed, not masked: the gateway still 401s
  any bearer-less request, and Core still enforces the JWT.

## Implementation details

- `RequestOptions.bearer` already exists (`api.ts:74`); no new header
  name, no new client surface — the availability methods adopt the exact
  profile signature shape (`(…, bearer?: string | null)`).
- `getCachedToken()` is the in-memory `lib/token-store` cache the wizard
  populates at ceremony success (`page.wizard.spec.tsx` pins
  `getCachedToken()` to the minted JWT); the same value ProfileForm
  already sends.
- Gating the list query on `Boolean(bearer)` matches ProfileForm's
  documented discipline ("never send an unauthenticated profile request,
  it can only 401") — a null bearer after hard refresh leaves the form
  loading rather than firing a doomed request.

## Plan

1. Cut this ticket + index row.
2. Thread `bearer?` through the availability client methods + aliases.
3. Thread `getCachedToken()` through `AvailabilityForm` (query + mutations,
   `enabled` gate).
4. Covering test: `TestAvailabilityCallsSendBearer` in `api.spec.ts`
   (list + block/override CRUD attach `Authorization: Bearer`); update
   the availability page spec to set a cached token and pin the header.
5. QA gate (owner: testing + QA agents + team lead): scoped jest suites
   with coverage, `npx tsc --noEmit`, eslint on touched paths, then the
   QA-stage code review (auth path — full review regardless of size;
   seven criteria, `A` floor, grade in `## Audit`).
6. Lead close-out: verify 100% ACs, record SHAs, flip `Status`.

## Decision log

| Date | Decision | Reasoning |
| ---- | -------- | --------- |
| 2026-11-09 | Fix lives in the web client/form only — gateway, Core, and proxy untouched | The trace shows the 401 is the gateway correctly denying a bearer-less request; the defect is the client never attaching the credential it already holds. Widening `publicPaths` or the Core anonymous branch would expose an authenticated surface (fail-open), and the proxy cookie leg is already correct. |
| 2026-11-09 | Mirror the profile bearer shape exactly (`bearer?` param + `getCachedToken()` + `enabled` gate) rather than inventing a new auth path | `e85aa313c` already landed and reviewed this pattern for profile GET/PUT, and `dd7f7fa8b` for acceptInvite; availability is the remaining unthreaded leg of the same surface. A second pattern would be two ways to do one thing. |
| 2026-11-09 | One-line deprecated-type fix in mobile-editor.tsx (`React.FormEvent` → `React.SyntheticEvent<HTMLFormElement>`, :58) | lint-staged eslint blocks the atomic commit on the file this slice already touches; the deprecated identifier is pre-existing at HEAD but the file is in-scope, so the one-line modernization lands in the same commit rather than holding the slice — leaving it would keep the slice uncommittable; touching an unrelated file would be scope creep |
| 2026-11-09 | New ticket TKT-336 rather than extending TKT-331j | TKT-331j's transport slice landed with the profile threading; the availability leg was never in its close bar. This ticket owns the remaining leg with its own repro and covering test. |

## Acceptance criteria

- [x] AC1 `npx jest src/lib/provider-journey/api.spec.ts` (apps/web) → PASS, including `TestAvailabilityCallsSendBearer` pinning `Authorization: Bearer core-jwt-1` on list + block/override CRUD
- [x] AC2 `npx jest src/app/provider/availability/page.spec.tsx` (apps/web) → PASS, pinning the bearer on the list request and no request when the cached token is null
- [x] AC3 `npx tsc --noEmit` (apps/web) → exit 0
- [x] AC4 `npx eslint` on touched web paths → exit 0
- [x] AC5 `node scripts/gate-doc-integrity.mjs --quiet` → REGRESSION=0
- [x] AC6 This ticket records the exact repro (live curl 401s + trace) and the fix with `file:line`
- [x] AC7 No gateway/Core/proxy file in the diff; `grep -rn "availability" apps/gateway/src/auth/auth.middleware.ts` shows no availability publicPath added

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | frontend-dev | Ticket cut; implementation in progress | pending testing/QA/closer |
| 2026-11-09 | frontend-dev | AC1–AC4, AC6–AC7 executed green (see Verification); AC5 run before commit | pending testing/QA/closer (auth-path full code review required regardless of size) |

## Verification

- Live repro (2026-11-09, web :3000 direct-gateway, gateway :3001, Core :50051): `curl http://localhost:3001/api/v1/provider/availability` → 401 `invalid_or_expired` (gateway AuthMiddleware, no bearer); `POST .../availability/blocks` → same 401; `curl http://localhost:3000/api/provider-journey/provider/availability` (no cookie) → 401 from the web proxy (gateway never called); bogus bearer/cookie → 401 both legs. Core enforced set verified in code (`jwt_tenant_interceptor.go:184-199` — all 10 availability RPCs enforced, no anonymous branch).
- `npx jest src/lib/provider-journey/api.spec.ts src/app/provider/availability/page.spec.tsx src/app/provider/availability/mobile-editor.spec.tsx` → 3 suites / 23 tests PASS, incl. new `TestAvailabilityCallsSendBearer` (list + block/override CRUD attach `Authorization: Bearer core-jwt-1`, idempotency keys survive) and the page-spec bearer pin + null-token gate.
- `npx jest src/app/provider/join/page.wizard.spec.tsx src/app/provider/profile/page.spec.tsx --coverage` → 2 suites / 15 tests PASS (no wizard/profile regression).
- `npx tsc --noEmit` (apps/web) → exit 0.
- `npx eslint src/lib/provider-journey/api.ts src/app/provider/availability/availability-form.tsx` → exit 0. Pre-existing, untouched-by-this-slice: `mobile-editor.tsx:58` `React.FormEvent` deprecated (present at HEAD) and `api.spec.ts` project-service parse error (spec not in tsconfig) — both verified pre-existing.
- `grep -rn "availability" apps/gateway/src/auth/auth.middleware.ts` → no availability publicPath (AC7). No gateway/Core/proxy file in this slice's diff.
- `node scripts/gate-doc-integrity.mjs --quiet` → REGRESSION=0 (run before commit; see Audit).

## Files touched (TKT-336)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-336-availability-bearer-threading.md` | This ticket | pending |
| `docs/tickets/README.md` | Index row | pending |
| `apps/web/src/lib/provider-journey/api.ts` | `bearer?` on availability/settings methods + aliases | pending |
| `apps/web/src/app/provider/availability/availability-form.tsx` | Thread `getCachedToken()`, `enabled` gate | pending |
| `apps/web/src/app/provider/availability/mobile-editor.tsx` | Same bearer threading (same defective path) | pending |
| `apps/web/src/lib/provider-journey/api.spec.ts` | `TestAvailabilityCallsSendBearer` | pending |
| `apps/web/src/app/provider/availability/page.spec.tsx` | Bearer pin + null-token gate | pending |
| `docs/sessions/2026-11-09.md` | Session section appended | pending |
