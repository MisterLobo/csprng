<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-277e — `apps/admin` Next.js UI

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend
- **Status:** open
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

## Files touched (TKT-277e)

- `docs/tickets/TKT-277e-admin-nextjs-ui.md` — new ticket (this file); landing SHA appended at close.
