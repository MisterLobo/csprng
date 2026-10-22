<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293a — The gateway's provider-journey module

- **Type:** feature
- **Priority:** P1
- **Tags:** backend
- **Status:** draft
- **Parent:** [TKT-293](TKT-293-provider-journey-transport.md) (provider-journey transport)
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** backend-dev (implementer); backend-lead (API contract review); backend-testing (testing); backend-qa (QA); devops-qa (doc-integrity); backend-lead (closer)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`
- **Depends on:** [TKT-293b](TKT-293b-core-provider-journey-grpc-service.md) (the `csprng.provider.v1` proto is the contract this module codes against); [TKT-293](TKT-293-provider-journey-transport.md) (the route/RPC table)
- **Blocks:** [TKT-293c](TKT-293c-web-provider-journey-transport.md) (the web transport calls this module's routes)
- **Refs:** [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md), [TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md) (policy owners; this ticket implements no policy)

## Goal

Implement the gateway's **provider-journey module**: ten wave-1 REST routes, a backend seam + gRPC adapter into Core's `csprng.provider.v1`, the DTOs, the envelope normalization, the auth/request-id/metadata propagation, the status mapping, the CORS method set, and the module registration. The gateway is the only backend origin the web app may call (ADR-005); this module is its fifth REST↔gRPC translation surface.

## Background / context

- **The routes do not exist.** Measured in the parent: `grep -rn '/provider/\|/providers/' apps/gateway/src --include='*.ts' | grep -v spec` finds only `discovery.controller.ts:122` (`@Get('providers')`, the dev-only stub, a different family).
- **The gateway's only outbound HTTP is OpenBao.** `grep -rn "fetch(\|axios" apps/gateway/src` → only `openbao/openbao-vault-agent.service.ts`. Every Core hop is gRPC.
- **The backend-seam pattern exists.** `TENANT_JOURNEY_BACKEND`, `SEARCH_BACKEND`, `CORE_AUTH_BACKEND` are the injection tokens, with the stub-injection test harness at `apps/gateway/src/discovery/discovery.controller.spec.ts:118-144`.
- **The envelope is `{code, message, request_id?}`** — the client parses it (`apps/web/src/lib/provider-journey/api.ts:8-12`). The gateway already owns `mapError` (`apps/gateway/src/tenant-journey/tenant-journey.service.ts:148-202`); this module follows it and **never relays a downstream body verbatim**.
- **CORS omits PUT and DELETE.** `apps/gateway/src/main.ts:54` → `methods: 'GET,HEAD,POST,PATCH,OPTIONS'`. The route set includes `PUT` (settings) and `DELETE` (blocks, overrides).

## Scope

### In scope

- The module `apps/gateway/src/provider-journey/`: controller, service, backend seam, gRPC adapter, DTOs, module registration.
- The **ten wave-1 routes** (after the `api` global prefix):
  - `GET /api/v1/provider/availability` → `ListAvailability`
  - `GET /api/v1/provider/settings` → `GetProviderSettings`
  - `PUT /api/v1/provider/settings` → `PutProviderSettings`
  - `POST /api/v1/provider/availability/blocks` → `CreateAvailabilityBlock`
  - `GET /api/v1/provider/availability/blocks/{id}` → `GetAvailabilityBlock`
  - `PATCH /api/v1/provider/availability/blocks/{id}` → `UpdateAvailabilityBlock`
  - `DELETE /api/v1/provider/availability/blocks/{id}` → `DeleteAvailabilityBlock`
  - `POST /api/v1/provider/availability/overrides` → `CreateAvailabilityOverride`
  - `PATCH /api/v1/provider/availability/overrides/{id}` → `UpdateAvailabilityOverride`
  - `DELETE /api/v1/provider/availability/overrides/{id}` → `DeleteAvailabilityOverride`
- **Envelope normalization** to `{code, message, request_id?}` for every failure; **never a relayed downstream body**.
- **Auth and metadata propagation**: `Authorization` (bearer), `x-request-id` (resolve if absent), `x-app-slug`, `x-enroll-audience`, `x-invite-token`, `x-idempotency-key` (the last four carried even though wave-1 routes do not yet set them, so the seam is uniform).
- **The fail-closed status mapping** (the parent §5 table).
- **CORS**: add `PUT` and `DELETE` to `main.ts:54`.
- Tests: `npx nx run gateway:test -- --testPathPatterns=provider-journey`.

### Out of scope / non-goals

- **The Core service and the availability writers** — [TKT-293b](TKT-293b-core-provider-journey-grpc-service.md).
- **The web transport** — [TKT-293c](TKT-293c-web-provider-journey-transport.md).
- **The six deferred contracts** — invitations ×3, profile ×2, evidence ×1 (parent's route table, wave 2).
- **Any policy decision** — role, membership state, vertical, eligibility, bookability.
- **`GET /provider/availability/overrides/{id}`** — the client has no `getOverride`; registering it would break the family's "no more than the contracts" rule.
- **The frozen oracle** `apps/gateway/src/tenant-journey/` — not edited.

## Implementation details

### 1. The seam and the adapter

Mirror the existing pattern: an injection token `PROVIDER_JOURNEY_BACKEND`, a `ProviderJourneyBackend` interface (the ten RPCs in TS terms), a gRPC adapter that dials Core's `csprng.provider.v1`, and a stub implementation for the test harness. The controller depends on the interface, never the adapter.

### 2. The envelope

Every handler wraps its result or failure in the gateway's `{code, message, request_id?}` envelope. A downstream failure is mapped through the §3 table; **a downstream body is never relayed**.

### 3. The status mapping (fixed)

| Core gRPC status | gateway HTTP | envelope `code` |
| --- | --- | --- |
| `UNAUTHENTICATED` | 401 | `invalid_or_expired` |
| `PERMISSION_DENIED` | 403 | `permission_denied` |
| `INVALID_ARGUMENT` | 400 | `invalid_argument` |
| `NOT_FOUND` | 404 | `not_found` |
| `ALREADY_EXISTS` / `ABORTED` | 409 | `already_exists` / `conflict` |
| `FAILED_PRECONDITION` | 422 | `unprocessable` |
| `UNAVAILABLE` / `DEADLINE_EXCEEDED` | 503 | `upstream_unavailable` |
| anything else | 502 | `upstream_error` |
| **no backend wired** | 503 | `upstream_unavailable` |

**A missing backend is 503, never a fabricated entity** (the `tenant-journey.service.ts:119-128` precedent). The four codes `isBackendAbsent` recognises (`upstream_unavailable`, `gateway_unreachable`, `upstream_error`, status 502/503) are exactly the ones this mapping produces, so the client's existing "backend absent" signal keeps working without a client change.

### 4. CORS

Change `main.ts:54` to `'GET,HEAD,POST,PUT,PATCH,DELETE,OPTIONS'`. This is the gateway's policy catching up with its own route set — the family's browser traffic goes through the same-origin web proxy (293c), so CORS is not the unblocking mechanism.

### 5. Tests

- `TestControllerServesTheTenWave1Routes` — each route exists with its method.
- `TestEnvelopeNeverRelaysDownstreamBody` — a downstream body with an internal field is not surfaced verbatim.
- `TestStatusMapping` — each gRPC status maps to the table's HTTP status and code.
- `TestMissingBackendIs503`.
- `TestMetadataPropagation` — bearer, `x-request-id` (resolved if absent), and the four companion keys reach the adapter.

## Prerequisites

- **No live infrastructure.** Every bar is a scoped jest run, `tsc --noEmit`, or a grep.
- **The gateway's TS stubs are generated, not committed** (`apps/gateway/.gitignore:3` — `src/proto/`). Regenerate locally with `npx nx run gateway:proto-generate` (both plugins are local).
- **The STOP LINE** — if `buf`/`ts-proto` is missing, record the missing path and stop; never commit a generated gateway stub.

## Plan

1. Cut the module, the seam and the DTOs against 293b's proto.
2. Implement the controller and the service.
3. Wire the CORS method set and the module registration.
4. Run the scoped jest suite, `tsc --noEmit`, and the doc-integrity gate.
5. QA (testing + QA agents) and lead close-out.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-22 | **The module follows the injection-token + stub seam, not a direct gRPC client in the controller.** | Four existing surfaces already use it, and it is what makes the controller testable without Core. | A direct client in the controller (rejected: untestable without a live Core). |
| 2026-10-22 | **The envelope is normalized in the gateway's service layer; a downstream body is never relayed.** | The client parses a specific shape; a relayed body makes it read `undefined` and fall back to `'unexpected_error'` — a silently wrong code. | Emitting the envelope from Core (rejected: the Core surface is gRPC); letting the client parse both shapes (rejected: a second contract for no caller). |
| 2026-10-22 | **CORS adds PUT and DELETE, framed as policy consistency.** | The route set includes them; a gateway that serves a method it will not let a browser call is inconsistent. The family's own traffic uses the same-origin proxy, so this is not the unblocking mechanism. | Skipping CORS (rejected: serves methods no browser may call); widening to `*` (rejected: discards the allowlist). |

## Acceptance criteria

- [ ] **AC1 — the module exists and registers the ten wave-1 routes with the right methods.** Bar: `test -f apps/gateway/src/provider-journey/provider-journey.controller.ts` → exit 0; `grep -cE "@(Get|Post|Put|Patch|Delete)\('" apps/gateway/src/provider-journey/provider-journey.controller.ts` → output ≥ 10; `grep -c 'ProviderJourneyModule' apps/gateway/src/app.module.ts` → output ≥ 1.
- [ ] **AC2 — the envelope never relays a downstream body, and the status table is implemented.** Bar: `npx nx run gateway:test -- --testPathPatterns=provider-journey --silent` → exit 0 **with the tests present**; the run must include `TestEnvelopeNeverRelaysDownstreamBody` and `TestStatusMapping` (jest output names them), and the status test must cover all eight rows of the parent §5 table.
- [ ] **AC3 — a missing backend is 503, and metadata propagates.** Bar: the jest run includes `TestMissingBackendIs503` and `TestMetadataPropagation` (bearer, `x-request-id`, `x-app-slug`, `x-enroll-audience`, `x-invite-token`, `x-idempotency-key`), both green.
- [ ] **AC4 — CORS carries PUT and DELETE.** Bar: `grep -c "methods: 'GET,HEAD,POST,PUT,PATCH,DELETE,OPTIONS'" apps/gateway/src/main.ts` → exit 0, output = 1.
- [ ] **AC5 — no route outside the 16 client contracts is registered, and the per-override GET is absent.** Bar: `grep -c "availability/overrides/:" apps/gateway/src/provider-journey/provider-journey.controller.ts` → exit 1, output 0; the controller's route count is exactly 10.
- [ ] **AC6 — static analysis and the doc-integrity gate are green.** Bar: `npx nx run gateway:typecheck` (or the project's `tsc --noEmit` target) → exit 0; `node scripts/gate-doc-integrity.mjs` → exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

_(implementer pastes command outputs at close)_

## Risks / open questions

- **The module is a transport, not a policy surface** — it must not decide role, state, vertical or bookability.
- **293b's proto is the contract** — a proto change after this module lands is a coordinated change.
- **The two named open questions block wave 2 only** — the invitation, profile and evidence routes are deferred.

## Audit

_(QA + doc-integrity verdicts and the close evidence are recorded here at close)_
