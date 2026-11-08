<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: accept redirect contract + session cookie

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend, backend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-08
- **Linked sessions:** `docs/sessions/2026-11-08.md`

## Goal

Accepting an admin invite in `apps/admin` lands the invitee on the tenant settings page with a valid slug and a stored tenant session cookie — no `/settings/tenant?slug=undefined` push and no bounce back to `/accept/invite` over plain-HTTP dev. The `first_admin` wizard leg (`/onboarding/organization`) is preserved unchanged.

## Background / context

Two verified mismatches in the tree (user directive: proceed with fixing the accept-redirect bug chain observed in the `apps/admin` accept flow):

1. **Contract shape mismatch.** `apps/ops` `AcceptInvitation` returns JSON `{status: "accepted", role, tenant_id}` ([`apps/ops/TenantJourney/TenantJourneyEndpoints.cs`](../../apps/ops/TenantJourney/TenantJourneyEndpoints.cs#L645-L650)), while the frontend client expects `{tenant_slug, bootstrap_credential}` ([`apps/admin/src/lib/admin-accept/api.ts`](../../apps/admin/src/lib/admin-accept/api.ts#L46-L49)). The non-first-admin branch pushes `` `/settings/tenant?slug=${encodeURIComponent(result.tenant_slug)}` `` ([`apps/admin/src/app/accept/invite/page.tsx`](../../apps/admin/src/app/accept/invite/page.tsx#L130-L132)), so `tenant_slug` is `undefined` and the push becomes `/settings/tenant?slug=undefined`. The slug is already available server-side: Core's `AcceptInvitationAsync` returns `AcceptInvitationResponse(TenantId, TenantSlug, Status)` ([`apps/ops/TenantJourney/TenantJourneyService.cs`](../../apps/ops/TenantJourney/TenantJourneyService.cs#L251)) and the gRPC backend surfaces it ([`apps/ops/TenantJourney/TenantJourneyGrpcBackend.cs`](../../apps/ops/TenantJourney/TenantJourneyGrpcBackend.cs#L322)), but the REST handler discards the await result and re-emits only `tenant_id` from the local token record.
2. **Session-cookie gate.** `/settings` on the tenant origin requires the tenant session cookie; without it, middleware redirects to `/accept/invite` with no query ([`apps/admin/src/middleware.ts`](../../apps/admin/src/middleware.ts#L71-L77)). Ops appends `csprng.tenant.session` via `AdminSessionCookies.Append` with `Secure = options.SessionCookieSecure` ([`apps/ops/AdminEdge/AdminSessionCookies.cs`](../../apps/ops/AdminEdge/AdminSessionCookies.cs#L18-L26)). The posture is already env-driven: `SessionCookieSecure` defaults `true` ([`apps/ops/AdminEdge/AdminEdgeOptions.cs`](../../apps/ops/AdminEdge/AdminEdgeOptions.cs#L82) and parsed from `ADMIN_SESSION_COOKIE_SECURE` default `true` at [`AdminEdgeOptions.cs:99`](../../apps/ops/AdminEdge/AdminEdgeOptions.cs#L99)), and `apps/ops/scripts/dev.sh` sets `ADMIN_SESSION_COOKIE_SECURE:=false` for plain-HTTP dev ([`apps/ops/scripts/dev.sh`](../../apps/ops/scripts/dev.sh#L76-L78)). Browsers will not store a `Secure` cookie over plain HTTP, so any dev run that does not source `dev.sh` (or otherwise sets `ADMIN_SESSION_COOKIE_SECURE=false`) emits an unstorable cookie and the settings push bounces back to `/accept/invite` without the token — the observed behavior.

Related: [TKT-277e](TKT-277e-admin-nextjs-ui.md) (admin UI), [TKT-277d](TKT-277d-journey-rest-reimplementation.md) (ops REST surface), [TKT-320](TKT-320-ops-admin-bootstrap-401.md) (bootstrap exempt, same origin).

## Scope

- In scope:
  - Ops side of the accept contract: `AcceptInvitation` in `apps/ops/TenantJourney/TenantJourneyEndpoints.cs` returns the `tenant_slug` the frontend already consumes (captured from the `journey.AcceptInvitationAsync` result, not re-derived from the local record), and the local record path is covered by the same response shape.
  - Frontend side of the accept contract: `apps/admin/src/lib/admin-accept/api.ts` `AcceptResult` / `acceptAdminInvite` and the `page.tsx` push — fail-closed when `tenant_slug` is absent (generic denial, never a `slug=undefined` push).
  - Cookie posture: the `csprng.tenant.session` emission path (`AdminSessionCookies.Append` call sites and `AdminEdgeOptions.SessionCookieSecure`) so plain-HTTP dev emits a storable cookie and production keeps `Secure`.
  - Tests: contract test on the ops response body and a cookie-attribute test per environment posture.
- Out of scope / non-goals:
  - No changes to the `first_admin` wizard leg: the `audience === 'first_admin'` branch pushing `/onboarding/organization` is preserved byte-for-byte in behavior.
  - No changes to token accept/consume semantics, the OPAQUE record forward, or denial collapsing (TKT-277d / TKT-277k own those).
  - No minting of `bootstrap_credential` in ops — it stays optional in `AcceptResult`; ops merely stops breaking the field the frontend stages when present.
  - No middleware token-preservation on the `/settings` → `/accept/invite` bounce (the redirect dropping the token is a known wart, recorded under Risks; fixing it is a separate ticket).

### Scope boundary (interfaces consumed)

- Frontend client (`api.ts` `AcceptResult`) is this ticket's work: it defines the consumed shape. The ops endpoint is this ticket's work: it is aligned to that shape. Neither half belongs to another ticket — TKT-277d's frozen-contract sketch is superseded on this response body and the supersession is recorded in the Decision log.
- `TenantJourneyService.AcceptInvitationResponse` (`TenantId`, `TenantSlug`, `Status`) is consumed, not modified: this ticket reads `TenantSlug` off the existing result. If Core's slug ever diverges from the settings page's slug lookup, that is a Core-side ticket, not this one.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. Run ops via a path that does not export `ADMIN_SESSION_COOKIE_SECURE=false` (e.g. `dotnet run` directly, or any entrypoint not sourcing `apps/ops/scripts/dev.sh`), and the admin app on plain HTTP (`http://localhost:3002`).
2. Open `/accept/invite?token=<valid b2.org_admin/b2.org_member invite token>` on the tenant origin, verify the email, complete the password/OPAQUE step, and accept.
3. Observe the post-accept navigation.

**Expected:** the user lands on `/settings/tenant?slug=<tenant-slug>` with the `csprng.tenant.session` cookie stored, and settings renders.

**Actual:** the push is `/settings/tenant?slug=undefined` (contract mismatch), and because the `Secure` session cookie is not stored over plain HTTP, the `/settings` middleware gate bounces the user back to `/accept/invite` with no query (session-cookie gate).

**Reproduces on:** commit `cef9255bb`, plain-HTTP dev (admin `:3002`, ops not via `dev.sh`).

**The fix** — land both halves together, in one commit per half or one combined commit (cap: the combined production diff is expected to exceed 5 lines, so the full QA code review applies regardless; the fix also touches auth-adjacent session-cookie emission, which escalates to full review by risk class):

1. In `AcceptInvitation` (`TenantJourneyEndpoints.cs`), capture the forward result: `var accepted = await journey.AcceptInvitationAsync(...)`, and return `tenant_slug = accepted.TenantSlug` in the JSON body alongside the existing fields. The local `record.TenantId` stays as `tenant_id` for audit/log parity.
2. In `page.tsx`, fail closed: if `result.tenant_slug` is falsy on the non-first-admin branch, render `GENERIC_ACCEPT_DENIAL` and do not push.
3. Cookie posture: confirm every dev entrypoint that serves ops over plain HTTP exports `ADMIN_SESSION_COOKIE_SECURE=false` (grounded in `dev.sh:78` and `AdminEdgeOptions.cs:99`), and that the production default remains `true` (`AdminEdgeOptions.cs:82`). If a dev entrypoint is found missing the export, add it there — never hardcode `Secure = false` in code.

## Implementation details

- **Contract (committed):** `POST /v1/invitations/{token}/accept` returns `{status: "accepted", role: <role>, tenant_id: <uuid>, tenant_slug: <slug>}`. `tenant_slug` is the Core `AcceptInvitationResponse.TenantSlug` (via `TenantJourneyGrpcBackend`), never the local token record's `TenantId` re-labeled. `bootstrap_credential` remains optional and absent from the ops response.
- **Frontend (committed):** `AcceptResult` keeps `tenant_slug: string` (required) and `bootstrap_credential?: string` (optional). The non-first-admin push only runs when `tenant_slug` is a non-empty string; otherwise the generic denial renders. `credentials: 'same-origin'` on the accept fetch is unchanged so the session cookie is stored on the page origin.
- **Cookie (committed):** `csprng.tenant.session` attributes stay `HttpOnly = SessionCookieHttpOnly` (always `true`), `Secure = SessionCookieSecure` (env `ADMIN_SESSION_COOKIE_SECURE`, default `true`), `SameSite = Strict`, `Path = /`, `MaxAge = SessionLifetime` — exactly `AdminSessionCookies.cs:18-26`. Dev posture: `ADMIN_SESSION_COOKIE_SECURE=false` (plain HTTP, storable) set by `apps/ops/scripts/dev.sh:78`. Production posture: unset → `true` (TLS-terminated edge). No new env vars, no per-request scheme sniffing.
- **Boundary:** the ops endpoint owns emitting `tenant_slug`; the frontend owns consuming it fail-closed. Core's `AcceptInvitationResponse` is consumed read-only.

## Prerequisites

- No live infra required for the contract work: the ops contract test runs against the in-memory edge (`apps/ops/Tests`, `CreateEdgeClient`). Proof of the landing behavior needs the admin origin + ops running; if a dev venue is unavailable, the implementer records the missing path and stops on that AC rather than improvising access. The sanctioned scratch Postgres venue is `postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable` (port 15432, never 5432) if a Core hop is needed for the fetch-level check.

## Plan

1. Ops contract fix: capture `AcceptedInvocation` result in `AcceptInvitation` and emit `tenant_slug`; add/extend a contract test asserting `tenant_slug` in the response body on a successful accept.
2. Frontend fail-closed: guard the non-first-admin push on a non-empty `tenant_slug`; keep the `first_admin` branch untouched.
3. Cookie posture audit: verify `dev.sh` and any other dev entrypoint export `ADMIN_SESSION_COOKIE_SECURE=false`; add the export where missing; confirm the prod default `true` in `AdminEdgeOptions.FromEnvironment`.
4. Fetch-level proof: run the AC5 curl sequence against plain-HTTP dev and confirm the settings page renders without a bounce; run the ops test suite.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj`), run static analysis (`dotnet build` clean; `go vet ./...` unaffected — no Go touched), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. This fix exceeds 5 production lines and touches session-cookie emission (auth-adjacent), so the full review applies.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-08 | Align ops to the frontend shape (`tenant_slug` in the accept response), not the frontend to `tenant_id` | The settings page consumes a slug string (`?slug=` → `getTenant(slug)` in `apps/admin/src/app/settings/tenant/page.tsx:39,63`); a UUID `tenant_id` would not satisfy it without a second lookup. The slug already exists server-side on the Core result and is merely discarded by the REST handler, so emitting it is a one-field change at the true defect site. | Frontend-only switch to `tenant_id` — rejected: the settings page needs a slug, so this trades one mismatch for a lookup; also leaves the discarded Core field as dead contract surface. |
| 2026-11-08 | Keep `tenant_id` in the response alongside the added `tenant_slug` | `tenant_id` feeds the audit log line and is already emitted; removing it would widen the blast radius for no user benefit. Additive change, decode-compatible with any other consumer. | Replacing `tenant_id` with `tenant_slug` — rejected: unnecessary breaking change to a field nothing in this ticket disputes. |
| 2026-11-08 | Fail closed in `page.tsx` on a missing `tenant_slug` (generic denial, no push) | A `slug=undefined` push is the current user-visible failure; masking it by pushing anyway would ship a broken settings URL. The generic denial matches the accept page's existing collapse-all-failures discipline (D6(e)). | Pushing with the raw `tenant_id` as `?slug=` — rejected: settings resolves by slug, so this fails one step later with a worse error. |
| 2026-11-08 | Fix the cookie gate via the existing env posture (`ADMIN_SESSION_COOKIE_SECURE=false` in dev, default `true` in prod), not by editing `AdminSessionCookies` | The mechanism already exists and is grounded (`AdminEdgeOptions.cs:82,99`; `dev.sh:78`); the defect is an entrypoint that does not set it. Hardcoding `Secure = false` would silently downgrade production session cookies — a security regression. | Hardcode non-Secure — rejected: production downgrade. Scheme-sniffing (`Request.IsHttps`) in the cookie emitter — rejected: TLS terminates at the edge/proxy in deployed topology, so scheme at ops is not the browser's scheme; the env var is the honest signal. |
| 2026-11-08 | Priority P1 (broken journey) | The README band table: P1 = live-path correctness defect, a committed path returning a wrong answer (here: `tenant_slug` dropped, `slug=undefined` pushed) for a caller that exists today. It is not P0 — no breach, data loss, or money consequence — and not lower, because the invite-accept journey is fully broken on this leg. | P0 — rejected: no active breach or data exposure. P2 or lower — rejected: the journey is broken now, not a latent risk. |

## Acceptance criteria

- [ ] AC1 — Ops emits `tenant_slug` on accept: `grep -n "tenant_slug" apps/ops/TenantJourney/TenantJourneyEndpoints.cs` → exit 0 with ≥1 match in the `AcceptInvitation` response body.
- [ ] AC2 — Frontend fails closed on a missing slug: `grep -n "if (!result.tenant_slug" apps/admin/src/app/accept/invite/page.tsx` → exit 0 with ≥1 match.
- [ ] AC3 — Production Secure default intact: `grep -n 'SessionCookieSecure = ParseBool("ADMIN_SESSION_COOKIE_SECURE", true)' apps/ops/AdminEdge/AdminEdgeOptions.cs` → exit 0 with ≥1 match.
- [ ] AC4 — Dev entrypoint exports non-Secure: `grep -n 'ADMIN_SESSION_COOKIE_SECURE:=false' apps/ops/scripts/dev.sh` → exit 0 with ≥1 match.
- [ ] AC5 — Ops test suite green, cookie attributes asserted: `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter SessionCookieSecure` → exit 0, test passes (emitted `Set-Cookie` carries `HttpOnly`, `Secure`, `SameSite=Strict` under the default posture).
- [ ] AC6 — Fetch-level landing without bounce (plain-HTTP dev, `ADMIN_SESSION_COOKIE_SECURE=false`): `curl -s -c jar.txt -b jar.txt -o /dev/null -w '%{http_code}' -X POST "http://localhost:3002/v1/invitations/<token>/accept" -H 'Content-Type: application/json' -d '{"email":"<email>","record":"<record>"}'` → `200` and `jar.txt` contains `csprng.tenant.session`; then `curl -s -b jar.txt -o /dev/null -w '%{http_code}' "http://localhost:3002/settings/tenant?slug=<tenant_slug>"` → `200` (not a redirect to `/accept/invite`, and no `slug=undefined` anywhere in the chain). Skip only if the dev venue is unreachable, recording the missing path in `## Verification`.
- [ ] AC7 — `first_admin` wizard leg preserved: `grep -n "/onboarding/organization" apps/admin/src/app/accept/invite/page.tsx` → exit 0 with ≥1 match.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-08 | project-manager | Ticket cut: `docs/tickets/TKT-330-accept-redirect-contract-session-cookie.md` + index row + session section | draft; doc-integrity gate run before commit (see session log); commit SHA recorded at close |

## Risks / open questions

- The `/settings` → `/accept/invite` bounce redirect drops the invite token (middleware redirects with no query). After this ticket, a missing cookie still loses the token and the user must re-open the invite link. Token preservation on that redirect is a separate, deliberately out-of-scope ticket.
- `bootstrap_credential` is still never minted by ops on this leg; the frontend's staging guard makes that a no-op today, but if the wizard leg ever requires it, ops needs a mint path — recorded here as an open question, not assumed.
- If a dev entrypoint other than `apps/ops/scripts/dev.sh` serves ops over plain HTTP without `ADMIN_SESSION_COOKIE_SECURE=false`, AC6 fails and the fix is to add the export at that entrypoint (Plan step 3), never to weaken the cookie in code.

## Files touched (TKT-330)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-330-accept-redirect-contract-session-cookie.md | New ticket (this file) | this commit |
| docs/tickets/README.md | Index row for TKT-330 | this commit |
| docs/sessions/2026-11-08.md | Session section for the cut | this commit |
