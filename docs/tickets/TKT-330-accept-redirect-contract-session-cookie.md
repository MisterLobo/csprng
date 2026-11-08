<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: accept redirect contract + session cookie

- **Type:** bugfix
- **Priority:** P1
- **Tags:** frontend, backend
- **Status:** open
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
  - Cookie posture: the `csprng.tenant.session` emission path (`AdminSessionCookies.Append` call sites and `AdminEdgeOptions.SessionCookieSecure`) so plain-HTTP dev emits a storable cookie and production keeps `Secure` — both postures asserted by test (AC5).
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
- **Cookie (committed):** `csprng.tenant.session` attributes stay `HttpOnly = SessionCookieHttpOnly` (always `true`), `Secure = SessionCookieSecure` (env `ADMIN_SESSION_COOKIE_SECURE`, default `true`), `SameSite = options.SessionCookieSameSite` (`AdminSessionCookies.cs:22`; `Strict` via the `AdminEdgeOptions.cs:88` default), `Path = /`, `MaxAge = SessionLifetime` — exactly `AdminSessionCookies.cs:18-26`. Dev posture: `ADMIN_SESSION_COOKIE_SECURE=false` (plain HTTP, storable) set by `apps/ops/scripts/dev.sh:78`. Production posture: unset → `true` (TLS-terminated edge). No new env vars, no per-request scheme sniffing.
- **Boundary:** the ops endpoint owns emitting `tenant_slug`; the frontend owns consuming it fail-closed. Core's `AcceptInvitationResponse` is consumed read-only.

## Prerequisites

- No live infra required for the contract work: the ops contract test runs against the in-memory edge (`apps/ops/Tests`, `CreateEdgeClient`). Proof of the landing behavior needs the admin origin + ops running; if a dev venue is unavailable, the implementer records the missing path and stops on that AC rather than improvising access. The sanctioned scratch Postgres venue is `postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable` (port 15432, never 5432) if a Core hop is needed for the fetch-level check.

## Plan

1. Ops contract fix: capture the `AcceptInvitationResponse` result (`var accepted = await journey.AcceptInvitationAsync(...)`) in `AcceptInvitation` and emit `tenant_slug = accepted.TenantSlug`; add/extend a contract test asserting `tenant_slug` in the response body on a successful accept.
2. Frontend fail-closed: guard the non-first-admin push on a non-empty `tenant_slug`; keep the `first_admin` branch untouched.
3. Cookie posture audit: verify `dev.sh` and any other dev entrypoint export `ADMIN_SESSION_COOKIE_SECURE=false`; add the export where missing; confirm the prod default `true` in `AdminEdgeOptions.FromEnvironment`.
4. Fetch-level proof: run the AC5 curl sequence against plain-HTTP dev and confirm the settings page renders without a bounce; run the ops test suite.
5. QA gate (owner: testing + QA agents + team lead): run the ops scoped suite with coverage (`dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj`); for the frontend touched paths run scoped instruments only (`npx tsc --noEmit` + `npx eslint apps/admin/src/lib/admin-accept apps/admin/src/app/accept/invite`); no corpus-wide `go vet ./...` — no Go is touched. **Have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. This fix exceeds 5 production lines and touches session-cookie emission (auth-adjacent), so the full review applies.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-08 | Align ops to the frontend shape (`tenant_slug` in the accept response), not the frontend to `tenant_id` | The settings page consumes a slug string (`?slug=` → `getTenant(slug)` in `apps/admin/src/app/settings/tenant/page.tsx:39,63`); a UUID `tenant_id` would not satisfy it without a second lookup. The slug already exists server-side on the Core result and is merely discarded by the REST handler, so emitting it is a one-field change at the true defect site. | Frontend-only switch to `tenant_id` — rejected: the settings page needs a slug, so this trades one mismatch for a lookup; also leaves the discarded Core field as dead contract surface. |
| 2026-11-08 | Keep `tenant_id` in the response alongside the added `tenant_slug` | `tenant_id` feeds the audit log line and is already emitted; removing it would widen the blast radius for no user benefit. Additive change, decode-compatible with any other consumer. | Replacing `tenant_id` with `tenant_slug` — rejected: unnecessary breaking change to a field nothing in this ticket disputes. |
| 2026-11-08 | Fail closed in `page.tsx` on a missing `tenant_slug` (generic denial, no push) | A `slug=undefined` push is the current user-visible failure; masking it by pushing anyway would ship a broken settings URL. The generic denial matches the accept page's existing collapse-all-failures discipline (D6(e)). | Pushing with the raw `tenant_id` as `?slug=` — rejected: settings resolves by slug, so this fails one step later with a worse error. |
| 2026-11-08 | Fix the cookie gate via the existing env posture (`ADMIN_SESSION_COOKIE_SECURE=false` in dev, default `true` in prod), not by editing `AdminSessionCookies` | The mechanism already exists and is grounded (`AdminEdgeOptions.cs:82,99`; `dev.sh:78`); the defect is an entrypoint that does not set it. Hardcoding `Secure = false` would silently downgrade production session cookies — a security regression. | Hardcode non-Secure — rejected: production downgrade. Scheme-sniffing (`Request.IsHttps`) in the cookie emitter — rejected: TLS terminates at the edge/proxy in deployed topology, so scheme at ops is not the browser's scheme; the env var is the honest signal. |
| 2026-11-08 | Priority P1 (broken journey) | The README band table: P1 = live-path correctness defect, a committed path returning a wrong answer (here: `tenant_slug` dropped, `slug=undefined` pushed) for a caller that exists today. It is not P0 — no breach, data loss, or money consequence — and not lower, because the invite-accept journey is fully broken on this leg. | P0 — rejected: no active breach or data exposure. P2 or lower — rejected: the journey is broken now, not a latent risk. |
| 2026-11-08 | Fix pass 1, technical fixes 1–8 + lifecycle fix 9 (promotion pre-flight: HOLD B- + lifecycle HOLD) — Status stays draft, ACs stay unchecked, no code | Each fix closes a named pre-flight finding without changing the committed contract: AC6 gains the CSRF pre-step (GET first, extract `csprng.tenant.csrf`, POST with `X-CSRF-Token` + `Idempotency-Key`, `<record>` from `produceRegistrationRecord` or a test fixture) because the pre-auth double-submit would otherwise block the fetch-level proof; AC1 is anchored to the response body (`tenant_slug = accepted.TenantSlug`) so a comment cannot green it; AC2 requires proof of fail-closed effect (denial rendered + push not run in `onAccept`) and accepts the `.trim()` equivalent so no valid code is rejected; AC7 is anchored to the `first_admin` branch; AC5 gains the dev-posture assertion (no `Secure` under `ADMIN_SESSION_COOKIE_SECURE=false`) and Scope is aligned to it; the cookie line now cites `SameSite = options.SessionCookieSameSite` (`AdminSessionCookies.cs:22`, `Strict` via `AdminEdgeOptions.cs:88`); Plan step 1 names `AcceptInvitationResponse`; Plan step 5 swaps corpus-wide `go vet ./...` for scoped frontend instruments (`tsc --noEmit`, `eslint` on touched paths) since no Go is touched; `## Verification` carries the AC1–AC7 commands verbatim instead of the template placeholder. | Unchanged text — rejected: leaves the pre-flight HOLD findings standing. |
| 2026-11-08 | Fix pass 2, technical HOLD blocking fix + 2 nits (promotion pre-flight pass 2: lifecycle ACCEPT, technical HOLD) — Status stays draft, ACs stay unchecked, no code | AC6 CSRF extraction replaced with field-aware `awk -F'\t' '$6=="csprng.tenant.csrf" {v=$7} END {print v}'` (old form piped through `cut -f2` returned the cookie name `csprng.tenant.csrf`, verified against a simulated Netscape jar where the old form returned the name and the new form returned the token `abc123XYZtoken789` distinct from the name; expected output stated as `CSRF=<non-empty token value, distinct from the cookie name>`), because the fetch-level proof would otherwise echo the name not the token; AC5(b) gains the non-vacuity clause (exit 0 AND ≥1 test run and passed; `No test is available` fails) so the criterion cannot green before the test exists; AC7 grep widened to `-B2 -A3` so the `router.push('/onboarding/organization')` line shows in the same window. | Unchanged text — rejected: leaves the pass-2 HOLD findings standing. |
| 2026-11-08 | Promotion draft -> open: technical ACCEPT (implementation-detail quality A-) and lifecycle ACCEPT, both read-only at HEAD ff27bcd6483eba5b81f78384b615eaf14fc9e787 (promotion pre-flight pass 4). Per-criterion: Goal/Background scope is coherent and matches the committed direction (ops emits tenant_slug, frontend fails closed, cookie posture env-driven) — passes; AC1–AC7 bars are mechanical (grep/sed pass bars with explicit exit and match conditions, dotnet test filter bars with a non-vacuity clause, fetch-level curl sequence with a field-aware CSRF extraction) — passes; Implementation details pin the contract shape, the fail-closed frontend behavior, and the cookie attributes to file:line citations so the implementer invents no contract decisions — passes; Scope/Plan/Files touched agree (the first_admin leg preserved, token-preservation on the settings bounce explicitly out of scope) — passes; no AC ticked and no code changed in the fix passes — passes, hence A- rather than A (three bars admit named equivalents, e.g. the .trim() guard form, which keeps the detail slightly softer than a fully verbatim pin). Lifecycle: Status transition, Agents (lifecycle) roster, Priority P1, and append-only Decision log / Audit logs conform — passes. | Promoting on two ACCEPT verdicts records that scope, bars, method, and lifecycle are dispatch-ready; the A- grade reflects the named-equivalent flexibility in three bars, which is acceptable because each equivalent is anchored to the same executable effect. | Holding at draft: the pass-4 pre-flight is ACCEPT on both lanes with the B- floor met. Ticking ACs at promotion: no implementation evidence exists for AC1–AC7 yet. |

## Acceptance criteria

- [ ] AC1 — Ops emits `tenant_slug` on accept, anchored to the response body (a file-wide grep must not green on a comment): `sed -n '/return Results.Json/,/});/p' apps/ops/TenantJourney/TenantJourneyEndpoints.cs | grep -n 'tenant_slug = accepted.TenantSlug'` → exit 0 with ≥1 match inside the `AcceptInvitation` response body. Equivalent anchored forms — a line range restricted to the `AcceptInvitation` handler that matches `tenant_slug` — pass.
- [ ] AC2 — Frontend fails closed on a missing slug, with proof of fail-closed effect (not just a guard grep): (a) `grep -n "if (!result.tenant_slug" apps/admin/src/app/accept/invite/page.tsx` → exit 0 with ≥1 match; (b) `sed -n '/async function onAccept/,/^  }/p' apps/admin/src/app/accept/invite/page.tsx` shows the falsy-slug branch rendering `GENERIC_ACCEPT_DENIAL` and no `router.push` executed on that path (denial rendered + push not run). A valid equivalent guard such as `if (!result.tenant_slug?.trim())` passes criterion (a); a guard with no denial/no-push effect on the falsy path fails criterion (b).
- [ ] AC3 — Production Secure default intact: `grep -n 'SessionCookieSecure = ParseBool("ADMIN_SESSION_COOKIE_SECURE", true)' apps/ops/AdminEdge/AdminEdgeOptions.cs` → exit 0 with ≥1 match.
- [ ] AC4 — Dev entrypoint exports non-Secure: `grep -n 'ADMIN_SESSION_COOKIE_SECURE:=false' apps/ops/scripts/dev.sh` → exit 0 with ≥1 match.
- [ ] AC5 — Ops test suite green, cookie attributes asserted in both postures: (a) `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter SessionCookieSecure` → exit 0, test passes (emitted `Set-Cookie` carries `HttpOnly`, `Secure`, `SameSite=Strict` under the default posture); (b) dev-posture assertion: `dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter SessionCookieInsecureDevPosture` → exit 0 AND ≥1 test run and passed (a `--filter` run reporting `No test matches the given testcase filter` fails this criterion, even at exit 0) (with `ADMIN_SESSION_COOKIE_SECURE=false`, the emitted `csprng.tenant.session` `Set-Cookie` carries `HttpOnly` and `SameSite=Strict` and does NOT carry `Secure`).
- [ ] AC6 — Fetch-level landing without bounce (plain-HTTP dev, `ADMIN_SESSION_COOKIE_SECURE=false`): first the CSRF pre-step — `curl -s -c jar.txt -b jar.txt -o /dev/null -w '%{http_code}' "http://localhost:3002/v1/invitations/<token>"` → `200`, then extract the pre-auth token: `CSRF=$(awk -F'\t' '$6=="csprng.tenant.csrf" {v=$7} END {print v}' jar.txt)` (the `csprng.tenant.csrf` cookie issued by the GET context load; expected output `CSRF=<non-empty token value, distinct from the cookie name>`; equivalent grep ... | cut -f7 form passes) — then the accept POST echoing it: `curl -s -c jar.txt -b jar.txt -o accept.json -w '%{http_code}' -X POST "http://localhost:3002/v1/invitations/<token>/accept" -H 'Content-Type: application/json' -H "X-CSRF-Token: $CSRF" -H 'Idempotency-Key: <uuid>' -d '{"email":"<email>","record":"<record>"}'` → `200`, `jar.txt` contains `csprng.tenant.session`, and `accept.json` contains `tenant_slug`; then `curl -s -b jar.txt -o /dev/null -w '%{http_code}' "http://localhost:3002/settings/tenant?slug=<tenant_slug_from_accept.json>"` → `200` (not a redirect to `/accept/invite`, and no `slug=undefined` anywhere in the chain). `<record>` is a valid OPAQUE registration record obtained in the browser flow by `produceRegistrationRecord(email, password)` (`apps/admin/src/lib/admin-accept/api.ts:160`, `api.spec.ts` fixture form) or, in scripted runs, a test fixture record from that same helper — never an arbitrary base64 string. Skip only if the dev venue is unreachable, recording the missing path in `## Verification`.
- [ ] AC7 — `first_admin` wizard leg preserved, anchored to the branch: `grep -B2 -A3 "audience === 'first_admin'" apps/admin/src/app/accept/invite/page.tsx` → exit 0, and the two context lines plus the branch body show `router.push('/onboarding/organization')` under that branch.

## Verification

Commands run by the implementer at close-out (each AC's command verbatim, expected exit/output):

```
AC1  sed -n '/return Results.Json/,/});/p' apps/ops/TenantJourney/TenantJourneyEndpoints.cs | grep -n 'tenant_slug = accepted.TenantSlug'  → exit 0, ≥1 match in the AcceptInvitation response body
AC2a grep -n "if (!result.tenant_slug" apps/admin/src/app/accept/invite/page.tsx  → exit 0, ≥1 match (or the .trim() equivalent)
AC2b sed -n '/async function onAccept/,/^  }/p' apps/admin/src/app/accept/invite/page.tsx  → falsy-slug branch renders GENERIC_ACCEPT_DENIAL, no router.push on that path
AC3  grep -n 'SessionCookieSecure = ParseBool("ADMIN_SESSION_COOKIE_SECURE", true)' apps/ops/AdminEdge/AdminEdgeOptions.cs  → exit 0, ≥1 match
AC4  grep -n 'ADMIN_SESSION_COOKIE_SECURE:=false' apps/ops/scripts/dev.sh  → exit 0, ≥1 match
AC5a dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter SessionCookieSecure  → exit 0, pass (HttpOnly, Secure, SameSite=Strict under default posture)
AC5b dotnet test apps/ops/Tests/CsPrng.Ops.Tests.csproj --filter SessionCookieInsecureDevPosture  → exit 0, ≥1 test run and passed (no Secure under ADMIN_SESSION_COOKIE_SECURE=false)
AC6  GET /v1/invitations/<token> → 200 (jar holds csprng.tenant.csrf); extract CSRF; POST accept with X-CSRF-Token + Idempotency-Key → 200, jar holds csprng.tenant.session, body holds tenant_slug; GET settings with that slug → 200, no slug=undefined, no /accept/invite redirect (or dev-venue-unreachable skipped with the missing path recorded)
AC7  grep -B2 -A3 "audience === 'first_admin'" apps/admin/src/app/accept/invite/page.tsx  → exit 0, branch body shows router.push('/onboarding/organization')
Frontend QA gate (Plan step 5): npx tsc --noEmit → exit 0; npx eslint apps/admin/src/lib/admin-accept apps/admin/src/app/accept/invite → exit 0 (scoped to touched paths)
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-08 | project-manager | Ticket cut: `docs/tickets/TKT-330-accept-redirect-contract-session-cookie.md` + index row + session section | draft; doc-integrity gate run before commit (see session log); commit SHA recorded at close |
| 2026-11-08 | backend-doc (doc lane) | Promotion draft -> open: technical ACCEPT (implementation-detail quality A-) and lifecycle ACCEPT, both read-only at HEAD ff27bcd6483eba5b81f78384b615eaf14fc9e787; fix commits 5c4abdef (cut), a025be83 (fix pass 1), 93b6d7c4 (fix pass 2), ff27bcd6 (fix pass 3); doc-integrity gate `node scripts/gate-doc-integrity.mjs --quiet` exit 0 REGRESSION=0 | Promotion verdicts recorded; Status `open` in ticket and README index; no AC ticked; never pushed |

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
