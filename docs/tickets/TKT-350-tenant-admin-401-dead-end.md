<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant-admin 401 dead-end — `/settings/tenant` and `/tenant-onboard/*` render a denial banner with no recovery affordance when the ops-issued session is absent or invalid

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend, security
- **Status:** done
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** supervisor (author/cutter); frontend-dev (implementer); frontend-testing (testing); frontend-lead (QA-stage review/closer)
- **Created:** 2026-11-11
- **Linked sessions:** `docs/sessions/2026-11-11.md`

## Goal

When a tenant-admin's ops-issued session is absent or invalid for a tenant-origin page on the admin surface (`/settings/tenant`, `/tenant-onboard/{welcome,organization,team,billing,settings,complete}`), the page does not render a dead-end denial banner — it either renders a coherent unauthenticated state with an explicit recovery action, or `router.push`es to `/accept/invite` (the surface's existing unauthenticated entry point).

## Background / context

User report (2026-11-11, post-TKT-349-fix): after rebuilding `apps/admin`, the live venue bounces no longer occur; instead the browser reaches the intended page (`/settings/tenant?slug=ggwp`) and renders a `role="alert"` error banner — "Request failed (401). Please try again." — with no affordance.

Verified in-tree at HEAD of 2026-11-11:

- `apps/ops` maintains the admin-surface tenant session in memory (`apps/ops/AdminEdge/AdminSessionStore.cs`); any ops restart wipes it; sliding expiry is 30 minutes.
- `apps/ops/AdminJourneyAudit.cs:100` / `TenantJourneyEndpoints.cs:634` — one session is minted at invite-accept; the invite token is consumed at accept and is not recoverable.
- `apps/admin/src/middleware.ts` gates tenant-origin `/settings`, `/provisioning`, `/tenant-onboard` on **presence** of the cookie — it is not the authorization authority; it deliberately passes any request carrying a `csprng.tenant.session`-named cookie.
- `apps/admin/src/app/settings/tenant/page.tsx:128` renders a denial `role="alert"` on error without navigation or affordance; every `apps/admin/src/app/tenant-onboard/*/page.tsx` does the same (`welcome/page.tsx:95`, `organization/page.tsx:113`, `team/page.tsx:114`, `billing/page.tsx:109`, `settings/page.tsx:119`, `complete/page.tsx:94`).

Result: a returning or restarted tenant-admin either (a) cannot complete the invite-accept flow (token consumed or already used) and cannot re-mint a session, or (b) holds a cookie whose underlying session is gone — every tenant-admin page renders a red banner with no retry, no redirect, and no explanation. ADR-041 D6 pins this shape as the "mid-journey 401" failure state ADR-041 is owed a recovery for — it carries a named Deferred row to close exactly this work, not tracked anywhere else prior to this ticket.

## Scope

- In scope:
  - `apps/admin/src/lib/session-error.ts` — new shared helper mapping a caught `JourneyApiError` (or any error carrying a `status` field) to either `router.push('/accept/invite')` (status 401) or an inert `render` outcome with the original message preserved (any other status). One module, one branch, one call site per page.
  - `apps/admin/src/lib/session-error.spec.ts` — the unit contract for the helper above; branches covered for 401/403/404/500 (minimum branches; exhaustive numeric coverage not required).
  - The 7 vulnerable page-level `catch` sites — `settings/tenant`, `apps/admin/src/app/tenant-onboard/{welcome,organization,team,billing,settings,complete}/page.tsx` — each rewires to call the helper exactly once; no page branch-cases on `status` itself.
  - `docs/tickets/README.md` index row (landed at cut).
- Out of scope / non-goals:
  - No change to `apps/ops/`, `apps/ops/`, `apps/core/`, `apps/gateway/` — zero backend edits. This is a rendering decision on the admin surface.
  - No change to the wizard perimeter (`/onboarding/*`), the `x-admin-session-cookie` header, or the middleware two-origin model; ADR-041 D3/D6 rule that the ops edge is the authorization authority and the middleware is not — this ticket preserves that discipline (redirect delegated to the entry point the D6 rule pins).
  - No re-auth path, no account recovery, no durable session store — tracked as a separate Deferred row in ADR-041.
  - No design refresh on the error surface; the current `role="alert"` is kept for all non-401 statuses and only the 401 path navigates.

Boundary: this ticket owns the admin-surface recovery affordance for dead tenant sessions on the 6 page family sites named — the ADR-041 D6 obligation named for it — nothing else.

## Reproduction (bugfix tickets — REQUIRED)

**Expected:** if the ops-issued tenant-scoped session is absent/invalid on a tenant-origin page, the user is sent to an action they can take — either `/accept/invite` (re-entry from a fresh invite, or denial if token already consumed) or a clear unauthenticated screen with a path forward.

**Actual:** the browser stays on the intended page and renders a `role="alert"` denial banner with no affordance.

**Triggered by:** any ops restart (wipes in-memory tenant sessions — see `AdminSessionStore.cs`), or a browser whose `csprng.tenant.session` cookie points at a session id ops no longer knows (post-restart), including the exact live incident trace: accept → ops restart → `/settings/tenant?slug=ggwp` → getTenant → 401 → banner.

## Implementation details

- All 7 affected pages share the same error path. Write a single shared helper (e.g., `apps/admin/src/lib/session-error.ts`) that, on `JourneyApiError` with `status === 401`, calls `router.push('/accept/invite')` — the admin surface's unauthenticated entry point, which renders the denial for an unusable token or waits for a fresh one. On all other statuses, render the page's current alert (kept verbatim).
- Wire each of the 7 page-level `catch` sites to call the helper; the helper owns the redirect decision — pages do not branch on `status` themselves.
- `apps/admin/src/app/settings/tenant/page.tsx:128` — the `wzAlertError` site — the helper fires there. `/tenant-onboard/*` pages: same shape at their crisis `role="alert"` site.

## Plan

1. Add `apps/admin/src/lib/session-error.ts` with a `handleTenantJourneyError(err, router)` predicate returning `{ outcome: 'redirect' } | { outcome: 'render'; message: string }`.
2. Wire the 7 error sites to it; the bare message path is preserved verbatim for non-401 errors.
3. Jest spec: `apps/admin/src/lib/session-error.spec.ts` — 401 → `router.push('/accept/invite')`; 403/404/500 → outcome `render` with the original message (or fallback).
4. Gates: `npx jest` (cwd `apps/admin`), `npx tsc --noEmit`, eslint on touched paths, `node scripts/gate-doc-integrity.mjs --quiet` — re-run before close.
5. QA-stage code review by frontend-lead; full seven criteria (auth surface) — A floor.
6. Lead close-out (owner: frontend-lead): ACs ticked, commits landed, `## Audit` verdict with SHAs.

## Decision log

| Date | Decision | Reasoning |
| --- | --- | --- |
| 2026-11-11 | Cut TKT-350 — named for ADR-041 D6 (Bound companion to ADR-041) | The live venue exposes this shape with every ops restart; ADR-041 D6 already mandates the recovery behavior; it has no implementation ticket yet. Fixing it here closes the gap between the ruling and the tree. Single-owner, single-surface, single invariant — no divergent decisions |
| 2026-11-11 | Implementer (frontend-dev) wired ALL 12 page catch sites through the helper, not only the load sites | The Goal pins "401 from ops on any of the 7 affected pages" — a 401 from `patchTenant`/`createInvitation` is the same dead-end as the load read. The dispatch names two catch sites for `settings/tenant` (`load` + `onSave`) and "same pattern" for the rest; welcome/complete carry load-only catches. Two-arg `(err, router)` signature kept as pinned; non-401 render message preserves the original `err.message` (pages' page-specific raw-throw fallbacks are superseded by the original message or the helper's `'Unable to complete the request.'` fallback) |
| 2026-11-11 | `pages.spec.tsx` gained a minimal `useRouter` mock (stable module-level router object) | The pages now call `useRouter`; the existing render specs mocked only `useSearchParams`. A stable object is required — an inline factory broke the pages' `useCallback`/`useEffect` dependency stability and looped the render specs. Only test file touched outside the new `session-error.spec.ts` |

## Acceptance criteria

- [x] AC1 — `apps/admin/src/lib/session-error.ts` exports a helper that, given a caught error and a router, redirects to `/accept/invite` if `err.status === 401` and returns a `render` outcome with the original message otherwise; no other branch navigates.
- [x] AC2 — `apps/admin/src/lib/session-error.spec.ts` proves both branches (401 → `router.push('/accept/invite')` invoked once; 403/404/500 → outcome `render` with the original message preserved). No mock of `fetch`; real `JourneyApiError` values.
- [x] AC3 — All 7 vulnerable pages (`settings/tenant`, `tenant-onboard/{welcome,organization,team,billing,settings,complete}`) route their `catch` through the helper; no page branches on `status` itself.
- [x] AC4 — `npx jest` (cwd `apps/admin`) passes; `npx tsc -p apps/admin/tsconfig.json --noEmit` exit 0; eslint on touched paths exit 0; `node scripts/gate-doc-integrity.mjs --quiet` exit 0 REGRESSION=0.
- [x] AC5 — No change to `apps/ops/` or `apps/ops/` or any backend under an external repo; no change to `apps/web`; no change to the wizard perimeter semantics (`/onboarding/*` remains bootstrap-scoped); the `x-admin-session-cookie` header stays as-is.

- [x] AC6 — frontend-lead QA-stage code review verdict ≥ A filed in `## Audit`; Status flips to `done` only in the same commit as the close verdict.

## AC waivers

(none)

## Verification

Executed 2026-11-11 (frontend-dev + frontend-testing lanes; re-verified by frontend-lead at review time; all exit 0):

- `npx jest` (cwd `apps/admin`) → exit 0; **9 suites, 98 tests** (90 pre-existing + 8 new); `session-error.spec.ts` has 401 → push ×1 to `/accept/invite`, 403/404/500 → render with original message, no-status / non-finite / plain-401-object / non-Error branches all tested.
- `npx tsc -p apps/admin/tsconfig.json --noEmit` → exit 0
- `cd apps/admin && npx eslint` (default formatter — `-f compact` unavailable in this workspace; both review lanes noted and re-ran with default) → exit 0
- `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `TOTALS  REGRESSION=0 HISTORICAL-DISCLOSED=290 PLACEHOLDER=1 UNDATED=0`, `VERDICT: PASS`
- `node scripts/gate-session-stamp-order.mjs` and `...future.mjs` → PASS
- `git status --short -- <ticket paths>` → empty at review start/end
- `git log --oneline c10dc78a..HEAD` → only `9e686168d`

Live venue verification not executed or claimed (this ticket is gates-only evidence).

## Audit

| Date | Agent | Verdict | Evidence |
| ---- | ----- | ------- | -------- |
| 2026-11-11 | frontend-testing | GREEN — 9 suites / 98 tests; tsc exit 0; doc-integrity REGRESSION=0 | `npx jest` exit 0; targeted `npx jest src/lib/session-error.spec.ts` → 8/8; coverage `session-error.ts 100% stmts / 92.85% branch / 100% funcs/lines` (uncovered 40,55 — defensive branches); `pages.spec.tsx` footprint:`mockRouter` stable but never cleared between tests (inert today); `settings/tenant/page.tsx` absent from coverage table (no fixture) — disclosed, not claimed |
| 2026-11-11 | frontend-lead | QA-stage code review: grade **A** — pass (floor met); AC6 met | Preconditions all PASS: ticket paths clean at `9e686168d`; both commits carry `Refs: TKT-350`; toolchain re-run clean (jest 98/98, tsc, eslint-default, doc-integrity REGRESSION=0). Per-criterion: Quality A · Pragmatic A− · Secure A · Production-grade A · Testability B+ · Goal & Scope A− · Hygiene A. 401 redirect proven at helper level (8 tests), not page level; settings-tenant fixture absent — disclosed, not claimed; call-site widening (12 catch bodies vs. the scope's "one call site per page") accepted with recorded reasoning in the decision log |
| 2026-11-11 | supervisor | CLOSE: Status in-progress → done; close verdict | Landing chain: `c10dc78a4` (the fix) + `9e686168d` (SHA fill) + this close commit. All ACs ticked: AC1–AC5 frontend-dev evidenced, AC6 frontend-lead A. Gates re-run PASS; index mirrored; never pushed |

## Files touched (TKT-350)

| File | Change | Refs |
| ---- | ------ | ---- |
| `apps/admin/src/lib/session-error.ts` | New shared helper `handleTenantJourneyError(err, router)` — 401 → `router.push('/accept/invite')` + `{ outcome: 'redirect' }`; any other status → `{ outcome: 'render'; message }` with the original message; absent/non-verifiable status is 500 semantics (render, never redirect) | c10dc78a4454f693b7bea7e8fb407c9ab18813be |
| `apps/admin/src/lib/session-error.spec.ts` | New unit spec — 8 tests; 401 → push invoked once with `/accept/invite`; 403/404/500 → `render` with original message; no-status / non-numeric-status / non-Error / numeric-401-object branches | c10dc78a4454f693b7bea7e8fb407c9ab18813be |
| `apps/admin/src/app/settings/tenant/page.tsx` | Both catch sites (`load`, `onSave`) rewired through the helper; `useRouter` added; `JourneyApiError` import removed | c10dc78a4454f693b7bea7e8fb407c9ab18813be |
| `apps/admin/src/app/tenant-onboard/welcome/page.tsx` | Load catch rewired through the helper; `useRouter` added; `JourneyApiError` import removed | c10dc78a4454f693b7bea7e8fb407c9ab18813be |
| `apps/admin/src/app/tenant-onboard/organization/page.tsx` | Both catch sites (`load`, `onSave`) rewired through the helper; `useRouter` added; `JourneyApiError` import removed | c10dc78a4454f693b7bea7e8fb407c9ab18813be |
| `apps/admin/src/app/tenant-onboard/team/page.tsx` | Both catch sites (`load`, `onInvite`) rewired through the helper; `useRouter` added; `JourneyApiError` import removed | c10dc78a4454f693b7bea7e8fb407c9ab18813be |
| `apps/admin/src/app/tenant-onboard/billing/page.tsx` | Both catch sites (`load`, `onSave`) rewired through the helper; `useRouter` added; `JourneyApiError` import removed | c10dc78a4454f693b7bea7e8fb407c9ab18813be |
| `apps/admin/src/app/tenant-onboard/settings/page.tsx` | Both catch sites (`load`, `onSave`) rewired through the helper; `useRouter` added; `JourneyApiError` import removed | c10dc78a4454f693b7bea7e8fb407c9ab18813be |
| `apps/admin/src/app/tenant-onboard/complete/page.tsx` | Load catch rewired through the helper; `useRouter` added; `JourneyApiError` import removed | c10dc78a4454f693b7bea7e8fb407c9ab18813be |
| `apps/admin/src/app/tenant-onboard/pages.spec.tsx` | `useRouter` added to the `next/navigation` mock (stable module-level router object); only pre-existing test file touched, required for the pages' new hook | c10dc78a4454f693b7bea7e8fb407c9ab18813be |
| `docs/tickets/TKT-350-tenant-admin-401-dead-end.md` | Status open → in-progress; AC1–AC5 ticked on executed evidence; two implementer decision-log rows appended; `## Files touched` added (this section) | c10dc78a4454f693b7bea7e8fb407c9ab18813be + this SHA-fill commit |
| `docs/tickets/README.md` | Index row status `open` → `in-progress` | c10dc78a4454f693b7bea7e8fb407c9ab18813be |
| `docs/sessions/2026-11-11.md` | Session section `2026-11-11T16:06:57+08:00` appended (implementation record, gate evidence, bookkeeping note) | c10dc78a4454f693b7bea7e8fb407c9ab18813be |

## Risks / open questions

- Delegated→acceptance bounce loop: if the admin surface cannot mint a new tenant session (ops restarts, consume-then-create wipe), `/accept/invite` renders the denial. No fix reaches that recovery without the durable-session-store Deferred row in ADR-041. This ticket navigates to the entry point — the user still needs an operator re-invite if the triggering invite is consumed.
- Cross-tenant leak surface: none — redirect is to the surface's unauthenticated entry; no per-tenant state crosses into a page that doesn't already carry one.
- The Deferred row for a durable recovery path remains open and out of scope.
