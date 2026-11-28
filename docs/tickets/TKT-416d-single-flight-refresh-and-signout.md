<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-416d — Expiry-only single-flight refresh, sign-out and disclosure (lettered child of TKT-416)

- **Type:** feature
- **Priority:** P2
- **Tags:** frontend, security
- **Status:** open
- **Responsible agent:** frontend-lead (implementer accountable once dispatched; pre-flight first)
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-qa (testing, pending); frontend-lead (QA + closer, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md` (cut); `docs/sessions/2026-11-28.md` (ADR acceptance and specialist rulings)
- **Depends on:** [TKT-416 parent](TKT-416-remembered-session-continuity-implementation.md) (`draft`, coordination only); [ADR-017b](../adr/ADR-017b-remembered-session-continuity.md) `accepted`; the `code: 'access_token_expired'` discriminator of [TKT-416c](TKT-416c-refresh-cookie-and-bff-consumer.md) as a data contract only (416c owns the BFF route). No dependency on 416a/416b for START.

## Goal

The client refreshes only in reaction to an expiry-caused 401, coalesces concurrent expiry events into one rotation through a named single-flight lock, never replays the failed non-idempotent request, and rehydrates through the existing session route; sign-out clears both cookies and reaches Core revoke through the BFF/proxy with narrow "signed out" disclosure and no step-up or limiter bypass.

## Requirements

- **R1 — Expiry-only trigger.** A refresh is attempted only on a 401 whose body carries `code: 'access_token_expired'`; no timer, no proactive refresh, no refresh on 403, validation denial or any other 401. Supersedes: none.
- **R2 — Mandatory single-flight.** Concurrent expiry events coalesce into exactly one rotation through the named lock seam; no second presentation of the same refresh credential. Supersedes: none.
- **R3 — No replay, no token echo.** The failed non-idempotent request is never automatically replayed; after rotation the client rehydrates via `GET /api/auth/session`, which echoes no token; with no refresh cookie present no refresh is attempted. Supersedes: none.
- **R4 — Failure path.** On rotation or reuse failure both cookies are cleared and the client returns to login with a generic outcome and no enumeration. Supersedes: none.
- **R5 — Sign-out and disclosure.** Sign-out clears both cookies and calls Core revoke via the BFF→gateway proxy; the gateway never initiates revoke; copy says "signed out", never "now safe" or "no longer has access"; CRK material stays memory-only. Supersedes: none.
- **R6 — No bypass and no device authz.** A remembered session is treated identically to a session-only one at the step-up and limiter gates, proven by `TestStepUpRequiredForConsentPayment` and `TestRateLimitReturnsGeneric`; no device fingerprint, IP or user-agent is an authorization input. Supersedes: none.
- **R7 — Composed evidence.** This child owns exactly one token, `COMPOSED_416D_OK`, pasted into its `## Verification` at close. Supersedes: none.

## Background / context

[ADR-017b D9](../adr/ADR-017b-remembered-session-continuity.md#decision) rules the trigger: JS cannot read the HttpOnly cookie's `exp`, the rehydration endpoint returns only `authenticated`/`subject`/`roles`, and a timer-driven burst has the same single-use-`jti` family-revocation hazard as uncoordinated 401s. [ADR-017b D5/D7](../adr/ADR-017b-remembered-session-continuity.md#decision) rule sign-out, narrow disclosure and the two bypass negatives; `TestStepUpRequiredForConsentPayment` and `TestRateLimitReturnsGeneric` are named at [TKT-070:468](TKT-070-OPAUTH-full-layer.md#L468) and are absent at cut. Backend-lead's round-3 ACCEPT carried one non-blocking REACH: the single-flight in-flight lock owner/seam must be named by this post-acceptance ticket. The ADR's `## Enforcement surfaces` CRK span check ([handoff.ts:152-157](../../apps/web/src/lib/crk/handoff.ts#L152-L157)) is carried here because this child owns the disclosure surface.

## Scope

- In scope:
  - A new `apps/web/src/lib/auth/refresh-single-flight.ts` lock seam, the protected-request 401 handler and rehydration wiring under `apps/web/src/`, sign-out cookie clearing and revoke call, disclosure copy, and their colocated specs.
  - A new BFF revoke route at `apps/web/src/app/api/auth/revoke/route.ts` that forwards the revoke to Core through the Gateway proxy; the web client calls this same-origin BFF route, never the Gateway-only `authRevoke` client directly. This is the carrier for ADR-017b D5's "BFF/proxy, gateway never initiates" pin.
  - The two named bypass tests in Core's suites where they must land to exist as carriers.
- Out of scope / non-goals:
  - BFF cookie attributes and the refresh endpoint — [TKT-416c](TKT-416c-refresh-cookie-and-bff-consumer.md).
  - Claim profile, rotation and store — [TKT-416a](TKT-416a-sid-claim-and-refresh-rotation.md) and [TKT-416b](TKT-416b-auth-sessions-and-subject-bridge.md).
  - Any lifetime number, any new expiry surface, any ADR edit, any non-local deployment.
- Boundary with consumed interfaces: 416c emits `code: 'access_token_expired'` and plants/clears the cookies; this child consumes that code and calls the existing routes, never reading either cookie value. Core owns the revoke decision; this child only routes the call through the BFF/proxy. The revoke boundary sits at the new BFF route: this child builds the route and the client's call to it; the Gateway's existing revoke handler stays a forward-only proxy to Core and this child adds no Gateway-initiated revoke path (ADR-017b D5, accepted). The direct `authRevoke` client is consumed only from inside the BFF route if reused; it is never called from browser code.

## Implementation details

- The single-flight seam is a per-tab module-level singleton promise named `refreshInFlight` in `apps/web/src/lib/auth/refresh-single-flight.ts`, keyed by the current origin. Concurrent expiry 401s await the same promise; its settlement is observed by all callers, and the lock is released in `finally`. This is the named carrier for backend-lead's REACH residual.
- The trigger predicate is exactly `status === 401 && body.code === 'access_token_expired'`; a 403, a validation denial and any other 401 return the original failure without rotation. There is no timer and no `setInterval`/`setTimeout` refresh trigger anywhere in the changed files.
- The failed request is not replayed. After a successful rotation the client calls the existing `GET /api/auth/session` once and uses its `authenticated`/`subject`/`roles` fields; it never reads a token from the response or from storage. When the refresh cookie is absent (session-only mode) the handler does not call the refresh route.
- On rotation or reuse failure both cookies are cleared through the BFF clear path and the client returns to login with one generic message; no content distinguishes reuse from expiry from a bad credential.
- Sign-out clears both cookies and POSTs to the new same-origin BFF route `apps/web/src/app/api/auth/revoke/route.ts`; that route forwards the revoke to Core through the existing Gateway proxy (reusing the Gateway-only API client or an equivalent proxy fetch to `${gatewayBase()}/api/v1/auth/revoke`). The Gateway forwards only and never initiates revocation. Browser code never calls `authRevoke` or `/api/v1/auth/revoke` directly — the earlier line pinning "calls `authRevoke` through the existing Gateway-only API client" is superseded by this addition because it contradicted the accepted ADR-017b D5 BFF→gateway→Core pin; keeping it would require a user-owned `Supersedes: ADR-017b D5` amendment, which is rejected. Copy literals are pinned to "signed out" and forbid `"now safe"`, `"no longer has access"` and any device-safety claim. No step-up or rate-limit bypass is introduced by the `remember` flag.
- Spec case labels are pinned: `expiry_401_triggers_once`, `concurrent_401s_one_refresh`, `no_refresh_on_403`, `no_refresh_on_validation_failure`, `no_timer_refresh`, `no_replay_non_idempotent`, `rehydrate_no_token_echo`, `no_cookie_no_refresh`, `rotation_failure_clears_both`, `signout_clears_both_and_revokes`, `disclosure_signed_out_only`, `remember_no_stepup_bypass`.

## Plan

1. Add the named single-flight seam and the expiry-only trigger with the pinned spec labels.
2. Wire no-replay rehydration, failure clearing and sign-out with narrow copy; add the same-origin BFF revoke route `apps/web/src/app/api/auth/revoke/route.ts` that forwards to Core through the Gateway proxy and point the sign-out client at it (no direct `authRevoke` from browser code).
3. Land the two named Core bypass tests if absent, then run the scoped jest and Go suites, `tsc` and `eslint`; paste evidence into `## Verification`.
4. QA gate (owner: testing + QA agents + team lead): run the scoped suites with coverage, run static analysis (`npx tsc --noEmit`, `npx eslint <paths>`, `go vet ./...`), and have the team lead perform the code review — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit. Append the exact line `- Evidence: COMPOSED_416D_OK <sha>` (7–40 lowercase hex close-commit SHA, parent R6 form) to `tmp/tkt-416d/composed-evidence.txt` and to `## Verification`; a bare token in a table, requirement or implementation note does not satisfy AC9.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Put the single-flight lock in the client as a per-tab module singleton named `refreshInFlight`. | This names the seam left open by backend-lead's round-3 REACH. The client owns the trigger, so it can coalesce the events it sees without a new wire contract. | **BFF in-flight map** (rejected: a per-instance map cannot coalesce across Core/BFF replicas, so concurrent 401s on different replicas would still present the same `jti` twice). **Core-side lock** (rejected: adds a second wire contract and puts client coalescing behind a network hop). |
| 2026-11-29 | Carry the cross-tab limitation as a recorded residual instead of widening the seam. | A per-tab lock cannot coalesce 401s in two browser tabs; fixing that would need shared cross-tab coordination the ADR does not rule. The residual is disclosed in Risks, not hidden in the implementation. | **BroadcastChannel cross-tab lock** (rejected: new mechanism and contract beyond this ADR). **Claim full coalescing** (rejected: false of the chosen seam). |
| 2026-11-29 | Trigger only on the pinned `access_token_expired` code, with no replay. | D9 requires refresh only on expiry-caused 401; an automatic retry of a POST can double-submit. | **Refresh on any 401 or 403** (rejected: hides authz failures and churns tokens). **Replay the failed request** (rejected: double-submit). |
| 2026-11-29 | Use "signed out" copy only and keep CRK memory-only. | The residual bearer window is one access TTL, so a device-safety claim would be false; D5 rejects it. | **"Device now safe"** (rejected: false claim). **Persist CRK to make the claim true** (rejected: memory-only rule at `handoff.ts:152-157`). |
| 2026-11-29 | Treat remembered sessions identically at step-up and limiter gates. | D7 forbids the flag from bypassing either control; the named tests are the evidence carriers. | **Elevate remember to an exemption** (rejected: security regression). |
| 2026-11-29 | Pre-flight blocker fixes by addition: sound AC7/AC5/AC9 bars, truthful at-cut exits, and the ADR-017b D5 BFF revoke route pinned as a deliverable with a source-grep AC and a gateway-never-initiates negative. | Executed at HEAD `562ee6867`: AC7 exited 2 because bare `grep -Fq NAME apps/core/` greps a directory, so it could never go green even with both tests present; AC9 exited 0 with `TOKEN_416D_PRESENT` because the owed-evidence table row itself supplied the bare token inside `## Verification`, making the RED-by-design claim false; AC5's post-`cd apps/web` negation scanned `apps/web/src/app/auth/` (a nonexistent `apps/web/apps/web/...` path) and passed vacuously; the Verification intro claimed nothing was green while AC6 was a genuine green ADR citation invariant. Fixed by `-r` on both AC7 existence greps (now exit 1 for absent tests), the parent R6 exact-line bar `^- Evidence: COMPOSED_416D_OK [0-9a-f]{7,40}$` for AC9 (now exit 1 with no evidence line), `src/app/auth/` for the AC5 disclosure negative with a `test -f` guard, and per-bar at-cut exits. The revoke contradiction was blocking: Goal/R5/Scope pin BFF to gateway to Core per accepted ADR-017b D5, but Implementation details pinned `authRevoke` through the Gateway-only API client and no BFF revoke route exists (`apps/web/src/app/api/auth/revoke/route.ts` absent; `api.ts:443-450` fetches `${gatewayBase()}/api/v1/auth/revoke` directly). The accepted ADR is authoritative, so the BFF revoke route is now a Scope/Implementation/Plan deliverable with AC11's source greps and a gateway-never-initiates negative. | **Leave the contradiction** (rejected: the ticket would implement a path the accepted ADR forbids and fail §2b boundary grading). **Amend ADR-017b D5** (rejected: ADR authoring and amendment are architect-only and acceptance is user-only; keeping direct `authRevoke` would need a user-owned `Supersedes: ADR-017b D5` amendment, not a silent drift). **Weaken the AC bars** (rejected: the HOLD/C defect was unsound and vacuous bars, not missing work). **Keep the bare-token AC9 bar** (rejected: vacuous green at cut; the parent strict evidence-line form exits 1). **Add the three advisory bars now** (child-level no-numeric-TTL, literal `body.code === 'access_token_expired'` source grep, all-changed-files no-timer grep) — recorded as follow-ups, not added: the first would create a second green-at-cut invariant already owned by parent AC8, the second would pin a local variable name the Implementation details do not constrain, and the third needs the deliverable file list before it is checkable; each is non-blocking and revisited at re-review. **Rewrite any prior decision row** (rejected: decision logs are append-only). |
| 2026-11-29 | Promote TKT-416d from `draft` to `open` on wave-2 dual re-flight ACCEPT at HEAD `e5045ac0796a958135079728af5d246d70f3fbf1` (frontend-nextjs technical A; devops-qa lifecycle A), under the standing draft-to-open auto-promotion ruling (TKT-258, 2026-11-14 directive). | Both read-only halves ACCEPTed on identical load-bearing blobs (fix commit `96ab98b56`; in-scope files byte-stable across concurrent foreign HEAD moves). All 11 bars executed: AC6 is the sole legitimate GREEN (ADR CRK citation invariant); AC7 was cured from exit 2 to a sound deliverable-absent RED; AC9 was cured from a vacuous self-satisfied token to the anchored evidence-line form; the revoke-path contradiction was reconciled to the accepted ADR D5 via the new BFF revoke route. This flip rides the same commit as its README index row and parent `## Subtickets` status-cell mirror; AC boxes stay unticked because promotion is not close. Implementation dispatch remains a separate user ruling. | Promote on one half only (rejected: dual ACCEPT required). Tick ACs at promotion (rejected: close bars). Treat this flip as dispatch (rejected: implementation needs the user’s explicit ruling). |

## Acceptance criteria

- [ ] **AC1 — Refresh is triggered only by an expiry-caused 401. (R1)** Pass bar: `bash -c 'cd apps/web && npx jest --config jest.config.cts src/lib/auth/refresh.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && for c in expiry_401_triggers_once no_refresh_on_403 no_refresh_on_validation_failure no_timer_refresh; do grep -Fq "$c" src/lib/auth/refresh.spec.ts || exit 1; done && ! grep -rnE "setInterval|setTimeout" src/lib/auth/refresh-single-flight.ts && echo EXPIRY_ONLY_OK'` → exit 0, stdout `EXPIRY_ONLY_OK`.
- [ ] **AC2 — Concurrent 401s coalesce into one rotation through the named lock. (R2)** Pass bar: `bash -c 'grep -Fq "refreshInFlight" apps/web/src/lib/auth/refresh-single-flight.ts && cd apps/web && npx jest --config jest.config.cts src/lib/auth/refresh-single-flight.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && grep -Fq "concurrent_401s_one_refresh" src/lib/auth/refresh-single-flight.spec.ts && echo SINGLE_FLIGHT_OK'` → exit 0, stdout `SINGLE_FLIGHT_OK`.
- [ ] **AC3 — No replay, no token echo, no refresh without the cookie. (R3)** Pass bar: `bash -c 'cd apps/web && npx jest --config jest.config.cts src/lib/auth/refresh.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && for c in no_replay_non_idempotent rehydrate_no_token_echo no_cookie_no_refresh; do grep -Fq "$c" src/lib/auth/refresh.spec.ts || exit 1; done && echo NO_REPLAY_OK'` → exit 0, stdout `NO_REPLAY_OK`.
- [ ] **AC4 — Rotation or reuse failure clears both cookies and returns to generic login. (R4)** Pass bar: `bash -c 'cd apps/web && npx jest --config jest.config.cts src/lib/auth/refresh.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && grep -Fq "rotation_failure_clears_both" src/lib/auth/refresh.spec.ts && echo FAILURE_CLEAR_OK'` → exit 0, stdout `FAILURE_CLEAR_OK`.
- [ ] **AC5 — Sign-out clears both cookies, reaches Core revoke, and uses narrow copy. (R5)** Pass bar: `bash -c 'cd apps/web && npx jest --config jest.config.cts src/app/auth/signout.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && for c in signout_clears_both_and_revokes disclosure_signed_out_only; do grep -Fq "$c" src/app/auth/signout.spec.ts || exit 1; done && test -f src/app/auth/signout.ts && ! grep -rniE "now safe|no longer has access" src/app/auth/ && echo SIGNOUT_OK'` → exit 0, stdout `SIGNOUT_OK`; at cut RED because the sign-out spec and client are absent (§2a), and the disclosure negative now scans the real `src/app/auth/` surface rather than a nonexistent post-`cd` path.
- [ ] **AC6 — CRK memory-only citation span still holds. (R5)** Pass bar: `bash -c "awk 'NR>=152 && NR<=157 { printf \"%s \", \$0 } END { print \"\" }' apps/web/src/lib/crk/handoff.ts | grep -q 'never.*persisted' && echo PASS"` → exit 0, stdout `PASS`. This is the exact check from [ADR-017b's Enforcement surfaces](../adr/ADR-017b-remembered-session-continuity.md#enforcement-surfaces).
- [ ] **AC7 — `TestStepUpRequiredForConsentPayment` and `TestRateLimitReturnsGeneric` exist and pass. (R6)** Pass bar: `bash -c 'grep -rFq "TestStepUpRequiredForConsentPayment" apps/core/ && grep -rFq "TestRateLimitReturnsGeneric" apps/core/ && cd apps/core && go test ./... -run "^(TestStepUpRequiredForConsentPayment|TestRateLimitReturnsGeneric)$" -count=1 -v 2>&1 | awk "/^--- PASS: TestStepUpRequiredForConsentPayment/{a=1} /^--- PASS: TestRateLimitReturnsGeneric/{b=1} END{exit !(a&&b)}"'` → exit 0 with stdout empty; either test absent or failing exits 1. The existence greps are recursive: bare `grep -Fq NAME apps/core/` exits 2 ("Is a directory") even when a matching file exists, so the original bar could never go green; at cut the recursive form exits 1 because both tests are absent. Both are named at TKT-070:468 — RED by deliverable absent under §2a.
- [ ] **AC8 — No step-up/limiter bypass and no device fingerprint, IP or UA authz input. (R6)** Pass bar: `bash -c 'cd apps/web && npx jest --config jest.config.cts src/lib/auth/refresh.spec.ts --silent 2>&1 | awk "/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {f=1} END{exit !f}" && grep -Fq "remember_no_stepup_bypass" src/lib/auth/refresh.spec.ts && ! grep -rniE "userAgent\(|fingerprint|clientIP" src/lib/auth/refresh-single-flight.ts src/app/auth/signout.ts && echo NO_BYPASS_OK'` → exit 0, stdout `NO_BYPASS_OK`.
- [ ] **AC9 — Composed evidence token is pasted at close. (R7)** Pass bar: after AC1–AC8 and AC10–AC11 are green, append the exact line `- Evidence: COMPOSED_416D_OK <sha>` (7–40 lowercase hex close-commit SHA, parent R6 form) to `tmp/tkt-416d/composed-evidence.txt` and to this ticket's `## Verification`, then run `bash -c 'awk "/^## Verification/{v=1;next} /^## /{v=0} v" docs/tickets/TKT-416d-single-flight-refresh-and-signout.md | grep -Eq "^- Evidence: COMPOSED_416D_OK [0-9a-f]{7,40}$" && echo TOKEN_416D_PRESENT'` → exit 0, stdout `TOKEN_416D_PRESENT`. A bare token anywhere in the section (including this ticket's owed-evidence table) does not satisfy the bar: the old section-scoped bare-token grep exited 0 at cut, so it is replaced by the parent strict evidence-line form, which exits 1 at cut with no evidence line — RED by deliverable absent under §2a.
- [ ] **AC10 — Scoped gates are green. (R1–R6)** Pass bar: `bash -c 'cd apps/web && npx tsc --noEmit -p tsconfig.json && npx eslint src/lib/auth/refresh-single-flight.ts src/lib/auth/refresh.spec.ts src/app/auth/signout.ts src/app/auth/signout.spec.ts && cd ../../apps/core && go vet ./... && echo GATES_OK'` → exit 0, stdout `GATES_OK`.
- [ ] **AC11 — Revoke reaches Core through the BFF route; the Gateway never initiates it. (R5)** Pass bar: `bash -c 'test -f apps/web/src/app/api/auth/revoke/route.ts && grep -Eq "(authRevoke|gatewayBase\(\)|/api/v1/auth/revoke)" apps/web/src/app/api/auth/revoke/route.ts && test -f apps/web/src/app/auth/signout.ts && grep -Fq "/api/auth/revoke" apps/web/src/app/auth/signout.ts && ! grep -rniE "(authRevoke|/api/v1/auth/revoke)" apps/web/src/app/auth/signout.ts && ! grep -rniE --include="*.ts" "(setInterval|setTimeout|schedule).{0,40}[Rr]evoke|[Rr]evoke.{0,40}(setInterval|setTimeout|schedule)" apps/gateway/src/auth/ && echo REVOKE_VIA_BFF_OK'` → exit 0, stdout `REVOKE_VIA_BFF_OK`. The BFF route must exist and forward through the Gateway proxy, the browser client must call that route (not the Gateway-only `authRevoke` client or `/api/v1/auth/revoke`), and no Gateway auth timer or scheduler may initiate a revoke; this is the source-level carrier for the accepted ADR-017b D5 BFF→gateway→Core pin. At cut RED: the BFF route and sign-out client are absent (§2a), and `apps/web/src/app/api/auth/revoke/route.ts` does not exist in the tree.

## Verification

Commands run and their evidence. At cut (executed 2026-11-29 at HEAD `562ee6867`, after this fix): AC6 exits 0 with `PASS` — the genuine ADR-017b CRK citation invariant; AC1, AC3, AC4, AC5, AC7, AC8, AC9 and AC11 exit 1 because their deliverables are absent under §2a; AC2 and AC10 exit 2 for the same reason (the missing `refresh-single-flight.ts` makes `grep` report "No such file or directory" and `eslint` report "No files matching the pattern"), not because of a broken bar. Before this fix AC7 exited 2 (a bare `grep -Fq` on a directory) and AC9 exited 0 with `TOKEN_416D_PRESENT` (the owed-evidence row itself supplied the bare token), so the blanket "nothing is green" claim was false in both directions; see the appended decision row. No box is ticked and no evidence line is pasted.

| AC | Owner | Command | Owed evidence at close |
| -- | ----- | ------- | ---------------------- |
| AC1–AC6, AC8 | frontend-qa | the exact bars in the AC lines | exit + stdout pasted verbatim, including `Tests:` lines with nonzero passed counts |
| AC7 | backend-qa | the two named Go tests | exit 0, both `--- PASS` lines present |
| AC9 | frontend-dev | section-scoped exact `- Evidence: COMPOSED_416D_OK <sha>` line grep | exit 0, stdout `TOKEN_416D_PRESENT`; a bare token in this table or a note does not satisfy |
| AC10 | frontend-qa / frontend-lead | `tsc` + scoped `eslint` + `go vet` | exit 0, stdout `GATES_OK` |
| AC11 | frontend-lead / frontend-qa | BFF revoke route + client call + gateway-never-initiates source greps | exit 0, stdout `REVOKE_VIA_BFF_OK` |
| Static + review | frontend-lead | `npx tsc --noEmit`, `npx eslint <paths>`, code review | exit 0; grade `A`/`A+` with seven criteria in `## Audit` |

A bare jest or Go exit 0 is not a pass bar: an empty `-run` or `-t` selection exits 0 on this tree, so each bar requires actual `--- PASS` / `Tests: N passed` evidence.

### Delivery-time bars (2026-11-29)

Executed verbatim from the ticket's 11 pass bars by the `frontend-dev` implementer at implementation HEAD `6cd5a6422d8681b73c890be653635f6357c5b7c7`. AC6 is the genuine ADR-017b CRK citation invariant (green). AC9 stays RED/OWED by design: close-time composed evidence is not fabricated by the implementer. No AC box is ticked, no status flipped, no composed-evidence line pasted.

| Bar | Exit | Stdout |
| --- | ---- | ------ |
| AC1 — expiry-only trigger | 0 | `EXPIRY_ONLY_OK` |
| AC2 — single-flight | 0 | `SINGLE_FLIGHT_OK` |
| AC3 — no replay / no token echo | 0 | `NO_REPLAY_OK` |
| AC4 — failure clears both | 0 | `FAILURE_CLEAR_OK` |
| AC5 — sign-out + narrow copy | 0 | `SIGNOUT_OK` |
| AC6 — CRK memory-only citation | 0 | `PASS` |
| AC7 — two named Core tests | 0 | *(empty — both `--- PASS:` lines present)* |
| AC8 — no bypass / no device authz input | 0 | `NO_BYPASS_OK` |
| AC9 — composed evidence line | 1 | *(empty — owed at close, not fabricated at delivery)* |
| AC10 — scoped tsc + eslint + go vet | 0 | `GATES_OK` |
| AC11 — revoke via BFF, gateway never initiates | 0 | `REVOKE_VIA_BFF_OK` |

Supporting gates at the same state: the three web jest specs pass (`refresh.spec.ts` 9 passed, `refresh-single-flight.spec.ts` 2 passed, `signout.spec.ts` 3 passed; 0 failed); `npx tsc --noEmit -p apps/web/tsconfig.json` exit 0; scoped `npx eslint` over all six touched TS paths exit 0 (the three spec files are covered by the TKT-416d entry in the root `projectService: false` narrow list, the established TKT-416c pattern); `go vet ./...` from `apps/core` exit 0; `gofmt -l` over `apps/core/internal/authz/session_continuity_bypass_test.go` empty; no numeric TTL/duration literal and no timer in any changed implementation file. `node scripts/gate-doc-integrity.mjs --quiet` → `REGRESSION=0`, `VERDICT: PASS`. No AC box ticked, no status flipped, no composed-evidence line pasted.

## Audit (QA result + close-out, binding on new tickets)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-416d)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-416d-single-flight-refresh-and-signout.md | 2026-11-29 | <short SHA> |

## Risks / open questions

- **TTL numbers BLOCKED by both owners.** [TKT-239](TKT-239-jwt-validator-rotation-rehearsal.md) and [TKT-243](TKT-243-enrollment-revocation-sizing.md) are the evidence prerequisites; a lettered ADR-017 sibling (architect-authored, reviewed, user-accepted) ratifies values. This client pins no duration and the one-access-TTL residual window is disclosed in copy, not quantified here.
- **ADR-023 Valkey promotion.** No cache key is written; promotion needs the four conditions and a lettered amendment.
- **Formal SESSION timing pin.** No propagation number is assumed by the client; failure is handled by clearing cookies and returning to login.
- **TLS transport auth (ADR-042).** No non-local deployment; all bars are hermetic.
- **Cross-tab single-flight residual.** The chosen per-tab lock cannot coalesce 401s across browser tabs, and a per-instance BFF lock would not coalesce across replicas; both are disclosed here with the reasoning in the Decision log. Revisit when a shared cross-tab seam is ruled.
- **Named tests absent at cut.** `TestStepUpRequiredForConsentPayment` and `TestRateLimitReturnsGeneric` are named by the ADR/TKT-070 but not present in `apps/` at cut; AC7 is RED by design and the implementer must land or wire them, with the owning lane recorded in the Files touched record.
- **Dispatch.** Pre-flight is owed before any dev lane starts; this cut changes no status beyond `draft`.
- **Advisory pre-flight follow-ups (recorded, non-blocking).** Three optional bars were recorded in the appended 2026-11-29 decision row instead of added: a child-level no-numeric-TTL bar (parent AC8 already owns the family invariant, and a second green-at-cut bar would obscure the per-bar accounting), a source-level grep for the literal `body.code === 'access_token_expired'` predicate (the implementation details pin the expression, not a local variable name), and extending the no-timer grep to all changed files (needs the final changed-file list, which only exists at close). Revisit at the next pre-flight pass; none is a dispatch gate.
