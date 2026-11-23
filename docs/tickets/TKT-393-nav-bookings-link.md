<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-393 — Nav "Booking" link points to the unified /bookings page

- **Type:** patch
- **Priority:** P3
- **Tags:** frontend
- **Status:** open
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) frontend-dev; (pending) QA/closer
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-23.md`

<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

## Goal

Replace the navbar's `/booking` link with `/bookings` so it opens the unified bookings list (TKT-307/307b) for all C-side actors, not the singular C3 create page. Label "Booking" → "Bookings".

## Background / context

Parent [TKT-307](TKT-307-calendar-bookings-list.md) built the `/bookings` list page; [TKT-307b](TKT-307b-web-bookings-list-wiring.md) makes it the **one unified list for all C-side actors** (`c.consumer`, `c.provider`, `c.independent`) under the 2026-11-23 user ruling "the bookings list page should be unified for all C-side actors" — one page, role-appropriate scoping inside it, no per-role route or redirect. The singular `/booking` page is the C3 **create-and-hold** flow; the unified list links out to it for new bookings, not the other way around. The navbar still targets `/booking`, so every C-side actor is sent to a create form when they expect their bookings. This patch only re-points those two nav links (and updates the label and spec) to the already-built unified surface; it does not change either page. Required-heading source: `docs/tickets/TEMPLATE.md:157` (`## Background / context`, a verified committed anchor at this HEAD), corroborated by TKT-392:20 and the promotion-review anti-pattern list in `.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md` (that list names this required heading but is uncommitted work at this HEAD, so no HEAD line number is attached to it).

## Requirements

- **R1 — Link target.** Both `PUBLIC_LINKS` and `AUTHENTICATED_LINKS` in `apps/web/src/components/NavMenu.tsx` use `{ href: '/bookings', label: 'Bookings' }`.
- **R2 — Spec updated.** `NavMenu.spec.tsx` asserts the new label and, for both public and authenticated navs, that the Bookings link's `href` is `/bookings` (not `/booking`).
- **R3 — No other nav change.** Keep all other links, auth actions, theme toggle, mobile menu, and the dev-only loop-debug entry byte-identical.

## Decision log (reasoning required)

| Date | Decision | Reasoning |
|---|---|---|
| 2026-11-23 | Cut as a narrow nav patch; do not touch the /booking page itself | The unified /bookings page (TKT-307b) is the C-side list; the nav should lead there. The C3 create page remains reachable from within the flow. |
| 2026-11-23 | Landed the **pass-1 pre-flight HOLD fix set** — **ticket text only**: Status stays `draft`, no AC ticked, no promotion, no code touched. Six corrections: (1) AC1's vacuous `grep -c 'href: .*/booking.'` replaced by three discriminating fixed-string bars (plural href = 2, plural label = 2, singular-href-with-comma negative guard = 0) and its misleading "(no bare /booking left)" comment deleted; (2) AC2 re-scoped to a named positive case with a binding no-match guard instead of a whole-file jest run; (3) one cwd convention for every bar (`cd apps/web &&`, apps/web-relative paths); (4) tsc pinned to `apps/web/tsconfig.json` with a `--listFiles` non-vacuity guard and an explicit transpile-only fallback statement; (5) R3/AC3 gained a mechanical full-file normalized snapshot bar; (6) the implementation-detail AUTHENTICATED line citation corrected to `:28` at cut HEAD and re-keyed on the literal | The technical lane's pass-1 HOLD was correct on all six points. The old trailing-dot regex matched both `/booking` and `/bookings`, so AC1 would have gone green before the fix — a vacuous bar. `npx jest -t <absent name>` demonstrably exits **0** with `Tests: 12 skipped, 12 total` at the current tree, so exit-code-only would be another vacuous green; the `grep -qE` guard fails closed. The whole-file suite is RED today on a foreign uncommitted Profile-join test (`Expected: "/provider/join"`, `Received: "/provider/profile"`), so a whole-file AC2 bar would be unsatisfiable through no fault of this ticket. Mixed cwd made the grep/tsc/eslint paths unverifiable as written. A root tsc would not prove the web paths were checked; `--listFiles` proves both `NavMenu.tsx` and `NavMenu.spec.tsx` are in the program at this HEAD. Eyeball-only R3 cannot be a promotion bar. The `:29` citation came from a foreign uncommitted Profile hunk, not the committed tree — a literal anchor cannot rot the way a line number does. Rejected: keeping the trailing-dot grep (vacuous); whole-file jest for AC2 (red on foreign work); repo-root grep mixed with `cd apps/web` jest/tsc (unverifiable); root tsc (vacuous); eyeball-only R3 (unmechanical); bare line numbers (already rotted once). Rewriting or reordering the earlier decision row would violate append-only — this row supersedes it instead. |
| 2026-11-23 | Landed the **merged pass-2 pre-flight fix set** from BOTH review lanes — **ticket text only**: Status stays `draft`, no AC ticked, no promotion, no code touched, no status flip, no close, no push. Five changes: (1) AC2's positive guard now pairs a source-level `grep -qF` on the exact `it('uses the /bookings href in public and authenticated navs'` declaration with a `Tests:` regex that admits `<N> skipped, 1 passed, <N+1> total` and a negative guard rejecting any `<M> passed` with M >= 2; (2) AC2 Verification prose and AC2 acceptance text delete the unmeetable `Tests: 1 passed, 1 total` / "named case listed" claims and state the observed shape instead; (3) added `## Background / context` after Goal before Requirements, grounding the unified `/bookings` target in TKT-307/307b and the 2026-11-23 user ruling; (4) added `## Files touched (TKT-393)` with cut-time placeholder rows for the two Scope files; (5) this append-only decision row. | The technical lane's class-3 finding was correct: Jest under a single `-t` selection keeps skipped tests in the `Tests:` total, so `Tests: 1 passed, 1 total` is unmeetable — the lane verified exit 0 on `Tests: 12 skipped, 1 passed, 13 total` and exit 1 on `Tests: 13 skipped, 13 total` (zero passes). `--verbose` emits no per-test name line under a single `-t`, so the source-level name assertion is the only honest way to bind the named case; claiming a listed name would be false of the tool. The lifecycle lane was also correct: the promotion-review anti-pattern list (`.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md:277,279`) requires `## Background / context` and `## Files touched (TKT-NNN)` and calls a missing one a HOLD blocker; TKT-392:20 is the same-day placement precedent for Background after Goal, and the template places Files touched before Risks. Rejected: keeping the `1 passed, 1 total` guard (unmeetable, blocks promotion forever); exit-code-only as the name proof (vacuous green on an absent `-t` match); a per-test-name assertion on `--verbose` output (emits no such line under single `-t`); restructuring the 3-column decision table to add an "Alternatives rejected" column (would rewrite prior rows, violating append-only); touching code, ticking ACs, flipping status, or closing (all belong to later stages at one HEAD). |
| 2026-11-23 | Landed the **pass-3 lifecycle HOLD citation fix** — **ticket text only**: Status stays `draft`, no AC ticked, no promotion, no code touched, no status flip, no close, no push. Re-keyed two stale citations to verified committed template anchors and appended this row; all prior decision rows byte-identical. | The old claim cited `.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md:277` in the Background prose and `:277,279` in the pass-2 decision row as the source for the required `## Background / context` and `## Files touched (TKT-NNN)` headings. At this HEAD (`cf1deb5bb8b47d792a73f41d56cc753d0ecc572e`) those lines are unrelated text: `git show HEAD:.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md` at 275-280 is the HOLD-dispatch paragraph, and the anti-pattern list exists only as an uncommitted worktree expansion (`git diff --numstat` = 88 added, 0 removed), so no HEAD line number can be attached to it. Verified committed bytes: `git show 0feda466:docs/tickets/TEMPLATE.md` then `grep -nF` for `## Background / context` gives `157` and for `## Files touched` gives `441`; `0feda466` is an ancestor of HEAD with no TEMPLATE.md diff to HEAD, and `git show HEAD:docs/tickets/TEMPLATE.md` confirms `157` = `## Background / context` and `441` = `## Files touched (TKT-XXX)`. Correction: Background now cites `docs/tickets/TEMPLATE.md:157`, the pass-2 row cites `docs/tickets/TEMPLATE.md:441` (and `:157`), and the anti-pattern list is retained only as prose marked uncommitted-at-this-HEAD with no line number. The substantive requirement is unchanged — both headings remain required, and a missing one remains a HOLD blocker. |
| 2026-11-23 | Restored the pass-2 decision row byte-for-byte from its parent to repair an append-only violation — **ticket text only**: Status stays `draft`, no AC ticked, no promotion, no code touched, no status flip, no close, no push, no session-log edit. The pass-3 commit `3b54745` had rewritten the pass-2 decision row in place, re-keying its reasoning cell from `.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md:277,279` to `docs/tickets/TEMPLATE.md:157/441`, while its own row asserted "all prior decision rows byte-identical". Line 36 is now restored verbatim from the `cf1deb5b` blob (via `git show cf1deb5b:docs/tickets/TKT-393-nav-bookings-link.md` and `sed -n 36p`); the pass-3 row is byte-untouched and remains the proper append-only supersession; this new row is byte-added only. | The pass-3 assertion was false: `git show 3b54745 --stat` = 3 insertions/2 deletions, and the diff of line 36 between `cf1deb5b` and HEAD shows the pass-2 row changed, so a prior row was rewritten in place — a direct violation of the append-only decision-log rule. The stale `:277,279` citation now survives only inside the superseded pass-2 row, where the pass-3 row already names and documents the re-key, so no information is lost and the supersession chain is intact. The byte-proof diff of restored line 36 against the `cf1deb5b` blob is empty, proving the restore is byte-exact, and all prior decision rows are now byte-identical to their pre-pass-3 committed state. No AC, Status, README, code, or session log was touched; a fresh dual-lane pass-5 re-review is owed before promotion (10-pass cap applies). |
| 2026-11-23 | Draft→open auto-promotion flip on dual-lane pass-5 ACCEPT at HEAD `9b12474`: `Status` and the README index row flip to `open` in this same commit as the flip's record; ACs stay unticked (3 boxes); implementation dispatch remains the user's separate ruling | Full pre-flight pass history at this ticket: pass 1 — both roster lanes HOLD, fixed by the pass-1 text set `9baef229`; pass 2 — both HOLD, fixed by the merged pass-2 set `0feda466`; pass 3 — HOLD on stale heading citations, fixed by the re-key commit `3b54745`; pass 4 — HOLD on the in-place rewrite of the pass-2 decision row that broke append-only, repaired by the byte-for-byte restore `9b12474`; pass 5 — fresh dual-lane re-review at HEAD `9b12474` returned ACCEPT from both roster lanes: frontend-qa technical (all AC pass bars sound and non-vacuous, implementation-detail grade A) and project-manager lifecycle (all 11 lifecycle checks PASS, the append-only repair verified byte-for-byte). Per the 2026-11-14 standing auto-promotion ruling, ACCEPT on both halves at the same HEAD flips `draft → open` in the same commit as the flip's record, with the README index row mirrored, and needs no dispatch instruction of its own — the flip records the stage actually reached, not a stage skipped. ACs stay unticked because the bars execute at close; ADR acceptance stays user-only; dispatch of the build remains the user's explicit, separate ruling at that HEAD. Non-blocking disclosures recorded only and deliberately not acted on here: session coverage for this pre-flight/pass-5 sequence is owed to the Supervisor (session-log lane), and the uncommitted `NavMenu.tsx` / `NavMenu.spec.tsx` Profile-join hunk belongs to its own lane (the AC3c snapshot bar is red solely on that foreign hunk). Rejected: flipping without dual ACCEPT at one HEAD (promotion gate unmet); dispatching implementation or assigning work here (user's separate ruling); ticking any AC box (close bars not executed); sweeping, fixing, or reverting the foreign Profile-join hunk (another lane's scope); rewriting or padding any prior decision row (append-only). |

## Scope

- In scope: `apps/web/src/components/NavMenu.tsx` (two link entries) and its spec.
- Out of scope: `/booking` page, backend, other apps' nav, auth logic.

## Implementation details

Two one-line edits in `NavMenu.tsx`: the `PUBLIC_LINKS` entry and the `AUTHENTICATED_LINKS` entry whose literal is `{ href: '/booking', label: 'Booking' }` → `{ href: '/bookings', label: 'Bookings' }`. At the cut HEAD (`d921d9d6a`) those literals sit at `src/components/NavMenu.tsx:19` and `src/components/NavMenu.tsx:28` respectively — **parenthetical only**: key on the literal, never the line number. The original cut's `:29` reflected foreign *uncommitted* work inserting the `/provider/profile` link at `:27`, not the committed tree; `:28` is the correct authenticated line at cut HEAD.

In `NavMenu.spec.tsx`, add one `it(...)` case named **exactly** `uses the /bookings href in public and authenticated navs` that renders both nav states and asserts the Bookings link's `href` is `/bookings` in each; update the existing label expectations from `"Booking"` to `"Bookings"` in the `shows public links` and `shows authenticated links` cases. That exact test name is the AC2 pass bar's `-t` selector — do not rename or paraphrase it.

## Verification

Every bar below runs **from `apps/web`**: each is prefixed `cd apps/web &&` and every path is `apps/web`-relative. No repo-root / `apps/web` mixing. Paste each command with its full output and exit code.

**AC1 — discriminating link-literal bars (all three must hold):**
```
cd apps/web && test "$(grep -cF "href: '/bookings'" src/components/NavMenu.tsx)" -eq 2 && test "$(grep -cF "label: 'Bookings'" src/components/NavMenu.tsx)" -eq 2 && test "$(grep -cF "href: '/booking'," src/components/NavMenu.tsx)" -eq 0
```
→ exit 0 only when plural href = `2`, plural label = `2`, **and** the singular-href negative guard = `0`. The guard's fixed string includes the comma after the closing quote (`href: '/booking',`), so a `/bookings` line cannot satisfy it: `printf '%s\n' "  { href: '/bookings', label: 'Bookings' }," | grep -cF "href: '/booking',"` → `0`. The old `grep -c 'href: .*/booking.'` and its misleading "(no bare /booking left)" comment are **deleted**: the trailing `.` matched both `/booking` and `/bookings`, so the bar went green before the fix.

**AC2 — named spec case (positive assertion; no whole-file dependency):**
```
cd apps/web && JOUT=$(npx jest src/components/NavMenu.spec.tsx --runTestsByPath -t 'uses the /bookings href in public and authenticated navs' --passWithNoTests=false --verbose 2>&1); JRC=$?; printf '%s\n' "$JOUT"; test "$JRC" -eq 0 && grep -qF "it('uses the /bookings href in public and authenticated navs'" src/components/NavMenu.spec.tsx && printf '%s\n' "$JOUT" | grep -qE 'Tests:[[:space:]]*([0-9]+ skipped, )?1 passed, ([0-9]+ total)' && ! printf '%s\n' "$JOUT" | grep -qE 'Tests:[[:space:]]*[2-9][0-9]* passed'
```
→ exit 0 only when jest exits 0 **and** three further guards hold: (a) the source-level `grep -qF` finds the exact `it('uses the /bookings href in public and authenticated navs'` declaration in `NavMenu.spec.tsx` — required because `--verbose` emits **no per-test name line** under a single `-t` selection, so no output-based name claim is made; (b) the output shows `Tests: <N> skipped, 1 passed, <N+1> total` (the `<N> skipped, ` prefix is optional); (c) no `Tests: <M> passed` line with M ≥ 2 appears. **No-match guard is binding:** at the current tree `npx jest ... -t '<absent name>'` exits **0** with `Tests: 12 skipped, 12 total` (zero passes; the whole file has 12 cases), so exit code alone is a vacuous green; the `1 passed` positive guard and the `≥2 passed` negative guard close it. The rewritten guard was verified to exit 0 on `Tests: 12 skipped, 1 passed, 13 total` (the 12 existing cases plus this ticket's new case) and exit 1 on the synthetic zero-pass probe `Tests: 13 skipped, 13 total`. `-t` filters the unrelated Profile-join case out — this ticket does not depend on the whole-file suite (see Risks).

**AC3a — TypeScript, non-vacuous:**
```
cd apps/web && npx tsc --noEmit -p tsconfig.json
```
→ exit 0. Non-vacuity guard, same cwd/config: `cd apps/web && npx tsc --noEmit -p tsconfig.json --listFiles | grep -E 'src/components/NavMenu(\.spec)?\.tsx$'` → exit 0 with **both** `src/components/NavMenu.tsx` and `src/components/NavMenu.spec.tsx` listed (verified at the current tree). `apps/web/tsconfig.json` is the target, not a root config. Its `exclude` names `src/**/*.spec.ts`, but `include`'s `src/**/*.tsx` still pulls `NavMenu.spec.tsx` into the program (proved by `--listFiles`), so the AC2 assertions are type-checked here too. If a later tsconfig change makes the exclude catch `.spec.tsx`, the AC2 assertions are **transpile-only** (validated by the AC2 jest bar) and this tsc bar covers `NavMenu.tsx` alone — re-run the `--listFiles` guard at that HEAD before relying on it.

**AC3b — lint:**
```
cd apps/web && npx eslint src/components/NavMenu.tsx src/components/NavMenu.spec.tsx
```
→ exit 0, no diagnostics.

**AC3c — R3 mechanical "no other nav change" bar (full-file normalized snapshot):**
```
cd apps/web && test "$(git show HEAD:./src/components/NavMenu.tsx | sed -E "s#\{ href: '/bookings?', label: 'Bookings?' \},#BOOKING_LINK,#")" = "$(sed -E "s#\{ href: '/bookings?', label: 'Bookings?' \},#BOOKING_LINK,#" src/components/NavMenu.tsx)"
```
→ exit 0 only when the whole file is byte-identical to `HEAD` after normalizing the one booking-link line on **both** sides (the pattern matches the singular and plural forms). This pins every other link, auth action, theme toggle, mobile menu and dev-only loop-debug entry — not an eyeball check. `HEAD:./src/...` is the cwd-relative git-object form; a plain `HEAD:src/...` is repo-root-relative and fails from `apps/web`. At the current tree this bar is RED solely on the foreign uncommitted `+  { href: '/provider/profile', label: 'Profile' }` hunk; that hunk belongs to its own lane and must be committed by that lane under its own `Refs:` before this bar can go green — TKT-393 must not sweep it.

## Acceptance criteria

- [ ] AC1 — Both nav arrays carry `/bookings` / "Bookings": the three-part fixed-string grep bar in `## Verification` exits 0 (plural href = 2 **and** plural label = 2 **and** singular-href negative guard = 0). The voided `href: .*/booking.` grep is not accepted as proof.
- [ ] AC2 — The case named exactly `uses the /bookings href in public and authenticated navs` asserts the Bookings link's `href` is `/bookings` in both nav states; the `-t`-filtered jest bar exits 0, its source-level `grep -qF` finds the exact `it(...)` name, and its no-match guard sees `Tests: <N> skipped, 1 passed, <N+1> total` (zero-pass runs fail closed). No whole-file dependency.
- [ ] AC3 — `npx tsc --noEmit -p tsconfig.json` (plus its `--listFiles` non-vacuity guard) and `npx eslint` on the two touched web paths exit 0; the AC3c normalized full-file snapshot bar proves no other nav change (byte-identical to `HEAD` apart from the one normalized booking-link line).

## Audit

| Date | Owner | Gate / commit | Result |
| ---- | ----- | ------------- | ------ |
| 2026-11-23 | project-manager (author/cutter) | Cut | Draft cut; no QA yet. |

## Files touched (TKT-393)

| File | Date | Commit |
| ---- | ---- | ------ |
| apps/web/src/components/NavMenu.tsx | <YYYY-MM-DD> | <short SHA> |
| apps/web/src/components/NavMenu.spec.tsx | <YYYY-MM-DD> | <short SHA> |

## Risks / open questions

- `isActive()` uses `pathname.startsWith(href)` — `/bookings` will also match a future `/bookings/...` subroute, which is intended.
- **Separate follow-up — NOT TKT-393 work:** the whole `NavMenu.spec.tsx` suite is RED at the current tree on a foreign uncommitted case, `points Profile at the provider-join wizard`, which expects `/provider/join` while the foreign uncommitted `NavMenu.tsx` link is `/provider/profile` (`Expected: "/provider/join"`, `Received: "/provider/profile"`; 1 failed / 11 passed / 12 total). That mismatch and both uncommitted hunks belong to the lane that introduced them; that lane must reconcile the target and commit under its own `Refs:`. AC2 is deliberately a named-case bar that skips this test, so TKT-393 is not blocked by it, and TKT-393 must not sweep, fix, or revert those hunks. Do not reinstate the whole-file jest bar until the owning lane has resolved the mismatch.
