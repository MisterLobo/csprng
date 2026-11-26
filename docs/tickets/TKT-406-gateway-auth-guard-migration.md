<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Replace global Gateway AuthMiddleware with a Reflector-aware AuthGuard

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, security, dx
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter only); security (pre-flight technical, from the `security` tag); backend-qa (pre-flight lifecycle, from the roster); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-26
- **Linked sessions:** `docs/sessions/2026-11-26.md`

## Goal

`@Public()` on a Gateway route actually exempts that route from authentication, because auth is enforced by a Nest guard that reflects on the selected handler rather than by an Express middleware that runs before routing. Every current auth behavior — verified bearer via Valkey/HS256 fallback, bootstrap-token route scoping, exact public-path exemptions, invitation token-is-credential, webhook raw-body posture, and fail-closed 401 on a missing Redis URL — is preserved byte-for-byte for all other routes.

## Requirements

- **R1 — Guard, not pre-routing middleware.** Auth verification moves from `app.use(authMiddleware.use)` ([`main.ts:68-69`](../../apps/gateway/src/main.ts#L68)) into a Nest `CanActivate` guard registered globally (APP_GUARD or `useGlobalGuards`). The guard reads `SetMetadata('public', true)` from [`auth/decorators.ts:3`](../../apps/gateway/src/auth/decorators.ts#L3) and calls `next`/`return true` for annotated handlers. Supersedes: none
- **R2 — Behavior parity for existing exemptions.** All eleven current `@Public()` routes ([`auth.controller.ts:94,136,209,235,255,318,399,446,473`](../../apps/gateway/src/auth/auth.controller.ts#L94), [`stripe-webhook.controller.ts:59`](../../apps/gateway/src/webhooks/stripe-webhook.controller.ts#L59), [`provider.controller.ts:74`](../../apps/gateway/src/provider/provider.controller.ts#L74)) and the path-based exemptions in [`auth.middleware.ts:154-179`](../../apps/gateway/src/auth/auth.middleware.ts#L154) (auth paths, `/api/v1/providers/join/evidence`, invitation context/decline regexes) remain unauthenticated. Supersedes: none
- **R3 — Bootstrap scoping preserved.** `isBootstrapWizardRoute` ([`auth.middleware.ts:41-57`](../../apps/gateway/src/auth/auth.middleware.ts#L41)) still limits verified bootstrap credentials to the named wizard/own-row GETs and POSTs; a bootstrap token on any other route still gets the generic 401. Supersedes: none
- **R4 — Verification parity.** `verifyBearerViaValkey` (`:59-131`), the HS256 fallback under `JWT_SECRET` (`:251-260`), the missing-Redis-URL fail-closed 401 (`:200-204`), and the generic `invalid_or_expired` body (`:273`) are unchanged. Supersedes: none
- **R5 — No weakening of non-public routes.** A route without `@Public()` and without a surviving path exemption still denies an anonymous request with the same generic 401. Supersedes: none
- **R6 — No Core/proto/schema change.** This is Gateway-only; Core's interceptor exclusions and the provider-public Core RPC are untouched. Supersedes: none

## Background / context

The gateway has `@Public() = SetMetadata('public', true)` but **no guard consumes it** — `grep` finds zero `CanActivate`/`APP_GUARD`/`@UseGuards` in `apps/gateway/src`. Authentication is an Express middleware registered before routing, which the file itself acknowledges cannot read controller metadata ([`auth.middleware.ts:150-151`](../../apps/gateway/src/auth/auth.middleware.ts#L150)); it uses hard-coded path exemptions instead. Consequently `@Public()` is decorative on all its uses, and a new public route requires a parallel middleware edit. The live symptom: `GET /api/v1/providers/<id>/public` is decorated `@Public()` but was 401'd at the middleware, causing the reopened TKT-155g detail-page 502.

This ticket is the architectural fix; TKT-155g must land first with its narrower ruling (keep `@Public()`, add the Core RPC to the excluded interceptor branch) so the detail page works before this migration changes the auth boundary.

## Scope

- In scope: a new Gateway auth guard using `Reflector`, its global registration, removal of the Express auth middleware registration, and migration of the middleware's path exemptions into explicit decorator/allow-list decisions; tests pinned below.
- Out of scope: Core auth/interceptors, JWT/Valkey implementation details beyond preserving them, tenant context middleware, webhook signature logic, Gateway proto regeneration, any UI change.

### Interface boundaries consumed

- `SetMetadata('public', true)` / `Public()` — **owned by the Gateway auth lane;** consumed unchanged, no new decorator vocabulary.
- `verifyBearerViaValkey` and `isBootstrapWizardRoute` — **owned by the Gateway auth lane;** moved/called unchanged, not rewritten.
- `TenantContextMiddleware` and `SubdomainMiddleware` — **owned by the Gateway lane;** registration order preserved; this ticket edits only auth placement.

## Implementation details

- Add `apps/gateway/src/auth/auth.guard.ts`: `@Injectable() implements CanActivate`, inject `Reflector`, call `this.reflector.getAllAndOverride<boolean>('public', [context.getHandler(), context.getClass()])`; when true, return true without reading a bearer.
- Move the existing middleware body (`:200-273`) into `canActivate` with `switchToHttp().getRequest()` / `.getResponse()`, preserving the generic 401 body, request_id handling, bootstrap route check, missing-Redis-URL refusal, and HS256 fallback verbatim.
- Register as `APP_GUARD` in the Gateway module. Remove `app.use(authMiddleware.use.bind(authMiddleware))` from [`main.ts:68-69`](../../apps/gateway/src/main.ts#L68). Keep CORS and Subdomain/Tenant context middleware order unchanged.
- Convert each path exemption to either an existing `@Public()` decorator (auth controller, provider public, webhook) or a named allow-list constant used by the guard for `join/evidence` and the invitation regex shapes — no silent broadening.
- Tests: `auth.guard.spec.ts` asserting (a) `@Public()` handler passes with no bearer; (b) non-public route with no bearer gets the generic 401; (c) bootstrap token on a wizard route passes and on a non-wizard route is denied; (d) missing Redis URL fails closed. Existing `auth.middleware.bootstrap.spec.ts` and `auth.controller.spec.ts` must stay green (retargeted to the guard where they assert middleware wiring).

## Plan

1. Cut, pre-flight (TKT-258) and promote; TKT-155g close is a prerequisite to dispatch.
2. Implement guard + registration + test migration (owner: backend-dev); commit `Refs: TKT-406`.
3. QA gate: scoped jest, gateway tsc/eslint, team-lead code review (`A` floor) recorded in `## Audit`.
4. Lead close-out: tick ACs, cite commits and QA, flip Status.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-26 | Guard migration, not another middleware path exemption | `@Public()` is a guard contract; a middleware cannot honor it. Hard-coding another path is the same drift that caused the provider-public 401. | Adding provider-public to `publicPaths` (rejected: one-off drift, decorator stays decorative); removing `@Public()` everywhere (rejected: destroys the declared contract). |
| 2026-11-26 | Land TKT-155g first | The detail-page defect needs the narrow Core-exclusion fix now; a cross-cutting auth migration should not gate it. | Combining (rejected: wider blast radius on a live bug). |
| 2026-11-26 | Numbered this ticket TKT-406; TKT-405 is reserved for the ADR-029a implementation family | User ruling 2026-11-26. The earlier preview of the ADR-029a build used a tentative TKT-405 parent with children 405a–405e; that block of numbers is held for it. No ticket file named TKT-405 was ever committed. | Reusing 405 for the guard migration (rejected: user's reservation); squeezing this into TKT-155g (rejected: cross-cutting auth change, separate close bar). |

## Acceptance criteria

- [ ] **AC1 — Guard exists (R1).** `test -f apps/gateway/src/auth/auth.guard.ts && grep -q 'CanActivate' apps/gateway/src/auth/auth.guard.ts && echo OK` → exit 0, `OK`.
- [ ] **AC2 — Reflector reads public metadata (R1).** `grep -q "getAllAndOverride" apps/gateway/src/auth/auth.guard.ts && grep -q "'public'" apps/gateway/src/auth/auth.guard.ts && echo OK` → exit 0, `OK`.
- [ ] **AC3 — Global registration (R1).** `grep -q 'APP_GUARD' apps/gateway/src/app/app.module.ts && echo OK` → exit 0, `OK`.
- [ ] **AC4 — Express auth middleware registration removed (R1).** `! grep -q 'authMiddleware.use' apps/gateway/src/main.ts && echo OK` → exit 0, `OK`.
- [ ] **AC5 — Public decorator unchanged (R2).** `grep -q "SetMetadata('public', true)" apps/gateway/src/auth/decorators.ts && echo OK` → exit 0, `OK`.
- [ ] **AC6 — Provider public route stays decorated (R2).** `grep -B2 -A2 "'/:providerId/public'" apps/gateway/src/provider/provider.controller.ts | grep -q '@Public()' && echo OK` → exit 0, `OK`.
- [ ] **AC7 — Guard public case (R2).** Named jest case `AuthGuard allows a public handler without a bearer` passes: `cd apps/gateway && npx jest --runTestsByPath src/auth/auth.guard.spec.ts -t 'AuthGuard allows a public handler without a bearer' --silent --json | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{const i=s.indexOf("{");const r=JSON.parse(s.slice(i));process.exit(r.numPassedTests===1?0:1)})'` → exit 0.
- [ ] **AC8 — Guard denies non-public (R5).** same form with `-t 'AuthGuard denies a non-public handler without a bearer'` → exit 0.
- [ ] **AC9 — Bootstrap scoping (R3).** same form with `-t 'AuthGuard scopes bootstrap tokens to wizard routes'` → exit 0.
- [ ] **AC10 — Fail-closed Redis (R4).** same form with `-t 'AuthGuard fails closed when Redis URL is absent'` → exit 0.
- [ ] **AC11 — Existing auth suites green (R2-R4).** `cd apps/gateway && npx jest --runTestsByPath src/auth/auth.controller.spec.ts src/auth/auth.middleware.bootstrap.spec.ts --silent` → exit 0.
- [ ] **AC12 — No Core/proto change (R6).** `test -z "$(git log --format='%H' --grep='Refs: TKT-406' -- apps/core proto)" && echo OK` → exit 0, `OK`.
- [ ] **AC13 — Gateway toolchain clean (R1-R6).** `cd apps/gateway && npx tsc --noEmit -p tsconfig.json && npx eslint --quiet src/auth/auth.guard.ts src/main.ts src/app/app.module.ts` → exit 0, no findings.

## Verification

```
<command>  → <exit 0 + summary>
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `tsc`/`eslint` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings with evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits | <ACs ticked, QA cited, Status → done> |

## Files touched (TKT-406)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-406-gateway-auth-guard-migration.md | 2026-11-26 | (cut, uncommitted) |
| docs/tickets/README.md | 2026-11-26 | (index row, uncommitted) |

## Risks / open questions

- Guards run after body parsing; the webhook route's raw-body handling must still bind before any transformation — covered by AC11.
- Moving middleware to a guard changes when `req.path` is available; all path-based exemptions must be re-measured against Nest's matched route, not assumed identical.
- TKT-155g must close before dispatch; this ticket is cut but not authorized to land yet.
