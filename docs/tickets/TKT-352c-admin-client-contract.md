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
- **Linked ADR:** [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) (`accepted` 2026-11-12), D13 amendment.
- **Linked subtickets:** TKT-352a (relay route this child consumes)

## Goal

The admin surface never calls the gateway; the tenant-admin client rides `apps/ops` (same-origin) exclusively; every state-changing method carries an `Idempotency-Key` and an outbound request-id; the shared `bearer` `RequestOption` is unreachable from tenant-admin calls — proven by test name. The mid-journey 401 is not a dead-end; the carrier is the TKT-351-replacement door: no carry-out of the interim placeholder.

## Background / context

ADR-041 pins the client contract (D5–D6). At HEAD: `api.ts` auto-mints `Idempotency-Key` on POST only; PATCH carries none; no outbound request-id is sent; the shared `bearer` is quarantined by convention only — all pinned misfeatures. This child closes those, plus the D13 reduction: the gateway removed from every admin touchpoint's reach.

The D13 amendment already changed the accept-ceremony carrier; the splice this child owns is `enrollChallenge` — the remaining admin app path that calls a non-`/v1/*` route (its target today is the deleted `/api/v1/auth/enroll` via `next.config.js` rewrite).

## Scope

- In scope:
  - `apps/admin/src/lib/tenant-journey/api.ts`:
    - Extend `RequestOptions` (`idempotencyKey`) handling: auto-mint for `POST|PUT|PATCH|DELETE` when the caller does not supply one; same `newIdempotencyKey()` reused (its existing shape).
    - Attach `x-request-id` on every request: mint if absent (UUID); reuse caller-supplied value otherwise (as a hint).
    - Keep `credentials: 'same-origin'`.
  - `apps/admin/src/lib/tenant-journey/api.ts` split (the ADR's client-contract quarantine): the bootstrap-wizard flows (`wfz-*/onboarding/*` site of `bearer: getBootstrapCredential()`) and the tenant-admin flows never consume the same client surface with the shared `bearer: RequestOption`:
    - Create `apps/admin/src/lib/bootstrap-tenant-journey/api.ts` hosting the wizard-family calls (already exists as function: `createTenant`, `completeTenant`, `retryTenant`, and any wizard-page callee that today attaches `bearer`); re-export from an adjacent module so `/onboarding/*` imports splice one line (not the whole page).
    - `apps/admin/src/lib/tenant-journey/api.ts` is frozen once split — no `bearer` in the exported module's surface for tenant-admin pages; grep gate enforces.
  - `apps/admin/src/lib/session-error.ts` (existing): add tenant-admin leg contract — the split makes `useSessionError` available as the recovery helper; this child also seeds the recovery affordance: every Promise.catch/render path tails to the shared affordance.
  - `accept/invite/api.ts` — `enrollChallenge`: changes target to `${opsBase()}/v1/invitations/{token}/enroll/start` (ops-origin, same-origin; the gateway disappears from the admin app; `gatewayBase()` is deleted entirely, along with `NEXT_PUBLIC_GATEWAY_URL` use, the rewrite at `next.config.js`, the inert `apps/admin/.env` entry, and the `NEXT_PUBLIC_GATEWAY_URL` it consumed).
    - `produceRegistrationRecord` throws before sending when `record` is missing — unchanged.
    - POST body: `{ sub, registration_request }` — **unchanged on the wire**; `record` is unchanged (the OPAQUE producer's output).
  - `apps/admin/next.config.js`: delete the `/api/v1/auth/enroll` rewrite + `gatewayRewriteTarget` const + the inert `apps/admin/.env` entry `NEXT_PUBLIC_GATEWAY_URL`; comment rewritten to pin the tenant-admin discipline ("admin executes only against `NEXT_PUBLIC_OPS_URL`").
  - `apps/admin/src/lib/admin-accept/api.spec.ts`: rewrite the enroll-challenge suite — calls the ops-relay route; assert type/path/body shape unchanged; jest.mock the fetch so nothing traverses the network.
  - `apps/admin/src/app/settings/tenant/page.spec.tsx`: mock context unchanged; the settings page's behavior passes through.
  - `admin-surface-never-calls-gateway` negative test (per ADR-041's `apps/admin` bullet): greps — (i) every client fetch call resolves to page origin (return shape: explicit URL strings), (ii) `grep -rn -E 'NEXT_PUBLIC_GATEWAY_URL' apps/admin` → zero, (iii) next.config emits exactly the `/v1/:path*` rewrite and nothing else, (iv) enroll-relay-stubbed path-failure → the page renders generic denial (stub without network).
- Out of scope / non-goals:
  - `apps/ops` / `apps/core` — owned by the other children.
  - New admin routes, new UI, payment — out of scope.
  - Reimplementation of OPAQUE; spec changes to the frozen client elsewhere.

## Reproduction

At HEAD — `admin-surface-never-calls-gateway` fails today: `enrollChallenge` POSTs to `http://localhost:3001/api/v1/auth/enroll` through the rewrite in `next.config.js`; the tagged `tenant-admin-calls-never-send-authorization` does not exist with that name. This child's ACs cover the landing state.

## Acceptance criteria

- [ ] AC1 — `curl -I http://localhost:3002/v1/tenants/ggwp` from the venue resolves same-origin (no cross-origin call; a direct hit against `NEXT_PUBLIC_OPS_URL`-mapped host from admin dev-server is permitted for dev-proxy only — not referenced anywhere in source).
- [ ] AC2 — PATCH `/v1/tenants/ggwp` auto-mints `Idempotency-Key` when the caller doesn't supply one. Pass bar: jest case `api.spec.ts` (PATCH case) green.
- [ ] AC3 — `PUT /v1/tenants/ggwp` and `DELETE /v1/tenants/ggwp/...` same. Pass bar: two more jest cases green.
- [ ] AC4 — `x-request-id` minted on every call (case: same; case: caller-supplied reuse). Pass bar: two jest cases green.
- [ ] AC5 — `tenant-admin-calls-never-send-authorization` pinned as a test: greps `api.ts` output through all exported invocations; zero `Bearer`/`Authorization` on tenant-admin call sites. Pass bar: jest negative test `api.spec.ts` green.
- [ ] AC6 — The quarantine: `grep -rn "bearer" apps/admin/src/app` hits only `/onboarding/*` paths. Pass bar: zero non-`/onboarding` matches.
- [ ] AC7 — `admin-surface-never-calls-gateway` (per ADR-041 Enforcement surfaces) green against current app. Pass bar: included cases pass, exit 0.
- [ ] AC8 — Regression hygiene: `npx tsc --noEmit` = 0; `npx eslint <touched>` = 0; `npx jest` = 0.

## Implementation details

- `bootstrap-tenant-journey/*` — the file shape mirrors today's `tenant-journey/api.ts` exactly, renamed; one exporter `bootstrapTenantJourneyApi` — same verbs and signatures.
- Everything tenant-admin points at `tenant-journey/api.ts` — the same opsBase, same relative paths, same CSRF, same Idempotency-Key shape, same `credentials: 'same-origin'`.
- Splitting the two spec files: `api.visitor.spec.ts` and `api.wizard.spec.ts` (not required now — but two suites side by side is the honest split).
- `EnrollChallenge`: token from URL query param threading into `produceRegistrationRecord({ token ... })`; all call sites updated.
- The jest harness uses the same `installFetch` pattern; no new mock conventions.

## Plan

1. Cut this child; promotion pre-flight (frontend-lead + frontend-qa lanes).
2. Implement; commit atomically (`Refs: TKT-352c`).
3. Promote to done; venue verification (child of `TKT-352`'s acceptance bar).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | Export split: `bootstrap-tenant-journey/*` gains the `bearer`-shaped client | Closes the leak the ADR pinned: shared module was unbounded — moving exported surface is a root-cause fix, not a lint workaround | Lint-only suppression (rejected: doesn't enforce the boundary; the `bearer` option stays reachable); renaming in place (rejected: same root cause, different clothes) |
| 2026-11-12 | Outbound `x-request-id` minted UUIDv4 on every call | Mirrors Express/gateway idiom the codebase already expects in logs; no configuration surface needed | Rely on caller minting (rejected: drift on every call site) |
| 2026-11-12 | `tenant-admin-calls-never-send-authorization` as a jest negative test | The Enforcement-surfaces bullet requires it; in-place greps are stronger as automated evidence than a manual check | Manual code review (rejected: review is not a regression test) |

## Files touched

(filled on landing: `apps/admin/src/lib/tenant-journey/api.ts`, `apps/admin/src/lib/bootstrap-tenant-journey/api.ts`, `apps/admin/src/lib/session-error.ts`, `apps/admin/next.config.js`, `apps/admin/src/lib/admin-accept/api.{ts,spec.ts}`, `apps/admin/src/app/accept/invite/page.tsx`, `apps/admin/src/app/settings/tenant/page.tsx`, `docs/tickets/TKT-352c-admin-client-contract.md`)

## Verification

To be filled on landing. Minimum: jest exit 0, `npx tsc --noEmit` exit 0, venue wire-transfer shown in network log.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | Child of TKT-352; front side of the carrier; nothing else dispatched until this lands. |
