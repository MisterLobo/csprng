<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Dev-only TanStack Query Devtools for `apps/web`

- **Type:** feature
- **Priority:** P8
- **Tags:** frontend, dx, tooling
- **Status:** open
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md`
- **Linked tickets:** [TKT-168](TKT-168-client-state-management.md) (parent client-state architecture), [TKT-168a](TKT-168a-client-state-test-and-bundle-followup.md) (sibling follow-up)

## Goal

Add `@tanstack/react-query-devtools` to `apps/web` for **development only**, mounted behind a dev-only gate so it never ships to production. This keeps TKT-168's "no production devtools" rule intact by construction while giving developers visibility into the new Query cache during the canary rollout.

## Background / context

TKT-168 forbids production devtools and requires license-first adoption plus a bundle record for any package. Devtools are valuable now that the organization slug-availability canary runs on TanStack Query, but they must not enter the production bundle or weaken the "no production devtools" contract. This ticket owns that scoped adoption.

## Scope

- In scope: exact-pinned adoption of `@tanstack/react-query-devtools`, license verification + registry rows, dev-only mount in `QueryProvider` (or a dev-only wrapper), bundle-impact record proving the production bundle is unchanged.
- Out of scope: production devtools, query persistence, the experimental Next adapter, offline replay, any change to the canary behavior, any backend change.

## Implementation details

- **Package:** `@tanstack/react-query-devtools`, exact pin (no range). Verify the exact version and MIT license against the npm registry and the upstream `LICENSE` before install; record version, date, source, clearance in `docs/architecture/license-policy.md` (registry + changelog + sources).
- **Canonical package manager:** Bun (per `.npmrc`). Update `bun.lock` only; leave `package-lock.json` byte-identical.
- **Dev-only mount:** render `<ReactQueryDevtools />` only when `process.env.NODE_ENV === 'development'` (or the Next.js dev flag). Use a dynamic import so the devtools chunk is never part of the production bundle. Do not mount in production builds.
- **Mount point:** inside `QueryProvider` (`apps/web/src/components/QueryProvider.tsx`), after `<QueryClientProvider>`, gated by the dev flag.
- **Bundle record:** run `bun nx build @csprng/web` and record the production static-chunk total; it must not increase versus the TKT-168 baseline. Record the dev-server overhead separately.
- **No persistence, no production devtools, no experimental adapter** (carries TKT-168's contract forward).

## Acceptance criteria

- [ ] `@tanstack/react-query-devtools` is pinned to an exact version (no range) and its MIT license is verified against primary sources; `docs/architecture/license-policy.md` registry, changelog, and sources rows are added with version, date, source, and clearance result.
- [ ] The canonical package manager is Bun; `bun.lock` is updated and `package-lock.json` is byte-identical to its pre-task baseline.
- [ ] Devtools render only in development (`NODE_ENV === 'development'` or Next dev flag) and are excluded from the production bundle (dynamic import / tree-shaking verified).
- [ ] The production build's static-chunk total does not increase versus the TKT-168 baseline; the delta is recorded.
- [ ] `@csprng/web` lint, test, typecheck, and build gates pass (pre-existing baseline failures recorded separately).
- [ ] No backend, schema, model, migration, RLS, or auth/session change is present; TKT-168 and TKT-168a are unchanged in behavior.

## Verification

```bash
NX_CLOUD=false bun nx show project @csprng/web --json
NX_CLOUD=false bun nx run @csprng/web:lint
NX_CLOUD=false bun nx run @csprng/web:test
NX_CLOUD=false bun nx run @csprng/web:typecheck
NX_CLOUD=false bun nx run @csprng/web:build
```

## Audit (QA result + close-out)

_Not yet run — ticket just cut._

## Decision log (reasoning required)

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-10-27 | Dev-only, not production devtools | TKT-168 forbids production devtools; a dev-only mount (dynamic import, `NODE_ENV` gate) preserves that contract by construction while aiding DX during the canary rollout. | Ship devtools unconditionally (rejected: violates TKT-168's "no production devtools" non-goal and adds bundle weight to production); skip devtools entirely (rejected: reduces debuggability during the canary rollout, where cache behavior is the thing being proven) |
