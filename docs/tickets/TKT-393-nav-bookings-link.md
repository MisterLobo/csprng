<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-393 — Nav "Booking" link points to the unified /bookings page

- **Type:** patch
- **Priority:** P3
- **Tags:** frontend
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) frontend-dev; (pending) QA/closer
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-23.md`

<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

## Goal

Replace the navbar's `/booking` link with `/bookings` so it opens the unified bookings list (TKT-307/307b) for all C-side actors, not the singular C3 create page. Label "Booking" → "Bookings".

## Requirements

- **R1 — Link target.** Both `PUBLIC_LINKS` and `AUTHENTICATED_LINKS` in `apps/web/src/components/NavMenu.tsx` use `{ href: '/bookings', label: 'Bookings' }`.
- **R2 — Spec updated.** `NavMenu.spec.tsx` asserts the new label and, for both public and authenticated navs, that the Bookings link's `href` is `/bookings` (not `/booking`).
- **R3 — No other nav change.** Keep all other links, auth actions, theme toggle, mobile menu, and the dev-only loop-debug entry byte-identical.

## Decision log (reasoning required)

| Date | Decision | Reasoning |
|---|---|---|
| 2026-11-23 | Cut as a narrow nav patch; do not touch the /booking page itself | The unified /bookings page (TKT-307b) is the C-side list; the nav should lead there. The C3 create page remains reachable from within the flow. |
| 2026-11-23 | Landed the **pass-1 pre-flight HOLD fix set** — **ticket text only**: Status stays `draft`, no AC ticked, no promotion, no code touched. Six corrections: (1) AC1's vacuous `grep -c 'href: .*/booking.'` replaced by three discriminating fixed-string bars (plural href = 2, plural label = 2, singular-href-with-comma negative guard = 0) and its misleading "(no bare /booking left)" comment deleted; (2) AC2 re-scoped to a named positive case with a binding no-match guard instead of a whole-file jest run; (3) one cwd convention for every bar (`cd apps/web &&`, apps/web-relative paths); (4) tsc pinned to `apps/web/tsconfig.json` with a `--listFiles` non-vacuity guard and an explicit transpile-only fallback statement; (5) R3/AC3 gained a mechanical full-file normalized snapshot bar; (6) the implementation-detail AUTHENTICATED line citation corrected to `:28` at cut HEAD and re-keyed on the literal | The technical lane's pass-1 HOLD was correct on all six points. The old trailing-dot regex matched both `/booking` and `/bookings`, so AC1 would have gone green before the fix — a vacuous bar. `npx jest -t <absent name>` demonstrably exits **0** with `Tests: 12 skipped, 12 total` at the current tree, so exit-code-only would be another vacuous green; the `grep -qE` guard fails closed. The whole-file suite is RED today on a foreign uncommitted Profile-join test (`Expected: "/provider/join"`, `Received: "/provider/profile"`), so a whole-file AC2 bar would be unsatisfiable through no fault of this ticket. Mixed cwd made the grep/tsc/eslint paths unverifiable as written. A root tsc would not prove the web paths were checked; `--listFiles` proves both `NavMenu.tsx` and `NavMenu.spec.tsx` are in the program at this HEAD. Eyeball-only R3 cannot be a promotion bar. The `:29` citation came from a foreign uncommitted Profile hunk, not the committed tree — a literal anchor cannot rot the way a line number does. Rejected: keeping the trailing-dot grep (vacuous); whole-file jest for AC2 (red on foreign work); repo-root grep mixed with `cd apps/web` jest/tsc (unverifiable); root tsc (vacuous); eyeball-only R3 (unmechanical); bare line numbers (already rotted once). Rewriting or reordering the earlier decision row would violate append-only — this row supersedes it instead. |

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
cd apps/web && JOUT=$(npx jest src/components/NavMenu.spec.tsx --runTestsByPath -t 'uses the /bookings href in public and authenticated navs' --passWithNoTests=false --verbose 2>&1); JRC=$?; printf '%s\n' "$JOUT"; test "$JRC" -eq 0 && printf '%s\n' "$JOUT" | grep -qE 'Tests:[[:space:]]*1 passed, 1 total'
```
→ exit 0 only when jest exits 0 **and** the output shows `Tests: 1 passed, 1 total` with the named case listed. **No-match guard is binding:** at the current tree `npx jest ... -t '<absent name>'` exits **0** with `Tests: 12 skipped, 12 total`, so exit code alone is a vacuous green; the `grep -qE` closes it. `-t` filters the unrelated Profile-join case out — this ticket does not depend on the whole-file suite (see Risks).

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
- [ ] AC2 — The case named exactly `uses the /bookings href in public and authenticated navs` asserts the Bookings link's `href` is `/bookings` in both nav states; the `-t`-filtered jest bar exits 0 **and** its no-match guard sees `Tests: 1 passed, 1 total`. No whole-file dependency.
- [ ] AC3 — `npx tsc --noEmit -p tsconfig.json` (plus its `--listFiles` non-vacuity guard) and `npx eslint` on the two touched web paths exit 0; the AC3c normalized full-file snapshot bar proves no other nav change (byte-identical to `HEAD` apart from the one normalized booking-link line).

## Audit

| Date | Owner | Gate / commit | Result |
| ---- | ----- | ------------- | ------ |
| 2026-11-23 | project-manager (author/cutter) | Cut | Draft cut; no QA yet. |

## Risks / open questions

- `isActive()` uses `pathname.startsWith(href)` — `/bookings` will also match a future `/bookings/...` subroute, which is intended.
- **Separate follow-up — NOT TKT-393 work:** the whole `NavMenu.spec.tsx` suite is RED at the current tree on a foreign uncommitted case, `points Profile at the provider-join wizard`, which expects `/provider/join` while the foreign uncommitted `NavMenu.tsx` link is `/provider/profile` (`Expected: "/provider/join"`, `Received: "/provider/profile"`; 1 failed / 11 passed / 12 total). That mismatch and both uncommitted hunks belong to the lane that introduced them; that lane must reconcile the target and commit under its own `Refs:`. AC2 is deliberately a named-case bar that skips this test, so TKT-393 is not blocked by it, and TKT-393 must not sweep, fix, or revert those hunks. Do not reinstate the whole-file jest bar until the owning lane has resolved the mismatch.
