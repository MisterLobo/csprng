<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-352c — Admin client contract — Idempotency-Key, outbound request-id, bearer quarantine, D13 splice

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend, security
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); (pending) frontend-dev (implementer); (pending) frontend-testing (testing); (pending) frontend-qa (QA); (pending) frontend-lead (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-352](TKT-352-tenant-admin-enforcement-carrier-build.md).
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) (`accepted` 2026-11-12; D13, D5, D6).
- **Linked child:** TKT-352a (the enroll-relay route this child points its splice at).

## Goal

The admin app never reaches the gateway; the tenant-admin client hits `apps/ops` exclusively — same-origin (`/v1/*`). Every state-changing request carries `Idempotency-Key` + outbound `x-request-id` — any explicit caller value or a freshly-minted one. The shared `bearer` `RequestOption` is unreachable from the tenant-admin call sites: the ADR's negative test — `tenant-admin-calls-never-send-authorization` — is attached to the jest suite. `getTenant`-class reads on a compromised state get the documented recovery affordance, not a dead-end; the D13 splice (`admin-accept` enrollChallenge → ops `/v1/invitations/{token}/enroll/start`) replaces the deleted `/api/v1/auth/enroll` rewrite.

## Background / context

ADR-041 pins (Context and D5/D6): at HEAD `api.ts` mints `Idempotency-Key` on POST only; PATCH/DELETE carry none; no outbound `x-request-id` exists; the shared `bearer` `RequestOption` is quarantined only by convention. The D13 amendment deleted the gateway rewrite at `next.config.js`; the enrollChallenge path exists but the admin-only caller (`accept/invite/page.tsx`) still targets it with a `gatewayBase() === ''` that is irrelevant to the wire shape. `admin-accept/api.spec.ts` still mocks calls against the old gateway shape; the Enforcement surfaces bullet wants `admin-surface-never-calls-gateway` (four assertions) tested mechanically.

TKT-351 (interim page) stays put — untouched by this ticket — and upgrades to live status the moment landing runs.

## Scope

- In scope:
  - `apps/admin/src/lib/tenant-journey/api.ts`:
    - Extend client-call semantics: `idempotencyKey` auto-mint for `method === 'POST'|'PUT'|'PATCH'|'DELETE'` when caller supplies none (`newIdempotencyKey` stays module-private helper reused; the existing `POST` branch's expected-key shape unchanged).
    - Add `request` at export level *only when you need it for the negative tests* — pin: no new API surface; instead the jest tests inspect captured headers per invocation name.
    - Mint `x-request-id` with the same helpers (uuid) on EVERY call (read and write); caller-supplied value wins when present (traceable ids); otherwise fresh uuid.
    - `credentials: 'same-origin'` — unchanged. All paths stay relative (`''` base) — every URL is joined-origin-relative.
  - `apps/admin/src/lib/bootstrap-tenant-journey/*` — new in-place folder, the **only** bearer-carrying surface:
    - Move: the wizard-family functions (`createTenant`, `completeTenant`, `retryTenant` — the `/onboarding/*` call sites are the only bearers); re-export with identical signatures from `apps/admin/src/lib/bootstrap-tenant-journey/api.ts`; the old module re-exports for back-compat so existing imports keep compiling — the quarantine is tested at the import boundary, not the file contents.
    - `bearer` consumes only here. The tenant-journey surface loses the `bearer` key entirely.
  - `apps/admin/src/app/onboarding/**` — one-line import splices to the new `bootstrap-tenant-journey/api` path (`git grep -l "from '@/lib/tenant-journey/api'" src/app/onboarding`); nothing else moves.
  - `apps/admin/src/lib/session-error.ts` — unchanged; `handleTenantJourneyError` is the caller-side recovery seam; the 401 affordance pinned in the ADR covers all seven pages today. This child only re-pins the affordance to the same helper for the tenant-admin leg.
  - `apps/admin/src/lib/admin-accept/api.ts` — `enrollChallenge(sub, registrationRequest, signal?)`: inline the token argument threading (`enrollChallenge(sub, registrationRequest, token, signal?)`); URL flips to the ops-relay `/v1/invitations/{token}/enroll/start`; body unchanged (`{sub, registration_request}`). All callers updated (`accept/invite/page.tsx` call site). CSRF echo: attach `X-CSRF-Token: <csprng.tenant.csrf value>` exactly as `attachCsrfToken` does — the accept POST already evidences it works; the missing token cases there collapse to the one generic denial.
  - `apps/admin/next.config.js` — the rewrite `/api/v1/auth/enroll` → `gatewayRewriteTarget` is deleted; the `gatewayRewriteTarget` constant and comment block go with it; `.env`'s `NEXT_PUBLIC_GATEWAY_URL` entry is deleted; the rewriter emits the **single** `/v1/:path*` rewrite (OPS_URL = `NEXT_PUBLIC_OPS_URL`) and the `gatewayRewriteTarget` variable is gone. The comment block describing the admin-edge discipline replaces the ceremony text.
  - Specs rewritten for: `src/lib/admin-accept/api.spec.ts` enroll-challenge suite (against ops relay; jest.mock fetch; assert URL shape unchanged field-by-field; assert body identity; verify `Idempotency-Key` is auto-minted on the enroll POST? — no: the relay is anonymous/dispatch-authorized — no `Idempotency-Key` — but `x-request-id` is present).
    - `src/app/settings/tenant/page.spec.tsx` — unchanged where possible (tenant settings resolution unchanged; the settings-page side tests only the affordance hook, which does not exist here).
  - Negative tests per ADR-041's Enforcement surfaces bullet:
    - `tenant-admin-calls-never-send-authorization` — the jest suite asserts: iterating over all exported functions from `tenant-journey/api.ts` AND mapping each through the fetch-spy yields headers containing no `Authorization`/`Bearer`/`getBootstrapCredential`; the new `bootstrap-tenant-journey/api.ts` family is only asserted to *contain* them (pin for symmetry).
    - `admin-surface-never-calls-gateway` (four sub-asserts): (i) all fetch inputs under `src/**` resolve to a relative path (start-of-string `/`) or the page origin; (ii) no occurrence of the tokens `NEXT_PUBLIC_GATEWAY_URL`, `gatewayBase`, `gatewayHostname`, or `/api/v1/auth/enroll` anywhere under `src/**` or `next.config.js` (`.next/` and `node_modules/` excluded; `.env*` literally asserts empty); (iii) `next.config.js` exports exactly one rewrite entry and it matches `/v1/:path*` only; (iv) the accept page with a failing relay (fetch mocked 503 / network error / non-JSON body) renders the one generic denial, no retry-without-token — exercised once per failure mode.
  - `tenant-admin-retries-reuse-idempotency-key` — the retry case at `patchTenant`: two invocations across retries of one intent reuse the same `idempotencyKey` (existing `TenantJourneyApiBehavior` test fixture reused).
  - Exemption inventory recorded in `## Decision log` — see below.
- Out of scope / non-goals:
  - `apps/ops`, `apps/core` — the sibling children.
  - Any new page, redirect, or mutation surface.
  - Renaming any env var used elsewhere in the app.
  - Payment/organization wizard cleanup (`/onboarding/*` in `apps/admin/src/app/onboarding` stays as-is except the import splice — the bootstrap-quarantined personal-credential flow for the B1 wizard stays functional).

## Reproduction

At HEAD — `admin-surface-never-calls-gateway` fails at assert (ii) (the string `NEXT_PUBLIC_GATEWAY_URL` appears in `apps/admin/.env:3` and in the removed-rewrite comment block; the enrollChallenge fetch to `localhost:3001/api/v1/auth/enroll` crosses the same `NEXT_PUBLIC_*` namespace); `tenant-admin-calls-never-send-authorization` does not exist; PATCH carries no `Idempotency-Key`; `x-request-id` absent everywhere.

## Acceptance criteria

- [ ] AC1 — `grep -rn -E "NEXT_PUBLIC_GATEWAY_URL|gatewayBase|gatewayHostname|/api/v1/auth/enroll" apps/admin/src apps/admin/next.config.js apps/admin/.env 2>/dev/null` prints nothing. Pass bar: exit 0, zero output lines.
- [ ] AC2 — PATCH auto-mints `Idempotency-Key` when caller supplies none. Pass bar: jest case in `api.spec.ts` (`PatchAutoMintsIdempotencyKey`) green.
- [ ] AC3 — `PUT` and `DELETE` paths receive the same auto-mint. Pass bar: two jest cases green.
- [ ] AC4 — Every exported call from `lib/tenant-journey/api.ts` is exercised through the fetch spy and carries `x-request-id` (present, non-empty, UUIDv4-shaped), caller-supplied value wins when provided. Pass bar: three jest cases (GET, PATCH, POST) green.
- [ ] AC5 — `tenant-admin-calls-never-send-authorization`: iterating the exports of `lib/tenant-journey/api.ts` with `installFetch()` produces zero calls whose headers carry `Authorization`/`Bearer` or any credential-derived log; the double-negative passes. Pass bar: jest case `TenantJourneyApi_NeverSendsAuthorization` green.
- [ ] AC6 — Accept flow against the ops relay route `POST /v1/invitations/{token}/enroll/start` — with the spec mock returning the shape enroll produces (OPAQUE AES), `enrollChallenge` forwards the start frame verbatim; `x-request-id` present; `X-CSRF-Token` present; the URL is `/v1/invitations/{token}/enroll/start`. Pass bar: jest case `EnrollChallenge_TargetsOpsRelay` green; URL assertion byte-compares the path.
- [ ] AC7 — `tenant-admin-retries-reuse-idempotency-key`: two `patchTenant` runs over the same retry intent carry the same `Idempotency-Key`. Pass bar: jest case green.
- [ ] AC8 — `admin-surface-never-calls-gateway`: asserts (i)–(iv) pass against the current app. Pass bar: a single jest spec covering all four and exiting green.
- [ ] AC9 — Regression: `npx tsc --noEmit` exits 0; `npx eslint apps/admin/src/lib/tenant-journey apps/admin/src/lib/admin-accept apps/admin/src/lib/bootstrap-tenant-journey apps/admin/next.config.js` exits 0; `npx jest` exits 0 with no test renames.
- [ ] AC10 — A compromised read render path (`getTenant(slug)` → 401) renders the recovery affordance, not the generic denial, for the `isUnauthorized` case. Pass bar: jest case pinning `handleTenantJourneyError` with status 401 outcome — outcome type equals `redirect` and pushes `/accept/invite`.

## Implementation details

- The shared template reuses the wizard-dialect ber for the quarantined family only (exports: `createTenant`, `completeTenant`, `retryTenant`); do not rename, do not restructure signatures (back-compat for wizard call sites).
- `Cookies.clear; sessionStorage conjecture`, no — remain storage-by-reference; nothing new enters browser storage except session-identity-cookie lifecycle which is unchanged.
- `x-request-id` mint helper: `typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID() : …` — mirror `newIdempotencyKey()`.
- `tenant-admin-calls-never-send-authorization` impl: a `for (const fn of Object.values(tenantJourneyApi))` table-walk that invokes each with literal-ish/mocked inputs through the spy, collecting `headers` into one map; asserts `Authorization in` / `Bearer in` → zero.
- The quarantine import source list: grep `apps/admin/src/app` for `from '@/lib/tenant-journey/api'` — rewrite each to `@/lib/bootstrap-tenant-journey/api` in `/onboarding/*` only; check no `/settings/*` imports the bootstrap path.
- `TenantJourneyApi.of` idempotency — the existing `RequestOptions` object gains `requestId?` passthrough — caller can set it; else mint.
- `next.config.js`: drop `gatewayRewriteTarget` and its comment block; keep `opsRewriteTarget`; comment rewritten to say the admin edge proxies `/v1/:path*` to ops and never references the gateway.
- Keep the `accept` handler and page shape unchanged for visual/behavioral parity; the splice is invisible to users (the failure path is unchanged).

## Plan

1. Cut; promotion pre-flight (frontend-lead + frontend-qa lanes).
2. Implement; commit atomically (`Refs: TKT-352c`).
3. Promote to done; venue-acceptance evidence from TKT-352.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Exemption inventory: GET carries `x-request-id` but no Idempotency-Key; enroll relay carries no Idempotency-Key but does carry CSRF + x-request-id; `PUT` requires a callsite (IDE requests only at the `/v1/tenants/{slug}` route) | Capability shape decision before cut — the ADR does not require enroll-relay idempotency; unchanged mint-on-POST semantics; directional layering | Mint Idempotency-Key everywhere (rejected: wastes the fence; noise, not safety) |
| 2026-11-12 | Quarantine by move, not by lint | The ADR pins "The client-side rule is reachable by quarantine, not by convention" — a linter would enforce sight, not reachability; a hard move breaks the offender at import time | Shared client minus the option (rejected: call sites spoof, the ADR names quarantine by construction) |
| 2026-11-12 | Enrolled splice: relay route only (client-side; no admin change to the ceremony direction) | D13 is the rule; the accept ceremony posts direct to ops now; the page contract for the failure mode is unchanged | Client holds a gateway-mirror token (rejected: D1 pin, one-ingress rule) |
| 2026-11-12 | `tenant-admin-calls-never-send-authorization` must be in the default jest suite, not a separate/tunable test | Enforcement-surfaces bullet names exactly one negative test by that name for this family | Manual review (rejected: enforcement bullet is a set of tests, not a set of opinions) |

## Files touched

`apps/admin/src/lib/{tenant-journey/api.ts, bootstrap-tenant-journey/api.ts, admin-accept/api.ts, session-error.ts}` , `apps/admin/src/app/{accept/invite/page.tsx, settings/tenant/page.tsx, onboarding/**}` , `apps/admin/next.config.js` , `apps/admin/.env` , `apps/admin/src/lib/admin-accept/api.spec.ts` , `apps/admin/src/lib/tenant-journey/api.spec.ts` , `docs/tickets/TKT-352c-admin-client-contract.md`

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | Promotion pre-flight owed before dispatch; child of TKT-352. |

## Verification

To be filled on landing. Minimum: jest exit 0; `npx tsc --noEmit` exit 0; venue flare run (browser Network log showing ops-only egress paths) filed in `## Audit`.
