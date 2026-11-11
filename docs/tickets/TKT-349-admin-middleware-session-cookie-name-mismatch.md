<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Admin-surface middleware gates `/settings*` on a session-cookie name ops never sets — invite accept bounces to the accept page

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend, security
- **Status:** draft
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

**TKT-330 correction (append-only note filed in its Decision log):** TKT-330's premise text claims the middleware "requires `csprng.tenant.session` (middleware.ts:71-77)" — that is false in the tree (it requires `csprng_admin_tenant_session`). TKT-330's landed fixes (ops emits `tenant_slug`; frontend fails closed on a missing slug) are correct but do NOT stop the bounce; its AC6 was skipped, never verified, and the ticket remains open. The cookie-name mismatch is the remaining defect and this ticket owns it.

ADR-027 (ADR-027-b1-admin-surface-separation, D6(c)) requires distinct per-origin cookie namespaces but pins no literal names — so the two sides were each free to choose; they chose differently and never reconciled.

## Scope

- In scope:
  - `apps/admin/src/lib/origin.ts` — flip `OPERATOR_COOKIE_PREFIX` / `TENANT_COOKIE_PREFIX` (and the doc-comment namespace mentions) to the ops-canonical names (`csprng.admin.` / `csprng.tenant.`), or otherwise make `cookieNameForOrigin(origin, 'session')` return exactly what `apps/ops` emits.
  - `apps/admin/src/lib/origin.spec.ts` and `apps/admin/src/middleware.spec.ts` — fixture/expectation updates for the new names (specs assert namespace distinctness and the gate behavior; keep both).
  - Append-only Decision-log row on [TKT-330](TKT-330-accept-redirect-contract-session-cookie.md) recording that its cookie-gate premise misstates the tree (middleware requires `csprng_admin_tenant_session`, not `csprng.tenant.session`) and that the mismatch is owned by this ticket. Append-only: no existing row is edited.
  - `docs/tickets/README.md` index row for this ticket.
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
  - `origin.spec.ts` — expectations `csprng_admin_op_session` / `csprng_admin_tenant_session` → `csprng.admin.session` / `csprng.tenant.session`; keep the distinctness assertions (the two names must differ) and the `toContain('tenant')` / operator-namespace assertion (adjust to the new substrings, e.g. `toContain('admin')` for the operator prefix per the assertion's intent — the assertion's *purpose* is namespace separation, not the literal old prefix; keep that purpose visible).
  - `middleware.spec.ts` — the `OPERATOR_SESSION` / `TENANT_SESSION` fixtures derive from the prefixes and need no hand-editing if they compose from the exported constants (verify); if any literal old-name string survives, flip it and re-run.
- Do NOT touch `apps/ops`. Do not rename `x-admin-session-cookie`. Do not add a cookie alias/bridge — one canonical name per origin, owned by ops.
- Verification that the flip is complete: `grep -rn "csprng_admin_" apps/admin/src` must return nothing (exit 1).

## Plan

1. Flip the two constants + doc comments in `origin.ts`.
2. Update the two spec files; run the admin suite.
3. Grep-bar sweep for the old namespace across `apps/admin`.
4. Append the TKT-330 Decision-log row (correction note; append-only).
5. Gates: `npx jest` (cwd `apps/admin`), `npx tsc -p apps/admin/tsconfig.json --noEmit`, `npx eslint` on touched paths, `node scripts/gate-doc-integrity.mjs`.
6. Team-lead (frontend-lead) QA-stage code review — this touches a session-perimeter gate (auth boundary), so the full seven-criterion review applies regardless of size (≥ A floor). Status `in-progress` → `qa` after dev lands, `done` after the review verdict.

## Decision log (reasoning required)

| Date | Decision | Reasoning |
| ---- | -------- | --------- |
| 2026-11-11 | Cut TKT-349 as a bugfix P1, separate from TKT-330 | The reported symptom "redirects to the invite accept page with error instead of the intended page" survives TKT-330's landed fixes: its premise misread the middleware (claimed `csprng.tenant.session`; tree requires `csprng_admin_tenant_session`), and its one fetch-level bar (AC6) was skipped for lack of a live token. The cookie-name mismatch is a distinct defect with a distinct fix and its own review bar; folding it into TKT-330 would widen that ticket's already-landed scope without a clean re-close. P1 because the invite-accept journey is fully broken on this leg (live-path correctness defect); not P0 — no breach, data loss, or money consequence. |
| 2026-11-11 | Flip the admin side to the ops-canonical names; do not touch `apps/ops` | (1) Ops is the session-store owner; its names are pinned by landed, passing tests (`AdminEdge.cs`, `SessionFixation.cs`, `TenantJourneyContract.cs`) and by TKT-330's AC6 (jar must contain `csprng.tenant.session`). (2) ADR-027 D6(c) requires only distinct per-origin namespaces; it pins no literal names, so nothing forbids convergence. (3) The admin-side flip is 2 constants + 2 doc lines + 2 spec files; the ops-side flip rewrites `AdminSurfaceOrigins`, ~6 ops test files, and TKT-330's AC6 text — strictly larger for zero behavioral gain. (4) `csprng.tenant.session` / `csprng.admin.session` are the names already observed in the field by every TKT-330 investigation. Rejected: emitting BOTH namespaces (bridge/alias) — two live names for one session doubles the fixation-gate surface and violates the one-name-per-origin rule; rejected: renaming in ADR-027 first — the ADR pins no names, so no ADR amendment is required to converge. |
| 2026-11-11 | TKT-330 gets an append-only Decision-log correction row; its Status/ACs are NOT edited by this ticket | Append-only rule: an existing row claiming the middleware requires `csprng.tenant.session` stays as written; a new dated row supersedes it by naming the false premise and pointing here. TKT-330's own AC6 remains its gate — this ticket does not tick it, and TKT-330 stays open. |

## Acceptance criteria

- [ ] AC1 — `grep -n "csprng_admin_" -r apps/admin/src` exits 1 (no occurrence anywhere, production or spec).
- [ ] AC2 — `apps/admin/src/lib/origin.ts` defines `OPERATOR_COOKIE_PREFIX = 'csprng.admin.'` and `TENANT_COOKIE_PREFIX = 'csprng.tenant.'`; `cookieNameForOrigin('tenant', 'session') === 'csprng.tenant.session'` and `cookieNameForOrigin('operator', 'session') === 'csprng.admin.session'` (proved by `origin.spec.ts` output, pasted in Verification).
- [ ] AC3 — `npx jest` (cwd `apps/admin`) exits 0; output pasted in Verification showing the middleware suite green, including a test asserting the tenant `/settings/tenant` request with a `csprng.tenant.session` cookie does NOT redirect (or the suite's equivalent gate assertion updated to the new name).
- [ ] AC4 — `npx tsc -p apps/admin/tsconfig.json --noEmit` exits 0.
- [ ] AC5 — `npx eslint` on every touched path exits 0 (production and spec).
- [ ] AC6 — `git diff --name-only` for the landing commit(s) touches ONLY `apps/admin/src/lib/origin.ts`, `apps/admin/src/lib/origin.spec.ts`, `apps/admin/src/middleware.spec.ts` (if needed), `docs/tickets/TKT-330-*.md`, `docs/tickets/README.md`, `docs/tickets/TKT-349-*.md`, and `docs/sessions/2026-11-11.md` — nothing under `apps/ops/`, nothing else.
- [ ] AC7 — The TKT-330 append-only Decision-log row is present and names this ticket; no pre-existing row in TKT-330 is edited (reviewer verifies via `git diff` on that file showing only appended lines).
- [ ] AC8 — `node scripts/gate-doc-integrity.mjs` exits with REGRESSION=0.
- [ ] AC9 — frontend-lead QA-stage code review verdict ≥ A, filed in `## Audit`; Status reaches `done` only after the review and the doc-integrity gate pass. (Amended at close: grade lands in Audit with per-criterion evidence.)

## AC waivers

(none)

## Verification

Commands to run at close (evidence pasted here):

- `grep -rn "csprng_admin_" apps/admin/src; echo "exit=$?"` → `exit=1`
- `npx jest` (cwd `apps/admin`) → exit 0
- `npx tsc -p apps/admin/tsconfig.json --noEmit` → exit 0
- `npx eslint apps/admin/src/lib/origin.ts apps/admin/src/lib/origin.spec.ts apps/admin/src/middleware.spec.ts` → exit 0
- `node scripts/gate-doc-integrity.mjs` → exit 0, `REGRESSION=0`

Live fetch-level landing (GET `/settings/tenant` with a jar holding `csprng.tenant.session` → 200, no `/accept/invite` redirect) is NOT separately executed here: no valid invite token exists for the live venue (same blocker recorded as TKT-330 AC6's skip). The middleware gate behavior is covered by the jest suite instead; the live-leg proof rides on TKT-330 AC6 when its token requirement clears. Recorded, not claimed.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Agent | Verdict | Evidence |
| ---- | ----- | ------- | -------- |
|      |       |         |          |

## Risks / open questions

- **R1 (accepted):** if any deployed edge/proxy injects or rewrites cookie names between ops and the admin Next.js app, this fix still holds (both names are constants; a proxy renaming cookies would already break the CSRF pair `csprng.tenant.csrf`, which works). No such proxy exists in-tree (verified: next.config rewrites are name-preserving).
- **R2 (open, follow-up only):** the `x-admin-session-cookie` response header is set by the middleware but consumed nowhere. Harmless; a separate ticket may remove it or give it a consumer. Not this ticket.
- **R3 (accepted):** `TKT-330` remains open after this ticket lands (its AC6 live-token leg is still blocked). This ticket unblocks the redirect leg of the same journey; TKT-330's close bar is unchanged.
