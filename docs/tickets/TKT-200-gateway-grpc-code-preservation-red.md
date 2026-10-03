# Ticket: Gateway gRPC backend-down published as UNKNOWN, not UNAVAILABLE

- **Type:** bugfix
- **Priority:** P4
- **Tags:** backend, bugfix
- **Status:** in-progress
- **Responsible agent:** backend-dev
- **Created:** 2026-09-30
- **Linked sessions:** `docs/sessions/2026-09-30.md`

## Goal

The gateway's gRPC face publishes a backend-down with its real canonical gRPC
code (`UNAVAILABLE`, 14) and the backend's own details string, on every
supported install layout — not `UNKNOWN` (2) with the literal details
`"Internal server error"`.

## Background / context

`apps/gateway/src/grpc/grpc-server.ts` translates a `SignalProxyService`
rejection into an `RpcException` carrying the proxy's canonical `code`, because
`@nestjs/microservices`' `BaseRpcExceptionFilter` re-throws any non-`RpcException`
rejection as `{status: 'error', message: 'Internal server error'}` and grpc-js's
`serverErrorToStatus` then defaults the wire code to `UNKNOWN`. That design is
TKT-119's (`docs/tickets/TKT-119-gateway-nestjs-idiomatic.md`, done) and is
correct — but it has an unstated precondition: **the `RpcException` the gateway
constructs must be the same class object the filter tests against**, because the
filter gates on `exception instanceof RpcException`.

`@nestjs/core` declares `@nestjs/microservices` as an *optional peer*. An
isolated package-manager store (bun's `.bun` layout, which is what this working
tree has installed — `bun.lock` is untracked, `node_modules/.bun` is dated
2026-09-17) materialises one instantiation for the workspace's direct
dependency and a second one nested under `@nestjs/core`. Same version
(`11.2.5`), different module objects:

```
app  @nestjs/microservices -> .bun/@nestjs+microservices@11.2.5+f7a438cfdc65eed8/...
core @nestjs/microservices -> .bun/@nestjs+microservices@11.2.5+20e20b9a60c4b55f/...
new appCopy.RpcException(...) instanceof coreCopy.RpcException === false
```

Measured under plain `node` (not only under Jest), so this is a deployed-behaviour
defect, not a test-harness artifact. The pin
`gRPC server (health + Signal proxy) › Signal proxy maps backend-down to
UNAVAILABLE (no silent mocks)` in `apps/gateway/src/grpc/grpc-server.spec.ts`
caught it: it received code `2` where the contract is `14`.

Impact if shipped: every `UNAVAILABLE` from Signal/Core is laundered into
`UNKNOWN`. Standard gRPC retry policies do not retry `UNKNOWN`, so a transient
backend outage becomes a hard client failure; and the backend's own `details`
string (which distinguishes reuse-vs-revoked, NOT_FOUND, PERMISSION_DENIED, …)
is replaced by `"Internal server error"`, so callers lose the distinction too.

## Scope

- In scope:
  - `apps/gateway/src/grpc/grpc-server.ts` — construct the exception from the
    `RpcException` class the installed filter actually gates on.
  - `apps/gateway/src/grpc/grpc-server.spec.ts` — pin that class-identity
    invariant directly, so a future split surfaces as a named failure instead
    of a mystery `UNKNOWN` on the wire.
- Out of scope / non-goals:
  - Deduplicating the install tree. That is an environment/lockfile concern
    (`bun.lock` is untracked; the tracked lockfile is `package-lock.json`, which
    has **no** `@nestjs/microservices` entry at all and is therefore stale
    against `apps/gateway/package.json`). Recorded as a finding below, not fixed
    here — the gateway must be correct on the layout the team actually runs.
  - The four `proxy transparency (stub backends)` failures and the
    `TKT-127 PII-at-rest gateway contract › enroll start/finish forward the raw
    sub verbatim` failure. Both are caused by uncommitted work in
    `apps/gateway/src/auth/` owned by another lane. See "Reported, not fixed".

## Plan

1. Reproduce in a pristine `git worktree` to establish the committed-state
   baseline separately from the dirty main tree.
2. Measure the `backends.ts` control the prior record claimed.
3. Fix the product in `grpc-server.ts`; add the identity pin in the spec.
4. Mutation-check the two load-bearing pins, then run the three gates.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-09-30 | Reconcile "5 failed" vs the recorded "2 failed / 110": the recorded figure is correct for the committed state, and today's five is a *different failure set* produced by the dirty main tree, not more tests and not a moved tree. | Measured in a pristine `git worktree` at HEAD `e0c7a9a`: `2 failed, 110 passed, 112 total`. The dirty main tree: `5 failed, 107 passed, 112 total`. The **total is 112 in both**, so nothing was added or removed; the failing set differs by `+4` (the other lane's uncommitted `base64`→`base64url` product change in `auth.controller.ts`) and `−1` (their same change adds the `enroll` route, which retires this ticket's sibling 404). | Accepting the dirty-tree figure as the baseline — it would have attributed four other-lane WIP failures to this ticket and "fixed" them by editing files that lane owns. |
| 2026-09-30 | Reject the recorded hypothesis that the failures are pinned to `backends.ts` at `ae06998^`. | Control run: in the pristine worktree, `git checkout ae06998^ -- apps/gateway/src/auth/backends.ts` then `nx test gateway` yields the **identical** `2 failed, 110 passed, 112 total` and the identical two names. `backends.ts` is not in the failing path of either remaining failure. | Carrying the hypothesis forward — it points at a file that provably changes nothing, and "byte-identical with backends.ts at `ae06998^`" was true only because the hypothesis was never tested. |
| 2026-09-30 | Classify the gRPC failure as a **real product defect**, not a stale expectation. | The test name ("maps backend-down to UNAVAILABLE", "no silent mocks") and the TKT-119 code comment both state the contract, and the code demonstrably violates it on the wire (2 instead of 14, details replaced). The test asserts behaviour the product has not delivered, so the product is wrong. | Editing the expectation to accept `UNKNOWN` — that deletes a real guarantee, converts a retriable outage into a non-retriable one, and discards the backend's own error detail. Explicitly rejected. |
| 2026-09-30 | Fix the product by resolving `RpcException` through `@nestjs/core`'s own directory, with a fallback to the static import. | It is the exact invariant that is broken, and the exact resolution the framework itself uses (`@nestjs/core` loads `@nestjs/microservices` via `loadPackage`, i.e. a `require` from its own directory). It holds in a deduplicated tree (both sides are one module) *and* in a duplicated one, and it needs no change to the HTTP error surface. | (a) Deduplicating the install — not a repo change, not verifiable from a commit, and leaves the gateway wrong on any layout the team runs. (b) Registering a code-preserving exception filter for the gRPC face — needs `connectMicroservice(options, {inheritAppConfig:false})` plus a microservice-scoped filter, which means editing `main.ts`; `main.ts` carries another lane's uncommitted work, and a global filter would also have to re-implement HTTP's `ExceptionsHandler` on a security-sensitive error path. (c) Throwing a plain `{code, details}` object — `BaseRpcExceptionFilter.handleUnknownError` swallows every non-`RpcException` into `UNKNOWN` regardless of shape, so this cannot work. |
| 2026-09-30 | Add a second, direct pin for the class-identity invariant instead of relying only on the end-to-end wire pin. | The wire pin reports `2` vs `14` and does not say why. The identity pin names the actual invariant and fails at the unit level, so a future install split is diagnosed immediately. It resolves the class independently of the production code path, so it fails if *either* side drifts, and it is not a lock-in on the workaround: in a deduplicated tree both resolutions are the same module and it still passes. | Relying on the wire pin alone — it cannot distinguish "wrong code mapping" from "class identity split", which is precisely the ambiguity that produced this ticket. |
| 2026-09-30 | Do not fix the two auth-side failures; report them. | Both are caused by uncommitted work in `apps/gateway/src/auth/auth.controller.ts`, `auth.service.ts` and `auth.controller.spec.ts`, which another lane owns. Per the lane rule, another lane's uncommitted work is a finding to report, not to fix by committing their file. | Fixing the `enroll` 404 by adding the route — committed `auth.controller.ts` has no `@Post('enroll')`, but the other lane's uncommitted diff adds exactly that route plus `enrollStart`/`enrollFinish`; landing my own copy would collide with their in-flight work. |

## Acceptance criteria

- [ ] `nx test gateway` reports the gRPC suite `gRPC server (health + Signal proxy)` fully green, with `Signal proxy maps backend-down to UNAVAILABLE (no silent mocks)` passing.
- [ ] `nx test gateway` in a pristine `git worktree` at the commit parent shows strictly fewer failures than the recorded `2 failed / 110 passed / 112 total` baseline, and the gRPC failure is no longer among them.
- [ ] Reverting the fix in `apps/gateway/src/grpc/grpc-server.ts` (constructing the statically imported `RpcException` instead of the filter's) makes both the end-to-end backend-down pin and the class-identity pin fail, with the end-to-end pin reporting `Received: 2` against `Expected: 14`.
- [ ] Forcing the translated code to something other than the backend's canonical code (for example `status.INTERNAL`) makes the backend-down pin fail with `Received: 13` against `Expected: 14`.
- [ ] `nx lint gateway` reports `0 errors`.
- [ ] `npx tsc --noEmit` in `apps/gateway` exits 0.
- [ ] No test is skipped, focused, or quarantined, and no existing assertion is weakened or deleted.

## Verification

- Pristine worktree at HEAD `e0c7a9a`, before the fix:
  `Test Suites: 2 failed, 6 passed, 8 total` / `Tests: 2 failed, 110 passed, 112 total`.
- `backends.ts` control (`git checkout ae06998^ -- apps/gateway/src/auth/backends.ts`):
  `Tests: 2 failed, 110 passed, 112 total` — identical set. Hypothesis rejected.
- Pristine worktree after the fix: `Test Suites: 1 failed, 7 passed, 8 total` /
  `Tests: 1 failed, 112 passed, 113 total`. The remaining failure is the
  `enroll` 404 (other lane's in-flight route), not the gRPC mapping.
- Mutation A (`code: err.code` → `code: status.INTERNAL`): backend-down pin fails
  `Expected: 14 / Received: 13`; the identity pin fails identically.
- Mutation B (`FilterRpcException` → `RpcException`, i.e. the pre-fix code):
  backend-down pin fails `Expected: 14 / Received: 2`; identity pin fails.
- Mutation C (pristine `auth.controller.ts` drops the first Signal byte of
  `credential_response`): `login step 1 returns Signal bytes verbatim` fails
  `Expected: "Y3JlZC1yZXNwb25zZS1ieXRlcw==" / Received: "cmVkLXJlc3BvbnNlLWJ5dGVz"`.
  Run to confirm that pin is still load-bearing, not silenced.
- `nx lint gateway`: `✖ 13 problems (0 errors, 13 warnings)`, all pre-existing and
  none in the touched files.
- `npx tsc --noEmit -p tsconfig.spec.json` in `apps/gateway`: exit 0.

## Reported, not fixed (other lane's uncommitted work)

- `apps/gateway/src/auth/auth.controller.ts` (uncommitted) switches the edge JSON
  framing from standard `base64` to unpadded `base64url` for `token`,
  `attempt_id`, `credential_response` and `registration_response`. The same
  lane's uncommitted spec only moved `credential_response` to `base64url`, so
  the four `proxy transparency (stub backends)` pins fail on `attempt_id` and
  `token` framing — `Expected: "c2VudGluZWwtY29yZS1qd3Q=" / Received:
  "c2VudGluZWwtY29yZS1qd3Q"` and the same for `attempt_id`. This is incomplete
  WIP in that lane, not a regression in committed code. TKT-161 does require
  unpadded base64url for `credential_response` (the Serenity WASM
  `client.finishLogin` strict-decodes it); whether `token` and `attempt_id`
  should follow is that lane's contract call, not this ticket's.
- The same uncommitted diff adds the `enroll` route, which is what this
  ticket's sibling failure (`enroll start/finish forward the raw sub verbatim`,
  `Expected: 200 / Received: 404`) needs. The pin comes from TKT-127's
  `555a701`; committed `auth.controller.ts` has no `@Post('enroll')`, so the
  product gap is real, but the fix is in flight in another lane.
- `apps/gateway/src/auth/auth.service.ts` (uncommitted) contains a stray
  `console.error('error:', err)` in `enrollStart`'s catch block. Not mine;
  flagged for the owning lane.

## Risks / open questions

- The committed `package-lock.json` has **no** `@nestjs/microservices` entry at
  all, while `apps/gateway/package.json` depends on it, and the tree's
  `bun.lock` is untracked. So the tracked lockfile is stale against the
  manifest, and the layout this fix was measured against is not reproducible
  from any committed lockfile. This fix makes the gateway correct on *both*
  layouts, but the lockfile staleness is an open devops/process item
  (adjacent to TKT-195's "HEAD does not build" and TKT-199's runner) and is
  deliberately not in scope here.
- `resolveFilterRpcException` calls `createRequire` at module load. It depends
  on `@nestjs/core` being resolvable and on a CommonJS emit
  (`apps/gateway/tsconfig.app.json` is `module: nodenext` with no `"type"`
  field, so CJS). If the gateway is ever bundled or moved to ESM this needs
  revisiting; the `try`/`catch` fallback keeps the previous behaviour if the
  resolution ever fails.
