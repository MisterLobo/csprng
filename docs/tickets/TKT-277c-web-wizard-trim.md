<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-277c — apps/web wizard trim + marketplace accept verification

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend
- **Status:** open
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); devops-qa (doc-integrity, pending); frontend-lead (closer, pending)
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`
- **Parent:** [TKT-277 ADR-027 admin-surface separation](TKT-277-adr027-admin-surface-replacement.md)
- **Depends on:** — (wave 1, no dependencies)
- **Wave:** 1
- **Blocks:** — (no children depend on this slice)
- **Linked ADRs:** [ADR-027 B1 admin web surface separation](../adr/ADR-027-b1-admin-surface-separation.md) (accepted 2026-10-19; amendment D1/D2/D5 is the authority); [ADR-025 tenant-isolated identity](../adr/ADR-025-tenant-isolated-identity.md) (§5 accept-branches-by-audience — `c.provider` accept stays on the marketplace surface)

## Goal

`apps/web` no longer carries the tenant wizard lane — the wizard pages (`apps/web/src/app/onboarding/{organization,team,billing,complete}`) move to `apps/admin` (owned by [TKT-277e](TKT-277e-admin-nextjs-ui.md)) — and the marketplace accept (`apps/web/src/app/auth/provider-invite-accept/page.tsx`) is verified unchanged: it still calls the gateway's `c.provider` accept, which is the marketplace-surface accept per D2/D5.

## Background / context

Parent [TKT-277](TKT-277-adr027-admin-surface-replacement.md) cuts the admin-surface re-placement into seven slices. This is slice 277c — the wave-1 apps/web trim.

Per amendment D1, the tenant onboarding lane (tenant create/configure, org/team/billing wizard, provisioning status/retry, team invites, completion, tenant settings) moves out of `apps/web` and the gateway onto the admin surface. `apps/web` keeps marketplace flows only (consumer/provider signup, provider invite accept, provider profile/availability, booking, discovery). Per D2/D5, the `c.provider` invite accept stays on the marketplace surface — `apps/web/src/app/auth/provider-invite-accept/page.tsx` is unchanged.

What exists at cut (verified): `apps/web/src/app/onboarding/` contains `organization/`, `team/`, `billing/`, `complete/` page directories + `layout.tsx`, `error.tsx`, `loading.tsx`, `page.tsx`, `WizardShell.tsx`, `wizard-ui.ts`. The `NavMenu.tsx` component links to `/onboarding`. The marketplace accept `apps/web/src/app/auth/provider-invite-accept/page.tsx` exists and imports `providerApi` (4 occurrences — the provider journey API client). No file outside `apps/web/src/app/onboarding/` imports from the onboarding directory (verified: `grep -rn "from.*onboarding" apps/web/src/ | grep -v "apps/web/src/app/onboarding/"` returns nothing).

## Scope

- In scope:
  - Remove the wizard pages from `apps/web` (`apps/web/src/app/onboarding/` directory and its contents).
  - Remove the NavMenu link to `/onboarding` (the page no longer exists after the trim).
  - Verify the marketplace accept (`apps/web/src/app/auth/provider-invite-accept/page.tsx`) is unchanged — it still calls the gateway's `c.provider` accept via `providerApi`.
- Out of scope / non-goals:
  - The new home of the wizard pages (`apps/admin` — owned by [TKT-277e](TKT-277e-admin-nextjs-ui.md)).
  - The gateway's participant half (provider accept, provider-facing reads) — unchanged, stays on the gateway.
  - Marketplace flows (consumer/provider signup, booking, discovery, provider profile/availability) — unchanged, stay in `apps/web`.
  - Any change to `apps/web/src/app/auth/provider-invite-accept/page.tsx` — it is verified, not modified.
  - Any change to `docs/design/onboarding/` mockups — frozen by `gate-onboarding-frozen.mjs`.

### Consumed interfaces — where each boundary sits

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| `apps/web` onboarding pages | removes the wizard pages from `apps/web` | TKT-277e owns the wizard's new home in `apps/admin` |
| `apps/web/src/app/auth/provider-invite-accept/` | verifies the marketplace accept is unchanged | the gateway owns the `c.provider` accept endpoint |
| `apps/web` NavMenu | removes the `/onboarding` link (the page is gone) | TKT-277e owns the admin-surface navigation |
| `docs/design/onboarding/` mockups | not touched (frozen) | `gate-onboarding-frozen.mjs` owns the freeze |

## Implementation details

- **The trim is a removal, not a migration.** The wizard pages are deleted from `apps/web`. Their new home is `apps/admin` (TKT-277e's work). This slice does not move or rewrite the pages — it removes them from `apps/web`.
- **The marketplace accept is verified, not modified.** AC2 checks that `apps/web/src/app/auth/provider-invite-accept/page.tsx` still exists and still imports `providerApi`. This is a regression guard — it passes both before and after the trim. If the trim accidentally removes or modifies the marketplace accept, this AC fails.
- **The NavMenu link must be removed.** `apps/web/src/components/NavMenu.tsx:24` links to `/onboarding` — a page that no longer exists after the trim. Leaving the link would produce a 404 for users who click "Onboarding" in the nav.
- **No imports to fix.** Verified at cut: no file outside `apps/web/src/app/onboarding/` imports from the onboarding directory. The trim is a clean removal — no dangling imports.

## Plan

1. frontend-dev: remove `apps/web/src/app/onboarding/` directory and its contents.
2. frontend-dev: remove the `/onboarding` link from `apps/web/src/components/NavMenu.tsx`.
3. frontend-dev: verify `apps/web/src/app/auth/provider-invite-accept/page.tsx` is unchanged (still imports `providerApi`).
4. QA gate (owner: frontend-testing + frontend-qa): run `npx nx run @csprng/web:test` (or the scoped test command) → exit 0; record results in `## Audit`.
5. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-19 | Cut as TKT-277c, wave 1, no dependencies | The apps/web trim is independent of the other slices — it removes pages from `apps/web` and verifies the marketplace accept is unchanged. No upstream dependencies: the pages exist at cut, the marketplace accept exists at cut. Wave 1 because it can start immediately. | Wave 2 (rejected: no dependency justifies delay — the trim is independent); folding into 277e (rejected: one ticket = one lane, one close bar — the trim is a removal from apps/web, 277e is a creation in apps/admin) |
| 2026-10-19 | Status cut `open` (not `draft`) | The README's open bar is met at cut: scope is stated with both boundary lists + the consumed-interfaces boundary table, every AC carries a command-based pass bar, the responsible agent is named, and the work may land. The trim is a focused removal — three concrete ACs. | `draft` (rejected: the open bar is met — the trim's scope is fixed by D1/D2) |
| 2026-10-19 | 3 ACs — directory removal, marketplace accept verification, NavMenu link removal | The trim has three concrete outcomes: the onboarding directory is gone from apps/web (AC1), the marketplace accept is unchanged (AC2 — regression guard), the NavMenu link is removed (AC3). No file outside apps/web imports from the onboarding directory (verified at cut), so there are no dangling imports to fix — no AC needed for that. | A single "trim complete" AC (rejected: vacuous — the directory could be removed and the NavMenu link left behind); an AC for each removed file (rejected: the directory-level bar is the natural granularity — per-file bars add noise without adding coverage) |
| 2026-10-19 | AC2 (marketplace accept verification) passes at cut — it is a regression guard | AC2 checks that the marketplace accept is UNCHANGED by the trim. It should pass both before and after — that is the point. If the trim accidentally removes or modifies the marketplace accept, AC2 fails. The bar is not vacuous: it asserts the file exists and imports `providerApi`, which is the actual import in the file (verified at cut: `grep -c "providerApi"` returns 4). | Dropping AC2 because it passes at cut (rejected: a regression guard that passes at cut is correct — it must CONTINUE to pass after the trim); changing AC2 to assert the file is MODIFIED (rejected: the trim must NOT modify the marketplace accept — D2/D5 say it is unchanged) |

## Acceptance criteria

<!-- AC STANDARD: each AC carries its own pass bar — one command with expected output/exit code. -->
<!-- TESTED at cut: AC1 correctly unsatisfied (directory exists), AC2 passes (regression guard), AC3 correctly unsatisfied (link exists). -->

- [ ] AC1 — `apps/web` no longer carries the wizard lane. Pass bar: `test ! -d apps/web/src/app/onboarding && echo "wizard lane removed from apps/web"` → exit 0, prints `wizard lane removed from apps/web`. (The wizard pages moved to `apps/admin`; their absence from `apps/web` is the proof the trim landed.)
- [ ] AC2 — The marketplace accept is unchanged: `apps/web/src/app/auth/provider-invite-accept/page.tsx` still exists and calls the gateway's `c.provider` accept via `providerApi`. Pass bar: `test -s apps/web/src/app/auth/provider-invite-accept/page.tsx && grep -c "providerApi" apps/web/src/app/auth/provider-invite-accept/page.tsx` → exit 0, prints ≥ 1. (Regression guard — passes at cut with count 4; must continue to pass after the trim.)
- [ ] AC3 — The NavMenu no longer links to the removed `/onboarding` page. Pass bar: `grep -c "/onboarding" apps/web/src/components/NavMenu.tsx` → prints 0; exit 0. (The link is removed because the page is gone — leaving it would produce a 404.)

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence at cut:

```
test ! -d apps/web/src/app/onboarding && echo "wizard lane removed from apps/web"
  → exit 1 — directory EXISTS (correctly unsatisfied) [AC1]

test -s apps/web/src/app/auth/provider-invite-accept/page.tsx && grep -c "providerApi" apps/web/src/app/auth/provider-invite-accept/page.tsx
  → exit 0, prints 4 — PASS (regression guard — passes at cut, must continue to pass) [AC2]

grep -c "/onboarding" apps/web/src/components/NavMenu.tsx
  → prints 1 — FAIL (correctly unsatisfied — link exists, must be 0 after trim) [AC3]
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | project-manager | Ticket cut: scope + command-based ACs + owner stated | gates run pre-commit; see `## Verification`; landing SHA appended at close |

## Risks / open questions

- **The wizard pages' new home is TKT-277e's work.** This slice removes the pages from `apps/web`; it does not move or rewrite them. If TKT-277e has not landed when this slice closes, the pages are in neither `apps/web` nor `apps/admin` — a gap. The wave structure handles this: 277c is wave 1, 277e is wave 2. The parent's plan states the order.
- **No imports to fix (verified at cut).** `grep -rn "from.*onboarding" apps/web/src/ | grep -v "apps/web/src/app/onboarding/"` returns nothing — no file outside the onboarding directory imports from it. The trim is a clean removal. If a future change introduces such an import, the trim must be revisited.
- **Shared tree.** The working tree carries other lanes' uncommitted work. The frontend-dev stages only `apps/web/src/app/onboarding/` and `apps/web/src/components/NavMenu.tsx` paths by explicit pathspec.

## Files touched (TKT-277c)

- `docs/tickets/TKT-277c-web-wizard-trim.md` — new ticket (this file); landing SHA appended at close.
