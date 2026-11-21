<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316af — Passport early-expiry defect: bind the ops session, cookies and mint TTL to the 7-day passport contract (child of TKT-316)

- **Type:** fix
- **Priority:** P2
- **Tags:** backend, security, frontend
- **Status:** draft
- **Responsible agent:** project-manager (cutter) — **dispatch owed to the user; nothing below dispatches at this HEAD**
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-22); (pending) backend-dev (ops session/cookies/endpoints + core mint); (pending) frontend-dev (refresh hook); (pending) backend-lead + security (seam review and custody ratification); (pending) testing + QA (suites, static gate, code review); (pending) team lead (close verdict)
- **Created:** 2026-11-22
- **Created at HEAD:** `565a2c2a6351b909c5003e175248b3e47a87ab31` (measured at cut)
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) — family governor
- **Linked ADRs:** [ADR-004b](../adr/ADR-004b-ephemeral-first-admin-scope.md) — accepted 2026-11-14 + the 2026-11-16 amendment at `:327-331` (persistent passport session; **TTL = the passport's own TTL, 7 calendar days from first-admin accept**, sliding on each authentic render; invalidated at `/complete`) · [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) — journey transport and session-bound route discipline
- **Depends on:** [TKT-316o](TKT-316o-ephemeral-passport-session.md) — `in-progress`; owns the passport substrate (record shape, RPC family, spent-invite guard, `M-Refresh-Discipline` snapshot semantics). This ticket consumes that substrate; it does not re-cut it.
- **Linked sessions:** `docs/sessions/2026-11-21.md` + `docs/sessions/2026-11-22.md`

> **Priority justification (P2).** The live first-admin walk is broken: the user is bounced to `/accept/invite` mid-walk well before the passport's 7-day TTL, while the durable passport row is still alive. No exploit and no data loss are observed (not P1), but every resumable walk is affected and the live-proof lane cannot pass until the session layer honors the passport contract (not P3+).

## Goal

When this ticket closes, a first-admin passport-backed session lives for the passport's full 7-day TTL from accept and slides on each authentic wizard render, so the walk is never cut short by a 30-minute in-memory session, a frozen resume cookie, a missing CSRF cookie, a fail-silent client refresh, or a shortened mint TTL. Concretely: a live passport row and the browser credential that consumes it expire together, and the only "expiry" the user can hit is a genuinely dead, expired or invalidated passport — which still fails closed to the one generic denial with no oracle leak.

## Requirements

- **R1 — The ops session expiry is passport-bound, never wall-clock-bound.** At every mint **and** every rehydration, `AdminSessionEntry.ExpiresAt` must equal the live passport's remaining validity (`passportExpiresAt`), never `now + SessionLifetime` (the 30-minute default). The session must neither outlive nor be cut short relative to the live passport. Fail-closed: absent, malformed or already-expired passport remaining TTL admits no session and yields the one generic denial. Supersedes: none (this *enforces* ADR-004b `:327-331`; it narrows no accepted pin).
- **R2 — The resume cookie's MaxAge tracks the passport TTL and is re-emitted on refresh.** The passport resume cookie's `MaxAge` must be derived from `passportExpiresAt - now` at mint and must be re-appended on every successful refresh, so a slid passport never leaves a stale cookie that expires earlier than the passport it represents. Supersedes: none.
- **R3 — Every session-bound resume leg pairs the session cookie with the CSRF cookie.** Any endpoint that re-attaches a session (repeat-invite resume, consumed-invite resume) must append both the session cookie and the CSRF cookie, byte-matching the accept path's pair. The first session-bound POST after a resume must not fail CSRF. Supersedes: none.
- **R4 — Client refresh is fail-loud and reload-safe.** A missing CSRF token must not silently suppress the refresh on page load or reload; the refresh must issue through a path that works on a cold reload (GET pre-step or proxy-safe route), failures must be handled deterministically and observably (never fail-silent), and no unbounded silent retry loop is introduced. Supersedes: none.
- **R5 — Core mints the full 7-day passport TTL from accept.** `lifetimeSeconds` at mint must be the full 7 calendar days (604800 s), not `time.Until(invite.ExpiresAt)` (remaining invite TTL). The spent-invite guard and TKT-316o's `M-Refresh-Discipline` snapshot semantics must be preserved byte-for-behavior; refresh slides by the full pinned value. Supersedes: none (this *restores* ADR-004b `:328`/`:331`; it amends no pin).
- **R6 — No-oracle and fail-closed discipline is preserved.** Every refuse path (expired passport, unknown token, cross-org hash, missing venue) yields the one generic denial byte-identical to pre-change behavior; no new authz class leak, no token, invitee email or PII in logs. Supersedes: none.
- **R7 — Venue, wire and traceability discipline.** All venue proofs run on pgtest port **15432 only**, never 5432, never production; `.env` is untouched; no ops production binary or deploy/state change without the user's explicit word; every landing commit carries `Refs: TKT-316af`. Supersedes: none.

## Background / context

Measured by the explore lane and re-verified by the Supervisor with executed commands (recorded here as **evidence**, not as claims to re-derive):

- **The durable passport row is ALIVE.** In `tenant_vvvvvvvvvvvvvvvvvvvv.first_admin_passports`: `expires_at=2026-11-28`, `invalidated_at` null, refreshed at least once. No row expiry was observed. The "expiry" the user reports is a **401 → `/accept/invite` redirect** (`apps/admin/src/lib/session-error.ts:62-73`), not a dead passport row.
- **The ops SESSION ignores the passport TTL (primary cause).** `apps/ops/AdminEdge/AdminSessionStore.cs:150` sets `ExpiresAt = now.Add(SessionLifetime)` (default 30 minutes from `AdminEdgeOptions.cs:100`), even though `passportExpiresAt` is passed in at `:136` and `:153` as an informational mirror. Rehydrated sessions inherit the same 30 minutes.
- **The resume cookie is frozen at accept.** `AdminSessionCookies.cs:81-92` sets `MaxAge = passportExpiresAt - now` (7 days from accept) and never re-appends it on refresh; `TenantJourneyEndpoints.cs:724-736` returns JSON only on refresh, with no `AppendPassportResume`.
- **The resume seam omits the CSRF cookie.** `TenantJourneyEndpoints.cs:1115` appends only the session cookie on repeat-invite resume; the accept path pairs it with `AppendCsrf` at `:1379`. The first session-bound POST after resume fails CSRF.
- **Client refresh can silently not fire.** `apps/admin/src/lib/use-passport-refresh.ts:99`: `attachCsrfToken(...) === null` means no POST is issued at all — fail-silent, no retry.
- **A separate genuine contract deviation.** `apps/core/internal/passport/passport.go:290` mints `lifetimeSeconds = time.Until(invite.ExpiresAt)` (remaining invite TTL), not a fresh 7 days from accept. The live row shows `lifetime_seconds=587910` (4h41m short of 604800). Refresh slides by the shortened value. ADR-004b `:328`/`:331` rules 7 days from accept; the spent-invite guard at `:291-294` and TKT-316o's `M-Refresh-Discipline` snapshot semantics must survive the fix.
- **A separate defect is recorded as a risk, not as this ticket's scope:** one vvv passport row has `walk_positions.step='complete', index=17` yet `invalidated_at IS NULL` and was refreshed afterwards — a "passport survives `/complete`" defect.

This ticket is a **sibling** of TKT-316o by the user's 2026-11-22 ruling "Passport cut as sibling in 316": the early-expiry defect gets its own fix lane, not an expansion of the in-progress TKT-316o build.

## Scope

- In scope — exactly these layers:
  1. Ops session expiry: `AdminSessionStore.cs` mint + rehydration (`ExpiresAt` from passport remaining TTL).
  2. Ops cookies: `AdminSessionCookies.cs` (`MaxAge` from passport remaining TTL; re-emit on refresh) and the refresh endpoint's cookie re-append.
  3. Resume seam CSRF: `TenantJourneyEndpoints.cs` repeat-invite resume appends the CSRF cookie alongside the session cookie.
  4. Client refresh: `use-passport-refresh.ts` reload-safe, fail-loud refresh path.
  5. Core mint TTL: `passport.go` full 7-day `lifetimeSeconds`, with the spent-invite guard and `M-Refresh-Discipline` snapshot semantics preserved.
  6. Tests for each layer, venue proofs on 15432, and a live re-drive once the user authorizes an ops binary reload and any wire reset.
- Out of scope / non-goals:
  - **The passport substrate itself (TKT-316o)** — record shape, RPC family, `M-Refresh-Discipline` semantics, spent-invite guard design, D3 invalidation at `/complete`. Consumed, never re-cut.
  - **The "passport survives `/complete`" defect** — recorded in Risks; a separate ticket is owed if the user rules it.
  - **Schema / migrations / proto** — no new table, column, migration or wire message is cut here.
  - **AADRs / ADR text** — no ADR is authored or amended here; ADR-004b and ADR-041 are consumed as accepted pins.
  - **Ops production binary / deploy / state changes** — require the user's explicit word (see Prerequisites).
  - **The frozen web lane, `apps/web` and the gateway** — untouched.

### Interface boundaries (which half is whose)

- **TKT-316o passport substrate:** TKT-316o owns the record, RPC family, spent-invite guard and `M-Refresh-Discipline` snapshot semantics. This ticket's only substrate change is the **mint `lifetimeSeconds` value** (`passport.go:290`) plus consuming the already-passed `passportExpiresAt` mirror as authoritative for the session/cookie TTL. No substrate contract is redefined here.
- **ADR-004b session contract:** this ticket is the consumer that makes the ops session and cookies honor the pin; the pin itself and its D1/D3/D5 clauses are owned by the ADR and are not edited.
- **Ops binary reload / wire resets:** owned by the user; this ticket records the STOP line and never performs a reload or reset itself.

## Reproduction

**User-reported symptom (verbatim):** "passport still expires early not at TTL".

**Contract:** ADR-004b 2026-11-16 amendment (`:327-331`) + TKT-316o — 7 calendar days from accept, sliding on every authentic wizard render.

**Steps to reproduce (live walk, as re-driven by the explore lane and Supervisor):**

1. Accept a first-admin invite for the vvv tenant; start the wizard.
2. Leave the wizard idle for more than 30 minutes but less than the passport TTL (row `expires_at=2026-11-28`, `invalidated_at` null, refreshed at least once).
3. Re-enter / reload a wizard step; observe the browser credential the walk runs on.

**Expected:** the walk continues — the passport-backed session is valid for the passport's remaining 7-day TTL and slides on the authentic render; no 401 before the passport is genuinely dead.

**Actual (the contradiction):** the durable passport row is still ALIVE, yet the browser is redirected 401 → `/accept/invite` via `session-error.ts:62-73`. The ops session expired at 30 minutes (`AdminSessionStore.cs:150`), the resume cookie was frozen at accept (`AdminSessionCookies.cs:81-92`, `TenantJourneyEndpoints.cs:724-736`), the resume leg omitted CSRF (`TenantJourneyEndpoints.cs:1115`), the client refresh can silently not fire (`use-passport-refresh.ts:99`), and the passport mint itself carried a shortened `lifetime_seconds=587910` (`passport.go:290`).

**Reproduces on:** HEAD `565a2c2a6351b909c5003e175248b3e47a87ab31`, live walk against pgtest `:15432`, tenant `vvvvvvvvvvvvvvvvvvvv` (residue also on ggwp); evidence from the explore lane + Supervisor re-verification with executed commands, recorded in Background and in `docs/sessions/2026-11-21.md` / `2026-11-22.md`.

**The fix** — scoped and narrow, one defective path per layer, with `file:line` in **Implementation details** below (session expiry, cookie MaxAge/re-emit, resume CSRF pair, reload-safe refresh, full-TTL mint). The line count over production paths will exceed 5 and the change touches auth/session and TTL/wire-adjacent code, so the full QA code review (`A` floor) is mandatory at close.

## Implementation details

The details this ticket commits to, with the fix locations (all verified present at cut):

- **`apps/ops/AdminEdge/AdminSessionStore.cs:150`** — replace `ExpiresAt = now.Add(SessionLifetime)` with the passport's remaining validity. `passportExpiresAt` is already passed at `:136` and `:153` as an informational mirror; promote it to the authoritative expiry for both mint and rehydration (`AdminSessionEntry.ExpiresAt = passportExpiresAt`). Fail-closed when that value is absent or in the past.
- **`apps/ops/AdminEdge/AdminSessionCookies.cs:24` and `:81-92`** — derive `MaxAge` from `passportExpiresAt - now` and expose a re-emit path so a refreshed passport re-appends the resume cookie with the slid expiry (no frozen 7-day-from-accept cookie).
- **`apps/ops/AdminEdge/TenantJourneyEndpoints.cs:724-736`** — the refresh response currently returns JSON only; re-append the passport resume cookie (via the `AdminSessionCookies` re-emit path) on every successful refresh.
- **`apps/ops/AdminEdge/TenantJourneyEndpoints.cs:1115`** — the repeat-invite resume appends only the session cookie; pair it with `AppendCsrf`, matching the accept path's pair at `:1379`.
- **`apps/admin/src/lib/use-passport-refresh.ts:99`** — `attachCsrfToken(...) === null` currently means no POST at all. Make a cold reload still refresh through a GET pre-step or proxy-safe path that re-establishes the CSRF token before the refresh POST; handle failure deterministically and observably; no unbounded silent retry.
- **`apps/core/internal/passport/passport.go:290`** — replace `lifetimeSeconds = time.Until(invite.ExpiresAt)` with the full 7-day TTL (604800 s) from accept. Preserve the spent-invite guard at `:291-294` and TKT-316o's `M-Refresh-Discipline` snapshot semantics (the refresh UPDATE still slides by the snapshotted `lifetime_seconds`; only the snapshotted value changes). No proto, schema or RPC-shape change.
- **Open at dispatch, never invented here:** the exact seam shape for the reload-safe CSRF pre-step (GET pre-step vs proxy-safe route), and whether the rehydrated session's `ExpiresAt` is clamped by any additional ops hold-down — both are owner-ruled at dispatch (backend-lead + security), not left to the implementer's discretion.

## Prerequisites

- **Venue:** pgtest Postgres on port **15432** only (`CSPRNG_RLS_TEST_DATABASE_URL` where an RLS posture is exercised), never 5432, never production; probe 15432 before concluding it is down (pod-scheduling, not venue existence). The venue is assert-before-use, never assumed.
- **Ops reload / wire resets — STOP LINE:** a live re-drive of the fixed binary requires reloading the running ops process and may require resetting wire/session state. **The lane does not start, stop, reload or reset any service, process or wire state.** Before the live re-drive AC, record the missing path and **STOP**; the user must give the explicit word for any ops binary reload, wire reset or venue wipe. Never improvise access, never touch a shared venue or the durable cluster as a fallback.
- **No new venue, role, database or port is provisioned by this ticket.**

## Plan

1. Pre-flight promotion loop (two read-only lanes, every AC pass bar executed; fix → re-review until ACCEPT, max 10 passes) before any implementation is dispatched — standing draft-ticket rule (TKT-258). ACs stay unticked at cut.
2. Backend slice: bind ops session expiry + cookie MaxAge/re-emit and resume CSRF pair (backend-dev, `Refs: TKT-316af`); core mint full-TTL change with guard/snapshot preserved (backend-dev).
3. Frontend slice: reload-safe, fail-loud refresh hook (frontend-dev, `Refs: TKT-316af`).
4. Tests: unit/integration tests per layer on 15432 plus a client refresh test; live re-drive only after the user's reload/reset word (see Prerequisites).
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suites with coverage, run static analysis (`go vet ./...` in `apps/core`; TS typecheck/eslint for the admin hook; `dotnet build` for ops), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. The >5-line, auth/TTL scope makes the full review mandatory.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed with `Refs: TKT-316af`, QA + doc-integrity green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. Append-only: new dated rows supersede, never rewrite.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-22 | **Cut as `TKT-316af` — the passport early-expiry defect as a sibling of TKT-316o; draft at cut; dispatch owed to the user** | The user ruled verbatim 2026-11-22: "Passport cut as sibling in 316". The early-expiry symptom is a distinct fix lane with its own close bar, so it gets its own lettered sibling, not an edit to TKT-316o. Priority P2 because the live walk is broken. | Expanding TKT-316o in place (rejected — see sibling-vs-expansion row); cutting a new top-level ticket outside the 316 family (rejected — the user named 316 as the parent); dispatching at cut (rejected — dispatch is the user's separate word). |
| 2026-11-22 | **Diagnosis: the reported "expiry" is a session-layer 401, not a dead passport row; primary cause is the 30-minute ops session ignoring passport TTL, with four secondary layers and one core mint deviation** | Explore lane + Supervisor re-verification with executed commands: the vvv passport row is alive (`expires_at=2026-11-28`, `invalidated_at` null, refreshed), while `AdminSessionStore.cs:150` expires the session at `now.Add(SessionLifetime)` (30 min) and passes `passportExpiresAt` only as a mirror; the resume cookie is frozen at accept; the resume leg omits CSRF; the client refresh can fail silently; `passport.go:290` mints a shortened `lifetime_seconds=587910`. Fixing only the visible 401 would leave the cause in place (a symptom patch), so every layer is in scope. | Treating this as a pure client-side redirect bug (rejected — the session layer is authoritative and the cause survives); treating the alive row as proof there is no bug (rejected — the user's walk is broken); expanding into the `/complete`-survives defect (rejected — separate defect, recorded as risk). |
| 2026-11-22 | **Sibling, not a TKT-316o expansion — one ticket, one lane, one close bar** | TKT-316o is `in-progress` with a landed build and its own A-floor review history (custody rework, `M-Refresh-Discipline`, D3 invalidation). This fix spans three runtimes (C# ops, TS admin, Go core) and five files with a distinct reproduction and close bar; folding it into 316o would widen an in-flight build, re-enter its review, and blur attribution. A sibling keeps the defect traceable and independently gateable. | Folding into TKT-316o (rejected — in-flight, separate close bar, would re-enter its A-floor review); folding into a web/gateway lane (rejected — wrong locus); leaving it un-ticketed (rejected — ticket-first rule). |
| 2026-11-22 | **Evidence provenance: the verified findings are recorded as executed-command evidence, not claims to re-derive; uncertain items go to Risks for a live re-drive** | The diagnosis was already reproduced and re-verified; re-deriving it would duplicate work and risk drift. The items still open (which expiry the user hit, whether the resume cookie was held/sent, rehydration result, running binary contents, ggwp successor rows) are recorded in `## Risks / open questions` and are resolved by a live re-drive, not guessed at cut. | Re-running the whole diagnosis at cut (rejected — duplicate, no new information); asserting the uncertain items as facts (rejected — they are unverified). |

## Acceptance criteria

- [ ] **AC1 — Ops session expiry is passport-bound at mint (R1).** Pass bar: `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter PassportSessionExpiry_MintUsesPassportExpiresAt` exits 0; the new test asserts `AdminSessionEntry.ExpiresAt == passportExpiresAt` and that it is not `now + 30min`.
- [ ] **AC2 — Rehydrated session expiry is passport-bound (R1).** Pass bar: `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter PassportSessionExpiry_RehydrateUsesPassportExpiresAt` exits 0; assertion is on the rehydrated entry's `ExpiresAt`.
- [ ] **AC3 — Absent/expired passport TTL admits no session (R1, R6).** Pass bar: `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter PassportSessionExpiry_FailClosed` exits 0; response is the one generic denial, byte-identical to pre-change.
- [ ] **AC4 — Resume cookie MaxAge tracks passport TTL (R2).** Pass bar: `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter PassportResumeCookie_MaxAgeFromPassportTTL` exits 0; assertion is on the minted `Set-Cookie` `MaxAge`.
- [ ] **AC5 — Refresh re-appends the resume cookie (R2).** Pass bar: `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter PassportRefresh_ReAppendsResumeCookie` exits 0; assertion is a fresh `Set-Cookie` on the refresh response with the slid MaxAge.
- [ ] **AC6 — Resume leg pairs session and CSRF cookies (R3).** Pass bar: `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter RepeatInviteResume_AppendsCsrf` exits 0; assertion is both `Set-Cookie` headers on the resume response.
- [ ] **AC7 — First POST after resume passes CSRF (R3).** Pass bar: `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter FirstSessionBoundPostAfterResume_NoCsrf403` exits 0; the POST is accepted (no 403).
- [ ] **AC8 — Cold reload still issues a refresh without a CSRF token (R4).** Pass bar: `cd apps/admin && npx jest src/lib/use-passport-refresh.spec.ts -t reload` exits 0; with `attachCsrfToken` returning null the test asserts a refresh request is issued through the reload-safe path.
- [ ] **AC9 — Refresh failure is not fail-silent (R4).** Pass bar: `cd apps/admin && npx jest src/lib/use-passport-refresh.spec.ts -t failure` exits 0; a forced failure produces a deterministic, observable handling path and no unbounded retry.
- [ ] **AC10 — Core mints the full 7-day TTL (R5).** Pass bar: `cd apps/core && go test ./internal/passport/ -run 'TestMintUsesFullSevenDayTTL' -count=1` exits 0; **Existence assertion — the selected test must exist by name** (`cd apps/core && go test ./internal/passport/ -list 'TestMintUsesFullSevenDayTTL' | grep -c 'TestMintUsesFullSevenDayTTL'` → exit 0, output ≥ 1); assertion is `lifetime_seconds == 604800` at mint and the refresh slide uses that value.
- [ ] **AC11 — Spent-invite guard and refresh snapshot semantics preserved (R5).** Pass bar: `cd apps/core && go test ./internal/passport/ -run 'TestSpentInviteGuardPreserved|TestRefreshDisciplineSnapshotsPreserved' -count=1` exits 0; **Existence assertion — every test the `-run` pattern selects must exist by name** (`cd apps/core && go test ./internal/passport/ -list 'TestSpentInviteGuardPreserved' | grep -c 'TestSpentInviteGuardPreserved'` → exit 0, output ≥ 1; `cd apps/core && go test ./internal/passport/ -list 'TestRefreshDisciplineSnapshotsPreserved' | grep -c 'TestRefreshDisciplineSnapshotsPreserved'` → exit 0, output ≥ 1); the existing guard and snapshot suite remain green.
- [ ] **AC12 — No oracle / no PII in refuse and log paths (R6).** Pass bar: `git diff -- <ticket production paths> | grep -E 'Console\.(Write|Error)|logger\.' | grep -iE 'email|token'` exits 1 (zero matches) and the generic-denial byte assertion from AC3 holds.
- [ ] **AC13 — Venue and traceability discipline (R7).** Pass bar: `git grep -n '5432' -- <ticket test paths>` exits 1 (no hits), and `git log --format='%B' --grep='TKT-316af' | grep -c 'Refs: TKT-316af'` is greater than 0 for every landing commit.
- [ ] **AC14 — Live re-drive shows the walk alive through the TTL (R1, R2, R3, R4, R5).** Pass bar: after the user's explicit ops-reload/reset word (Prerequisites), re-drive invite → accept → walk with a 31-minute idle + reload → repeat-invite resume → first POST → `/complete` on pgtest `:15432` with the reloaded ops binary; record outputs showing no pre-TTL 401 to `/accept/invite` and that the session/cookie expire with the passport. This AC is gated on the user's reload word and is never run by the lane without it.

## Verification

Commands owed at close (run by implementer and re-run by closer):

```
dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter PassportSessionExpiry   → exit 0
dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter PassportResume          → exit 0
cd apps/admin && npx tsc --noEmit && npx jest src/lib/use-passport-refresh.spec.ts → exit 0
cd apps/core && go build ./... && go vet ./... && go test ./internal/passport/ -count=1 → exit 0
node scripts/gate-doc-integrity.mjs                                                → exit 0, REGRESSION 0
```

Scope note: `go vet ./...` runs inside `apps/core` (where `go.work` points); venue proofs use 15432 only; `.env` untouched; no ops production binary or deploy change without the user's word.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | Pre-flight promotion loop | owed before dispatch |
| (pending) | testing + QA | Suites with coverage + static gates | owed at close |
| (pending) | team lead | **Code review (QA stage) — grade A floor** | owed at close — never the implementer; >5 lines and auth/TTL scope make it mandatory |
| (pending) | devops-qa | **Doc-integrity gate (FINAL, read-only)** | owed at close — REGRESSION 0 required |
| (pending) | team lead | Close verdict + commit SHAs | owed at close — 100% ACs ticked, Status → done |

## Files touched (TKT-316af)

| File | Date | Commit |
| ---- | ---- | ------ |
| (draft cut — this file) | 2026-11-22 | (this commit) |

## Risks / open questions

- **Live-expiry ambiguity:** which expiry the user actually hit (dead DB row vs 401 redirect) — evidence points to the 401 redirect with the row alive, but a live re-drive must confirm.
- **Resume cookie handling:** whether the browser actually held `csprng.tenant.passport-resume` and sent it on the failing walk.
- **Rehydration result:** whether `FindLiveByTokenHashAsync` returned `Ok` on the failing path — rehydration logs nothing by design (`AdminEdgeMiddleware.cs:177-179`), so this needs the live re-drive.
- **Running binary:** whether the running ops binary contains `775bc87a` (the deployed revision question).
- **ggwp successor rows:** five successor-bind rows on ggwp could be resume testing or a dead-end loop — needs classification, not an assumption.
- **Separate defect (out of scope here):** one vvv passport row has `walk_positions.step='complete', index=17` with `invalidated_at IS NULL` and was refreshed afterwards — a "passport survives `/complete`" defect; a separate ticket is owed if the user rules it.
- **Reload-safe CSRF seam:** the exact GET pre-step vs proxy-safe route for `use-passport-refresh.ts:99` is owner-ruled at dispatch (backend-lead + security), not settled at cut.
- **Ops reload / wire resets:** require the user's explicit word before any live re-drive (Prerequisites STOP line).
