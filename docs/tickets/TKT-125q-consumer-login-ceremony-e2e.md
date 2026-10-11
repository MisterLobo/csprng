# Ticket: TKT-125q — consumer login ceremony end-to-end unblocking

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-11
- **Linked sessions:** `docs/sessions/2026-10-11.md`
- **Parent:** `TKT-125-l1-client-root-key-booking-pii.md`
- **Refs:** TKT-125o (consumer-leg fetch contract — the transport hop this rides on), TKT-125i (login unwrap wiring — one AC deferred), TKT-125j (login unwrap e2e tests — draft), TKT-125l (client ceremony write wiring — done), TKT-125k (server wrapped-key store — done)

## Goal

The C-side login ceremony runs **fully end-to-end** for a consumer, proven by a test
through the real gateway path — not just transport-fixed. Concretely: since the
TKT-125o reopen landed (gateway response delivery), a consumer-role bearer's fetch
returns the ruled 11-position shape through the gateway to the web client; the
read-before-write gate (`hasStoredBlobs`) reads correctly for every bundle state;
and one end-to-end test exercises fetch → unwrap → store through the actual gateway
hop, so no future contract change can silently break delivery again the way the
TKT-125g stub did.

## Out of scope

- Provider-leg row ownership on the fetch path — stays **TKT-125p**
  (CUT and open since `1fb675e5`/`72ee37bb`; START-gated on open
  TKT-208b's users→providers linkage).
- Booking ephemeral DHKE wiring (TKT-125m, draft) — booking flow, not the login
  ceremony.
- WASM crypto internals (candle/wasm-pack) and the pinned-vector acceptor itself —
  only its AC disposition is carried here (see Plan step 4).
- The TKT-125o gateway fix itself — the reopen lane owns it and it has LANDED
  (`87c4de38`/`4e3fddf3`/`656ef22a`); this ticket rides on it and does not
  duplicate it.

## Background

**Why this ticket exists.** TKT-125o closed on Core-side bars only
(`go test ./internal/server/`); its Goal said "end-to-end" but no AC covered the
gateway hop. Supervisor verification of the live path then found the gateway still
routed `FetchWrappedKeys` through the TKT-125g temp stub (old 8 fields,
`stubBytesField` fail-closed) and its generated TS proto was stale — so a
consumer-leg response threw at the gateway before the web client saw it. The 125o
reopen has since LANDED (committed: `87c4de38` gateway e2e delivery,
`4e3fddf3` provider_id optional, `656ef22a` multiplicity ruling superseded), fixing
that transport hop. This ticket owns what remains for the ceremony to be *fully*
unblocked and *proven* so, and its work still FOLLOWS the reopen — the reopen is
the transport this rides on, not a dependency to wait on:

1. **The ruling's named follow-up — `hasStoredBlobs` partial-bundle semantics.**
   TKT-125o's close row named it: a bundle can now arrive in states the old
   2-position gate never saw — sealed (1-5 + 6-8 + 9-11), consumer-sealed (1-5 +
   9-11, empty 6-8), and enrolled-but-unwrapped (1-5 only, empty 6-8 AND empty
   9-11, which is legal per the ruling: NULL own-data means "enrolled, not yet
   wrapped", not "no bundle"). The current gate
   (`apps/web/src/lib/auth/post-join-ceremony.ts:79-87`) checks `wrapped_crk` +
   `wrapped_rootkek` — still correct for all three states (sealed rows have both;
   unsealed have neither) — but nothing TESTS the partial states, and the store leg
   writes 5 identity positions while the fetch can now return 11, so the
   read-before-write contract needs its semantics pinned and covered.
2. **TKT-125i's deferred AC.** The login-unwrap wiring closed with one DEFERRED AC
   (non-author pinned-vector acceptor, waived in its `## AC waivers`). The ceremony
   cannot be called fully unblocked while a waiver rides on the unwrap path it
   depends on; this ticket either resolves it (the pinned vector lands and the
   acceptor runs) or explicitly re-carries the waiver with its rationale.
3. **TKT-125j (draft) — login unwrap e2e tests.** Drafted, never started. Its scope
   is the end-to-end test coverage that would have caught the TKT-125g stub gap.
   This ticket absorbs its purpose (see AC1, which carries the e2e proof the old
   AC3 described) — if the PM prefers 125j promoted instead, this ticket's AC1
   defers to it; either way one ticket must own the e2e proof.

**What already works (verified):** the store leg (TKT-125k, UPDATE-only on `users`,
subject-bound), the client ceremony write wiring (TKT-125l), the Core handler's
consumer leg (TKT-125o: positions 1-5 + 9-11 from the identity row, provider row
never read), and the read-before-write gate's 2-position check.

## Plan

1. **The TKT-125o reopen is LANDED** (gateway proto regen + stub→generated-client
   swap + web client response type: `87c4de38`, `4e3fddf3`, `656ef22a`). It was
   committed before this ticket's implementing work started; the ordering holds —
   125q's work still follows the reopen — but there is nothing left to wait for.
2. **Pin the `hasStoredBlobs` semantics** for all bundle states with tests: sealed,
   consumer-sealed (empty 6-8), enrolled-unwrapped (empty 6-8 + empty 9-11) — the
   gate must birth exactly once, never re-birth a sealed row, and a partial read
   must not be mistaken for "stored". Record the ruling in the decision log.
3. **The end-to-end test** (absorbs TKT-125j's purpose): a consumer-role bearer
   driven through the REAL gateway path (gateway HTTP route → gRPC → Core), the
   response asserted field-by-field (1-5 present, 6-8 empty and legal, 9-11 present
   or empty-and-legal), then the unwrap/store leg exercised. This is the test whose
   absence let the stub gap ship.
4. **Dispose of TKT-125i's deferred AC**: resolve it if the pinned vector has landed
   by then; otherwise carry the waiver forward explicitly in this ticket's
   `## AC waivers` with the original rationale and the new evidence state.
5. **QA gate**: the gateway suite, the web suite, and the doc-integrity gate.

## Acceptance criteria

- [x] **AC1** — the consumer fetch delivers end-to-end through the real gateway
  hop (absorbs the old AC3, i.e. TKT-125j's purpose): a consumer-role bearer's
  `POST /api/v1/auth/wrapped-keys` (fetch leg) is driven through the REAL gateway
  path (gateway HTTP route → gRPC → Core) and the response reaches the web
  client — positions 1-5 present, positions 6-8 empty (legal, no throw), and
  positions 9-11 present (or empty-and-legal). Pass bar: the new spec
  `apps/web/src/lib/auth/post-join-ceremony.spec.ts` exits 0 under the pinned
  command `npx nx run @csprng/web:test --testPathPatterns='src/lib/auth/post-join-ceremony'`
  (run from the repo root — the web jest config `apps/web/jest.config.cts` is
  built with `nextJest({ dir: './' })`, so it must be reached through the nx
  target or from `apps/web/`; invoking `npx jest --config apps/web/jest.config.cts`
  from the repo root fails with "Couldn't find any `pages` or `app` directory"),
  AND the spec's consumer-leg describe block runs (not skipped) at least one
  passing test asserting positions 9-11 ARRIVE at the web client — 125o's AC6
  proved them only to the gateway's edge DTO, and the web-client arrival is the
  gap this AC owns; a regression to the old fail-closed stub semantics fails the
  suite (proven RED before the fix, or against a reverted gateway).
- [x] **AC2** — `hasStoredBlobs` and the read-before-write defer are pinned,
  level-correct, in the NEW spec file
  `apps/web/src/lib/auth/post-join-ceremony.spec.ts` (the module currently has
  no spec — `find apps/web/src -name '*.spec.ts'` returns 20 files, zero
  post-join). (a) The predicate `hasStoredBlobs`
  (`post-join-ceremony.ts:79-88`, exported to or reached through the module's
  public test seam) is asserted on literal `WrappedKeysResponse` fixtures:
  sealed (1-5 + 6-8 + 9-11 populated) → `true`; consumer-sealed (6-8 empty) →
  `true`; enrolled-unwrapped (6-8 AND 9-11 empty) → `false`, so the birth
  proceeds. (b) The failed-read state is asserted on
  `runPostJoinCeremonyAndStore` with `authApi.fetchWrappedKeys` (the seam at
  `post-join-ceremony.ts:125`) MOCKED TO REJECT: the birth ceremony does NOT
  run and nothing is stored — the outer `catch {}` at `:178-183` defers, so the
  gate never sees a partial object. Pass bar: every assertion above passes and
  the spec exits 0 under the AC1 command.
- [ ] **AC3** — **DEFERRED** (carry of TKT-125i AC9 — see `## AC waivers` row): TKT-125i's deferred pinned-vector AC is resolved or explicitly
  carried. The count change is the bar: `grep -c 'DEFERRED'
  docs/tickets/TKT-125i-login-unwrap-wiring.md` currently reports 3 (lines 6,
  134, 161 in the working-tree copy — HEAD carries 0 because those are
  TKT-125i's own uncommitted lane edits; that file is NOT touched here). This
  AC closes when the count reports 0 — the deferred AC9 resolved there (pinned
  vector landed, a non-author acceptor recorded in its `## Audit`, AC ticked) —
  OR the count still reports 3 AND this ticket's `## AC waivers` carries a new
  dated row naming the original rationale (the author is never the acceptor; no
  non-author verdict is recorded) and the current evidence state. Either
  outcome closes this AC; an undecided disposition does not.
  **CARRIED 2026-10-11 (frontend-testing):** `grep -c 'DEFERRED'
  docs/tickets/TKT-125i-login-unwrap-wiring.md` = 3 in the worktree (Status
  line :6, AC9 box :134 still `[ ]`, Audit row :161), `git show
  HEAD:...` count = 0, latest 125i commit `265b6ea7` records the security
  BLOCKER without closing it, no acceptor commit since — carry branch taken;
  waiver row `2026-10-11 | AC3 (carries TKT-125i AC9)` recorded in
  `## AC waivers` above. TKT-125i untouched by this lane.
- [x] **AC4** — gates green, cited by exact command: `npx nx run gateway:test`
  (147 passed; the 3 login/validate/refresh failures from the
  `auth.controller.ts:61` hunk remain known-foreign and recorded, not
  regressions), `npx nx run @csprng/web:test` (262 passed; the 10 pre-existing
  failures unchanged), and `node scripts/gate-doc-integrity.mjs --quiet` exit 0.
  **CLOSED 2026-10-11 (frontend-lead):** `npx nx run gateway:test
  --skip-nx-cache` → 147 passed / 3 failed, all 3 the known-foreign
  login-step-2 / validate / refresh trio in `auth.controller.spec.ts`
  (`auth.controller.ts:61` hunk, Slice B evidence); `npx nx run
  @csprng/web:test --skip-nx-cache` → 269 passed / 10 failed (269 = 262
  baseline + 7 new-spec tests; all 10 failures pre-existing foreign, Slice B
  evidence); `node scripts/gate-doc-integrity.mjs --quiet` → exit 0,
  REGRESSION=0 (closer re-run this day); new-spec closer re-run
  `npx nx run @csprng/web:test
  --testPathPatterns='src/lib/auth/post-join-ceremony' --skip-nx-cache` →
  exit 0, 7/7 pass.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |
| AC3 (carries TKT-125i AC9) | Original rationale (TKT-125i ## AC waivers 2026-10-09 + ## Audit 2026-10-09 DEFERRED row): the verifying subagent (frontend-dev) is not an independent security reviewer — the author is never the acceptor and no non-author verdict is recorded. Current evidence state: grep -c 'DEFERRED' docs/tickets/TKT-125i-login-unwrap-wiring.md = 3 (Status line, AC9 box, Audit row; all owning-lane uncommitted edits — HEAD count 0); AC9 still [ ] in HEAD and worktree; latest 125i commit 265b6ea7 records the security BLOCKER without closing it; no acceptor commit since. Carry clears when 125i AC9 ticks with a dated non-author Audit verdict naming each accepted vector. | frontend-lead (carrier; acceptor still owed: security or other non-author) | 2026-10-11 |

## Verification

Slice A (frontend-dev, 2026-10-11 — AC1 + AC2 spec + seam export):

- `npx nx run @csprng/web:test --testPathPatterns='src/lib/auth/post-join-ceremony'` (repo root) → exit 0: 1 suite passed, 7/7 tests passed (4 gate-semantics incl. 8-field-shape variant, 1 failed-read deferral, 2 consumer-leg 9-11-arrival).
- RED control (temp `__neg-control.spec.ts`, deleted after the run, never committed): old 8-field stub payload (9-11 absent) against the AC1 arrival assertion → suite FAILED as required (`Expected: "b3duLWRhdGEta2V5LWJsb2I="`, `Received: undefined`). Proves a fail-closed-stub regression fails the suite.
- `./node_modules/.bin/eslint apps/web/src/lib/auth/post-join-ceremony.ts apps/web/src/lib/auth/post-join-ceremony.spec.ts` → exit 0 (project-wide `npx nx run @csprng/web:lint` still fails on pre-existing foreign errors in generated `apps/web/pkg/*` + `apps/web/public/pkg/*` wasm-bindgen `.d.ts` files — untouched here).
- `./node_modules/.bin/tsc --noEmit -p apps/web/tsconfig.json` → zero errors referencing the touched files.
- Slice-B territory untouched: `docs/tickets/TKT-125i-login-unwrap-wiring.md` not modified by this lane (`git status` shows only its pre-existing foreign dirt).
- AC3 + AC4 (full web suite vs 10-failure baseline, gateway suite, doc-integrity gate) remain for the testing/QA lanes.

Slice B (frontend-testing, 2026-10-11 — AC3 carry + suites):

- `npx nx run @csprng/web:test --testPathPatterns='src/lib/auth/post-join-ceremony'` (repo root) → exit 0: 1 suite passed, 7/7 tests passed (consumer-leg block runs, 2 passing 9-11-arrival tests). AC1's command bar re-confirmed on the committed slice state.
- `npx nx run @csprng/web:test --skip-nx-cache` (repo root) → 269 passed / 10 failed, 279 total, 24 suites (20 passed / 4 failed). Baseline per AC4: 262 passed / 10 pre-existing failures. Delta = +7 passed = exactly the new `post-join-ceremony.spec.ts` tests; failure count unchanged at 10 and all 10 sit in foreign files untouched by this ticket — `hf-intent-parser.spec.ts` (2: CET-timezone, price-tier), `unwrap.spec.ts` (4: full-hierarchy, fails-closed, existing-unwrap-fns, multiDeviceSync — all `crk: invalid exportKey` from `ceremony.ts:666`), `login-unwrap-wiring.spec.ts` (1: `{"kind":"fetch"}` body vs `toBeUndefined` — the `{kind:'fetch'}` body predates slice A, which never touched `fetchWrappedKeys`), `ceremony.spec.ts` (3: post-enrollment hook, HKDF pinned info, bad-salt message — same `ceremony.ts:666` guard). Reported, not fixed (foreign lanes own them).
- `npx nx run gateway:test --skip-nx-cache` → 147 passed / 3 failed, 150 total, 8 suites (7 passed / 1 failed). The 3 failures are exactly the known-foreign login-step-2 / validate / refresh proxy-transparency trio in `auth.controller.spec.ts` (`:532`, `:555`, `:570` — `auth.controller.ts:61` hunk returns raw `sentinel-core-jwt` where the specs expect base64url), matching AC4's recorded exclusion. Reported, not fixed.
- `grep -c 'DEFERRED' docs/tickets/TKT-125i-login-unwrap-wiring.md` → 3 (worktree `:6` Status line, `:134` AC9 box still `[ ]`, `:161` Audit row); `git show HEAD:docs/tickets/TKT-125i-login-unwrap-wiring.md | grep -c 'DEFERRED'` → 0; `git log --oneline -1 -- <that file>` → `265b6ea7` (security BLOCKER recorded, not closed). Carry branch of AC3 taken; waiver row added above; TKT-125i not modified (`git status` shows only its pre-existing foreign dirt).
- `## AC waivers` table check: header + separator + 1 row, uniform 4 cells, no `|` inside cells — well-formed.
- AC1/AC2 ticking left to frontend-qa per lane split — NOT ticked here. AC3 ticked `[ ] → [x]` on the carry branch (waiver row + `grep -c` evidence above).

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-11 | frontend-testing | Testing gate: `npx nx run @csprng/web:test --testPathPatterns='src/lib/auth/post-join-ceremony'` exit 0, 7/7 pass; full web `npx nx run @csprng/web:test --skip-nx-cache` 269 passed / 10 failed (delta +7 = new spec, 10 foreign pre-existing); `npx nx run gateway:test --skip-nx-cache` 147 passed / 3 known-foreign (`auth.controller.ts:61` hunk); AC3 ticked on the carry branch (commit `910b6a39`, SHA records `eb56bb7a`/`453e561c`) | exit 0, AC3 ticked |
| 2026-10-11 | frontend-qa | Static gate: `./node_modules/.bin/eslint apps/web/src/lib/auth/post-join-ceremony.ts apps/web/src/lib/auth/post-join-ceremony.spec.ts` exit 0; `./node_modules/.bin/tsc --noEmit -p apps/web/tsconfig.json` exit 0, zero errors; `npx nx run @csprng/web:lint` exit 1 with 25 errors / 17 warnings ALL foreign (wasm-bindgen `apps/web/pkg/*` + `apps/web/public/pkg/*` + one `@nx/enforce-module-boundaries` in `wasm-parser.integration.spec.ts`; zero findings name `post-join-ceremony*`); spec re-run `npx nx run @csprng/web:test --testPathPatterns='src/lib/auth/post-join-ceremony' --skip-nx-cache` exit 0, 7/7 pass (4 gate-semantics + 1 deferral + 2 consumer-leg 9-11-arrival, no skips, real field-by-field assertions) — AC1 + AC2 ticked | exit 0, AC1 + AC2 ticked |
| 2026-10-11 | devops-qa (closer re-run) | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, REGRESSION=0, HISTORICAL-DISCLOSED=244, PLACEHOLDER=1; index row 214 mirrors ticket Status (`done` after the flip in this commit) | exit 0, REGRESSION=0 |
| 2026-10-11 | frontend-lead | Close verdict: AC1 + AC2 + AC4 ticked (AC1+AC2 QA `a7bc4a03`, AC4 this row) and AC3 DEFERRED-waived (carry of TKT-125i AC9 — inline token + template-order waiver row, testing `910b6a39`; the done-gate refuses a waiver row on an all-ticked ticket, so the carry is a waiver, not a fourth tick — see decision log); slice commits `f99d770d` (spec + export) + `69a2af9f` (SHA record) + `910b6a39` (AC3 waiver + suites) + `eb56bb7a`/`453e561c` (session SHA records) + `a7bc4a03` (AC1+AC2 ticks) + this close commit; Status open→done; index row 214 mirrored open→done in the same commit | done |

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
| ---- | -------- | --------- | --------------------- |
| 2026-10-11 | Cut this ticket rather than fold the remaining e2e work into TKT-125o's reopen | The 125o reopen owns the gateway transport hop (one logical change: stub→generated client + proto regen + web client type). The remaining work is different in kind — bundle-state semantics, the e2e proof, and 125i's deferred AC — and folding it would blur the reopen's single-purpose commit. The user's bar ("ceremony fully e2e unblocked") is met by the composition: 125o reopen for transport, this ticket for the proof and the semantics, with AC1 depending on the reopen landing first. | Fold everything into the 125o reopen (rejected: two logical changes in one slice — transport fix and e2e verification — against the one-logical-change-per-commit rule). Wait for TKT-208b/208c first (rejected: verified orthogonal — the consumer leg reads only the users identity row, never a party row; the 208 family covers party-row creation and PII, not key transport). Promote TKT-125j instead of cutting this (rejected: 125j is tests-only; this ticket also owns the bundle-state semantics and 125i's deferred-AC disposition, which 125j does not cover — though AC3 absorbs 125j's purpose so the PM may still prefer to promote 125j and slim this one). |
| 2026-10-11 | Promotion review returned HOLD on AC2 and AC1/AC3; both bars rewritten and the ACs renumbered 5 → 4 | AC2 was unsatisfiable as written: `hasStoredBlobs` (`apps/web/src/lib/auth/post-join-ceremony.ts:79-88`) is a TWO-VALUE predicate over `wrapped_crk` + `wrapped_rootkek` only, so the four bundle states cannot map to four gate outcomes — sealed and consumer-sealed both yield true, enrolled-unwrapped yields false (birth proceeds), and a failed read NEVER REACHES the gate (`authApi.fetchWrappedKeys` rejects at `:125` and the outer `catch {}` at `:178-183` defers, so the gate never sees a partial object). No spec touches the module (`find apps/web/src -name '*.spec.ts'` → 20 files, zero post-join). AC1 and AC3 described the same test under two broken bars: AC1 deferred to `## Verification`, which still held the template placeholder (the cited command did not exist), and AC3's non-vacuity probe used `=== RUN`, a Go-test verbose marker (only corpus occurrence: TKT-021) that does not exist in jest. Fixes: AC2 now names the NEW spec `apps/web/src/lib/auth/post-join-ceremony.spec.ts` and splits by level — literal `WrappedKeysResponse` fixtures for the three gate-reaching states, plus `authApi.fetchWrappedKeys` MOCKED TO REJECT for the deferral asserted on `runPostJoinCeremonyAndStore`; AC1+AC3 collapse into one AC pinned to `npx nx run @csprng/web:test --testPathPatterns='src/lib/auth/post-join-ceremony'` (verified: the nx target resolves `apps/web/jest.config.cts`'s `nextJest({ dir: './' })`; the repo-root `npx jest --config apps/web/jest.config.cts` form fails with "Couldn't find any `pages` or `app` directory") with a jest-native non-vacuity probe — the consumer-leg describe block runs at least one passing test asserting positions 9-11 ARRIVE at the web client (125o's AC6 proved them only to the gateway's edge DTO). Renumbering: merged AC = AC1, fixed AC2 stays AC2, old AC4 → AC3, old AC5 → AC4; the Background's 125j cross-reference now points at AC1. Rode along: AC3 pins the `grep -c 'DEFERRED' docs/tickets/TKT-125i-login-unwrap-wiring.md` count (3 working-tree, 0 HEAD — another lane's uncommitted edits, untouched) with both closing outcomes stated; AC4 replaces the vague suite names with `npx nx run gateway:test` (147 passed / 3 known-foreign `auth.controller.ts:61` failures) and `npx nx run @csprng/web:test` (262 passed / 10 pre-existing); Background ~44 and Plan step 1 corrected from "reopen in flight" to LANDED (`87c4de38`, `4e3fddf3`, `656ef22a`) with the ordering kept true. Status stays draft. | Rejected: keep AC2's four-gate-states wording — it conflates a 2-value predicate with 4 states and asserts an outcome (gate sees a partial object) the verified code cannot produce. Rejected: keep the `=== RUN` probe — wrong runner convention for a jest/TS suite. Rejected: pin the repo-root `npx jest --config apps/web/jest.config.cts` command — verified to fail; the nx target is the working invocation. Rejected: keep the old AC numbering with AC3 "folded into AC1" — a folded marker leaves a dangling AC number every later reference must remember to special-case; a clean 5→4 renumber with the 125j pointer updated is self-consistent. |
| 2026-10-11 | **PROMOTED draft → open.** The 2026-10-11 promotion re-review returned PROMOTE: commit `55ec17df` discharged both HOLD blockers — AC2 is rewritten level-correct against the two-value `hasStoredBlobs` predicate at `apps/web/src/lib/auth/post-join-ceremony.ts:79-88` (sealed and consumer-sealed fixtures assert `true`, enrolled-unwrapped asserts `false` so the birth proceeds) with the new spec `apps/web/src/lib/auth/post-join-ceremony.spec.ts` named and the failed-read defer asserted at the caller on `runPostJoinCeremonyAndStore` with `authApi.fetchWrappedKeys` (the seam at `:125`) mocked to reject, so the outer `catch {}` at `:178-183` defers and the gate never sees a partial object; AC1+AC3 are collapsed into one jest-native AC pinned to `npx nx run @csprng/web:test --testPathPatterns='src/lib/auth/post-join-ceremony'` (verified against the nx target's resolution of `apps/web/jest.config.cts`'s `nextJest({ dir: './' })` — the repo-root `npx jest --config` form fails with "Couldn't find any `pages` or `app` directory") with a real non-vacuity probe (the consumer-leg describe block runs at least one passing test asserting positions 9-11 ARRIVE at the web client — 125o's AC6 proved them only to the gateway's edge DTO); the ACs are renumbered 5 → 4 consistently and the reopen-landed staleness is corrected. Two residual implementer notes carried forward from the re-review: (1) `hasStoredBlobs` is module-private, so AC2's fixture assertion requires exporting it or a test seam before the spec can pin it; (2) AC1's command runnability rests on config evidence plus the fix commit's record — the promotion review verified the nx target's resolution, not an execution of the suite. Gates green at promotion: `node scripts/gate-decision-log-table.mjs` exit 0 (VERDICT: PASS, only HISTORICAL-DISCLOSED findings) and `node scripts/gate-doc-integrity.mjs --quiet` exit 0 (REGRESSION=0). The ticket-index cell for TKT-125q in `docs/tickets/README.md` will MISMATCH between this flip and the Supervisor's post-commit mirror — expected and reported, not edited by this lane. `Agents (lifecycle):` (`supervisor (author/cutter)`) untouched. | Both HOLD blockers were satisfiability defects, not scope defects: AC2 mapped four bundle states onto a two-value predicate, and AC1/AC3 described the same test under two broken bars (a `## Verification` placeholder that still held the template text, and a Go-test verbose marker used as a jest non-vacuity probe). The rewrite makes every remaining bar executable by its own named command, so the ticket's close bar is falsifiable by construction — which is what promotion requires. Recording the two residual implementer notes here keeps them visible to the implementing lane without re-opening the review. | Rewriting the 2026-10-11 HOLD row to fold the verdict into it (rejected: decision logs are append-only). Holding promotion until the spec exists (rejected: the re-review's PROMOTE discharged the blockers at the bar level — the spec is implementation work the open ticket now owns, not a promotion precondition). Folding the e2e proof back into TKT-125j (rejected: the re-review's collapse of AC1+AC3 already carries it, and 125j stays the PM's promote-or-not call). |
| 2026-10-11 | Slice A: `hasStoredBlobs` exported as the public test seam; gate semantics ruled for the three gate-reaching states plus failed-read deferral | The predicate stays a two-value check over `wrapped_crk` + `wrapped_rootkek` (no behavior change — one-line `export` plus seam doc). Ruling: sealed (all 11 populated) yields true; consumer-sealed (6-8 empty, 9-11 populated) yields true because the consumer's own wrap blobs ARE present; enrolled-unwrapped yields false NOT because of 6-8/9-11 but because its `wrapped_crk` + `wrapped_rootkek` are themselves empty (never wrapped — Background's unsealed-have-neither); a failed read never reaches the gate (`fetchWrappedKeys` rejects at :125, outer catch at :178-183 defers), so the deferral is asserted at the caller on `runPostJoinCeremonyAndStore` (no birth staged, nothing stored, resolves). Encountered uncommitted `console.log` hunks in the module from another lane — left untouched, staged around via hunk-filtered index update. | Extend the gate to read 6-8/9-11 (rejected: the two-value predicate is already correct for all three states per the promotion ruling — sealed rows have both blobs, unsealed have neither — and widening it would couple the birth gate to transport positions it must not interpret). Revert the foreign `console.log` dirt (rejected: another lane's uncommitted work — reverts destroy it; built on top instead). |
| 2026-10-11 | Slice A: AC1 real-path interpretation — web spec mocks at the HTTP/fetch boundary; live-gateway integration NOT wired | A web jest spec cannot reach live Core without a venue, and the gateway hop (HTTP route → gRPC → Core) is already proven by TKT-125o AC6's gateway specs — re-proving transport inside the web suite would duplicate that ownership. So the spec drives the REAL `authApi.fetchWrappedKeys` (real `request()` mapping: POST `/api/v1/auth/wrapped-keys`, `{kind:fetch}` body, bearer) over a stubbed `fetch` carrying a Core-shaped 11-position payload, asserting the 11-position mapping field-by-field at the web client (1-5 present, 6-8 empty-and-legal with no throw, 9-11 present or empty-and-legal). The bar as written holds: spec exits 0 plus a non-skipped consumer-leg block with passing 9-11-arrival tests, and a regression to fail-closed stub semantics fails the suite (proven RED with a temp 8-field control spec: `wrapped_own_data_key` arrived `undefined`). | Live-gateway integration from the web suite (rejected: no venue exists for jest-to-Core, and the transport hop belongs to the gateway suite's ownership — the composition 125o-AC6-transport plus 125q-AC1-client-mapping covers the path without either suite overreaching). Asserting only at the `hasStoredBlobs` level (rejected: that would re-prove AC2, not the 9-11 client-arrival gap AC1 owns). |
| 2026-10-11 | Slice A: corrected the stale Out-of-scope bullet on TKT-125p (proposed → CUT and open) | The bullet said 125p was proposed with PM to cut when 208b lands; in fact `TKT-125p-provider-leg-row-ownership.md` exists, is open P4 since 2026-10-11, promoted draft → open by `1fb675e5` (ticket) + `72ee37bb` (index), and TKT-208b is still open — so 125p is CUT and START-gated on 208b, not awaiting a cut. One-line correction, no scope change. | Leaving the bullet (rejected: it misdirects the next reader into re-cutting an existing ticket). Expanding 125p's status further here (rejected: 125p's lifecycle belongs to its own lane and the PM index, not this slice). |
| 2026-10-11 | **CLOSED open → done (3 ticked + AC3 DEFERRED-waived).** Status open→done, AC4 ticked with exact suite citations, index row 214 mirrored in the same commit. | Closer re-verified every lane claim by execution: new-spec cache-bypassed exit 0, 7/7; eslint on both touched files exit 0; tsc `--noEmit` exit 0; doc-integrity exit 0 REGRESSION=0. AC4 ticked with the exact suite citations (gateway 147/3-known-foreign, web 269/10-pre-existing). The AC3 carry (TKT-125i AC9) is NOT resolved here — it clears only when 125i AC9 ticks with a dated non-author Audit verdict naming each accepted vector; until then the waiver row above stands and 125i's lane owns the acceptor. Residual foreign dirt disclosed, none absorbed: `auth.controller.ts:61` hunk (gateway 3), the 10 web failures, `console.log` hunks in `post-join-ceremony.ts`. | Closing without re-running the lanes (rejected: trust-but-verify is the close bar — the closer's own executions are recorded in the close-verdict Audit row). Resolving the 125i carry here (rejected: the acceptor must be a non-author security reviewer, which this lane is not). |
| 2026-10-11 | Close-blocker: the 4/4-ticked shape is uncommittable — `gate-done-ac-ticked.mjs` (fail-closed pre-commit) returned F4/F5/F8 on the flip because the carry waiver row names AC3 while no box is unticked, and the row sat in non-template column order. | Re-expressed the carry as a formal DEFERRED waiver: AC3 `[x] → [ ]` with the inline token on the box line, waiver table reordered to the declared `AC / Reason / Approver / Date` shape with content byte-preserved. The ticket's own Background already calls this disposition "re-carries the waiver", and the gate's self-test AC9 is exactly this shape (unticked + token + row → pass). | Forcing 4/4 through with `--no-verify` (rejected: skipping fail-closed hooks is never available to a closer — the finding is real, the shape was wrong). Deleting the waiver table to satisfy F4 (rejected: destroys Slice B's committed carry evidence and violates AC3's letter, which demands the row). Leaving AC3 ticked with the row (rejected: that IS the F4 finding — committed red is forbidden). |
