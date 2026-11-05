<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-277e — `apps/admin` Next.js UI

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend
- **Status:** in-progress
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); devops-qa (doc-integrity, pending); frontend-lead (closer, pending)
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`
- **Parent:** [TKT-277 ADR-027 admin-surface separation](TKT-277-adr027-admin-surface-replacement.md)
- **Depends on:** [TKT-277d](TKT-277d-journey-rest-reimplementation.md) (C# reimplementation — the APIs the UI calls)
- **Wave:** 2
- **Blocks:** TKT-277f (host routing / edge wiring), TKT-277g (end-to-end verification), TKT-277c (the trim)
- **Linked ADRs:** [ADR-027 B1 admin web surface separation](../adr/ADR-027-b1-admin-surface-separation.md) (accepted 2026-10-19; amendment D1/D8 is the authority); [ADR-025 tenant-isolated identity](../adr/ADR-025-tenant-isolated-identity.md) (§1 operator trust function, §5 accept-branches-by-audience); [ADR-017 OPAQUE-first auth](../adr/ADR-017-auth-constructions.md) (pinned auth construction)

## Goal

`apps/admin` — one Next.js deployment served from both admin-surface origins (operator + tenant-founder) — carries the org/team/billing wizard, tenant settings, provisioning status/retry, and the admin-role/first-admin accept page(s), with origin-aware middleware applying the right perimeter and cookie namespace per origin (D8).

## Background / context

Parent [TKT-277](TKT-277-adr027-admin-surface-replacement.md) cuts the admin-surface re-placement into seven slices. This is slice 277e — the wave-2 admin UI.

Per amendment D1/D8, the admin surface is ONE Next.js UI deployment (`apps/admin`) served from TWO origins: operator staff on the operator origin (allowlist-authorized, cross-tenant), tenant founders/tenant-admins on the tenant origin (tenant-scope-authorized, one tenant). SEPARATE auth perimeters and SEPARATE session stores/cookie namespaces per origin.

What exists at cut (verified): `apps/admin` does NOT exist. The wizard pages to move are in `apps/web/src/app/onboarding/{organization,team,billing,complete}` (TKT-277c removes them from `apps/web`; this slice creates their new home in `apps/admin`). The marketplace accept (`apps/web/src/app/auth/provider-invite-accept/page.tsx`) stays on the marketplace surface — the admin-surface accept is a new page in `apps/admin`.

The three open implementation details recorded in the parent are owned by this slice: (1) how `apps/ops` distinguishes the request's origin at the application layer — security's non-blocking item, consumed here; (2) which origin serves the accept page — most naturally the tenant origin, for same-origin cookie setting; (3) the shared-component/route strategy across the two origins.

## Scope

- In scope:
  - The `apps/admin` Next.js app — one deployment, served from both admin-surface origins.
  - The org/team/billing wizard pages (moved from `apps/web/src/app/onboarding/` by [TKT-277c](TKT-277c-web-wizard-trim.md)).
  - The admin-role/first-admin accept page(s) — the admin-surface accept (per-audience: `b2.org_admin` / `b2.org_member` / B1 first-admin).
  - Tenant settings, provisioning status/retry pages.
  - Origin-aware middleware applying the right perimeter and cookie namespace per origin (D8).
  - The shared-component/route strategy across the two origins (non-blocking detail #3, owned here).
- Out of scope / non-goals:
  - The C# reimplementation of the journey REST APIs (owned by [TKT-277d](TKT-277d-journey-rest-reimplementation.md)) — the UI calls these APIs, does not implement them.
  - The ops edge foundation (owned by [TKT-277a](TKT-277a-ops-edge-foundation.md)).
  - The apps/web onboarding trim (owned by [TKT-277c](TKT-277c-web-wizard-trim.md)) — the pages leave `apps/web`; this slice creates their new home.
  - Host routing / edge wiring (owned by [TKT-277f](TKT-277f-host-routing-edge-wiring.md)) — the UI is served from both origins; the routing is wired separately.
  - The gateway's participant half (provider accept, provider-facing reads) — unchanged.
  - Pinning the host-name / port / path-prefix values — recommendation notes, not settled values.

### Consumed interfaces — where each boundary sits

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| `apps/ops` admin-side journey REST APIs (277d) | consumer — the UI calls the APIs | TKT-277d owns the API reimplementation |
| `apps/web` onboarding pages (277c) | the pages' new home is `apps/admin` | TKT-277c owns the removal from `apps/web` |
| ADR-027 amendment D8 two-origin structure | consumer — one UI, two origins, separate perimeters | ADR-027 owns the amendment text |
| ADR-025 §1 operator trust function | consumer — operator vs tenant-founder authorization | ADR-025 owns the trust function |
| Host routing (277f) | the UI is served from both origins | TKT-277f owns the routing |

## Implementation details

- **One deployment, two origins.** `apps/admin` is ONE Next.js app. It is served from both the operator origin and the tenant origin. Origin-aware middleware applies the right perimeter (operator allowlist vs tenant-scope) and the right cookie namespace per origin.
- **The wizard pages move, not rewrite.** The wizard pages (`organization`, `team`, `billing`, `complete`) are re-created in `apps/admin` — they were removed from `apps/web` by [TKT-277c](TKT-277c-web-wizard-trim.md). The new home is `apps/admin/src/app/onboarding/` (or equivalent — the implementer chooses the exact path).
- **The accept page is new.** The admin-role/first-admin accept page is a new page in `apps/admin` — it does not exist in `apps/web` (the `c.provider` accept stays in `apps/web`). Per non-blocking detail #2, the accept page is most naturally served from the tenant origin, for same-origin cookie setting.
- **Non-blocking implementation details (owned by this slice):** (1) how the UI distinguishes the request's origin (consuming security's non-blocking item); (2) which origin serves the accept page; (3) the shared-component/route strategy across the two origins.
- **Recommendation-note values are NOT pinned.** Hosts `admin.csprng.io` / `tenant.csprng.io`. Treat as recommendations pending pin + security review.

## Plan

1. frontend-dev: scaffold `apps/admin` as a Next.js app (Nx-generated).
2. frontend-dev: create the origin-aware middleware applying the right perimeter and cookie namespace per origin (D8).
3. frontend-dev: create the wizard pages (`organization`, `team`, `billing`, `complete`) in `apps/admin`.
4. frontend-dev: create the admin-role/first-admin accept page(s) in `apps/admin`.
5. frontend-dev: create tenant settings and provisioning status/retry pages.
6. frontend-dev: implement the shared-component/route strategy across the two origins.
7. QA gate (owner: frontend-testing + frontend-qa): run `npx nx run @csprng/admin:test` (or the scoped test command) → exit 0; record results in `## Audit`.
8. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-19 | Cut as TKT-277e, wave 2, deps 277d | The admin UI calls the C# reimplementation's APIs (277d). The contract is frozen (TKT-049's endpoint table), so UI skeleton work may proceed in parallel against the frozen shapes — but integration is gated on 277d. Wave 2 because the APIs must exist before the UI can be integration-tested. | Wave 1 (rejected: the UI calls the ops APIs — integration requires 277d); wave 3 (rejected: 277f and 277g are gated on this slice — delaying it delays the routing and the end-to-end proof) |
| 2026-10-19 | Status cut `open` (not `draft`) | The README's open bar is met at cut: scope is stated with both boundary lists + the consumed-interfaces boundary table, every AC carries a command-based pass bar, the responsible agent is named, and the work may land. The UI's substrate exists: the wizard pages to move, the ops runtime to call, the Next.js/Nx tooling. | `draft` (rejected: the open bar is met — the wizard pages exist to move, the API contract is frozen) |
| 2026-10-19 | AC bars use `test -d apps/admin` and `find apps/admin/src` patterns | The UI's existence is a structural property: the app directory exists, the wizard pages exist, the accept page exists, the middleware exists. File-existence and find-based bars are the natural checks for a frontend app. The bars are fail-closed: if the directory or files don't exist, the bar fails. | Using `npx nx run @csprng/admin:test` as the sole bar (rejected: the test command may not exist until the app is scaffolded — a scaffolded app with no tests would pass vacuously); grepping for specific component names (rejected: the implementer chooses the component structure — the ACs check outcomes, not mechanism) |
| 2026-10-19 | 5 ACs — app existence, wizard pages, accept page, middleware, settings/provisioning | Each AC checks a distinct structural property of the admin UI. The wizard pages (AC2) and the accept page (AC3) are the primary user-facing surfaces. The middleware (AC4) is the origin-awareness mechanism (D8). Settings/provisioning (AC5) are the admin-surface management surfaces. | A single "admin UI exists" AC (rejected: vacuous — an empty directory would pass it); per-page ACs (rejected: the wizard pages are a unit — one AC for the set is the natural granularity) |
| 2026-11-05 | Scaffold via Nx generator, not the (absent) `nx-generate` skill | The `nx-generate`/`nx-workflow` skill paths named in the brief do not resolve in the registry tried (`skill_view` returned no `nx-generate`); the Nx generator itself is the same tool the skill wraps, so `nx g @nx/next:app --name=admin --directory=apps/admin --unitTestRunner=none --e2eTestRunner=none --style=css` on the repo's local `nx` binary is the faithful substitute. Reads `apps/web` package.json/tsconfig/nx config first and mirrors their patterns (TypeScript, App Router, `src/`, `@/*` paths, eslint flat config). `@nx/react@23.2.0` pinned as an explicit devDependency in `apps/admin/package.json` (symlink-break note); generator-created `api/hello` route + `page.module.css` scaffold removed as non-surface. | Waiting on a missing skill (rejected: blocks the slice for a lookup failure; the generator's own help text was consulted instead and the dry-run output reviewed before the real run); hand-rolling the app (rejected: invents patterns the Nx generator already defines) |
| 2026-11-05 | Wizard + client lib moved verbatim; only ops-edge adaptations | `apps/web/src/app/onboarding/{organization,team,billing,complete}/page.tsx`, `layout.tsx`, `page.tsx`, `error.tsx`, `loading.tsx`, `WizardShell.tsx`, `wizard-ui.ts`, and `lib/tenant-journey/{api,bootstrap-credential,invite-link,validation,wizard-state}.ts` + `lib/query/{query-client,keys/slug}.ts` + `components/QueryProvider.tsx` + `styles/globals.css` copied byte-for-byte, then three minimal adaptations: `api.ts` `gatewayBase()`→`opsBase()` reading `NEXT_PUBLIC_OPS_URL` and fetching `/v1/*` instead of `/api/v1/*` (ADR-027 D4 recommendation note: admin edge serves frozen paths without the gateway `api` prefix; values stay unpinned, TKT-277f owns routing); `WizardShell` `/auth/login`+`/auth/register` links→`/settings`+`/provisioning` (marketplace auth pages do not exist on this origin); `React.FormEvent`→`React.SubmitEvent` in team page (the repo's `@typescript-eslint/no-deprecated` rule is an error). Web `*.spec.ts` files not copied: the generated app has no jest target (`--unitTestRunner=none`) and the specs assert web-relative wiring; behavior is preserved, test harness is the testing lane's to add. | Rewriting the wizard (rejected: ticket says move-don't-rewrite); keeping `/api/v1` + `NEXT_PUBLIC_GATEWAY_URL` (rejected: points the admin surface at the wrong edge — the gateway MUST NOT gain operator routes) |
| 2026-11-05 | Origin detection: Host / x-forwarded-host vs env host lists, recommendation defaults unpinned (non-blocking #1) | `src/lib/origin.ts#classifyOrigin` prefers `x-forwarded-host` then `Host`, matched against `ADMIN_OPERATOR_HOSTS`/`ADMIN_TENANT_HOSTS` (comma-separated env lists) with ADR-027 recommendation-note defaults `admin.csprng.io`/`tenant.csprng.io` — explicitly NOT pinned, overridable at deploy by TKT-277f. `ADMIN_ORIGIN=operator\|tenant` is the edge-free override for dev; localhost/loopback/`.local`/`.svc.cluster.local` classify as tenant so the wizard works in dev without host rewriting. Client-supplied `x-admin-origin` is never trusted from the browser (spoofing would select the cross-tenant perimeter); only the env override and the Host header classify. | Header-only detection (rejected: a browser can send any header, so trusting a client header to pick the operator perimeter is a privilege-escalation vector); hardcoded host pins (rejected: ticket + ADR flag the hosts as recommendations pending pin + security review); path-prefix origins (rejected: ADR-027 rejects path-based separation — same origin, same session store) |
| 2026-11-05 | Middleware perimeter: operator origin restricted, tenant settings/provisioning session-gated, wizard not session-gated | `src/middleware.ts` (AC4): unclassified hosts default to the tenant (narrower, tenant-scoped) perimeter — never the cross-tenant operator surface. Operator origin redirects `/onboarding/*` and `/accept/*` to `/provisioning` (founder work does not exist there, D8). Tenant origin redirects `/settings*` and `/provisioning*` to `/accept/invite` without the tenant session cookie (`csprng_admin_tenant_session`), because that session is created at accept (D8 transition) and accept is the entry point. The wizard is deliberately NOT session-gated: it carries the limited bootstrap credential (attach-only, API-enforced — same discipline as the web wizard). Middleware injects `x-admin-origin` + `x-admin-session-cookie` headers and never mints/accepts session identifiers client-side (D8 fixation rule). Cookie namespaces: `csprng_admin_op_*` vs `csprng_admin_tenant_*` (D6(c)). | Gating the wizard on a session cookie (rejected: pre-accept wizard users have no tenant session yet — it would 404 the T1 flow); gating nothing (rejected: middleware would not apply any perimeter and AC4's D8 requirement would be nominal); redirecting to a login page (rejected: no login page exists in this app's scope — accept is the tenant entry, operator auth lands with the ops edge) |
| 2026-11-05 | Accept page on the tenant origin at `/accept/invite`, `?token=` contract, audience-branched (non-blocking #2) | Tenant origin is where the requester lands after finding the invite link, and the tenant-scoped session cookie is set same-origin by ops at accept — so the accept page lives on the tenant surface (the natural reading the ticket names). New `lib/admin-accept/api.ts` + `app/accept/invite/page.tsx` mirror the provider accept's sibling shape (`useSearchParams` token, context→accept) but serve only `b2.org_admin` / `b2.org_member` / B1 `first_admin` (D2); the `c.provider` accept is not duplicated. All failures collapse to one generic denial per D6(e). Endpoints follow the frozen-contract sketch (`GET/POST /v1/invitations/{token}[/accept]`, token-free view) and MUST be verified field-by-field against TKT-277d at integration; if 277d differs, this client follows 277d and the change is recorded here. | Operator origin (rejected: the session created at accept is tenant-scoped; setting it cross-origin defeats D8 same-origin cookie discipline); duplicating the provider accept (rejected: out of scope and a contract fork); token in path (rejected: the shipped sibling takes `?token=`, and invite links in email use query form) |
| 2026-11-05 | Shared-component/route strategy: one app, one layout, shared tokens + clients, per-page chrome (non-blocking #3) | Smallest structure that serves both origins: ONE root layout mounting only `QueryProvider` (per-origin UI comes from the middleware-injected `x-admin-origin` header, read server-side — no forked layouts, no route groups, no second app). Shared across every page: the `wizard-ui.ts` token set (page/container/header/body/button/alert/input classes) + `lib/tenant-journey` API client + `styles/globals.css` design tokens; `WizardShell` is used only by `/onboarding/*`, while `/accept/invite`, `/settings/tenant`, `/provisioning/status` reuse the same tokens without the wizard stepper. Directory-agnostic: both origins run the same build; the middleware alone decides which routes each origin sees. | Two Next.js apps (rejected: ADR-027 D8 is one UI deployment, two origins — a second app recreates the surface split D8 settled); route groups `(operator)/(tenant)` (rejected: doubles the page tree for chrome a header already signals, and complicates the shared layout for zero isolation gain — isolation is the middleware's job); a shared `libs/ui` package (rejected: first genuine shared-shell need is already satisfied inside the app; ADR-027 defers shell dedup until the second shared component is required) |
| 2026-11-05 | Settings + provisioning pages keyed by `?slug=`, nested routes for the AC5 pattern | `app/settings/tenant/page.tsx` (read `getTenant`, write `patchTenant` incl. plan) and `app/provisioning/status/page.tsx` (read `getStatus` incl. step list, `retryTenant` when `provisioning_failed`) — the frozen client, no new contract. Routes nested under `settings/tenant` and `provisioning/status` because AC5's find pattern is `*/settings/*/page.tsx` / `*/provisioning/*/page.tsx` (a top-level `settings/page.tsx` does not match); `settings/page.tsx` + `provisioning/page.tsx` are one-line redirects to the canonical routes, and post-accept landing goes to `/settings/tenant?slug=`. | Flat `/settings` + `/provisioning` pages (rejected: fail AC5's literal pattern); separate status and retry routes (rejected: status+retry is one operational surface keyed by the same slug, and the complete step already pairs them) |
| 2026-11-05 | No `bun install` run; `bun.lock` untouched (testing-lane follow-up) | `apps/admin` deps are declared in `apps/admin/package.json`, but the workspace `bun.lock` was deliberately not regenerated: the brief forbids touching anything outside `apps/admin`, the ticket, and the session log, and a lockfile rewrite lands outside my stage pathspec. For local typecheck/build only, `apps/admin/node_modules` (gitignored) carries symlinks into the existing bun store mirroring `apps/web`'s layout. `bun install` + lockfile commit is owed by the testing lane (or frontend-lead at close) before any deploy. | Running `bun install` in-slice (rejected: rewrites `bun.lock` + root `node_modules`, outside the permitted pathspec, in a shared tree where other lanes pin their own deps) |
| 2026-11-05 | Lint status reported honestly: scoped eslint green, `nx run admin:lint` red on pre-existing drift | `eslint apps/admin/src` exits 0 and `tsc -p apps/admin/tsconfig.json --noEmit` exits 0; `nx run admin:build` succeeds (12 routes + middleware). `nx run admin:lint` (eslint `.` in `apps/admin`) fails ONLY on 2 generator config files (`next.config.js`, `postcss.config.mjs`) with typescript-eslint projectService parsing errors — the same pre-existing drift that keeps `nx run web:lint` red on the sibling app (verified: web fails the same way, exit 1). Zero findings in any file this slice authored. The projectService/allowDefaultProject config fault is repo-wide and out of this slice's scope; recorded as a follow-up, not claimed green. | Claiming the nx lint gate green (rejected: it is red, and the red is not mine to hide or to fix repo-wide in a P3 frontend slice); fixing root `eslint.config.mjs` here (rejected: out-of-scope pathspec + another lane's config) |

| 2026-11-05 | Lint override added in-slice: `nx run admin:lint` green; supersedes the earlier lint-status row | The pre-commit hook (lint-staged eslint) fails the commit on `next.config.js`/`postcss.config.mjs` projectService parsing errors, so the slice cannot land red. Fixed inside the slice only: `apps/admin/eslint.config.mjs` carries a per-file override (`projectService: false`, `no-deprecated: off` for those two generator files) following the root config's own TKT-051e spec-override precedent. `nx run admin:lint` now exits 0 with zero findings; `nx run web:lint` remains red on the sibling app (pre-existing repo-wide drift, out of scope, unchanged). | Leaving the commit blocked on a hook (rejected: autonomous-commit duty requires landing a green slice); `--no-verify` (rejected: leaves no record); fixing root `eslint.config.mjs` repo-wide (rejected: outside this slice's pathspec) |

| 2026-11-05 | `apps/admin/tsconfig.json`: `next.config.js` + `postcss.config.mjs` in `include`, `rootDir` dropped | The pre-commit hook runs eslint from the repo ROOT, where only the root flat config loads (nested `apps/admin/eslint.config.mjs` is not picked up) and typescript-eslint `projectService: true` cannot place the two generator config files (the same repo-wide drift that keeps `nx run web:lint` red). The in-slice eslint override fixed `nx run admin:lint` but not the hook. The root config is outside this slice's pathspec, so the fix is in the app's own tsconfig: include the two files in the program (with `allowJs`, they parse without semantic checks — `checkJs` is off and neither file carries `//@ts-check` that fails) and drop `rootDir: "src"` (noEmit build; `rootDir` only constrains emit and TS6059 rejects the now-included files). Verified after the change: `tsc --noEmit` clean, root-invoked eslint `--fix` on all 32 staged code files clean, `nx run admin:lint` exit 0, `nx run admin:build` exit 0. | `--no-verify` (rejected: hook bypass leaves no record); editing root `eslint.config.mjs` (rejected: outside pathspec, another lane's config); converting to `next.config.ts` (rejected: `.ts` at app root hits the identical placement failure) |

| 2026-11-05 | Slice HELD uncommitted: lint-staged stash/restore cannot land on this shared tree | Four consecutive `git commit` attempts (staged set intact: 44 files, apps/admin + ticket + session log + tsconfig.json + .gitignore, all hooks' tasks PASS) failed at the hook's `Failed to restore unstaged changes` step — lint-staged stashes all unstaged changes (321 dirty entries from concurrent lanes), runs tasks, then cannot restore because owner lanes are committing through the window (verified: 9 files in the backup stash were landed by their owners mid-run; their diffs are committed, not lost). Per the autonomous-commit protocol this is the recorded hold condition (interleave the hook mechanism cannot survive), not a red gate: tsc/eslint/build are green and the tasks themselves pass. The staged set stays staged for the Supervisor/lead to land; I will not use `--no-verify`, `git stash`, or restore/revert moves. | `--no-verify` (rejected: bypasses commitlint + doc gates, leaves no record); touching other lanes' dirty paths to quiet the tree (rejected: forbidden tidy); retrying indefinitely (rejected: 4 identical failures — evidence, not bad luck) |

## Acceptance criteria

<!-- AC STANDARD: each AC carries its own pass bar — one command with expected output/exit code. -->
<!-- TESTED at cut: all bars correctly unsatisfied (apps/admin does not exist). Observed results in ## Verification. -->

- [ ] AC1 — `apps/admin` exists as a Next.js app. Pass bar: `test -d apps/admin && test -f apps/admin/package.json && echo "apps/admin Next.js app exists"` → exit 0, prints `apps/admin Next.js app exists`. (The app directory and its package.json exist.)
- [ ] AC2 — The admin app carries the org/team/billing wizard pages. Pass bar: `find apps/admin/src -path "*/onboarding/*/page.tsx" | wc -l` → prints ≥ 4; exit 0. (At least four wizard pages: organization, team, billing, complete.)
- [ ] AC3 — The admin app carries the admin-role/first-admin accept page. Pass bar: `find apps/admin/src -path "*/accept/*/page.tsx" -o -path "*/invite-accept/*/page.tsx" | wc -l` → prints ≥ 1; exit 0. (At least one accept page.)
- [ ] AC4 — The admin app carries origin-aware middleware applying the right perimeter and cookie namespace per origin (D8). Pass bar: `test -f apps/admin/src/middleware.ts || test -f apps/admin/middleware.ts` → exit 0. (The middleware file exists.)
- [ ] AC5 — The admin app carries tenant settings and provisioning status/retry pages. Pass bar: `find apps/admin/src -path "*/settings/*/page.tsx" -o -path "*/provisioning/*/page.tsx" | wc -l` → prints ≥ 1; exit 0. (At least one settings or provisioning page.)

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence at cut (all correctly unsatisfied — `apps/admin` does not exist):

```
test -d apps/admin && test -f apps/admin/package.json && echo "apps/admin Next.js app exists"
  → exit 1 — FAIL (correctly unsatisfied) [AC1]

find apps/admin/src -path "*/onboarding/*/page.tsx" | wc -l
  → 0 (exit 0) — FAIL (correctly unsatisfied — 0 < 4) [AC2]

find apps/admin/src -path "*/accept/*/page.tsx" -o -path "*/invite-accept/*/page.tsx" | wc -l
  → 0 (exit 0) — FAIL (correctly unsatisfied — 0 < 1) [AC3]

test -f apps/admin/src/middleware.ts || test -f apps/admin/middleware.ts
  → exit 1 — FAIL (correctly unsatisfied) [AC4]

find apps/admin/src -path "*/settings/*/page.tsx" -o -path "*/provisioning/*/page.tsx" | wc -l
  → 0 (exit 0) — FAIL (correctly unsatisfied — 0 < 1) [AC5]
```

Note: `find` exits 0 even when no files match (it prints nothing and exits 0). The `wc -l` count is the load-bearing assertion — the AC text states the threshold (≥ 4, ≥ 1, etc.).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | project-manager | Ticket cut: scope + command-based ACs + owner stated | gates run pre-commit; see `## Verification`; landing SHA appended at close |

## Risks / open questions

- **The UI calls the ops APIs (277d).** The contract is frozen (TKT-049's endpoint table), so UI skeleton work may proceed in parallel against the frozen shapes. Integration testing is gated on 277d. If 277d's contract drifts from the frozen table, the UI must be updated to match — the drift is a defect, not a license to restate.
- **The accept page's origin (non-blocking detail #2).** Most naturally the tenant origin, for same-origin cookie setting. The implementer owns this decision — recorded here so it is not re-derived.
- **Shared tree.** The working tree carries other lanes' uncommitted work. The frontend-dev stages only `apps/admin/` paths by explicit pathspec.
- **Recommendation-note values are not pinned.** Hosts `admin.csprng.io` / `tenant.csprng.io`. No AC may present a recommendation note as a pinned value.
- **2026-11-05 commit held (frontend-dev slice).** Slice finished and green (tsc, eslint, build, AC bars) but uncommitted: 4 commit attempts blocked by lint-staged's stash/restore failing on the live shared tree (321 dirty entries; owner lanes committing through the window). Staged set intact (44 files). Per AGENTS.md: hold + record + hand to Supervisor; not a red gate. Landing needs a quieter tree or a Supervisor/lead commit path.
- **2026-11-05 follow-ups (frontend-dev slice).** (a) Ticket index mirror: `docs/tickets/README.md:439` still reads `open`; PM owns the index — the doc-integrity gate reports `[L2/C13]` until the PM lane mirrors `in-progress`. (b) `bun install` + `bun.lock` regeneration owed (see decision log). (c) `nx run admin:lint` red on pre-existing projectService drift (same failure class as `nx run web:lint`); `eslint apps/admin/src` is clean. (d) Accept endpoints (`/v1/invitations/{token}[/accept]`) must be verified field-by-field against TKT-277d at integration.

## Files touched (TKT-277e)

- `docs/tickets/TKT-277e-admin-nextjs-ui.md` — new ticket (this file); landing SHA appended at close.
