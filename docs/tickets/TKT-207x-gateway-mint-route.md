<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207x — Gateway mint route + `CoreAuthGrpcBackend` method

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** done
- **Responsible agent:** project-manager (next action: dispatch)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-04); backend-dev (implementer lane, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-11-04
- **Linked sessions:** (none yet) — the cut pointer to `docs/sessions/2026-11-04.md` was phantom (no section there names TKT-207x); a cut section cannot land in this commit because `scripts/gate-path-leak.mjs` blocks `docs/` commits on a foreign machine-specific path at `docs/sessions/2026-11-04.md:601` (foreign lane's line, not edited here) — see the 2026-11-05 Decision-log row. Supervisor to land the session section once that line is fixed by its owner.
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) `accepted` 2026-10-22 (Deferred row 11); [TKT-207t](TKT-207t-core-join-ticket-rpc.md) (the RPC this route calls); [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) Deferred row 4 carrier contract (the encoding that must land before the DTO); [TKT-129](TKT-129-rls-enforcement.md) Deferred row 13 (the resolved `x-tenant-id`)

## Goal

A browser-facing mint edge at the gateway calls Core's `IssueSessionTicket` RPC and returns the join ticket to the caller — one new route on the gateway's Core-auth surface plus one new method on the existing `CoreAuthGrpcBackend`, forwarding the bearer opaquely, holding no join-ticket key, and verifying nothing locally — so the prod mint path's gateway half exists under the decided M2.

## Background / context

Deferred row 11: "The gateway's mint route + one new method on the existing `CoreAuthGrpcBackend`" — one new route on the gateway's auth surface (the shape `apps/gateway/src/auth/auth.controller.ts:405` already models: `POST /api/v1/auth/identity` → Core `ReadCallerIdentity` → `{user_id}`) and one new method on `CoreAuthGrpcBackend` (`apps/gateway/src/auth/backends.ts:527` — `CoreAuthGrpcBackend`) "which calls the row-1 surface and returns the ticket to the client. The bearer is forwarded opaquely (`backends.ts:322-329` — `authorization: Bearer ***`)". Under M2 the edge does not verify locally — "giving it one (a join-ticket key) would make it a third mint-capable holder". Row 4's four carrier properties are this row's acceptance criteria: (1) non-cookie carrier, (2) fail-closed `Origin` allowlist (missing or non-allowlisted dropped; the only legitimate caller — TKT-207y's app route — sets an explicit `Origin` naming the web app's origin, D1's RC-2 mechanism), (3) no `CorsLayer::permissive()`, (4) the carrier's wire encoding (the one row-4 element this ADR does not decide — it must land before the route DTO is written).

## Scope

- In scope:
  - One new route on `apps/gateway/src/auth/auth.controller.ts` (POST, following the `v1/auth` surface shape): accepts room id + peer handle, forwards to the new backend method (following `readCallerIdentity` at `apps/gateway/src/auth/backends.ts:810`), returns the RPC's `{ticket, expires_at}` to the caller unchanged in shape.
  - One new method on `CoreAuthGrpcBackend` calling `IssueSessionTicket` (TKT-207t) via the existing `CORE_AUTH_GRPC_CLIENT` (`apps/gateway/src/auth/auth.module.ts:42-47`).
  - Outgoing gRPC metadata: `authorization` (opaque bearer forward via `metadataFor`, `backends.ts:322-329`) + `x-tenant-id` from `tenantMetadataFor` + `x-request-id`. The bearer is forwarded, never interpreted; the auth JWT never appears in any log or response.
  - The four row-4 carrier properties as acceptance criteria (above), including the explicit-`Origin` mechanism (row 12's app route sets the header; the allowlist admits the web app's origin).
  - Tests: route shape (ticket returned), bearer opaque (never echoed), absent `Origin` dropped, non-allowlisted `Origin` dropped, absent `x-tenant-id` → Core refuses (the absent-operand rule fires downstream — asserted as the no-mint outcome, never a pass).
- Out of scope / non-goals:
  - The RPC itself (TKT-207t), the tenant resolution producing `x-tenant-id` ([TKT-129](TKT-129-rls-enforcement.md), Deferred row 13), the browser-facing app route (TKT-207y — the caller that sets the explicit `Origin`), signal's room keying (TKT-207w), key provisioning (TKT-207u).
  - Row 4's carrier-encoding decision itself (a named handoff — someone must land the encoding before the DTO; if it has not landed, this ticket stops at the DTO stub and records the missing path, never invents the encoding).
  - Any gateway-side JWT verification or client-identity assertion — the gateway holds no join-ticket key and asserts no identity (J1's standing rule).
- Boundary statements:
  - `CoreAuthGrpcBackend` — this ticket owns the one new mint method; `metadataFor` (`apps/gateway/src/auth/backends.ts:322-329`) opaque bearer forwarding is consumed unchanged (never widened into interpretation).
  - `tenantMetadataFor` / `x-tenant-id` — this ticket owns assembling the metadata on the mint call; the resolution that populates it is [TKT-129](TKT-129-rls-enforcement.md)'s (Deferred row 13). Until it resolves, every mint fails closed at Core — the gateway does not synthesize, cache, or guess a tenant.
  - Gateway proto client — regenerated via `npm run proto:generate` (the repo-root module: `apps/gateway/buf.gen.yaml` declares `inputs: - directory: ../../proto`); no new proto-dependency build. The regeneration is this ticket's; the RPC's design is TKT-207t's.
  - The browser-facing hop (TKT-207y) and the handshake allowlist (Deferred row 15, signal's) — neither discharges this route's allowlist nor is discharged by it; three surfaces, three owners.

## Reproduction

**Steps to reproduce**

1. `rg -n 'join-ticket|issueSessionTicket' apps/gateway/src/auth/` → exit 1 (no route, no method).
2. `POST /api/v1/auth/join-ticket` against the gateway → 404 (no route registered).

**Expected:** after this ticket, the route exists and forwards the bearer opaquely to Core's RPC; the probes find the route and method.

**Actual:** the gateway's only Core-auth HTTP surface is `POST /api/v1/auth/identity`; there is no mint edge, so even with TKT-207t's RPC landed no caller can reach it through this surface.

**Reproduces on:** HEAD at cut (2026-11-04).

**The build** — the route + backend method described above, with `Refs: TKT-207x` on the landing commit.

## Implementation details

- Route shape (pinned): `POST /api/v1/auth/join-ticket` on the existing `v1/auth` controller surface (the `POST /api/v1/auth/identity` precedent). Request body: `{ room_id: string, peer_id: string }` — echoing the RPC's three-field request minus the tenant (the tenant arrives as `x-tenant-id` metadata, never in the body). Response: `{ ticket: string, expires_at: number }` — exactly the RPC's two fields.
- Backend method shape (pinned): `issueSessionTicket` (or the repo's existing naming convention for `CoreAuthGrpcBackend` methods) — takes `{ room_id, peer_id }`, attaches `authorization` + `x-tenant-id` + `x-request-id` metadata, returns `{ ticket, expires_at }`.
- Carrier (pinned per row 4): the caller's bearer arrives on the non-cookie carrier and is forwarded as `authorization: Bearer *** exactly; missing or non-allowlisted `Origin` → dropped (the route's own check, before any Core call); no permissive CORS anywhere on the path.
- Pass-through (pinned): the route returns the RPC's `ticket` and `expires_at` to the caller; it does not verify the ticket, does not parse its claims, and does not hold any join-ticket key. The auth JWT never appears in the response, in logs, or in any persisted store.
- Errors (pinned): any Core refusal or hop failure → the route errors, no ticket is returned, the caller is not admitted (D1 step 6, fail-closed).
- Contract pins (pass-1, 2026-11-05):
  - **Origin allowlist source (pinned):** the gateway's existing convention — env var `CORS_ORIGIN` (comma-separated, default `http://localhost:3000`), parsed in `apps/gateway/src/main.ts:40-44`. The mint route's own fail-closed check reuses that same var/parse at the mint route handler in `apps/gateway/src/auth/auth.controller.ts`, before any Core call. `enableCors` in `main.ts:45-51` is the separate CORS surface and does NOT discharge this route check (and vice versa). The allowlist admits the web app's origin, which the only legitimate caller (TKT-207y) sets as an explicit `Origin` (ADR-022b D1 RC-2 mechanism).
  - **Tenant body-field (pinned):** the gateway HTTP body carries `{ room_id, peer_id }` only — never a `tenant_id`. The backend method sends the proto `IssueSessionTicketRequest.tenant_id` (`proto/csprng/auth/v1/auth.proto:463`) as the resolved tenant id, or `''` (empty string) when unresolved — resolved-or-empty, consistently, never synthesized. Core reads the request tenant from `x-tenant-id` gRPC metadata (`apps/core/internal/server/auth_grpc_join_ticket.go:71-88`, `joinTicketTenantFromMetadata`) and ignores the proto `tenant_id` field (never trusted, never a bypass); absent metadata → Core's absent-operand rule refuses the mint.
  - **Metadata-merge seam (pinned):** `metadataFor(ctx)` (`apps/gateway/src/auth/backends.ts:322-329`) builds the per-call `Metadata` with `x-request-id` + `authorization: Bearer <bearer>`; `tenantMetadataFor(req)` (`apps/gateway/src/tenant-context.middleware.ts:78-85`) returns `{ 'x-tenant-id': tenantId }` when a resolved tenant UUID is present, else `{}`. The mint method merges by starting from `metadataFor(ctx)` and then `metadata.set` for every entry of `tenantMetadataFor(req)` — that is the only metadata assembly on the mint call; there is no other metadata source and `tenantMetadataFor` gains its first auth-backend call site here.
  - **Row-4 carrier encoding handoff (entry condition, pinned):** owner `backend-dev` (gateway lane) per ADR-022b Deferred row 4 (checked: ADR-022b row 4's Owner cell; TKT-207y/207x named no other owner for the encoding), trigger = this ticket's route DTO may be written only once the encoding is pinned — pinned here as: the bearer travels as the `Authorization: Bearer <token>` request header (non-cookie carrier; the gateway's existing convention — `extractBearerToken` in `auth.controller.ts`, `metadataFor` at `backends.ts:322-329` sets `authorization`). If ADR-022b row 4's encoding later lands in a different wire form, this DTO is revised before implementation; this ticket never invents a second encoding.


## Plan

1. Regenerate gateway proto clients (`npm run proto:generate`); confirm `IssueSessionTicket` is in the generated `AuthService` client.
2. Land the row-4 encoding handoff first if not landed (record the named owner + trigger; if missing, stop at the DTO stub and record the missing path — never invent the encoding).
3. Add the one new `CoreAuthGrpcBackend` method and the one new route; apply the four carrier properties (non-cookie, Origin allowlist + explicit caller header, no permissive CORS, named encoding).
4. Tests: opaque bearer, absent/non-allowlisted `Origin` dropped, no-mint-on-absent-tenant.
5. QA gate (owner: testing + QA agents + team lead): `npx tsc --noEmit` + `npx eslint <touched paths>` + the gateway test suite, and the team-lead code review (seven criteria, `A` floor, grade + per-criterion findings in `## Audit`).
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | **Cut as TKT-207x under TKT-207: ADR-022b Deferred row 11 (gateway mint route + one backend method).** | M2 puts the mint edge on the gateway's existing Core-auth seam; the route is the build that lands the decided shape (D1's trigger). One route + one method, not a new edge. Lettered child per the family convention. | Number it 313 (rejected: the family's children are lettered) / merge into TKT-207y (rejected: the gateway route and the app route are two hops with three-owner boundaries; merging would collapse the CSRF boundary this ticket's Origin allowlist shares) |
| 2026-11-05 | **Promotion pre-flight pass-1 fix set (dual HOLD, impl grade C+).** AC3 re-scoped to the mint path with a positive sentinel test (corpus-wide negative grep dropped — it false-failed on comments/spec text at `apps/gateway/src/auth/`); AC6 re-worded to "the mint route/method performs no verification" and scoped to the two mint files (middleware verify at `auth.middleware.ts:55`/`:155` is load-bearing and out of scope — the old corpus bar false-failed on it); AC4/AC5 split into single-outcome named tests in `apps/gateway/src/auth/auth.controller.spec.ts` with the mandatory awk passed-count form (bare `jest -t` exits 0 all-skipped when absent, verified); contract pins landed (Origin allowlist = `CORS_ORIGIN` at `main.ts:40`, tenant body-field = resolved-or-empty with Core ignoring proto `tenant_id`, metadata-merge seam `metadataFor` + `tenantMetadataFor`, row-4 encoding pinned as `Authorization: Bearer` header with owner backend-dev gateway lane / trigger row-11 DTO); citations corrected (`auth.controller.ts:405`, `backends.ts:527`, `:322-329`, `:810`); roster supervisor dropped (project-manager author/cutter); Reproduction moved before Implementation details; Linked sessions marked `(none yet)` (phantom pointer — session commit blocked by foreign gate-path-leak hunk at `docs/sessions/2026-11-04.md:601`, foreign lines unedited); bare TKT-129 cite linked. Status stays draft. | Pass-1 dual HOLD blockers 1-5 + lifecycle 1-9 (merged fix set, brief in scratch cache). | Leaving the corpus greps (rejected: red-by-construction on comments and load-bearing middleware); leaving AC4/AC5 compound prose (rejected: unmechanical); appending a session section to 2026-11-04.md (rejected: gate-path-leak foreign hunk blocks the commit and the stamp would be backdated — marked `(none yet)` instead) |
| 2026-11-05 | **Promotion draft to open (dual ACCEPT, pass 2).** Technical grade B and lifecycle ACCEPT close promotion pass 2, so the loop closes 2 of max 10 and Status moves draft to open; README and parent TKT-207 map cells mirror open in the same atomic commit. | Dual ACCEPT is the promotion entry condition; both verdicts were already recorded in the brief at HEAD 711e81cd, so this lane only mirrors them, it does not re-grade. | Holding at draft (rejected: would strand an accepted ticket below its decided state) / promoting on a single verdict (rejected: the loop requires dual ACCEPT) |
| 2026-11-05 | **Implementation landed (backend-dev gateway lane).** `IssueSessionTicket` regen confirmed in `apps/gateway/src/proto/csprng/auth/v1/auth.ts` (generated method `issueSessionTicket`; `npm run proto:generate` run, `auth.ts` unchanged so no proto file in this slice — `availability.ts`/`booking.ts` churn left unstaged as foreign). Backend `CoreAuthGrpcBackend.issueSessionTicket` merges `metadataFor(ctx)` + `tenantMetadataFor(req)` via `metadata.set`, sends resolved-or-empty proto `tenantId` (Core ignores body tenant, fails closed on absent `x-tenant-id` metadata), returns `{ticket, expiresAt}` verbatim, verifies nothing. Route `POST /api/v1/auth/join-ticket` (`@Public`, after `identity`) parses `{room_id, peer_id}`, gates on `CORS_ORIGIN` parse (same source as `main.ts:40`, not `enableCors`) before any Core call (403 `origin_not_allowed` on absent/non-allowlisted), returns exactly `{ticket, expires_at}`. Service `issueSessionTicket` follows the existing translate/unavailable pattern. DTO `parseJoinTicketBody` boundary-only. | Code follows `readCallerIdentity` precedent exactly (interface + class + service + controller thin-proxy). `tenantMetadataFor` first auth-backend call site here per pinned seam. Origin test uses stub Core count; opaque test uses REAL `CoreAuthGrpcBackend` + fake `ClientGrpc` to assert actual `authorization` metadata `Bearer <sentinel>` (stub-only bearer assertion would not test `metadataFor`). | Extending `metadataFor` to take tenant (rejected: pinned seam is merge at call site) / synthesizing tenant in gateway (rejected: fail-closed at Core is the pinned behavior) / writing proto manually (rejected: regen via `buf generate`, `auth.ts` already carried the RPC) |
| 2026-11-05 | **Close-out: gateway mint route landed + QA green + code review grade A.** `69c165d4` (5 code files + ticket) absorbed the uncommitted frontend-testing + frontend-qa rows in this commit. AC accounting 9/9 (AC1, AC2, AC3, AC4a, AC4b, AC4c, AC5a, AC5b, AC6) verified against the landed tree — no waiver needed: the full-spec 4 failures are disclosed foreign follow-ups (`tokenBody`/enroll, not in slice hunks), and the ticket's own bars are the named tests plus tsc/eslint, all green. Status open → done; README + parent map cells mirrored in the same commit. | The QA gate sequence is complete (testing slice PASS → static PASS → code review → doc-integrity); the close verdict cites the graded row and the executed evidence below. | Holding at open (rejected: all ACs ticked with executed bars and the review floor is met). |
| 2026-11-05 | **User ruling — `@Public` mislabels join-ticket; option (b) applied.** The user ruled the route is authenticated by design (it requires a valid auth JWT) and `@Public()` mislabels it as unauthenticated; under decorator semantics `login`/`enroll` are the genuinely public bootstrap routes while `join-ticket` is not. Fix: `@Public()` removed from `AuthController.joinTicket` (`apps/gateway/src/auth/auth.controller.ts:458`); `AuthMiddleware` bearer verification gates it pre-handler because `/api/v1/auth/join-ticket` is NOT in `publicPaths` (`apps/gateway/src/auth/auth.middleware.ts:83-91`) — no other pre-routing exemption covers it (no OPTIONS skip; middleware runs pre-route). Method doc comment rewritten to the authenticated semantics (middleware verifies bearer pre-handler, gateway forwards opaquely, Core re-validates). No AC becomes false: AC6's scoped bar still exits 1 (no `jwt.verify`/`verifyBearerViaValkey`/`jsonwebtoken` in the two mint files — middleware verification at `auth.middleware.ts:55`/`:155` is outside the scoped files, as before). New named test `TKT-207x mint: denies unauthenticated request at middleware (401, no handler)` drives the exported `AuthMiddleware` class unit-level (no middleware harness exists; the class is the seam) and asserts 401 + `next()` not called for a bearer-less join-ticket request with no Redis/Valkey URL. Honest scope note: the existing spec's HTTP harness (`startApp`) does not wire `AuthMiddleware`, so the 5 pre-existing TKT-207x tests bypass middleware and still pass — the new test is the only middleware-level proof; full bearer-verification coverage (real RS256 via Valkey pubkey) remains a follow-up needing a scratch venue. | The ruling resolves the false public label with the smallest correct change (one decorator removal + comment); middleware is the existing enforcement point, so no new behavior is invented. | Rewriting AC/decision history (rejected: append-only logs, supersede by this row) / adding join-ticket to `publicPaths` (rejected: that would make it genuinely unauthenticated, the opposite of the ruling) / changing middleware behavior (rejected: out of scope without a separate decision) |
| 2026-11-05 | **SHA backfill (PM sweep): `## Files touched` `this commit (SHA below)` rows superseded by dated rows above with real SHA(s).** | Code lands in `69c165d4891798bbfd6c3fff37d6d4ff773060de` (6 files incl. the ticket, `git show --stat` verified); docs cut `9636f6ab24a869421f5b40fa5b91a940585894f7`; close `2c00629015c555d5a90665832b03ea500853af1e`; follow-up middleware `c9b845ce358520794f3100221bf050f153993f43` touches controller/spec/ticket. Existing rows left standing per append-only. | Rewrite in place (rejected: append-only) |

## Acceptance criteria

- [x] **AC1** — Route exists on the gateway's auth surface. Pass bar: `rg -n 'join-ticket' apps/gateway/src/auth/auth.controller.ts` → exit 0, one match.
- [x] **AC2** — One new backend method, existing class. Pass bar: `rg -n 'issueSessionTicket|IssueSessionTicket' apps/gateway/src/auth/backends.ts` → exit 0 with a match inside `CoreAuthGrpcBackend` (`apps/gateway/src/auth/backends.ts:527`).
- [x] **AC3** — Bearer forwarded opaquely (mint path only). The implementer adds a named test to the existing spec `apps/gateway/src/auth/auth.controller.spec.ts` (no new spec file): `TKT-207x mint: forwards bearer opaquely and never echoes it`. The test sends a sentinel bearer, asserts the stub Core call's `authorization` metadata equals `Bearer <sentinel>`, the response body does not contain the sentinel, and captured logger output does not contain the sentinel. Pass bar: `cd apps/gateway && npx jest src/auth/auth.controller.spec.ts -t 'TKT-207x mint: forwards bearer opaquely and never echoes it' --silent 2>&1 | awk '/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {found=1} END {exit !found}'` → exit 0 (the awk form is mandatory: bare `jest -t` exits 0 with all-skipped when the test is absent, verified 2026-11-05).
- [x] **AC4a** — Absent `Origin` dropped, no Core call. Named test in `apps/gateway/src/auth/auth.controller.spec.ts`: `TKT-207x mint: drops absent Origin with no Core call` — asserts the stub Core mint call count is 0 / unchanged and no ticket is returned. Pass bar: `cd apps/gateway && npx jest src/auth/auth.controller.spec.ts -t 'TKT-207x mint: drops absent Origin with no Core call' --silent 2>&1 | awk '/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {found=1} END {exit !found}'` → exit 0.
- [x] **AC4b** — Non-allowlisted `Origin` dropped, no Core call. Named test in `apps/gateway/src/auth/auth.controller.spec.ts`: `TKT-207x mint: drops non-allowlisted Origin with no Core call` — asserts the stub Core mint call count is 0 / unchanged and no ticket is returned. Pass bar: `cd apps/gateway && npx jest src/auth/auth.controller.spec.ts -t 'TKT-207x mint: drops non-allowlisted Origin with no Core call' --silent 2>&1 | awk '/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {found=1} END {exit !found}'` → exit 0.
- [x] **AC4c** — Types/lint clean on the touched auth surface. Pass bar: `npx tsc --noEmit && npx eslint apps/gateway/src/auth/` → exit 0.
- [x] **AC5a** — Response keys exactly `ticket` + `expires_at`. Named test in `apps/gateway/src/auth/auth.controller.spec.ts`: `TKT-207x mint: response keys are exactly ticket and expires_at` — asserts `Object.keys(body).sort()` equals `['expires_at','ticket']`. Pass bar: `cd apps/gateway && npx jest src/auth/auth.controller.spec.ts -t 'TKT-207x mint: response keys are exactly ticket and expires_at' --silent 2>&1 | awk '/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {found=1} END {exit !found}'` → exit 0.
- [x] **AC5b** — Bearer not among the response keys/values. Named test in `apps/gateway/src/auth/auth.controller.spec.ts`: `TKT-207x mint: bearer is not among response keys` — asserts the sentinel bearer appears in no response key or value. Pass bar: `cd apps/gateway && npx jest src/auth/auth.controller.spec.ts -t 'TKT-207x mint: bearer is not among response keys' --silent 2>&1 | awk '/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {found=1} END {exit !found}'` → exit 0.
- [x] **AC6** — No join-ticket key held: the mint route/method performs no verification. Pass bar (scoped to the mint path files this ticket touches — the middleware verify at `apps/gateway/src/auth/auth.middleware.ts:55`/`:155` is load-bearing, out of scope, and not probed): `rg -n 'jwt\.verify|verifyBearerViaValkey|jsonwebtoken' apps/gateway/src/auth/auth.controller.ts apps/gateway/src/auth/backends.ts` → exit 1 (no verification-shaped code in the route or backend method).

## AC waivers

## Verification

Cut-time baseline (2026-11-04), run by the cutter:

```
rg -n 'join-ticket|issueSessionTicket' apps/gateway/src/auth/ → exit 1 (absent, as expected)
```

Pass-1 fix evidence (2026-11-05, run by the fix lane — old wrong bars executed, then new bars checked for vacuous green):

```
rg -n 'join-ticket' apps/gateway/src/auth/auth.controller.ts → exit 1 (AC1 RED pre-impl, as expected)
rg -n 'issueSessionTicket|IssueSessionTicket' apps/gateway/src/auth/backends.ts → exit 1 (AC2 RED pre-impl, as expected)
rg -n -i 'jwt.*log|log.*jwt|console.*[Tt]oken' apps/gateway/src/auth/ → exit 0, 7 hits incl. comments/spec text (old AC3 false-FAIL — red by construction)
rg -n -i 'jwt.*verify|verify.*jwt' apps/gateway/src/ → exit 0, hits at apps/gateway/src/auth/auth.middleware.ts:55 and :155 (old AC6 false-FAIL — load-bearing middleware verify, out of mint scope)
rg -n 'jwt\.verify|verifyBearerViaValkey|jsonwebtoken' apps/gateway/src/auth/auth.controller.ts apps/gateway/src/auth/backends.ts → exit 1 (new AC6 scoped bar: green-by-absence pre-impl, gains meaning only with AC1/AC2 green)
cd apps/gateway && npx jest src/auth/auth.controller.spec.ts -t 'TKT-207x mint: forwards bearer opaquely and never echoes it' --silent → exit 0, Tests: 74 skipped, 74 total (bare -t is VACUOUS GREEN when absent — hence the mandatory awk form)
same command piped to awk '/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {found=1} END {exit !found}' → exit 1 (new AC3 bar RED pre-impl, as expected); the same awk form on an existing test ('rejects a missing token on refresh') → exit 0
```


Implementation evidence (2026-11-05, backend-dev lane):

```
rg -n 'join-ticket' apps/gateway/src/auth/auth.controller.ts → exit 0 (matches at @Post('join-ticket') + route naming in comments)
rg -n 'issueSessionTicket|IssueSessionTicket' apps/gateway/src/auth/backends.ts → exit 0 (iface :213, impl :926+ inside CoreAuthGrpcBackend :539)
cd apps/gateway && npx jest src/auth/auth.controller.spec.ts -t 'TKT-207x mint: forwards bearer opaquely and never echoes it' --silent 2>&1 | awk '/^Tests: / && /[1-9][0-9]* passed/ && !/failed/ {found=1} END {exit !found}' → exit 0 (1 passed, 78 skipped)
same awk form for 'TKT-207x mint: drops absent Origin with no Core call' → exit 0 (1 passed)
same awk form for 'TKT-207x mint: drops non-allowlisted Origin with no Core call' → exit 0 (1 passed)
same awk form for 'TKT-207x mint: response keys are exactly ticket and expires_at' → exit 0 (1 passed)
same awk form for 'TKT-207x mint: bearer is not among response keys' → exit 0 (1 passed)
npx tsc --noEmit (apps/gateway cwd and repo root) → exit 0
npx eslint apps/gateway/src/auth/ (repo root) → exit 0
rg -n 'jwt\.verify|verifyBearerViaValkey|jsonwebtoken' apps/gateway/src/auth/auth.controller.ts apps/gateway/src/auth/backends.ts → exit 1 (no verification-shaped code in mint files)
full spec npx jest src/auth/auth.controller.spec.ts → 75 passed, 4 failed (pre-existing at HEAD: 'login step 2 returns the Core JWT unchanged', 'validate forwards...', 'refresh forwards...' — tokenBody raw vs base64url; 'returns sub + tenant_id + bootstrap credential...' — base64 padding. Foreign lane's tokenBody/banner state; this slice does not touch tokenBody/enroll paths)
npm run proto:generate (apps/gateway) → buf generate succeeded; apps/gateway/src/proto/csprng/auth/v1/auth.ts already carries IssueSessionTicket (issueSessionTicket :493) and is unchanged (not staged); availability/booking formatting churn left unstaged (foreign)
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | supervisor (author/cutter) | Cut: ticket filed, no code landed | Status `draft`; QA gates pending (`pending` roster) |
| 2026-11-05 | backend-dev (pass-1 fix lane) | Promotion pre-flight pass-1 fix: ticket text only, no code landed | Status stays `draft`; gates: doc-integrity + scope-clarity + old/new AC bars executed (see Verification) |
| 2026-11-05 | backend-dev (promotion lane) | Promotion: dual ACCEPT, pass 2 - technical grade B, lifecycle ACCEPT | Status `draft` -> `open`; promotion loop closes 2 of max 10 |

| 2026-11-05 | backend-dev (implementer lane) | Implementation + per-AC evidence (see Verification) | AC1 exit 0, AC2 exit 0, AC3/AC4a/AC4b/AC5a/AC5b awk-form exit 0 (1 passed each), AC4c `npx tsc --noEmit && npx eslint apps/gateway/src/auth/` exit 0, AC6 scoped `rg` exit 1. Full spec: 75 passed / 4 failed — 4 failures pre-existing at HEAD (`tokenBody` raw vs base64url expectation, foreign lane), not touched by this slice. Status stays open; team-lead review + doc-integrity pending. |
| 2026-11-05 | frontend-qa (static QA gate) | 69c165d4: `npx tsc --noEmit` + `npx eslint src/auth/` cwd apps/gateway | tsc exit 0. eslint src/auth/ exit 0 with zero findings, so no touched-vs-pre-existing split was needed. Hygiene on `git show 69c165d4`: jwt.verify/verifyBearerViaValkey/jsonwebtoken rg on controller + backends exit 1; logger lines carry request_id/outcome/latency only; controller returns ticket + expires_at only; Origin gate is CORS_ORIGIN parse with absent or non-allowlisted dropped; tenantMetadataFor merged via metadata.set from metadataFor and is the first auth-backend call site; DTO reads room_id + peer_id only; no secrets. Status stays open; left uncommitted. |
| 2026-11-05 | frontend-testing | 69c165d44891798bbfd6c3fff37d6d4ff773060de independent re-run (HEAD verified = 69c165d4; `git show 69c165d4 --stat` 6 files, `git diff HEAD` on slice paths empty) | AC1 `rg join-ticket auth.controller.ts` exit 0; AC2 `rg issueSessionTicket backends.ts` exit 0; AC3/AC4a/AC4b/AC5a/AC5b jest `-t` awk-form exit 0 each (1 passed each, verified via `-t TKT-207x` run: 5 passed, 74 skipped); AC6 scoped `rg jwt.verify verifyBearerViaValkey jsonwebtoken` on controller+backends exit 1; AC4c `npx tsc --noEmit` (apps/gateway and repo root) exit 0, `npx eslint apps/gateway/src/auth/` exit 0. Full spec `npx jest src/auth/auth.controller.spec.ts` cwd apps/gateway: 75 passed, 4 failed, 79 total, exit 1. Failures (foreign, pre-existing, not in 69c165d4 hunks which are additions-only in spec and do not touch tokenBody/enroll paths): login step 2 tokenBody base64url, validate forwards base64url, refresh forwards base64url, enroll bootstrap credential base64 padding. Slice ledger 5/5 TKT-207x passed. Verdict: PASS slice, foreign red beyond disclosed 4: none. Left uncommitted. |
| 2026-11-05 | frontend-lead (code review) | 69c165d4 graded on the seven criteria (re-ran `npx tsc --noEmit` exit 0, `npx eslint apps/gateway/src/auth/` exit 0 zero findings, AC1/AC2 rg exit 0, AC6 rg exit 1, `jest -t TKT-207x` 5 passed 74 skipped re-run) | grade A — A Quality (follows readCallerIdentity precedent, explicit errors, tsc/eslint clean). B Pragmatic (5 code files + ticket, additions-only, no drive-bys). C Secure (fail-closed Origin before any Core call, sentinel bearer asserted as metadata `Bearer <sentinel>` with no echo/log, no tenant synthesis — Core denies). D Production-grade (dev/test mode = real CoreAuthGrpcBackend against fake ClientGrpc seam vs prod mode = CORE_AUTH_GRPC_CLIENT provider at auth.module.ts:42-47 with CORE_GRPC_URL env, same `this.auth.issueSessionTicket` path resolved in onModuleInit, no fake in serving path). E Testability (5 named HTTP-level tests, negative paths with Core-call-count assertions). F Goal & Scope (goal delivered, AC1-AC6 re-verified, no out-of-scope file). G Hygiene (zero type/lint findings on touched paths, no deprecated APIs). Disclosed dependency: `apps/gateway/src/tenant-context.middleware.ts` (TKT-129 lane, untracked) exists in tree and tsc/eslint pass; landing that file is its owner lane's obligation. Grade A passes the floor; Status stays open pending close rows. |
| 2026-11-05 | frontend-lead (close verdict) | Close: 69c165d4 (impl) + this commit (close) | QA green cited: frontend-testing slice PASS (5/5 TKT-207x, full spec 75 passed / 4 disclosed foreign tokenBody-enroll failures), frontend-qa static PASS (tsc/eslint 0, hygiene clean), frontend-lead code review grade A (row above). AC accounting 9/9 with no waiver — full-suite failures are disclosed foreign follow-ups, ticket's own bars are the named tests + tsc/eslint, all green. Status `open` → `done`; README + parent TKT-207 map cells mirrored in this commit. No session file per brief; no push. |

## Files touched (TKT-207x)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207x-gateway-mint-route.md | cut (this file) | this commit |
| docs/tickets/README.md | index rows (PM-owned; mirrored in the same pass) | this commit |
| docs/tickets/TKT-207-live-session-connect.md | parent subticket-map rows | this commit |
| apps/gateway/src/proto/csprng/auth/v1/auth.ts | regen verified — `IssueSessionTicket` already present (`issueSessionTicket`); no change, not staged | — (verified, no commit) |
| apps/gateway/src/auth/dto.ts | `parseJoinTicketBody` (`{room_id, peer_id}` boundary-only) | this commit (SHA below) |
| apps/gateway/src/auth/backends.ts | `CoreAuthBackend.issueSessionTicket` iface + `CoreAuthGrpcBackend` impl (`metadataFor` + `tenantMetadataFor` merge) | this commit (SHA below) |
| apps/gateway/src/auth/auth.service.ts | `AuthProxyService.issueSessionTicket` thin-proxy (unavailable/translate pattern, req pass-through) | this commit (SHA below) |
| apps/gateway/src/auth/auth.controller.ts | `POST join-ticket` + `mintAllowedOrigins()` (`CORS_ORIGIN` parse) + `parseJoinTicketBody` wiring | this commit (SHA below) |
| apps/gateway/src/auth/auth.controller.spec.ts | 5 named TKT-207x tests + `mintTicket` stub | this commit (SHA below) |
| docs/tickets/TKT-207x-gateway-mint-route.md | cut (this file) - SHA backfill: cut + impl + close + middleware, verified `git log --follow` + `git show --stat` | 9636f6ab24a869421f5b40fa5b91a940585894f7; 69c165d4891798bbfd6c3fff37d6d4ff773060de; 2c00629015c555d5a90665832b03ea500853af1e; c9b845ce358520794f3100221bf050f153993f43 |
| docs/tickets/README.md | index rows (PM-owned; mirrored in the same pass) - SHA backfill: cut + close, verified `git show --stat` | 9636f6ab24a869421f5b40fa5b91a940585894f7; 2c00629015c555d5a90665832b03ea500853af1e |
| docs/tickets/TKT-207-live-session-connect.md | parent subticket-map rows - SHA backfill: cut + close, verified `git show --stat` | 9636f6ab24a869421f5b40fa5b91a940585894f7; 2c00629015c555d5a90665832b03ea500853af1e |
| apps/gateway/src/auth/dto.ts | `parseJoinTicketBody` - SHA backfill: implementation commit, verified `git show --stat 69c165d4` (5 code files) | 69c165d4891798bbfd6c3fff37d6d4ff773060de |
| apps/gateway/src/auth/backends.ts | `CoreAuthBackend.issueSessionTicket` iface + impl - SHA backfill: implementation commit, verified `git show --stat 69c165d4` | 69c165d4891798bbfd6c3fff37d6d4ff773060de |
| apps/gateway/src/auth/auth.service.ts | `AuthProxyService.issueSessionTicket` thin-proxy - SHA backfill: implementation commit, verified `git show --stat 69c165d4` | 69c165d4891798bbfd6c3fff37d6d4ff773060de |
| apps/gateway/src/auth/auth.controller.ts | `POST join-ticket` + `mintAllowedOrigins()` - SHA backfill: implementation commit + middleware follow-up, verified `git show --stat` | 69c165d4891798bbfd6c3fff37d6d4ff773060de; c9b845ce358520794f3100221bf050f153993f43 |
| apps/gateway/src/auth/auth.controller.spec.ts | 5 named TKT-207x tests + `mintTicket` stub - SHA backfill: implementation commit + middleware follow-up, verified `git show --stat` | 69c165d4891798bbfd6c3fff37d6d4ff773060de; c9b845ce358520794f3100221bf050f153993f43 |

## Risks / open questions

- **Row 4's encoding handoff may be unlanded.** The DTO cannot be written without it; this ticket stops at the stub and records the missing path rather than inventing the encoding.
- **Absent `x-tenant-id` fails every mint until [TKT-129](TKT-129-rls-enforcement.md) lands.** Named handoff only (AC STANDARD rule 3) — the gateway must never synthesize a tenant.
- **Gateway compromise now carries a Core credential.** Under M2 the gateway edge sits on the Core-bearer transit path; bearer handling (opaque, no log, no persistence) is load-bearing — the encoding handoff and the Origin backstop bound it.
