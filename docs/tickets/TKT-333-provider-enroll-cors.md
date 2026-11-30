<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Provider enroll step CORS — gateway allowlist missing x-enroll-audience

- **Type:** bugfix
- **Priority:** P2
- **Tags:** gateway, web, cors
- **Status:** closed
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** backend-dev (author/cutter, implementer); (pending) testing; (pending) QA; close lane, delegated (closer)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

The provider-join wizard enroll step (`authEnrollStart`/`authEnrollFinish` with `x-enroll-audience: independent`) succeeds cross-origin from the browser in direct-gateway dev mode, because the gateway's CORS preflight allows every header the enroll client sends.

## Background / context

TKT-331i is done; this is a new narrow bugfix slice on the defective path only (onboarding/tenant-journey untouched). The wizard (`apps/web/src/app/provider/join/provider-join-wizard-component.tsx:601-620`) passes `'independent'` as enroll audience, so `apps/web/src/lib/auth/api.ts:310` sets `x-enroll-audience`. In dev, `NEXT_PUBLIC_GATEWAY_URL=http://localhost:3001` (`apps/web/scripts/dev.sh:37,54`) makes `gatewayBase()` cross-origin (`apps/web/src/lib/auth/api.ts:53-55`), so the browser preflights `POST /api/v1/auth/enroll`. The gateway controller reads the header (`apps/gateway/src/auth/auth.controller.ts:142`) but the gateway CORS allowlist (`apps/gateway/src/main.ts:55`) omits it. The admin surface avoided this class of failure by fetching same-origin (`apps/admin/src/lib/admin-accept/api.ts:52-61`); web has no `/api/v1` rewrite (`apps/web/next.config.js:52-61` proxies only `/socket.io`), so the header fix — not a same-origin rewrite — is the narrow correct fix here.

## Scope

- In scope:
  - Gateway CORS `allowedHeaders` (`apps/gateway/src/main.ts:52-57`): add the missing enroll header(s) the browser actually sends.
  - A covering gateway test pinning the allowlist to the web enroll client's header set.
  - This ticket's reproduction + fix record (below).
- Out of scope / non-goals:
  - Web client transport (same-origin proxy / rewrites) — owned by the web lane; untouched.
  - Onboarding / tenant-journey surfaces — untouched.
  - Any other CORS origin/method/credential change — untouched.

Scope boundary: this ticket consumes the web enroll client's header contract (`apps/web/src/lib/auth/api.ts:305-324` request() + wizard call site) as a read-only input and owns only the gateway's preflight allowlist half; the web half stays with the web lane.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. Run the tight repro: `node <scratch>/cors-repro.js` (reads the real `api.ts`, wizard component, `main.ts`, and controller sources and simulates the browser preflight check). Exit 1 before the fix, exit 0 after.
2. Browser equivalent: serve web on `http://localhost:3000` with `NEXT_PUBLIC_GATEWAY_URL=http://localhost:3001`, open `/provider/join`, advance to the password stage, submit — the enroll `POST` never reaches the controller.

**Expected:** preflight `OPTIONS /api/v1/auth/enroll` (Origin `http://localhost:3000`, `Access-Control-Request-Method: POST`, `Access-Control-Request-Headers: content-type,idempotency-key,x-enroll-audience`) returns `Access-Control-Allow-Headers` covering all three, and the enroll POST proceeds.

**Actual:** browser console: `Access to fetch at 'http://localhost:3001/api/v1/auth/enroll' from origin 'http://localhost:3000' has been blocked by CORS policy: Request header field x-enroll-audience is not allowed by Access-Control-Allow-Headers in preflight response.` The gateway allowlist is `Content-Type,Authorization,Idempotency-Key,x-request-id` (`main.ts:55`) — `x-enroll-audience` is absent, so the preflight fails and the enroll POST is never sent.

**Reproduces on:** HEAD `45aab12c9` (2026-11-09); direct-gateway dev mode (`dev.sh` default). Mode: direct-gateway `NEXT_PUBLIC_GATEWAY_URL` (cross-origin :3000 → :3001), not the same-origin proxy (provider-journey proxy does not cover `/api/v1/auth/enroll`).

**The fix** — `apps/gateway/src/main.ts:55`: add `x-enroll-audience` to `allowedHeaders` (one line). The header is already read by both enroll-bearing controllers (`auth.controller.ts:142`, `provider-journey.controller.ts:71`), so no controller change is needed; preflight stays before `AuthMiddleware` (`main.ts:59-63` comment) and `/api/v1/auth/enroll` is already in `publicPaths` (`auth.middleware.ts:156`).

## Implementation details

- Gateway CORS config shape is unchanged (`origin`, `methods`, `maxAge`, credentials posture); only the `allowedHeaders` string gains `x-enroll-audience`.
- No web, controller, or middleware change.
- Covering test: gateway jest spec asserting the allowlist covers the enroll client header set (Content-Type, Idempotency-Key, x-enroll-audience) — fails before, passes after.

Boundary: web client header set is the input contract; gateway allowlist is this ticket's output. Origin allowlist (`CORS_ORIGIN`, default `http://localhost:3000`) already admits the dev origin — verified, not changed.

## Plan

1. Reproduce (tight loop above, RED recorded).
2. Fix `main.ts:55` (one line) + covering gateway spec.
3. Run scoped QA gates (gateway jest for the new spec + auth specs; `npx tsc --noEmit`; eslint on touched paths; doc-integrity gate).
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite, static analysis, and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Fix is the gateway header allowlist line, not a web same-origin rewrite | Web has no `/api/v1` rewrite (`next.config.js:52-61` proxies only `/socket.io`), so same-origin enroll would 404; the admin same-origin precedent (`admin-accept/api.ts:52-61`) depends on its own rewrite. The defective path is the missing header in the allowlist the controller already reads | Web-side header removal — rejected: `x-enroll-audience` carries the audience the Core enroll wiring requires (`enrollment_wiring.go:56`); dropping it would break the wizard's independent-audience enroll |
| 2026-11-09 | Close TKT-333 as superseded (moot) by TKT-335 header removal | User ruling removed `x-enroll-audience` end to end in TKT-335 (f12005320d2449f2a51549a45b0122bd9d1d5d38), so the allowlist fix landed in f135ab51305002f558b3c5b921a0c0467758135b no longer exists in the tree; the TKT-335 CORS spec now pins the header absence, superseding this ticket's original pin | Reopening or reverting the allowlist line — rejected: it would reintroduce a header the user ruling deleted and contradict the amended CORS spec |
| 2026-11-09 | AC disposition: AC1-AC4 stay ticked as the historical record of the landed fix; no AC waiver rows added | AC1-AC4 were met and ticked at landing (f135ab51); supersession by TKT-335 makes the production change moot rather than unmet, and the ticket closes as closed (TEMPLATE superseded vocabulary), which the done-only AC-waiver gate exempts | Tick-rewriting or waiver rows — rejected: rewriting tick states would falsify the landing record, and waiver rows on a closed ticket name no unticked box (gate finding) |

## Acceptance criteria

- [x] AC1 — Reproduction loop green: `node <scratch>/cors-repro.js` → exit 0, `PASS: all enroll request headers are CORS-allowed.`
- [x] AC2 — Covering test passes: `npx jest src/main-cors.spec.ts` (run from `apps/gateway`) → exit 0 with all tests PASS, asserting `x-enroll-audience` is in the gateway allowlist alongside Content-Type and Idempotency-Key.
- [x] AC3 — No regressions: `npx jest src/auth/auth.controller.spec.ts` (run from `apps/gateway`) → same result before and after the fix (4 failed / 76 passed; the 4 failures are pre-existing and unrelated — login/validate/refresh JWT passthrough + enroll-finish credential — verified by re-running with the original allowlist line). The fix introduces no new failure.
- [x] AC4 — Static clean: `npx tsc --noEmit` (run from `apps/gateway`) exit 0 and `npx eslint src/main.ts src/main-cors.spec.ts` (run from `apps/gateway`) exit 0.

## Verification

```
node <scratch>/cors-repro.js  → exit 1 RED before fix (missing: x-enroll-audience), exit 0 PASS after
npx jest src/main-cors.spec.ts  → exit 0, 2 passed (run from apps/gateway)
npx jest src/auth/auth.controller.spec.ts  → 4 failed / 76 passed both before and after (pre-existing, unrelated; verified by reverting the allowlist line and re-running)
npx tsc --noEmit  → exit 0 (run from apps/gateway)
npx eslint src/main.ts src/main-cors.spec.ts  → exit 0 (run from apps/gateway)
node scripts/gate-doc-integrity.mjs --quiet  → (run from repo root)
node scripts/gate-doc-integrity.mjs --quiet  → exit 0, REGRESSION=0 at close-out (2026-11-09, re-run after the close edits); gate-done-ac-ticked PASS; gate-ticket-uniqueness PASS (539 files, 0 duplicates); stamp-order PASS; stamp-future PASS (AHEAD=0)
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | backend-dev (testing) | Test gate: `npx jest src/main-cors.spec.ts` + `npx jest src/auth/auth.controller.spec.ts` (apps/gateway) | main-cors: exit 0, 2/2 PASS. auth.controller: 4 failed / 76 passed — identical before and after the fix (original allowlist line restored, re-run, same 4), so pre-existing and unrelated; no new failure introduced |
| 2026-11-09 | backend-dev (QA) | Static gate: `npx tsc --noEmit` + `npx eslint src/main.ts src/main-cors.spec.ts` (apps/gateway) | tsc exit 0; eslint exit 0 |
| 2026-11-09 | backend-dev | Reproduction loop: `node cors-repro.js` | exit 1 RED before fix (missing x-enroll-audience), exit 0 PASS after |
| 2026-11-09 | close lane (delegated) | Close verdict: superseded by TKT-335, Status closed | SHAs f135ab51305002f558b3c5b921a0c0467758135b (TKT-333 allowlist fix) + f12005320d2449f2a51549a45b0122bd9d1d5d38 (TKT-335 header removal); AC1-AC4 ticked at landing, disposition in Decision log; doc-integrity REGRESSION=0 (see Verification) |

## Risks / open questions

- Other future browser-sent custom headers would hit the same allowlist; the covering test pins the current enroll set only, by design (narrow fix).

## Files touched (TKT-333)

- `apps/gateway/src/main.ts` — CORS `allowedHeaders` gains `x-enroll-audience`.
- `apps/gateway/src/main-cors.spec.ts` — covering test pinning the allowlist to the enroll client header set.
- `docs/tickets/TKT-333-provider-enroll-cors.md` — this ticket.
- `docs/tickets/README.md` — index row.
- `docs/sessions/2026-11-09.md` — session section.
