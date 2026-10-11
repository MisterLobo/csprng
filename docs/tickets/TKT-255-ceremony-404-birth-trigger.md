# Ticket: TKT-255 — post-join ceremony treats fetch 404 as defer, birth never runs

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend
- **Status:** done
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-11
- **Linked sessions:** `docs/sessions/2026-10-11.md`
- **Parent:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md)
- **Refs:** [TKT-254](TKT-254-wrapped-keys-502-miss-mapping.md) (made the miss an honest 404; this is its named ceremony follow-up), [TKT-125q](TKT-125q-consumer-login-ceremony-e2e.md) (proved delivery; defer-behavior evidence stands), [TKT-125k](TKT-125k-server-wrapped-key-store.md) (store leg is UPDATE-only + subject-bound — the safety net)

## Goal

A first-login fetch that answers 404 `keys_not_found` proceeds to the birth:
the ceremony seals and stores the bundle exactly once, instead of deferring
forever on a row Core affirmatively reported as unsealed.

## Background / context

**Report (2026-10-11):** 404 on `POST /wrapped-keys` stops
post-join-ceremony. Correct observation — and TKT-254 changed nothing about
it (a 502 behaved identically: throw → defer). The 404 ruling only made the
status honest; the honesty exposed the logic gap.

**Mechanism (verified in-tree).** `runPostJoinCeremonyAndStore`
(`apps/web/src/lib/auth/post-join-ceremony.ts:130-131`): the fetch `await`
throws on ANY non-2xx, so the birth at `:133-148` is reachable only when the
fetch SUCCEEDS. But a first-login row is unsealed by definition, and an
unsealed row always misses (Core completeness gate → 404 now, 502 before).
The comment at `:128-129` ("a failed read is an UNKNOWN state — defer rather
than birth into it") was true for every failure before TKT-254; after it, a
404 is Core affirmatively saying "no bundle", which is the birth trigger, not
an unknown. Net effect: the birth path is currently unreachable on the
routine first-login path — every fresh user defers forever (reload loses the
staged export key, so nothing self-heals).

**Authorized, not invented.** The TKT-254 architect ruling pre-authorized
exactly this: "any future 'treat 404 as absent→birth' ceremony refinement is
a named follow-up for the ceremony lane (TKT-125i/125l territory),
explicitly not this slice." This ticket is that follow-up.

**Safety case (why birth-on-404 cannot clobber).** Only the 404
(`keys_not_found`) means absence — 502/503/401 stay defer (unknown), so a
down-or-denying backend never triggers a birth. If the row genuinely does
not exist (rather than unsealed), the birth still seals client-side but the
store leg denies safely: UPDATE-only writer plus `user_id == subject`
binding ([TKT-125k](TKT-125k-server-wrapped-key-store.md)) — nothing is
overwritten that the caller does not own. The `hasStoredBlobs` re-birth
orphan hazard does not apply: birth runs only when Core reported no bundle.

## Scope

- In scope:
  - Catch the fetch 404 (`JourneyApiError` with 404 status /
    `keys_not_found` code — verify the exact shape in `api.ts` first) and
    proceed to birth; every other fetch failure defers exactly as today.
  - Tests: 404 → birth runs + store called; generic reject → still defers
    (existing test); 502/503/401-shaped rejects → still defer (negative).
- Out of scope / non-goals:
  - Store-leg retry/ambiguous-write contract ([TKT-254](TKT-254-wrapped-keys-502-miss-mapping.md) follow-up) — untouched.
  - Changing what 404 means server-side — the ruling stands as is.
  - The `console.log` credential-hygiene aside in the ceremony module —
    note it, do not absorb it.

## Plan

1. **Confirm the 404 error shape** the web client sees (`api.ts`
   `request()` non-2xx mapping → `JourneyApiError` fields for a gateway
   404 envelope). STOP LINE: if 404 is indistinguishable from other
   failures client-side, record and stop — do not guess by status text.
2. **Implement**: narrow catch around the `:130` fetch — 404/`keys_not_found`
   proceeds (treat as empty, birth runs); all else rethrows to the existing
   defer. Minimal diff, comment updated (`:128-129` UNKNOWN-state wording
   corrected to the absence/unknown split).
3. **Tests** in `apps/web/src/lib/auth/post-join-ceremony.spec.ts` per ACs.
4. **QA gate (owner: testing + QA agents):** web spec + full web suite vs
   the 269/10 baseline; record results in `## Audit`.
5. **Lead close-out (owner: team lead):** verify 100% ACs ticked, all
   commits landed, QA green cited from `## Audit`; record the close verdict
   + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Acceptance criteria

- [x] **AC1** — fetch 404 proceeds to birth: `authApi.fetchWrappedKeys`
   mocked to reject with the 404 `keys_not_found`-shaped `JourneyApiError`
   → the ceremony runs (crypto backend seals) and `storeWrappedKeys` is
   called once with the sealed handoff. Pass bar: the new 404 test exits 0
   under `npx nx run @csprng/web:test
   --testPathPatterns='src/lib/auth/post-join-ceremony'` (repo root).
- [x] **AC2** — generic fetch failure still defers: the existing
   mocked-reject test keeps passing unchanged (birth does not run, nothing
   stored, resolves `undefined`). Pass bar: same command, existing test
   green.
- [x] **AC3** — only 404 triggers birth: 502/503/401-shaped rejections
   still defer (no birth, no store). Pass bar: new negative tests green
   under the same command.
- [x] **AC4** — gates green: full `npx nx run @csprng/web:test` vs the
    269 passed / 10 pre-existing baseline, and `node
    scripts/gate-doc-integrity.mjs --quiet` exit 0. Met (lead close-out
    2026-10-11): lead re-ran the full suite cache-bypassed → exit 1 with
    273 passed / 10 failed = baseline + exactly the 4 new tests, zero new
    (4 failing suites are the known-foreign set, none in
    `post-join-ceremony*`); `gate-doc-integrity.mjs --quiet` → exit 0,
    REGRESSION=0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

### frontend-dev (implementing lane, 2026-10-11)

- Shape confirmation (Plan step 1): `apps/web/src/lib/auth/api.ts`
  `request()` (:251-271) throws `JourneyApiError(code, message,
  res.status)` on non-2xx with the envelope `code` verbatim → gateway 404
  `keys_not_found` arrives as
  `JourneyApiError{status:404, code:'keys_not_found'}`. Distinguishable —
  STOP LINE not triggered.
- `npx nx run @csprng/web:test
  --testPathPatterns='src/lib/auth/post-join-ceremony'` → exit 0, 11/11
  pass (7 pre-existing incl. the AC2 generic-reject test unchanged + 4 new:
  AC1 404→birth+store-once, AC3 502/503/401→defer).
- RED proof (fail-before, no stash): temp worktree at `fde813e7`
  (pre-implementation) with the new spec overlaid → AC1 test FAILS, 10/11
  pass (AC3 negatives + existing tests pass under both, as designed —
  they pin deferral). Worktree removed after.
- Slice lint: `npx eslint` on `post-join-ceremony.ts` +
  `post-join-ceremony.spec.ts` → 0 errors, 0 warnings. Full-project
  `@csprng/web:lint` stays red on foreign files only (generated
  `apps/web/pkg/*`, `public/pkg/*`, other lanes' specs) — not this slice.
- AC4 (full suite + doc-integrity) NOT run — owned by testing/QA.

### frontend-testing (testing lane, 2026-10-11)

- Targeted (pinned AC1 command, cache-bypassed):
  `NX_CLOUD=false npx nx run @csprng/web:test
  --testPathPatterns='src/lib/auth/post-join-ceremony' --skip-nx-cache`
  → exit 0, 1 suite, **11/11 pass** (7 pre-existing incl. the AC2
  generic-reject test unchanged + 4 new: AC1 404→birth+store-once at
  `post-join-ceremony.spec.ts:300`, AC3 502/503/401→defer via
  `it.each(NON_404_CASES)` at `:346`).
- Non-vacuous: jest reports `11 passed, 11 total` with zero skipped;
  spec grep for `.skip(`/`xit(`/`xdescribe(`/`.todo(`/`.only` → 0 matches;
  the AC1 test asserts `runPostEnrollmentCeremony` called ×1 +
  `storeWrappedKeys` called ×1 with the pinned `base64(32×0x09)` salt
  literal, and each AC3 case asserts no backend/ceremony/store call.
- Full: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache`
  → exit 1 with `Test Suites: 4 failed, 20 passed, 24 total` /
  `Tests: 10 failed, 273 passed, 283 total`. Delta vs the 269 passed /
  10 pre-existing baseline: **+4 passed = exactly the 4 new TKT-255
  tests; failures still 10, zero new.** The 10 sit in foreign files only
  (`crk/unwrap.spec.ts` 4, `crk/ceremony.spec.ts` 3,
  `crk/login-unwrap-wiring.spec.ts` 1 — `{kind:'fetch'}` body predates
  this slice — `auth/search-pipeline/hf-intent-parser.spec.ts` 2);
  nothing in `post-join-ceremony*`. Reported, not fixed.
- Working-tree note: `post-join-ceremony.ts` carries another lane's
  uncommitted `console.log` dirt (`:127`, `:160`, `:190` — diffed vs
  HEAD, file untouched, not staged). The console noise in the targeted
  run's output comes from that dirt, not this slice.
- Open for their owners: AC4 tick (lead close-out after all gates),
  `node scripts/gate-doc-integrity.mjs --quiet` (devops-qa, FINAL).

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: lint + typecheck | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only)** | <exit 0; REGRESSION 0> |
| 2026-10-11 | frontend-qa | Static gate: eslint + tsc + impl-diff review (commit `9382d1e6`) | PASS — `./node_modules/.bin/eslint` on `post-join-ceremony.ts` + `post-join-ceremony.spec.ts` exit 0; `./node_modules/.bin/tsc --noEmit -p apps/web/tsconfig.json` exit 0; full `npx nx run @csprng/web:lint` red on 8 foreign-only files (generated `pkg/*`, `public/pkg/*`, `wasm-parser.integration.spec`, `login-unwrap-wiring.spec`, `wasm-crypto.vectors.spec` — 25 errors/17 warnings, zero naming `post-join-ceremony*`), left unfixed; review: `isKeysNotFound` narrow (`instanceof JourneyApiError` + status 404 OR code `keys_not_found`, matching `api.ts:251-271` envelope mapping), 502/503/401 rethrow to defer, absence/unknown comment accurate, `hasStoredBlobs` + store path untouched, AC1 test pins `{status:404, code:'keys_not_found'}` + store-once with pinned salt literal, AC3 negatives status- and code-distinct; commit carries zero `console.log` (3 worktree `console.log` hunks are another lane's foreign dirt, untouched). No AC boxes ticked by this lane; AC4 full-suite + doc-integrity owed to testing/devops-qa. |
| 2026-10-11 | frontend-dev (team lead) | Close verdict + commits `fde813e7` `9382d1e6` `c5675ff2` `29d25989` `195e97f3` `11ea6694` `27d264c` + close commit | DONE — ACs 4/4 ticked, zero waivers. Implement: RED 10/11-fail pre-impl / GREEN 11/11, lead re-ran targeted cache-bypassed 11/11 exit 0. Testing: full 273/10 = baseline 269/10 + exactly the 4 new, zero new (foreign set only); lead re-ran full cache-bypassed and concurs. QA: eslint touched-files exit 0, tsc exit 0, full lint reds foreign-only zero hits on touched files (lead re-ran both, exit 0). Doc-integrity exit 0 REGRESSION=0, index row 385 mirrored done. HOLD row spent — `11ea6694` landed, SHA recorded by `27d264c`; row stands as history. Status → done. |
| 2026-10-11 | frontend-testing | QA gate: `npx nx run @csprng/web:test --skip-nx-cache` (plus targeted ceremony spec) | Targeted 11/11 exit 0 (non-vacuous, 0 skipped); full 273 passed / 10 failed = baseline 269/10 + exactly the 4 new tests, 0 new failures (10 foreign, reported not fixed). AC4 NOT ticked — close-out owns the tick after all gates. |
| 2026-10-11 | frontend-qa | HOLD — commit withheld: index entanglement | QA slice green (see frontend-qa Audit row above) but `git status` shows both this file and `docs/sessions/2026-10-11.md` fully staged (`M `) by a concurrent lane — the staged set sweeps my hunks (QA Audit row + session section) together with the testing lane's (Verification block + Audit row + session section). Committing would absorb another lane's scope; unstaging would disturb theirs — so per the interleaved-hunks rule: no commit, no revert. Handed to Supervisor: my hunks are the frontend-qa Audit row in this table and the `09:24:50 — TKT-255 QA (static)` session section; theirs are the adjacent frontend-testing hunks. Either lane may re-stage by hunk (`git add -p` / filtered `git apply --cached`) once coordinated. |

## Risks / open questions

- If the web 404 shape is not cleanly distinguishable (envelope code
  lost in `request()` mapping), the birth trigger cannot be safely scoped
  — owner: implementing lane, STOP LINE in Plan step 1.
- A concurrent sealed-between-read-and-birth race (another surface seals
  after our 404) re-births over a live wrap — pre-existing window, same as
  the old empty-200 path would have had; the store leg denies only
  missing rows, not races. Named, not solved here — owner: ceremony lane
  follow-up.
- The staged-export-key-lost-on-reload strand remains for all non-404
  failures by design (defer) — unchanged by this ticket.

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
| ---- | -------- | --------- | --------------------- |
| 2026-10-11 | Cut TKT-255 as the ceremony 404 follow-up (P1) rather than reopening 254 or 125q | TKT-254 owned the edge mapping (closed, 5/5 — rewriting it is forbidden) and its ruling explicitly deferred ceremony handling to this lane; 125q is done with defer-behavior evidence that stands for non-404 failures. P1: the routine first-login birth path is unreachable — onboarding seals nothing, with no self-heal after reload — a live-path correctness defect with no security/money consequence. | Reopen 254 (rejected: closed; different layer, different owner). Fold into 125q (rejected: done; its ACs cover deferral, this inverts one case of it). Treat every fetch failure as birth (rejected: 502/503/401 are genuinely unknown — birthing into an unreachable backend risks the exact overwrite hazard; only the affirmative 404 scopes safely). |
| 2026-10-11 | PROMOTED draft→open: PM review PROMOTE zero findings | PM promotion review returned PROMOTE with zero findings — scope, ACs, and safety case verified against the TKT-254 ruling and TKT-125q defer-behavior evidence; ticket is actionable for the implementing lane. | Hold in draft (rejected: review complete, no findings to address). |
| 2026-10-11 | Close as done: HOLD-row disposition + follow-ups | The QA HOLD row recorded a genuinely withheld commit during index entanglement, but the held commit `11ea6694` has since landed and `27d264c` recorded its SHA in the session — the HOLD is spent, so close proceeds; the row itself stands undeleted as the audit trail of the episode. Follow-ups stay in Risks for the ceremony lane (seal-between-read-and-birth race, reload-loss strand) — neither blocks this slice. | Delete the HOLD row as "resolved" (rejected: audit rows are append-only history). Hold the close further (rejected: every gate green, no open blocker). |
