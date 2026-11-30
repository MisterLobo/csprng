<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Admin-surface middleware gates `/settings*` on a session-cookie name ops never sets — invite accept bounces to the accept page

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend, security
- **Status:** done
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** supervisor (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-lead (QA-stage review/closer, pending)
- **Created:** 2026-11-11
- **Linked sessions:** `docs/sessions/2026-11-11.md`

## Goal

An ops-issued admin-surface session cookie (`csprng.tenant.session` on the tenant origin, `csprng.admin.session` on the operator origin) satisfies the `apps/admin` middleware gate, so a browser that completed the invite-accept flow lands on the intended page (`/settings/tenant?slug=…`, or `/onboarding/organization` for first-admin invitees) instead of being redirected to `/accept/invite` with no token (where it renders the generic denial).

## Background / context

User report (2026-11-11): "new invite link sent → b2 admin opens link and accepts → redirects to the invite accept page with error instead of the intended page."

Verified in-tree at HEAD of 2026-11-11:

- The invite email links to `<tenant-origin>/accept/invite?token=<token>` on the admin surface ([`apps/core/cmd/admin/send_invite.go`](../../apps/core/cmd/admin/send_invite.go) help text; TKT-315 CLI).
- The accept page ([`apps/admin/src/app/accept/invite/page.tsx`](../../apps/admin/src/app/accept/invite/page.tsx)) calls `acceptAdminInvite` and pushes: `first_admin` → `/onboarding/organization`; otherwise → `/settings/tenant?slug=<tenant_slug>`.
- The middleware ([`apps/admin/src/middleware.ts`](../../apps/admin/src/middleware.ts)) session-gates `/settings*`, `/provisioning*`, `/tenant-onboard*` on the tenant origin via `request.cookies.has(sessionCookie)` where `sessionCookie = cookieNameForOrigin(origin, 'session')` ([`apps/admin/src/lib/origin.ts`](../../apps/admin/src/lib/origin.ts)).
- `origin.ts` defines `OPERATOR_COOKIE_PREFIX = 'csprng_admin_op_'` and `TENANT_COOKIE_PREFIX = 'csprng_admin_tenant_'` — so the gate reads **`csprng_admin_tenant_session`**.
- `apps/ops` — the service that creates the session at accept and sets the cookie — emits **`csprng.tenant.session`** (tenant) and **`csprng.admin.session`** (operator): [`apps/ops/AdminEdge/AdminSurfaceOrigins.cs`](../../apps/ops/AdminEdge/AdminSurfaceOrigins.cs) `OperatorSessionCookieName = "csprng.admin.session"`, `TenantSessionCookieName = "csprng.tenant.session"`, appended at [`apps/ops/TenantJourney/TenantJourneyEndpoints.cs`](../../apps/ops/TenantJourney/TenantJourneyEndpoints.cs) `AcceptInvitation`.
- No bridge exists: the browser path proxies `/v1/*` same-origin via Next.js rewrites with cookie names preserved ([`apps/admin/next.config.js`](../../apps/admin/next.config.js)); the `x-admin-session-cookie` response header the middleware sets is written NOWHERE else — `apps/ops` never reads it, and no other consumer exists (verified by corpus grep for `x-admin-session-cookie`: only the middleware and its specs reference it).

Net effect, unconditional and venue-independent (dev and prod, HTTP and HTTPS): the middleware never observes the accept-issued session cookie, redirects `/settings/tenant?slug=…` → `/accept/invite` (no query), and the accept page renders `GENERIC_ACCEPT_DENIAL`. This is exactly the reported symptom.

**TKT-330 correction (append-only row filed at cut, commit `9639c0ad`, then relocated from TKT-330's `## Audit` table to its `## Decision log` in the pre-flight fix pass):** TKT-330's premise text claims the middleware "requires `csprng.tenant.session` (middleware.ts:71-77)" — that is false in the tree (it requires `csprng_admin_tenant_session`). TKT-330's landed fixes (ops emits `tenant_slug`; frontend fails closed on a missing slug) are correct but do NOT stop the bounce; its AC6 was skipped, never verified, and the ticket remains open. The cookie-name mismatch is the remaining defect and this ticket owns it.

ADR-027 (ADR-027-b1-admin-surface-separation, D6(c)) requires distinct per-origin cookie namespaces but pins no literal names — so the two sides were each free to choose; they chose differently and never reconciled.

## Scope

- In scope:
  - `apps/admin/src/lib/origin.ts` — flip `OPERATOR_COOKIE_PREFIX` / `TENANT_COOKIE_PREFIX` (and the doc-comment namespace mentions) to the ops-canonical names (`csprng.admin.` / `csprng.tenant.`), or otherwise make `cookieNameForOrigin(origin, 'session')` return exactly what `apps/ops` emits.
  - `apps/admin/src/lib/origin.spec.ts` and `apps/admin/src/middleware.spec.ts` — fixture/expectation updates for the new names (specs assert namespace distinctness and the gate behavior; keep both).
  - TKT-330 correction row: filed at cut (`9639c0ad`) and relocated to TKT-330's `## Decision log` in the pre-flight fix pass. The implementer does NOT touch TKT-330 — this is already done; it is listed only so the record is complete.
  - `docs/tickets/README.md` index row for this ticket (landed at cut).
- Out of scope / non-goals:
  - No change to `apps/ops` (its names are the canonical ones — see Decision log). No rename of `AdminSurfaceOrigins`, no edit of ops tests, no change to `AdminSessionCookies`.
  - No change to CSRF cookie handling (`csprng.tenant.csrf` is already identical on both sides and is not part of this defect).
  - No UX work on the empty-state/bounce messaging, no login page work, no `x-admin-session-cookie` header redesign (the header stays as-is; its consumer story is unchanged — tracked as a follow-up only).
  - TKT-330 itself is not closed by this ticket; its AC6 fetch-level verification remains its own gate.

Boundary: this ticket owns the admin-surface half of the session-cookie contract (the middleware gate and the admin-side namespace constants). `apps/ops` owns the session store and the emitted names; this ticket consumes them as a fixed contract and is forbidden from moving them.

## Reproduction (bugfix tickets — REQUIRED)

**Expected:** after accepting a `b2.org_admin` invite on the tenant origin, the browser lands on `/settings/tenant?slug=<tenant_slug>` with the `csprng.tenant.session` cookie stored, and settings renders.

**Actual:** the browser lands on `/accept/invite` (no token query) rendering `GENERIC_ACCEPT_DENIAL` ("This invite is invalid, expired, or already used…").

**Where it reproduces:** by construction in the tree — it is a constant mismatch, not a runtime or configuration condition. It reproduces in every environment (dev and prod, plain HTTP and HTTPS) whenever the middleware's `/settings*` gate runs on the tenant origin, which is every accept-then-redirect following a successful accept. It does not depend on the `Secure` cookie posture (that is a separate, previously-ticketed contributor, TKT-330).

**Minimal in-tree proof (no services required):**
1. `grep -n "csprng_admin_tenant_" apps/admin/src/lib/origin.ts` → `csprng_admin_tenant_session` is the gate cookie.
2. `grep -n "TenantSessionCookieName" apps/ops/AdminEdge/AdminSurfaceOrigins.cs` → `"csprng.tenant.session"` is the emitted cookie.
3. The two strings differ; `middleware.ts:58-59` does `request.cookies.has(sessionCookie)`; no component of either app maps one name to the other.

## Implementation details

- Change exactly two constant values in `apps/admin/src/lib/origin.ts`:
  - `OPERATOR_COOKIE_PREFIX`: `'csprng_admin_op_'` → `'csprng.admin.'`
  - `TENANT_COOKIE_PREFIX`: `'csprng_admin_tenant_'` → `'csprng.tenant.'`
  - and the two doc-comment lines at `origin.ts:9` and `origin.ts:11` naming the namespaces.
- `cookieNameForOrigin(origin, 'session')` then yields `csprng.admin.session` / `csprng.tenant.session`, byte-identical to `AdminSurfaceOrigins.SessionCookieName(...)` in `apps/ops`.
- Update specs that embed the old names:
  - `origin.spec.ts` — the assertions compose from the exported constants (`origin.spec.ts:97-106`) and stay green through the flip unchanged. The single literal that goes red post-flip is `origin.spec.ts:111` — `expect(OPERATOR_COOKIE_PREFIX).toContain('op')`; adjust it to the new operator substring, e.g. `toContain('admin')`, preserving the assertion's namespace-separation purpose. Note: `origin.spec.ts:110` (`toContain('tenant')`) survives the flip.
  - `middleware.spec.ts` — the `OPERATOR_SESSION` / `TENANT_SESSION` fixtures compose from the exported constants (`middleware.spec.ts:51-52`) and need no hand-editing; verify by running the suite.
- Do NOT touch `apps/ops`. Do not rename `x-admin-session-cookie`. Do not add a cookie alias/bridge — one canonical name per origin, owned by ops.
- Verification that the flip is complete: `grep -rn "csprng_admin_" apps/admin/src` must return nothing (exit 1). (Untracked build output under `apps/admin/.next/` and repo-root `coverage/` may contain stale compiled copies of the old names — it is outside this bar and outside any commit; ignore it.)

## Plan

1. Flip the two constants + doc comments in `origin.ts`.
2. Update the two spec files; run the admin suite.
3. Grep-bar sweep for the old namespace across `apps/admin`.
4. Verify the already-filed TKT-330 `## Decision log` CORRECTION row (filed at cut in `9639c0ad`, relocated there in the pre-flight fix pass) is present and unedited — do NOT append a second row and do NOT touch TKT-330.
5. Gates: `npx jest` (cwd `apps/admin`), `npx tsc -p apps/admin/tsconfig.json --noEmit`, `cd apps/admin && npx eslint src/lib/origin.ts src/lib/origin.spec.ts src/middleware.spec.ts`, `node scripts/gate-doc-integrity.mjs`.
6. Team-lead (frontend-lead) QA-stage code review — this touches a session-perimeter gate (auth boundary), so the full seven-criterion review applies regardless of size (≥ A floor). Status `in-progress` → `qa` after dev lands, `done` after the review verdict.
7. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning |
| ---- | -------- | --------- |
| 2026-11-11 | Cut TKT-349 as a bugfix P1, separate from TKT-330 | The reported symptom "redirects to the invite accept page with error instead of the intended page" survives TKT-330's landed fixes: its premise misread the middleware (claimed `csprng.tenant.session`; tree requires `csprng_admin_tenant_session`), and its one fetch-level bar (AC6) was skipped for lack of a live token. The cookie-name mismatch is a distinct defect with a distinct fix and its own review bar; folding it into TKT-330 would widen that ticket's already-landed scope without a clean re-close. P1 because the invite-accept journey is fully broken on this leg (live-path correctness defect); not P0 — no breach, data loss, or money consequence. |
| 2026-11-11 | Flip the admin side to the ops-canonical names; do not touch `apps/ops` | (1) Ops is the session-store owner; its names are pinned by landed, passing tests (`AdminEdge.cs`, `SessionFixation.cs`, `TenantJourneyContract.cs`) and by TKT-330's AC6 (jar must contain `csprng.tenant.session`). (2) ADR-027 D6(c) requires only distinct per-origin namespaces; it pins no literal names, so nothing forbids convergence. (3) The admin-side flip is 2 constants + 2 doc lines + 2 spec files; the ops-side flip rewrites `AdminSurfaceOrigins`, ~6 ops test files, and TKT-330's AC6 text — strictly larger for zero behavioral gain. (4) `csprng.tenant.session` / `csprng.admin.session` are the names already observed in the field by every TKT-330 investigation. Rejected: emitting BOTH namespaces (bridge/alias) — two live names for one session doubles the fixation-gate surface and violates the one-name-per-origin rule; rejected: renaming in ADR-027 first — the ADR pins no names, so no ADR amendment is required to converge. |
| 2026-11-11 | TKT-330 gains an append-only correction row naming its false middleware premise; its Status/ACs are NOT edited by this ticket | Append-only rule: an existing row claiming the middleware requires `csprng.tenant.session` stays as written; a new dated row supersedes it by naming the false premise and pointing here. TKT-330's own AC6 remains its gate — this ticket does not tick it, and TKT-330 stays open. FILING RECORD: the row was first appended at cut (`9639c0ad`) into TKT-330's `## Audit` table by mistake (wrong table — the row is a decision record); the pre-flight fix pass relocated the identical row, unedited, into TKT-330's `## Decision log`. No prior TKT-330 row was edited at any point. |
| 2026-11-11 | Promotion pre-flight, pass 1: two read-only lanes returned HOLD (technical: B — one red-by-construction pinned eslint invocation + a phantom-literal spec description; lifecycle: four surgical text defects). All defects were in the ticket text, not in the direction; fix pass applied without changing scope, the flip direction, or any AC's meaning: (1) pinned eslint command in `## Verification` changed to the cwd form verified exit-0 (`cd apps/admin && npx eslint …`); (2) spec-file description corrected — assertions compose from the exported constants, only `origin.spec.ts:111` goes red post-flip; (3) phantom pre-declared TKT-330 append de-scoped — the correction row is filed and relocation-complete, implementer must not touch TKT-330; AC7 rewritten to a true bar (Decision-log row present + `git diff 9639c0ad..HEAD -- TKT-330-….md` shows the relocation only, no edits to pre-existing rows); (4) AC6 drops `TKT-330-*.md` from the landing allowed-touch set; (5) AC9's self-amendment clause struck — fixed bar; (6) `## Files touched` section added; (7) TKT-330 correction row relocated Audit→Decision log. Direction, scope boundary, and all ACs' meanings unchanged; ticket remains `draft` pending re-review | The HOLDs were verification-text and placement defects — fixing them in the ticket, rather than arguing with the lanes, keeps every AC mechanically true of the tree at dispatch time. The two landed defects vs the cut were mine (Audit-table placement; pinned command form), found by the lanes and corrected in the same pass |
| 2026-11-11 | Promotion draft -> open: technical ACCEPT (implementation-detail quality A- at HEAD `1c3b765e`, final re-review; A at the prior pass) and lifecycle ACCEPT at HEAD `1c3b765e`. Promotion pre-flight consumed three passes: pass 1 both lanes HOLD (fixed in `d56bd2f1`: pinned eslint cwd form verified exit 0, spec-file description corrected to the constant-composition truth — sole red literal `origin.spec.ts:111`, phantom pre-declared TKT-330 append de-scoped, AC7/AC6/AC9 text corrected, `## Files touched` added, TKT-330 correction row relocated verbatim Audit→Decision log); pass 2 technical ACCEPT / lifecycle one-step fix (append template-mandated Lead close-out step 7, `598d9133`); pass 3 both ACCEPT (`1c3b765e` tree). Two session-format defects found and repaired in place (ghost truncated pass-2 fragment removed in place with an appended format-correction section; SHA-fill cell completed). Non-blocking observations absorbed here: N1 (AC2"s evidence pointer overstates spec output as proof of literal composition — the first clause of AC2 (the `origin.ts` literals) is the load-bearing evidence), N2 (`1c3b765e` now pinned in `## Files touched`), N3 (Goal"s `or /onboarding/organization` phrasing — that leg is never session-gated and lands today), O2 (this row is that record), O4 (bare-id cross-references kept per corpus practice; append-only records not rewritten to links). No scope, direction, or AC-meaning change since the cut; no AC ticked; ticket was `draft` throughout the pre-flight | Promoting on two ACCEPTs records that scope, bars, method and lifecycle are dispatch-ready; the pre-flight loop did its job twice on this ticket (each HOLD named a defect that is now fixed in the tree) — recording it keeps the 10-pass cap accounting honest |
| 2026-11-11 | Implementation landed (frontend-dev): flipped `OPERATOR_COOKIE_PREFIX` → `'csprng.admin.'` and `TENANT_COOKIE_PREFIX` → `'csprng.tenant.'` in `apps/admin/src/lib/origin.ts` (+ the two doc-comment namespace mentions at :9/:11); `origin.spec.ts:111` `toContain('op')` → `toContain('admin')`; `middleware.spec.ts` untouched (fixtures compose from the exported constants, suite green as-is); `apps/ops` untouched; `x-admin-session-cookie` not renamed; no alias/bridge added. Gates on executed evidence: grep-bar exit 1; jest exit 0 (8 suites / 90 tests); tsc exit 0; eslint exit 0; doc-integrity `--quiet` REGRESSION=0. Status `open` → `in-progress` (NOT `done` — AC9 code review is frontend-lead's bar). AC1–AC8 ticked; AC9 intentionally unticked | The flip makes `cookieNameForOrigin(origin, 'session')` byte-identical to the names `apps/ops` emits at accept time (`csprng.admin.session` / `csprng.tenant.session`), which was the pinned direction from the cut. Only the one literal the pre-flight predicted went red (`origin.spec.ts:111`); every other assertion composes from the exported constants and stayed green unedited, confirming the pin. Nothing red at any gate, so no stop-and-report was triggered |

## Acceptance criteria

- [x] AC1 — `grep -n "csprng_admin_" -r apps/admin/src` exits 1 (no occurrence anywhere, production or spec). Executed 2026-11-11: `grep -rn "csprng_admin_" apps/admin/src; echo "exit=$?"` → `exit=1`.
- [x] AC2 — `apps/admin/src/lib/origin.ts` defines `OPERATOR_COOKIE_PREFIX = 'csprng.admin.'` and `TENANT_COOKIE_PREFIX = 'csprng.tenant.'`; `cookieNameForOrigin('tenant', 'session') === 'csprng.tenant.session'` and `cookieNameForOrigin('operator', 'session') === 'csprng.admin.session'` (proved by `origin.spec.ts` output, pasted in Verification). Executed 2026-11-11: constants flipped; jest suite green (90/90), the `per-origin cookie namespaces` describe block asserts the composed names.
- [x] AC3 — `npx jest` (cwd `apps/admin`) exits 0; output pasted in Verification showing the middleware suite green, including a test asserting the tenant `/settings/tenant` request with a `csprng.tenant.session` cookie does NOT redirect (or the suite's equivalent gate assertion updated to the new name). Executed 2026-11-11: exit 0, 8 suites / 90 tests passed; `middleware.spec.ts` untouched (fixtures compose from the exported constants); `uses the tenant session cookie name, never the operator one` green.
- [x] AC4 — `npx tsc -p apps/admin/tsconfig.json --noEmit` exits 0. Executed 2026-11-11: exit 0.
- [x] AC5 — `npx eslint` on every touched path exits 0 (production and spec). Executed 2026-11-11: `cd apps/admin && npx eslint src/lib/origin.ts src/lib/origin.spec.ts src/middleware.spec.ts` → exit 0.
- [x] AC6 — `git diff --name-only` for the landing commit(s) touches ONLY `apps/admin/src/lib/origin.ts`, `apps/admin/src/lib/origin.spec.ts`, `apps/admin/src/middleware.spec.ts` (if needed), `docs/tickets/README.md`, `docs/tickets/TKT-349-*.md`, and `docs/sessions/2026-11-11.md` — nothing under `apps/ops/`, nothing else. (TKT-330 is NOT in the allowed set — its correction row was filed at cut and relocated in the pre-flight fix pass, both complete.) Landing commit(s) carry only `apps/admin/src/lib/origin.ts`, `apps/admin/src/lib/origin.spec.ts`, `docs/tickets/TKT-349-*.md`, `docs/sessions/2026-11-11.md` — verified post-commit with `git show --name-only`.
- [x] AC7 — TKT-330's `## Decision log` carries the 2026-11-11 supervisor CORRECTION row naming this ticket; `git diff 9639c0ad..HEAD -- docs/tickets/TKT-330-accept-redirect-contract-session-cookie.md` shows ONLY the relocation of that one row (removed from `## Audit`, appended to `## Decision log`); no pre-existing TKT-330 row is edited in any commit under this ticket's `Refs:` footer. Verified 2026-11-11: diff shows exactly one added line (the CORRECTION row appended to `## Decision log`) and one removed line (the same row from `## Audit`); no pre-existing row edited; no TKT-330 change under this ticket.
- [x] AC8 — `node scripts/gate-doc-integrity.mjs` exits with REGRESSION=0. Executed 2026-11-11 (`--quiet`): `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=290  PLACEHOLDER=1  UNDATED=0` / `VERDICT: PASS` / `exit=0`.
- [x] AC9 — frontend-lead QA-stage code review verdict ≥ A, filed in `## Audit` with per-criterion evidence; Status flips to `done` only in the same commit as the close verdict.

## AC waivers

(none)

## Verification

Executed 2026-11-11 (frontend-dev, implementation slice):

- `grep -rn "csprng_admin_" apps/admin/src; echo "exit=$?"` → `exit=1` (no occurrence anywhere under `apps/admin/src`, production or spec)
- `npx jest` (cwd `apps/admin`) → exit 0
  ```
  Test Suites: 8 passed, 8 total
  Tests:       90 passed, 90 total
  Snapshots:   0 total
  Time:        1.298 s
  Ran all test suites.
  ```
  (middleware suite green; `middleware.spec.ts` needed no edits — its `OPERATOR_SESSION`/`TENANT_SESSION` fixtures compose from the exported constants; the `uses the tenant session cookie name, never the operator one` gate assertion is green under the flipped names.)
- `npx tsc -p apps/admin/tsconfig.json --noEmit` → exit 0
- `cd apps/admin && npx eslint src/lib/origin.ts src/lib/origin.spec.ts src/middleware.spec.ts` → exit 0
- `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=290  PLACEHOLDER=1  UNDATED=0`, `VERDICT: PASS — no REGRESSION-class finding.`
- TKT-330 relocation bar (AC7): `git diff 9639c0ad..HEAD -- docs/tickets/TKT-330-accept-redirect-contract-session-cookie.md` → exactly one row relocated (CORRECTION appended to `## Decision log`, identical text removed from `## Audit`); no pre-existing row edited.

Commands to run at close (evidence pasted here):

- `grep -rn "csprng_admin_" apps/admin/src; echo "exit=$?"` → `exit=1`
- `npx jest` (cwd `apps/admin`) → exit 0
- `npx tsc -p apps/admin/tsconfig.json --noEmit` → exit 0
- `cd apps/admin && npx eslint src/lib/origin.ts src/lib/origin.spec.ts src/middleware.spec.ts` → exit 0
- `node scripts/gate-doc-integrity.mjs` → exit 0, `REGRESSION=0`

Live fetch-level landing (GET `/settings/tenant` with a jar holding `csprng.tenant.session` → 200, no `/accept/invite` redirect) is NOT separately executed here: no valid invite token exists for the live venue (same blocker recorded as TKT-330 AC6's skip). The middleware gate behavior is covered by the jest suite instead; the live-leg proof rides on TKT-330 AC6 when its token requirement clears. Recorded, not claimed.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Agent | Verdict | Evidence |
| ---- | ----- | ------- | -------- |
| 2026-11-11 | frontend-testing | GREEN — all suites green under the flip | `npx jest` (cwd apps/admin) exit 0, 8 suites / 90 tests; targeted `npx jest src/middleware.spec.ts src/lib/origin.spec.ts` exit 0, 36 tests; coverage: `src/middleware.ts` 95.65% stmts / 100% branch; `src/lib/origin.ts` 97.05% stmts / 92.85% branch (uncovered lines 61/71 are defensive branches unrelated to the flip); `npx tsc -p apps/admin/tsconfig.json --noEmit` exit 0; `cd apps/admin && npx eslint src/lib/origin.ts src/lib/origin.spec.ts src/middleware.spec.ts` exit 0; `node scripts/gate-doc-integrity.mjs --quiet` REGRESSION=0 PASS; bonus grep `grep -rn "csprng_admin_" apps/admin/src` exit 1; HEAD contains 4540fa9d + 335f1ace, only commit in range touching `origin.ts` is 4540fa9d with `Refs: TKT-349`. Note: the no-redirect tenant-gate assertion is `'passes authenticated requests with the tenant cookie namespace'` (middleware.spec.ts), not the `toContain` test AC3's parenthetical names; recorded for accuracy |
| 2026-11-11 | frontend-lead | QA-stage code review: grade A — pass (A floor met); AC9 bar met | Preconditions all PASS: ticket paths clean at `335f1ace`; every commit in range carries `Refs: TKT-349`; toolchain re-run clean (`tsc --noEmit` exit 0; `npx jest` 90/90; `eslint` exit 0; doc-integrity REGRESSION=0). Independent verification: ops-canonical names confirmed (`AdminSurfaceOrigins.cs:37,40`); specs compose from exported constants — only `origin.spec.ts:111` went red and was the only literal changed; old namespace grep exit 1; nothing under `apps/ops/`; `x-admin-session-cookie` not renamed; blast radius 2 constants + 2 doc lines + 1 spec literal. Per-criterion: A Quality A · B Pragmatic A+ · C Secure A · D Production-grade B+ (prod-mode live leg honestly not executed — no live invite token; fail-closed by construction; owned by TKT-330 AC6; not claimed in this ticket) · E Testability A · F Goal & Scope A+ · G Hygiene A. Not A+ (D has an externally-blocked leg); not A− (no defect, no red gate, no precondition failure) |
| 2026-11-11 | supervisor | CLOSE: Status in-progress → done; close verdict | Landing chain: `9639c0ad` (cut), `d56bd2f1` (pre-flight pass 1), `598d9133` (pass 2), `1c3b765e` (pass 3 fix), `8c6dafec` (promotion), `4540fa9d` (the fix), `335f1ace` (SHA fill), this close commit. All ACs ticked on executed evidence; review grade A ≥ floor; doc-integrity gate re-run after the Audit/Status edits before commit; never pushed |

## Risks / open questions

- **R1 (accepted):** if any deployed edge/proxy injects or rewrites cookie names between ops and the admin Next.js app, this fix still holds (both names are constants; a proxy renaming cookies would already break the CSRF pair `csprng.tenant.csrf`, which works). No such proxy exists in-tree (verified: next.config rewrites are name-preserving).
- **R2 (open, follow-up only):** the `x-admin-session-cookie` response header is set by the middleware but consumed nowhere. Harmless; a separate ticket may remove it or give it a consumer. Not this ticket.
- **R3 (accepted):** `TKT-330` remains open after this ticket lands (its AC6 live-token leg is still blocked). This ticket unblocks the redirect leg of the same journey; TKT-330's close bar is unchanged.

## Files touched (TKT-349)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-349-admin-middleware-session-cookie-name-mismatch.md | New ticket (this file); pre-flight fix passes (pass-1 text fixes; pass-2 step-7 Plan append; Files-touched SHA fill); promotion to open | 9639c0ad; d56bd2f1; 598d9133; 1c3b765e; 8c6dafec; close commit |
| docs/tickets/README.md | Index row for TKT-349 | 9639c0ad; 4540fa9d (status mirror) |
| docs/tickets/TKT-330-accept-redirect-contract-session-cookie.md | Append-only CORRECTION row (filed at cut in `## Audit`; relocated to `## Decision log` in pass 1; no pre-existing row edited) | 9639c0ad; d56bd2f1 |
| docs/sessions/2026-11-11.md | Session sections: cut, pass-1 fix record, pass-2 fix record, format-correction record; promotion record; implementation record | 9639c0ad; d56bd2f1; 598d9133; 1c3b765e; 8c6dafec; 4540fa9d; close commit |
| apps/admin/src/lib/origin.ts | `OPERATOR_COOKIE_PREFIX` `'csprng_admin_op_'` → `'csprng.admin.'`; `TENANT_COOKIE_PREFIX` `'csprng_admin_tenant_'` → `'csprng.tenant.'`; doc-comment namespace mentions at :9 and :11 flipped to `csprng.admin.*` / `csprng.tenant.*` | 4540fa9d |
| apps/admin/src/lib/origin.spec.ts | `origin.spec.ts:111` `toContain('op')` → `toContain('admin')` (namespace-separation purpose preserved); all other assertions untouched | 4540fa9d |
