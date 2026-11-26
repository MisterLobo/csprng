<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Fix booking envelope transport from web to Core writer

- **Type:** bugfix
- **Priority:** P2
- **Tags:** frontend, booking, security
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** project-manager (author/cutter only); frontend-lead (pre-flight technical, from the `frontend` tag); frontend-qa (pre-flight lifecycle, from the roster); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-26
- **Linked sessions:** `docs/sessions/2026-11-26.md`

## Goal

A consumer booking created from `/booking` carries its crypto envelope all the way to the durable `bookings` row: the Gateway accepts the flat envelope fields the web actually posts, maps them into the nested gRPC `bookingEnvelope`, and Core's existing validation/writer persists them. No new port, schema, ceremony or client encoder.

## Requirements

- **R1 — Fix the real contract, not the test.** The Gateway must consume the flat camelCase envelope key set declared by `apps/web/src/lib/booking/api.ts` (`alg`, `version`, `bookingId`, `ciphertextEphemeralB64`, `ciphertextEphemeralNonceB64`, `ciphertextLtB64`, `ciphertextLtNonceB64`, `dhSaltB64`, `ephemeralConsumerPubkeyB64`, `ephemeralConsumerWrappedPrivkeyB64`, `ephemeralConsumerWrappedPrivkeyNonceB64`), in addition to the existing nested `bookingEnvelope` form. Supersedes: none
- **R2 — No fabrication and no partial envelope.** If no envelope field is present, forward `undefined` (Phase-0). If any is present, forward exactly the declared keys; never invent, rename, decode or re-encode bytes. Core's closed-set validation remains the authority and refuses malformed shapes. Supersedes: none
- **R3 — Backward compatible.** The existing nested `bookingEnvelope` path and all existing Gateway controller tests keep working. Supersedes: none
- **R4 — No schema/ceremony change.** No migration, model, proto field, key generation or client encoder change; the DB writer from TKT-051m is reused unchanged. Supersedes: none
- **R5 — End-to-end evidence down to the DB writer.** A named Gateway test asserts the exact flat web body produces a nested gRPC message with all eleven keys; the existing Core `TestBookingCryptoEnvelopeRoundTrip` is executed as a read-only close bar proving the durable writer still persists and reads the envelope. No Core code change. Supersedes: none
- **R6 — Scope boundary supersession.** TKT-155 parent's "no backend scope" is narrowed for this child only: the Gateway mapping is in scope because it is the client-transport boundary, not an engine/API feature. Supersedes: TKT-155 parent Scope ("Any backend scope: APIs, migrations, Temporal workflows …"), via the user's 2026-11-26 ruling "155 client-side down to the db writer".

## Background / context

Parent: [TKT-155](TKT-155-client-surface.md) — client surface for the scheduling engine. This is `TKT-155f`; `155e` is named in the parent as a possible mockups ticket.

Already built and green: `create-booking.ts` produces the sealed handoff (TKT-125m); the booking page supplies CRK material and fetches the provider pubkey (TKT-125v); TKT-051m persists a validated envelope into the eight crypto columns plus `envelope_booking_id`; TKT-051q projects it back. The missing link is the transport:

- Web `CreateBookingRequest` is `BookingCreateFields & BookingEnvelopeFields`, whose envelope keys are **flat camelCase** at the top level ([`api.ts:85-123`](../../apps/web/src/lib/booking/api.ts#L85)); `create-booking.ts:202-222` builds exactly that body.
- Gateway `createBooking` builds `createReq.bookingEnvelope = body.bookingEnvelope` ([`booking.controller.ts:232-238`](../../apps/gateway/src/booking/booking.controller.ts#L232)) — a nested key the web never sends.
- The Gateway spec sends the nested shape ([`booking.controller.spec.ts:291-301`](../../apps/gateway/src/booking/booking.controller.spec.ts#L291)), so its green test does not exercise the real web request.
- Consequence: Core receives no envelope and `insertBookingQuery` writes NULL crypto columns ([`bun_store.go:283-291`](../../apps/core/internal/booking/bun_store.go#L283)) — the observed "booking row is missing crypto bundle".

## Scope

- In scope: the Gateway create handler's envelope extraction (exact eleven-key flat mapping + nested fallback), one named Gateway controller test for the flat web body, ticket evidence.
- Out of scope: client ceremony/encoder (`create-booking.ts`, `booking-leg.ts`), CRK store, provider key provisioning, proto/Go changes, migrations, Core validation/writer, read projection, Temporal workflows.

### Interface boundaries consumed

- `apps/web/src/lib/booking/api.ts` envelope key set — **owned by the web/client lane;** this ticket consumes it as read-only contract, does not edit it.
- `apps/gateway/src/booking/booking.controller.ts` — **owned by the Gateway client-transport lane;** this ticket modifies only the envelope extraction in `createBooking`.
- Core `booking.ValidateEnvelope` + `insertBookingQuery` — **owned by TKT-051m (`done`);** reused unchanged; no Core edit.
- `BookingJourneyServiceClient.createBooking` generated TS stub — **owned by proto lane;** consumed unchanged.

## Reproduction

**Steps to reproduce**
1. On HEAD `c55848ab5`, create a booking from `/booking` with a sealed handoff — the client posts the flat body built at [`create-booking.ts:202-222`](../../apps/web/src/lib/booking/create-booking.ts#L202).
2. The Gateway `createBooking` handler reads only `body.bookingEnvelope` ([`booking.controller.ts:232-238`](../../apps/gateway/src/booking/booking.controller.ts#L232)); the flat keys are never mapped.
3. Inspect the resulting booking row's crypto columns.

**Expected:** Core persists the validated envelope into the eight crypto columns plus `envelope_booking_id` ([`bun_store.go:283-291`](../../apps/core/internal/booking/bun_store.go#L283)).

**Actual:** NULL crypto columns — the reported "booking row is missing crypto bundle".

**Reproduces on:** HEAD `c55848ab5`, native dev, flat web body.

**The fix** — add `flatBookingEnvelope` in `apps/gateway/src/booking/booking.controller.ts` at the `createBooking` extraction site (`:232-238`), with two named cases in `apps/gateway/src/booking/booking.controller.spec.ts` at `:285-301`.

## Implementation details

- Add `flatBookingEnvelope(body: Record<string, unknown>): BookingEnvelope | undefined` in `apps/gateway/src/booking/booking.controller.ts`:
  - Build the eleven keys from the raw body with the exact camelCase names in R1; a key is present only when `typeof value === 'string'` and value is non-empty (except `version`, a number 1 — preserve the declared wire type).
  - If **no** key is present, return `undefined`.
  - If any string key is present, return an object containing **only** the present declared keys; unknown keys are ignored, never forwarded. No base64 decode, no re-encode, no defaults.
  - `createBooking` reads from `const bodyFields = body as unknown as Record<string, unknown>` — a distinct cast from the existing `Record<string, string | undefined>` at `booking.controller.ts:172` because `version` is numeric. Call `flatBookingEnvelope(bodyFields)`.
  - `createBooking` uses `flatBookingEnvelope(bodyFields) ?? body.bookingEnvelope` — **flat wins on a mixed body** (a flat mapper returning `undefined` falls through to nested); nested is the fallback when no flat key is present. The two shapes are never merged (R3). A named mixed-body test asserts flat wins.
- Keep the existing snake_case/camelCase fallback for `provider_id` / slot fields untouched.
- Two named tests in `booking.controller.spec.ts`: `Bookings create forwards flat web envelope to gRPC` — posts the exact body shape from `create-booking.ts:202-222` and asserts the captured `createReq.bookingEnvelope` deep-equals the expected eleven-key object; and `Bookings create forwards no envelope as undefined` — asserting an envelope-free body forwards `undefined`. Both sit alongside the existing nested-envelope case, which stays unchanged.

## Plan

1. Cut this ticket and run the two-lane draft pre-flight (`frontend-lead` from tag, `frontend-qa` from roster); flip `draft → open` with the README mirror in the same ACCEPT commit.
2. Implement the Gateway extraction and named tests (owner: frontend-dev); commit with `Refs: TKT-155f`.
3. QA gate: named jest suites with coverage, `tsc`/`eslint`, team-lead code review (`A` floor) recorded in `## Audit`.
4. Lead close-out: tick all ACs, cite commits and QA, flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-26 | Fix the Gateway rather than change the web request shape | The web's flat key set is pinned by an exact-key call-site suite (`api.ts:101,129`) and the ceremony module; changing it would ripple into client crypto tests. The Gateway already reads raw body with camelCase fallback for other fields, so adding the envelope mapping is the smallest change. | Changing web `CreateBookingRequest` to nested (rejected: breaks exact-key contract and client ceremony ownership); adding a new proto field (rejected: R4 and 051m owns wire). |
| 2026-11-26 | Accept a backend-file edit under TKT-155 by explicit supersession | User ruled "155 client-side down to the db writer"; the Gateway mapping is the client-transport boundary, and the Core writer already exists. Parent's no-backend clause would otherwise forbid the only fix. | Re-parenting to 188 (rejected: 188 is engine CRUD, does not own client transport); 051 sibling (rejected: 051m/051q are done and own persistence/read, not the Gateway mapping). |
| 2026-11-26 | Folded the Core DB-writer round-trip into R5/AC11 as a read-only close bar | User asked "where is the backend" after 155f was cut. The writer already landed in TKT-051m at `bun_store.go:283-291`; no Core change is needed. Running `TestBookingCryptoEnvelopeRoundTrip` proves the persisted half of "down to the db writer" without widening scope or breaking AC8's no-Core-commit guard. | Editing Core to add a new writer (rejected: duplicate of done work and forbidden by AC8); leaving the DB half unverified (rejected: user's end-to-end bar). |
| 2026-11-26 | Applied the lifecycle pre-flight fix set: index row, Reproduction, parser-safe jest bars, eleven-key assertions, and precedence wording | `frontend-qa` found the README row absent (two doc-gate REGRESSIONS), no `## Reproduction`, AC7's `--json` pipe broken by a pre-existing `TKT-394` stdout line, AC9/AC10 expected-output drift, AC2's line-count key check, and a flat-vs-nested precedence contradiction. Fixed all; the session section for the user ruling is Supervisor-owned. | Keeping the nested-authoritative prose (rejected: contradicts the pinned `??` expression); weakening the jest guard (rejected: would green on a parse error). |
| 2026-11-26 | Promoted TKT-155f draft → open on dual pre-flight ACCEPT at HEAD c55848ab533afe536166a32335d17f653f9a82f4 | Both pre-flight halves returned ACCEPT at the same HEAD: technical `frontend-lead` (from the `frontend` tag; implementation details graded A−, no fix set) and lifecycle `frontend-qa` (no blockers). The lifecycle pass had folded AC7's parser-safe `indexOf('{')` slice so the pre-existing `TKT-394 structured record:` stdout line can no longer break `JSON.parse`, and pinned flat-wins precedence in the implementation details and A3 so the nested fallback can never contradict the `??` expression. With both halves green at one HEAD, the draft→open flip and its README index mirror ride this commit per the 2026-11-14 auto-promotion ruling; ACs stay unticked and dispatch remains a separate user ruling. | Holding at draft pending a dispatch instruction (rejected: auto-promotion flips on all-ACCEPT at one HEAD, dispatch stays user-only); promoting on a single half alone (rejected: both halves required at one HEAD); re-grading or re-running the accepted pre-flight (rejected: both halves ACCEPT, no fix set, no re-grade needed); staging or editing the `MM` session file `docs/sessions/2026-11-26.md` (rejected: foreign staged hunks from another lane). |

## Acceptance criteria

- [x] **AC1 — Flat mapper exists (R1).** Pass bar: `grep -q 'function flatBookingEnvelope' apps/gateway/src/booking/booking.controller.ts && echo OK` → exit 0, output `OK`.
- [x] **AC2 — Eleven flat keys declared (R1).** Pass bar: `b=$(awk '/function flatBookingEnvelope/{f=1} f{print} f&&/^}/{exit}' apps/gateway/src/booking/booking.controller.ts); for k in alg version bookingId ciphertextEphemeralB64 ciphertextEphemeralNonceB64 ciphertextLtB64 ciphertextLtNonceB64 dhSaltB64 ephemeralConsumerPubkeyB64 ephemeralConsumerWrappedPrivkeyB64 ephemeralConsumerWrappedPrivkeyNonceB64; do printf '%s' "$b" | grep -Fq "$k" || exit 1; done; echo OK` → exit 0, output `OK`. All eleven keys, including `alg` and `version`, are checked; a loop-based mapper cannot false-fail a line count.
- [x] **AC3 — Flat-first precedence pinned (R3).** Pass bar: `grep -q 'flatBookingEnvelope(bodyFields) ?? body.bookingEnvelope' apps/gateway/src/booking/booking.controller.ts && echo OK` → exit 0, output `OK`. Flat wins on a mixed body; nested is the fallback.
- [x] **AC4 — Flat-web test exists (R5).** Pass bar: `grep -Fq 'Bookings create forwards flat web envelope to gRPC' apps/gateway/src/booking/booking.controller.spec.ts && echo OK` → exit 0, output `OK`.
- [x] **AC5 — Flat-web test passes (R5).** Pass bar: `cd apps/gateway && npx jest --runTestsByPath src/booking/booking.controller.spec.ts -t 'Bookings create forwards flat web envelope to gRPC' --silent --json | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{const r=JSON.parse(s);process.exit(r.numPassedTests===1?0:1)})'` → exit 0.
- [x] **AC6 — Envelope-free body forwards undefined (R2).** Pass bar: `cd apps/gateway && npx jest --runTestsByPath src/booking/booking.controller.spec.ts -t 'Bookings create forwards no envelope as undefined' --silent --json | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{const r=JSON.parse(s);process.exit(r.numPassedTests===1?0:1)})'` → exit 0.
- [x] **AC7 — Existing nested case still passes (R3).** Pass bar: `cd apps/gateway && npx jest --runTestsByPath src/booking/booking.controller.spec.ts --silent --json | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{const i=s.indexOf("{");if(i<0)process.exit(1);const r=JSON.parse(s.slice(i));process.exit(r.numFailedTests===0&&r.numPassedTests>0?0:1)})'` → exit 0. The `indexOf("{")` slice discards the pre-existing `TKT-394 structured record: …` stdout line that otherwise makes `JSON.parse` throw.
- [x] **AC8 — No Core or client changes (R4).** Pass bar: `test -z "$(git log --format='%H' --grep='Refs: TKT-155f' -- apps/core apps/web proto)" && echo OK` → exit 0, output `OK`.
- [x] **AC9 — Gateway typecheck clean (R1).** Pass bar: `cd apps/gateway && npx tsc --noEmit -p tsconfig.json` → exit 0; the only allowed output is the pre-existing npm `Unknown project config "package-manager"` notice. R6 is a decision-log-only scope ruling, not a code check.
- [x] **AC10 — Gateway lint clean (R1).** Pass bar: `cd apps/gateway && npx eslint --quiet src/booking/booking.controller.ts src/booking/booking.controller.spec.ts` → exit 0, no findings. `--quiet` suppresses the 37 pre-existing warnings while still failing on errors; those warnings are reported-only, not this ticket's.
- [x] **AC11 — Core DB writer round-trip stays green (R5).** Pass bar: `cd apps/core && go test ./internal/booking/... -run '^TestBookingCryptoEnvelopeRoundTrip$' -count=1 -v | grep -F -- '--- PASS: TestBookingCryptoEnvelopeRoundTrip'` → exit 0 with that PASS line. This is a read-only verification of the writer landed by TKT-051m; it does not authorize a Core code change (AC8 still forbids one).
- [x] **AC12 — Flat test asserts all eleven keys (R5).** Pass bar: `b=$(awk '/Bookings create forwards flat web envelope to gRPC/{f=1} f{print} f&&/^  });/{exit}' apps/gateway/src/booking/booking.controller.spec.ts); for k in alg version bookingId ciphertextEphemeralB64 ciphertextEphemeralNonceB64 ciphertextLtB64 ciphertextLtNonceB64 dhSaltB64 ephemeralConsumerPubkeyB64 ephemeralConsumerWrappedPrivkeyB64 ephemeralConsumerWrappedPrivkeyNonceB64; do printf '%s' "$b" | grep -Fq "$k" || exit 1; done; echo OK` → exit 0, output `OK`.

## Verification

All 12 AC pass bars were run **verbatim** at HEAD `058a98ed240007be08aa1b66b9ae2d07c4650587` (the code landing). Every bar exited 0. Raw outputs:

```
AC1 → exit 0, output: OK
AC2 → exit 0, output: OK
AC3 → exit 0, output: OK
AC4 → exit 0, output: OK
AC8 → exit 0, output: OK
AC12 → exit 0, output: OK

AC5 → exit 0
  PASS gateway src/booking/booking.controller.spec.ts
  Test Suites: 1 passed, 1 total
  Tests:       15 skipped, 1 passed, 16 total
  Time:        1.047 s

AC6 → exit 0
  PASS gateway src/booking/booking.controller.spec.ts
  Test Suites: 1 passed, 1 total
  Tests:       15 skipped, 1 passed, 16 total
  Time:        0.858 s, estimated 1 s

AC7 → exit 0 (parser-safe `indexOf("{")` slice discards the pre-existing
        `TKT-394 structured record:` stdout line; no JSON.parse throw)
  PASS gateway src/booking/booking.controller.spec.ts
  Test Suites: 1 passed, 1 total
  Tests:       16 passed, 16 total
  Time:        0.894 s, estimated 1 s

AC9 → exit 0 (tsc clean; only the npm `Unknown project config "package-manager"` notice)
AC10 → exit 0 (eslint --quiet: no findings)
AC11 → exit 0, output: --- PASS: TestBookingCryptoEnvelopeRoundTrip (0.00s)
```

Additional verification (same HEAD):

```
cd apps/gateway && npx tsc --noEmit -p tsconfig.json               → exit 0
cd apps/gateway && npx eslint --quiet src/booking/booking.controller.ts \
  src/booking/booking.controller.spec.ts                          → exit 0, no findings
cd apps/gateway && npx jest --runTestsByPath \
  src/booking/booking.controller.spec.ts --silent                 → exit 0, 16/16 passed
```

Note: the 37 pre-existing eslint warnings and the TKT-394 stdout line are
reported-only and were deliberately left untouched.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-26 | frontend-dev (implementer verification, per dispatch) | AC pass bars: all 12 run verbatim | 12/12 exit 0; see `## Verification` |
| 2026-11-26 | frontend-dev (implementer verification, per dispatch) | Tests: `npx jest --runTestsByPath src/booking/booking.controller.spec.ts --silent` | exit 0; 16/16 passed (3 new cases; nested case unchanged) |
| 2026-11-26 | frontend-dev (implementer verification, per dispatch) | Static: `npx tsc --noEmit -p tsconfig.json` + `npx eslint --quiet <paths>` | exit 0, no findings (npm notice only) |
| 2026-11-26 | frontend-dev (implementer verification, per dispatch) | Read-only Core writer bar: `TestBookingCryptoEnvelopeRoundTrip` | exit 0; `--- PASS` observed; no Core change |
| pending | frontend-testing / frontend-qa | Independent QA re-run of the gates above | pending owner |
| pending | frontend-lead | **Code review (QA stage) — grade A or A+** | pending owner (A floor; the implementer is never the reviewer) |
| pending | devops-qa | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs`** | pending owner |
| 2026-11-26 | devops-qa | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs` and `node scripts/gate-doc-integrity.mjs --quiet` | exit 0 / exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1 on both invocations; VERDICT: PASS — no REGRESSION-class finding, nothing under docs/ modified. No REGRESSION to attribute by owning file. The lone UNDATED finding belongs to a foreign lane's file docs/tickets/TKT-316o-ephemeral-passport-session.md:176; the L6/C11c finding on this ticket at :6 is HISTORICAL-DISCLOSED (pre-200 priority, reported only, never rewritten). Preconditions verified: static row (frontend-qa, d67969387), test row (frontend-testing, 98bcee65c), code-review grade A row (frontend-lead, efd38ae3) all present. No `(est.)` stamp touched; no history rewritten. Verdict: doc-integrity gate PASS. |
| pending | frontend-lead | Close verdict + commits | pending owner (ACs cited, Status → done) |
| 2026-11-26 | frontend-qa (static gate) | Static re-run: `cd apps/gateway && npx tsc --noEmit -p tsconfig.json` + `npx eslint --quiet src/booking/booking.controller.ts src/booking/booking.controller.spec.ts` | exit 0 / exit 0; only the pre-existing npm `Unknown project config "package-manager"` notice, no findings. Scoped `git status --short -- <ticket> <controller.ts> <controller.spec.ts>` clean; both in-scope files landed in `058a98ed240007be08aa1b66b9ae2d07c4650587` under `Refs: TKT-155f`. Verdict: static gate PASS. |
| 2026-11-26 | frontend-testing (independent test re-run) | 12 AC bars verbatim at HEAD `84d579b3246d717aa62e47d6ffab787318236cad`; full suite: `cd apps/gateway && npx jest --runTestsByPath src/booking/booking.controller.spec.ts --coverage --silent --json`, parsed with the `indexOf("{")` slice | 12/12 exit 0: AC1/AC2/AC3/AC4/AC8/AC12 → `OK`; AC5/AC6 → 1 passed, 15 skipped, 16 total each; AC7 → 16/16 passed through the pre-existing `TKT-394 structured record:` stdout prefix (no `JSON.parse` throw); AC9 tsc + AC10 eslint --quiet → exit 0 (npm notice only); AC11 → `--- PASS: TestBookingCryptoEnvelopeRoundTrip (0.00s)`, read-only, no Core change. Coverage run exit 0: 1/1 suites, 16/16 tests, 0 failed. `booking.controller.ts`: statements 97/157 (61.78%), branches 71/125 (56.80%), functions 8/13 (61.54%), lines 95/153 (62.09%). Verdict: test gates PASS. |
| 2026-11-26 | frontend-lead | Code review (QA stage) — grade A | Seven criteria A/A/A/A/A/A/A (A floor PASS); implementation-details grade A− (B− floor). Preconditions: scoped git status for ticket plus controller.ts and controller.spec.ts empty; five commits 90c8fab2 058a98ed 84d579b3 d6796938 98bcee65 all carry Refs: TKT-155f; tsc and eslint --quiet exit 0; 12/12 AC bars re-run verbatim exit 0 at HEAD 98bcee65 (AC5/AC6 1 passed 15 skipped, AC7 16/16 via indexOf parser slice, AC11 --- PASS: TestBookingCryptoEnvelopeRoundTrip). A Quality: flatBookingEnvelope at booking.controller.ts:607-640 mirrors the established raw-body casts at :172 and :128/:131/:157/:555, explicit presence rules (non-empty string, version numeric 1), wired at :243-244, no dead code. B Pragmatic: Gateway-only, AC8 OK, numstat 55 added 1 removed in controller.ts and 151 added in spec, no drive-by or out-of-scope file. C Secure: only the 11 declared keys forwarded verbatim at :607-640, unknown keys ignored, no decode/re-encode/defaults, flat-wins pinned at :244 and by the mixed-body case, no logging added, Core ValidateEnvelope (envelope.go:82) remains authority. D Production-grade: jest injects fake gRPC clients via the existing constructor seam while prod uses the unchanged real client; both flat and nested shapes exercised, no new infra, no envelope forwards undefined Phase-0. E Testability: three named deterministic cases with numPassedTests guards, booking.controller.ts coverage 97/157 statements 61.78%. F Goal & Scope: the mapper feeds the existing Core writer (bun_store.go:283-291), AC11 read-only round-trip green, keys match api.ts BOOKING_ENVELOPE_FIELD_NAMES exactly, no stub, AC8 confirms no Core/web/proto change. G Hygiene: tsc clean, eslint --quiet zero errors, no deprecated API (no-deprecated is error at eslint.config.mjs:53); 52 warnings total = 37 pre-existing baseline plus 15 new test-only no-explicit-any warnings in the three fake-client doubles at spec:307-442, the same rule as 36 pre-existing spec warnings and the pinned --quiet bar passes; follow-up: type those doubles in a later sweep. Reviewer is not the implementer. |
| 2026-11-26 | frontend-lead | Close verdict — all QA gates green, code review grade A, final doc-integrity gate PASS | 12/12 AC boxes `- [x]`; QA rows: frontend-testing tests (98bcee65c7ddfa1dc910819f031a96da5a5d8a3d — 12/12 bars exit 0, 16/16 suite, coverage exit 0), frontend-qa static (d67969387d837c19aee4ea30225ea918a74982bc — tsc + eslint --quiet exit 0), frontend-lead code review grade A (efd38ae3cb71f09d4a543697f511fe48b558e105 — seven criteria A/A/A/A/A/A/A, A floor PASS), devops-qa final doc-integrity gate PASS (02ad47484774f2727276b617742b74a9c95ed089 — exit 0, REGRESSION=0, VERDICT PASS); seven landing SHAs: promotion 90c8fab26c27ffe4e346031b1cc3e51bf335e45c, code 058a98ed240007be08aa1b66b9ae2d07c4650587, evidence 84d579b3246d717aa62e47d6ffab787318236cad, static QA d67969387d837c19aee4ea30225ea918a74982bc, testing QA 98bcee65c7ddfa1dc910819f031a96da5a5d8a3d, code review efd38ae3cb71f09d4a543697f511fe48b558e105, final doc gate 02ad47484774f2727276b617742b74a9c95ed089; all carry `Refs: TKT-155f`; disclosed follow-up: 15 test-only no-explicit-any eslint warnings in the three fake-client doubles at `booking.controller.spec.ts:307-442` plus 37 pre-existing baseline warnings remain reported-only (`--quiet` bar passes), type those doubles in a later sweep. Status open → done; no push. |

## Files touched (TKT-155f)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-155f-booking-envelope-transport-fix.md | 2026-11-26 | `90c8fab26c27ffe4e346031b1cc3e51bf335e45c` (cut/promotion); evidence: this commit |
| docs/tickets/README.md | 2026-11-26 | `90c8fab26c27ffe4e346031b1cc3e51bf335e45c` (index row mirror) |
| apps/gateway/src/booking/booking.controller.ts | 2026-11-26 | `058a98ed240007be08aa1b66b9ae2d07c4650587` |
| apps/gateway/src/booking/booking.controller.spec.ts | 2026-11-26 | `058a98ed240007be08aa1b66b9ae2d07c4650587` |

## Risks / open questions

- If the CRK store is empty or the provider pubkey is unavailable, the client still degrades to Phase-0 by design (TKT-125m); this ticket fixes only the transport of an envelope that was actually produced.
- The flat form wins on a mixed body; the nested form remains the fallback (not the authority) for backward compatibility, and the two shapes are never merged.
- The tree carries foreign uncommitted work; stage by explicit pathspec only.
