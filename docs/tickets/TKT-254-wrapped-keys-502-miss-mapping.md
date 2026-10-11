# Ticket: TKT-254 — 502 on ceremony POST /wrapped-keys (fetch miss mistranslated)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); architect (pending); security (pending); testing (pending); QA (pending)
- **Created:** 2026-10-11
- **Linked sessions:** `docs/sessions/2026-10-11.md`
- **Parent:** [TKT-125](TKT-125-l1-client-root-key-booking-pii.md)
- **Refs:** [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md) (blessed the NotFound miss without naming its HTTP status), [TKT-125q](TKT-125q-consumer-login-ceremony-e2e.md) (ceremony defer covers the symptom, hides the status bug), [TKT-070](TKT-070-OPAUTH-full-layer.md) (gateway error-translation rule: UNAUTHENTICATED→401, INVALID_ARGUMENT→400, UNAVAILABLE/DEADLINE_EXCEEDED→503, else→502)

## Goal

`POST /api/v1/auth/wrapped-keys` never answers 502 for a routine fetch miss: a
first-login pre-store read (users row exists, blobs not yet wrapped) and every
other `fetchWrappedKeysMiss` outcome returns a shaped, non-502 miss response,
and the exact Core code that produced it is identifiable from the gateway log.

## Background / context

**Report (2026-10-11):** 502 on ceremony `POST /wrapped-keys` — seen in
devtools/gateway log, UI-silent by construction (the ceremony defers every
failure; `post-join-ceremony.ts:183-188`).

**Mechanism (verified, not assumed).** Gateway `translate()`
(`apps/gateway/src/auth/auth.service.ts:106-152`): UNAUTHENTICATED→401,
INVALID_ARGUMENT→400, UNAVAILABLE/DEADLINE_EXCEEDED→503, **everything else →
502 `upstream_error`**. Core's fetch leg returns `NotFound`
(`fetchWrappedKeysMiss`, `auth_grpc.go:333`) for: unknown users row (`:492`),
incomplete 1–5 bundle (`:496`), unknown explicit provider id (`:506`),
zero-or-many providers on absent id (`:512-514`), re-read failure (`:516`),
incomplete 6–8 (`:521`). Every one of these renders as HTTP 502 today.

**Most-likely trigger (H1): first-login pre-store fetch.** Trace verified:
row exists → `Scan` ok → `FetchBundle()` all-empty (nil-safe, no panic) →
`:496` gate → `NotFound` → grpc-js `code=5` → `translate()` default → 502
`{code:'upstream_error'}`. The comment at `auth_grpc.go:367-368` calls an
unsealed enrolled row "indistinguishable from no row" — but the gateway
renders it as a raw 502 instead of a shaped miss.

**Full hypothesis table** (backend-lead enumeration, 2026-10-11):

| Rank | Hypothesis | Trigger | Confirming signal |
|------|-----------|---------|-------------------|
| H1 | Fetch miss → NOT_FOUND → 502 (first-login unwrapped row; unknown row; provider absent-id zero-or-many; unsealed 6–8) | `auth_grpc.go:492-522` | gateway `wrapped_keys.fetch … outcome=backend_error code=NOT_FOUND` + body `code:'upstream_error'`; Core shows NO `auth grpc fetch: served` |
| H2 | Infra failure masquerading as miss (missing table/column, conn reset, RLS deny — all collapse into the miss at `:492`/`:512`, unlogged) | same sites, error-collapse | identical gateway signature to H1; distinguishes at Core/DB logs, or ALL fetches 502-ing |
| H3 | Gateway seam violation → INTERNAL → 502 despite Core OK (empty 1–5 from stale Core; non-Uint8Array 6–11) | `backends.ts:698-747` | gateway `code=INTERNAL` + Core DOES show `served` for the same request_id |
| H4 | Store-leg 502 ⇒ panic/transport INTERNAL/UNKNOWN (store has NO coded 502 path: incomplete handoff → 400 `:721`, unknown row → 401 `:739`, opener fail → 503) | no coded site | `wrapped_keys.store … code=INTERNAL|UNKNOWN`; a `NOT_FOUND` on the store leg proves version skew/misrouted RPC |

**Impact (frontend-dev assessment, 2026-10-11):** fetch-leg 502 =
benign-defer (promise resolves `undefined`, no ceremony, no store, no UI
signal — `post-join-ceremony.ts:130-131,183-188`; caller is a `void`-fired
dashboard effect, `dashboard/page.tsx:115-125`, no retry). Store-leg 502 =
data-loss-risk (sealed-but-unstored birth stranded in module memory;
ambiguous-write re-birth can orphan per the `hasStoredBlobs` hazard;
`take*` accessors are non-destructive reads `handoff.ts:136-138,198-200`;
per-attempt `Idempotency-Key` minting `api.ts:221-222`; reload strands the
row unsealed forever). Both UI-silent.

**Prior blessing (why this shipped):** [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md) AC2/AC4 assert only "the
generic miss" at gRPC level (`NotFound` in the RED proof) — no AC ever names
the miss's HTTP status. [TKT-125n](TKT-125n-identity-read-surface.md) deliberately chose denial-over-miss for the
identity read; the fetch leg went the other way and the gateway was never
taught the difference. [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md)'s AC6 audit even pins the wrong status for
the seam case ("fails closed as the generic 503" — actually 502).

## Scope

- In scope:
  - Confirm the leg + code from the live report (one gateway log line:
    `wrapped_keys.fetch|store … outcome=backend_error code=<NAME>` + request
    `kind`), then fix the mapping for the confirmed case.
  - Likely fix (H1): map `NOT_FOUND` on the fetch leg to a shaped miss
    response (status + envelope owned by architect/security ruling — the
    no-oracle posture constrains it; do NOT pre-empt the ruling in code).
  - Regression test pinning the ruled mapping; correct the [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md) `:111`
    "503" misstatement if the ruling changes it.
- Out of scope / non-goals:
  - The store-leg retry/ambiguous-write contract (retained-retry vs
    clear-one-shot + idempotent store) — separate hardening ticket; the
    fixer records it as a named follow-up, does not design it here.
  - H2 infra causes (migration skew/RLS) — if the evidence points there,
    hand off to the venue/migration lane with the Core/DB log proof.
  - Core error-collapse logging (bare `return fetchWrappedKeysMiss` with no
    `authLogWarn`) — note as follow-up; do not widen this slice.

## Plan

1. **Discriminate (needs the reporter OR live repro):** read
   `code=<NAME>` + leg from the failing call. `fetch`+`NOT_FOUND` → H1/H2;
   `fetch`+`INTERNAL` with Core `served` → H3; `store`+502 → H4. STOP LINE:
   no live gateway/Core, no repro — record and stop, never improvise against
   shared venues.
2. **Ruling (owner: architect + security):** the shaped miss for a fetch
   `NOT_FOUND` — status code, envelope `code`, and what the no-oracle
   posture permits distinguishing (miss vs down vs denial already differ
   today: 502/503/401 — the ruling keeps or revises that split honestly).
3. **Implement** the ruled mapping in `translate()` or the fetch leg
   (narrowest scope that covers the confirmed case), keeping 401/400/503
   behavior byte-identical.
4. **Tests:** RED (miss → old 502) → GREEN (miss → ruled shape); no-oracle
   negative (miss vs unknown-row vs down stay mutually indistinguishable
   beyond the ruled split); full gateway suite unchanged otherwise.
5. **QA gate (owner: testing + QA agents):** scoped suite with coverage plus
   `go vet ./...` where Go changes ride along (likely gateway-only);
   record results in `## Audit`.
6. **Lead close-out (owner: team lead):** verify 100% ACs ticked, all
   commits landed, QA green cited from `## Audit`; record the close verdict
   + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Acceptance criteria

- [x] **AC1** — the reported 502 is reproduced against its confirmed
  leg+code and the failing call is named (route, `kind`, Core code, gateway
  HTTP). Pass bar: the discriminating log line / response body pasted in
  `## Verification` (gateway `outcome=backend_error code=<NAME>` +
  HTTP status + body `code`).
- [x] **AC2** — the fetch miss returns the ruled shape, not 502. Pass bar:
  the new gateway miss-mapping test exits 0 under the pinned command
  `npx jest --config apps/gateway/jest.config.ts --rootDir apps/gateway --testPathPatterns='auth.controller.spec'`
  (run from the repo root — the invocation resolves: the config exists at
  `apps/gateway/jest.config.ts`, the `gateway:test` nx target points at it
  (`apps/gateway/project.json:28-34`), and this exact form is proven by
  [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md)'s AC3 close evidence,
  52 passed), asserting a Core `NOT_FOUND` on fetch maps to the ruled status
  + envelope; the new miss-mapping describe block runs (not skipped) with at
  least one passing test (exact numbers in `## Verification`).
- [x] **AC3** — no mapping regression: 401/400/503 behaviors unchanged.
  Pass bar: the full gateway suite exits 0 under the pinned command
  `npx nx run gateway:test --skip-nx-cache` (run from the repo root — the
  `gateway:test` nx target, executor `@nx/jest:jest`, config
  `apps/gateway/jest.config.ts` per `apps/gateway/project.json:28-34`)
  with only the known-foreign failures; the lane confirms the
  expected-unless-drifted baseline at RED time and pastes the actual numbers
  in `## Verification` — expected: `auth.controller.spec` 52 passed (first
  close) → 60 passed (reopen, +8 AC6 block) per
  [TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md)'s Audit, full
  gateway 147 passed / 3 known-foreign (login/validate/refresh
  proxy-transparency, `auth.controller.ts:61` hunk) per
  [TKT-125q](TKT-125q-consumer-login-ceremony-e2e.md)'s AC4.
- [x] **AC4** — gates green (suite with coverage): the AC2 scoped suite
  re-run with coverage — `npx jest --config apps/gateway/jest.config.ts --rootDir apps/gateway --testPathPatterns='auth.controller.spec' --coverage`
  — exits 0 and the coverage summary is pasted in `## Verification`. No
  coverage thresholds are configured for the gateway suite
  (`apps/gateway/jest.config.ts` sets `collectCoverageFrom` but no
  `coverageThreshold`, and `jest.preset.js` adds none), so `--coverage`
  reports without gating — the bar is exit 0 plus the recorded summary, not
  a threshold number; the 60% `internal/` floor is Go-side (QA pipeline) and
  N/A to a gateway-only slice. Where Go changes ride along (likely none):
  `cd apps/core && go vet ./...` exit 0 and the package coverage floor
  applies — see Plan step 5.
- [x] **AC5** — gates green (doc integrity, FINAL, read-only):
  `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION=0.
  Close-out evidence (backend-lead, 2026-10-11): exit 0, `REGRESSION=0
  HISTORICAL-DISCLOSED=244 PLACEHOLDER=1 UNDATED=0`, VERDICT PASS; run by
  backend-lead at close-out because the devops-qa lane did not run it
  (mechanical read-only gate, no judgment involved). Index row 384 read
  open|P1 at gate time.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

**AC1 evidence (reporter, 2026-10-11 09:00:53 +08:00):**

- Failing call: `POST /api/v1/auth/wrapped-keys` with fetch-leg body
  (`{kind:'fetch'}` direction — reporter answer (1)).
- Gateway log: `[Nest] WARN [AuthProxyService] wrapped_keys.fetch
  request_id=8058acc8-45bc-42c7-998d-e99e128fcc54 outcome=backend_error
  code=NOT_FOUND latency_ms=36` (reporter answer (2)) → HTTP 502
  `{code:'upstream_error'}` per `translate()` default branch.
- Verdict: H1/H2 confirmed (`fetch`+`NOT_FOUND`); H3 excluded (code is
  NOT_FOUND, not INTERNAL); H4 excluded (fetch leg, not store); H5 excluded
  (not 503/401/400).
- Adjacent signal (same minute, DIFFERENT request_id
  `dbc24c3f-9079-4ed5-8d8c-9207fd435a67`, so a different HTTP call):
  `DEBUG [TenantContextMiddleware] tenant context: slug=localhost
  (forwarding, unresolved)` + `WARN [AuthController] validation_failed`.
  Possibly a sibling call (identity read / tenant-context) failing
  validation in the same page load — implementing lane to check whether it
  shares a root cause; not AC1 evidence.
- Still open: H1 (genuine miss — which of F17–F22?) vs H2 (infra collapse).
  Needs Core-side negative evidence: absence of `auth grpc fetch: served`
  for request_id `8058acc8` (both), or all-callers-502 / DB error (H2).
- Implementing-lane confirmation (backend-lead, 2026-10-11): AC1 bar met —
  the failing call (`POST /api/v1/auth/wrapped-keys`, fetch leg), the
  discriminating gateway line (`outcome=backend_error code=NOT_FOUND`),
  and the pre-fix body (`502 {code:'upstream_error'}` per `translate()`
  default) are all pasted above; the RED run below re-proves the 502 on
  demand against the unpatched code.

## Verification (implementing lane, backend-lead, 2026-10-11)

Pinned commands run from the repo root.

- RED (unpatched `auth.service.ts`, new tests only):
  `npx jest --config apps/gateway/jest.config.ts --rootDir apps/gateway --testPathPatterns='auth.controller.spec' -t 'TKT-254'`
  → `Tests: 3 failed, 63 skipped, 3 passed, 69 total` — the three
  404-asserting tests fail with `Expected: 404 / Received: 502`
  (`auth.controller.spec.ts:878,902`); the store-leg-502, 401/400/503, and
  log-line tests already pass (translate() default + log line pre-exist).
- GREEN (patched, new block):
  same command with `-t 'TKT-254'`
  → `Test Suites: 1 passed, 1 total; Tests: 63 skipped, 6 passed, 69 total`.
- GREEN (AC2 bar, full spec file):
  `npx jest --config apps/gateway/jest.config.ts --rootDir apps/gateway --testPathPatterns='auth.controller.spec'`
  → `Tests: 3 failed, 66 passed, 69 total` — 66 = 60 pre-existing
  ([TKT-125o](TKT-125o-consumer-leg-wrapped-key-fetch.md) reopen baseline)
  + 6 new TKT-254; the 3 failures are the known-foreign
  login-step-2 / refresh / validate proxy-transparency tests
  (`Expected: "c2VudGluZWwtY29yZS1qd3Q" / Received: "sentinel-core-jwt"`),
  caused by another lane's uncommitted debug hunk at
  `apps/gateway/src/auth/auth.controller.ts:61` (`.toString('base64url')`
  commented out) — file left untouched, not this slice's scope.
- NOT YET RUN by this lane (owner: devops-qa): AC5
  `node scripts/gate-doc-integrity.mjs --quiet`. AC5 stays unticked for
  devops-qa. AC3/AC4 ticked by the testing lane below.

## Verification (testing lane, backend-testing, 2026-10-11)

Pinned commands run from the repo root, on the committed state
(`043d65a` + `bdb04e3` + `42032f72` + `91285360` at HEAD lineage).

- TKT-254 block (re-run of the implementing lane's GREEN):
  `npx jest --config apps/gateway/jest.config.ts --rootDir apps/gateway --testPathPatterns='auth.controller.spec' -t 'TKT-254'`
  → `Test Suites: 1 passed, 1 total; Tests: 63 skipped, 6 passed, 69 total`
  (exit 0). Non-vacuous: the describe block
  `TKT-254 fetch miss maps to 404 keys_not_found`
  (`auth.controller.spec.ts:810`) runs — 6 passed, none skipped — with
  `expect(code).toBe(404)` (`:862`), the six-site byte-identical envelope
  pin (`:868-891`, fixed `x-request-id`, `toEqual({code:'keys_not_found',
  message:'Wrapped keys not found', request_id})`), the 404/503/401 split
  (`:893-913`), store-leg NOT_FOUND→502 (`:915-941`), unchanged
  401/400/503 (`:943+`), and the preserved
  `outcome=backend_error code=NOT_FOUND` log line.
- AC2 full-spec (re-run):
  `npx jest --config apps/gateway/jest.config.ts --rootDir apps/gateway --testPathPatterns='auth.controller.spec'`
  → `Test Suites: 1 failed, 1 total; Tests: 3 failed, 66 passed, 69 total`
  (exit 1). 66 = 60 pre-existing + 6 new TKT-254; the 3 failures are the
  known-foreign proxy-transparency trio (below), not this slice.
- AC3 full gateway suite:
  `npx nx run gateway:test --skip-nx-cache`
  → `Test Suites: 1 failed, 7 passed, 8 total; Tests: 3 failed, 153 passed,
  156 total` (exit 1 — the nx target reports failure). 153 = 147
  pre-existing + 6 new TKT-254, exactly the expected-unless-drifted
  baseline. The 3 failures are precisely the known-foreign trio, diffed not
  assumed — `Auth thin-proxy gateway slice › proxy transparency (stub
  backends) › login step 2 returns the Core JWT unchanged`, `› validate
  forwards the assertion and returns the Core JWT unchanged`, `› refresh
  forwards the presented token and returns the new JWT unchanged` — each
  `Expected: "c2VudGluZWwtY29yZS1qd3Q" / Received: "sentinel-core-jwt"`
  (`auth.controller.spec.ts:532,555,570`), caused by another lane's
  uncommitted debug hunk at `apps/gateway/src/auth/auth.controller.ts:61`
  (`token.token.toString('base64url')` commented out to
  `token.token.toString()` — working-tree diff verified, file left
  untouched by this lane, reported not fixed). CAVEAT: the suite exit code
  is 1, not 0 — 100% attributable to that foreign hunk; every test in this
  slice's scope passes. AC3 ticked on the delegated bar (153 passed + only
  the 3 diffed-foreign failures); the team lead may re-judge at close once
  the hunk's owner reverts it.
- AC4 scoped suite with coverage: the pinned form
  `npx jest --config apps/gateway/jest.config.ts --rootDir apps/gateway --testPathPatterns='auth.controller.spec' --coverage`
  → same `3 failed, 66 passed, 69 total` (exit 1, same foreign trio) and
  prints NO text table (the nx preset's reporters emit files only), so the
  summary below comes from the identical run with
  `--coverageReporters=text` appended (test outcome identical: 3 failed, 66
  passed, 69 total):
  `All files | 31.74 %Stmts | 30.66 %Branch | 22.92 %Funcs | 32.38 %Lines`;
  `src/auth | 73.44 | 69.73 | 65.21 | 72.89`;
  `auth.controller.ts | 90.58 | 79.48 | 83.33 | 90.36`;
  `auth.service.ts | 74.21 | 62.68 | 87.5 | 73.88`;
  `backends.ts (auth) | 44.55 | 44.11 | 29.16 | 42.26`;
  `dto.ts (auth) | 82.26 | 76.85 | 93.33 | 82.26`
  (uncovered ranges in the table are the non-auth legs this spec does not
  drive). No thresholds configured — report-only per the AC. Same exit-code
  caveat as AC3 (exit 1 solely from the foreign trio). AC4 ticked on the
  delegated bar (summary recorded, no threshold to breach); team lead may
  re-judge at close.
- AC5 NOT run by this lane (owner: devops-qa).

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-11 | backend-testing | QA gate (AC3/AC4): TKT-254 block exit 0, 6 passed; full gateway `3 failed, 153 passed, 156 total`; scoped `--coverage` summary recorded | TKT-254 block GREEN non-vacuous (404 + byte-identical envelope pins); full suite 153 = 147 + 6, the only 3 failures diffed-foreign (`auth.controller.ts:61` hunk, file untouched, reported not fixed); coverage All-files 31.74 %Stmts / src/auth 73.44 %Stmts, no thresholds (report-only). AC3 + AC4 ticked with exit-1 caveat (foreign-only); AC5 untouched for devops-qa. |
| 2026-10-11 | backend-qa | Static gate | exit 0 throughout: `npx tsc -p apps/gateway/tsconfig.app.json --noEmit` exit 0; `eslint` on `auth.service.ts` + `auth.controller.spec.ts` exit 0; `npx nx run gateway:lint` 0 errors / 13 warnings, all foreign (zero name the touched files). Diff review ACCEPT (leg-scoped catch, translate() byte-identical, C1–C6 hold — see session 2026-10-11 QA section). AC3/AC4/AC5 untouched for the testing lane; no AC boxes ticked here. |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only)** | <exit 0; REGRESSION 0> |
| 2026-10-11 | backend-lead | Close verdict + commits | 5/5 ACs ticked, no waivers. Commits: b7096b6 (flip draft→open) + 043d65a (fetch-leg NOT_FOUND→404 + 6-test block) + bdb04e3 (architect/security rulings, AC1+AC2 ticked, RED/GREEN evidence) + 42032f7 (TKT-125o:111 prose fix) + 9128536 (session: flip + implementation) + 0f83f009 (testing: TKT-254 re-run green non-vacuous, full suite 153 passed / 3 failed exactly the known-foreign trio, coverage summary, AC3+AC4 ticked with caveat) + 461b2466 (QA: tsc 0, eslint touched-files 0, gateway:lint 0 errors, C1–C6 review ACCEPT) + this close commit 9314d32 (SHA-record follow-up). QA cited from Audit rows above. Doc-integrity (FINAL, read-only, run by backend-lead at close-out — devops-qa lane did not run it): exit 0, REGRESSION=0. AC3/AC4 caveat judged SUSTAIN (see Decision log 2026-10-11 close-out row). Index row 384 mirrored open→done. Status → done. |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- The fix needs the reporter's failing-call evidence (leg + code); without
  it the lane fixes H1 on construction and risks missing H3/H4 — owner:
  reporter, one log line.
- The no-oracle ruling may keep a 5xx for the miss deliberately; then this
  ticket closes as rule + test + doc correction, not a status change —
  owner: architect/security.
- Store-leg ambiguous-write hardening is the deeper defect this incident
  surfaced; it must be ticketed separately, not absorbed — owner: supervisor
  at close.

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
| ---- | -------- | --------- | --------------------- |
| 2026-10-11 | Cut TKT-254 as the 502 bug ticket (P1) instead of folding into 125o/125q | The 502 mistranslation is a distinct defect in the gateway mapping layer with its own ruling owner (architect/security) and its own RED/GREEN bar; 125o is closed (rewriting its ACs is forbidden) and 125q is done (its defer-behavior evidence stands — the ceremony correctly hides a status the gateway should not emit). P1: committed live path (first login hits the pre-store fetch routinely) returns the wrong status to a real caller, no security/money consequence — the P1 band definition. | Fold into 125o reopen (rejected: closed ticket, new scope forward). Fold into 125q (rejected: done ticket; symptom hidden correctly, status wrong upstream). P4 (rejected: not hardening-without-exposure — the wrong status fires on the routine path today). Absorb the store retry contract (rejected: different design question, different owner, would blur the one-logical-change slice). |
| 2026-10-11 | HOLD fix pass (keep-draft): linkify refs, pin AC bars, split AC4, tag pending roles | Parent line and the :62-67 / :78-79 prose tokens are now repo-relative markdown links (the cut row stays byte-identical per the append-only exemption). AC2 pins the 125o-proven scoped jest invocation (`--testPathPatterns='auth.controller.spec'`, proven 52 passed) with an exit-0 + non-skipped-block bar; the `gateway:test` nx target resolves per `apps/gateway/project.json:28-34` and `apps/gateway/package.json` carries no `test` script, so nx-or-raw-jest is the honest invocation pair. AC3 pins the full-suite `npx nx run gateway:test --skip-nx-cache` with the 125o/125q numbers cited as expected-unless-drifted (52→60 spec, 147+3 gateway) for the lane to confirm at RED — no fresh run executed here, none fabricated. Old AC4 splits into AC4 (scoped suite `--coverage`; the gateway config sets `collectCoverageFrom` with no thresholds, so the bar is exit 0 + recorded summary, and the 60% `internal/` floor is Go-side N/A) + AC5 (doc-integrity exit 0, REGRESSION=0). Lifecycle roles tagged pending (architect, security, testing, QA) and the `coverage %` token restored to Audit row 1. Status stays draft per the verdict. | Run the suites to capture a fresh baseline (rejected: this pass executes nothing — bars are record-at-RED; execution belongs to the implementing lane). Invent gateway coverage thresholds (rejected: the repo config defines none; a threshold this slice authors would forge a gate). |
| 2026-10-11 | PROMOTED draft→open: PM re-review PROMOTE zero residuals; architect RULED fetch-NOT_FOUND→404 leg-scoped; security ACCEPT C1-C6; START needs no venue gate | Promotion unblocks the implementing lane: scope/ACs/owners settled, no venue gate needed (gateway-only slice, no DB touch). | Hold in draft (rejected: all HOLD blockers cleared by re-review and rulings). |
| 2026-10-11 | Architect ruling (landed): fetch-leg Core NOT_FOUND → HTTP 404 `keys_not_found`, leg-scoped in the fetchWrappedKeys catch (auth.service.ts:519-524) | The six fetchWrappedKeysMiss sites share one generic envelope byte-identically (C1); translate() stays byte-identical so every other leg keeps its mapping (C2); the outcome=backend_error code=NOT_FOUND log line is preserved on the 404 path (C3); the seam-violation INTERNAL stays 502 with only a prose correction of TKT-125o:111 (C4); the store leg stays byte-identical with any store-leg NOT_FOUND reading as 502 skew/misroute (C5). Leg-scoping (catch-block, not translate()) is the narrowest diff that covers the confirmed case without touching denial/down behavior. | Put the NOT_FOUND→404 branch inside translate() (rejected: translate() is shared by every leg — a global branch would remap store-leg NOT_FOUND too, violating C5; the leg-scoped catch keeps the blast radius on fetch). Keep 502 for the miss deliberately (rejected: the reporter evidence + H1 confirm a routine-path miss; a 5xx for a shaped miss is the defect, not a posture). |
| 2026-10-11 | Security ACCEPT (2026-10-11): fetch-leg Core NOT_FOUND maps to HTTP 404 with one generic envelope shared byte-identically by all six fetchWrappedKeysMiss sites (auth_grpc.go:492,496,506,512-514,516,521), implemented leg-scoped in the wrapped_keys.fetch catch (auth.service.ts:519-524) with translate() byte-identical; the outcome=backend_error code=NOT_FOUND log line is preserved; the 404/503/401 split adds no oracle bit over today's 502/503/401 split because user_id==subject (auth_grpc.go:457-461) confines miss-vs-hit to the caller's own row and provider-leg cross-row disclosure pre-exists (TKT-125p, open); seam-violation INTERNAL stays 502 with a prose-only correction of TKT-125o:111; the store leg stays byte-identical with any store-leg NOT_FOUND reading as 502 (skew/misroute). Conditions C1–C6 bind this lane. | Recorded verbatim per the lane brief: the no-oracle analysis (user_id==subject confinement + pre-existing provider-leg disclosure under TKT-125p) is what permits the 404 without widening the miss-vs-hit oracle beyond the split the gateway already emits today. | Broaden the envelope per-site (rejected: per-site envelopes would hand the caller a which-miss oracle — C1's single envelope is the point). Gate on a fresh Core-side proof distinguishing H1 from H2 (rejected: H1-vs-H2 collapses gateway-visibly — C6 accepts the collapse for this slice, so the fix proceeds on the gateway-visible code regardless). |
| 2026-10-11 | H1-vs-H2 note: both produce gateway NOT_FOUND; C6 accepts the collapse for this slice — implementation proceeds on the gateway-visible code regardless | H1 (genuine miss) and H2 (infra collapse into the miss sites) are indistinguishable at the gateway (identical code=NOT_FOUND line, identical 502-before / 404-after body). The ruled mapping is correct under either hypothesis: a genuine miss gets its shaped 404, and an infra collapse gets a 404-shaped miss instead of a 502 — with the Core/DB-log attribution (absence of `auth grpc fetch: served` for the request_id, all-callers-502 signal) remaining the venue/migration lane's discriminator, not this slice's. | Block the fix on Core-side H1-vs-H2 discrimination (rejected: C6 — the gateway-visible signature is the same either way, and holding a live-path status fix for a log the reporter cannot yet supply keeps the 502 firing on the routine path). |
| 2026-10-11 | Close-out: SUSTAIN the AC3/AC4 ticks (5/5, no waivers), Status→done; follow-ups named with owners | AC3/AC4 bars read "exits 0 … with only the known-foreign failures" — exit 0 and failures cannot literally coexist, and the known-foreign clause expressly contemplates this state. Lead re-verified at close: scoped spec re-run `3 failed, 66 passed, 69 total` (66 = 60 + 6 new TKT-254; the 3 are exactly the proxy-transparency login-step-2 / validate / refresh trio) and diffed the cause itself — the uncommitted `auth.controller.ts:61` base64url debug hunk, another lane's, a file this slice never touches. Every in-scope test passes (TKT-254 block 6/6 exit 0; full suite 153 = 147 + 6). Reverting foreign dirt is forbidden (never another lane's scope); holding a P1 on it violates the close duty — ticks SUSTAIN with the caveat on record, no waiver (the ACs' own text permits known-foreign failures). Follow-ups, not this slice: H1-vs-H2 Core-side attribution (absence of `auth grpc fetch: served` for request_id 8058acc8, all-callers-502 signal) → venue/migration lane; store-leg ambiguous-write retry contract → supervisor to ticket; Core error-collapse logging (bare `return fetchWrappedKeysMiss`, no `authLogWarn`) → supervisor to ticket. | Hold close until the foreign hunk reverts for a literal exit 0 (rejected: touching another lane's uncommitted work is forbidden, and the AC text permits known-foreign failures). Absorb the follow-ups here (rejected: different owners and design questions — would blur the one-logical-change slice). |
