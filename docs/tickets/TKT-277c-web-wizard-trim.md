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
- **Depends on:** [TKT-277a](TKT-277a-ops-edge-foundation.md) (the ops edge foundation — the admin surface's HTTP edge in `apps/ops`), [TKT-277b](TKT-277b-accept-entry-point-security.md) (the security ruling on the unauthenticated accept entry point), [TKT-277d](TKT-277d-journey-rest-reimplementation.md) (the C# reimplementation of the admin-side journey REST APIs in `apps/ops` — the new home's backend), [TKT-277e](TKT-277e-admin-nextjs-ui.md) (the `apps/admin` Next.js UI — the wizard's new home), [TKT-277f](TKT-277f-host-routing-edge-wiring.md) (host routing / edge wiring — the new home's origins), [TKT-277g](TKT-277g-end-to-end-verification.md) (the end-to-end composed verification — owns the path-preservation proof this removal depends on), [TKT-277h](TKT-277h-tenant-onboarding-freeze-enforcement.md) (the tenant-onboarding freeze + commit-time authorization gate — owns the freeze this removal waits behind)
- **Wave:** 4 (the last wave)
- **Blocks:** — (no children depend on this slice)
- **Linked ADRs:** [ADR-027 B1 admin web surface separation](../adr/ADR-027-b1-admin-surface-separation.md) (accepted 2026-10-19; amendment D1/D2/D5 is the authority); [ADR-025 tenant-isolated identity](../adr/ADR-025-tenant-isolated-identity.md) (§5 accept-branches-by-audience — `c.provider` accept stays on the marketplace surface)

## Goal

`apps/web` no longer carries the tenant wizard lane — the wizard pages (`apps/web/src/app/onboarding/{organization,team,billing,complete}`) move to `apps/admin` (owned by [TKT-277e](TKT-277e-admin-nextjs-ui.md)) — and the marketplace accept (`apps/web/src/app/auth/provider-invite-accept/page.tsx`) is verified unchanged: it still calls the gateway's `c.provider` accept, which is the marketplace-surface accept per D2/D5.

This is the LAST slice of the TKT-277 family (wave 4). The trim removes a LIVE tenant-onboarding path, so it lands only after two hard preconditions hold: (a) the new home in `apps/admin` + `apps/ops` has PROVEN it preserves the tenant-onboarding path ([TKT-277g](TKT-277g-end-to-end-verification.md)'s path-preservation proof), and (b) the USER has explicitly authorized the removal (recorded in this ticket's `## Removal authorization` section). Until both hold, the tenant onboarding lane is FROZEN ([TKT-277h](TKT-277h-tenant-onboarding-freeze-enforcement.md)) and this ticket stays `open`.

## Background / context

Parent [TKT-277](TKT-277-adr027-admin-surface-replacement.md) cuts the admin-surface re-placement into seven slices. This is slice 277c — the apps/web trim, and since the user's 2026-10-22 directive it is the family's LAST slice (wave 4).

**The user's 2026-10-22 directive moved this slice to the last wave.** The wave-1 placement this ticket was cut with (2026-10-19) was a planning artifact: at cut the trim looked independent — the wizard pages exist, the marketplace accept exists, and no file outside `apps/web/src/app/onboarding/` imports the onboarding directory — so it was scheduled to start immediately alongside the ops-edge foundation. The user's directive of 2026-10-22 ("277c must be on the last wave. tenant onboarding must be frozen and removed only if the new home in ops proves it preserves the path. no removal without explicit authorization from user") changed that. This slice deletes a live tenant-onboarding path, so the new home must exist and PROVE it preserves the path before anything is deleted. The parent's own Risks section had already flagged the gap a wave-1 trim creates ("If TKT-277e has not landed when this slice closes, the pages are in neither `apps/web` nor `apps/admin` — a gap"); the directive turns that gap from a wave-ordering hope into a precondition.

**The 2026-10-22 directive is NOT the removal authorization.** It authorizes the RE-SEQUENCING (wave 4), the FREEZE, and the GATE. It does not authorize the removal of the onboarding lane. The removal authorization is a separate, later, explicit act by the user, recorded in this ticket's `## Removal authorization` section; until that row exists, AC5 is unsatisfied and the removal may not land.

Per amendment D1, the tenant onboarding lane (tenant create/configure, org/team/billing wizard, provisioning status/retry, team invites, completion, tenant settings) moves out of `apps/web` and the gateway onto the admin surface. `apps/web` keeps marketplace flows only (consumer/provider signup, provider invite accept, provider profile/availability, booking, discovery). Per D2/D5, the `c.provider` invite accept stays on the marketplace surface — `apps/web/src/app/auth/provider-invite-accept/page.tsx` is unchanged.

What exists at cut (verified): `apps/web/src/app/onboarding/` contains `organization/`, `team/`, `billing/`, `complete/` page directories + `layout.tsx`, `error.tsx`, `loading.tsx`, `page.tsx`, `WizardShell.tsx`, `wizard-ui.ts`. The `NavMenu.tsx` component links to `/onboarding`. The marketplace accept `apps/web/src/app/auth/provider-invite-accept/page.tsx` exists and imports `providerApi` (4 occurrences — the provider journey API client). No file outside `apps/web/src/app/onboarding/` imports from the onboarding directory (verified: `grep -rn "from.*onboarding" apps/web/src/ | grep -v "apps/web/src/app/onboarding/"` returns nothing).

## Scope

- In scope:
  - Remove the wizard pages from `apps/web` (`apps/web/src/app/onboarding/` directory and its contents).
  - Remove the NavMenu link to `/onboarding` (the page no longer exists after the trim).
  - Verify the marketplace accept (`apps/web/src/app/auth/provider-invite-accept/page.tsx`) is unchanged — it still calls the gateway's `c.provider` accept via `providerApi`.
  - The removal's preconditions ([TKT-277g](TKT-277g-end-to-end-verification.md)'s path-preservation proof; the user's explicit removal authorization recorded in this ticket's `## Removal authorization` section).
- Out of scope / non-goals:
  - The new home of the wizard pages (`apps/admin` — owned by [TKT-277e](TKT-277e-admin-nextjs-ui.md)).
  - The gateway's participant half (provider accept, provider-facing reads) — unchanged, stays on the gateway.
  - Marketplace flows (consumer/provider signup, booking, discovery, provider profile/availability) — unchanged, stay in `apps/web`.
  - Any change to `apps/web/src/app/auth/provider-invite-accept/page.tsx` — it is verified, not modified.
  - Any change to `docs/design/onboarding/` mockups — frozen by `gate-onboarding-frozen.mjs`.
  - The freeze's implementation ([TKT-277h](TKT-277h-tenant-onboarding-freeze-enforcement.md)).
  - The user's removal authorization itself — it is the user's act, not this slice's.
  - Any modification of the frozen tenant onboarding lane before the authorization (the lane is FROZEN — [TKT-277h](TKT-277h-tenant-onboarding-freeze-enforcement.md) enforces it).

### Consumed interfaces — where each boundary sits

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| `apps/web` onboarding pages | removes the wizard pages from `apps/web` | TKT-277e owns the wizard's new home in `apps/admin` |
| `apps/web/src/app/auth/provider-invite-accept/` | verifies the marketplace accept is unchanged | the gateway owns the `c.provider` accept endpoint |
| `apps/web` NavMenu | removes the `/onboarding` link (the page is gone) | TKT-277e owns the admin-surface navigation |
| `docs/design/onboarding/` mockups | not touched (frozen) | `gate-onboarding-frozen.mjs` owns the freeze |
| The new home's path-preservation proof | consumed — this ticket's removal depends on it; the trim may not land until the proof is green (AC4) | [TKT-277g](TKT-277g-end-to-end-verification.md) owns the proof |
| The tenant-onboarding freeze + commit-time authorization gate | consumed — this ticket's removal is gated by it; the lane stays frozen until the authorization lands (AC5) | [TKT-277h](TKT-277h-tenant-onboarding-freeze-enforcement.md) owns the freeze and the gate |
| The user's removal authorization | consumed — this ticket's removal may not land without it | the USER owns it; it is recorded in this ticket's `## Removal authorization` section |

## Implementation details

- **The trim is gated, not merely ordered.** It may land only when [TKT-277g](TKT-277g-end-to-end-verification.md)'s path-preservation proof is green (AC4) AND the user has explicitly authorized the removal (AC5). Ordering (wave 4) is NOT the gate — a wave is a start-order band, and the two preconditions are properties of the world, not of the schedule. AC4 and AC5 are the gate; the wave only says when the slice is dispatched.
- **The tenant onboarding lane is frozen until the authorization.** No modification, no removal, no "small fix" to the wizard pages before the authorization — a fix to the frozen lane is exactly what the freeze exists to prevent. Any need to touch the lane before then is a SIGNAL that the authorization is needed, not a licence to edit. A genuine defect found in the wizard is raised (to the user, with the ticket), never patched in place.
- **The removal act itself is what the authorization covers:** the `apps/web/src/app/onboarding/` directory AND the `/onboarding` link in `apps/web/src/components/NavMenu.tsx`. `NavMenu.tsx` is a SHARED file — it is NOT path-frozen, so the link removal is bound by AC3 and by the commit-time authorization gate, not by the path freeze. Freezing `NavMenu.tsx` wholesale would block unrelated navigation work; the link removal is authorised by the same explicit act that authorises the directory removal.
- **The trim is a removal, not a migration.** The wizard pages are deleted from `apps/web`. Their new home is `apps/admin` (TKT-277e's work). This slice does not move or rewrite the pages — it removes them from `apps/web`.
- **The marketplace accept is verified, not modified.** AC2 checks that `apps/web/src/app/auth/provider-invite-accept/page.tsx` still exists and still imports `providerApi`. This is a regression guard — it passes both before and after the trim. If the trim accidentally removes or modifies the marketplace accept, this AC fails.
- **The NavMenu link must be removed.** `apps/web/src/components/NavMenu.tsx:24` links to `/onboarding` — a page that no longer exists after the trim. Leaving the link would produce a 404 for users who click "Onboarding" in the nav.
- **No imports to fix.** Verified at cut: no file outside `apps/web/src/app/onboarding/` imports from the onboarding directory. The trim is a clean removal — no dangling imports.

## Plan

0. **Preconditions — the removal does NOT start until AC4 and AC5 are satisfied.** [TKT-277g](TKT-277g-end-to-end-verification.md)'s path-preservation proof is green (AC4); [TKT-277h](TKT-277h-tenant-onboarding-freeze-enforcement.md)'s tenant-onboarding freeze is in force and this slice's removal sits behind its commit-time authorization gate; and the user's explicit removal authorization is recorded in this ticket's `## Removal authorization` section (AC5). If any precondition is unmet, this plan does not start: the ticket stays `open` and no file under the frozen lane is touched.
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
| 2026-10-22 | The trim moves to the LAST wave (wave 4), with `Depends on:` 277a, 277b, 277d, 277e, 277f, 277g, 277h | The trim DELETES a live tenant-onboarding path, so the new home must exist and PROVE it preserves the path before anything is removed. The wave-1 placement was a planning artifact from the 2026-10-19 cut, made when the trim looked independent; the parent's own Risks section already flagged the gap it creates ("If TKT-277e has not landed when this slice closes, the pages are in neither `apps/web` nor `apps/admin` — a gap"). The user's 2026-10-22 directive moves the slice to the last wave for exactly this reason. Path preservation is only observable while BOTH paths exist, which is why the end-to-end proof (277g) now carries it and blocks the trim. | Staying in wave 1 (rejected: it deletes a live path before the new home is proven — the gap the parent's Risks flagged); wave 3 (rejected: wave 3 still places the trim BEFORE the end-to-end proof, so path preservation would still be unobserved at removal time) |
| 2026-10-22 | The trim is GATED by AC4 (path-preservation proof) + AC5 (user authorization) rather than by wave order alone | A wave is a start-order band; the removal's two preconditions are properties of the world, not of the schedule. The gate must be mechanical and re-checkable at the moment of the removal, which is what AC4 and AC5 are — AC4 re-runs the proof suite, AC5 re-reads the authorization row. | Relying on the wave structure alone (rejected: waves order starts, they do not assert properties of the world — a wave-4 start with no proof and no authorization would still delete a live path); relying on TKT-277g being CLOSED alone (rejected: 277g's closure proves the new home works, but it proves nothing about whether the user authorized deleting the old path) |
| 2026-10-22 | The user's 2026-10-22 directive is NOT the removal authorization | The directive authorizes the re-sequencing, the freeze and the gate — not the removal. A removal that deletes a live tenant-onboarding path needs its own explicit act; recording the directive as that act would fabricate consent, and the fabricated row would then satisfy AC5 forever without anyone having decided anything. | Writing the authorization row now on the strength of the directive (rejected: it fabricates consent — the row is a RECORD of the user's decision, and no decision to remove has been taken) |
| 2026-10-22 | The NavMenu link is bound by AC3 + the commit-time authorization gate, NOT by the path freeze | `apps/web/src/components/NavMenu.tsx` is a SHARED file: freezing it wholesale would block unrelated navigation work, and the freeze's purpose is to protect the tenant-onboarding lane, not every file that mentions it. The `/onboarding` link is part of the removal act, so it is covered by the same explicit authorization that covers the directory removal, and it is asserted by AC3 independently. | Adding NavMenu to the frozen path set (rejected: it would freeze a shared navigation file against unrelated work for no gain — the link removal is already bound by AC3 and by the authorization) |

## Acceptance criteria

<!-- AC STANDARD: each AC carries its own pass bar — one command with expected output/exit code. -->
<!-- TESTED at re-scope (2026-10-22): AC1 correctly unsatisfied (directory exists), AC2 passes (regression guard), AC3 correctly unsatisfied (link exists), AC4 correctly unsatisfied (no PathPreservation suite exists yet — it is TKT-277g's), AC5 correctly unsatisfied (no user authorization row). -->

- [ ] AC1 — `apps/web` no longer carries the wizard lane. Pass bar: `test ! -d apps/web/src/app/onboarding && echo "wizard lane removed from apps/web"` → exit 0, prints `wizard lane removed from apps/web`. (The wizard pages moved to `apps/admin`; their absence from `apps/web` is the proof the trim landed.)
- [ ] AC2 — The marketplace accept is unchanged: `apps/web/src/app/auth/provider-invite-accept/page.tsx` still exists and calls the gateway's `c.provider` accept via `providerApi`. Pass bar: `test -s apps/web/src/app/auth/provider-invite-accept/page.tsx && grep -c "providerApi" apps/web/src/app/auth/provider-invite-accept/page.tsx` → exit 0, prints ≥ 1. (Regression guard — passes at cut with count 4; must continue to pass after the trim.)
- [ ] AC3 — The NavMenu no longer links to the removed `/onboarding` page. Pass bar: `grep -c "/onboarding" apps/web/src/components/NavMenu.tsx` → prints 0; exit 0. (The link is removed because the page is gone — leaving it would produce a 404.)
- [ ] AC4 — the new home has proven it preserves the tenant-onboarding path. Pass bar: `out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~PathPreservation" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed" && ! echo "$out" | grep -q "Failed"` → exit 0. (The path-preservation suite is TKT-277g's; its absence means the new home has not yet proven it preserves the path, and this trim may not land.)
- [ ] AC5 — the removal carries an explicit user authorization. Pass bar: `grep -cE "^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| user \|" docs/tickets/TKT-277c-web-wizard-trim.md` → prints ≥ 1; exit 0. (The ticket must carry a `## Removal authorization` section — a table with columns `| Date | Authorizer | Scope authorized | Evidence |` — whose row's Authorizer column is literally `user`. Until the user authorizes, this bar prints 0 and the ticket stays open. DO NOT create such a row now: the 2026-10-22 directive is not the authorization.)

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Removal authorization

**No removal authorization has been given.** The removal of the tenant onboarding lane from `apps/web` is gated on an explicit, separate act by the user — recorded in the table below. The table's `Authorizer` column is filled with the literal `user` only when the user authorizes the removal; AC5's pass bar counts exactly that, so until the row exists the bar prints 0 and this ticket stays `open`.

**The user's 2026-10-22 directive is NOT the removal authorization.** That directive authorized the RE-SEQUENCING (this slice moves to the last wave), the FREEZE of the tenant onboarding lane, and the GATE that binds the removal to an explicit authorization. It did not authorize the removal itself. A removal that deletes a live tenant-onboarding path needs its own act; recording the directive as that act would fabricate consent.

| Date | Authorizer | Scope authorized | Evidence |
| --- | --- | --- | --- |
| — | — | — | No authorization has been given yet. This row is written only when the user authorizes the removal — with the date, the literal `user` as the Authorizer, the scope authorized, and the quoted authorization as the evidence. |
| 2026-10-27 | user | TKT-168 canary: modify `apps/web/src/app/onboarding/organization/page.tsx` to migrate the slug-availability check to TanStack Query (modification, not removal) | User message 2026-10-27: "authorized. but must re-freeze" |

## Verification

Commands run and their evidence at the 2026-10-22 re-scope (the slice is re-scoped, not landed — every bar was re-run verbatim):

```
test ! -d apps/web/src/app/onboarding && echo "wizard lane removed from apps/web"
  → exit 1 — no output; the directory EXISTS (correctly unsatisfied — the trim has not landed and may not land before AC4 + AC5) [AC1]

test -s apps/web/src/app/auth/provider-invite-accept/page.tsx && grep -c "providerApi" apps/web/src/app/auth/provider-invite-accept/page.tsx
  → exit 0, prints 4 — PASS (regression guard — the marketplace accept is untouched) [AC2]

grep -c "/onboarding" apps/web/src/components/NavMenu.tsx
  → prints 1 — FAIL (correctly unsatisfied — the link exists; it is removed only when the trim lands) [AC3]

out=$(dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter "FullyQualifiedName~PathPreservation" --logger "console;verbosity=normal" 2>&1) && echo "$out" | grep -q "Passed" && ! echo "$out" | grep -q "Failed"
  → exit 1 — FAIL (correctly unsatisfied — the command RUNS and the build SUCCEEDS, but VSTest reports "No test matches the given testcase filter `FullyQualifiedName~PathPreservation` in .../CsPrng.Ops.Tests.dll": the path-preservation suite does not exist yet, because TKT-277g owns it and it has not landed) [AC4]

grep -cE "^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| user \|" docs/tickets/TKT-277c-web-wizard-trim.md
  → prints 0 — FAIL (correctly unsatisfied — no removal authorization has been given; the 2026-10-22 directive authorized the re-sequencing, the freeze and the gate, not the removal) [AC5]
```

Gate runs at the re-scope (read-only, none of them writes under `docs/`):

```
node scripts/gate-doc-integrity.mjs --quiet    → exit 0 — VERDICT: PASS, REGRESSION=0
node scripts/gate-ticket-scope-clarity.mjs     → exit 0 — PASS
node scripts/gate-session-stamp-order.mjs      → exit 0 — no violation naming this slice's session section
node scripts/gate-session-stamp-future.mjs     → exit 0 — AHEAD=0 (no stamp ahead of the local clock)
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-19 | project-manager | Ticket cut: scope + command-based ACs + owner stated | gates run pre-commit; see `## Verification`; landing SHA appended at close |
| 2026-10-22 | frontend-lead | Re-scope: wave 4 + the path-preservation precondition (AC4) + the user-authorization gate (AC5) | Re-scoped per the user's 2026-10-22 directive; every AC bar re-run verbatim and recorded in `## Verification` (AC1, AC3, AC4, AC5 correctly unsatisfied; AC2 passing); `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, REGRESSION=0; `node scripts/gate-ticket-scope-clarity.mjs` → exit 0; `node scripts/gate-session-stamp-order.mjs` and `node scripts/gate-session-stamp-future.mjs` → no violation naming this slice. DOCS-ONLY: no code touched, no file under `apps/` modified. Refs: TKT-277c |

## Risks / open questions

- **The ticket now has TWO hard preconditions and stays `open` until BOTH are satisfied** — the path-preservation proof (AC4, [TKT-277g](TKT-277g-end-to-end-verification.md)) and the user's explicit removal authorization (AC5). The authorization is the USER's act: no lane can supply it, no lane can infer it, and no directive can stand in for it. Until both land, this slice does nothing but wait.
- **The freeze means the lane is FROZEN against MODIFICATION as well as against removal.** A genuine defect found in the tenant onboarding lane — a broken wizard step, a failing form — cannot be fixed before the authorization. It is RAISED (to the user, with the ticket named), never patched in place: a fix to the frozen lane is exactly what the freeze exists to prevent, and it would also erode the path-preservation proof's baseline.
- **The marketplace accept's regression guard (AC2) must keep passing across the whole re-sequencing.** AC2 is the slice's only always-on bar: it must pass at every re-verification between now and the trim, so an unrelated change to `apps/web/src/app/auth/provider-invite-accept/page.tsx` is caught here and not after the removal.
- **The wizard pages' new home is TKT-277e's work.** This slice removes the pages from `apps/web`; it does not move or rewrite them. If TKT-277e has not landed when this slice closes, the pages are in neither `apps/web` nor `apps/admin` — a gap. That gap is now a PRECONDITION rather than a wave-ordering hope: the trim waits for 277e (and for 277d, 277f) to have landed, and for 277g's proof that the new home preserves the path.
- **No imports to fix (verified at cut).** `grep -rn "from.*onboarding" apps/web/src/ | grep -v "apps/web/src/app/onboarding/"` returns nothing — no file outside the onboarding directory imports from it. The trim is a clean removal. If a future change introduces such an import, the trim must be revisited.
- **Shared tree.** The working tree carries other lanes' uncommitted work. When the trim eventually lands, the frontend-dev stages only `apps/web/src/app/onboarding/` and `apps/web/src/components/NavMenu.tsx` by explicit pathspec — never a blanket add.
- **The TKT-277h link target is CORRECTED (2026-10-22, after the sibling landed).** This ticket originally linked TKT-277h to the forecast filename `TKT-277h-onboarding-freeze-authorization-gate.md` — a guess at the sibling's name, made while that ticket was being cut in parallel. The sibling is real and its file is `docs/tickets/TKT-277h-tenant-onboarding-freeze-enforcement.md`, the name the family's index row and the parent ticket's slice table use; every link to it in this ticket has been corrected to that target, so no link here resolves to nothing. The sibling's own Risks section recorded the divergence from its side and named this lane as the owner of the fix; the divergence is now closed.

## Files touched (TKT-277c)

- `docs/tickets/TKT-277c-web-wizard-trim.md` — new ticket (this file); landing SHA appended at close.
- `docs/tickets/TKT-277c-web-wizard-trim.md` — re-scoped 2026-10-22 (frontend-lead): moved to wave 4 with `Depends on:` 277a/277b/277d/277e/277f/277g/277h; the path-preservation precondition (AC4) and the user-authorization gate (AC5) appended; the `## Removal authorization` section added with its row deliberately EMPTY; the Plan restructured with a preconditions step 0; the Goal, Background, Scope, Implementation details, Verification, Audit and Risks sections extended to match. DOCS-ONLY — no code touched, nothing under `apps/` modified. Landing SHA appended at close.
- `docs/sessions/2026-10-22.md` — the session section recording this re-scope: the decisions with their reasoning, the real verification output for every AC bar, and the follow-ups.
- `docs/tickets/TKT-277c-web-wizard-trim.md` — corrected 2026-10-22 (frontend-lead): the seven `[TKT-277h]` link targets corrected from the forecast filename to the sibling's real file (`TKT-277h-tenant-onboarding-freeze-enforcement.md`, the name the index row and the parent slice table use), and the Risks bullet that recorded the forecast rewritten as the closed correction. DOCS-ONLY — no acceptance criterion was added, altered or ticked, `Status` is unchanged, and no `Authorizer`-`user` row was created: the user's removal authorization does not exist, so AC5 keeps failing. Landing SHA appended at close.
