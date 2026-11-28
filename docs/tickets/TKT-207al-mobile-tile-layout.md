<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207al — Mobile tiles stack instead of splitting: at ≤768px the grid must show one full-width tile, two equal halves, and an equal grid for 3+

- **Type:** feature
- **Priority:** P2
- **Tags:** frontend, design
- **Status:** open
- **Responsible agent:** frontend-dev (dispatch is a separate user ruling; this ticket is cut only)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-28); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md) — lettered child of the 207 family (`al`), cut after `ak`. The layout contract this ticket narrows is [TKT-207n](TKT-207n-live-room-real-participants.md)'s **desktop** count→layout rule (TKT-207n:59-60), which stays byte-identical. [TKT-207ai](TKT-207ai-late-joiner-remote-tile.md) is `done`; its layout-relevant 2-line change (`687d8f0b6`) is baseline in `ParticipantGrid.tsx`. This ticket adds class selection on top of that committed file and does not touch 207ai's media code or its scope. No AC here waits on 207ai landing.

## Goal

At a mobile viewport (≤768px) the participant tile grid (`ParticipantGrid`) shows **one full-width tile** when there is one participant, **two equal 50/50 tiles side by side** when there are two, and a **responsive equal grid** when there are three or more. The desktop rule pinned by TKT-207n — one full-stage participant, with two or more rendered as one stage plus fixed-width side tiles — stays byte-identical; this is a mobile-only change. Proof is hermetic: CSS-source assertions plus a Jest render that asserts the count hooks and the mobile class contract (jsdom has no layout, so the contract is classes and CSS, never pixels).

## Requirements

- **R1 — Desktop rule byte-identical.** The desktop portion of `ParticipantGrid.module.css` (everything before the `@media (max-width: 768px)` block) stays byte-identical to baseline HEAD `9008d6448018d0ec7c2b7bfefae3233d265221f4`: exactly one participant owns the full stage; two or more render one stage plus fixed-width `280px` side tiles. This is TKT-207n:59-60's pinned contract; no desktop byte may drift. Supersedes: none.
- **R2 — Mobile-only equal split.** Inside `@media (max-width: 768px)` only: one participant renders a full-width tile; exactly two render two equal 50/50 tiles side by side; three or more render a responsive, wrapping, equal-basis grid. The old mobile stacking rule (`flex-direction: column` with the `.side { flex: 0 0 auto; width: 100% }` override) is removed. Supersedes: none.
- **R3 — Hooks preserved.** The container keeps `aria-label="Participants"` and `data-participant-count={participants.length}`; every tile keeps `data-participant-id={id}`. The two hooks remain distinct attributes and neither substitutes for the other. Supersedes: none.
- **R4 — No fabricated tiles.** The rendered `[data-participant-id]` count equals `participants.length` for every mobile case; the equal split adds no tile and invents no peer. Supersedes: none.
- **R5 — Hermetic mechanical proof.** Every bar is a CSS-source `grep -cF` assertion or a Jest render whose marker prints only after all assertions pass; the mobile class contract is asserted through CSS-module classes, not pixels. The scoped suite runs with no browser, venue, credential or service start. Supersedes: none.

## Background / context

**Reported defect (user, 2026-11-28):** "fix the tiles must be mobile responsive, one tile full width, two tiles split equally, etc". The user clarified the rule: **mobile-only equal split** — keep TKT-207n's pinned desktop count→layout rule (one full stage + fixed-width side tiles) and at ≤768px make 1 tile full width, 2 tiles split 50/50 side by side, and 3+ a responsive equal grid.

**Executed evidence at cut time (every anchor re-grepped 2026-11-28):**

| Fact | Evidence |
| --- | --- |
| The grid's CSS already has a mobile block, but it STACKS rather than splits | `apps/web/src/components/call/ParticipantGrid.module.css:48` — `@media (max-width: 768px)`; `:49-53` sets `flex-direction: column` / `flex-wrap: nowrap` on both `.grid` and `.gridSingle`; `:55-58` overrides `.side` to `flex: 0 0 auto; width: 100%` |
| The desktop rule is the pinned contract and stays | `ParticipantGrid.module.css:21-29` (`.grid` wraps, `.gridSingle` does not), `:31-46` (`.stage` `flex: 1 1 0`, `.side` `flex: 0 0 280px; width: 280px`); pinned in TKT-207n:59-60 and TKT-207n:90. R1 freezes everything before line 48. |
| `ParticipantGrid.tsx` owns the count→layout rule and the hooks | `apps/web/src/components/call/ParticipantGrid.tsx:84` (`const single = participants.length === 1`), `:87-91` (`aria-label="Participants"`, `data-participant-count`, `className` from `styles.gridSingle`/`styles.grid`), `:96-100` (`data-participant-id`, `styles.tile` + `styles.stage`/`styles.side`) |
| CSS home is the grid's own module, never per-page CSS | TKT-207n:59 and :90 pin it; the grid imports `./ParticipantGrid.module.css` at `ParticipantGrid.tsx:24` |
| The existing grid spec is the no-fabrication precedent | `apps/web/src/components/call/participant-grid.spec.tsx:35-40,53-55` asserts the count hook AND the per-tile id count, and prints `GRID_ONE_PARTICIPANT` / `GRID_TWO_PARTICIPANTS` only after the assertions |

**Web/TS QA constraint (mirrors TKT-207n's canonical web-gate block):** the repo's own web target runs through Nx — `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='<regex>'` (the `test` target is `nx:run-commands` with `cwd: apps/web`, `command: jest`; the runner is Jest 30, whose path flag is `--testPathPatterns`). Jest pads its summary (`Tests:       3 passed, 3 total`), Nx injects ANSI colour, and the summary is emitted on stderr while spec `console.log` markers are on stdout — so every marker bar captures `2>&1` and strips ANSI with `sed 's/\x1b\[[0-9;]*m//g'`, and is judged on its PRINTED VALUE. The full web suite is foreign-red (TKT-207n discloses the set); every bar here is scoped through `--testPathPatterns`, never the whole suite. No bar is run at cut: all AC boxes stay unticked until the implementation lands.

**The jsdom seam (TKT-207n precedent):** jsdom has no layout engine — it cannot measure a tile's width or verify a 50/50 split in pixels. The mechanical contract is therefore the CSS source (the media query, the two-up and three-up rules, the absence of the stack) plus the rendered class names: the spec imports `ParticipantGrid.module.css` and asserts `container.className` contains the module's class value, so it works whether the Jest CSS-module mapper returns the key or a hash. This ticket never asks for a pixel, screenshot or eyeball assertion.

## Scope

- **In scope:**
  - `apps/web/src/components/call/ParticipantGrid.tsx` — class selection only: `gridSingle` for one participant, a new `gridTwo` for exactly two, a new `gridMany` for three or more. The per-tile `.tile`/`.stage`/`.side` class assignment stays as-is (R1's desktop half).
  - `apps/web/src/components/call/ParticipantGrid.module.css` — inside the existing `@media (max-width: 768px)` block only: remove the stack, add the one-full-width, two-up 50/50 and three-up equal-grid rules. Everything before the media query stays byte-identical.
  - `apps/web/src/components/call/participant-grid-mobile.spec.tsx` (NEW) — hermetic render spec for the 1- and 2-participant cases, asserting the hooks and the mobile class contract and printing `MOBILE_GRID_EQUAL_SPLIT=1`.
- **Out of scope / non-goals:**
  - The desktop layout bytes (R1) and any change outside the ≤768px media query.
  - Per-page CSS: `apps/web/src/app/session/[roomId]/page.tsx`'s inline `ROOM_CSS`, `apps/web/src/app/conference/page.module.css`, or any other page-level rule. The grid's CSS home is its own module (TKT-207n:59, :90).
  - `VideoTile.tsx` and its stream/variant contract; the mock-world injection seam; the reconnecting `renderOverlay` seam.
  - TKT-207ai's late-joiner media/`produce`-`consume` wiring and its spec — another lane owns it; this ticket neither edits nor gates those files.
  - Pixel/layout measurement, screenshots, manual UI confirmation, browser-e2e.
  - ADRs, migrations, schema, backend, signaling, the mint plane, and the 207aj/207ak scopes.
- **Interface boundary:**
  - Consumes TKT-207n's grid contract byte-for-byte: the `ParticipantTile` shape, the `renderOverlay` seam, the `aria-label` / `data-participant-count` / `data-participant-id` hooks, and the desktop layout rule. This ticket changes only WHICH CSS-module class the `<ul>` receives at counts 1/2/3+ and what those classes mean inside the mobile media query.
  - Consumes the CSS-module mapper supplied by `next/jest`; the spec asserts through the imported `styles` object, never through a hardcoded hashed name.
  - TKT-207ai is `done`; its layout-relevant 2-line change (`687d8f0b6`) is baseline in `ParticipantGrid.tsx`. This ticket adds class selection on top of that committed file and does not touch 207ai's media code or its scope: 207ai is late-joiner media, this is layout. No AC here waits on 207ai landing.

## Implementation details

- **Class selection (pinned, `ParticipantGrid.tsx`):** keep the existing `single = participants.length === 1` branch for `gridSingle`, and add exactly two count branches on the `<ul>`: `participants.length === 2` → `styles.gridTwo`; `participants.length >= 3` → `styles.gridMany`. The three classes are mutually exclusive and exactly one is applied. The per-tile class string (`styles.tile` + `styles.stage` for index 0, `styles.side` otherwise) is unchanged.
- **Mobile CSS (pinned, inside `@media (max-width: 768px)` in `ParticipantGrid.module.css`):**
  - Remove `flex-direction: column` and the `.side { flex: 0 0 auto; width: 100% }` override; the mobile container stays a row and wraps.
  - `.gridSingle .tile { width: 100% }` — the one-participant tile owns the full row.
  - `.gridTwo .tile { flex: 1 1 50%; width: 50%; max-width: 50% }` — two tiles share the row 50/50, side by side.
  - `.gridMany { flex-wrap: wrap }` with `.gridMany .tile { flex: 1 1 33.333%; min-width: 0 }` — an equal-basis grid that wraps responsively at 3+.
  - These names and values are pinned so the bars are deterministic; no new class is defined outside the media query (R1).
- **Mobile spec (pinned, `participant-grid-mobile.spec.tsx`):** render `ParticipantGrid` directly with fabricated plain-object streams (`{ getTracks: () => [{ stop: () => undefined }] } as unknown as MediaStream`), as the existing grid spec does. Import `styles` from `./ParticipantGrid.module.css`. For 1 participant assert `aria-label="Participants"`, `data-participant-count === '1'`, exactly one `[data-participant-id]`, and `container.className` contains `styles.gridSingle`. For 2 participants assert `data-participant-count === '2'`, exactly two `[data-participant-id]` (R4), and `container.className` contains `styles.gridTwo`. Print `MOBILE_GRID_EQUAL_SPLIT=1` only after all assertions in those cases pass. No config mock, no venue, no `getUserMedia`, no `srcObject` assignment and no pixel assertion.
- **Baseline anchor:** HEAD `9008d6448018d0ec7c2b7bfefae3233d265221f4` is the byte anchor for R1. The CSS file is clean at that HEAD; AC1 hashes the pre-media-query region of that version against the working tree.
- **No new dependency, CLI, target or venue** is introduced. Lint/typecheck for the touched paths use the repo's existing `npx eslint` / `npx tsc --noEmit -p apps/web/tsconfig.json` instruments.

## Plan

1. Add the `gridTwo` / `gridMany` count branches to `ParticipantGrid.tsx` without touching the per-tile classes or the grid's props/hooks.
2. Replace the stack rules inside `ParticipantGrid.module.css`'s `@media (max-width: 768px)` block with the pinned one-full-width, two-up 50/50 and three-up equal-grid rules; verify AC1's desktop byte guard first.
3. Add `participant-grid-mobile.spec.tsx` with the pinned assertions and marker; run every AC bar verbatim and paste outputs into `## Verification`.
4. QA gate (owner: frontend-testing + frontend-qa + frontend-lead): run the scoped `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='participant-grid'` suite, `npx tsc --noEmit -p apps/web/tsconfig.json`, `cd apps/web && npx eslint src/components/call/ParticipantGrid.tsx src/components/call/participant-grid-mobile.spec.tsx --max-warnings=0`, and have the team lead perform the QA-stage code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`; then run the read-only doc-integrity gate.
5. Lead close-out (owner: frontend-lead): verify 100% of ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` to `done` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Cut this as the mobile-only child TKT-207al and keep TKT-207n's desktop rule byte-identical | The user's clarification is explicit: keep the pinned desktop count→layout rule (one full stage + fixed-width side tiles) and add an equal split only at ≤768px. R1 makes the boundary mechanical by hashing the pre-media-query region of the CSS against baseline HEAD, so a desktop drift cannot hide inside a mobile ticket. | Equal split at ALL widths (rejected: it overrides TKT-207n:59-60's accepted desktop pin and would change the fixed-width side-tile contract), keep the current mobile stack (rejected: the user reported it as the defect and explicitly rejected it), a numeric ticket (rejected: breaks 207-family letter sequencing) |
| 2026-11-28 | Put the mobile rules in the grid's own CSS module and select classes in the grid component | The count→layout rule already lives in `ParticipantGrid.tsx` with its CSS in `ParticipantGrid.module.css` (TKT-207n:59, :90). Adding the mobile branch there keeps one owner for the rule and keeps it testable from a component render; the spec can assert the class contract without a page, a venue or a viewport. | Per-page CSS on the session or conference page (rejected: violates the grid's CSS-home rule and forks the layout in two places), a JS `matchMedia` branch in the component (rejected: invented runtime dependency and not jsdom-assertable), override via `!important` in a page file (rejected: same CSS-home violation plus specificity drift) |
| 2026-11-28 | Pin exact class names (`gridSingle`, `gridTwo`, `gridMany`) and values (`50%`, `33.333%`) and assert classes, not pixels | Draft pre-flight executes every AC bar mechanically; a pixel or eyeball bar cannot run on a clean machine, and jsdom paints nothing (TKT-207n precedent). Pinning the class names and values makes the CSS-source greps deterministic and the Jest assertion stable whether the CSS-module mapper yields the key or a hash. | Screenshot or computed-width assertion (rejected: jsdom has no layout, so the bar is impossible), eyeball UI check (rejected: not mechanically checkable), leaving class names to the implementer (rejected: unpinned names let the AC drift from the implementation) |
| 2026-11-28 | Leave TKT-207ai's in-flight `ParticipantGrid.tsx` edits to that lane and treat it as sequencing only | 207ai is being implemented concurrently by another lane and owns late-joiner media, not layout. This ticket pins the layout contract without touching that code or its scope, and no AC here depends on 207ai landing. | Editing the grid's media/stream code here (rejected: foreign scope and a live interleave), gating this ticket on 207ai landing (rejected: no AC needs 207ai's media path; order constrains start, not close), folding this into 207ai (rejected: cross-scope and would reopen a lane already in flight) |
| 2026-11-28 | Supersede the 2026-11-28 "207ai in flight / sequencing only" decision row with the verified landed state | The prior row said 207ai was "being implemented concurrently by another lane" and treated this ticket as sequenced after that lane's landing. That premise is stale: 207ai is `Status: done` (ticket header + `docs/tickets/README.md:404`); its layout-relevant 2-line change landed at `687d8f0b6` on 2026-11-28T17:51:54+08:00 in `apps/web/src/components/call/ParticipantGrid.tsx` (stream made optional), after this ticket was cut at 17:43:14, and 207ai closed at `0cd25b410`. The three literal claims (Parent metadata, Interface boundary, Risks) are corrected to landed tense because this is a factual correction of tree state; this old row stays byte-identical as history under the append-only rule. The true statement "No AC here waits on 207ai landing" is unchanged — only its in-flight premise was wrong. | Rewriting or deleting the old row (rejected: decision logs are append-only), leaving the stale claims in place (rejected: technical pre-flight B1 HOLD), gating this ticket on 207ai (rejected: 207ai is done and its 2-line change is baseline) |
| 2026-11-28 | Record the draft pre-flight PASS 1 HOLD and fix pass 1 | Technical pre-flight PASS 1 returned HOLD on blocker B1 only (the three stale 207ai in-flight claims); the lifecycle half returned ACCEPT. This fix rewrites those three claims to landed tense, appends the superseding row above, adds AC7 with a mechanically runnable source bar for the 3+ `styles.gridMany` selection (R2/R5), and files a dated project-manager Audit row with no code-review grade. No AC is ticked and `Status: draft` is unchanged — dispatch, QA and close remain separate rulings. A post-media-region byte guard was NOT creatable: the baseline CSS at `9008d6448018d0ec7c2b7bfefae3233d265221f4` ends at the media query's closing brace (59 lines, no trailing bytes), so there is no post-media region to anchor; R1's pre-media guard and AC2's stack-marker guard already cover the file. | Editing the old 207ai decision row or ticking ACs (rejected: append-only and no dispatch/close authority), adding a guard over an empty byte region (rejected: no anchor), changing AC1-AC6 bars (rejected: out of scope for this fix pass) |
| 2026-11-28 | Supersede ONLY the 207ai close-SHA citation in the preceding supersession row | The preceding 2026-11-28 row ("Supersede the 2026-11-28 "207ai in flight / sequencing only" decision row with the verified landed state") cites 207ai's close at `0cd25b410`. Verified against commit history: `0cd25b4103e42c831caa53d5b8a1ff9a12a7282e` is `docs(tickets): close TKT-207aj with grade A review` with footer `Refs: TKT-207aj` at 2026-11-28T22:37:14+08:00 — it closes 207aj, not 207ai. The verified TKT-207ai close is `96590008342d64ac91b890e06509357b3e95c8b8` (`docs(tickets): close TKT-207ai and withdraw five AC1-AC5 AC-waiver rows`, footer `Refs: TKT-207ai`, 2026-11-28T18:51:37+08:00). All other reasoning in that row stands verified and unchanged: 207ai is `Status: done`, and its layout-relevant 2-line change `687d8f0b68cb96d44d74725b21893261c1ad25d2` (`feat(session): wire real remote media for late joiners`, `Refs: TKT-207ai`, 2026-11-28T17:51:54+08:00) is baseline in `ParticipantGrid.tsx`. This row supersedes only the cited SHA; decision logs are append-only, so the row at `:94` stays byte-identical as history and an in-place rewrite is rejected. | Editing that landed row in place (rejected: append-only — never rewrite or delete a landed row), leaving the mis-citation uncorrected (rejected: false provenance in the decision record), trusting the bare short SHA without checking its `Refs:` footer (rejected: the footer proves it is 207aj's close) |
| 2026-11-28 | Add a by-addition note on the baseline CSS trailing newline and post-media guard availability | The fix-pass 1 row states the baseline CSS at `9008d6448018d0ec7c2b7bfefae3233d265221f4` "ends at the media query's closing brace (59 lines, no trailing bytes)". Re-verified bytes: the file is 59 lines and ends with `}\n` (a trailing newline exists; last three bytes `0a 7d 0a`), so the "no trailing bytes" wording is imprecise. A post-media-region byte guard WOULD be creatable in the working tree, anchored on the newline after the final brace. This is a strengthening record only: AC1 through AC7 remain operative exactly as written, and the close-stage QA code review is the backstop for where the new rules land. No AC is ticked and `Status: draft` is unchanged; this note grants no dispatch, QA or close authority. | Rewriting the fix-pass 1 row in place (rejected: append-only), adding or changing any AC bar (rejected: out of scope for a by-addition record), treating the trailing newline as a layout rule (rejected: it is not a CSS rule) |
| 2026-11-28 | Auto-promote TKT-207al `draft → open` on dual pre-flight ACCEPT at HEAD `0513f540777da5cf6fc5b71b67c9e1642894251a` | The TKT-258 promotion pre-flight ran exactly two read-only review lanes per pass, capped at 10, with every AC pass bar executed and both lanes re-reading the tree at the same HEAD. **Pass 1:** technical lane HOLD on blocker B1 (three stale 207ai "in flight / sequencing only" claims in Parent, Interface boundary and Risks, falsified by 207ai being `done` with its layout-relevant 2-line change `687d8f0b6` landed); lifecycle lane ACCEPT. Fix landed at `b3d0b596d75b8f1527fd44ece2b5048829c4fc34`. **Pass 2:** technical lane HOLD on blocker B2 (a false close-SHA citation: `0cd25b410` closes TKT-207aj per its `Refs: TKT-207aj` footer, not 207ai; the verified 207ai close is `96590008342d64ac91b890e06509357b3e95c8b8`); lifecycle lane ACCEPT. Fix landed at `0513f540777da5cf6fc5b71b67c9e1642894251a`. **Pass 3:** both lanes ACCEPT at that same HEAD — technical lane implementation-detail grade **A−** (B− floor cleared, per-criterion findings audited) and lifecycle lane ACCEPT. Executed-bar evidence: AC1 (pre-media-query desktop bytes) and AC6 (existing no-fabrication grid spec) green; AC2, AC3, AC4, AC5 and AC7 red solely because their deliverables are absent at HEAD — each bar is executable as written and non-vacuous, so the §2a rule classifies that RED as sound-and-checkable, not unpromotable (the only hard stop would be a dependency on an unaccepted ADR, and there is none). The 10-pass cap was not reached. This flip records the promotion only: it does **not** itself authorize implementation dispatch, QA or close — dispatch remains a separate user ruling — and all seven AC boxes stay unticked until each bar is met at close. | Re-promoting without the loop (rejected: TKT-258 makes pre-flight mandatory before any draft is picked up), closing after 10 HOLD passes (rejected: the loop cleared at pass 3), treating a §2a deliverable-absent RED as a blocker (rejected: bars are sound and checkable), ticking ACs or dispatching on the strength of the flip (rejected: no dispatch or close authority is granted and ACs stay unticked until close), rewriting earlier decision rows (rejected: decision logs are append-only) |

## Acceptance criteria

- [ ] **AC1 — Desktop layout bytes unchanged. (R1, R5)** NO-REGRESSION GUARD (green at cut; must stay green). Pass bar: `d=apps/web/src/components/call/ParticipantGrid.module.css; head=9008d6448018d0ec7c2b7bfefae3233d265221f4; a=$(git show "$head:$d" | awk '/@media \(max-width: 768px\)/{exit} {print}'); b=$(awk '/@media \(max-width: 768px\)/{exit} {print}' "$d"); test -n "$a" && test "$a" = "$b" && echo OK` → exit 0 and `OK`. Supersedes: none.
- [ ] **AC2 — The ≤768px media query exists and the old stack is gone. (R2, R5)** Pass bar: `d=apps/web/src/components/call/ParticipantGrid.module.css; test -f "$d" && test "$(grep -cF '@media (max-width: 768px)' "$d")" -ge 1 && test "$(grep -cF 'flex-direction: column' "$d")" -eq 0 && test "$(grep -cF 'flex: 0 0 auto' "$d")" -eq 0 && echo OK` → exit 0 and `OK` (pre-work: RED — both stack markers are present at cut). Supersedes: none.
- [ ] **AC3 — Two tiles split 50/50 at mobile. (R2, R5)** Pass bar: `d=apps/web/src/components/call/ParticipantGrid.module.css; test -f "$d" && test "$(grep -cF 'gridTwo' "$d")" -ge 1 && test "$(grep -cF '50%' "$d")" -ge 1 && echo OK` → exit 0 and `OK` (pre-work: RED — neither marker exists at cut). Supersedes: none.
- [ ] **AC4 — Three or more tiles form an equal wrapping grid at mobile. (R2, R5)** Pass bar: `d=apps/web/src/components/call/ParticipantGrid.module.css; test -f "$d" && test "$(grep -cF 'gridMany' "$d")" -ge 1 && test "$(grep -cF '33.333%' "$d")" -ge 1 && echo OK` → exit 0 and `OK` (pre-work: RED — neither marker exists at cut). Supersedes: none.
- [ ] **AC5 — Hermetic Jest proof of hooks + mobile class contract for 1 and 2 participants. (R3, R5)** Pass bar: `f=apps/web/src/components/call/participant-grid-mobile.spec.tsx; test -f "$f" && out=$(NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='participant-grid-mobile\.spec' 2>&1) && clean=$(printf '%s\n' "$out" | sed 's/\x1b\[[0-9;]*m//g') && printf '%s\n' "$clean" | grep -Fq 'MOBILE_GRID_EQUAL_SPLIT=1' && printf '%s\n' "$clean" | grep -Eq 'Tests: +[1-9][0-9]* passed, [1-9][0-9]* total' && echo OK` → exit 0 and `OK` (pre-work: RED — the spec file is absent). Supersedes: none.
- [ ] **AC6 — No fabricated tiles in the existing grid contract. (R4, R5)** NO-REGRESSION GUARD (green at cut; must stay green). Pass bar: `out=$(NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='components/call/participant-grid\.spec' 2>&1) && clean=$(printf '%s\n' "$out" | sed 's/\x1b\[[0-9;]*m//g') && printf '%s\n' "$clean" | grep -Fq 'GRID_ONE_PARTICIPANT' && printf '%s\n' "$clean" | grep -Fq 'GRID_TWO_PARTICIPANTS' && printf '%s\n' "$clean" | grep -Eq 'Tests: +3 passed, 3 total' && echo OK` → exit 0 and `OK`. Supersedes: none.
- [ ] **AC7 — Three or more participants select `styles.gridMany` in the grid component. (R2, R5)** Pass bar: `f=apps/web/src/components/call/ParticipantGrid.tsx; test -f "$f" && test "$(grep -cF 'participants.length >= 3' "$f")" -ge 1 && test "$(grep -cF 'styles.gridMany' "$f")" -ge 1 && echo OK` → exit 0 and `OK` (pre-work: RED — neither marker exists at cut; the current selector is `single ? styles.gridSingle : styles.grid`). Supersedes: none.

## AC waivers

None.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1 verbatim bar                         → exit 0 + OK (desktop bytes unchanged)
AC2 verbatim bar                         → exit 0 + OK (media query present, stack markers absent)
AC3 verbatim bar                         → exit 0 + OK (gridTwo + 50% present)
AC4 verbatim bar                         → exit 0 + OK (gridMany + 33.333% present)
AC5 verbatim bar                         → exit 0 + OK (MOBILE_GRID_EQUAL_SPLIT=1 after assertions)
AC6 verbatim bar                         → exit 0 + OK (existing grid spec still green)
AC7 verbatim bar                         → exit 0 + OK (gridMany selected for 3+ participants)
npx tsc --noEmit -p apps/web/tsconfig.json, cd apps/web && npx eslint <touched paths> --max-warnings=0
node scripts/gate-doc-integrity.mjs --quiet → exit 0, REGRESSION 0
```

No bar is run at cut; all seven boxes stay unticked until the implementation lands and each printed value matches its pin.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | — | — | Pending. |
| — | frontend-testing | QA gate: scoped `participant-grid` suites | Pending: exit 0 + printed values |
| — | frontend-qa | Static gate: `npx tsc --noEmit` + scoped `npx eslint` | Pending: exit 0, no findings |
| — | frontend-lead | **Code review (QA stage) — grade <A\|A+>** | Pending: per-criterion findings with evidence |
| — | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | Pending: exit 0, REGRESSION 0 |
| — | frontend-lead | Close verdict + commit SHAs | Pending: ACs 7/7 ticked, Status → done |
| 2026-11-28 | project-manager | Fix pass 1 — stale 207ai status correction | Verifier: project-manager. No code-review grade issued (documentation fix pass, not QA close). |
| 2026-11-28 | project-manager | Record — correct 207ai close SHA citation | Verifier: project-manager. By-addition documentation record only; no code-review grade issued and no QA close. |
| 2026-11-28 | project-manager | Promotion — draft → open on dual pre-flight ACCEPT | Verifier: project-manager. Both halves ACCEPT at HEAD `0513f540777da5cf6fc5b71b67c9e1642894251a` (technical implementation-detail grade A−, lifecycle ACCEPT, pass 3). No code-review grade issued — this is a promotion record, not a QA close; ACs remain unticked and dispatch is a separate user ruling. |

## Files touched (TKT-207al)

| File | Date | Commit |
| ---- | ---- | ------ |
| apps/web/src/components/call/ParticipantGrid.tsx | pending | pending |
| apps/web/src/components/call/ParticipantGrid.module.css | pending | pending |
| apps/web/src/components/call/participant-grid-mobile.spec.tsx | pending | pending |

## Risks / open questions

- **jsdom has no layout.** A 50/50 split cannot be proven in pixels here — the bars assert the media query, the two-up and three-up CSS rules, and the rendered CSS-module class contract (TKT-207n precedent). A future browser-e2e may verify pixels; that is not this ticket's bar.
- **Desktop contract must not drift.** AC1 is a no-regression guard on the pre-media-query CSS bytes. Any desktop edit made while landing this slice turns AC1 red and blocks close — the implementer must keep new rules inside the media query.
- **TKT-207ai is `done` in the same file.** TKT-207ai is `done`; its layout-relevant 2-line change (`687d8f0b6`) is baseline in `ParticipantGrid.tsx`. This ticket adds class selection on top of that committed file and does not touch 207ai's media code or its scope. No AC here waits on 207ai landing; an irreconcilable interleave is escalated to the Supervisor, never resolved by reverting another lane's work.
- **Full web suite is foreign-red** (TKT-207n discloses the set). All bars are scoped through `--testPathPatterns`; a whole-suite red is not this ticket's finding.
- **Not dispatched.** Promotion pre-flight (two read-only lanes, every bar executed, ACCEPT, max 10 passes) is a gate that runs before dispatch; a `draft → open` flip and the implementation dispatch remain separate user rulings.
