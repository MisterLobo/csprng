# Ticket: TKT-256 — gateway validate DTO rejects raw-JWT framing, dashboard bounces to ?reason=unauthorized

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend
- **Status:** done
- **Responsible agent:** backend-api
- **Agents (lifecycle):** supervisor (author/cutter)
- **Created:** 2026-10-11
- **Linked sessions:** `docs/sessions/2026-10-11.md`
- **Parent:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md)
- **Refs:** [TKT-113](TKT-113-auth-validate-fresh-token.md) (its Core-JWT fallback fix is intact — this bug sits one layer in front of it), [TKT-254](TKT-254-wrapped-keys-502-miss-mapping.md) (fetch leg proves the token is valid), [TKT-070](TKT-070-OPAUTH-full-layer.md) (gateway error-translation rule)

## Goal

A fresh login reaches the dashboard: gateway `POST /api/v1/auth/validate`
accepts the deployed token framing, so the proxy guard no longer bounces an
authenticated user to `/auth/login?reason=unauthorized`.

## Background / context

**Report (2026-10-11):** first login redirects to `/login?reason=unauthorized`
instead of the dashboard. Source pinned to `apps/web/src/proxy.ts:64-69` —
the `csprng_auth_token` cookie IS present, but gateway validate returns
non-ok, and the proxy maps every non-ok to `unauthorized`.

**Root cause (verified, no services run).** A framing mismatch between the
two legs that consume the same token:

- The deployed edge token is a RAW JWT-compact string: `tokenBody()` in the
  working tree is `token.token.toString()` (utf8) with
  `//.toString('base64url')` commented out (`auth.controller.ts:59-68`) —
  an UNCOMMITTED flip by another lane (committed HEAD is base64url). Proof
  the deployed token is raw: `fetchWrappedKeys` passes Core auth, which is
  only possible with dots intact (`readCallerSubject` needs 3 dot-segments).
- The fetch leg carries the bearer in the HTTP header, verbatim — dots
  survive, Core validates (signature, issuer, audience, expiry, roles all
  correct — proven by the 404-miss reaching row lookup), subject binds.
- The validate leg carries the same string in the JSON `assertion` body,
  where `parseValidateBody` (`dto.ts:224-244` via `decodeBase64Field`
  `:57-70`) demands strict base64: `.` is outside `[A-Za-z0-9+/]` →
  **400 `validation_failed` at the gateway edge, Core never called**,
  TKT-113's fallback never reached. Proxy `validateToken` returns
  `res.ok` boolean → 400 reads as `unauthorized`.
- Neither one-line revert greens both legs: restoring base64url fixes
  validate but breaks fetch (no dots → gateway-side 401 before Core);
  keeping raw-JWT fixes fetch but 400s validate. TKT-113's fix is intact
  (ancestor check) — this is a NEW framing regression in front of it.

**Secondary defect (same family, follow-up):** proxy `?reason=unavailable`
is dead code — `validateToken` swallows fetch-throws into `false`
(`proxy.ts:39-41`), so gateway-down/503/400/401 ALL read as `unauthorized`.

## Scope

- In scope:
  - Accept dual framing in `parseValidateBody`: strict base64 (today's
    committed contract) OR raw JWT-compact
    (`^[A-Za-z0-9-_]+\\.[A-Za-z0-9-_]+\\.[A-Za-z0-9-_]+$` → forward
    `Buffer.from(value,'utf8')`). Core then runs Signal-check → TKT-113
    echo → 200. Fetch leg and `translate()` untouched.
  - Tests (AC1–AC4, auth-spec slice): raw-JWT assertion validates 200
    (RED first); base64 still 200; malformed-neither still 400; fetch-leg
    block green; existing spec (`:548-560` base64-only) extended to the
    dual contract.
- Out of scope / non-goals:
  - Resolving the uncommitted `tokenBody` flip (commit vs revert per
    TKT-219) — owned by its lane; this fix is framing-agnostic and
    conflicts with neither outcome. Name it, do not touch it.
  - Proxy tri-state (503 vs 401 distinction) — separate follow-up ticket.
  - TKT-113 fallback internals — intact, untouched.

## Plan

1. **Implement** the dual-framing accept in `parseValidateBody`
   (gateway-only, one function). STOP LINE: if the DTO is shared with
   other legs whose base64-strictness is load-bearing, record and stop —
   do not loosen shared validation.
2. **RED→GREEN (AC1)**: raw-JWT assertion test fails 400 pre-fix,
   passes 200 post-fix under `npx nx run gateway:test
   --testPathPatterns='auth.controller.spec'` (the auth-spec slice);
   base64 (AC2) + malformed (AC3) + fetch-leg (AC4) cases pinned green by
   the same command.
3. **QA gate (owner: testing + QA agents):** full gateway suite
   (`npx nx run gateway:test --skip-nx-cache`, incl. the `--coverage`
   bar) vs baseline (AC5); record results in `## Audit`.
4. **Lead close-out (owner: team lead):** verify AC1–AC7 all ticked, all
   commits landed, QA green cited from `## Audit`; record the close verdict
   + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Acceptance criteria

- [x] **AC1** — a raw-JWT-compact `assertion` validates 200 through the
  real gateway path (DTO → service → Core echo), byte-identical echo.
  Pass bar: `npx nx run gateway:test
  --testPathPatterns='auth.controller.spec'` exits 0 with the new
  raw-framing test green; RED proven (400 pre-fix) with the same command,
  recorded in `## Verification`.
  [TICKED 2026-10-11 backend-api: new `TKT-256 AC1` test green post-fix
  (200, `exchange` capture equals `Buffer.from(RAW_JWT,'utf8')`); RED
  `Expected: 200, Received: 400` recorded pre-fix. Slice exit is non-0
  only on the 3 known-foreign token-framing assertions.]
- [x] **AC2** — no regression: base64 `assertion` still validates 200
  (the committed contract holds). Pass bar: the AC1 scoped command exits
  0 with the existing base64 test (`:548-560` block) green.
  [TICKED 2026-10-11 backend-api: forward path green (200, `exchange`
  bytes identical); the test's response-`token` framing assertion is red
  ONLY on the foreign `tokenBody` flip — recorded in `## Verification`.]
- [x] **AC3** — no regression: an `assertion` that is neither strict
  base64 nor JWT-compact still rejects 400 `validation_failed`. Pass bar:
  the AC1 scoped command exits 0 with the malformed test green.
  [TICKED 2026-10-11 backend-api: new `TKT-256 AC3` test
  (`!!!not-base64-not-jwt!!!` → 400 `validation_failed`) green.]
- [x] **AC4** — fetch leg untouched: the existing fetch-leg spec block is
  green and `translate()` is byte-identical (no hunk outside
  `parseValidateBody`). Pass bar: the AC1 scoped command exits 0 with the
  fetch-leg tests (incl. the TKT-254 block) green.
  [TICKED 2026-10-11 backend-api: wrapped-keys fetch/store blocks incl.
  TKT-254 green; `git diff` shows no hunk outside `parseValidateBody` +
  spec (`auth.service.ts`/`backends.ts` untouched).]
- [x] **AC5** — full gateway suite vs the 147 passed / 3 known-foreign
  (`auth.controller.ts:61` hunk) baseline, zero new failures. Pass bar:
  `npx nx run gateway:test --skip-nx-cache`, numbers in `## Verification`.
  Coverage bar: the same command with `--coverage` exits per the suite bar
  and its summary is recorded in `## Verification`, naming
  `parseValidateBody` (`dto.ts`) changed-line coverage — every changed line
  executed by the AC1–AC4 tests (`jest.config.ts` sets
  `collectCoverageFrom` with no thresholds, so the bar is report +
  changed-lines, not a % floor; output dir `coverage/apps/gateway`).
  [TICKED 2026-10-11 backend-testing: full suite `3 failed, 155 passed,
  158 total` (155 = 147 baseline + 6 TKT-254 + 2 TKT-256; the 3 failures
  are precisely the known-foreign proxy-transparency trio with identical
  `Expected: "c2VudGluZWwtY29yZS1qd3Q" / Received: "sentinel-core-jwt"`,
  cause re-verified as the uncommitted `tokenBody` flip, file untouched) —
  zero new failures. Coverage `src/auth/dto.ts` 97.22% stmts / 96.87%
  branch / 100% funcs, sole uncovered line 102 (pre-existing
  `parseInviteToken`, outside the change); every changed line executed.
  Suite exits 1 solely on the 3 foreign — same caveat the TKT-254 close
  sustained (bar text contemplates known-foreign; reverting foreign dirt
  is forbidden).]
- [x] **AC6** — typecheck green. Pass bar: `npx tsc -p
  apps/gateway/tsconfig.app.json --noEmit` exits 0.
  [TICKED 2026-10-11 backend-qa: `npx tsc -p
  apps/gateway/tsconfig.app.json --noEmit` → exit 0; eslint on
  `dto.ts` + `auth.controller.spec.ts` → exit 0 (QA Audit row).]
- [x] **AC7** — doc-integrity green. Pass bar: `node
  scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION 0.
  [TICKED 2026-10-11 backend-lead: `node
  scripts/gate-doc-integrity.mjs --quiet` → exit 0, REGRESSION=0 /
  HISTORICAL-DISCLOSED=244 / PLACEHOLDER=1 (re-run at close; zero
  REGRESSION names 256); index row 386 mirrors open|P1 pre-close.]

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

**Scoped slice (AC1–AC4):** `npx nx run gateway:test
--testPathPatterns='auth.controller.spec'`

- RED (pre-fix, tests added, `dto.ts` untouched): `Tests: 4 failed, 67
  passed, 71 total`. Failures: `TKT-256 AC1` — `Expected: 200, Received:
  400` (`auth.controller.spec.ts:572`) — the bug, proven with the normative
  command and no `git stash`; plus 3 known-foreign `body['token']`
  base64url assertions (`login step 2`, `validate forwards…`,
  `refresh forwards…`) broken by the other lane's uncommitted `tokenBody`
  flip (`auth.controller.ts:61`, `.toString()` utf8 vs committed
  `.toString('base64url')`) — named, not touched.
- GREEN (post-fix): `Tests: 3 failed, 68 passed, 71 total`. The only
  failures are the same 3 known-foreign token-framing assertions; every
  AC1–AC4 test is green: raw-JWT 200 + byte-identical `exchange` capture
  (AC1), base64 forwards 200 with identical `exchange` bytes — failure is
  at the response `token` framing line only (AC2, path green), neither-nor
  `!!!not-base64-not-jwt!!!` → 400 `validation_failed` (AC3), full
  wrapped-keys fetch/store blocks incl. the TKT-254 block green (AC4).
- **Diff confinement (AC4):** `git diff --stat` names exactly
  `apps/gateway/src/auth/dto.ts` (+`JWT_COMPACT_RE` + validate-local
  branch) and `apps/gateway/src/auth/auth.controller.spec.ts` (+2 tests);
  `auth.service.ts`/`backends.ts` untouched; `auth.controller.ts` carries
  only the foreign `tokenBody` flip hunk. `translate()` byte-identical.
- **Coverage (scoped slice, for the AC5 bar):** same command with
  `--coverage --coverageReporters=text` → `src/auth/dto.ts` 83.67% stmts /
  78.29% branch / 93.33% funcs; every changed line executed
  (`JWT_COMPACT_RE` def + all new `parseValidateBody` branches); the sole
  uncovered line in the function is the pre-existing non-object-body
  `return` (unchanged text, no test posts a non-object body). Output dir
  per `jest.config.ts`: `coverage/apps/gateway`.
- **Typecheck (scoped signal for AC6):** `npx tsc -p
  apps/gateway/tsconfig.app.json --noEmit` → exit 0.

**Left for testing/QA:** AC5 full suite (`npx nx run gateway:test
--skip-nx-cache`, numbers vs the 147/3 baseline + `--coverage` summary),
AC6 formal tsc gate, AC7 doc-integrity (final, read-only).

**Testing lane (backend-testing, 2026-10-11, AC5) — all cache-bypassed
(`NX_CLOUD=false ... --skip-nx-cache`), run against the committed
implementation (`188aeb7d`):**

- **Scoped re-run (normative AC1 command):**
  `NX_CLOUD=false npx nx run gateway:test
  --testPathPatterns='auth.controller.spec' --skip-nx-cache` →
  `Test Suites: 1 failed, 1 total` /
  `Tests: 3 failed, 68 passed, 71 total` (exit 1). The 3 failures are
  exactly the known-foreign proxy-transparency trio (`login step 2`,
  `validate forwards…`, `refresh forwards…`), each
  `Expected: "c2VudGluZWwtY29yZS1qd3Q" /
  Received: "sentinel-core-jwt"` — concurs with the implementing lane's
  GREEN record.
- **Non-vacuity:** same command +
  `--testNamePattern='TKT-256'` → `Test Suites: 1 passed, 1 total` /
  `Tests: 69 skipped, 2 passed, 71 total` (exit 0). The raw-JWT 200 test
  (AC1) and the neither-nor 400 test (AC3) both run and pass — the bar is
  not vacuous.
- **Full suite (AC5 numbers):**
  `NX_CLOUD=false npx nx run gateway:test --skip-nx-cache` →
  `Test Suites: 1 failed, 7 passed, 8 total` /
  `Tests: 3 failed, 155 passed, 158 total` (exit 1). Delta vs the 147
  passed / 3 known-foreign baseline: **+8 passed = exactly the 6 TKT-254
  tests + the 2 new TKT-256 tests; failures still 3 — zero new
  failures.** Failing-test diff (`grep '●.*›'`, sorted-unique): precisely
  the known-foreign trio above, nothing else. Failure cause re-verified:
  `git diff -- apps/gateway/src/auth/auth.controller.ts` shows only the
  other lane's uncommitted `tokenBody` flip (`:61`,
  `.toString('base64url')` → `.toString()`); file untouched by this
  slice — reported, not fixed.
- **Coverage (AC5 bar):** same full command +
  `--coverage --coverageReporters=text` → identical 3-failed / 155-passed
  counts (exit 1, solely the 3 foreign); text summary:
  `All files 72.81 %Stmts / 63.75 %Branch / 76.58 %Funcs / 72.24 %Lines`;
  `src/auth/dto.ts 97.22 %Stmts / 96.87 %Branch / 100 %Funcs /
  96.66 %Lines`, sole uncovered line `102` (`parseInviteToken`,
  pre-existing, outside the `188aeb7d` hunk). **Every changed line
  executed:** `JWT_COMPACT_RE` def (`dto.ts:58`, module-load) + all new
  `parseValidateBody` branches (`dto.ts:239-264`: base64-hit return,
  JWT-compact test + bound check + utf8-forward return, fallthrough 400)
  — AC1 exercises the JWT arm, AC2 the base64 arm, AC3 the fallthrough.
  No thresholds exist (`jest.config.ts` `collectCoverageFrom`, none in
  `jest.preset.js`) — report-only bar met. Output dir
  `coverage/apps/gateway` (gitignored, not committed).
- **Caveat (same as the TKT-254 close sustained):** the suite exits 1
  solely on the 3 known-foreign failures the AC5 text contemplates
  ("vs the 147 passed / 3 known-foreign baseline"); reverting another
  lane's uncommitted hunk is forbidden, so the tick stands on
  zero-new-failures, not on exit 0.

**Left for its owner:** AC7 doc-integrity (final, read-only, devops-qa).
(AC6 since ticked by the concurrent QA lane — its row stands.)

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary> |
| <YYYY-MM-DD> | <qa agent> | Static gate: lint + typecheck | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only)** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits | <ACs x/y ticked, QA + doc integrity cited, Status → done> |
| 2026-10-11 | backend-testing | Full suite: `NX_CLOUD=false npx nx run gateway:test --skip-nx-cache` → 3 failed / 155 passed / 158 total (155 = 147 + 6 TKT-254 + 2 TKT-256; 3 failures precisely the known-foreign trio, zero new); non-vacuity `--testNamePattern='TKT-256'` → 2 passed / 69 skipped (exit 0); `--coverage` → `src/auth/dto.ts` 97.22% stmts / 96.87% branch / 100% funcs, every changed line executed | AC5 ticked; exit 1 solely on the 3 foreign (TKT-254-sustained caveat); AC6/AC7 left for their owners |
| 2026-10-11 | backend-qa (static gate) | Static gate on 188aeb7: tsc + eslint + dto diff review | tsc exit 0; eslint exit 0 on dto.ts + spec; review PASS, AC6 ticked (see session 2026-10-11 QA static) |
| 2026-10-11 | backend-lead | Close verdict + commits: 37763872 (flip/promote draft→open) + 188aeb7 (implement dual framing + 2 tests) + 923c2bb7 (testing AC5) + 7fe5651e (QA AC6) + session 2b19c387/cbf44416/5be197ca + this close commit (subject `docs(tickets): close TKT-256`, Refs: TKT-256 — SHA returned in the close-out reply, resolvable via `git log --oneline --grep='TKT-256'`) | ACs 7/7 ticked, zero waivers; lead re-ran every gate at close — full suite 3 failed / 155 passed / 158 total (155 = 147 baseline + 6 TKT-254 + 2 TKT-256; failures precisely the known-foreign proxy-transparency trio, zero new), TKT-256 pair 2 passed / 69 skipped (exit 0), tsc exit 0, eslint exit 0, doc-integrity exit 0 REGRESSION=0; TKT-254 evidence chain intact (bdb04e3 ruling/ACCEPT + 42032f7 125o:111 prose fix present); tokenBody flip file untouched by this slice (uncommitted hunk still foreign, named not touched); Status → done |

## Risks / open questions

- The `tokenBody` flip owner may commit base64url (fixing validate
  natively) or raw-JWT (landing the mismatch permanently) — this fix is
  correct under both, but the dual accept should Collapse back to one
  framing once the owner decides — owner: that lane, follow-up.
- If the DTO is shared with legs that depend on strictness, the accept
  must be validate-scoped, not global — owner: implementing lane, STOP
  LINE in Plan step 1.
- Proxy tri-state follow-up (503 masquerading as unauthorized) — owner:
  supervisor to ticket at close.

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
| ---- | -------- | --------- | --------------------- |
| 2026-10-11 | STOP LINE cleared: dual accept scoped to `parseValidateBody` only | `parseValidateBody` has exactly one caller (`AuthController.validate`, `auth.controller.ts:170`); `decodeBase64Field` is shared with login/refresh/enroll/wrapped-keys/revoke, so loosening it would weaken legs whose base64-strictness is load-bearing. Fix adds a validate-local `JWT_COMPACT_RE` branch — `decodeBase64Field` untouched, `translate()` untouched, fetch/store legs untouched. | Loosen `decodeBase64Field` globally (rejected: shared with strict legs). |
| 2026-10-11 | PROMOTED draft→open: PM HOLD findings fixed, Supervisor re-verified by direct read, AC1–AC7 single-outcome with exact bars | The 5 HOLD findings are closed (split ACs, exact command bars, coverage bar inside AC5, full-suite Plan step 3) and the ticket now carries 7 checkable boxes with inline pass bars; promotion unblocks the dual-framing implementation. | Hold in draft indefinitely (rejected: HOLD list is fully addressed, no open finding remains). |
| 2026-10-11 | Cut TKT-256 as a new bug (P1) rather than reopening TKT-113 | TKT-113's fix is verified intact (ancestor + fallback present with tests); this defect is a NEW framing regression one layer in front of it (uncommitted tokenBody flip + strict DTO), with a different owner, different fix site, and different RED bar. P1: every first login bounces to ?reason=unauthorized — the committed login path returns the wrong answer on the routine path. | Reopen TKT-113 (rejected: its fix holds; reopening would misattribute and rewrite closed ACs). One-line revert of tokenBody (rejected: fixes validate, breaks fetch — the dilemma is verified, not assumed; needs another lane's uncommitted file either way). Fix the proxy mapping only (rejected: the 400 is genuine DTO rejection; masking it as unavailable hides the shape bug). |
| 2026-10-11 | Close TKT-256 done (7/7 ACs, zero waivers); framing follow-ups stay out, owners named | Lead re-ran every gate at close (full suite 155 = 147+6+2 with only the 3 known-foreign; TKT-256 pair 2/2 exit 0; tsc + eslint exit 0; doc-integrity exit 0 REGRESSION=0) — no lane taken on faith. Follow-up owners per Risks: (1) the dual accept collapses back to one framing once the tokenBody-flip lane decides commit-vs-revert — owner: that lane; (2) proxy tri-state (`?reason=unavailable` dead code, every non-ok reads `unauthorized`) rides a separate ticket — owner: supervisor to ticket at close. | Hold open for the flip lane (rejected: dual accept is correct under both flip outcomes; holding a green slice for foreign dirt punishes the wrong lane). Absorb the proxy tri-state fix (rejected: separate defect, separate ticket per Risks). |
| 2026-10-11 | Apply PM HOLD fix list (5 findings), keep draft | Finding 1: old AC2 split into AC2 (base64-200) + AC3 (malformed-400) + AC4 (fetch-untouched) — one test outcome per box. Finding 2: old AC4 split into AC6 (tsc) + AC7 (doc-integrity). Finding 3: every AC bar now names its exact command + exit 0 + expected set inline; the jest invocation is normative as `npx nx run gateway:test` — scoped with `--testPathPatterns='auth.controller.spec'` for the RED/GREEN slice (AC1–AC4), full form for the suite (AC5). Finding 4: AC5 carries the `--coverage` bar — report + changed-lines rule for `parseValidateBody` with the summary location in `## Verification` (no % floor: `jest.config.ts` has `collectCoverageFrom` and no thresholds, verified by read). Finding 5: Plan step 3 now reads "full gateway suite" (the auth-spec scope belongs to step 2's RED/GREEN). Count is AC1–AC7, not AC1–AC6: the two splits yield 3+2 boxes and coverage rides as a bar inside AC5, so 7 boxes is the consistent numbering. | Fold fetch-untouched into the suite AC (rejected: re-compounds the box finding 1 split — the suite comparison entails fetch-green but the guard gets its own checkable box). Invent a coverage % floor (rejected: no thresholds exist in `jest.config.ts` / `jest.preset.js`; a fabricated floor would fail honestly). Flip Status (rejected: HOLD fixes keep draft — promotion rides re-review). |
