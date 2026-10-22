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
  - The log call is NestJS `Logger.warn` — the repo's convention for a warning (`apps/gateway/src/tenant-context.middleware.ts:131` and `:139` both call `this.logger.warn(...)` on a class logger, which is exactly the shape used here). (**CORRECTED at the QA gate, 2026-10-22:** the original text also cited `apps/gateway/src/main.ts:66`; that file contains NO `Logger.warn` call at all — `grep -n "warn" apps/gateway/src/main.ts` returns no output, in HEAD and in the working tree — and its logger calls are `Logger.log` (the boot URL at line 66). The convention claim itself stands on the `tenant-context.middleware.ts` citation; the false `main.ts` citation is removed. See the decision log.)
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
| 2026-10-22 | The 3 red tests in the full gateway suite are a FOREIGN BASELINE, and the determination is recorded here rather than the reds being fixed or the slice's gate being waived | The implementer's report asserted the 3 reds in `apps/gateway/src/auth/auth.controller.spec.ts` were pre-existing. A testing gate that ACCEPTS an implementer's own baseline claim proves nothing, so this lane re-derived it: the auth spec ALONE gives "3 failed, 68 passed, 71 total", and the whole gateway suite with the new spec EXCLUDED gives "Test Suites: 1 failed, 8 passed, 9 total" / "Tests: 3 failed, 182 passed, 185 total" — the SAME three titles, the SAME expected/received pair. The count is identical with and without the slice, and 187 − 182 = 5 is exactly the slice's new tests, so the slice adds no failure. The cause is further pinned to a FOREIGN commit: `211db675` (2026-10-12, TKT-125u) commented out `.toString('base64url')` at `apps/gateway/src/auth/auth.controller.ts:61` while the spec's three assertions (`auth.controller.spec.ts:532,555,613`) still expect the base64url framing; `211db675` is an ancestor of this slice's code commit `1bdd25d4`, and the auth spec is byte-identical to HEAD and does not import `AppModule`. | Fixing the auth spec in this slice (rejected: `apps/gateway/src/auth/` is a FOREIGN ticket's surface, and a testing lane that edits code it is testing destroys the independence the role exists for, on top of committing another lane's scope); waiving the red suite (rejected: a red suite is not waived — the slice's OWN scoped gate is green, and the 3 reds are proven to be in a file this slice never touched, which is the whole content of the foreign-baseline finding); asserting the implementer's baseline claim without re-deriving it (rejected: the implementer's claim is the thing under test, so accepting it would make the gate circular); running the full suite with the new spec excluded as the ONLY proof (rejected: it shows the reds are not the slice's, but not that the slice's own 5 tests are green — both runs are needed) |
| 2026-10-22 | The coverage of the new middleware is reported as MEASURED, with the measurement method recorded, and the four uncovered paths are recorded as findings rather than papered over | The repository's 60% floor is the Go `internal/` rule; this is a NestJS TypeScript project, `apps/gateway/jest.config.ts` configures no `coverageThreshold`, and the nx jest preset's only reporter is `html` — so the nx run prints NO table at all and the brief's suggested `--collectCoverageFrom=apps/gateway/src/oracle-deprecation/**` matches nothing (the pattern resolves against the project rootDir, which is `apps/gateway`). The measurement was therefore taken with the same jest config plus `--coverageReporters=text`, and the result is 97.82% statements, 82.60% branches, 100% functions, 97.72% lines for `oracle-deprecation.middleware.ts`. The uncovered paths are NOT decorative: the query-string strip's true-arm, the array-valued `x-request-id` arm, `firstString`'s no-usable-candidate fallback and the empty-path fallback are all behaviours the ticket's own implementation details pin, and the four exported helpers have no direct unit test at all, so those branches are unreachable by the current suite. They are recorded as findings for the QA lane. | Reporting the percentage without the method (rejected: a bare number with no invocation is not evidence, and the nx run in fact prints nothing — an unstated method would make the number unfalsifiable); fixing the missing tests in this lane (rejected: this lane is read-only under `apps/gateway/`, and a testing lane that writes the tests it then reports as green is not a gate); treating 97.82% as sufficient and staying silent about the four uncovered paths (rejected: the aggregate hides the one uncovered path that has a credential-hygiene rationale — the query string — and that is exactly the shape of defect an aggregate number conceals); a `coverageThreshold` on the gateway (rejected: not this slice's to add, and it would turn an unconfigured floor into a red gate for a foreign file set) |
| 2026-10-22 | The query-string strip's missing test is a FIX-BEFORE-ACCEPTANCE item; the other three uncovered paths are ACCEPTED RISKS | The strip is the one uncovered path with a credential-hygiene rationale. The ticket's own route-matcher decision row says it plainly — "a query string can carry a credential and neither the log line nor the route match may ever see one" — and `requestPath` feeds BOTH consumers: the warning's `path=` field and `isOracleRequest`'s match. The SHIPPED code is CORRECT (`requestPath` cuts at the first `?`, and the cut path is what both the log line and the matcher read), so this is a missing REGRESSION GUARD, not a live leak. It is nevertheless the one gap worth insisting on, for three reasons. (1) AC1's standing claim is "no credential is logged", and the channel most likely to carry a token in a URL — a query string — is the one channel with no test; the pinned title "never logs the Authorization header or a request body" covers the header and the body, not the URL. (2) The house rules forbid secrets in logs, and a query string is untrusted input that a caller can put a credential in. (3) A future simplification of `requestPath` (returning `req.originalUrl` directly, say) would reintroduce that leak with the ENTIRE committed suite still green, because nothing asserts the strip. The other three paths carry no such consequence and are accepted risks: the array-valued `x-request-id` arm resolves to the FIRST element of a repeated header (deterministic, and the value is a correlation id, not a credential — and its fallback is safe, an empty array yielding `undefined` and falling through to a fresh UUID); `firstString`'s no-usable-candidate fallback and `requestPath`'s empty-path fallback are defensive no-crash branches whose worst case is `next()` on a path that is not the oracle's; and the four exported helpers are already reached indirectly by five behavioural tests that assert their outputs, so a unit-level spec over them is tidiness rather than new assurance. | Accepting all four as risks because the coverage number is high (rejected: 97.82% is an aggregate, and the aggregate is exactly what conceals a credential-hygiene rule — the testing lane's own decision row rejects this alternative for the same reason, and a QA lane that adopted it would be quoting the implementer's number instead of reading the code); calling the query-string strip a live defect in the shipped code (rejected: the code is correct — `requestPath` cuts at the first `?` and both consumers read the cut path — and a finding that overstates the truth costs the credibility of the real finding); writing the missing test in the QA lane (rejected: QA is read-only under `apps/gateway/`, and a QA lane that writes the tests it then grades is not a gate — the fix belongs to backend-dev); blocking today's gate on the missing test (rejected: the shipped behaviour is correct and the switch is OFF, so the current serving posture is unaffected — the test is required before the CLOSE verdict, not before this gate) |
| 2026-10-22 | The implementation-detail quality is graded A−, and the one false file:line citation in the details is corrected in place with this row as its permanent record | The details are sufficient to implement without inventing a contract decision: the file paths, the inline envelope shape, the exact five-field log line, the credential prohibition, the request-id resolution rule, the route-matching RULE, the switch's name, accepted spellings, default and per-request read, the 410 body keys and code, the registration seam, the untouched-oracle rule and the five pinned test titles are all committed in the ticket rather than left to the implementer. The stated scope boundaries are TRUE of the tree on every material claim, each verified independently by this lane: the registration seam IS `app.module.ts` and the slice's code commit `1bdd25d4` touched exactly three files under `apps/gateway` and NOT `main.ts`; the oracle directory IS byte-identical to HEAD; the other controllers' prefixes ARE `v1/auth`, `v1/discovery` and `v1/audit`; the global prefix IS `api`; the frozen envelope IS the three-field shape at `dto.ts:31-35`; the oracle's request-id resolution IS at `tenant-journey.controller.ts:57`; the live wizard DOES call the oracle at `apps/web/src/lib/tenant-journey/api.ts:197`; the express pin IS `^5.2.1`; and the Go-family gates genuinely do not apply to a NestJS TypeScript project. ONE claim is FALSE: the details cited `apps/gateway/src/main.ts:66` as an example of the repo's `Logger.warn` convention, and that file contains NO `Logger.warn` call at all — in HEAD or in the working tree — its logger calls being `Logger.log` (the boot URL at line 66). The convention claim itself survives on the other citation (`tenant-context.middleware.ts:131` and `:139` are `this.logger.warn(...)` on a class logger, the exact shape the responder uses), so the error is a CITATION error and not a contract error. It is still corrected in place, because a committed detail that points a reader at a line which does not show what it claims is a trap, and this row preserves the audit trail of the change. A− rather than A on two findings: that one false citation, and the fact that the details commit to a rule — the query-string strip — whose VERIFICATION is pinned nowhere, so AC1's bar (a grep plus a jest run) cannot fail if the strip is removed. Both findings are accuracy and verification gaps rather than ambiguities, and nothing in the details forces an implementer to invent a decision, which is why the grade sits far above the B− floor. | Grading A because the contract details are exhaustive (rejected: a bare letter is not a grade, and a false citation in a committed detail is exactly what the tree-truth criterion exists to catch); grading B+ because one citation is false (rejected: B+ would mis-signal that the details are insufficient to implement — they are not; the false citation is a one-token error with no contract consequence, and the A− band exists precisely to carry a small, evidenced finding); leaving the false citation in place and only reporting it (rejected: a committed spec that points at a line which does not show what it claims is a live trap for the next reader — the correction is disclosed here, so the trail survives and the trap does not); grading the CODE rather than the DETAILS (rejected: the rule grades the ticket's implementation-detail quality — sufficiency, tree-truth, AC agreement — while the code's quality is what the testing lane and the static gates cover) |
| 2026-10-22 | AC1, AC2, AC3, AC4, AC5 and AC7 are TICKED; AC6 is LEFT UNTICKED, `Status` stays `open`, and NO AC-waiver row is added | Every bar of those six ACs was re-run VERBATIM by this lane and observed to pass, and the observed outputs are recorded in `## Verification` → "The QA gate" — so the ticks record evidence, not a claim. AC6 is the retirement's explicit USER authorization, and it is unsatisfied by design: the repo-wide grep for an `Authorizer`-`user` row returns 0, and the user's 2026-10-22 second directive authorized the FREEZE, the WARNING and the retirement's MECHANISM — not the retirement itself. A ticket cannot close with an unticked, unwaived AC, and the close is the closer's (backend-lead's) act in any case, so this lane ticks what it verified and stops there. No waiver row is added for AC6: a waiver carries a REASON, an APPROVER and a DATE, and the approver here would have to be the user — fabricating that is exactly what the row exists to prevent. Leaving the box unticked is the honest state, and it is also the safe one: the switch stays OFF and the oracle keeps serving. | Ticking AC6 because the mechanism is built (rejected: the AC asks for the user's authorization to RETIRE, not for a mechanism capable of retiring; ticking it would assert a consent that does not exist); adding an AC-waiver row for AC6 so the ticket could close (rejected: the ticket is NOT closing, so there is nothing to waive, and the approver cell would have to be filled with the user's name — a fabricated consent); flipping `Status` to `done` or `in-progress` (rejected: `done` is barred outright by the unticked AC and by the lead's ownership of the close, and `in-progress` would claim a green landed slice this lane has not certified); leaving all the boxes unticked for the closer (rejected: the QA lane owns the tick boxes and the evidence behind them, and deferring the ticks to close would leave the record asserting that nothing was verified when the bars were run and observed) |
| 2026-10-22 | The query-string strip gets a REGRESSION GUARD in the spec, and the guard is proven by a MUTATION TEST rather than asserted | QA's FIX BEFORE ACCEPTANCE finding was right on the substance and right on the remedy: `requestPath` feeds BOTH the log line's `path=` field and the route match, so the strip is the SINGLE boundary that keeps a `?token=…` out of both, and the URL is the input channel most likely to carry a token. The shipped code was correct — what was missing was a test that would FAIL if the strip were removed. A guard is only worth what it can fail on, so the guard was written and then PROVEN: deleting the strip from `requestPath` turns the new case RED while the other six — including the five PINNED titles — stay green. That is the property the finding asked for, measured rather than claimed. The new case asserts BOTH halves of the rule: the secret and the query string are absent from the logged line, AND a `?`-carrying oracle request is still matched and still warned on (so the strip cannot be 'fixed' by simply not matching query-carrying requests). | Leaving the strip untested and relying on a later flip runbook (rejected: the strip is a CREDENTIAL-HYGIENE control, and a runbook note is read once while a test is read on every commit — a simplification of `requestPath` would reintroduce the leak with the whole suite green, which is precisely the failure mode QA named); asserting only that the secret is absent (rejected: without the `path=`-field-equals-the-pathname assertion, a `?token=…` that survived the strip into a DIFFERENT field would pass); removing the strip instead and logging the raw URL (rejected: the URL is untrusted input and may carry a credential — the strip is the control, not the bug); changing the pinned log-line shape to accommodate a query string (rejected: the shape is pinned, and the strip keeps the shape intact without touching it) |
| 2026-10-22 | The sub-route coverage is proven THROUGH THE REAL REGISTRATION, and the partial-retirement hazard is closed by a DETECTION rather than by a runbook note | QA accepted the narrowing hazard as a risk whose mitigation was a flip runbook. The Supervisor OVERRODE that: the directive says *"requests will be responded with a deprecation error"* — EVERY oracle request, not the collection route only — and a runbook does not exist yet, so a hazard with no runtime guard had to be closed at the source. The source-level close is a TEST that fails when the registration is narrowed, and the only test that can fail on the REGISTRATION is one that goes THROUGH it — a direct `use()` call bypasses `configure(consumer)` entirely and cannot see a narrowed route at all. So the case boots the REAL `AppModule`, with the gateway's `api` global prefix, and exercises every route the oracle serves. **The investigation found NO registration defect**: the registration (`'{*path}'`, every request under the global prefix) already covered the whole oracle route set, so the outcome is PROOF rather than a code change — and the proof was then made self-enforcing by the same mutation technique: narrowing the constant to the collection route only turns the case RED while the other six stay green. Before this pass the whole suite was green through exactly that narrowing; now it is red. | Proving the sub-routes with direct `use()` calls (rejected: that is what the existing suite already did, and it is BLIND to the registration — the exact thing the hazard is about); deferring to a flip runbook (rejected by the Supervisor's override — the runbook does not exist, and a hazard with no runtime guard is not closed by a document); enumerating the oracle's routes in the REGISTRATION so a narrowing is impossible (rejected: it would hard-code the oracle's route table into the responder, coupling the responder's lifetime to the oracle's — the very thing this slice exists to avoid, and it would break the moment the oracle is deleted); fixing the hazard by pinning `ORACLE_DEPRECATION_ROUTE`'s VALUE in the ticket (rejected: a pinned string is still a string someone can narrow — only a test that exercises the registration can DETECT it) |
| 2026-10-22 | The implementation-detail grade moves from **A−** to **A**, and the move is earned by the implementer's fix pass — with a NEW finding made in the same pass and CORRECTED IN PLACE | Both findings that held the ticket at A− are CLOSED. (1) The false `main.ts:66` citation in `## Implementation details` was corrected in place at the first QA gate and is disclosed in the decision log, so the details' remaining tree-truth claims are all TRUE (each re-verified by QA). (2) The AGREEMENT gap — the query-string strip was a committed rule whose verification was pinned nowhere, so AC1's "no credential is logged" could not fail if the strip were removed — is closed by a guard that is itself MUTATION-PROVEN: QA reproduced the mutation itself (M1: the strip removed → `1 failed, 6 passed, 7 total`, and the only red test is the new one) and verified the restored file's blob SHA is unchanged. The three criteria therefore now stand as: **(a) sufficiency — PASS, strong** (the details commit the paths, the inline envelope, the exact five-field log line, the credential prohibition, the request-id rule, the route-matching RULE, the switch's semantics, the 410 body and code, the seam, the untouched-oracle rule and the five pinned titles; the two new titles are ADDITIVE and the five pinned ones are byte-unchanged, so the pinned list is a FLOOR, not a ceiling — that reading is recorded here so a later reader does not treat the seventh title as a violation); **(b) tree-truth — PASS** (every material scope claim re-verified TRUE, and the ONE false citation is corrected); **(c) agreement — PASS** (every AC's bar asserts something the details commit to, and the one rule whose verification was unpinned now has a test). The new finding made in this pass is NOT a criterion failure — it is a false statement about the JEST SANDBOX in the fix pass's narrative and in the Risk row the flip runbook would have carried — and it is corrected in place with the refuting measurement, so the ticket as it will be read carries no outstanding false statement. | Grading A− again because the fix pass introduced a new false statement (rejected: the three graded criteria are all PASS, both A− findings are closed, and the new statement is corrected in place with its refutation attached — a band that described a ticket whose spec is now accurate would be mis-signalling); grading B+ because a false claim was found in this pass (rejected: B+ would say the details are insufficient to implement, which they are not, and would put the closer on notice about a problem that is fixed and disclosed); leaving the false jest rule in place and only reporting it (rejected: the flip runbook is the ONE consumer of that row, and an operator who believed the dot form was broken would mis-diagnose a real retirement check — the rule is corrected where it is read); ticking AC6 or adding a waiver (rejected: unchanged from the first QA gate — the authorization is the user's, there is no approver for a waiver, and the ticket is not closing) |
| 2026-10-22 | The mutation claims are **REPRODUCED BY QA** rather than accepted on the implementer's report, and the reproduction METHOD is recorded — including that QA ran a third, decisive mutation of its own | A gate that accepts the implementer's evidence for a mutation test is circular in the same way a gate that accepts an implementer's baseline claim is: the claim under test is the implementer's. QA therefore mutated the source itself, three times, and restored each mutation immediately — the file's blob SHA was `afbfaa51dbe5df126d5a6a34ed38406526541a3f` before every mutation and is the same value after all three, with `git diff --quiet HEAD` → exit 0 on the middleware, the spec and `app.module.ts` and the scoped suite green again at 7/7. M1 (the strip removed) and M2a (the registration narrowed to `'v1/tenants'`) reproduced the implementer's numbers EXACTLY. QA added **M2c** — `ORACLE_DEPRECATION_ROUTE = '{*v1/tenants}'` — because it is the genuine PARTIAL-RETIREMENT shape the finding named (the tenants family still matches, the slugs route is dropped): under it the OLD six tests stayed green and the NEW case went red, which is the proof that the new case is the guard and not a restatement of the old six. M2b (the registration narrowed to `'api/v1/tenants'`) was also run, and it showed that the implementer's characterisation of the `'v1/tenants'` mutation — "still matches `/api/v1/tenants`" — is not true of the tree: under it the responder does not fire at all, so that shape is a TOTAL failure rather than a partial retirement. | Accepting the implementer's mutation output on report (rejected: the claim under test would be the implementer's own evidence, and the first QA gate's precedent was to re-derive rather than accept a baseline claim); reproducing only the implementer's two mutations (rejected: reproducing them shows the suite is sensitive to SOME narrowing, not that the new case is what closes the named gap — M2c is the shape that distinguishes the two); mutating the source without restoring it (rejected: the oracle directory is frozen and the shared tree is not this lane's to leave changed — every mutation was restored and verified by SHA and by `git diff --quiet HEAD`); mutating the SPEC to test the spec (rejected: a self-fulfilling test — the mutations were made in the production source, which is the only thing whose change the suite must catch) |
| 2026-10-22 | The fix pass's "jest-sandbox trap" is CORRECTED IN PLACE: the trap is a MISSPELLED VARIABLE NAME, not a difference between the dot and the bracket access forms | The fix pass recorded that "the DOT write form of an environment variable is not visible to a reader in the same file, while the BRACKET write form is", and cited a measurement of `process.env.CSRNG_ORACLE_RETIRED` reading `'1'` while `process.env['CSPRNG_ORACLE_RETIRED']` read `undefined`. QA read that measurement and found the two sides are **different key names** — the first has the `P` dropped — so it cannot show anything about access forms. QA measured the actual rule in this repo's own jest sandbox with a throwaway probe (since deleted; it touched no tracked file): a dot write is read back identically through the bracket form and vice versa — **the two forms are the SAME key**, and the misspelled key is simply a different variable from the switch's real one. The TRUE rule, which the flip runbook must carry: **the switch's name is `CSPRNG_ORACLE_RETIRED`; a misspelling of it sets a DIFFERENT variable and the responder then correctly reports `retired=false`; write it from the exported constant `ORACLE_RETIRED_ENV`, which the spec does, so the responder and the spec can never disagree.** The responder is NOT defective and the sandbox is not magic. The false rule is corrected in place in the fix-pass block and in the Risk row, with the original text preserved and the correction appended, because that Risk row is the ONE the flip runbook would have consumed verbatim and an operator who believed the dot form was broken would mis-diagnose a real retirement check. The implementer's session section of 2026-10-22T10:56:43 carries the superseded statement; session logs are immutable, so the correction lives in this decision log, in the ticket, and in the QA lane's appended session section. | Leaving the false rule in place and only reporting it in the Audit row (rejected: the Risk row is what the flip runbook reads, and a false rule in a runbook input is worse than a false rule in a narrative); editing the implementer's session section (rejected: session logs are immutable — corrections go in a NEW appended section, which is where this correction's session half lives); calling the responder defective (rejected: the responder reads the switch with the same constant the spec writes it with, and the switch demonstrably works — the defect is in the CLAIM, not in the code); generalising the misspelling into "always use the bracket form" (rejected: the bracket form is not more correct than the dot form — they are the same key — so that rule would send the next author down a false path while still failing to prevent the actual trap) |

## Acceptance criteria

<!-- AC STANDARD: each AC carries its own pass bar — one command with an expected output/exit code. -->
<!-- TESTED at cut: every bar was run verbatim and its REAL output is recorded in `## Verification`. AC1–AC3 are correctly UNSATISFIED (the module does not exist yet). AC4's bars split: bar 1 is correctly UNSATISFIED (the module does not exist yet) and bar 2 PASSES — the devops-ci lane landed the selftest's sixth case, `deprecation-responder-exempt`, in parallel with this cut. AC5 PASSES at cut and is a REGRESSION GUARD — it must CONTINUE to pass after the slice lands. AC6 is correctly UNSATISFIED (no authorization row). AC7 PASSES at cut (the precondition is recorded in this file). -->

- [x] AC1 — every oracle request is logged with a warning carrying the `ORACLE_DEPRECATION` token, and no credential is logged. Pass bar: `grep -c "ORACLE_DEPRECATION" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts` → prints ≥ 1; and `npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --silent` → exit 0, with the spec's test titles including one named for the per-request warning. (The test-title grep is the load-bearing assertion — `nx`'s exit code alone is not: a suite with no matching test file can exit 0.) **(QA 2026-10-22: bar 1 → `6`, exit 0; bar 2 → exit 0, "Test Suites: 1 passed, 1 total" / "Tests: 5 passed, 5 total", and the load-bearing title grep → `1`. The credential half of the AC is asserted by the pinned title "never logs the Authorization header or a request body" — four secrets absent and the line carrying exactly the five pinned fields. See the QA gate's `## Verification` block for the AC1 caveat: the QUERY-STRING channel of that same rule is not yet covered by a test — a fix-before-acceptance follow-up, recorded in `## Risks / open questions`.)**
- [x] AC2 — the retirement switch defaults OFF: the module reads `CSPRNG_ORACLE_RETIRED`, and with the variable unset the oracle still serves. Pass bar: `grep -c "CSPRNG_ORACLE_RETIRED" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts` → prints ≥ 1; and the jest run from AC1 passes with a test title asserting the default is off. **(QA 2026-10-22: bar 1 → `2`, exit 0; the title grep "defaults the retirement switch OFF when CSPRNG_ORACLE_RETIRED is unset" → `1`, exit 0, and that test additionally proves the switch is read PER REQUEST — it flips to `'1'` between two calls and the next call is retired.)**
- [x] AC3 — with the switch ON, every oracle request is answered 410 with the frozen envelope shape and the `oracle_deprecated` code. Pass bar: the jest run from AC1 passes with test titles asserting the 410 status, the `code`, and the exact body keys (`code`, `message`, `request_id`); and `grep -c "oracle_deprecated" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts` → prints ≥ 1. **(QA 2026-10-22: the 410 title grep → `1`, exit 0; the `oracle_deprecated` grep → `2`, exit 0. The pinned title asserts the status, `code`, the EXACT body keys and that the oracle stub's hit counter stayed `0` — the request is not forwarded. The switch's other ON spellings (`true`, `TRUE`, `' true '`, `1`) are asserted in the same test.)**
- [x] AC4 — the responder is decoupled from the frozen oracle module (it can outlive it) and is committable while the oracle is frozen. Pass bar: `test -f apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts && ! grep -q "tenant-journey" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts && echo "deprecation responder is decoupled from the frozen oracle"` → exit 0, prints the message; and `node scripts/gate-onboarding-frozen.mjs --selftest | grep -c "SELFTEST PASS deprecation-responder-exempt"` → prints `1`. **(QA 2026-10-22: bar 1 → "deprecation responder is decoupled from the frozen oracle", exit 0 — the string `tenant-journey` does not occur in the responder at all; bar 2 → `1`, exit 0, with the selftest printing all six PASS lines, `oracle-frozen` and `deprecation-responder-exempt` among them.)**
- [x] AC5 — the frozen oracle's contract files are untouched by this slice. Pass bar: `git diff --quiet HEAD -- apps/gateway/src/tenant-journey/` → exit 0. (**STRENGTHENED at implementation time, 2026-10-22:** the bar was the four contract files only, with `jwt-hook.ts` excluded because a foreign lane's uncommitted change in the same directory made the assertion ambiguous. That change was investigated and REMOVED on the user's explicit instruction — the oracle directory is now byte-identical to HEAD — so the reason for the narrower bar is gone and the bar now covers the WHOLE oracle directory. The bar got STRONGER, not weaker; see the decision log.) **(QA 2026-10-22: exit 0 — the whole oracle directory is byte-identical to HEAD. Beyond the bar: `git status --porcelain --untracked-files=all -- apps/gateway/src/tenant-journey/` → 0 lines (no untracked addition, no deletion) and 9 files on disk = the 9 in `git ls-tree -r HEAD -- apps/gateway/src/tenant-journey/`.)**
- [ ] AC6 — the retirement requires an explicit user authorization recorded in this ticket. Pass bar: `grep -cE "^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| user \|" docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md` → prints ≥ 1; exit 0. (**Designed to FAIL today** — the 2026-10-22 directive authorized the freeze, the warning and the retirement's MECHANISM, not the retirement itself; no such row may be written now.)
- [x] AC7 — the flip precondition is recorded in the ticket. Pass bar: `grep -cE "TKT-277c|TKT-277d|TKT-277e|TKT-277f|TKT-277g" docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md` → prints ≥ 5; exit 0. (Every slice the flip waits on is named.) **(QA 2026-10-22: → `18`, exit 0 at the moment of the run — every slice the flip waits on is named, and the count is self-referential (this lane's own rows add occurrences), so the bar's `≥ 5` is the load-bearing part, not the absolute number.)**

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

### The testing pass (2026-10-22, this lane: backend-testing)

**The slice is LANDED and this is the testing lane's independent gate.** The responder, its spec
and the `app.module.ts` registration were NOT touched by this lane (read-only testing role);
every command below was run against the tree as it stands.

#### 1 — the scoped suite (the slice's test gate)

```
npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --silent
  → exit 0
    Test Suites: 1 passed, 1 total
    Tests:       5 passed, 5 total
    Snapshots:   0 total
    Time:        0.815 s, estimated 1 s
    NX   Successfully ran target test for project gateway
    Cache: 0/1 hit (0%)
```

The nx jest preset's OWN reporter prints only the totals. The FIVE pinned titles are printed by
jest's `default` reporter, selected with `--reporters=default` — **that is the invocation that
carries the titles**, and it is the same target, not a separate tool:

```
npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --reporters=default
  → exit 0
    PASS  gateway apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.spec.ts
      Oracle deprecation responder (TKT-277i)
        ✓ warns with ORACLE_DEPRECATION on every oracle request (12 ms)
        ✓ defaults the retirement switch OFF when CSPRNG_ORACLE_RETIRED is unset (5 ms)
        ✓ answers 410 with the frozen ErrorEnvelope shape and the oracle_deprecated code (161 ms)
        ✓ does not warn on v1/auth, v1/discovery or v1/audit routes (2 ms)
        ✓ never logs the Authorization header or a request body (2 ms)
    Test Suites: 1 passed, 1 total
    Tests:       5 passed, 5 total
```

The plain (no `--silent`) run prints the same totals and no titles, confirming the reporter
behaviour is a reporter choice, not a silent failure:
`npx nx run gateway:test -- --testPathPatterns=oracle-deprecation` → exit 0, "1 passed, 1 total"
/ "5 passed, 5 total", no title list.

#### 2 — the full gateway suite, and the FOREIGN-BASELINE verification

```
npx nx run gateway:test -- --silent
  → exit 1
    Test Suites: 1 failed, 9 passed, 10 total
    Tests:       3 failed, 187 passed, 190 total
    Snapshots:   0 total
    Time:        3.115 s
    NX   Running target test for project gateway failed
  The 3 reds are all in apps/gateway/src/auth/auth.controller.spec.ts:
    · proxy transparency (stub backends) › login step 2 returns the Core JWT unchanged
    · proxy transparency (stub backends) › validate forwards the assertion and returns the Core JWT unchanged
    · proxy transparency (stub backends) › refresh forwards the presented token and returns the new JWT unchanged
    each: Expected "c2VudGluZWwtY29yZS1qd3Q" / Received "sentinel-core-jwt"
```

**The implementer's FOREIGN-BASELINE claim is VERIFIED, not taken on trust. Two independent runs:**

```
(a) the auth spec ALONE
npx nx run gateway:test -- --testPathPatterns=auth.controller --silent
  → exit 1
    Test Suites: 1 failed, 1 total
    Tests:       3 failed, 68 passed, 71 total
    (the SAME 3 titles, the same expected/received pair)

(b) the WHOLE gateway suite with the new spec EXCLUDED
npx nx run gateway:test -- --testPathIgnorePatterns=oracle-deprecation --silent
  → exit 1
    Test Suites: 1 failed, 8 passed, 9 total
    Tests:       3 failed, 182 passed, 185 total
    (the SAME 3 titles)
```

**The count is IDENTICAL with and without the new spec: 3 failures either way.** 187 − 182 = 5,
i.e. exactly the 5 new tests are additive and the slice adds NO failure. The claim holds.

**And the reds are traceable to a FOREIGN commit, not to this slice:**

```
git diff --quiet HEAD -- apps/gateway/src/auth/auth.controller.spec.ts   → exit 0 (byte-identical to HEAD)
git log --oneline -5 -- apps/gateway/src/auth/
  211db675 feat(gateway): forward the own-data triplet on the store leg
  aaeed6ef feat(core): land the KEK_identity leg backend (TKT-125r)
  188aeb7d fix(gateway): accept raw-JWT framing in validate DTO
git merge-base --is-ancestor 211db675 1bdd25d4   → exit 0 (211db675 PREDATES this slice's code commit)

apps/gateway/src/auth/auth.controller.ts:58-61
  /** Core JWT bytes → edge JSON (unpadded base64url framing, payloads verbatim). */
  private tokenBody(token: CoreToken): Record<string, unknown> {
    return {
      token: token.token.toString(), //.toString('base64url'),

git log --oneline -S "//.toString('base64url')" -- apps/gateway/src/auth/auth.controller.ts
  → 211db675
```

The foreign commit `211db675` (2026-10-12, TKT-125u) commented out the `.toString('base64url')`
framing in the auth controller while the auth spec's three assertions
(`auth.controller.spec.ts:532,555,613`) still expect it. The spec is the stale side of that
pair, it is byte-identical to HEAD, it does not import `AppModule`, and the commit that
introduced the drift predates this slice by days. **The reds are NOT this slice's and are NOT
fixed here — the auth thin-proxy is a foreign ticket's surface.** This lane records the
determination; the fix belongs to the lane that owns the auth proxy.

#### 3 — coverage of the new middleware

The repository's 60% floor is the Go `internal/` rule and does not apply to this TypeScript
project; `apps/gateway/jest.config.ts` configures **no** `coverageThreshold` at all, so there is
no configured floor to fail. The measurement was taken anyway.

The nx jest preset sets `coverageReporters: ['html']` only, so the nx run prints NO table — the
measurement needs jest's `text` reporter, which is one flag away on the SAME target:

```
npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --coverage "--collectCoverageFrom=apps/gateway/src/oracle-deprecation/**"
  → exit 0 — NO coverage table printed (the path is resolved against the project rootDir,
    which is apps/gateway, so the absolute path matches nothing and jest reports nothing)

npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --coverage "--collectCoverageFrom=src/oracle-deprecation/**"
  → exit 0 — still NO table (same reason: the nx preset's only reporter is `html`)

npx jest --config apps/gateway/jest.config.ts --testPathPatterns oracle-deprecation --coverage \
    "--collectCoverageFrom=src/oracle-deprecation/**" --coverageReporters=text
  → exit 0
    -----------------------------|---------|----------|---------|---------|-------------------
    File                              | % Stmts | % Branch | % Funcs | % Lines | Uncovered Line #s
    -----------------------------|---------|----------|---------|---------|-------------------
    All files                         |   97.82 |     82.6 |     100 |   97.72 |
     oracle-deprecation.middleware.ts |   97.82 |     82.6 |     100 |   97.72 | 96
    -----------------------------|---------|----------|---------|---------|-------------------
```

**The new middleware file measures 97.82% statements, 82.60% branches, 100% functions, 97.72%
lines.** The uncovered paths, read off the JSON coverage map (`--coverageReporters=json`), are
NOT cosmetic — each is a behaviour the ticket's own implementation details pin:

```
branch[2] cond-expr line=107 counts=[0,36]  → requestPath's `cut >= 0` TRUE arm NEVER taken:
                                               no test ever passes a URL carrying a `?`
branch[4] cond-expr line=118 counts=[0,27]  → resolveRequestId's `Array.isArray(header)` TRUE
                                               arm NEVER taken: no test passes a repeated
                                               `x-request-id` header (express delivers an array)
branch[3] cond-expr line=108 counts=[36,0]  → requestPath's empty-path fallback `'/'` never taken
branch[0] if       line=92  counts=[36,0]  → firstString's no-usable-candidate fallback never taken
stmt     line=96  hits=0                  → the for-loop's fall-through (the same fallback)
```

The query-string strip is the one that matters: the code's own comment and the ticket's
decision-log row make it a CREDENTIAL-HYGIENE rule ("a query string can carry a credential and
neither the log line nor the route match may ever see one"), and **no test asserts it**. The
exported helpers (`requestPath`, `resolveRequestId`, `isOracleRequest`, `isOracleRetired`) have
NO direct unit test either — they are only reached indirectly through `use()` — so these branches
are unreachable by the current suite. Recorded as findings for the QA lane, not fixed here
(this lane does not edit `apps/gateway/`).

#### 4 — the behaviours, asserted against the code and the run

| # | Behaviour | Verdict | Evidence |
| --- | --- | --- | --- |
| 1 | the warning fires on EVERY matched request, not only the first | **PASS** | spec title "warns with ORACLE_DEPRECATION on every oracle request": 9 route cases, each asserting `expect(warnings).toHaveLength(1)`; and the independent real-`AppModule` probe: 4 sequential requests on ONE live instance → `warnings=1` on each |
| 2 | the message carries the literal token `ORACLE_DEPRECATION` and the pinned shape `ORACLE_DEPRECATION method=<M> path=<P> request_id=<ID> retired=<true\|false>` | **PASS** | the spec splits the line on spaces and asserts 5 fields in order, e.g. `expect(pairs[3]).toMatch(/^request_id=[0-9a-f-]{36}$/)` and `expect(pairs[4]).toBe('retired=false')`; the retired case asserts the full 5-element array incl. `retired=true`; the probe printed the line verbatim: `ORACLE_DEPRECATION method=POST path=/api/v1/tenants request_id=probe-1 retired=false` |
| 3 | the middleware never logs the `Authorization` header, a bearer token, a request body or an idempotency key | **PASS** | spec title "never logs the Authorization header or a request body": 4 secrets asserted absent, and the line asserted to carry exactly the 5 pinned fields; the retired body's JSON asserted secret-free |
| 4a | the switch defaults OFF when `CSPRNG_ORACLE_RETIRED` is unset | **PASS** | spec title "defaults the retirement switch OFF when CSPRNG_ORACLE_RETIRED is unset": `expect(process.env[ORACLE_RETIRED_ENV]).toBeUndefined()`, `retired=false`, `next` called, no `status`/`json`; and the off spellings `''`,`0`,`false`,`no`,`yes`,`11`,`trueish` are all OFF |
| 4b | the switch is read PER REQUEST (a change between two requests is seen by the second) | **PASS** | the committed spec sets the variable to `'1'` between two `run()` calls and the next call sees `retired=true`; independently, the probe flipped it on a LIVE single-instance real app: `off 400 → on 410 → off 400 → off 400`, each request producing exactly 1 warning |
| 5 | with the switch ON: 410, body keys exactly `code`,`message`,`request_id`, `code === 'oracle_deprecated'`, and the request is NOT forwarded to the oracle | **PASS** | spec title "answers 410 with the frozen ErrorEnvelope shape and the oracle_deprecated code": `expect(res.status).toBe(410)`, `expect(Object.keys(body).sort()).toEqual(['code','message','request_id'])`, `expect(body['code']).toBe('oracle_deprecated')`, and `expect(OracleStubController.hits).toBe(0)` — the stub oracle was never reached; the probe shows the oracle's OWN 400 `validation_failed` replaced by the 410 |
| 6 | `v1/auth`, `v1/discovery`, `v1/audit` and non-oracle paths are neither warned on nor short-circuited | **PASS** | spec title "does not warn on v1/auth, v1/discovery or v1/audit routes": 9 paths (incl. the `tenantsfoo` near miss and `/healthz`) each asserting `expect(warnings).toEqual([])`, `next` called once, no `status`/`json`; the probe confirms it on the real app: `/api/v1/auth/login` → 400 from the AUTH controller's own validation with 0 oracle warnings, `/healthz` → 200 `ok` with 0 oracle warnings |

**An INDEPENDENT check of the REAL registration (this lane's own scratch probe, NOT committed).**
The committed spec boots a MINIMAL test module that mirrors `app.module.ts`; the real
registration is therefore proven only by the implementer's uncommitted harness. This lane re-proved
it from scratch, with a throwaway spec under the gitignored `tmp/` tree
(`tmp/277i-probe/appmodule.probe.spec.ts` — NOT committed, NOT part of any ticket), booting the
REAL `AppModule` with the real `api` global prefix:

```
npx jest --config apps/gateway/jest.config.ts --roots repo/tmp/277i-probe \
    --testMatch '**/*.probe.spec.ts' --reporters=default
  → exit 0 — 2 passed

  PROBE switch-in-process-env = undefined | retired = false
  PROBE oracle status = 400 | body = {"code":"validation_failed","message":"admin_email must be a
        valid email","request_id":"probe-1"}
        | oracle warning lines = ["ORACLE_DEPRECATION method=POST path=/api/v1/tenants
        request_id=probe-1 retired=false"]
  PROBE auth status = 400 | body = {"code":"validation_failed","message":"body must carry sub or
        attempt_id","request_id":"89231f3a-…"} | oracle warning lines = []
  PROBE healthz status = 200 | body = ok | oracle warning lines = []

  PROBE per-request read: off1 = 400 | warnings=1 | [… retired=false]
                                | on   = 410 | warnings=1 | [… retired=true]
                                | off2 = 400 | warnings=1 | [… retired=false]
                                | off3 = 400 | warnings=1 | [… retired=false]
```

With the switch ON in the real process environment (`CSPRNG_ORACLE_RETIRED=1 …`):

```
  PROBE oracle status = 410 | body = {"code":"oracle_deprecated",
        "message":"This tenant journey endpoint has been retired. Use the admin surface for
        tenant onboarding.","request_id":"probe-1"}
        | oracle warning lines = ["ORACLE_DEPRECATION method=POST path=/api/v1/tenants
        request_id=probe-1 retired=true"]
```

This independently confirms, against the REAL `AppModule`: the responder is registered and fires
on the oracle's route; the switch OFF lets the oracle's own controller answer (its 400
`validation_failed`); the switch ON answers 410 with exactly the frozen envelope and the same
request id, and the oracle's controller is NOT reached; non-oracle routes are untouched; and the
switch is read per request on a live single instance. The ticket's recorded jest-sandbox caveat
did NOT bite in this run — the env copy survived the app-module import — so the per-request read
is observable inside jest as well.

**Two further gaps, for the QA lane (NOT nits, and NOT fixed by this lane):**

1. **`ORACLE_DEPRECATION_ROUTE`'s VALUE is unpinned by any test.** The spec and `app.module.ts`
   share the SAME exported constant, so the two cannot drift apart — but that also means a
   change to the constant changes both in lockstep. The only path proven THROUGH the registration
   is the exact `/api/v1/tenants`; the 9 sub-route cases (status, complete, retry, invitations)
   bypass the registration entirely by calling `use()` on a hand-built fake request. A narrowing
   of the constant that still matches `/api/v1/tenants` would leave the WHOLE committed suite
   green while silently stopping the warning on the oracle's sub-routes. The ticket's Risk row
   already anticipates the Express-4-downgrade variant of this hazard.
2. **The query-string strip is untested** (see §3 above) — the one uncovered path with a
   credential-hygiene rationale behind it.

#### 5 — every AC bar, re-run verbatim

```
AC1 bar 1 — grep -c "ORACLE_DEPRECATION" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts
  → 6 — exit 0. PASS.
AC1 bar 2 — npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --silent
  → exit 0 — "Test Suites: 1 passed, 1 total"; "Tests: 5 passed, 5 total". PASS.
    and the LOAD-BEARING title grep:
    grep -c "warns with ORACLE_DEPRECATION on every oracle request" …spec.ts   → 1 — exit 0. PASS.

AC2 bar 1 — grep -c "CSPRNG_ORACLE_RETIRED" …middleware.ts
  → 2 — exit 0. PASS.
AC2 bar 2 — the jest run from AC1 passes with the title asserting the default is off:
    grep -c "defaults the retirement switch OFF when CSPRNG_ORACLE_RETIRED is unset" …spec.ts
  → 1 — exit 0. PASS.

AC3 — the jest run from AC1 passes with the titles asserting the 410 status, the code and the
        exact body keys:
    grep -c "answers 410 with the frozen ErrorEnvelope shape and the oracle_deprecated code" …spec.ts
  → 1 — exit 0. PASS.
AC3 — grep -c "oracle_deprecated" …middleware.ts
  → 2 — exit 0. PASS.

AC4 bar 1 — test -f …middleware.ts && ! grep -q "tenant-journey" …middleware.ts \
    && echo "deprecation responder is decoupled from the frozen oracle"
  → "deprecation responder is decoupled from the frozen oracle" — exit 0. PASS.
AC4 bar 2 — node scripts/gate-onboarding-frozen.mjs --selftest | grep -c "SELFTEST PASS deprecation-responder-exempt"
  → 1 — exit 0. PASS.
    the selftest's FULL stdout at this pass (six PASS lines + two NOTEs on stderr):
      SELFTEST PASS apps/admin-exempt
      SELFTEST PASS frozen-blocked
      SELFTEST PASS waiver-required
      SELFTEST PASS waiver-accepted
      SELFTEST PASS oracle-frozen
      SELFTEST PASS deprecation-responder-exempt
      SELFTEST NOTE deletion-coverage: the real collector carried a staged DELETION of a frozen path and the change was refused
      SELFTEST NOTE oracle-deletion-coverage: the real collector carried a staged DELETION of an ORACLE path and the change was refused

AC5 — git diff --quiet HEAD -- apps/gateway/src/tenant-journey/
  → exit 0 — PASS. The WHOLE oracle directory is byte-identical to HEAD.
    (strengthened check, beyond the bar: `git status --porcelain --untracked-files=all --
     apps/gateway/src/tenant-journey/` → 0 lines — no untracked addition, no deletion;
     the 9 files on disk are the 9 files in `git ls-tree -r HEAD -- apps/gateway/src/tenant-journey/`.)

AC6 — grep -cE "^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| user \|" docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md
  → 0 — exit 1 (grep found no match).
    CORRECTLY UNSATISFIED BY DESIGN: the user's 2026-10-22 second directive authorized the
    FREEZE, the WARNING and the retirement's MECHANISM — it did not perform the retirement.
    The switch stays OFF and the oracle keeps serving.

AC7 — grep -cE "TKT-277c|TKT-277d|TKT-277e|TKT-277f|TKT-277g" docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md
  → 17 — exit 0. PASS: every slice the flip waits on is named (277c, 277d, 277e, 277f, 277g).
```

**AC6 is unsatisfied, and it is unsatisfied CORRECTLY.** The retirement is not authorized. A
repo-wide check confirms no `Authorizer`-`user` row exists ANYWHERE in the corpus:

```
rg -n "^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| user \|" docs/tickets/ | wc -l
  → 0   (no such row exists anywhere under docs/tickets/)
```

#### 6 — the other gates, observed at the testing pass

```
npx tsc -p apps/gateway/tsconfig.app.json --noEmit  → exit 0 (the scoped static gate for this stack)
npx nx run gateway:lint                              → exit 0 — 14 problems (0 errors, 14 warnings);
   NONE in this slice's files: the warnings are in audit/audit.controller.spec.ts,
   audit/audit.service.spec.ts, audit/audit.service.ts, discovery/discovery.controller.spec.ts
   and proto/google/protobuf/timestamp.ts — all foreign lanes' files.
node scripts/gate-onboarding-frozen.mjs --selftest   → exit 0 (six PASS lines, see AC4 bar 2)
```

### The QA gate (2026-10-22, this lane: backend-qa)

**This lane's remit.** The static analysis, the implementation-detail GRADE, the AC verdicts and the
four uncovered paths the testing lane handed over. It edited NOTHING under `apps/gateway/` — QA is
read-only on the code — and every command below was run by this lane against the tree as it stands.

#### 1 — the static gates, run INDEPENDENTLY of the implementer's and the testing lane's runs

```
npx tsc -p apps/gateway/tsconfig.app.json --noEmit   → exit 0
npx nx run gateway:lint                               → exit 0 — 14 problems (0 errors, 14 warnings)
   NONE of them is in this slice's files:
     apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts      → 0 problems
     apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.spec.ts → 0 problems
     apps/gateway/src/app/app.module.ts                                       → 0 problems
   The 14 warnings are in audit/audit.controller.spec.ts, audit/audit.service.spec.ts,
   audit/audit.service.ts, discovery/discovery.controller.spec.ts and
   proto/google/protobuf/timestamp.ts — all FOREIGN lanes' files.
```

The Go-family gates (`go vet ./...`, `go test ./... -coverprofile`) do not apply to this slice: the
gateway is a NestJS TypeScript project (`apps/gateway/`), the Go tree is `apps/core/`, and the
ticket's scoped equivalents are the two commands above. The doc-integrity gate remains the FINAL
gate and is devops-qa's, not this lane's.

#### 2 — the implementation-detail GRADE: **A−** (floor B−; accept)

The grade has three criteria, and each is recorded with the evidence that set it.

| Criterion | Finding | Evidence |
| --- | --- | --- |
| (a) sufficiency — can the details be implemented WITHOUT inventing a contract decision? | **PASS, strong** | The details commit the file paths, the inline envelope shape, the exact five-field log line (`method=… path=… request_id=… retired=…`), the credential prohibition, the request-id resolution rule, the route-matching RULE, the switch's name and accepted spellings and default and per-request read, the 410 body keys and code, the registration seam, the untouched-oracle rule and the five pinned test titles. The implementer chose only what the details explicitly left open: the matcher's MECHANISM (the segment-anchored regex) and the registration's breadth (`{*path}`) — both permitted by the details, which pin the RULE and leave the mechanism to the implementer. | the `## Implementation details` bullets, read against `apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts` and its spec; the spec's five titles are the ticket's five pinned titles, verbatim |
| (b) tree-truth — are the stated scope boundaries TRUE of the tree? | **PASS, with ONE false citation** | Verified independently, every one TRUE: the registration seam IS `app.module.ts` (the slice's code commit `1bdd25d4` touched exactly three files under `apps/gateway` — `app.module.ts`, the middleware, the spec — and NOT `main.ts`); the oracle directory IS byte-identical to HEAD; the other controllers' prefixes ARE `v1/auth` (`auth.controller.ts:41`), `v1/discovery` (`discovery.controller.ts:48`) and `v1/audit` (`audit.controller.ts:39`); the global prefix IS `api` (`main.ts:21` in the working tree); the frozen envelope IS `{ code, message, request_id? }` at `dto.ts:31-35`; the oracle's request-id resolution IS at `tenant-journey.controller.ts:57`; the live wizard DOES call the oracle at `apps/web/src/lib/tenant-journey/api.ts:197`; the express pin IS `^5.2.1`; and the Go gates genuinely do not apply. **ONE claim is FALSE:** the details cited `apps/gateway/src/main.ts:66` as an example of the repo's `Logger.warn` convention, and that file contains NO `Logger.warn` call at all — `grep -n "warn" apps/gateway/src/main.ts` → no output, in HEAD and in the working tree; its logger calls are `Logger.log` (the boot URL at line 66). The convention claim itself survives on the surviving citation (`tenant-context.middleware.ts:131` and `:139` are `this.logger.warn(...)` on a class logger — the exact shape the responder uses), so the error is a citation error, not a contract error. It is CORRECTED IN PLACE, with the correction disclosed in the decision log. | `git show --stat 1bdd25d4`; `git show 1bdd25d4 -- apps/gateway/src/app/app.module.ts`; the per-file greps above; `git show HEAD:apps/gateway/src/main.ts \| grep -n "warn"` → empty |
| (c) agreement — do the ACs and the stated details AGREE? | **PASS, with ONE verification gap** | Every AC's bar asserts something the details commit to: AC1 ↔ the pinned warning contract, AC2 ↔ the pinned switch semantics, AC3 ↔ the pinned 410 body and code, AC4 ↔ the inline envelope and the outside-the-frozen-directory placement, AC5 ↔ the untouched-oracle rule, AC6 ↔ the `## Removal authorization` table, AC7 ↔ the `## Flip precondition` table. No AC contradicts a detail and no detail contradicts an AC. The one gap: the details commit to the query-string strip as a CREDENTIAL-HYGIENE rule, but NO bar and NO test can fail if the strip is removed — AC1's bar is a grep plus a jest run, and the strip's true-arm has coverage counts `[0,36]`. The gap is in the bar's strength, not in an AC↔details contradiction. | the `## Acceptance criteria` bars, each re-run verbatim below; the coverage map's `branch[2] cond-expr line=107 counts=[0,36]`, quoted by the testing lane |

**Why A− and not A.** Two findings, both carried above: the one false `file:line` citation in a
committed detail, and the one committed rule whose verification is pinned nowhere. Neither is an
ambiguity and neither forces an implementer to invent a decision — so the grade is nowhere near the
B− floor; but an A would assert a ticket with no findings, and this ticket has two, one of them a
demonstrably false statement about the tree. **Why not B+.** B+ would mis-signal that the details
are insufficient to implement; they are not.

#### 3 — the four uncovered paths, VERDICTED (the testing lane's handover)

| # | Uncovered path | Verdict | Reason |
| --- | --- | --- | --- |
| 1 | the query-string strip (`requestPath`'s `cut >= 0` true-arm, counts `[0,36]`) | **(i) FIX BEFORE ACCEPTANCE** | Weighed as a CREDENTIAL-HYGIENE control, because the ticket's own rationale makes it one: a query string can carry a credential, and `requestPath` feeds BOTH the log line's `path=` field and the route match, so the strip is the single boundary that keeps a `?token=…` out of the log. The shipped code is CORRECT — this is a missing REGRESSION GUARD, not a live leak — but the one input channel most likely to carry a token in a URL is the one channel with no test, and a future simplification of `requestPath` would reintroduce the leak with the whole committed suite still green. One spec case closes it. **It does not affect today's serving posture** (the strip works, the switch is OFF), so it is required before the CLOSE verdict, not before this gate. Owner: backend-dev. |
| 2 | the array-valued `x-request-id` arm (counts `[0,27]`) | **(ii) ACCEPTED RISK** | The value is a correlation id, not a credential, and the rule is deterministic (the FIRST element of a repeated header). The fallback is safe: an empty array yields `undefined`, the `typeof` guard turns it into `''`, and a fresh UUID is generated — no crash, no leak. The worst regression is a correlation id that changes, not a secret that appears. Owner: backend-dev (non-blocking follow-up). |
| 3 | `firstString`'s no-usable-candidate fallback and `requestPath`'s empty-path fallback; the four exported helpers have no DIRECT unit test | **(ii) ACCEPTED RISK** | Both are defensive no-crash branches: the worst case is `next()` on a path that is not the oracle's (`'/'` matches no oracle route), and neither can log or short-circuit anything. The four exported helpers are already reached indirectly by five behavioural tests that assert their outputs, so a unit-level spec over them is tidiness rather than new assurance. Owner: backend-dev (non-blocking follow-up, fold into one helper-level spec). |
| 4 | `ORACLE_DEPRECATION_ROUTE`'s VALUE is unpinned (the spec and `app.module.ts` share the same constant, so they move in lockstep) | **(ii) ACCEPTED RISK** | The ticket deliberately pins the RULE and leaves the registration's MECHANISM to the implementer, and says so in the details ("the rule is proven by the spec's named tests, not by the registration pattern alone") — so the current state is what the ticket committed to, and the existing Risk row already anticipates the Express-4-downgrade variant of the hazard. But the hazard is real and is WORSE than a logging gap: a narrowing of the constant that still matches `/api/v1/tenants` would leave the oracle's SUB-ROUTES (`status`, `complete`, `retry`, `invitations`) un-warned and — at flip time — still SERVING while the collection route 410s, i.e. a PARTIAL retirement. The switch is OFF today, so nothing is partial-retired now. One registration-level case on a SUB-route closes it. Owner: backend-dev (non-blocking follow-up; the closer must carry it into the flip runbook). |

#### 4 — every AC bar, re-run VERBATIM by this lane

```
AC1 bar 1 — grep -c "ORACLE_DEPRECATION" apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts
  → 6 — exit 0. PASS.
AC1 bar 2 — npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --reporters=default
  → exit 0 — "Test Suites: 1 passed, 1 total"; "Tests: 5 passed, 5 total", and the FIVE pinned titles
    printed verbatim:
      ✓ warns with ORACLE_DEPRECATION on every oracle request
      ✓ defaults the retirement switch OFF when CSPRNG_ORACLE_RETIRED is unset
      ✓ answers 410 with the frozen ErrorEnvelope shape and the oracle_deprecated code
      ✓ does not warn on v1/auth, v1/discovery or v1/audit routes
      ✓ never logs the Authorization header or a request body
  the LOAD-BEARING title grep:
    grep -c "warns with ORACLE_DEPRECATION on every oracle request" …spec.ts   → 1 — exit 0. PASS.

AC2 bar 1 — grep -c "CSPRNG_ORACLE_RETIRED" …middleware.ts
  → 2 — exit 0. PASS.
AC2 bar 2 — grep -c "defaults the retirement switch OFF when CSPRNG_ORACLE_RETIRED is unset" …spec.ts
  → 1 — exit 0. PASS.

AC3 — grep -c "answers 410 with the frozen ErrorEnvelope shape and the oracle_deprecated code" …spec.ts
  → 1 — exit 0. PASS.
AC3 — grep -c "oracle_deprecated" …middleware.ts
  → 2 — exit 0. PASS.

AC4 bar 1 — test -f …middleware.ts && ! grep -q "tenant-journey" …middleware.ts \
    && echo "deprecation responder is decoupled from the frozen oracle"
  → "deprecation responder is decoupled from the frozen oracle" — exit 0. PASS.
AC4 bar 2 — node scripts/gate-onboarding-frozen.mjs --selftest | grep -c "SELFTEST PASS deprecation-responder-exempt"
  → 1 — exit 0. PASS.  (the selftest's full stdout, six PASS lines + two NOTEs on stderr:
      SELFTEST PASS apps/admin-exempt
      SELFTEST PASS frozen-blocked
      SELFTEST PASS waiver-required
      SELFTEST PASS waiver-accepted
      SELFTEST PASS oracle-frozen
      SELFTEST PASS deprecation-responder-exempt
      SELFTEST NOTE deletion-coverage: …
      SELFTEST NOTE oracle-deletion-coverage: …)

AC5 — git diff --quiet HEAD -- apps/gateway/src/tenant-journey/
  → exit 0. PASS.  Beyond the bar: git status --porcelain --untracked-files=all --
    apps/gateway/src/tenant-journey/ → 0 lines, and 9 files on disk = the 9 in
    `git ls-tree -r HEAD -- apps/gateway/src/tenant-journey/`.

AC6 — grep -cE "^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| user \|" docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md
  → 0 — exit 1 (no match). CORRECTLY UNSATISFIED BY DESIGN: the user's 2026-10-22 second directive
    authorized the FREEZE, the WARNING and the retirement's MECHANISM, not the retirement itself.
    The switch stays OFF and the oracle keeps serving. LEFT UNTICKED; NO waiver row is added.

AC7 — grep -cE "TKT-277c|TKT-277d|TKT-277e|TKT-277f|TKT-277g" docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md
  → 18 — exit 0. PASS (every slice the flip waits on is named). The count is self-referential — this
    lane's own rows add occurrences — so the bar's "≥ 5" is the load-bearing part.
```

#### 5 — the freeze boundary, verified by this lane

```
git diff --quiet HEAD -- apps/gateway/src/tenant-journey/   → exit 0 (the oracle directory is untouched)
node scripts/gate-onboarding-frozen.mjs --selftest          → exit 0, the six pinned PASS lines
rg -n "^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| user \|" docs/tickets/ | wc -l
  → 0 — no `Authorizer`-`user` row exists ANYWHERE in the corpus, which is AC6's correct state.
    (The only two `| user |` hits in the corpus are prose in TKT-277h and an APPROVER column in
     TKT-106b's AC table — neither is an `Authorizer`-`user` row, and neither matches AC6's pattern.)
```

### The QA-finding fix pass (2026-10-22, this lane: backend-dev)

**This lane answered QA's grade-A− verdict: the one FIX BEFORE ACCEPTANCE finding (the query-string
strip had no regression guard) and the one hazard QA had accepted as a runbook note (the
partial-retirement hazard), which the Supervisor OVERRODE as a runbook note and required to be
closed at the source.** Two spec cases were added. **The responder, the registration and the
`app.module.ts` were NOT changed** — `git diff --quiet HEAD -- apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts` → exit 0 (byte-identical to the code commit `1bdd25d4`): the strip and the match were already correct; what was missing was the PROOF that they stay correct.

#### Finding 1 — the query-string strip now has a regression guard

New title: **`never logs a query string and still matches a query-carrying oracle request`**.

```
The request:  POST /api/v1/tenants?token=super-secret-query-token&x=1
The logged line (verbatim):
  ORACLE_DEPRECATION method=POST path=/api/v1/tenants request_id=<uuid> retired=false

  · the `path=` field is the PATHNAME ONLY — the query string is stripped;
  · the line does NOT contain '?', 'token=', 'x=1' or the secret
    'super-secret-query-token' — asserted with `not.toContain` on each;
  · the ROUTE MATCH still works with a query string present: the oracle request is
    still matched and still warned on (exactly one warning), and the request is still
    forwarded (`next()` called, no response sent) while the switch is OFF;
  · a SUB-ROUTE carrying a query string is matched too:
    GET /api/v1/tenants/acme/status?token=super-secret-query-token
    → path=/api/v1/tenants/acme/status, and the secret is absent from the line;
  · the retired 410 answer carries no credential either (the secret is absent from the body).
```

**The guard is PROVEN to guard — a mutation test, run and reverted.** With the strip removed
from `requestPath` (the `cut >= 0` conditional deleted):

```
npx jest --config apps/gateway/jest.config.ts --testPathPatterns oracle-deprecation --reporters=default
  → Tests: 1 failed, 6 passed, 7 total
    ✕ never logs a query string and still matches a query-carrying oracle request
    ✓ (the other SIX tests stayed GREEN — including the five pinned titles)
```

The middleware was restored to byte-identical with HEAD immediately afterwards
(`git diff --quiet HEAD -- …/oracle-deprecation.middleware.ts` → exit 0).

#### Finding 2 — the sub-routes are proven THROUGH THE REAL REGISTRATION

New title: **`warns on and retires every oracle sub-route through the real app-module registration`**.

The case boots the **REAL `AppModule`** (`Test.createTestingModule({ imports: [AppModule] })`,
the gateway's `api` global prefix, the oracle's gRPC target pointed at a closed ephemeral port
so the oracle's own answer is fast and deterministic) — NOT a direct `use()` call — and then, for
**every** route the oracle serves, in two phases:

| Oracle route | Phase 1 — switch OFF | Phase 2 — switch ON |
| --- | --- | --- |
| `POST /api/v1/tenants` | warned on (`path=/api/v1/tenants`, `retired=false`), forwarded (status ≠ 410) | **410**, `code=oracle_deprecated`, body keys exactly `code`,`message`,`request_id` |
| `GET /api/v1/tenants/acme` | warned on, forwarded | **410**, `oracle_deprecated` |
| `PATCH /api/v1/tenants/acme` | warned on, forwarded | **410**, `oracle_deprecated` |
| `GET /api/v1/tenants/acme/status` | warned on, forwarded | **410**, `oracle_deprecated` |
| `POST /api/v1/tenants/acme/complete` | warned on, forwarded | **410**, `oracle_deprecated` |
| `POST /api/v1/tenants/acme/retry` | warned on, forwarded | **410**, `oracle_deprecated` |
| `GET /api/v1/tenants/acme/invitations` | warned on, forwarded | **410**, `oracle_deprecated` |
| `POST /api/v1/tenants/acme/invitations` | warned on, forwarded | **410**, `oracle_deprecated` |
| `GET /api/v1/slugs/acme/available` | warned on, forwarded | **410**, `oracle_deprecated` |

**EVERY oracle route is matched through the real registration, and every one of them is retired
by the responder rather than forwarded to the oracle. There was NO registration defect: the
registration (`'{*path}'`, every request under the gateway's global prefix) already covered the
whole oracle route set, so the fix is PROOF, not a code change.** The five sub-routes QA named
(`status`, `complete`, `retry`, `invitations`, `slugs/:slug/available`) are among the nine.

**The hazard is now DETECTED by the suite — a second mutation test, run and reverted.** With the
registration narrowed to the collection route only (`ORACLE_DEPRECATION_ROUTE = 'v1/tenants'`,
which still matches `/api/v1/tenants` — precisely the partial-retirement shape QA described):

```
npx jest --config apps/gateway/jest.config.ts --testPathPatterns oracle-deprecation --reporters=default
  → Tests: 1 failed, 6 passed, 7 total
    ✕ warns on and retires every oracle sub-route through the real app-module registration
        Expected length: 1
        Received length: 0
        Received array:  []
    ✓ (the other SIX tests stayed GREEN — including the five pinned titles)
```

That is the hazard itself: before this pass the whole suite was green through exactly that
narrowing; now it is red. The middleware was restored to byte-identical with HEAD immediately
afterwards.

> **QA CORRECTION (2026-10-22, backend-qa, re-verification pass).** The parenthetical above —
> *"which still matches `/api/v1/tenants` — precisely the partial-retirement shape QA described"* —
> is **NOT true of the tree**, and QA measured it. Under that mutation the responder does not fire
> AT ALL: the collection route `/api/v1/tenants` produced **zero** warnings and the pre-existing
> 410 case received the stub oracle's `201`. So `'v1/tenants'` is a **total-failure** shape, not a
> partial-retirement one. **The mutation's VALUE is unaffected and is stronger than the original
> text claimed**: with the OLD six tests the whole suite stayed green through the narrowing, and
> now **exactly one** test — the new sub-route case — is red, so the new case is the guard. QA
> separately reproduced a **genuine** partial-retirement narrowing
> (`ORACLE_DEPRECATION_ROUTE = '{*v1/tenants}'`, which covers the tenants family and drops the
> slugs route): under it the old six stayed green and the new case went red (`Expected length: 1
> / Received length: 0`) — so the hazard QA named **is** reachable and **is** now detected. All
> three mutations were restored byte-identical with HEAD immediately afterwards
> (`git diff --quiet HEAD -- apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts`
> → exit 0). See the QA re-verification block and the decision log.

#### The gates, observed at the fix pass

```
npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --reporters=default
  → exit 0 — "Test Suites: 1 passed, 1 total"; "Tests: 7 passed, 7 total", and the titles:
      ✓ warns with ORACLE_DEPRECATION on every oracle request
      ✓ defaults the retirement switch OFF when CSPRNG_ORACLE_RETIRED is unset
      ✓ answers 410 with the frozen ErrorEnvelope shape and the oracle_deprecated code
      ✓ does not warn on v1/auth, v1/discovery or v1/audit routes
      ✓ never logs the Authorization header or a request body
      ✓ never logs a query string and still matches a query-carrying oracle request
      ✓ warns on and retires every oracle sub-route through the real app-module registration
    The FIVE PINNED TITLES are unchanged — not renamed, not reworded.

npx tsc -p apps/gateway/tsconfig.app.json --noEmit   → exit 0
npx nx run gateway:lint                               → exit 0 — 14 problems (0 errors, 14 warnings),
    NONE in this slice's files (they are in audit/, discovery/ and proto/ — foreign lanes' files)

npx nx run gateway:test -- --silent                   → "Test Suites: 1 failed, 9 passed, 10 total";
                                                       "Tests: 3 failed, 189 passed, 192 total"
  The 3 failures are the ESTABLISHED FOREIGN BASELINE in apps/gateway/src/auth/auth.controller.spec.ts
  (login step 2 / validate / refresh — "returns the Core JWT unchanged"), which the QA and testing
  lanes verified as pre-existing and which this slice did NOT touch and did NOT fix. The totals are
  the landed 187 + the 2 new tests = 189; the reds are unchanged at 3.

COVERAGE (jest's text reporter; the nx preset's reporter is html):
  oracle-deprecation.middleware.ts → 97.82% stmts, 86.95% branch, 100% funcs, 97.72% lines
  (was 97.82 / 82.60 / 100 / 97.72 — the BRANCH figure rose 4.35 points)
  The `requestPath` true-arm — the `cut >= 0` conditional at line 107 — went from
  branch counts [0, 36] to [3, 54]: the TRUE arm is now taken (three query-carrying URLs), and
  the FALSE arm still dominates. The remaining uncovered line is 96 (`firstString`'s
  no-usable-candidate fallback) and the remaining 0-count arm is line 108's empty-path
  fallback — QA's ACCEPTED RISK (3), untouched and still accepted.

git diff --quiet HEAD -- apps/gateway/src/tenant-journey/   → exit 0 (the oracle is untouched)
node scripts/gate-doc-integrity.mjs --quiet               → exit 0 — TOTALS REGRESSION=0, VERDICT: PASS
node scripts/gate-session-stamp-order.mjs                 → 0 violations
node scripts/gate-session-stamp-future.mjs                → AHEAD=0
node scripts/gate-decision-log-table.mjs                  → names NONE of TKT-277i
node scripts/gate-ticket-scope-clarity.mjs                → REGRESSION=0
grep -cE "^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| user \|" …TKT-277i….md
  → 0 — exit 1. AC6 is STILL correctly UNSATISFIED: the retirement is not authorized, the
    switch stays OFF, and `Status` stays `open`.
```

#### A jest-sandbox caveat found while fixing Finding 2 (recorded, because it will bite)

The jest sandbox gives each test file a COPY of the process environment, and in that copy the
**dot** write form (`process.env.CSRNG_ORACLE_RETIRED = '1'`) is NOT visible to code that reads
the variable, while the **bracket** write form (`process.env[ORACLE_RETIRED_ENV] = '1'`) IS —
measured: `process.env.CSRNG_ORACLE_RETIRED` read `'1'` in the test while
`process.env['CSPRNG_ORACLE_RETIRED']` read `undefined` in the same expression. The responder
reads the variable with the bracket form, and the spec writes it with the bracket form, so the
switch is seen — but a test that writes the variable with the dot form will silently observe a
retired=false responder and a "no warning" result. **This is a test-authoring trap, not a
responder defect**: in production `process.env` is the process environment and the per-request
read is exact.

> **QA CORRECTION (2026-10-22, backend-qa, re-verification pass).** The paragraph above states a
> rule about the jest sandbox that is **NOT TRUE**, and QA measured it in this repo's own sandbox:
> the dot and the bracket access forms are **the SAME key** — a dot write is read back identically
> through the bracket form and vice versa. What the quoted measurement actually compares is **two
> different key names**: `CSRNG_ORACLE_RETIRED` (the `P` dropped) against `CSPRNG_ORACLE_RETIRED`
> (the switch's real name). The trap is real but its cause is the **misspelling**, not the access
> form — and the fix is to write the switch from the exported constant `ORACLE_RETIRED_ENV`, which
> the spec does. The responder is not defective. The corrected statement, the measurement that
> refutes the original, and the form the flip runbook must carry are in `## Risks / open questions`
> (the row "A jest-sandbox trap worth knowing before writing the next test here") and in the
> decision log.

### The QA re-verification (2026-10-22, this lane: backend-qa)

**This lane's remit.** The re-verification after the implementer answered QA's one
fix-before-acceptance finding (the query-string strip's missing guard) and the Supervisor's
override of one accepted risk (the unpinned registration's breadth). QA is read-only on the code:
this lane edited nothing under `apps/gateway/` except three TEMPORARY MUTATIONS, each restored to
byte-identical with HEAD immediately afterwards and verified (the before/after SHAs are recorded
below).

#### 1 — the code under test is the code QA graded

```
git diff --quiet 1bdd25d4 HEAD -- apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts  → exit 0
git diff --quiet 1bdd25d4 HEAD -- apps/gateway/src/app/app.module.ts                                    → exit 0
git show --stat b906c823                                                                                → ONE file:
    apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.spec.ts | 182 insertions(+), 1 deletion(-)
```
The responder and the registration are **byte-identical to the versions QA graded**; the fix pass
touched the SPEC only. The five PINNED titles are byte-unchanged — a diff of the spec against the
graded commit removes no pinned title, and none was renamed or reworded.

#### 2 — the re-runs, independent of the implementer's report

```
npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --reporters=default
  → exit 0 — "Test Suites: 1 passed, 1 total"; "Tests: 7 passed, 7 total", and the SEVEN titles:
      ✓ warns with ORACLE_DEPRECATION on every oracle request
      ✓ defaults the retirement switch OFF when CSPRNG_ORACLE_RETIRED is unset
      ✓ answers 410 with the frozen ErrorEnvelope shape and the oracle_deprecated code
      ✓ does not warn on v1/auth, v1/discovery or v1/audit routes
      ✓ never logs the Authorization header or a request body
      ✓ never logs a query string and still matches a query-carrying oracle request
      ✓ warns on and retires every oracle sub-route through the real app-module registration

npx tsc -p apps/gateway/tsconfig.app.json --noEmit   → exit 0
npx nx run gateway:lint                               → exit 0 — 14 problems (0 errors, 14 warnings),
   NONE in this slice's files (oracle-deprecation/*, app/app.module.ts are at 0 problems)

npx nx run gateway:test -- --silent                   → exit 1
    Test Suites: 1 failed, 9 passed, 10 total
    Tests:       3 failed, 189 passed, 192 total
  the 3 reds are the ESTABLISHED FOREIGN BASELINE in apps/gateway/src/auth/auth.controller.spec.ts
  (login step 2 / validate / refresh — "returns the Core JWT unchanged"), untouched by this slice.
  189 = the landed 187 + the 2 new tests; the reds are unchanged at 3.

COVERAGE (jest's text reporter, the same config the testing lane used):
  oracle-deprecation.middleware.ts → 97.82% stmts, 86.95% branch, 100% funcs, 97.72% lines
  the `requestPath` true-arm (the `cut >= 0` conditional at line 107):
      branch[2] cond-expr line=107 counts=[3, 54]   (was [0, 36] — the TRUE arm is now taken)
      branch[3] cond-expr line=108 counts=[57, 0]   (the empty-path fallback — still uncovered)
      branch[4] cond-expr line=118 counts=[0, 48]   (the array-valued `x-request-id` arm — still uncovered)
  read off the JSON coverage map, exactly as the testing lane read it.
```

#### 3 — the two mutation claims, REPRODUCED BY QA (not accepted on report)

QA mutated the source itself, three times, and restored each mutation immediately. The file's
blob SHA before any mutation was **`afbfaa51dbe5df126d5a6a34ed38406526541a3f`**; after all three
mutations the SHA is **the same value**, and `git diff --quiet HEAD -- …middleware.ts` → exit 0.

| # | Mutation | Result | Which test went red |
| --- | --- | --- | --- |
| M1 | the query-string strip removed (`const path = cut >= 0 ? raw.slice(0, cut) : raw;` → `const path = raw;`) | `Tests: 1 failed, 6 passed, 7 total` | **only** `never logs a query string and still matches a query-carrying oracle request` |
| M2a | the registration narrowed (`ORACLE_DEPRECATION_ROUTE = '{*path}'` → `'v1/tenants'`) — the implementer's mutation | `Tests: 1 failed, 6 passed, 7 total`, `Expected length: 1 / Received length: 0` | **only** `warns on and retires every oracle sub-route through the real app-module registration` |
| M2b | the registration narrowed to `'api/v1/tenants'` (QA's own shape) | `Tests: 2 failed, 5 passed, 7 total` — the new case (`Expected length: 1 / Received length: 0`) AND the pre-existing 410 case (it received the stub oracle's `201`, i.e. the responder did not fire at all) | both |
| M2c | the registration narrowed to `'{*v1/tenants}'` — a **genuine partial retirement**: the tenants family still matches, the **slugs** route is dropped | `Tests: 1 failed, 6 passed, 7 total`, `Expected length: 1 / Received length: 0` | **only** the new sub-route case |

**M1 and M2a reproduce the implementer's claims exactly** — the same numbers, the same single red
test, the same `Expected length: 1 / Received length: 0`. **M2c is QA's own addition and it is the
decisive one**: it is the partial-retirement shape QA's finding named, and under it the OLD six
tests stayed green while the NEW case went red. The new case is therefore the guard that closes
that hole, and not merely a restatement of the old six. (M2b and M2a also showed that the
implementer's parenthetical describing the `'v1/tenants'` mutation as "still matching
`/api/v1/tenants`" is not true of the tree — see the QA CORRECTION in the fix-pass block above.)

**Restoration proof, after all three mutations:**

```
git hash-object apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts
  → afbfaa51dbe5df126d5a6a34ed38406526541a3f      (identical to the pre-mutation value)
git diff --quiet HEAD -- apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts → exit 0
git diff --quiet HEAD -- apps/gateway/src/app/app.module.ts                                        → exit 0
git diff --quiet HEAD -- apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.spec.ts   → exit 0
npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --silent
  → exit 0 — "Tests: 7 passed, 7 total"
```
**NO MUTATION REMAINS IN THE TREE.** QA also ran a throwaway jest probe (under the gitignored
`tmp/` tree, since deleted) to settle the fix pass's jest claim; it touched no tracked file.

#### 4 — the freeze boundary, re-verified

```
git diff --quiet HEAD -- apps/gateway/src/tenant-journey/   → exit 0
node scripts/gate-onboarding-frozen.mjs --selftest          → exit 0, the six pinned PASS lines
rg -n "^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| user \|" docs/tickets/ | wc -l → 0  (AC6's state, unchanged)
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-22 | project-manager | Ticket cut: scope + command-based ACs + owner stated; every AC bar run and observed at cut (AC1–AC4 correctly unsatisfied, AC5 passing as a regression guard, AC6 correctly unsatisfied by design, AC7 passing) | gates run pre-commit; see `## Verification`; landing SHA appended at close |
| 2026-10-22 | backend-dev | Implementation: the responder, its spec and the `app.module.ts` registration landed. Scoped suite 5/5 with the five pinned titles; `tsc` exit 0; `gateway:lint` exit 0 (0 errors, 14 pre-existing warnings, none in this slice's files); full gateway suite 187 passed / 3 failed / 190 total, the 3 reds a proven baseline in `apps/gateway/src/auth/auth.controller.spec.ts` (this slice did not touch it). Every AC bar re-run: AC1, AC2, AC3, AC4, AC5 (strengthened bar), AC7 PASS; **AC6 correctly FAILS at 0** — the retirement is NOT authorized and the switch stays OFF. The two ticket corrections (the `jwt-hook.ts` hunk was investigated and REMOVED; AC5's bar widened to the whole oracle directory) are recorded above and in the decision log. | code commit `1bdd25d4` (`feat(gateway): warn and deprecate the tenant-journey oracle`) — one scope root, `apps/gateway`; the ticket record and the session section ride in the companion docs commit, whose SHA is appended at close. See `## Verification` → "The implementation pass"; the ACs are deliberately left UNticked and `Status` is deliberately left `open` — QA and the closer own both |
| 2026-10-22 | backend-testing | TEST GATE for the landed slice (the responder, its spec, the `app.module.ts` registration; this lane edited NOTHING under `apps/gateway/`). **Scoped suite** `npx nx run gateway:test -- --testPathPatterns=oracle-deprecation --silent` → **exit 0**, "Test Suites: 1 passed, 1 total", "Tests: 5 passed, 5 total"; the same target with `--reporters=default` prints the FIVE pinned titles verbatim — "warns with ORACLE_DEPRECATION on every oracle request", "defaults the retirement switch OFF when CSPRNG_ORACLE_RETIRED is unset", "answers 410 with the frozen ErrorEnvelope shape and the oracle_deprecated code", "does not warn on v1/auth, v1/discovery or v1/audit routes", "never logs the Authorization header or a request body" (the nx jest preset's own reporter prints only the totals; `--reporters=default` is the invocation that carries the titles). **Full suite** `npx nx run gateway:test -- --silent` → **exit 1**, "Test Suites: 1 failed, 9 passed, 10 total", "Tests: 3 failed, 187 passed, 190 total". **FOREIGN BASELINE — VERIFIED, not asserted:** the auth spec ALONE → exit 1, "3 failed, 68 passed, 71 total"; the whole suite with the new spec EXCLUDED (`--testPathIgnorePatterns=oracle-deprecation`) → exit 1, "Test Suites: 1 failed, 8 passed, 9 total", "Tests: 3 failed, 182 passed, 185 total" — the SAME 3 titles both times, so the count is IDENTICAL with and without the slice and the 5 new tests are purely additive (187 − 182 = 5). The reds are also traceable to a FOREIGN commit: `211db675` (2026-10-12, TKT-125u) commented out `.toString('base64url')` at `apps/gateway/src/auth/auth.controller.ts:61` while the spec's three assertions still expect it; that commit PREDATES this slice's code commit `1bdd25d4`, and the auth spec is byte-identical to HEAD. NOT fixed here — the auth thin-proxy is a foreign ticket's surface. **Coverage** of the new file: `oracle-deprecation.middleware.ts` = **97.82% stmts, 82.60% branch, 100% funcs, 97.72% lines** (no coverage floor is configured for this TypeScript project — the 60% rule is the Go `internal/` floor and does not apply; the nx preset's only reporter is `html`, so the table was taken with jest's `text` reporter). **Per-behaviour verdicts:** (1) warns on EVERY matched request — **PASS** (9 route cases, exactly 1 warning each; an independent real-`AppModule` probe: 4 sequential requests, 1 warning each); (2) the literal token `ORACLE_DEPRECATION` + the pinned `method=… path=… request_id=… retired=…` shape — **PASS** (asserted field-by-field, and the line printed verbatim by the probe); (3) never logs the Authorization header, a bearer token, a body or an idempotency key — **PASS** (4 secrets asserted absent and the line asserted to carry only the 5 pinned fields); (4a) the switch defaults OFF when unset — **PASS** (unset plus `''`,`0`,`false`,`no`,`yes`,`11`,`trueish`); (4b) the switch is read PER REQUEST — **PASS** (the spec flips it between two requests; the probe flips it on a LIVE single-instance real app: off 400 → on 410 → off 400 → off 400, one warning each); (5) switch ON → 410, body keys exactly `code`,`message`,`request_id`, `code === 'oracle_deprecated'`, request NOT forwarded — **PASS** (the stub oracle's hit counter stays 0; on the real app the oracle's own 400 is replaced by the 410); (6) `v1/auth`, `v1/discovery`, `v1/audit` and non-oracle paths neither warned nor short-circuited — **PASS** (9 paths incl. the `tenantsfoo` near miss; the probe confirms 0 oracle warnings on `/api/v1/auth/login` and `/healthz`). **NOT COVERED BY ANY TEST — findings for the QA lane, not nits:** the query-string strip (`requestPath`'s `cut >= 0` true-arm is NEVER taken — no test passes a URL with `?`, although the code comment and the decision log make that strip a credential-hygiene rule); the array-valued `x-request-id` header arm; `firstString`'s no-usable-candidate fallback and the empty-path `'/'` fallback (the four exported helpers have no direct unit test, only indirect `use()` calls, so these branches are unreachable by the current suite); and `ORACLE_DEPRECATION_ROUTE`'s VALUE is unpinned — the spec and `app.module.ts` share the same exported constant, so a narrowing that still matches `/api/v1/tenants` would leave the whole committed suite green while silently stopping the warning on the oracle's sub-routes (the 9 sub-route cases bypass the registration by calling `use()` directly). **Every AC bar re-run verbatim:** AC1 bar 1 → 6 (exit 0); AC1 bar 2 → exit 0 with the load-bearing title grep → 1; AC2 bar 1 → 2 (exit 0); AC2 bar 2 → title grep → 1; AC3 title grep → 1 (exit 0) and `oracle_deprecated` grep → 2 (exit 0); AC4 bar 1 → "deprecation responder is decoupled from the frozen oracle" (exit 0); AC4 bar 2 → 1 (exit 0), the selftest printing all six `SELFTEST PASS` lines including `deprecation-responder-exempt`; AC5 → `git diff --quiet HEAD -- apps/gateway/src/tenant-journey/` exit 0, and 0 untracked files in the oracle directory — byte-identical to HEAD; **AC6 → 0, exit 1 — CORRECTLY UNSATISFIED BY DESIGN** (the retirement is NOT authorized, the switch stays OFF; a repo-wide grep finds NO `Authorizer`-`user` row anywhere under `docs/tickets/`); AC7 → 17 (exit 0). The scoped static gates re-run green too: `npx tsc -p apps/gateway/tsconfig.app.json --noEmit` → exit 0 and `npx nx run gateway:lint` → exit 0 (14 warnings, 0 errors, NONE in this slice's files). The ACs are deliberately left UNticked and `Status` is deliberately left `open` — the QA lane and the closer own both | raw outputs in `## Verification` → "The testing pass (2026-10-22, this lane: backend-testing)"; the foreign-baseline determination and the coverage method are in the decision log |
| 2026-10-22 | backend-qa | QA GATE for the landed slice — the static analysis, the implementation-detail GRADE, the AC verdicts and the four uncovered paths the testing lane handed over. This lane edited NOTHING under `apps/gateway/` (QA is read-only on the code); it edited only this ticket and `docs/sessions/2026-10-22.md`. **STATIC GATES, run independently:** `npx tsc -p apps/gateway/tsconfig.app.json --noEmit` → **exit 0**; `npx nx run gateway:lint` → **exit 0**, 14 problems (0 errors, 14 warnings), and **NONE in this slice's files** — `oracle-deprecation.middleware.ts`, `oracle-deprecation.middleware.spec.ts` and `app/app.module.ts` are each at 0 problems; the 14 warnings are in `audit/audit.controller.spec.ts`, `audit/audit.service.spec.ts`, `audit/audit.service.ts`, `discovery/discovery.controller.spec.ts` and `proto/google/protobuf/timestamp.ts`, all FOREIGN lanes' files. The Go-family gates do not apply to this TypeScript project, and the doc-integrity gate remains devops-qa's final gate. **GRADE: A−** (scale A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F; floor B−). Per criterion: **(a) sufficiency — PASS, strong.** The details commit the file paths, the inline envelope shape, the exact five-field log line, the credential prohibition, the request-id resolution rule, the route-matching RULE, the switch's name/spellings/default/per-request read, the 410 body keys and code, the registration seam, the untouched-oracle rule and the five pinned test titles, so no contract decision was left to the implementer; only the matcher's MECHANISM and the registration's breadth were open, and the details explicitly leave those open. Evidence: the details read against the landed middleware and its spec; the spec's five titles are the ticket's five pinned titles, verbatim. **(b) tree-truth — PASS, with ONE false citation.** Verified independently, every material claim is TRUE: the registration seam IS `app.module.ts` (the code commit `1bdd25d4` touched exactly three files under `apps/gateway` and NOT `main.ts`); the oracle directory IS byte-identical to HEAD; the other prefixes ARE `v1/auth` (`auth.controller.ts:41`), `v1/discovery` (`discovery.controller.ts:48`), `v1/audit` (`audit.controller.ts:39`); the global prefix IS `api` (`main.ts:21`); the frozen envelope IS the three-field shape at `dto.ts:31-35`; the oracle's request-id resolution IS at `tenant-journey.controller.ts:57`; the live wizard DOES call the oracle at `apps/web/src/lib/tenant-journey/api.ts:197`; the express pin IS `^5.2.1`. **ONE claim is FALSE:** the details cited `apps/gateway/src/main.ts:66` for the repo's `Logger.warn` convention, and that file has NO `Logger.warn` call at all — `grep -n "warn" apps/gateway/src/main.ts` → no output, in HEAD and in the working tree; its logger calls are `Logger.log` (the boot URL at line 66). The convention claim survives on the other citation (`tenant-context.middleware.ts:131` and `:139` are `this.logger.warn(...)` on a class logger — the shape the responder uses), so this is a CITATION error, not a contract error; it is CORRECTED IN PLACE and the correction is disclosed in the decision log. **(c) agreement — PASS, with ONE verification gap.** Every AC's bar asserts something the details commit to, and no AC contradicts a detail; the gap is that the details commit to the query-string strip as a credential-hygiene rule while NO bar and NO test can fail if the strip is removed. A− rather than A because of those two findings; a grade of B+ would mis-signal insufficient details, which these are not. **THE FOUR UNCOVERED PATHS, VERDICTED:** (1) the query-string strip — **FIX BEFORE ACCEPTANCE** (weighed as a credential-hygiene control: it is the single boundary that keeps a `?token=…` out of the log AND out of the route match; the shipped code is correct, so this is a missing regression guard, not a live leak; it does not affect today's serving posture but must land before the close verdict — owner backend-dev); (2) the array-valued `x-request-id` arm — **ACCEPTED RISK** (a correlation id, not a credential; the rule is deterministic and the fallback cannot crash — owner backend-dev); (3) `firstString`'s and `requestPath`'s no-candidate fallbacks and the absence of a DIRECT unit test for the four exported helpers — **ACCEPTED RISK** (defensive no-crash branches, worst case `next()` on a non-oracle path; the helpers are already covered indirectly by five behavioural tests — owner backend-dev); (4) `ORACLE_DEPRECATION_ROUTE`'s VALUE being unpinned — **ACCEPTED RISK** (the ticket deliberately pins the RULE and leaves the registration's mechanism to the implementer, and the existing Risk row already carries the downgrade variant of the hazard; but a narrowing that still matches `/api/v1/tenants` would leave the oracle's SUB-ROUTES un-warned and, at flip time, still serving while the collection route 410s — a PARTIAL retirement — so the closer must carry it into the flip runbook — owner backend-dev). **AC VERDICTS:** AC1, AC2, AC3, AC4, AC5 and AC7 are TICKED, each with its observed output in the parenthetical beside it. **AC6 is LEFT UNTICKED and NO waiver row is added** — the retirement's explicit USER authorization does not exist (the repo-wide grep for an `Authorizer`-`user` row returns 0), the switch stays OFF and the oracle keeps serving; a ticket cannot close with an unticked, unwaived AC, and the close is the closer's act. **`Status` stays `open`.** | static-gate outputs, the grade's per-criterion findings, the four verdicts and every AC bar's observed output: `## Verification` → "The QA gate (2026-10-22, this lane: backend-qa)"; the grade's reasoning, the path verdicts and the AC-tick decision: the three new decision-log rows dated 2026-10-22; the follow-ups: `## Risks / open questions` |
| 2026-10-22 | backend-dev | FIX PASS answering QA's grade-A− verdict: the one **FIX BEFORE ACCEPTANCE** finding (the query-string strip had no regression guard) and the one hazard QA accepted as a runbook note (the partial-retirement hazard), which the Supervisor OVERRODE and required to be closed at the source. **Two spec cases added; the responder and the registration were NOT changed** — `git diff --quiet HEAD -- apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts` → exit 0 (byte-identical to the code commit `1bdd25d4`), because the strip and the match were already correct and what was missing was the PROOF that they stay correct. **(1) THE STRIP'S GUARD** — new title `never logs a query string and still matches a query-carrying oracle request`: `POST /api/v1/tenants?token=super-secret-query-token&x=1` logs `ORACLE_DEPRECATION method=POST path=/api/v1/tenants request_id=<uuid> retired=false` — the `path=` field is the pathname only, the line contains neither `?` nor `token=` nor the secret, and the oracle request is STILL MATCHED and still warned on (a `?`-carrying sub-route likewise). **The guard is proven to guard:** deleting the strip from `requestPath` turns this test RED (`Tests: 1 failed, 6 passed, 7 total`) while the other six — including the five PINNED titles — stay green; the middleware was restored to byte-identical with HEAD immediately afterwards. **(2) THE SUB-ROUTE PROOF THROUGH THE REAL REGISTRATION** — new title `warns on and retires every oracle sub-route through the real app-module registration`: the case boots the REAL `AppModule` (the gateway's `api` global prefix; the oracle's gRPC target pointed at a closed ephemeral port), NOT a direct `use()` call, and proves for EVERY route the oracle serves — `POST /api/v1/tenants`, `GET`/`PATCH /api/v1/tenants/acme`, `GET /api/v1/tenants/acme/status`, `POST /api/v1/tenants/acme/complete`, `POST /api/v1/tenants/acme/retry`, `GET`/`POST /api/v1/tenants/acme/invitations`, `GET /api/v1/slugs/acme/available` — that it is warned on while the switch is OFF (and forwarded, status ≠ 410) and that it is answered **410 `oracle_deprecated`** with the exact body keys while the switch is ON. **THERE WAS NO REGISTRATION DEFECT: the registration already covered the whole oracle route set**, so the fix is PROOF, not a code change — and the hazard is now DETECTED by the suite: narrowing the registration to the collection route only (`ORACLE_DEPRECATION_ROUTE = 'v1/tenants'`, the partial-retirement shape QA described) turns this test RED (`Tests: 1 failed, 6 passed, 7 total`) while the other six stay green; the middleware was restored to byte-identical with HEAD immediately afterwards. **GATES:** scoped suite exit 0 — `Tests: 7 passed, 7 total` (the five pinned titles unchanged); `tsc` exit 0; `gateway:lint` exit 0 (0 errors, 14 pre-existing warnings, none in this slice's files); full gateway suite `Tests: 3 failed, 189 passed, 192 total` — the 3 reds are the ESTABLISHED FOREIGN BASELINE in `apps/gateway/src/auth/auth.controller.spec.ts` (not touched, not fixed), and the 189 is the landed 187 + these 2. **COVERAGE:** `oracle-deprecation.middleware.ts` 97.82% stmts, **86.95% branch** (was 82.60 — +4.35 points), 100% funcs, 97.72% lines; the `requestPath` true-arm (the `cut >= 0` conditional, line 107) went from branch counts **[0, 36]** to **[3, 54]**. `git diff --quiet HEAD -- apps/gateway/src/tenant-journey/` → exit 0 (the oracle is untouched). `gate-doc-integrity.mjs --quiet` → exit 0, REGRESSION=0. `gate-session-stamp-order` → 0 violations; `gate-session-stamp-future` → AHEAD=0. **AC6 is still correctly UNSATISFIED at 0, `Status` is still `open`, and no `Authorizer`-`user` row was created.** | code commit `b906c823` (`test(gateway): guard the oracle warning against credential-bearing URLs`) — one scope root, `apps/gateway`, ONE file (the spec; the responder and the registration are byte-identical to the code commit `1bdd25d4`); the ticket record and the session section ride in the companion docs commit, whose SHA is appended at close. The raw outputs: `## Verification` → "The QA-finding fix pass (2026-10-22, this lane: backend-dev)"; the two decisions: the decision log's two new rows dated 2026-10-22; the follow-ups: `## Risks / open questions` |
| 2026-10-22 | backend-qa | **RE-VERIFICATION** after the implementer answered QA's one fix-before-acceptance finding and the Supervisor overrode one accepted risk. QA edited nothing under `apps/gateway/` except THREE TEMPORARY MUTATIONS, each restored to byte-identical with HEAD immediately afterwards and verified by SHA (`afbfaa51dbe5df126d5a6a34ed38406526541a3f` before and after; `git diff --quiet HEAD` → exit 0 on the middleware, the spec and `app.module.ts`; the scoped suite green again at 7/7). **THE CODE UNDER TEST IS THE CODE QA GRADED:** `git diff --quiet 1bdd25d4 HEAD` → exit 0 for the middleware AND for `app.module.ts`; the fix commit `b906c823` touched ONE file (the spec, +182/−1); the five PINNED titles are byte-unchanged. **RE-RUNS (independent):** scoped suite `--reporters=default` → exit 0, "7 passed, 7 total", the seven titles captured; `npx tsc -p apps/gateway/tsconfig.app.json --noEmit` → **exit 0**; `npx nx run gateway:lint` → **exit 0**, 14 problems (0 errors, 14 warnings), **NONE in the slice's files**; the full gateway suite → exit 1, "3 failed, 189 passed, 192 total", the 3 being the ESTABLISHED FOREIGN BASELINE in `apps/gateway/src/auth/auth.controller.spec.ts` (189 = 187 landed + the 2 new tests). **COVERAGE:** 97.82% stmts, **86.95% branch** (was 82.60), 100% funcs, 97.72% lines; the `requestPath` true-arm at line 107 went from `[0,36]` to **`[3,54]`** — VERIFIED on the JSON coverage map, not on report. **THE TWO MUTATION CLAIMS — REPRODUCED BY QA, not accepted on report:** M1 (the strip removed) → `1 failed, 6 passed, 7 total`, and the ONLY red test is `never logs a query string and still matches a query-carrying oracle request`; M2a (the registration narrowed to `'v1/tenants'`, the implementer's mutation) → `1 failed, 6 passed, 7 total` with `Expected length: 1 / Received length: 0`, and the ONLY red test is `warns on and retires every oracle sub-route through the real app-module registration`. QA added a THIRD, decisive shape — M2c, `'{*v1/tenants}'`, a GENUINE partial retirement that keeps the tenants family and drops the slugs route: under it the OLD SIX stayed green and the NEW case went red, which is precisely the hole QA's finding named. **GRADE: A** (was A−) — see the per-criterion findings in `## Verification` → "The QA re-verification". Both findings that held the ticket at A− are **CLOSED**: the false `main.ts:66` citation (corrected in place at the first QA gate, disclosed in the decision log) and the agreement gap on the query-string strip (now pinned by a mutation-proven guard, so AC1's "no credential is logged" claim can finally fail if the strip is removed). **A NEW FINDING WAS FOUND IN THIS PASS AND IS CORRECTED IN PLACE:** the fix pass recorded a rule about the jest sandbox that is **not true** — "the DOT write form is not visible to a reader while the BRACKET write form is" — whose cited measurement compares **two different key names** (`CSRNG_ORACLE_RETIRED`, the `P` dropped, against the switch's real `CSPRNG_ORACLE_RETIRED`). QA measured the actual rule in this repo's own jest sandbox: the dot and bracket forms are **the same key**; the trap is the **misspelling**, and the switch must be written from the exported constant `ORACLE_RETIRED_ENV` (which the spec does). The responder is NOT defective. The false rule is corrected in place in the fix-pass block and in the `## Risks / open questions` row the flip runbook would have carried, with the refuting measurement in both places and in the decision log. **THE FOUR UNCOVERED PATHS, RE-ISSUED:** (1) the query-string strip → **CLOSED** (fix-before-acceptance satisfied; the guard exists, the mutation proves it guards, the true-arm is exercised); (2) the array-valued `x-request-id` arm → **REMAINS AN ACCEPTED RISK** (untouched; `branch[4]` still `[0,48]`); (3) `firstString`'s and `requestPath`'s no-candidate fallbacks and the absence of a direct unit test for the four exported helpers → **REMAINS AN ACCEPTED RISK** (untouched; `branch[3]` still `[57,0]`, line 96 still 0 hits); (4) `ORACLE_DEPRECATION_ROUTE`'s unpinned value → **CLOSED** (the Supervisor's override is satisfied at the source: all nine oracle routes are now driven through the REAL `AppModule` registration, and QA's M2c proves the new case is the guard). **AC VERDICTS — UNCHANGED:** AC1, AC2, AC3, AC4, AC5 and AC7 remain TICKED (every bar re-run and re-observed: `6`/exit 0, suite exit 0 with the title grep `1`; `2`/exit 0 with the title grep `1`; title grep `1` and `oracle_deprecated` `2`; the decoupling chain exit 0 and the selftest `1`; `git diff --quiet HEAD -- apps/gateway/src/tenant-journey/` exit 0; `19`/exit 0). **AC6 remains 0, exit 1 — CORRECTLY UNSATISFIED BY DESIGN, LEFT UNTICKED, NO waiver row added** (the repo-wide grep for an `Authorizer`-`user` row returns 0; the retirement's authorization is the user's alone and there is no approver for it; the switch stays OFF and the oracle keeps serving). **`Status` stays `open`.** **CLOSE READINESS:** the slice's OWN gates are green and its QA findings are closed; the ticket still cannot close, because AC6 is the user's authorization and a ticket cannot close with an unticked, unwaived AC. The closer (backend-lead) must also carry into the flip runbook: the `## Flip precondition` table (a–f), the CORRECTED switch-name rule (write the switch from `ORACLE_RETIRED_ENV`; a misspelling silently yields `retired=false`), the nine-route flip check (a flip must be verified on ALL NINE oracle routes, not only `/api/v1/tenants`), the pre-flip scoped-suite run, and the Express-5 wildcard caveat. | the re-run evidence, the mutation table and the grade's per-criterion findings: `## Verification` → "The QA re-verification (2026-10-22, this lane: backend-qa)"; the three new decision-log rows dated 2026-10-22 (the re-grade, the mutation-verification method, the correction of the false jest rule); the follow-ups: `## Risks / open questions` |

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
- **FOLLOW-UP (QA, 2026-10-22) — the query-string strip has NO test, and that is the one gap the QA gate refuses to wave through.** `requestPath` cuts the path at the first `?` and BOTH the log line and the route match read that cut path, so the strip is the single boundary that keeps a credential out of both. The shipped code is correct — this is a missing REGRESSION GUARD, not a live leak, and today's serving posture is unaffected — but the query string is the input channel most likely to carry a token in a URL, and the pinned title "never logs the Authorization header or a request body" does not cover it, so a future simplification of `requestPath` would reintroduce the leak with the whole committed suite still green. **Verdict: FIX BEFORE ACCEPTANCE.** One spec case closes it — a request whose path carries a query string, asserting the secret is absent from the warning line and that the logged `path=` carries no `?`. **Owner: backend-dev.** It is required before the close verdict, and it is NOT a reason to hold this QA gate.
- **FOLLOW-UP (QA, 2026-10-22) — the three remaining uncovered paths are ACCEPTED RISKS, recorded here so they are not rediscovered as findings.** (a) the array-valued `x-request-id` arm: express delivers a repeated header as an array, the code takes the FIRST element, the value is a correlation id rather than a credential, and the fallback cannot crash (an empty array yields `undefined`, the `typeof` guard turns it into `''`, and a fresh UUID is generated). (b) `firstString`'s no-usable-candidate fallback and `requestPath`'s empty-path fallback: both are defensive no-crash branches whose worst case is `next()` on a path that is not the oracle's. (c) the absence of a DIRECT unit test for the four exported helpers (`requestPath`, `resolveRequestId`, `isOracleRequest`, `isOracleRetired`): they are already reached indirectly by five behavioural tests that assert their outputs, so a helper-level spec is tidiness rather than new assurance. **Owner: backend-dev**, as one non-blocking helper-level spec.
- **FOLLOW-UP (QA, 2026-10-22) — `ORACLE_DEPRECATION_ROUTE`'s VALUE is unpinned, and the hazard is a PARTIAL retirement, not only a logging gap.** The spec and `app.module.ts` share the same exported constant, so they move in lockstep and the committed suite stays green; only the exact `/api/v1/tenants` is proven THROUGH the registration, while the nine sub-route cases bypass it by calling `use()` directly. A narrowing of the constant that still matches `/api/v1/tenants` would leave the oracle's sub-routes (`status`, `complete`, `retry`, `invitations`) un-warned and — at flip time — STILL SERVING while the collection route answers 410. The switch is OFF today, so nothing is partially retired now. **Verdict: ACCEPTED RISK** (the ticket deliberately pins the RULE and leaves the registration's mechanism to the implementer, and the row above already carries the Express-downgrade variant of the hazard), with one registration-level case on a SUB-route closing it. **Owner: backend-dev** for the case; **the closer (backend-lead) must carry the partial-retirement hazard into the flip runbook** so the flip is re-verified against the sub-routes, not only against `/api/v1/tenants`.
- **RESOLVED by backend-dev (2026-10-22) — the two QA follow-ups above are now CLOSED, and the partial-retirement hazard is DETECTED by the suite.** The query-string strip has a regression guard (`never logs a query string and still matches a query-carrying oracle request`), and the sub-routes are proven THROUGH THE REAL `AppModule` REGISTRATION (`warns on and retires every oracle sub-route through the real app-module registration`). Both guards were PROVEN by mutation: removing the strip, and narrowing the registration to the collection route only, each turn exactly one new test RED while the other six — including the five PINNED titles — stay green. **There was NO registration defect:** the registration already covered the whole oracle route set, so the outcome is PROOF, not a code change. The three ACCEPTED RISKS above (the array-valued `x-request-id` arm, `firstString`'s no-candidate fallback and `requestPath`'s empty-path fallback) remain ACCEPTED and untouched — they are defensive no-crash branches, and the last one's 0-count arm is the only branch still uncovered in `requestPath`.
- **FOLLOW-UP (QA, 2026-10-22, re-verification pass) — findings 1 and 4 are CLOSED, findings 2 and 3 REMAIN ACCEPTED RISKS, and the flip runbook must carry five items.** **CLOSED:** (1) the query-string strip's regression guard — verified by QA, not on report: QA removed the strip itself (M1) and the suite went `1 failed, 6 passed, 7 total` with the ONLY red test being the new one, and the file's blob SHA is unchanged after the restoration (`afbfaa51dbe5df126d5a6a34ed38406526541a3f` before and after; `git diff --quiet HEAD` → exit 0); the `requestPath` true-arm is exercised (`[3,54]`). (4) the unpinned `ORACLE_DEPRECATION_ROUTE` — closed at the source by the Supervisor's override: all nine oracle routes are now driven through the REAL `AppModule` registration, and QA's own M2c mutation (`'{*v1/tenants}'`, a genuine partial retirement that keeps the tenants family and drops the slugs route) left the OLD six green while the NEW case went red, which is the proof that the new case is the guard. **REMAINING ACCEPTED RISKS (non-blocking, owner backend-dev):** (2) the array-valued `x-request-id` arm — `branch[4]` is still `[0,48]`; (3) `firstString`'s no-candidate fallback and `requestPath`'s empty-path fallback — `branch[3]` is still `[57,0]` and line 96 is still 0 hits; plus the absence of a DIRECT unit test for the four exported helpers. Both are defensive no-crash branches with no credential or contract consequence, and neither is a reason to hold the close. **THE FLIP RUNBOOK MUST CARRY:** (i) the whole `## Flip precondition` table — the flip waits on 277c, 277d, 277e, 277f, 277g AND the user's authorization, and the switch stays OFF until every row holds; (ii) **the switch's name, exactly: `CSPRNG_ORACLE_RETIRED`** — write it from the exported constant `ORACLE_RETIRED_ENV`, because a MISSPELLED name (e.g. `CSRNG_ORACLE_RETIRED`) sets a different variable and the responder then correctly reports `retired=false`, which reads as a responder bug and is not one (the dot and bracket access forms are the same key — see the corrected row above); (iii) **the flip must be verified on ALL NINE oracle routes**, not only on `/api/v1/tenants` — a partial retirement (the tenants family retired, the slugs route still serving) is the hazard the new test now detects, so the flip's own smoke check must cover the collection route, every sub-route and the slugs route; (iv) **the scoped suite must be run as a pre-flip check** (`npx nx run gateway:test -- --testPathPatterns=oracle-deprecation` → 7/7), because the registration's breadth and the strip are now guarded by tests and a green suite is what proves the flip would cover the whole route set; (v) the Express-5 wildcard caveat — `ORACLE_DEPRECATION_ROUTE` is `'{*path}'`, and an Express 4 downgrade would make the registration silently stop matching, so any express major-version change must be checked against that constant before the flip.
- **A jest-sandbox trap worth knowing before writing the next test here: the DOT write form of an environment variable is not visible to a reader in the same file, while the BRACKET write form is.** Measured in this repo's jest sandbox: `process.env.CSRNG_ORACLE_RETIRED = '1'` reads back `'1'` through the dot form while `process.env['CSPRNG_ORACLE_RETIRED']` reads `undefined` — in the SAME expression, in the SAME file. The responder READS the switch with the bracket form and the spec WRITES it with the bracket form, so the switch is seen — but a test that writes it with the dot form will silently observe a `retired=false` responder and a "no warning" result, and will look like a responder bug. **This is a test-authoring trap, not a responder defect**: in production `process.env` is the process environment and the per-request read is exact.
  - **QA CORRECTION (2026-10-22, backend-qa, re-verification pass) — the paragraph above is WRONG about the sandbox and RIGHT about nothing; the real trap is a MISSPELLED VARIABLE NAME.** The measurement it cites compares **two different key names**: `CSRNG_ORACLE_RETIRED` (the `P` dropped) and `CSPRNG_ORACLE_RETIRED` (the switch's real name). It is not a dot-versus-bracket effect. QA measured the actual rule in this repo's own jest sandbox (a throwaway probe, since deleted): a dot write is read back identically through the bracket form and vice versa — **the access form is irrelevant, the two forms are the SAME key**. The TRUE rule, which the flip runbook must carry: **the switch's name is `CSPRNG_ORACLE_RETIRED`; a misspelling of it (e.g. `CSRNG_ORACLE_RETIRED`) sets a DIFFERENT variable, and the responder then correctly reports `retired=false`.** A future test that writes the switch by hand from memory can therefore observe a `retired=false` responder and read it as a responder bug. The safe practice is to write it from the exported constant `ORACLE_RETIRED_ENV` — which the spec does, and which is why the responder and the spec always agree. **The responder is not defective and the sandbox is not magic**: in production `process.env` is the process environment and the per-request read is exact. (The implementer's session section of 2026-10-22T10:56:43 carries the superseded statement; this row supersedes it, and the decision log records the correction and the measurement.)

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

### The QA pass (2026-10-22, this lane: backend-qa)

- `docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md` — this file: the AC ticks (AC1–AC5 and AC7, each with its observed output; **AC6 deliberately left unticked and no waiver row added**), the QA `## Verification` block ("The QA gate"), the `## Audit` row, three new decision-log rows, three new `## Risks / open questions` follow-ups, and ONE IN-PLACE CORRECTION to `## Implementation details` — the false `apps/gateway/src/main.ts:66` citation for the repo's `Logger.warn` convention, disclosed in the correction itself and in the decision log.
- `docs/sessions/2026-10-22.md` — this lane's session section.
- **NOT touched:** anything under `apps/gateway/` (QA is read-only on the code), `apps/gateway/src/tenant-journey/`, `apps/gateway/src/main.ts`, `scripts/`, `.husky/`, any ADR, the parent ticket, any other ticket, `docs/tickets/README.md`. `Status` is deliberately left `open` and AC6 is deliberately left unticked — the close is the closer's (backend-lead's) act.

### The QA-finding fix pass (2026-10-22, this lane: backend-dev)

- `apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.spec.ts` — the two new cases: `never logs a query string and still matches a query-carrying oracle request` (the strip's regression guard) and `warns on and retires every oracle sub-route through the real app-module registration` (the sub-route proof through the REAL `AppModule`). The file also gained the `bootRealApp()` helper, the `closedEndpoint()` helper and the real-`AppModule` import. **The five PINNED titles are unchanged.**
- `apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts` — **NOT CHANGED**: `git diff --quiet HEAD -- …/oracle-deprecation.middleware.ts` → exit 0 (byte-identical to the code commit `1bdd25d4`). The strip and the route match were already correct; what was missing was the PROOF that they stay correct, and the proof lives in the spec.
- `apps/gateway/src/app/app.module.ts` — **NOT CHANGED**: the registration's breadth was investigated and found CORRECT (it already covers the whole oracle route set), so there was no defect to fix.
- `docs/sessions/2026-10-22.md` — this lane's session section for the fix pass.
- `docs/tickets/TKT-277i-oracle-deprecation-warning-and-retirement.md` — this file: the fix pass's `## Verification` block, the `## Audit` row, two decision-log rows and two `## Risks / open questions` rows (the two QA follow-ups marked RESOLVED, and the jest dot-vs-bracket env trap).
- **NOT touched:** anything under `apps/gateway/src/tenant-journey/` (byte-identical to HEAD), `apps/gateway/src/main.ts`, `scripts/`, `.husky/`, any ADR, any other ticket, `docs/tickets/README.md`. **AC6 was NOT ticked, `Status` was NOT flipped, and no `Authorizer`-`user` row was created.**
