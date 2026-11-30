<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207y — App-side route (browser → web app API route → gateway)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, security
- **Status:** done
- **Responsible agent:** project-manager (next action: dispatch)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-11-04); frontend-dev (implementer lane, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); devops-qa (doc-integrity, completed); frontend-lead (closer, pending)
- **Created:** 2026-11-04
- **Linked sessions:** `docs/sessions/2026-11-04.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) `accepted` 2026-10-22 (Deferred row 12); [TKT-207x](TKT-207x-gateway-mint-route.md) (the gateway route this app route calls)

## Goal

A browser can obtain a prod join ticket through the web app's API route — browser holds no bearer (token cache is in-memory and lost on hard refresh), so the app route bridges the session cookie to the gateway mint route server-side — with the hop's own CSRF boundary (inbound `Origin` allowlist + preflight-forcing `Content-Type`; outbound explicit `Origin` naming the web app's origin), so the state-changing mint that rides an automatically-attached cookie is not a blind-CSRF mint.

## Background / context

Deferred row 12: "The app-side route — browser → the web app's API route → the gateway." The browser holds no bearer reliably: "the web app's token cache is in-memory (`apps/web/src/lib/token-store.ts` — `let cachedToken: string | null = null`), so a hard refresh loses it." The precedent is the TKT-290a cookie→bearer server-side proxy at `apps/web/src/app/api/discovery/providers/route.ts` (the `HttpOnly` session cookie read server-side, the bearer attached upstream). D1's RC-1 paragraph states this hop's boundary: the credential is the session cookie (`HttpOnly`, `Path=/`, `SameSite=Lax` — `apps/web/src/app/api/auth/session/route.ts:83` and `:184`), which the browser attaches automatically; `SameSite=Lax` blocks cross-site but NOT same-site cross-origin requests (ADR-022:130's per-tenant subdomain topology), so a cross-origin POST would cause a mint; the response is unreadable to the attacker (the ticket binds the victim's tenant/principal), but the bound is not zero — "the hop does not rely on the cookie's `SameSite` attribute alone". Row 4's allowlist is the gateway hop's and does NOT discharge this hop's.

## Scope

- In scope:
  - One new web app API route (e.g. `apps/web/src/app/api/rtc/join-ticket/route.ts`): POST; reads the session cookie server-side; attaches the bearer to the upstream call to TKT-207x's gateway mint route; returns `{ ticket, expires_at }` to the browser.
  - This hop's inbound carrier/CSRF boundary: own fail-closed `Origin` allowlist (web app's own origin(s) only; missing or non-allowlisted dropped) + a `Content-Type` requirement forcing a CORS preflight for any cross-origin POST.
  - The outbound explicit `Origin`: the route sets an `Origin` header naming the web app's own origin on its server-to-server call, which row 4's gateway allowlist admits (D1's RC-2 mechanism; a server-side `fetch` sends no `Origin` of its own).
  - The precedent's shape only: cookie→bearer server-side proxy — NEVER its CSRF exemption (a GET with no state-changing effect). This route is a state-changing POST issuing the room-admission credential.
  - Tests: session-cookie → bearer bridge; inbound missing/foreign `Origin` dropped; cross-origin POST refused at the preflight/content-type check; response carries ticket + expires_at, never the bearer.
- Out of scope / non-goals:
  - The gateway route, its backend method, and the gateway's carrier contract (TKT-207x and ADR-022b Deferred row 4 — this row does NOT own the gateway route, the gateway method or the gateway's carrier contract).
  - The RPC (TKT-207t), key provisioning (TKT-207u), the room key (TKT-207w), the jwt issuance that populates the cookie, and the handshake's `Origin` allowlist (signal's existing boundary — row 15; neither discharges the other).
  - Any change to the cookie's attributes (`HttpOnly`, `Path=/`, `SameSite=Lax` — untouched).
- Boundary statements:
  - Gateway mint route (TKT-207x) — consumed here: this route is its only legitimate caller and sets the explicit `Origin` the allowlist admits; the gateway's allowlist and carrier hygiene are TKT-207x's, never this ticket's.
  - The session cookie (`apps/web/src/app/api/auth/session/route.ts`) — read server-side only; never forwarded to the browser, never a request header the caller chooses.
  - The `discovery/providers` precedent — shape consumed, exemption NOT transferred (stated in D1 and pinned in this ticket's Scope).
  - The browser hop itself — this ticket owns the app route's inbound check (the hop the browser actually reaches); row 4's allowlist sits on the gateway hop the browser never reaches and discharges nothing here.

## Implementation details

- Route shape (pinned): `POST /api/rtc/join-ticket` in the web app (Next.js App Router route handler, following the `apps/web/src/app/api/` convention). Request body (browser-supplied): `{ room_id: string, peer_id: string }`. Response: `{ ticket: string, expires_at: number }` — exactly the gateway's two fields.
- Inbound check (pinned): request `Origin` must name one of the web app's own origin(s) — missing or non-allowlisted → dropped before any upstream call. `Content-Type` must be `application/json` (a cross-origin page can only produce it after a successful CORS preflight).
- Cookie→bearer (pinned): the session cookie is read in server code only; the bearer is attached to the upstream gateway call server-side (the TKT-290a precedent's shape — exactly the upstream headers the precedent forwards, plus this ticket's explicit `Origin` that row 4's allowlist admits). The cookie is never written to any response header, log, or body.
- Outbound note (pinned): the upstream call carries `Origin: <web-app-origin>` explicitly — the RC-2 mechanism that makes row 4's "missing `Origin` is dropped" rule satisfiable by this route's server-to-server fetch.
- Fail-closed (pinned): any upstream refusal → the route errors, no ticket returned, the browser is not admitted (D1 step 6).

## Reproduction

**Steps to reproduce**

1. `ls apps/web/src/app/api/rtc/` (or `rg -n 'join-ticket' apps/web/src/app/api/`) → no route file / exit 1.
2. The browser today cannot present a bearer after a hard refresh: `apps/web/src/lib/token-store.ts` caches the token in-memory only (`let cachedToken: string | null = null`).

**Expected:** after this ticket, `POST /api/rtc/join-ticket` bridges the session cookie to the gateway mint route and returns ticket + expires_at under the hop's own CSRF boundary.

**Actual:** no app-side mint route exists; the only bearer source is the in-memory token cache, so a refreshed browser session has no way to obtain a prod join ticket.

**Reproduces on:** HEAD at cut (2026-11-04).

**The build** — the app route + CSRF boundary described above, with `Refs: TKT-207y` on the landing commit.

## Plan

1. Add the route handler: server-side session-cookie read, bearer attach upstream, `{ room_id, peer_id }` pass-through, `{ ticket, expires_at }` response.
2. Apply this hop's boundary: inbound fail-closed `Origin` allowlist, `application/json` Content-Type requirement, outbound explicit `Origin` naming the web app's origin.
3. Tests: cookie→bearer bridge; inbound `Origin` drops; preflight-forcing Content-Type; no bearer in the response.
4. QA gate (owner: testing + QA agents + team lead): `npx tsc --noEmit` + `npx eslint <touched paths>` + the web test suite (`npx nx run @csprng/web:test --skip-nx-cache`), and the team-lead code review (seven criteria, `A` floor, grade + per-criterion findings in `## Audit`).
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | **Cut as TKT-207y under TKT-207: ADR-022b Deferred row 12 (the app-side route).** | The browser reaches the app route, not the gateway's; without it the prod mint path ends at a hop the browser cannot hold a credential for. The hop carries the real CSRF surface (automatically-attached cookie), so it must be its own lane, not a half of TKT-207x. Lettered child per the family convention. | Number it 314 (rejected: the family's children are lettered) / fold into TKT-207x (rejected: the gateway half is row 11's and this row explicitly does not own it; the app→gateway boundary — the explicit `Origin` mechanism — sits between the two and belongs to neither alone) |
| 2026-11-05 | **Pass-1 pre-flight verdict: lifecycle ACCEPT; technical HOLD — impl-detail grade C+ (below the B− floor), with three fixable blockers.** | The two read-only lanes agreed the ticket is well-formed but not yet mechanical: (1) AC2's bar `rg -n 'cookies\\(\\)\|session.*cookie\|auth.*session'` matches comment lines, not the handler — a vacuous green that never proves the cookie is read; (2) AC4's bar `rg -n "Origin"` passes on any `Origin` string anywhere, not the header SET on the outgoing fetch; (3) AC3/AC5 name no concrete test file, no exact jest command and no test names, so they are not executable as written. Grade C+: the scope, boundaries and pinned details are present and true, but three of five AC bars cannot be run mechanically to a fail-closed verdict. | Accept despite the vacuous bars (rejected: the promotion loop exists precisely to catch bars that cannot bite, and a draft whose bars cannot be run mechanically is never dispatched) |
| 2026-11-05 | **Fix-set rulings adopted verbatim: AC2 and AC4 bars re-anchored onto actual calls, AC3/AC5 pinned to a concrete test file + jest command + named tests, and the old AC5 compound split into two single-outcome boxes (AC5 + AC6).** | (a) AC2's bar is now `rg -n 'cookies\\.get\|cookies\\(\\)'` on the route file — a call, not a comment string — mirroring the precedent's `request.cookies.get(SESSION_COOKIE)` read in the handler body (`apps/web/src/app/api/discovery/providers/route.ts:87`), and the bar states the claim it proves (reads the session cookie server-side in the handler). (b) AC4's bar is now `rg -n 'Origin: '` — a header-name:value pair in the outgoing fetch headers object — joined by a route test asserting the upstream fetch is called with that `Origin` header, so a stray `Origin` mention no longer passes. (c) The route test file is pinned to `apps/web/src/app/api/rtc/join-ticket/route.test.ts` and run with the repo's own web target `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/api/rtc/join-ticket/route\\.test'` (the `@nx/jest/plugin` `test` target in `nx.json`, same form as TKT-207e/TKT-207j); AC3 names the two test titles asserting missing/foreign `Origin` never reaches upstream, AC4 names the outbound-`Origin` assertion test, and AC5/AC6 name the exactly-two-keys test and the no-cookie/bearer-leak test respectively. (d) AC5's old compound ("exactly two keys AND no leak") is split into AC5 (exactly two keys) and AC6 (cookie/bearer in no header or body), one outcome per box per the AC standard; `tsc`/`eslint` coverage is unchanged — it lives in Plan step 4, not duplicated inside AC3. | Keep the comment-matching cookie regex (rejected: it is green on a comment alone — vacuous) / keep any-`Origin`-string matching (rejected: same vacuity on the outbound header) / leave AC3/AC5 as prose assertions (rejected: non-executable — no file, no command, no test names, so no agent can run them and paste a result) / keep `npx jest` direct invocation (rejected: the repo's web suite runs through the Nx `test` target, and every prior 207-family bar uses that form) |
| 2026-11-05 | **Verify-only lane: route/test accepted as delivered — no rewrite.** | `route.ts` implements the pinned shape (cookie read in handler body, inbound `Origin` allowlist + `application/json` Content-Type check before any upstream call, outbound `Origin: webAppOrigin()` on the fetch, exactly `{ticket, expires_at}` on success, fail-closed upstream refusal) and the 5-test suite covers the six pinned behaviors; rewriting would churn a passing slice against the brief's verify-only charge. | Rewrite the route/test (rejected: no defect found by the three pinned commands that a rewrite would fix; churn adds review surface without closing any bar) |
| 2026-11-05 | **ESLint directory run flags a pre-existing project-service exclusion, not this slice's code — route.ts lands clean and the config fix is out of this slice's staging.** | `npx eslint apps/web/src/app/api/rtc/join-ticket/` reports one parsing error on `route.test.ts` ("was not found by the project service") because `apps/web/tsconfig.json` excludes `src/**/*.test.ts` while `eslint.config.mjs` enables `projectService: true`; the same error reproduces identically on the landed TKT-290a precedent (`route.spec.ts`), and `npx eslint .../route.ts` alone is clean. A real fix needs a tsconfig or eslint-config change, which is outside this ticket's three staged paths and would widen the slice to config other lanes own. | Widen the commit to tsconfig/eslint config (rejected: out of this ticket's scope and staging, never another lane's scope) / patch the test file to "fix" a parsing error (rejected: a parsing error cannot be suppressed in-place; the file is correct) |
| 2026-11-05 | **Record actual SHAs in Files touched: append one row per touched file with its verified commit SHA(s), keeping the cut-time placeholder rows untouched.** | The cut-time table carried only "this commit" placeholders, so the ledger did not name the commits that actually touched each file; appending (never rewriting) preserves the cut record while making route.ts/route.test.ts and the three docs files traceable to their real SHAs as verified per git show (cut 3e895347, promotion b64ef2a6, implementation 6ba3a8f1, SHA-record 2a7fd7e2, audit 6dd25acc). | Rewrite the cut-time rows in place (rejected: the table is an append-only ledger — history is corrected by addition, not by editing past entries) / leave the "this commit" placeholders (rejected: an unnamed commit cannot be audited back to a file) |
| 2026-11-05 | **Close TKT-207y as done (frontend-lead close-out).** | Every close precondition holds on the record: AC1–AC6 ticked with evidence; code-review grade A filed by the frontend-lead in `## Audit`; the pinned suite passed 5/5 and `tsc` exited 0 per the recorded Audit rows; and the doc-integrity gate exited 0 with REGRESSION=0 (devops-qa, 2026-11-05, commit `42440e9a`), the final gate — so no gate is unrun or red and the close is lawful under the QA sequence. | Hold open pending another gate run (rejected: the doc-integrity gate is recorded green at `42440e9a` and re-running a read-only final gate cannot change the verdict) / close without mirroring the index and parent rows (rejected: the index and the parent subticket map must show the same status as the ticket header, so both are flipped in this commit) |
| 2026-11-05 | **Consolidate Files touched SHA cells: appended duplicate rows folded into the cut-time rows inline.** | The SHA backfill (`dd90f022`) appended duplicate rows re-listing the ticket, README, and parent files instead of editing the SHA column inline, leaving the cut-time `this commit` placeholders in place; consolidating preserves every SHA (ticket row carries `3e895347, b64ef2a6, 6ba3a8f1, 2a7fd7e2, 6dd25acc, dd90f022, 42440e9a, 696b179a`; README and parent rows carry `3e895347, b64ef2a6`; the two route rows stay with `6ba3a8f1`) while restoring one row per file, and the cut/append-only rule does not bind the Files-touched ledger. | Keep the appended duplicates and placeholders (rejected: duplicate rows plus unnamed placeholders are unauditable and the ledger should carry one row per file) / delete SHA values in consolidation (rejected: no SHA is lost — every value from the appended rows is preserved inline) |

## Acceptance criteria

- [x] **AC1** — App route exists. Pass bar: `ls apps/web/src/app/api/rtc/join-ticket/route.ts` → exit 0. Verified: file listed, exit 0 (2026-11-05).
- [x] **AC2** — Cookie→bearer bridge: the route reads the session cookie server-side in the handler. Pass bar: `rg -n 'cookies\\.get|cookies\\(\\)' apps/web/src/app/api/rtc/join-ticket/route.ts` → exit 0, and the match is an actual cookie-read call in the handler body (the precedent reads `request.cookies.get(SESSION_COOKIE)` in the handler body, not a comment) — a comment-only mention of the cookie does not pass. Verified: `route.ts:137` `const token = request.cookies.get(SESSION_COOKIE)?.value ?? '';` in the `POST` handler, exit 0 (2026-11-05).
- [x] **AC3** — Inbound CSRF boundary: missing/foreign `Origin` never reaches upstream. Pass bar: `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/api/rtc/join-ticket/route\\.test'` → exit 0, over the concrete test file `apps/web/src/app/api/rtc/join-ticket/route.test.ts` holding the two tests `rejects a request with no Origin before calling upstream` and `rejects a request with a foreign Origin before calling upstream`, each asserting the upstream fetch is not called. Verified: command exited 0, 5 tests passed (2026-11-05).
- [x] **AC4** — Outbound explicit `Origin`: the upstream call sets the header. Pass bar: `rg -n 'Origin: ' apps/web/src/app/api/rtc/join-ticket/route.ts` → exit 0 (a header-name:value pair in the outgoing fetch headers object, not any `Origin` string anywhere), and the route test `sets Origin naming the web app origin on the upstream fetch` (same concrete test file and jest command as AC3) asserts the upstream fetch is called with that `Origin` header. Verified: `route.ts:162` `Origin: webAppOrigin(),` in the outgoing fetch headers object plus the named test passing (2026-11-05).
- [x] **AC5** — Response body has exactly the two gateway keys. Pass bar: the route test `returns exactly the ticket and expires_at keys` (same concrete test file and jest command as AC3) asserts the response body has exactly `ticket` and `expires_at` and no other key. Verified: named test passing (2026-11-05).
- [x] **AC6** — Response never leaks the credential. Pass bar: the route test `never puts the session cookie or bearer in any response header or body` (same concrete test file and jest command as AC3) asserts the session cookie and the bearer appear in no response header and no response body. Verified: named test passing (2026-11-05).

## AC waivers

## Verification

Cut-time baseline (2026-11-04), run by the cutter:

```
rg -n 'join-ticket' apps/web/src/app/api/ → exit 1 (absent, as expected)
rg -n 'cachedToken' apps/web/src/lib/token-store.ts → matches (in-memory-only token cache, as expected)
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | supervisor (author/cutter) | Cut: ticket filed, no code landed | Status `draft`; QA gates pending (`pending` roster) |
| 2026-11-05 | frontend-dev (verify lane) | `feat(web): add TKT-207y app join-ticket route` — commit `6ba3a8f177cab3b44ece52be763715f6bd62ca57` | `npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/app/api/rtc/join-ticket/route.test'` → exit 0, 5 tests passed; `npx tsc --noEmit` → exit 0; `npx eslint apps/web/src/app/api/rtc/join-ticket/route.ts` → clean, directory run's one parsing error is the pre-existing tsconfig exclusion of `*.test.ts` (reproduces on the landed TKT-290a `route.spec.ts`); AC1–AC6 ticked with evidence; Status left `open` per brief |
| 2026-11-05 | frontend-lead (QA-stage code review) | Commits `6ba3a8f1` + `2a7fd7e2`, both carrying `Refs: TKT-207y`; preconditions hold (`git status --short` on ticket paths empty; toolchain clean per evidence below); **grade A** | A Quality A — mirrors the TKT-290a precedent shape (`route.ts:137` cookie read in handler body, `ErrorEnvelope` + `parseJsonBody` as in `discovery/providers/route.ts:49-79`), explicit error paths, `rg TODO/console/debugger/unwired` exit 1; B Pragmatic A — two new files only (`route.ts` 203 lines + `route.test.ts` 179 lines per `6ba3a8f1 --stat`), no drive-by refactors; C Secure A — inbound `Origin` allowlist + `application/json` Content-Type check before any upstream call (`route.ts:124-135`), 401/400 fail-closed (`route.ts:138-153`), bearer attached upstream only (`route.ts:160`), exactly `{ticket, expires_at}` returned (`route.ts:199-202`), cookie never written to response; D Production-grade A — test mode stubs global fetch (`route.test.ts:77-108`), prod mode is the env-driven real fetch via `gatewayBase()` + `CORS_ORIGIN` read at call time (`route.ts:50-60,157`), fetch failure maps to 503 (`route.ts:166-168`), malformed 2xx maps to 502 (`route.ts:189-197`); E Testability A — 5 deterministic tests cover all six AC-pinned behaviours (cookie bridge + outbound `Origin`, both inbound `Origin` drops, exact two keys, no cookie/bearer leak), behaviour assertions on stubbed fetch, no nondeterminism; F Goal and Scope A — `POST /api/rtc/join-ticket` delivers the Goal (cookie-to-bearer bridge + this hop's CSRF boundary), AC1–AC6 ticked with verified bars, no out-of-scope file, no stub; G Hygiene A — `tsc` exit 0, eslint on `route.ts` clean, no deprecated API in touched paths, the test-file project-service parsing error is pre-existing (reproduces on the landed TKT-290a `route.spec.ts`) and out of scope per the scoping rule. Testing evidence was supplied by the user running the pinned jest command (5 of 5 passed) plus `tsc` exit 0, since the testing lane's command was repeatedly denied by the terminal gate; AC bars re-verified this review (`rg cookies.get` → `route.ts:137` exit 0; `rg 'Origin: '` → `route.ts:162` exit 0) |
| 2026-11-05 | devops-qa | doc-integrity | `node scripts/gate-doc-integrity.mjs` → exit 0, REGRESSION=0 (HISTORICAL-DISCLOSED 287, PLACEHOLDER 1, all non-blocking) |
| 2026-11-05 | frontend-lead (closer) | close-out — Status `open` → `done` | **Close verdict: done.** All preconditions verified on the record before closing: AC1–AC6 ticked with evidence; code-review grade A filed above (frontend-lead owner); tests 5/5 passed per the user-supplied run recorded in the Audit rows; `tsc` exit 0; doc-integrity gate exit 0 (devops-qa, 2026-11-05, REGRESSION=0). Commit SHAs: `3e895347` (cut), `b64ef2a6` (promotion), `6ba3a8f1` (implementation), `2a7fd7e2` (SHA-record), `6dd25acc` (grade A audit), `dd90f022` (SHA backfill), `42440e9a` (doc-integrity gate evidence). Status, README index row, and parent subticket-map row flipped to `done` in the same commit. |

## Files touched (TKT-207y)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207y-app-join-ticket-route.md | cut (this file) | 3e895347, b64ef2a6, 6ba3a8f1, 2a7fd7e2, 6dd25acc, dd90f022, 42440e9a, 696b179a |
| docs/tickets/README.md | index rows (PM-owned; mirrored in the same pass) | 3e895347, b64ef2a6 |
| docs/tickets/TKT-207-live-session-connect.md | parent subticket-map rows | 3e895347, b64ef2a6 |
| apps/web/src/app/api/rtc/join-ticket/route.ts | implementation: app-side join-ticket route | 6ba3a8f177cab3b44ece52be763715f6bd62ca57 |
| apps/web/src/app/api/rtc/join-ticket/route.test.ts | implementation: route tests | 6ba3a8f177cab3b44ece52be763715f6bd62ca57 |

## Risks / open questions

- **A blind-CSRF mint is bounded, not zero.** A same-site cross-origin POST would cause a mint on the victim's session; the attacker cannot read the ticket (it binds the victim's tenant/principal) — but the hop does not rely on that alone, hence the inbound allowlist + preflight-forcing Content-Type.
- **The precedent's exemption must not be copied.** `discovery/providers` rests on "a GET with no body and no state-changing effect"; this route is state-changing. The exemption stays out.
