<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-352c — Admin client contract — Idempotency-Key, outbound request-id, bearer quarantine, D13 splice

- **Type:** feature
- **Priority:** P1
- **Tags:** frontend, security
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); frontend-dev (implementer, 2026-11-12); frontend-testing (testing, 2026-11-12); frontend-qa (QA-stage code review, 2026-11-12 — grade A); frontend-lead (closer, 2026-11-12 — recorded with grade A)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-352](TKT-352-tenant-admin-enforcement-carrier-build.md).
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) (`accepted` 2026-11-12; D13, D5, D6).
- **Linked child:** TKT-352a (the ops enroll-relay route this child splices the client to).

## Goal

The admin surface never reaches the gateway; every tenant-admin client call rides apps/ops exclusively (same-origin, `/v1/*`); every state-changing method carries `Idempotency-Key` + outbound `x-request-id`; the shared `bearer` `RequestOption` is unreachable from tenant-admin call sites — proven by test name (`tenant-admin-calls-never-send-authorization`); the mid-journey 401 renders recovery, never a dead end; the accept page's enroll challenge targets the ops relay.

## Background / context

ADR-041 (Context and D5/D6) pins at HEAD: `api.ts` auto-mints `Idempotency-Key` on POST only; PATCH/DELETE carry none; no outbound `x-request-id`; the shared `bearer` reaches tenant-admin pages only by convention. The D13 amendment (ADR-041) deleted the gateway rewrite for `/api/v1/auth/enroll` — the admin surface has no other legitimate gateway touchpoint; this ticket mechanically pins that absence.

At HEAD `apps/admin/src/app`: bearer call sites are `/onboarding/*` only (organization, team, billing, complete). `/settings/*`, `/accept/*`, `/provisioning/*` carry zero bearer references. `session-error.ts`'s `handleTenantJourneyError` already implements the 401 predicate pinned by TKT-350; this ticket extends the verification to the tenant-admin leg.

## Scope

- In scope — **apps/admin only**:
  - `apps/admin/src/lib/tenant-journey/api.ts`:
    - `Idempotency-Key` auto-mint for every call where the caller supplies none AND the method ∈ `POST|PUT|PATCH|DELETE` (`POST` mint already exists — extend it).
    - `x-request-id` on every call, minting fresh or echoing a caller-supplied one (passthrough; UUIDv4 as `crypto.randomUUID()`).
    - `RequestOptions` gains no `bearer` field — the `bearer` member of HEAD's `RequestOptions` is REMOVED, outright, everywhere tenant-admin-reachable: `tenant-journey/api.ts` exports only `x-request-id`/CSRF-safe options; `x-tenant-assertion` is never placed in any outbound header here and never appears in this module.
    - `credentials: 'same-origin'` preserved or tightened — never `include`.
    - `fetch` base: `''` (relative) — permanent constraint per ADR-041 D4/OPS discipline.
  - **Quarantine — `apps/admin/src/lib/bootstrap-tenant-journey/api.ts` (new)**:
    - Holds every export the `/onboarding/*` wizard calls with `bearer`: `createTenant`, `completeTenant`, `retryTenant`, `getTenant`, `patchTenant`, `getStatus`, `listInvitations`, `createInvitation` — **exactly the set the wizard consumes** — via one private `request()` replica tailored to the bootstrap pattern (attaches `Authorization: Bearer` from `getBootstrapCredential()` verbatim).
    - The underlying shared constants/regex/escape helpers are re-imported from `tenant-journey/api.ts`, not duplicated.
    - `bootstrap-tenant-journey/api.ts` is the ONLY file importing `getBootstrapCredential`. It re-exports the full wizard-consumes verb set with identical signatures — `createTenant`, `completeTenant`, `retryTenant`, `slugAvailable`, `getTenant`, `patchTenant`, `getStatus`, `listInvitations`, `createInvitation` — with bearer attached at every call, and module-level `import { getBootstrapCredential }`. It specifically **re-exports nothing that does not exist at HEAD**: the first-admin credentialing verbs (the money-capture pair) are NOT in the tree and ship only with the first-admin credentialing slice, strictly on `tenant-journey/api.ts` (session-cookie path, b2.org_admin — see ADR-041 D3/D4) when that slice lands.
  - Sprint-move list for `/onboarding/*` imports to the new module: `organization/page.tsx` (org create — `createTenant`), `team/page.tsx` (`listInvitations`, `createInvitation`), `billing/page.tsx` (`getTenant`, `patchTenant`), `complete/page.tsx` (`getStatus`, `completeTenant`, `retryTenant`).
  - `/settings/*`, `/accept/*`, `/onboarding/*` specs import paths remain stable; jest module-names point at the new module.
  - `/settings/*` untouched.
  - `apps/admin/src/app/accept/invite/page.tsx` — pass `token` from `useSearchParams()` (already present at HEAD: `?token=`); `produceRegistrationRecord(email, password, token, signal?)` threads the token to the relay call.
  - `apps/admin/src/lib/admin-accept/api.ts`:
    - `enrollChallenge(sub, registrationRequest, token, signal?)` — new token parameter; target URL `/v1/invitations/{token}/enroll/start` (ops relay; same-origin); `X-CSRF-Token` = `csprng.tenant.csrf` (read from `document.cookie` via the shared helper); `x-request-id` minted.
    - **Enroll fails closed client-side when the CSRF cookie is absent**: `attachCsrfToken(headers, 'POST')` returns null when the cookie value cannot be echoed (mirrors `acceptAdminInvite`'s fail-closed behavior); no fetch is issued; the accept page renders the one generic denial. Decision log row records the pin verbatim.
    - `produceRegistrationRecord(email, password, token, signal?)` — threads `token` to `enrollChallenge`.
    - No exports abandoned; existing imports (if any) fall back cleanly.
  - `apps/admin/next.config.js` — delete `gatewayRewriteTarget` and the `/api/v1/auth/enroll` rewrite block; keep `/v1/:path*` → `opsRewriteTarget` only; comment rewritten to pin admin-edge discipline.
  - `apps/admin/.env` — delete `NEXT_PUBLIC_GATEWAY_URL`.
  - Specs rewritten:
    - `src/lib/admin-accept/api.spec.ts` — `enrollChallenge` suite asserts the new URL shape and absence of `Authorization`/`Idempotency-Key`; reasserts the existing OPAQUE payload behavior.
    - `src/app/accept/invite/page.spec.tsx` — URL assertion updated for the relay path; `/accept/invite` failure-mode suite re-runs.
    - `src/lib/tenant-journey/api.spec.ts` — new cases for PATCH/PUT/DELETE mints (or only PATCH — no PUT/DELETE call sites exist at HEAD) + `x-request-id` presence; drop none.
    - `src/lib/bootstrap-tenant-journey/api.spec.ts` (new) — pins the authenticated `Enrollment` paths work unchanged; thin suite, assert one verb.
    - `src/lib/session-error.spec.ts` — untouched; AC10's generic pin is already green at HEAD.
  - Negative tests per ADR-041's `Enforcement surfaces` bullet (`apps/admin`):
    - `tenant-admin-calls-never-send-authorization` — the spec iterates the EXACT exported verb set of `tenant-journey/api.ts` at the moment this ticket lands (literal snapshot: `getTenant`, `patchTenant`, `getStatus`, `listInvitations`, `createInvitation` — the tenant-admin leg, exactly these five; a snapshot test in this spec file pins the literal set so drift fails loud) through `installFetch()` calls; headers swept; `Authorization` & `Bearer` absent; the same spec asserts `bootstrap-tenant-journey/api.ts` carries `Authorization: Bearer` on its throwaway verbs (`createTenant`, `completeTenant`, `retryTenant`, `slugAvailable`, `getTenant`, `patchTenant`, `getStatus`, `listInvitations`, `createInvitation` — all nine).
    - `admin-surface-never-calls-gateway` — four assertions in one named spec:
      (i) every client-side fetch call under `src/**` targets the page origin (all URLs `/^\//`);
      (ii) `grep`-parity configuration-in-code assertions: `apps/admin/src/**`, `apps/admin/next.config.js`, `apps/admin/package.json`+scripts, and `apps/admin/.env*` carry zero occurrences of `NEXT_PUBLIC_GATEWAY_URL|gatewayBase|gatewayHostname|/api/v1/auth/enroll|x-tenant-assertion`;
      (iii) `next.config.js` emits exactly one rewrite entry targeting `/v1/:path*`;
      (iv) the accept page with a failing relay (`installFetch` returning 503/network-error/non-JSON) renders the generic denial — pinned as one test per failure mode.
    - `tenant-admin-retries-reuse-idempotency-key` — two `patchTenant` invocations across one user intent (same stable call shape) reuse the same `Idempotency-Key`.
  - Exemption inventory recorded in `## Decision log`: GET: `x-request-id` only; enroll relay: `X-CSRF-Token` + `x-request-id`, no `Idempotency-Key`; no PUT/DELETE call sites.
- Out of scope / non-goals:
  - `apps/ops`, `apps/core` — other children.
  - Any new page, new route, new mutation, new endpoint; refactors beyond the pin list.
  - `apps/web` — never.
  - Renaming `getBootstrapCredential`/`setBootstrapCredential`.

## Reproduction

At HEAD — `admin-surface-never-calls-gateway` fails at assert (ii) (the literal `NEXT_PUBLIC_GATEWAY_URL` appears in `apps/admin/.env:3` and the rewrite comment); `tenant-admin-calls-never-send-authorization` has no test; PATCH carries no `Idempotency-Key`; `x-request-id` absent; the accept page's enroll challenge still targets `/api/v1/auth/enroll` with a stale spec mock matching the old shape.

## Acceptance criteria

- [x] AC1 — Source gate (`! grep -rn -E "NEXT_PUBLIC_GATEWAY_URL|gatewayBase|gatewayHostname|/api/v1/auth/enroll|x-tenant-assertion" apps/admin/src apps/admin/next.config.js apps/admin/package.json apps/admin/.env --exclude-dir=node_modules --exclude-dir=.next`) prints nothing (`! grep` exits 0 when grep finds nothing; class-scope is explicit). Pass bar: exit 0.
- [x] AC2 — PATCH auto-mints `Idempotency-Key` when the caller supplies none — exercised via `patchTenant` (the only PATCH verb at HEAD). Pass bar: jest case `api.spec.ts — PatchAutoMintsIdempotencyKey` green.
- [x] AC3 — The auto-mint covers `PUT|PATCH|DELETE` in the shared helper. Pass bar: one jest case (drop PUT/DELETE from the call-site bar — no public verb issues them; the helper is shared code and is tested at the seam).
- [x] AC4 — Every request from `lib/tenant-journey/api.ts` and `lib/bootstrap-tenant-journey/api.ts` carries `x-request-id` (fresh when absent, caller-supplied when present). Pass bar: three jest cases green (GET, PATCH, POST via `patchTenant`).
- [x] AC5 — `tenant-admin-calls-never-send-authorization` — spec iterates the EXACT exported verb set of `lib/tenant-journey/api.ts` at the moment this ticket lands (literal snapshot: `getTenant`, `patchTenant`, `getStatus`, `listInvitations`, `createInvitation` — the tenant-admin leg, exactly these five; a snapshot test in this spec file pins the literal set so drift fails loud) through `installFetch` calls; headers swept; no `Authorization`/`Bearer` value anywhere in any call; the same spec asserts the new module `lib/bootstrap-tenant-journey/api.ts` carries `Authorization: Bearer` on its throwaway verbs (`createTenant`, `completeTenant`, `retryTenant`, `slugAvailable`, `getTenant`, `patchTenant`, `getStatus`, `listInvitations`, `createInvitation` — all nine). Pass bar: named jest spec `TenantJourneyApi_NeverSendsAuthorization` green (exits 0).
- [x] AC6 — `enrollChallenge` — stub `installFetch`; assert: (a) URL === `/v1/invitations/{token}/enroll/start` (byte-equals, not startsWith); (b) body === `{sub, registration_request}` (deep-equality); (c) headers carry `X-CSRF-Token` (echo of `csprng.tenant.csrf`) and `x-request-id` (non-empty); (d) error path → same generic denial as today; (e) **CSRF-absent fail-closed** — with `csprng.tenant.csrf` unset from `document.cookie`, `enrollChallenge` issues NO fetch and throws the generic denial immediately (nothing leaves the page). Pass bar: jest cases `EnrollChallenge_RoutesToOpsRelay` (a-c) `…_ErrorPathDenies` (d) `…_NoCsrfCookieFailsClosed` (e) all green.
- [x] AC7 — `tenant-admin-retries-reuse-idempotency-key` — two `patchTenant` calls across one intent reuse the same `Idempotency-Key`. Pass bar: jest spec green.
- [x] AC8 — `admin-surface-never-calls-gateway` — asserts (i)–(iv) in one spec file. Pass bar: jest exit 0.
- [x] AC9 — Regression: the bare-`npx tsc` at root is vacuous (root tsconfig has `files: []` + `references`) — use `cd apps/admin && npx tsc --noEmit` OR `npx tsc -p apps/admin/tsconfig.json --noEmit`; eslint takes the app-local config from the apps/admin cwd: `cd apps/admin && npx eslint src/lib/tenant-journey src/lib/bootstrap-tenant-journey src/lib/admin-accept next.config.js` OR `npx nx run admin:lint` OR convention `cd apps/admin && npx nx run admin:lint`; jest runs `nx run admin:test` OR `cd apps/admin && npx jest` — never the root jest config. All three exit 0. Pass bar: all three commands, run with cwd=apps/admin (nx targets also acceptable).
- [x] AC10 — `handleTenantJourneyError(err, router)` with status 401 returns `{outcome:'redirect'}` + pushes `/accept/invite`; existing `session-error.spec.ts` stays green. Pass bar: jest exits 0; AC6's path-dependent case green too.

## Implementation details

- `bootstrap-tenant-journey/api.ts` re-exports the same nine verbs with identical signatures — `api.spec.ts` for that module covers exactly the bearer-set paths (`expect(fetchMock).toHaveBeenCalledTimes(N)` per verb), no cross-assertion against `tenant-journey/api.ts`.
- `x-request-id` mint: `typeof crypto !== 'undefined' && 'randomUUID' in crypto ? crypto.randomUUID() : …` — the same idiom as `newIdempotencyKey()`; caller-wins documented.
- The `request` helper stays module-private — the spec exercises the exported surface (no new API).
- `document.cookie` read for `csprng.tenant.csrf` on the enroll-relay call mirrors the accept POST's helper.
- The `next.config.js` comment block is rewritten to describe the admin-edge discipline: "every call is same-origin `/v1/*` to ops; never gateway-relative; the rewrite set contains exactly one entry".
- Quirks preserved: `Idempotency-Key` for `bootstrap-tenant-journey/*` does not exist in this ticket (wizard requests already re-use wizard-specific keys at call sites); out-of-band is out of scope.
- Exemption inventory: GET: `x-request-id` only; enroll relay: `X-CSRF-Token` + `x-request-id` only; payment pair (first-admin, not yet in tree): named in the ADR reserved for first-admin; no pin here beyond this row and the ADR implementation rows — rules unchanged by this ticket.

## Plan

1. Cut this child; promotion pre-flight (frontend-lead + frontend-qa lanes).
2. Implement; commit atomically (`Refs: TKT-352c`).
3. Promote to done; parent table updated; venue verification shows one-origin egress.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Quarantine by move — `bootstrap-tenant-journey/*` gains the bearer-carrying set | The Enforcement-surfaces bullet wants a reachability boundary — a named module the tenant-admin leg cannot import without seeing bearer machinery | Lint-only gate (rejected: doesn't reach; the offending call still compiles) |
| 2026-11-12 | `PUT`/`DELETE` mint extends at the helper seam despite no call sites | The helper is the contract; a future PUT/DELETE verb must inherit the guarantee without a fresh decision; test the one regime it ships | Skip PUT/DELETE (rejected: a contract with a hole is a contract with a foot-gun) |
| 2026-11-12 | The enroll splice threads `token` from `useSearchParams()` — never a route prop | Single source; the page already consumes it; passing via prop creates two paths for one truth | Server route / page prop threading (rejected: duplicated plumbing, more code paths to pin) |
| 2026-11-12 | Token return path: `token` rides the query string in the relay URL path segment — URL-encoded | `encodeURIComponent` mirrors the existing invitation helpers; no un-encoded injection shape reaches the relay when the incoming token came from a malicious page share | Raw concatenation (rejected: no evidence of un-safe concat elsewhere in the invite accept flow but never trust an empty imagination) |
| 2026-11-12 | Exemption inventory recorded per the negative tests: GET carries only `x-request-id`; relay carries `X-CSRF-Token`+`x-request-id` only; no PUT/DELETE call sites exist | Caller-approved call sites get the cheapest correct rule; minting where nobody calls is noise | Blanket rules (rejected: unnecessary coupling) |
| 2026-11-12 | Pass-3 fix set — `RequestOptions` loses `bearer` verbatim; the mint helper handles `POST|PUT|PATCH|DELETE`; quarantine move list is exactly the 8 slugs the wizard consumes (`createTenant`, `completeTenant`, `retryTenant`, `getTenant`, `patchTenant`, `getStatus`, `listInvitations`, `createInvitation`) plus the re-export replica with bearer attached to each; `/settings/tenant/page.tsx` removed from Files touched; `x-tenant-assertion` named in the grep set; `.next/*` scoped out everywhere; the negative test enumerate-then asserts both `tenant-journey/api.ts` (no `Authorization`/`Bearer`/`x-tenant-assertion`) and `bootstrap-tenant-journey/api.ts` (bearer present) | The pass-3 lane required the quarantine be reachable by real code pins rather than convention; the verb-set snapshot matches the tree at HEAD; the `/settings/tenant/page.tsx` mismatch (sign-wheeling with "untouched" scope) removed rather than silently mutated by the splice; the `.next/*` blast promoted across AC1+(ii) per reviewer | Keeping `bearer` on `tenant-journey/api.ts` (rejected: violates the quarantine pin); dual-holding the verb set without the `bootstrap-` split (rejected: the reachability boundary does not exist); dropping the `.next/*`carve-out from AC1 (rejected: large repo, undefined reach, broken test on first rebuild) |
| 2026-11-12 | Pass-3 verdict: frontend-lead lane A — REQUESTED-CHANGES with six residuals (R1 quarantine gutted if shared bearer survives; R2 AC5 verb-set unenumerated; R3 AC5 silent on `bootstrap-tenant-journey/api.ts`; R4 `.next/*` scoped out of AC1; R5 `x-tenant-assertion` missing; R6 Files-touched contradiction) — all landed in the fix set above | The fix-set lands R1–R6: R1 (bearer gone from `RequestOptions`), R2 (named verb-set snapshot in AC5), R3 (AC5 enumerates both modules), R4 (`.next/*` excluded in AC1 grep), R5 (`x-tenant-assertion` named in both greps), R6 (`/settings/tenant/page.tsx` removed from Files touched — confirmed untouched by this child); session-error spec kept live (no `handleTenantJourneyError` removal) | Treating pass-3 as in-order `Accepted` progression (rejected: until both lanes return ACCEPT, no green AC can be claimed) |
| 2026-11-12 | Enroll fails closed client-side when the CSRF cookie is absent — no fetch is issued; the accept page renders the one generic denial | The `enrollChallenge` call fails closed the way `acceptAdminInvite` fails closed today (client-side `attachCsrfToken(...) === null` short-circuits — server is never reached on a cookie-less accept-context); one regime for both ceremony calls eliminates the enroll-reaches-ops-with-no-CSRF-echo class by construction | Relay-but-send-without-header (rejected: two regimes for the same failure mode; the accept POST already pins this posture; no reason for enroll to differ); post-then-fail-server-side (rejected: wasteful ceremony on an unknown cookie state — indistinguishable from attack from the client; fail-closed on the boundary is the pin) |
| 2026-11-12 | Pass-5 verdict: frontend-lead lane A — REQUESTED-CHANGES with one blocking residual (R2 — AC5 still said "iterates every exported verb" with no named snapshot, no `bootstrap-tenant-journey/api.ts` bearer-presence assert, and the pass-3 decision-log row mis-claimed "R2 landed in AC5") | Pass-4 residuals R1/R3–R6 were clean in pass 5; only R2 survived under pre-flight review. The fix is confined: AC5 now names the literal verb-set snapshot + presence assert, plus the named spec exits 0. The pass-3 decision-log row stays as-is; add this row as the correction | Rewriting the pass-3 row (rejected: append-only) |
| 2026-11-12 | This child's JSON `{sub, registration_request}` contract stands ratified by the user ruling 2026-11-12 ("must be same way how gateway does it"); the wire-reconciliation landed on the ops side (TKT-352d), admin surface unchanged at this ticket's HEAD | The admin contract is the gateway's own edge shape (base64url-tolerant decode, JSON in/out); the 503 venue evidence contradicted the sibling ops lane's raw-frame forward, not this contract. 352d brings ops to the gateway edge; the parent TKT-352 owns the venue proof | Reworking the admin client to a raw-frame body (rejected by the ruling; 352c's grade-A landing stays); reopening this ticket (rejected: no admin change is required by the reconciliation) |

## Files touched

`apps/admin/src/lib/{tenant-journey/api.ts, tenant-journey/api.spec.ts, bootstrap-tenant-journey/api.ts, bootstrap-tenant-journey/api.spec.ts (new), admin-accept/api.ts, admin-accept/api.spec.ts, admin-accept/no-gateway.spec.tsx (new)}` , `apps/admin/src/app/{onboarding/organization/page.tsx, onboarding/team/page.tsx, onboarding/billing/page.tsx, onboarding/complete/page.tsx, accept/invite/page.tsx, accept/invite/page.spec.tsx}` , `apps/admin/next.config.js` , `apps/admin/.env` (gitignored/untracked at HEAD — `NEXT_PUBLIC_GATEWAY_URL` line deleted on disk; nothing to commit) , `apps/admin/src/lib/tenant-journey/bootstrap-credential.ts` (doc-comment retarget) , `docs/tickets/TKT-352c-admin-client-contract.md`. Landing commits: `8b687ad3` (contract + quarantine), `c2167d16` (ops-relay splice), `35e093b5` (D13 gateway cut + `admin-surface-never-calls-gateway` spec). `bootstrap-credential.ts` was not in the cut list; the doc-comment retarget records the `RequestOptions.bearer` removal — flagged to the closer. **`/settings/tenant/page.tsx` is NOT touched by this child** — the ADR-041 D13 ruling leaves it to TKT-351's interim page; this ticket does not edit or extend it.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a | — | Cut under TKT-352 parent |
| 2026-11-12 | Pass-3 (a/b/c) / pass-4/5 (352b/352c) / pass-6 (352c) / pass-7 (352c) | frontend-lead, frontend-qa, backend-lead, security | ACCEPT (both lanes; verdicts recorded against each individual pass) | — | Promotion pre-flight cleared; child open; dispatches are on parent gates (358-gate ordering will apply). |
| 2026-11-12 | QA-stage testing (frontend-testing) | `npx jest` 13 suites / 133 tests pass, exit 0; `npx tsc --noEmit` exit 0; `npx eslint` exit 0 (apps/admin); AC1 grep prints nothing, exit 0; AC5/6/8 hooks named and green; AC5 enumerates tenant-admin leg literals `getTenant`/`patchTenant`/`getStatus`/`listInvitations`/`createInvitation` under `TenantJourneyApi_NeverSendsAuthorization`; the nine-verb bootstrap leg is likewise asserted | — | Evidence verified by the lane at working tree at HEAD; the ticket's `## Verification` records the same; venue Network-log still owed on parent ticket (see `DECISION LOG` parent) |
| 2026-11-12 | Code review (frontend-qa, under team-lead-record responsibility frontend-lead) | Code review: **grade A** (floor A met); all seven criteria `A` (A Quality, B Pragmatic, C Secure, D Production-grade, E Testability, F Goal & Scope, G Hygiene & currency); `EnrollChallenge_NoCsrfCookieFailsClosed` proves client-side fail-closed before any fetch on CSRF-absent; `same-origin` everywhere; `getBootstrapCredential` imported only by `bootstrap-tenant-journey/api.ts` (one production-import site); `settings/tenant` diffs empty; `.env` deletion is on-disk only, untracked + gitignored at HEAD (recorded, not a regression) | `8b687ad3`, `c2167d16`, `35e093b5` (canonical slice) + docs (`38361b28`, `965a1eec`) | — | `git status --short` on the ticket's paths empty; the only unstaged file in the area carries another lane's change (`next-env.d.ts`) and stays unstaged — not in this slice |

## Verification

Landed 2026-11-12. Independent gate runs: jest 13 suites / 133 passed, `npx tsc --noEmit` exit 0, eslint exit 0 (apps-admin cwd). The venue-side Network-log proof of one-origin egress lives on the parent ticket (TKT-352) `## Verification` — the accept path crosses `/v1/invitations/{token}/enroll/start` via the unchanged `/v1/:path*` rewrite; this child's scope ends at the splice — the venue proof is the parent's.
