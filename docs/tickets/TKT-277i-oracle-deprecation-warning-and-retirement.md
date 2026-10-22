<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-277i — Oracle deprecation warning + retirement (gateway tenant-journey)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`
- **Parent:** [TKT-277 ADR-027 admin-surface separation](TKT-277-adr027-admin-surface-replacement.md)
- **Depends on:** [TKT-277h](TKT-277h-tenant-onboarding-freeze-enforcement.md) (the tenant-onboarding freeze must be in force before the oracle's serving neighbourhood is instrumented)
- **Wave:** 2
- **Blocks:** — (no child depends on this slice; it gates the ORACLE RETIREMENT, which is an operational flip, not a slice)
- **Linked ADRs:** [ADR-027 B1 admin web surface separation](../adr/ADR-027-b1-admin-surface-separation.md) (accepted 2026-10-19; amendment D1/D4/D7 is the authority — D1 places tenant onboarding on the admin surface, D4 names the C# reimplementation in `apps/ops`, D7 keeps the frozen contract fields intact)

## Goal

Every request the gateway's tenant-journey oracle receives is logged with a WARNING carrying a machine-greppable `ORACLE_DEPRECATION` token, so traffic on the old path is visible while the new home is built; and once the new home IS built — and only then, and only with the user's explicit authorization recorded in this ticket — the oracle stops serving: its requests are answered with HTTP **410 Gone** carrying the frozen `ErrorEnvelope` shape and the lifecycle code `oracle_deprecated`, instead of being served.

## Background / context

**The user's directive (2026-10-22, second directive, verbatim):**

> "oracle in gateway must also be frozen and log with warning everytime a request is received. after the new home is built the old oracle is retired and requests will be responded with a deprecation error"

Three consequences follow, and this ticket carries two of them:

1. **The gateway oracle joins the frozen path set.** That half is [TKT-277h](TKT-277h-tenant-onboarding-freeze-enforcement.md)'s — the devops-ci lane extended the commit-time freeze to `apps/gateway/src/tenant-journey/` and landed it in parallel with this cut (the gate's selftest now prints `SELFTEST PASS oracle-frozen` and `SELFTEST PASS deprecation-responder-exempt`, and the gate's own comment names this slice: `apps/gateway/src/oracle-deprecation/` is deliberately NOT frozen). This ticket does NOT touch the freeze gate.
2. **Every request the oracle receives is logged with a WARNING.** This ticket. The warning is the directive's own instrument: while the new home is being built, the old path's traffic must be countable, and the only way to count it is to log it.
3. **After the new home is built, the oracle is RETIRED** and its requests are answered with a deprecation error instead of being served. This ticket builds the MECHANISM; the flip itself is an operational act gated on the precondition recorded below AND on the user's explicit removal authorization.

**What exists today (cut-time ground truth, verified by the commands in `## Verification`):**

- The oracle's served paths are `/api/v1/tenants…` and `/api/v1/slugs…` — the gateway's `api` global prefix (`apps/gateway/src/main.ts:21`) plus the controller's `@Controller('v1')` (`apps/gateway/src/tenant-journey/tenant-journey.controller.ts:46`). No other gateway controller serves those segments: the others are `v1/auth` (`apps/gateway/src/auth/auth.controller.ts:41`), `v1/discovery` (`apps/gateway/src/discovery/discovery.controller.ts:48`) and `v1/audit` (`apps/gateway/src/audit/audit.controller.ts:39`).
- The frozen error envelope shape is exactly `{ code: string; message: string; request_id?: string }` (`apps/gateway/src/tenant-journey/dto.ts:31-35`).
- The oracle's own `context()` reads the `x-request-id` header and falls back to a fresh `randomUUID()` (`apps/gateway/src/tenant-journey/tenant-journey.controller.ts:57`).
- `apps/gateway/src/main.ts` currently carries ANOTHER LANE's uncommitted change (the `TenantContextMiddleware` registration). `apps/gateway/src/app/app.module.ts` is CLEAN. The new middleware is therefore registered from `app.module.ts` — NOT by editing `main.ts`.
- `apps/gateway/src/tenant-journey/jwt-hook.ts` carried an uncommitted change from a lane session that ended without committing (an unreferenced `testBearerToken` helper plus a doc comment duplicating the one HEAD already carries for `readCallerSubject`). On the user's explicit instruction it was INVESTIGATED and REMOVED: it was owned by no ticket, referenced by nothing in the repo (only its own definition and a stale `apps/gateway/dist/…d.ts` artifact), the file's mtime was four days stale, and the scoped suite was green both with and without it. The oracle directory is now byte-identical to HEAD. **This slice touches NOTHING under `apps/gateway/src/tenant-journey/`.**
- The `apps/web` wizard still calls the oracle: `apps/web/src/lib/tenant-journey/api.ts:197` fetches `${gatewayBase()}/api/v1${path}`. **This is the ordering finding** — see `## Flip precondition` and `## Risks / open questions`.

**This is a NEW ticket, not an extension of TKT-049 or TKT-277h.** TKT-049 owns the frozen contract; TKT-277h owns the freeze. This slice is the oracle's LIFECYCLE: the instrumentation and the retirement responder, both deliberately placed OUTSIDE the frozen oracle directory.

## Scope

- In scope:
  - **The deprecation middleware** `apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts` and its jest spec.
  - **Its registration** in `apps/gateway/src/app/app.module.ts` (NestJS `configure(consumer)` / `NestModule`).
  - **The warning contract** — the `ORACLE_DEPRECATION` token, the pinned message shape, the pinned request-id resolution, and the prohibition on logging any credential.
  - **The route-matching rule** — only the oracle's `/v1/tenants` and `/v1/slugs` segments are matched; `v1/auth`, `v1/discovery`, `v1/audit` and every other path are not.
  - **The retirement switch** `CSPRNG_ORACLE_RETIRED` and the **deprecation response** — HTTP 410 Gone with the frozen `ErrorEnvelope` shape and the `oracle_deprecated` code.
  - **The flip precondition's recording** — the `## Flip precondition` section below.
  - **The ticket's own QA evidence** — the AC bars re-run and the `## Audit` rows.
- Out of scope / non-goals:
  - **Any file under `apps/gateway/src/tenant-journey/`** — frozen by [TKT-277h](TKT-277h-tenant-onboarding-freeze-enforcement.md), and the reference the C# port and the path-preservation proof are measured against. The middleware is deliberately OUTSIDE that directory.
  - **`apps/gateway/src/main.ts`** — another lane has uncommitted work there; registration happens in the clean `app.module.ts`.
  - **The freeze gate itself** — `scripts/gate-onboarding-frozen.mjs` and the hook wiring are TKT-277h's, and the devops-ci lane is extending the freeze to the oracle directory in parallel.
  - **The flip of the switch** — an operational act, gated on the `## Flip precondition` below and on the user's authorization. This slice builds the switch; it does not set it.
  - **The `apps/admin` / `apps/ops` work** — [TKT-277d](TKT-277d-journey-rest-reimplementation.md), [TKT-277e](TKT-277e-admin-nextjs-ui.md) and [TKT-277f](TKT-277f-host-routing-edge-wiring.md) own the new home.
  - **Any change to the frozen contract fields** (amendment D7) — placement and lifecycle only.
  - **The `apps/web` trim** — [TKT-277c](TKT-277c-web-wizard-trim.md) owns it; this slice only WAITS on it (see the ordering finding).

### Consumed interfaces — where each boundary sits

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| The oracle's routes and its frozen error shape (`apps/gateway/src/tenant-journey/`) | read-only reference; this ticket's half is the LIFECYCLE response, produced OUTSIDE the frozen directory | [TKT-049](TKT-049-tenant-journey-impl.md) owns the frozen contract; [TKT-277h](TKT-277h-tenant-onboarding-freeze-enforcement.md) owns the freeze over the same directory |
| The `apps/admin` + `apps/ops` new home | consumed — the flip precondition waits on it | [TKT-277d](TKT-277d-journey-rest-reimplementation.md) (the C# reimplementation), [TKT-277e](TKT-277e-admin-nextjs-ui.md) (the UI), [TKT-277f](TKT-277f-host-routing-edge-wiring.md) (host routing) |
| The path-preservation proof | consumed — the flip waits on it | [TKT-277g](TKT-277g-end-to-end-verification.md) owns the differential comparison of the OLD path against the NEW home |
| The `apps/web` trim | consumed — the flip waits on it, because the live wizard still calls the oracle | [TKT-277c](TKT-277c-web-wizard-trim.md) owns the removal of the wizard pages |
| The user's removal authorization | consumed — the flip requires it; this ticket records the row when the user acts | the USER owns the authorization; it is recorded in this ticket's `## Removal authorization` table |
| The gateway's `api` global prefix and the `NestModule` registration seam | this ticket's half — the middleware is registered in `app.module.ts` | the gateway runtime owns the prefix; `main.ts` is another lane's in-flight work and is not edited here |

## Implementation details

<!-- IMPL-DETAILS RULE (user directive 2026-10-15, binding): the details this ticket COMMITS TO are written here, not left to the implementer's discretion. -->

- **The responder lives OUTSIDE the frozen oracle path.** The file is `apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts`; the spec is `apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.spec.ts`. It is deliberately NOT inside `apps/gateway/src/tenant-journey/`, for two reasons that reinforce each other: the oracle directory is frozen by TKT-277h (a file added there would be refused by the commit-time freeze gate), and the deprecation responder must both be committable WHILE the oracle is frozen AND survive the oracle's eventual deletion (a responder that imports from the frozen directory breaks the moment the oracle goes).

- **The frozen envelope shape is reproduced INLINE in the new module.** The responder declares its own local `ErrorEnvelope`-shaped type — `{ code: string; message: string; request_id?: string }` — and does NOT import from `apps/gateway/src/tenant-journey/dto.ts` and does NOT import the oracle's `toEnvelope` helper. The oracle's `dto.ts` is frozen and must not be edited, and the responder must not import from the frozen directory. The two shapes are checked against each other by the field-by-field proof (TKT-277g), not by a shared import.

- **The warning contract — pinned.**
  - The log call is NestJS `Logger.warn` — the repo's convention (`apps/gateway/src/main.ts:66` and `apps/gateway/src/tenant-context.middleware.ts:131` both use it).
  - The message MUST contain the literal token `ORACLE_DEPRECATION` — machine-greppable, countable by an operator.
  - The message shape is exactly: `ORACLE_DEPRECATION method=<METHOD> path=<PATH> request_id=<ID> retired=<true|false>` — the method, the path, the request id and the retirement state, in that order, space-separated `key=value` pairs.
  - The `retired` value is `true` when the switch is ON and `false` when it is OFF, so a single log line states both the traffic and the retirement state.
  - It MUST NEVER log the `Authorization` header, a bearer token, a request body, an idempotency key, or any other credential. The log line is built from the method, the path, the request id and the switch state ONLY.
  - The request id is resolved exactly as the oracle resolves it: the `x-request-id` header if present (trimmed, and only when non-empty), else a fresh `randomUUID()` (`apps/gateway/src/tenant-journey/tenant-journey.controller.ts:57`).

- **The route-matching rule — pinned.** The middleware matches ONLY the oracle's routes: the paths carrying the `/v1/tenants` and `/v1/slugs` segments, served as `/api/v1/tenants…` and `/api/v1/slugs…` behind the gateway's `api` global prefix. The `v1/auth`, `v1/discovery` and `v1/audit` routes and every other path MUST NOT be matched, warned on, or short-circuited. The implementer may match on the full path (including the `api` prefix) or on the `/v1/(tenants|slugs)` segment — **the RULE is pinned, the mechanism is the implementer's** — but the rule is proven by the spec's named tests, not by the registration pattern alone.

- **The retirement switch.** `CSPRNG_ORACLE_RETIRED` — the value `1` or `true` (case-insensitive, surrounding whitespace ignored) means RETIRED; anything else, including the variable being unset, means SERVING. **Default OFF.** The switch is read per request, not cached at module load, so a flip takes effect without a rebuild.

- **The deprecation response — pinned.** With the switch ON, every matched oracle request is answered with HTTP **410 Gone** and a body of EXACTLY the frozen `ErrorEnvelope` shape — `{ code, message, request_id? }` — with `code` = `oracle_deprecated` and `request_id` set to the same request id the warning carries. The `message` names the replacement (the admin surface) and the retirement, and carries no internal detail (no internal path, no host, no backend, no upstream status). The request is NOT forwarded to the oracle when the switch is ON.

- **The `oracle_deprecated` code is a LIFECYCLE code, not a contract field.** It is NOT added to the journey contract's frozen code union, and it does not restate any frozen contract field (amendment D7). The code union lives in the frozen `dto.ts`, which must not be edited; a retired surface's lifecycle response is not a contract field, and the contract's fields (slug rule, idempotency keys, token-free views, state machine, error codes, status-code translation, `ErrorEnvelope` shapes) stand.

- **The registration seam.** The middleware is registered in `apps/gateway/src/app/app.module.ts`, which is CLEAN at cut, via NestJS's `configure(consumer: MiddlewareConsumer)` / `NestModule` (the `AppModule` gains `implements NestModule`). `apps/gateway/src/main.ts` is NOT edited — another lane has uncommitted work there, and the global-prefix/`app.use` seam in `main.ts` is that lane's.

- **The slice touches NOTHING under `apps/gateway/src/tenant-journey/`.** Not the controller, not the service, not the DTOs, not the module — and not `jwt-hook.ts`, whose stray uncommitted hunk was investigated and REMOVED (see `## Background / context` and the decision log) before this slice started. The oracle's contract files are the reference the C# port and the path-preservation proof are measured against; a byte changed here is a broken measurement.

- **The spec's test titles are pinned** (they are what AC1, AC2 and AC3 assert):
  - `warns with ORACLE_DEPRECATION on every oracle request`
  - `defaults the retirement switch OFF when CSPRNG_ORACLE_RETIRED is unset`
  - `answers 410 with the frozen ErrorEnvelope shape and the oracle_deprecated code`
  - `does not warn on v1/auth, v1/discovery or v1/audit routes`
  - `never logs the Authorization header or a request body`

- **The scoped gates for this slice.** The Go-family gates (`go test ./... -coverprofile`, `go vet ./...`) do not apply to a NestJS TypeScript project. The scoped equivalents are: the test gate `npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --silent` → exit 0, and the static gate `npx tsc -p apps/gateway/tsconfig.app.json --noEmit` → exit 0 (verified green at cut) together with `npx nx run gateway:lint` → exit 0. The doc-integrity gate remains the FINAL gate and is unchanged.

## Plan

1. backend-dev: create `apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts` — the pinned warning contract, the pinned route-matching rule, the `CSPRNG_ORACLE_RETIRED` switch, and the 410 deprecation response with the inline frozen envelope shape.
2. backend-dev: create `apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.spec.ts` with the five pinned test titles.
3. backend-dev: register the middleware in `apps/gateway/src/app/app.module.ts` via `configure(consumer)` / `NestModule`. Do NOT edit `apps/gateway/src/main.ts`. Do NOT touch anything under `apps/gateway/src/tenant-journey/`.
4. backend-dev: record the flip precondition and the `## Removal authorization` row shape in this ticket; the row is written only when the user authorizes the retirement.
5. QA gate (owner: backend-testing + backend-qa): run `npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --silent` → exit 0, and `npx tsc -p apps/gateway/tsconfig.app.json --noEmit` → exit 0; then run every AC bar in `## Acceptance criteria` and record the observed outputs in `## Audit`.
6. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Flip precondition

**The switch stays OFF until ALL of the following hold. Then, and only then, an operator sets `CSPRNG_ORACLE_RETIRED=1`.**

| # | Precondition | Owner | Why it is a precondition |
| --- | --- | --- | --- |
| a | [TKT-277d](TKT-277d-journey-rest-reimplementation.md) closed — the C# reimplementation in `apps/ops` | backend-lead | the replacement must exist before the old one stops answering |
| b | [TKT-277e](TKT-277e-admin-nextjs-ui.md) closed — the `apps/admin` UI | frontend-lead | the replacement must be USABLE, not merely present |
| c | [TKT-277f](TKT-277f-host-routing-edge-wiring.md) closed — host routing | devops-deploy | the new home must be REACHABLE on its own origin |
| d | [TKT-277g](TKT-277g-end-to-end-verification.md) closed — the path-preservation proof green | backend-lead + frontend-lead | the old path's behaviour must be PROVED preserved by the new one |
| e | [TKT-277c](TKT-277c-web-wizard-trim.md) closed — the `apps/web` trim landed | frontend-lead | **the live wizard still calls the oracle** — see the ordering finding below |
| f | the USER's explicit removal authorization recorded in this ticket's `## Removal authorization` table | the USER | retiring a serving path is a removal; the standing rule from the user's first directive is unconditional — "no removal without explicit authorization from user" |

**The ordering finding (e) — a constraint the directive's wording does not state.** The directive names only "after the new home is built". But `apps/web/src/lib/tenant-journey/api.ts:197` fetches `${gatewayBase()}/api/v1${path}` — the live `apps/web` wizard calls the oracle on every step of the journey. Retiring the oracle BEFORE the `apps/web` trim lands would break that live wizard: its requests would come back 410 instead of being served. So the trim is a precondition of the retirement, not merely a sibling of it. This is recorded here as this slice's own reasoning, NOT as a restatement of the user's words.

**The second directive is NOT the retirement's authorization.** The directive authorized the freeze, the warning, and the retirement's MECHANISM. The retirement itself is a removal, and the user's first directive makes removal conditional on an explicit authorization that has not been given. AC6 is designed to FAIL until the user acts.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| --- | --- | --- | --- |
| 2026-10-22 | The responder lives OUTSIDE the frozen oracle path and reproduces the frozen envelope shape INLINE | Two independent reasons point the same way. (1) The oracle directory is frozen by TKT-277h: a new file under `apps/gateway/src/tenant-journey/` would be refused by the commit-time freeze gate, so the instrumentation could not be committable while the freeze holds — and the warning is needed DURING the freeze, which is exactly the window the freeze covers. (2) The oracle will eventually be deleted; a responder that imports the oracle's `toEnvelope` or its `ErrorEnvelope` type breaks the moment the oracle goes, and the deprecation responder is the one piece that must outlive it. Reproducing the shape inline keeps the responder independent of the oracle's lifetime. | Importing the oracle's `toEnvelope` (rejected: it couples the responder's lifetime to the oracle's — the responder would break exactly when the oracle is retired); putting the responder in the oracle directory (rejected: the freeze refuses it, and the directory is the oracle's, not the lifecycle's); a shared `ErrorEnvelope` in a third location (rejected: that is a second contract surface to keep in step with a FROZEN contract, for a shape that is three fields) |
| 2026-10-22 | The deprecation response is 410 + the frozen shape + a LIFECYCLE code, and does NOT extend the frozen contract's code union | Amendment D7 freezes the contract fields (slug rule, idempotency keys, token-free views, state machine, error codes, status-code translation, `ErrorEnvelope` shapes). A retired surface's lifecycle response is not one of those contract fields: it is the answer to "this endpoint no longer serves", and it is produced by a module that is not the contract. 410 Gone is the honest status — the resource is permanently unavailable, and it is a legible signal to a straggler client rather than a 404 that reads like a typo or an outage. The code union lives in the frozen `dto.ts`, which must not be edited. | Adding `oracle_deprecated` to the frozen code union (rejected: the union lives in the frozen `dto.ts` — editing it would edit the oracle's contract, which TKT-277h freezes and TKT-277g measures against); 404 Not Found (rejected: it is indistinguishable from a wrong URL and reads like an outage rather than a retirement); 503 Service Unavailable (rejected: it says "try again later", which is false — the surface is retired, not temporarily down); a bare 410 with no body (rejected: the frozen envelope is the shape every client already parses, so the straggler gets a code it can branch on) |
| 2026-10-22 | The flip waits on the `apps/web` trim as well as on the new home | The live `apps/web` wizard calls the oracle on every journey step — `apps/web/src/lib/tenant-journey/api.ts:197` fetches `${gatewayBase()}/api/v1${path}`. Retiring the oracle first turns that live path's responses into 410s, which breaks a working product flow in exchange for no benefit: the retirement is about the oracle's lifecycle, not about cutting off a caller that has not been moved yet. The directive names only "after the new home is built"; the trim is the ordering constraint the directive's wording does not state, and it is recorded here as this slice's own reasoning rather than as a restatement of the user's words. | Flipping on the new home alone (rejected: it breaks the live wizard — `apps/web/src/lib/tenant-journey/api.ts:197` is the evidence); treating the trim as irrelevant because "the wizard is being replaced" (rejected: the replacement is not in place until the trim lands, and the oracle is the only thing serving the wizard meanwhile); making the trim a non-blocking side note (rejected: a non-blocking note is not a gate, and the gate is the whole point) |
| 2026-10-22 | The retirement is a REVERSIBLE SWITCH, not a code deletion | A retired surface that answers 410 with a legible `oracle_deprecated` code tells a straggler client exactly what happened and where to go; a deleted module answers 404, which is indistinguishable from a mistake and looks like an outage. A config switch is also reversible — an operator can put the surface back — whereas a code deletion needs a redeploy, and a redeploy of a broken surface is slower and riskier than flipping a variable. The switch keeps the oracle's bytes intact, so the C# port and the path-preservation proof keep measuring against the same reference. | Deleting the middleware/oracle at retirement (rejected: a 404 reads like an outage, and the deletion is not reversible without a redeploy); a one-way retirement behind a build flag (rejected: a build flag still needs a build, and the surface's bytes change — this ticket's whole design keeps the oracle's bytes stable); an in-code constant flipped by a source edit (rejected: a source edit is a change to a frozen surface's neighbourhood, and it is not an operational act) |
| 2026-10-22 | The retirement requires the USER's explicit authorization, even though the directive names the end state | The user's FIRST directive is unconditional: "no removal without explicit authorization from user". Retiring a serving path IS a removal — the surface stops answering. The second directive authorizes the freeze, the warning, and the retirement's MECHANISM; it does not perform the removal, and the same sentence that forbids removal without explicit authorization is not itself that authorization. Inferring consent from a directive that scoped itself to the mechanism would let an agent satisfy the condition with the act that states the condition — the same reasoning the parent recorded for TKT-277c's trim. | Treating the second directive as the authorization (rejected: it would let an agent infer consent from a directive that scoped itself to the mechanism, and the first directive's condition is unconditional); recording a `user` authorization row now (rejected: no user act has occurred — recording one would fabricate the authorization, and AC6 is required to FAIL until the user acts); treating the retirement as "not a removal because the code is not deleted" (rejected: the oracle stops SERVING — a caller that can no longer create a tenant is, functionally, removed) |
| 2026-10-22 | Status cut `open` (not `draft`) | The README's open bar is met at cut: the scope is stated with both boundary lists and the consumed-interfaces boundary table, every AC carries a command-based pass bar, the responsible agent is named, and the work may land. The precedent is the eight sibling children of this family, all of which were cut `open` on the same reasoning (TKT-277a, 277b, 277c, 277d, 277e, 277f, 277g and 277h). | `draft` (rejected: the open bar is met — a promotion pre-flight would run the AC bars against work that does not exist yet, which proves nothing about the slice); `in-progress` (rejected: no green slice has landed — in-progress requires a landed slice) |
| 2026-10-22 | Priority P3 | The README's P3 band: "Enabling work on an accepted decision — the repo has decided (accepted ADR, user directive, ratified product number) and this ticket builds it while other work waits, but nothing is currently broken." ADR-027 is accepted (2026-10-19) and the user's 2026-10-22 directive is explicit; this slice builds the oracle's lifecycle while other work waits. Nothing is broken — the oracle serves correctly today, and this slice only adds a warning plus a switch that is OFF. P3 matches the whole family (277a–277h are all P3). | P0/P1 (rejected: no live-path defect — the oracle answers correctly today; P1 is a wrong answer to a real caller, which is the opposite of the truth here); P2 (rejected: no data-integrity risk in landed code); P4 (rejected: this is not a ruled control being enforced — the freeze gate is TKT-277h's, and this slice's switch is a lifecycle instrument, not a security control); P5/P6 (rejected: this is product-surface work on an accepted ADR, not build/CI enablement, and it changes runtime behaviour so it is not record-correctness bookkeeping) |
| 2026-10-22 | The stray `jwt-hook.ts` hunk was INVESTIGATED and REMOVED, on the user's explicit instruction — and AC5's bar was WIDENED to the whole oracle directory as a result | The user's instruction was *"check if the uncommitted foreign hunk is needed to be committed at all or owned by another ticket otherwise it is safe to remove"*. The investigation answered it: the hunk was owned by NOTHING (no ticket, no session section recorded it) and needed by NOTHING (the `testBearerToken` helper it added was referenced nowhere in the repo — only by its own definition and by a stale `apps/gateway/dist/…d.ts` build artifact — and its doc comment DUPLICATED the one HEAD already carries for the existing `readCallerSubject`). The file's mtime was 2026-10-18, four days stale, from a lane session that ended without committing; and the scoped suite was green both with and without it (`npx nx run gateway:test -- --testPathPatterns=tenant-journey --silent` → 3 suites / 47 tests passed). It was therefore safe to remove, and it was removed. **The consequence for this ticket is that AC5's bar got STRONGER, not weaker.** The bar was the four contract files with `jwt-hook.ts` EXCLUDED, and the stated reason for that exclusion — *"a foreign lane's uncommitted change in the same directory would make the assertion ambiguous"* — is now GONE, because the directory is byte-identical to HEAD. The bar now reads `git diff --quiet HEAD -- apps/gateway/src/tenant-journey/` and covers the WHOLE oracle directory, which is what the bar always meant to assert. | Committing the hunk as part of some ticket (rejected: no ticket owns it, and a commit needs an owner — that is the rule the hunk was orphaned by); keeping the hunk and keeping AC5 narrow (rejected: the ambiguity that justified the narrow bar no longer exists, so a narrow bar would be an unjustified weakening kept alive by a stale reason); widening AC5 WITHOUT removing the hunk (rejected: the bar would then fail on a change this slice did not make, and a regression guard that fails for foreign reasons stops being a guard); leaving the three ticket statements stale (rejected: the ticket is the shared ground truth — a statement that says a pending change is pending when it has been removed sends the next lane looking for a conflict that does not exist) |
| 2026-10-22 | The route matcher is anchored on the `/v1/tenants` and `/v1/slugs` SEGMENT PAIR, the registration is BROAD, and the path used for matching and logging is the pathname WITHOUT the query string | The ticket pins the RULE and leaves the mechanism to the implementer. Three choices carry it. (1) The matcher anchors on the segment pair `/v1/tenants` or `/v1/slugs` with SEGMENT boundaries (the segment must be followed by `/` or the end of the path), so it is indifferent to whether the gateway's `api` global prefix is present, and a near miss like `/api/v1/tenantsfoo` is not the oracle's route. (2) The registration is deliberately BROAD — every request under the global prefix — and the responder decides which requests are oracle requests. Registering on the oracle's own route table would couple the responder's lifetime to the oracle's, which is exactly what this slice must not do: the responder has to keep answering 410 after the oracle's bytes are gone. (3) The path is taken WITHOUT the query string, because a query string can carry a credential and neither the log line nor the route match may ever see one. | Matching on the full `/api/v1/...` path (rejected: it hard-codes the global prefix into the matcher and breaks if the prefix is ever reconfigured, for no gain — the segment pair is the stable part); matching on a bare substring such as `includes('tenants')` (rejected: it over-matches — `/api/v1/tenantsfoo` and any future path carrying the word would be warned on and short-circuited); registering the middleware on the oracle's controller or its explicit route list (rejected: it imports the frozen directory, which the freeze gate refuses and which the responder must outlive); logging the raw URL (rejected: the query string is untrusted input and may carry a token) |

## Acceptance criteria

<!-- AC STANDARD: each AC carries its own pass bar — one command with an expected output/exit code. -->
<!-- TESTED at cut: every bar was run verbatim and its REAL output is recorded in `## Verification`. AC1–AC3 are correctly UNSATISFIED (the module does not exist yet). AC4's bars split: bar 1 is correctly UNSATISFIED (the module does not exist yet) and bar 2 PASSES — the devops-ci lane landed the selftest's sixth case, `deprecation-responder-exempt`, in parallel with this cut. AC5 PASSES at cut and is a REGRESSION GUARD — it must CONTINUE to pass after the slice lands. AC6 is correctly UNSATISFIED (no authorization row). AC7 PASSES at cut (the precondition is recorded in this file). -->

- [ ] AC1 — every oracle request is logged with a warning carrying the `ORACLE_DEPRECATION` token, and no credential is logged. Pass bar: `grep -c "ORACLE_DEPRECATION" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts` → prints ≥ 1; and `npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --silent` → exit 0, with the spec's test titles including one named for the per-request warning. (The test-title grep is the load-bearing assertion — `nx`'s exit code alone is not: a suite with no matching test file can exit 0.)
- [ ] AC2 — the retirement switch defaults OFF: the module reads `CSPRNG_ORACLE_RETIRED`, and with the variable unset the oracle still serves. Pass bar: `grep -c "CSPRNG_ORACLE_RETIRED" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts` → prints ≥ 1; and the jest run from AC1 passes with a test title asserting the default is off.
- [ ] AC3 — with the switch ON, every oracle request is answered 410 with the frozen envelope shape and the `oracle_deprecated` code. Pass bar: the jest run from AC1 passes with test titles asserting the 410 status, the `code`, and the exact body keys (`code`, `message`, `request_id`); and `grep -c "oracle_deprecated" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts` → prints ≥ 1.
- [ ] AC4 — the responder is decoupled from the frozen oracle module (it can outlive it) and is committable while the oracle is frozen. Pass bar: `test -f apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts && ! grep -q "tenant-journey" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts && echo "deprecation responder is decoupled from the frozen oracle"` → exit 0, prints the message; and `node scripts/gate-onboarding-frozen.mjs --selftest | grep -c "SELFTEST PASS deprecation-responder-exempt"` → prints `1`.
- [ ] AC5 — the frozen oracle's contract files are untouched by this slice. Pass bar: `git diff --quiet HEAD -- apps/gateway/src/tenant-journey/` → exit 0. (**STRENGTHENED at implementation time, 2026-10-22:** the bar was the four contract files only, with `jwt-hook.ts` excluded because a foreign lane's uncommitted change in the same directory made the assertion ambiguous. That change was investigated and REMOVED on the user's explicit instruction — the oracle directory is now byte-identical to HEAD — so the reason for the narrower bar is gone and the bar now covers the WHOLE oracle directory. The bar got STRONGER, not weaker; see the decision log.)
- [ ] AC6 — the retirement requires an explicit user authorization recorded in this ticket. Pass bar: `grep -cE "^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| user \|" docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md` → prints ≥ 1; exit 0. (**Designed to FAIL today** — the 2026-10-22 directive authorized the freeze, the warning and the retirement's MECHANISM, not the retirement itself; no such row may be written now.)
- [ ] AC7 — the flip precondition is recorded in the ticket. Pass bar: `grep -cE "TKT-277c|TKT-277d|TKT-277e|TKT-277f|TKT-277g" docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md` → prints ≥ 5; exit 0. (Every slice the flip waits on is named.)

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Removal authorization

**No removal authorization has been given.** The retirement of the gateway's tenant-journey oracle stops a serving path — it is a removal, and the user's first directive makes removal conditional on an explicit authorization. The table below is where that authorization is recorded; its `Authorizer` column is filled with the literal `user` only when the user authorizes the retirement, and AC6's pass bar counts exactly that. Until the row exists, AC6 prints 0, the switch stays OFF, and the oracle keeps serving.

**The user's 2026-10-22 second directive is NOT the retirement's authorization.** That directive authorized the FREEZE, the WARNING, and the retirement's MECHANISM. It did not perform the retirement. Recording the directive as that authorization would fabricate consent — the same reasoning the parent recorded for the `apps/web` trim.

| Date | Authorizer | Scope authorized | Evidence |
| --- | --- | --- | --- |
| — | — | — | No authorization has been given yet. This row is written only when the user authorizes the retirement — with the date, the literal `user` as the Authorizer, the scope authorized, and the quoted authorization as the evidence. |

## Verification

Every AC bar re-run verbatim at the cut (2026-10-22, this lane: project-manager). **The slice is CUT, not landed** — the module does not exist yet, so AC1–AC3 and AC4's first bar are correctly UNSATISFIED; AC4's second bar PASSES (the devops-ci lane landed the selftest's sixth case in parallel with this cut); AC5 is a REGRESSION GUARD that passes today and must keep passing; AC6 is correctly UNSATISFIED by design; AC7 passes at cut because the precondition is recorded in this file.

```
grep -c "ORACLE_DEPRECATION" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts
  → grep: apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts: No such file or directory
    exit 2. CORRECTLY UNSATISFIED: the module does not exist yet. [AC1 bar 1]

npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --silent
  → exit 1 — "No tests found, exiting with code 1 / Run with `--passWithNoTests` to exit with code 0";
    "54 files checked", "testMatch: **/?(*.)+(spec|test).?([mc])[jt]s?(x) - 9 matches",
    "Pattern: oracle-deprecation - 0 matches"; NX reports "Running target test for project gateway failed".
    CORRECTLY UNSATISFIED: the spec does not exist yet. [AC1 bar 2]

grep -c "CSPRNG_ORACLE_RETIRED" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts
  → grep: apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts: No such file or directory
    exit 2. CORRECTLY UNSATISFIED: the module does not exist yet. [AC2 bar 1]

grep -c "oracle_deprecated" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts
  → grep: apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts: No such file or directory
    exit 2. CORRECTLY UNSATISFIED: the module does not exist yet. [AC3 bar 2]

test -f apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts && ! grep -q "tenant-journey" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts && echo "deprecation responder is decoupled from the frozen oracle"
  → exit 1 (the `test -f` fails; the file does not exist, so the chain short-circuits before the grep).
    CORRECTLY UNSATISFIED: the module does not exist yet. [AC4 bar 1]

node scripts/gate-onboarding-frozen.mjs --selftest | grep -c "SELFTEST PASS deprecation-responder-exempt"
  → 1 — exit 0. PASS. [AC4 bar 2]
    The devops-ci lane landed the oracle freeze and the selftest's sixth case in parallel with this cut.
    The selftest's stdout at the cut is EXACTLY six lines:
      SELFTEST PASS apps/admin-exempt
      SELFTEST PASS frozen-blocked
      SELFTEST PASS waiver-required
      SELFTEST PASS waiver-accepted
      SELFTEST PASS oracle-frozen
      SELFTEST PASS deprecation-responder-exempt
    (stderr carries two NOTEs: `deletion-coverage` and `oracle-deletion-coverage`.)
    The gate's own comment names this slice: `apps/gateway/src/oracle-deprecation/` is deliberately NOT
    frozen — "the instrumentation TKT-277i adds ... lives OUTSIDE the oracle directory on purpose".

git diff --quiet HEAD -- apps/gateway/src/tenant-journey/tenant-journey.controller.ts apps/gateway/src/tenant-journey/tenant-journey.service.ts apps/gateway/src/tenant-journey/dto.ts apps/gateway/src/tenant-journey/tenant-journey.module.ts
  → exit 0 — PASS. The oracle's contract files are byte-identical to HEAD. This is a REGRESSION GUARD:
    it passes today and must CONTINUE to pass after this slice lands. [AC5]

grep -cE "^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| user \|" docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md
  → 0 — exit 1 (grep found no match). CORRECTLY UNSATISFIED BY DESIGN: the user's second directive is NOT
    the retirement's authorization. [AC6]

grep -cE "TKT-277c|TKT-277d|TKT-277e|TKT-277f|TKT-277g" docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md
  → 16 — exit 0. PASS: every slice the flip waits on is named (277c, 277d, 277e, 277f, 277g). [AC7]
```

### The other gates, observed at the cut

```
node scripts/gate-ticket-uniqueness.mjs        → exit 0 — PASS (TKT-277i is a lettered child of 277; no duplicate)
node scripts/gate-ticket-scope-clarity.mjs    → exit 0 — REGRESSION=0
node scripts/gate-doc-integrity.mjs --quiet   → exit 0 — VERDICT: PASS, REGRESSION=0
node scripts/gate-session-stamp-order.mjs     → 0 violations
node scripts/gate-session-stamp-future.mjs    → AHEAD=0
npx tsc -p apps/gateway/tsconfig.app.json --noEmit → exit 0 (the scoped static gate for this slice's stack)
```

### The implementation pass (2026-10-22, this lane: backend-dev)

**The slice is LANDED as code.** The module, its spec and the registration exist; the ACs are NOT ticked and `Status` is NOT flipped — the QA lane and the closer own those.

```
npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --silent
  → exit 0 — "Test Suites: 1 passed, 1 total"; "Tests: 5 passed, 5 total". [AC1 bar 2]

npx jest --config apps/gateway/jest.config.ts --testPathPatterns oracle-deprecation --verbose --reporters=default
  → exit 0 — the FIVE PINNED TITLES, verbatim:
      ✓ warns with ORACLE_DEPRECATION on every oracle request
      ✓ defaults the retirement switch OFF when CSPRNG_ORACLE_RETIRED is unset
      ✓ answers 410 with the frozen ErrorEnvelope shape and the oracle_deprecated code
      ✓ does not warn on v1/auth, v1/discovery or v1/audit routes
      ✓ never logs the Authorization header or a request body
    (the title list is printed by jest's `default` reporter; the nx jest preset's own reporter
     prints only the totals, which is why the title list is taken from the direct jest run.)

grep -c "ORACLE_DEPRECATION" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts
  → 6 — exit 0. PASS. [AC1 bar 1]

grep -c "CSPRNG_ORACLE_RETIRED" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts
  → 2 — exit 0. PASS. [AC2 bar 1]

grep -c "oracle_deprecated" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts
  → 2 — exit 0. PASS. [AC3 bar 2]

test -f apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts && ! grep -q "tenant-journey" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts && echo "deprecation responder is decoupled from the frozen oracle"
  → "deprecation responder is decoupled from the frozen oracle" — exit 0. PASS. [AC4 bar 1]
    (the responder imports NOTHING from the frozen directory and does not even NAME it in a
     comment — the string `tenant-journey` does not occur in the file at all.)

node scripts/gate-onboarding-frozen.mjs --selftest | grep -c "SELFTEST PASS deprecation-responder-exempt"
  → 1 — exit 0. PASS. [AC4 bar 2]  (still green after this slice landed: the responder's own
    path is not frozen, so the slice commits freely.)

git diff --quiet HEAD -- apps/gateway/src/tenant-journey/
  → exit 0 — PASS. The WHOLE oracle directory is byte-identical to HEAD. [AC5, STRENGTHENED bar]

grep -cE "^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| user \|" docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md
  → 0 — exit 1. CORRECTLY UNSATISFIED BY DESIGN: the user's second directive is NOT the
    retirement's authorization, and no `user` row may be written until the user acts. [AC6]

grep -cE "TKT-277c|TKT-277d|TKT-277e|TKT-277f|TKT-277g" docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md
  → 16 — exit 0. PASS: every slice the flip waits on is named. [AC7]
```

### The other gates, observed at the implementation pass

```
npx tsc -p apps/gateway/tsconfig.app.json --noEmit   → exit 0 (the scoped static gate)
npx nx run gateway:lint                               → exit 0 — 14 warnings, 0 errors, NONE in this
                                                       slice's files (they are in audit/, discovery/ and
                                                       proto/ — foreign lanes' files)
npx nx run gateway:test -- --silent                   → "Test Suites: 1 failed, 9 passed, 10 total";
                                                       "Tests: 3 failed, 187 passed, 190 total"
  The 3 failures are a BASELINE in a file this slice did NOT touch:
  apps/gateway/src/auth/auth.controller.spec.ts —
    · proxy transparency (stub backends) › login step 2 returns the Core JWT unchanged
    · proxy transparency (stub backends) › validate forwards the assertion and returns the Core JWT unchanged
    · proxy transparency (stub backends) › refresh forwards the presented token and returns the new JWT unchanged
  PROVEN pre-existing, twice:
    (a) the auth spec alone: "Tests: 3 failed, 68 passed, 71 total";
    (b) the whole gateway suite with this slice's spec EXCLUDED:
        "Test Suites: 1 failed, 8 passed, 9 total"; "Tests: 3 failed, 182 passed, 185 total".
    With the slice included the totals are 187 passed / 190 total — exactly the 5 new tests, and
    no new failure. `apps/gateway/src/auth/auth.controller.spec.ts` is unmodified in the working
    tree (last commit 188aeb7d), so the reds are not this slice's and are NOT fixed here.
```

### The registration seam, proven against the REAL `AppModule`

The committed spec registers the responder through the same exported route constant the app
module uses, but on a minimal test module. The REAL app module was additionally exercised
end-to-end (a temporary, throwaway harness — NOT committed — that booted the real `AppModule`
with the gateway's `api` global prefix):

```
CSPRNG_ORACLE_RETIRED=1  →  POST /api/v1/tenants
  → 410 {"code":"oracle_deprecated",
         "message":"This tenant journey endpoint has been retired. Use the admin surface for tenant onboarding.",
         "request_id":"scratch-1"}
  → the oracle's controller was NOT reached (the request was answered by the responder)
POST /api/v1/auth/login → 400 (the auth controller's own validation error — NOT short-circuited)
GET  /healthz           → 200 (the platform probe is untouched)
```

**A jest-sandbox caveat, recorded because it will bite the next lane.** The switch is read from
`process.env` per request, and the jest sandbox gives each test file a COPY of the process
environment. A runtime write of a NEW variable inside a test is visible to the code that wrote
it, but it can be LOST when the test file's import graph pulls in the whole app module — the
copy is rebuilt/replaced somewhere in that import chain. The spec works because it boots a
minimal test module; the app-module-level proof above was therefore run with the switch
present in the REAL process environment (`CSPRNG_ORACLE_RETIRED=1 …`), where it is read
correctly. **In production there is no sandbox: `process.env` is the process environment, so
the per-request read is exact.** This is recorded as a RISK, not as a defect in the responder.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-22 | project-manager | Ticket cut: scope + command-based ACs + owner stated; every AC bar run and observed at cut (AC1–AC4 correctly unsatisfied, AC5 passing as a regression guard, AC6 correctly unsatisfied by design, AC7 passing) | gates run pre-commit; see `## Verification`; landing SHA appended at close |
| 2026-10-22 | backend-dev | Implementation: the responder, its spec and the `app.module.ts` registration landed. Scoped suite 5/5 with the five pinned titles; `tsc` exit 0; `gateway:lint` exit 0 (0 errors, 14 pre-existing warnings, none in this slice's files); full gateway suite 187 passed / 3 failed / 190 total, the 3 reds a proven baseline in `apps/gateway/src/auth/auth.controller.spec.ts` (this slice did not touch it). Every AC bar re-run: AC1, AC2, AC3, AC4, AC5 (strengthened bar), AC7 PASS; **AC6 correctly FAILS at 0** — the retirement is NOT authorized and the switch stays OFF. The two ticket corrections (the `jwt-hook.ts` hunk was investigated and REMOVED; AC5's bar widened to the whole oracle directory) are recorded above and in the decision log. | code commit `1bdd25d4` (`feat(gateway): warn and deprecate the tenant-journey oracle`) — one scope root, `apps/gateway`; the ticket record and the session section ride in the companion docs commit, whose SHA is appended at close. See `## Verification` → "The implementation pass"; the ACs are deliberately left UNticked and `Status` is deliberately left `open` — QA and the closer own both |

## Risks / open questions

- **The ordering finding — the `apps/web` wizard still calls the oracle, so the retirement must NOT precede the trim.** `apps/web/src/lib/tenant-journey/api.ts:197` fetches `${gatewayBase()}/api/v1${path}`; that is the live wizard's client for every step of the tenant journey (create, patch, status, complete, retry, invitations). If the switch is flipped before [TKT-277c](TKT-277c-web-wizard-trim.md) lands, those requests come back 410 and a working product flow breaks. The trim is therefore precondition (e) of the `## Flip precondition` table, alongside the new home, the path-preservation proof and the user's authorization. The directive's wording names only "after the new home is built" — this ordering constraint is this slice's own reasoning, recorded as such and not as a restatement of the user's words.
- **`apps/gateway/src/tenant-journey/jwt-hook.ts` carried an uncommitted change from a lane session that ended without committing** (an unreferenced `testBearerToken` helper, plus a doc comment duplicating the one HEAD already carries for `readCallerSubject`). It was investigated on the user's explicit instruction — *"check if the uncommitted foreign hunk is needed to be committed at all or owned by another ticket otherwise it is safe to remove"* — and REMOVED: no ticket and no session section recorded it, no code in the repo referenced it (only its own definition and a stale `apps/gateway/dist/…d.ts` artifact), the file's mtime was four days stale, and the scoped suite was green both with and without it (`npx nx run gateway:test -- --testPathPatterns=tenant-journey --silent` → 3 suites / 47 tests passed). The oracle directory is now byte-identical to HEAD, so AC5's bar was WIDENED from the four contract files to the WHOLE directory. This slice touches NOTHING in the oracle directory either way.
- **`apps/gateway/src/main.ts` carries another lane's uncommitted change** (the `TenantContextMiddleware` registration). This slice does not edit `main.ts`; the middleware is registered in the clean `apps/gateway/src/app/app.module.ts`. If the implementer finds `app.module.ts` dirty by the time they start, they must escalate rather than stage another lane's hunks.
- **The warning's log volume is one line per oracle request.** That IS the directive's intent — every request the oracle receives is logged with a warning — and it is what makes the old path's traffic countable while the new home is built. Operators should size their log sink for it: a busy wizard produces a warning per step. The line is deliberately small (method, path, request id, retirement state) and carries no body, no header and no credential, so the volume is lines, not bytes.
- **The responder must keep working after the oracle is deleted.** That is why it lives outside the frozen directory and reproduces the envelope shape inline. A future slice that removes `apps/gateway/src/tenant-journey/` must leave `apps/gateway/src/oracle-deprecation/` intact and still registered in `app.module.ts` — the retirement's whole purpose is to keep answering 410 after the oracle's bytes are gone. Recorded here so the deleting lane knows the boundary.
- **The oracle directory IS frozen, and the freeze's exemption for this slice is PROVEN.** The devops-ci lane landed the oracle freeze in parallel with this cut: `apps/gateway/src/tenant-journey/` is now a frozen prefix (the selftest's `oracle-frozen` case proves a MODIFIED and a DELETED oracle path are both refused with no waiver), and `apps/gateway/src/oracle-deprecation/` is deliberately NOT frozen — the selftest's `deprecation-responder-exempt` case proves the exemption. This slice therefore works AROUND the freeze by living outside the frozen directory, and its own path is committable. The escalation path, if the gate ever refuses this slice's files, is the TKT-277h lane — not a waiver.
- **The `oracle_deprecated` code is a NEW string in the corpus.** Any client that branches on the frozen code union will see an unknown code. That is intended (it is a lifecycle code, not a contract field) and it is why the `message` names the replacement — but a client that hard-fails on an unknown code would need to be updated before the flip. No such client exists today: `apps/web/src/lib/tenant-journey/api.ts` reads `envelope.code` as an opaque string and surfaces it, it does not switch on it.
- **The registration's route pattern is Express-5 syntax.** `ORACLE_DEPRECATION_ROUTE` is `'{*path}'`, the wildcard of path-to-regexp v8, which is what the gateway's Express 5 uses (`apps/gateway/package.json` pins `express@^5.2.1`; the resolved copy is 5.2.1). Under an Express 4 downgrade the pattern would silently stop matching and the warning would stop firing — a silent failure, not a crash. The app module and the spec share the SAME exported constant, so the two cannot drift apart; and the responder's behaviour is proven by a real HTTP round trip, not by the registration string alone. A downgrade of the gateway's express major version must be checked against this constant.
- **The switch is read from `process.env`, and a jest test file gets a COPY of the process environment.** Inside jest, a runtime write of a NEW environment variable is visible to the code that wrote it but can be LOST when the test file's import graph pulls in the whole app module (the copy is replaced somewhere in that import chain). This bit the app-module-level verification of this slice, and it is why that verification was run with the switch present in the REAL process environment. **In production there is no sandbox** — `process.env` is the process environment and the per-request read is exact. It is recorded so the next lane does not read a jest artifact as a responder defect.
- **The warning is emitted by `Logger.warn` on the responder's own logger, so its line is prefixed by the logger's context** (`OracleDeprecationMiddleware`). The PINNED part — the token and the `key=value` pairs — is the message itself; the context is NestJS's own prefix, exactly as on every other `Logger.warn` in the gateway. An operator greps for the literal `ORACLE_DEPRECATION`, which is present in the message.

## Files touched (TKT-277i)

- `docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md` — new ticket (this file): the pinned warning contract, the pinned route-matching rule, the retirement switch, the 410 deprecation response, the `## Flip precondition` table, the `## Removal authorization` table (its row deliberately EMPTY), the seven AC bars, the decision log, the `## Verification` evidence and the `## Audit` row. Landing SHA appended at close.
- `docs/tickets/TKT-277-adr027-admin-surface-replacement.md` — the parent: the slice-table row for TKT-277i, AC1's bar count (8 → 9), the wave-2 prose, two decision-log rows (the second directive; the ordering finding), the ordering-finding Risk, and the `## Files touched` append.
- `docs/tickets/README.md` — index row added for TKT-277i (status `open`, priority P3, tags `backend`).

### The implementation pass (2026-10-22, this lane: backend-dev)

- `apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts` — NEW: the responder. The pinned warning contract (`ORACLE_DEPRECATION` + the `method=… path=… request_id=… retired=…` shape, built from those four values ONLY), the pinned request-id resolution, the `CSPRNG_ORACLE_RETIRED` switch read PER REQUEST, the inline `ErrorEnvelope` shape, the segment-bounded route matcher, and the 410 `oracle_deprecated` answer. Imports nothing from the frozen oracle directory — and does not name it.
- `apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.spec.ts` — NEW: the five pinned test titles, verbatim. The 410 case is a real HTTP round trip through a Nest application that registers the responder exactly as the app module does.
- `apps/gateway/src/app/app.module.ts` — the registration only: `AppModule implements NestModule`, and `configure(consumer)` applies the responder for every request under the global prefix via the exported `ORACLE_DEPRECATION_ROUTE`. Nothing else in that file changed.
- `docs/sessions/2026-10-22.md` — this slice's session section.
- `docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md` — this file: the two corrections (the `jwt-hook.ts` hunk was investigated and REMOVED; AC5's bar widened to the whole oracle directory), two decision-log rows, the implementation-pass `## Verification` block, the `## Audit` row and the `## Files touched` append.
- **NOT touched:** anything under `apps/gateway/src/tenant-journey/`, `apps/gateway/src/main.ts`, `scripts/`, `.husky/`, any ADR, any other ticket, `docs/tickets/README.md`.
