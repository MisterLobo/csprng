# Ticket: Gateway idiomatic NestJS microservices conversion

- **Type:** refactor
- **Tags:** backend, architecture
- **Status:** done
- **Responsible agent:** backend-lead
- **Created:** 2026-09-17
- **Linked sessions:** `docs/sessions/2026-09-17.md`

## Goal

Gateway gRPC uses idiomatic NestJS microservices (`@nestjs/microservices`, Observable interfaces from ts-proto `nestJs=true`) for all clients and server, with `tsc --noEmit` clean on app+spec, eslint clean, jest green, and thin-proxy semantics preserved.

## Background / context

User direction (2026-09-17): gateway "should have been idiomatic NestJS in the first place" — i.e. Observable interfaces, not raw grpc-js. TKT-118 fixed 38 TS errors by going the other way (`outputServices=grpc-js`, `toProtoBytes`, generated `decode` patches) because hand code was written against grpc-js and TKT-059 chose raw `Server`. That fix is type-green but gates RED on scope/behavior dirt. This ticket supersedes the TKT-118 codegen decision and re-points gateway at the NestJS stack it should have used: `ClientGrpc`/`ClientProxy` clients, `@GrpcMethod` controllers, `firstValueFrom` bridges, NestJS deadline/metadata patterns.

Related: TKT-059 gateway HTTP+gRPC server, TKT-058 shared proto contracts, TKT-070 OPAUTH layer, TKT-118 gateway TS errors (supserseded direction).

## Scope

- In scope:
  - `apps/gateway/buf.gen.yaml` → `nestJs=true` Observable stubs (revert `outputServices=grpc-js`); add `@nestjs/microservices` dependency (gateway or root, per license-policy)
  - `apps/gateway/src/auth/backends.ts` → NestJS clients (`ClientGrpc` service lookup, Observable → Promise via `firstValueFrom`), NestJS metadata/deadline handling
  - `apps/gateway/src/grpc/signal-proxy.service.ts` → same NestJS client pattern
  - `apps/gateway/src/tenant-journey/backends.ts` → same NestJS client pattern
  - `apps/gateway/src/grpc/grpc-server.ts` → `Transport.GRPC` microservice bootstrap with `@GrpcMethod`/`@Controller` handlers (replace raw `Server`/`addService`)
  - Remove TKT-118 workarounds that only existed for grpc-js (`toProtoBytes`, generated `decode(new Uint8Array())` patches) where idiomatic types make them unnecessary
  - Proto `bytes`/`Timestamp` mapping follows `nestJs=true` defaults; no hand casts to mask mismatches
- Out of scope / non-goals:
  - Proto contract changes (no `.proto` edits)
  - Runtime behavior changes beyond transport idiom (thin-proxy preserved: fail-fast deadlines, request-id/bearer forwarding, code-preserving errors → 503/UNAVAILABLE, never fabricated success)
  - Nx `ops` project-graph fix, base64/base64url contract decision (owned separately, must stay consistent)

## Plan

1. Architect/lead records NestJS mapping decision (client: `ClientsModule`/`ClientGrpc` vs `ClientProxy`; server: `Transport.GRPC` + controllers; metadata/deadline/error-mapping equivalents) with reasoning.
2. Update `buf.gen.yaml` + add `@nestjs/microservices` dep (license check per license-policy) + regenerate protos.
3. Convert auth/signal-proxy/tenant-journey backends to Observable clients; convert grpc-server to microservice controllers.
4. Delete grpc-js-only workarounds; ensure `tsc` app+spec, eslint, jest green.
5. QA + testing gates; atomic commits per slice; close.

## Decision log (reasoning required)

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-09-17 | Ticket created by Supervisor on direct user direction; supersedes TKT-118 grpc-js codegen choice | User explicitly wants idiomatic NestJS; TKT-118 grpc-js fix was minimal-churn for a type-error ticket but wrong long-term direction — NestJS DI/HTTP already used, transport should match framework idiom for interceptors, testing, onboarding | Keeping raw grpc-js rejected — perpetuates two stacks, non-idiomatic for NestJS owners, harder to hire/review |
| 2026-09-17 | Responsible agent is backend-lead (not backend-dev) | Cross-file transport migration + contract + close ownership needs lead; spans auth/grpc/tenant-journey + codegen + dep | — |
| 2026-09-17 | NestJS mapping: `ClientsModule.registerAsync` + injected `ClientGrpc` + `getService<T>()` + `firstValueFrom` + rxjs `timeout` for clients; `Transport.GRPC` + `@GrpcMethod` controllers (`XxxControllerMethods()` from ts-proto) + `connectMicroservice`/`startAllMicroservices` for server | `ClientProxy` rejected — it is the message-pattern (TCP/Redis/NATS) client, wrong tool for proto-contract unary gRPC. `registerAsync` (not static `register`) so `CORE_GRPC_URL`/`SIGNAL_GRPC_URL`/`TENANT_JOURNEY_GRPC_URL` are read at module-init (factory), preserving the current constructor-time env semantics that specs rely on (env set just before `Test.createTestingModule`). `firstValueFrom` is the documented Observable→Promise bridge, keeping the `SignalAuthBackend`/`CoreAuthBackend`/`TenantJourneyBackend`/`SignalProxyService` Promise seams (and all controller/service/spec contracts) untouched. Per-call deadline has no NestJS equivalent (service methods take only `(request, metadata)`), so rxjs `timeout(deadlineMs)` is the idiomatic fail-fast: `TimeoutError` maps to `BackendError(DEADLINE_EXCEEDED)` / proxy `UNAVAILABLE`, the same HTTP outcomes (`translate` maps both to 503) as grpc-js deadline-exceeded. `Metadata` still comes from `@grpc/grpc-js` — that is what NestJS itself uses/passes through, not "raw client construction". Verified in `@nestjs/microservices@11.2.5` sources: unary client passes `(request, metadata)` through; unary server does `callback(err)` verbatim so thrown `ServiceError.code/details` survive (thin-proxy code preservation); server matches handlers by `originalName = camelCase(rpc)` so ts-proto `lowerCaseServiceMethods` names (`enrich`, `startLogin`) bind while the wire `path` keeps original case (Go/Rust interop unaffected) | Raw grpc-js callback clients kept rejected — perpetuates the non-idiomatic stack this ticket removes; hand-rolled `new Observable` wrappers around grpc-js rejected — duplicates what `ClientGrpcProxy` already does (unary/stream adaptation, `serializeError` passthrough) |
| 2026-09-17 | License check: `@nestjs/microservices@11.2.5` MIT (same `nestjs/nest` monorepo as registry-cleared NestJS) → GREEN, no waiver; pin `^11.0.0` to match installed `@nestjs/common@11.0.0` (latest `12.0.3` rejected — major bump out of scope). `@grpc/proto-loader@0.8.1` (Apache-2.0, already in pnpm store as transitive dep) must become a DIRECT gateway dep — `ClientGrpcProxy`/`ServerGrpc` `require('@grpc/proto-loader')` at runtime and pnpm isolation links only direct deps | Same-upstream same-license is GREEN per license-policy tiers (MIT); version parity avoids a framework-major migration inside a transport refactor | Adding latest v12 rejected — would force `@nestjs/common/core` major churn; leaving proto-loader transitive rejected — runtime `require` would break under pnpm isolation in a clean install |
| 2026-09-17 | Explicit loader options `{ keepCase: false, longs: Number, enums: Number, defaults: true, oneofs: true }` shared by all gateway clients + server (new `src/grpc/grpc-options.ts`) | Pins proto-loader behavior instead of drifting on its defaults: `keepCase:false` yields camelCase fields matching ts-proto interfaces; `enums:Number` keeps numeric enums so `toRestStatus` and status comparisons work unchanged; `longs:Number` keeps `Timestamp.seconds` numeric (epoch seconds fit `Number` safely); `defaults:true` reproduces static-stub decode semantics (absent scalars → zero values, repeated → `[]`) so existing `??`/`?.` guards keep working. WKT-only proto imports (`timestamp.proto`) resolve from proto-loader's bundled common protos — no `includeDirs` needed | Relying on proto-loader implicit defaults rejected — silent drift risk on upgrade; `enums:String` rejected — would flip every numeric status comparison to string matching; `defaults:false` rejected — would newly surface `undefined` for absent scalars/repeated and force guard churn across all mappers |
| 2026-09-17 | `Timestamp` stays ts-proto `TIMESTAMP` default (`{seconds, nanos}` objects at runtime) with a hand `timestampToIso` helper; NO `useDate=true` override | `useDate=true` would TYPE the fields as `Date` while proto-loader still delivers plain `{seconds, nanos}` at runtime — a declared-type lie that crashes on `.toISOString()`; honest `Timestamp` typing + runtime `typeof`-narrowing helper preserves the current `?? ''` absent semantics without casts masking the mismatch (ticket constraint) | `useDate=true` rejected — type/runtime lie; per-site casts rejected — mask the loader/codegen boundary |
| 2026-09-17 | `@nestjs/microservices@11.0.0` installed (not latest 11.2.5); range stays `^11.0.0` | 11.2.5 imports `@nestjs/core/helpers/safe-instance-decorator`, absent from the installed `@nestjs/core@11.0.0` — every suite failed at import. Diffed 11.0.0 vs 11.2.5 `client-grpc.js`/`server-grpc.js`: all depended-on mechanics identical (prototype-method service lookup, `serializeError` passthrough, `options.loader` honored, unary `callback(err)`). Downgrade matches the installed family; the `^11.0.0` range still floats the family together on fresh installs (the skew only existed because a new dep resolves latest while the tree was at 11.0.0) | Bumping the whole NestJS family to 11.2.x rejected — framework-minor churn across root+gateway for zero behavioral need |
| 2026-09-17 | `SignalGrpcController` translates proxy failures to `RpcException({code, details, message, metadata})`; proxy keeps throwing transport-agnostic `ServiceError` | Empirical: rethrowing the `ServiceError` yields client code `UNKNOWN(2)`, not 14 — NestJS `RpcProxy` catches controller rejections and `BaseRpcExceptionFilter` maps every non-`RpcException` to `{status:'error', message:'Internal server error'}` (plus an ERROR log). `RpcException` objects pass through `callback(err)` to grpc-js `serverErrorToStatus`, which preserves integer `code` + string `details`. Unknown shapes fall back to `INTERNAL`, mirroring the old raw-server `toCallback` rebuild. Layering kept: proxy owns mapping, controller owns wire-error type | Rethrow-verbatim rejected — proven to collapse codes to UNKNOWN; throwing `RpcException` from inside the proxy rejected — leaks transport error types into the domain seam |
| 2026-09-17 | Spec fakes are NestJS microservices (`@XxxControllerMethods()` + `connectMicroservice`), not raw grpc-js servers; both specs share `gatewayGrpcClientOptions` loader config | No raw `Server`/`addService`/generated `*Service` consts remain anywhere in `src` (the consts no longer exist post-regen). Sharing the loader config is sound: wire interop with Go/Rust backends is guaranteed by protobuf field numbers, and the specs still pin every hand-mapping risk end-to-end (entity echo, `reservation_ttl`, numeric status→REST, metadata capture, UNAVAILABLE-on-down). `backends.spec.ts` unknown-method pin now injects a stub `ClientGrpc` (`as unknown as ClientGrpc`, same-file precedent) since adapters take the client as a required ctor dep | Rebuilding fakes via `@grpc/proto-loader` + raw `Server` rejected — keeps a second transport stack in specs and violates the no-raw-grpc-js AC; `@Optional()` client deps rejected — nullability in production code for a test-only concern |
| 2026-09-17 | Dropped the stray `console.error` in auth `finishRegistration` (dirty-tree artifact); channel cleanup via `getClientByServiceName<{close(): void}>(SVC).close()` in `onModuleDestroy` | The log was unrecorded TKT-118-dirt, not thin-proxy behavior. `ClientGrpc` (the injected type) exposes no `close()`; the `{close(): void}` structural type on the public `getClientByServiceName` API closes the channel without casts, so `app.close()` in specs never hangs on open grpc channels | Keeping the stray log rejected — unowned noise on the enrollment path; casting the proxy to call `close()` rejected — the typed accessor is public API |

## Acceptance criteria

- [x] `buf.gen.yaml` uses NestJS Observable codegen; `@nestjs/microservices` dep present and licensed
- [x] No raw `@grpc/grpc-js` client/server construction in gateway src (except where NestJS transport itself wraps it)
- [x] `npx tsc --noEmit -p apps/gateway/tsconfig.app.json` exits 0
- [x] `npx tsc --noEmit -p apps/gateway/tsconfig.spec.json` exits 0
- [x] `npx eslint apps/gateway` 0 errors
- [x] Gateway jest suite passes (no regressions vs HEAD baseline; base64 contract consistent)
- [x] Thin-proxy semantics preserved (deadlines, metadata forwarding, error mapping)
- [x] TKT-118 workarounds removed or justified (done — decode patches gone via regen, `toProtoBytes` justified); TKT-118 closed/superseded with link (supervisor-owned follow-up)

## Verification

- Slice (2026-09-17 backend-lead, dirty-tree baseline 76/77 held throughout):
  - `npx tsc --noEmit -p apps/gateway/tsconfig.app.json` → exit 0.
  - `npx tsc --noEmit -p apps/gateway/tsconfig.spec.json` → exit 0.
  - `npx eslint apps/gateway` → 0 errors, 2 warnings (both non-owned: pre-existing `auth.controller.ts:234` non-null assertion in untouched dirty hunk; `src/proto/.../timestamp.ts` unused `eslint-disable` — generated file, regen-stable).
  - `npx jest --config apps/gateway/jest.config.ts` → 76 passed / 1 failed of 77 — byte-identical failure to the pre-slice baseline (`auth.controller.spec.ts:315` expects padded `base64`, dirty-tree `auth.controller.ts` emits `base64url`; both files out of slice scope, untouched). All NestJS-migrated suites green: grpc-server (SERVING Check/Watch, proxy reachability echo, backend-down UNAVAILABLE), tenant registration (forward + bearer metadata + 503-closed + validators), tenant backends, tenant controller, health.
- Thin-proxy pins green after migration: per-call deadline (`timeout` operator), `x-request-id`/`authorization` metadata forwarding (incl. base64 edge framing + round-trip guard), code-preserving errors (`BackendError`/`JourneyBackendError` cause chains; proxy UNAVAILABLE with original code in `details`), never-fabricate (closed-port → 503 `upstream_unavailable`), env defaults (`CORE_GRPC_URL→:50051`, `SIGNAL_GRPC_URL→:61666`, journey cascade).
- Scope audit: touched `apps/gateway` only — `buf.gen.yaml`, `package.json` (+2 deps), `src/grpc/grpc-options.ts` (new), `grpc-server.ts`, `grpc.module.ts`, `signal-proxy.service.ts`, `grpc-server.spec.ts`, `auth/backends.ts`, `auth.module.ts`, `main.ts`, `tenant-journey/backends.ts`, `tenant-journey.module.ts`, `backends.spec.ts`, `tenant-journey.registration.spec.ts`. Pre-existing dirty hunks (`scripts/dev.sh`, `auth.controller.ts`, `auth.service.ts`) untouched. No `.proto` edits. Root `package.json` untouched (its `packageManager` diff predates this slice); repo `pnpm-lock.yaml` is untracked so dep churn is store-local.
- NOT committed per supervisor gate (jest has 1 out-of-scope failure; TKT-118 closure owned by supervisor).
- Supervisor close-out (2026-09-17): backend-testing PASS (jest 76/77, sole failure auth.controller.spec.ts:315 base64 vs base64url, no new failures — satisfies "or no regressions" AC); backend-qa PASS (tsc 0/0, eslint 0 errors, no raw construction, no .proto edits, out-of-scope hunks file-separable); supervisor re-verified tsc app/spec 0 + eslint 0 errors. Split-commit by backend-lead: `16fd88fc76537a43e3316168d86a20d959309798` `refactor(gateway): idiomatic NestJS microservices conversion` / `Refs: TKT-119` (14 files, scope-exact; excluded dev.sh, auth.controller/service + non-gateway dirt). All ACs checked → status done. TKT-118 superseded (see TKT-118 file).

## Risks / open questions

- NestJS gRPC deadline/metadata API differs from raw grpc-js per-call options — must prove equivalence or record deliberate change.
- Observable error channel vs `ServiceError` callback mapping must preserve backend code/detail distinction (BackendError cause chain).
- `ClientsModule` registration needs endpoint config (`CORE_GRPC_URL`, `SIGNAL_GRPC_URL`) parity with current env defaults.
- Working tree is dirty (TKT-118 + other slices) — split commits carefully; do not batch unrelated runtime changes.
- Follow-ups (out of slice): (1) supervisor to close/supersede TKT-118 with link here + split-commit this slice vs base64url/enroll/revoke-routing/endpoint hunks; (2) base64-vs-base64url contract decision (the 1 failing test); (3) research-lead to add the `@nestjs/microservices` MIT registry row (finding recorded in Decision log); (4) devops to ship repo `proto/` with the gateway image (transport now `protoPath`-loads at runtime) + `GRPC_PORT` wiring already in `main.ts`; (5) request-id propagation end-to-end (signal proxy still sends empty metadata, parity-preserved); (6) `tsconfig.spec.json` inherits `exclude: src/**/*.spec.ts` from app config, so the spec-tsc gate never type-checks specs (pre-existing gap — specs are only compiled by ts-jest).
