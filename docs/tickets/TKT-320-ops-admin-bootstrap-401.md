<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Ops AdminAuthMiddleware bootstrap exempt missing — valid bootstrap credential 401s on `POST /v1/tenants`

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, security, frontend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** backend-doc (author/cutter); (pending) implementer; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`

## Goal

A caller holding a valid bootstrap credential minted at registration completion can drive the ops tenant-journey routes (`POST /v1/tenants` and its own-row follow-ons) without an admin session cookie, and the admin client actually stores that credential — so the ops admin bootstrap journey stops returning 401 at the edge before Core ever sees the bearer token.

## Background / context

Investigated 2026-11-06 (evidence below is current-tree, verified at cut time):

- `apps/ops/AdminEdge/AdminEdgeMiddleware.cs:52-94` — `AdminAuthMiddleware.InvokeAsync` only bypasses gRPC requests and `AdminEdgeEndpoints.IsPublicPath(...)`; every other request requires a session cookie (`:67-72`) and rejects with 401 `unauthenticated` when it is absent or unknown. It never inspects an `Authorization: Bearer` bootstrap credential.
- `apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs:167-171` — `IsPublicPath` covers only platform health (`/healthz`, `/readyz`, `/metrics`), `/auth/login`, the invite-entry prefix, and `/v1/slugs/`. No tenant-journey route is public, and no bootstrap route is exempt.
- `apps/gateway/src/auth/auth.middleware.ts:41-57` — the gateway already solved this exact problem: `isBootstrapWizardRoute(method, path)` accepts a bootstrap credential on the 8 wizard / tenant-journey own-row routes (`POST /api/v1/tenants`, `PATCH /api/v1/tenants/:slug`, `POST …/complete`, `POST …/retry`, `POST …/invitations`, `GET /api/v1/tenants/:slug`, `GET …/status`, `GET …/invitations`). The ops edge has no equivalent.
- `apps/core/internal/authz/bootstrap.go:411-507` — Core is the sole verifier: `ValidateBootstrapCredential` enforces signature (`kid` dispatch, RS256/HS256), purpose `tenant-bootstrap`, bootstrap audience, issuer, subject UUID, `jti`, and expiry, plus registry revocation/binding when a registry is wired. The ops edge must pass the bearer through; it must not re-verify.
- `apps/ops/Tests/TenantJourneyContract.cs:446-455` — `Unauthenticated_Returns401` pins the current default-deny behaviour: `GET /v1/tenants/acme` with no session returns 401. That test stays correct for session-less, credential-less callers; it does not cover a bootstrap bearer.
- Catalogue read: `apps/admin/src/app/onboarding/organization/page.tsx:111-116` fetches `/v1/policy/catalogue` during onboarding — the same 401 (see Reproduction).
- Client storage: `apps/admin/src/lib/tenant-journey/bootstrap-credential.ts:37` exports `setBootstrapCredential`, and the admin onboarding pages already READ via `getBootstrapCredential()` (`organization/page.tsx:206`, `complete/page.tsx:109,185,210`, `team/page.tsx:89,124`, `billing/page.tsx:85,111`), but nothing in `apps/admin/src` ever CALLS `setBootstrapCredential` — the definition is the only match. The web surface does wire it: `apps/web/src/app/auth/register/page.tsx:99-101` calls `setBootstrapCredential(enrollFinish.bootstrap_credential)` on enroll-finish success. The gateway enroll-finish response carries the field (`apps/gateway/src/auth/auth.controller.ts:181`, `bootstrap_credential: out.credential.toString('base64url')`).
- Related landed work (consumed, not rebuilt): TKT-309 (admin `mint-bootstrap` CLI), TKT-310 (gateway acceptance of bootstrap-minted RS256 JWTs on wizard/tenant-journey routes), TKT-080 (bootstrap mint).

This ticket touches no schema, models, or migrations — `docs/architecture/migration-policy.md` is read and out of scope (§0: no diff under `apps/core/internal/models/`, `apps/core/migrations/`, or tenant-schema DDL).

## Scope

- In scope:
  - **Item 1 — port the gateway bootstrap exempt to the ops edge.** In `apps/ops/AdminEdge/`, add a bootstrap-journey predicate equivalent to the gateway's `isBootstrapWizardRoute` (`apps/gateway/src/auth/auth.middleware.ts:41-57`), matched against the ops path form (`/v1/tenants…`, no `/api` prefix, per `apps/ops/Tests/TenantJourneyContract.cs`). When the method+path matches AND an `Authorization: Bearer` header is present, `AdminAuthMiddleware` passes the request through WITHOUT a session cookie, forwarding the bearer untouched downstream (Core verifies). The route set is exactly the gateway 8 (`POST /v1/tenants`; `PATCH /v1/tenants/:slug`; `POST …/complete`; `POST …/retry`; `POST …/invitations`; `GET /v1/tenants/:slug`; `GET …/status`; `GET …/invitations`) plus `GET /v1/policy/catalogue` (the onboarding organisation page's pre-read, `organization/page.tsx:116`). The same predicate is honoured by `AdminCsrfMiddleware` (state-changing methods): a bootstrap-journey request must not be stopped by the session-bound CSRF check for want of a session — otherwise the exempted `POST`/`PATCH` still fails before reaching Core.
  - **Item 2 — wire `setBootstrapCredential` in the admin client.** In `apps/admin/src`, call the existing `setBootstrapCredential` (from `@/lib/tenant-journey/bootstrap-credential`) at the point the admin registration/enroll flow receives `bootstrap_credential` in its response, mirroring `apps/web/src/app/auth/register/page.tsx:99-101` (guarded, best-effort: registration success never depends on staging). If the admin accept/enroll response type does not yet surface `bootstrap_credential` (today `AcceptResult` in `apps/admin/src/lib/admin-accept/api.ts:45-47` carries only `tenant_slug`), extend that surface so the credential reaches the call site — that surfacing is part of this item.
- Out of scope / non-goals:
  - Re-verifying, parsing, or trusting the bootstrap token at the ops edge — Core `ValidateBootstrapCredential` (`bootstrap.go:411-507`) is the only verifier. The edge exempts and forwards; it does not authenticate.
  - Minting or rotating bootstrap credentials (TKT-309/TKT-080 own that), gateway route behaviour (TKT-310, landed), Core validation semantics, session-cookie issuance, invite-accept flow changes beyond surfacing `bootstrap_credential`, and any schema/migration work (none).
  - Broadening the exempt set beyond the 9 routes above, or making any journey route public without a bearer.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. Mint a bootstrap credential for a b1 admin/founder (TKT-309 `mint-bootstrap`, or complete registration and take `bootstrap_credential` from enroll-finish).
2. From the admin/ops surface (no admin session cookie — the bootstrap caller by definition has none yet), send `POST /v1/tenants` with `Authorization: Bearer <bootstrap_credential>`.
3. Observe the response at the ops edge.

**Expected:** the request passes the edge and reaches Core, which validates the credential (`ValidateBootstrapCredential`) and creates the `wizard_in_progress` tenant row (201, or the documented downstream status).
**Actual:** 401 `{"error":"unauthenticated"}` from `AdminAuthMiddleware` (`AdminEdgeMiddleware.cs:68-72`) — the session-cookie check rejects before any bootstrap logic runs. Same 401 on every other journey route and on `GET /v1/policy/catalogue`.
**Reproduces on:** current tree at cut time (2026-11-06), verified by reading `AdminEdgeMiddleware.cs:52-94` + `AdminEdgeApplicationBuilderExtensions.cs:167-171` against the gateway predicate at `auth.middleware.ts:41-57`; pinned behaviourally by `TenantJourneyContract.cs:446-455` (`Unauthenticated_Returns401`).

**The fix** — the two in-scope items above (edge exempt + forward in `apps/ops/AdminEdge/`; `setBootstrapCredential` call in `apps/admin/src`). This is an auth-path fix: it takes the FULL QA-stage code review regardless of line count (house-rules "Bugfix tickets" risk escalation — authentication/authorization).

## Implementation details

- Edge predicate placement: alongside `AdminEdgeEndpoints.IsPublicPath` in `apps/ops/AdminEdge/AdminEdgeApplicationBuilderExtensions.cs` (or a sibling in the same namespace), taking `(method, path)` — method matters: `POST /v1/tenants` is exempt, an arbitrary method on the same path is not. Path matching follows the gateway's shapes exactly, minus the `/api` prefix: exact `/v1/tenants` for create; `^/v1/tenants/[^/]+$` for PATCH/GET; `^/v1/tenants/[^/]+/(complete|retry|invitations)$` for POST; `^/v1/tenants/[^/]+/(status|invitations)$` for GET; exact `/v1/policy/catalogue` for GET.
- `AdminAuthMiddleware.InvokeAsync` (`AdminEdgeMiddleware.cs:52-94`): the new exemption is checked only when the request carries an `Authorization: Bearer …` header; a matching route WITHOUT a bearer falls through to the existing session-cookie check (no behaviour change for anonymous callers, no enumeration oracle — the failure is the same generic 401 as today).
- `AdminCsrfMiddleware` (`AdminEdgeMiddleware.cs:114-180`): bootstrap-journey requests (same predicate) skip the state-changing CSRF check, exactly as gRPC/health requests skip it today (`:129-133`). Safe-method CSRF-cookie issuance is unchanged.
- Bearer handling: forward the `Authorization` header verbatim; the edge never logs it, never parses it, never stores it. Core remains the single verifier — the boundary is: **this ticket owns edge pass-through; Core owns credential validity** (signature, purpose, audience, expiry, revocation, tenant binding all stay in `bootstrap.go`).
- Admin client: the call site imports `setBootstrapCredential` from `@/lib/tenant-journey/bootstrap-credential` (the admin copy already exists at `apps/admin/src/lib/tenant-journey/bootstrap-credential.ts:37`) and calls it with the response's `bootstrap_credential`, guarded on non-empty (the helper already no-ops on empty). It sits BEFORE the onboarding wizard reads via `getBootstrapCredential()` (`organization/page.tsx:206` etc.), in the same best-effort try/catch posture as `apps/web/src/app/auth/register/page.tsx:98-111` — a staging failure must not fail registration.
- Tests: xunit tests in `apps/ops/Tests/` (follow the `TenantJourneyContract.cs` `CreateEdgeClient`/`CreateRequest` harness at `:108-111`) covering the exempted routes with a bearer and no session cookie, plus the still-401 non-bearer case; a jest spec in `apps/admin/src` asserting the credential lands in `sessionStorage` on the enroll-finish/accept success path.

## Plan

1. Add the bootstrap-journey predicate in `apps/ops/AdminEdge/` (method+path, `/v1/…` form, 9 routes per Implementation details) and wire it into `AdminAuthMiddleware` (bearer-gated passthrough) and `AdminCsrfMiddleware` (skip state-changing check on the same predicate).
2. Add/extend xunit tests in `apps/ops/Tests/` for the exempted route set, the catalogue read, and the unchanged 401 for non-bearer callers.
3. Wire `setBootstrapCredential` in `apps/admin/src` (surfacing `bootstrap_credential` through `AcceptResult`/the enroll-finish response if not already present) and add the jest spec.
4. Run the scoped suites (`dotnet test` for ops, jest for admin) and `go vet` is N/A (no Go touched — state this in Audit rather than running an unrelated suite); record evidence in `## Verification`.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`dotnet test Tests/CsPrng.Ops.Tests.csproj -c Release`, `cd apps/admin && npx jest <touched spec>`), run static analysis for the touched paths (`dotnet build` with `TreatWarningsAsErrors` on — the csproj already enforces it), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. Full review is mandatory: auth-path fix, line count irrelevant.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Priority P1 (live-path correctness defect: committed code returns the wrong status, 401, to a real caller on a committed path) | The admin/ops bootstrap journey is a live, committed path and it returns 401 for every bootstrap caller today — the wrong status for a caller that exists. README band P1 covers exactly this shape. | P0 rejected: no data exposure, destruction, or unmitigated cross-tenant access — the defect denies, it does not leak. P2 rejected: nothing is lost, corrupted, or double-applied; the tenant is simply never created. |
| 2026-11-06 | Ops edge exempts + forwards; Core stays the sole verifier of the bootstrap credential | `ValidateBootstrapCredential` (`bootstrap.go:411-507`) already implements the full profile (signature via kid dispatch, purpose, audience, issuer, subject, jti, expiry, revocation). Duplicating verification at the edge would create two verifiers to drift apart — the exact failure this ticket is porting away from. | Edge-side verification rejected: second verifier, key material at the edge, and no new security property over Core's check. Making the routes public (no bearer required) rejected: it would open tenant creation to anonymous callers. |
| 2026-11-06 | Exempt set = gateway's 8 journey routes (path form adjusted to `/v1/…`) + `GET /v1/policy/catalogue` | Parity with the gateway predicate (`auth.middleware.ts:41-57`) is what "port" means — the ops journey serves the same own-row set. The catalogue read is included because the admin onboarding organisation page fetches it pre-create (`organization/page.tsx:116`) and the brief's investigation confirms the same 401 there; without it the journey still breaks one step earlier. | Gateway's 8 only, catalogue excluded, rejected: the organisation step would still 401 before `POST /v1/tenants` is ever reached. |
| 2026-11-06 | Exemption is bearer-gated: matching route + no `Authorization: Bearer` falls through to the session check | Keeps anonymous behaviour byte-identical (same generic 401, no route-enumeration oracle), matching the gateway's "no distinct denial" posture (`auth.middleware.ts:37-39`). | Unconditional public-path exemption rejected: it would make tenant creation anonymous until Core — Core does deny, but the edge would stop being default-deny for those routes and `Unauthenticated_Returns401`'s contract would silently change. |
| 2026-11-06 | `AdminCsrfMiddleware` honours the same predicate for state-changing methods | Exempting auth but not CSRF leaves `POST`/`PATCH` stopped at `AdminEdgeMiddleware.cs:155-159` (400 `csrf-validation-failed`) for a session-less bootstrap caller — the fix would not fix the reproduction. | Auth-only exemption rejected: it fixes `GET` and leaves the reported `POST /v1/tenants` broken. |
| 2026-11-06 | Admin wiring mirrors the web register call site; `bootstrap_credential` surfacing through `AcceptResult` is in scope if missing | `apps/web/src/app/auth/register/page.tsx:99-101` is the proven pattern (guarded, best-effort, before any wizard read). The admin copy of the helper exists but has zero callers, and `AcceptResult` (`admin-accept/api.ts:45-47`) today carries only `tenant_slug` — the credential cannot be stored until it reaches the call site. | Inventing a new storage scheme rejected: `bootstrap-credential.ts` already defines the discipline (sessionStorage, verbatim bearer, never logged). |

## Acceptance criteria

- [ ] AC1 — `POST /v1/tenants` with an `Authorization: Bearer` header and no session cookie does NOT return 401 from `AdminAuthMiddleware`. Pass bar: `cd apps/ops && dotnet test Tests/CsPrng.Ops.Tests.csproj -c Release --filter "FullyQualifiedName~Bootstrap"` exits 0, and the new test asserting the downstream (non-401) status for this request is among the passing tests.
- [ ] AC2 — Each of the remaining 7 gateway-equivalent journey routes (`PATCH /v1/tenants/:slug`, `POST /v1/tenants/:slug/complete`, `POST /v1/tenants/:slug/retry`, `POST /v1/tenants/:slug/invitations`, `GET /v1/tenants/:slug`, `GET /v1/tenants/:slug/status`, `GET /v1/tenants/:slug/invitations`) with an `Authorization: Bearer` header and no session cookie does NOT return 401 from the edge. Pass bar: same `dotnet test … --filter "FullyQualifiedName~Bootstrap"` run exits 0 with a passing case per route (parametrised or explicit).
- [ ] AC3 — `GET /v1/policy/catalogue` with an `Authorization: Bearer` header and no session cookie does NOT return 401 from the edge. Pass bar: same filtered `dotnet test` run exits 0 with the catalogue case passing.
- [ ] AC4 — A journey-route request with NO `Authorization: Bearer` header and no session cookie still returns 401 (default-deny preserved, no new public surface). Pass bar: the existing `Unauthenticated_Returns401` test plus the full `dotnet test Tests/CsPrng.Ops.Tests.csproj -c Release` run exit 0.
- [ ] AC5 — A state-changing bootstrap-journey request (`POST /v1/tenants`) with a bearer and no session is not stopped by the CSRF middleware (no 400 `csrf-validation-failed` at the edge). Pass bar: same filtered `dotnet test` run exits 0 with a passing case asserting the response is not the CSRF 400.
- [ ] AC6 — The admin client stores the registration bootstrap credential: a call site outside `apps/admin/src/lib/tenant-journey/bootstrap-credential.ts` invokes `setBootstrapCredential`, and the value is readable via `getBootstrapCredential()` after the enroll-finish/accept success path. Pass bar: `grep -rn "setBootstrapCredential" apps/admin/src --include="*.ts" --include="*.tsx" | grep -v "bootstrap-credential.ts"` returns at least one call site, AND `cd apps/admin && npx jest src/lib/admin-accept/api.spec.ts` (or the spec covering the touched call site) exits 0 with the new case asserting `sessionStorage` holds the credential.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
cd apps/ops && dotnet test Tests/CsPrng.Ops.Tests.csproj -c Release  → <exit 0 + summary>
cd apps/admin && npx jest <touched spec>                              → <exit 0 + summary>
grep -rn "setBootstrapCredential" apps/admin/src --include="*.ts" --include="*.tsx" | grep -v "bootstrap-credential.ts"  → <call site(s)>
```

No Go code is touched by this ticket, so `go vet ./...` is not applicable; the C# build (`TreatWarningsAsErrors=true` in `CsPrng.Ops.Tests.csproj`) and the jest run are the static/test gates for the touched paths.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| | | | |

## Files touched (TKT-320)

New tickets carry this section from the outset; it is filled as work lands (append-only, with commit SHAs).

| Date | File | Change | Commit |
| ---- | ---- | ------ | ------ |
| 2026-11-06 | `docs/tickets/TKT-320-ops-admin-bootstrap-401.md` | Ticket cut (draft): goal, reproduction, impl details, mechanical ACs, decision log | Refs: TKT-320 (cut commit — SHA recorded at close/audit time) |

## Risks / open questions

- **Bearer-gated exemption vs CSRF cookie issuance:** safe-method requests still get a CSRF cookie issued (`AdminEdgeMiddleware.cs:169-177`, session-less branch). If a later session-cookie flow in the same browser tab reuses that cookie under the session-bound check, the pre-auth cookie is overwritten with the session token (`:170-173`) — believed safe, but the QA review should confirm no fixation path opens.
- **Catalogue route ownership:** `GET /v1/policy/catalogue` is treated as a journey pre-read here. If a later ticket moves catalogue reads behind session auth, that ticket must re-decide this exemption — it is recorded in the Decision log so the handoff is explicit.
- **Admin enroll surface:** whether the admin accept/enroll response already carries `bootstrap_credential` server-side (gateway `auth.controller.ts:181` shape) versus only through the web surface is for the implementer to confirm at the call site; the ticket scopes the client surfacing either way.
