<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293e — Gateway route for the deferred provider self-join evidence contract (child of TKT-293)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend
- **Status:** open
- **Parent:** [TKT-293](TKT-293-provider-journey-transport.md) (provider-journey transport)
- **Depends on:** [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) (the `SubmitEvidence` RPC this route calls); [TKT-293a](TKT-293a-gateway-provider-journey-transport.md) (the provider-journey module, seam, envelope, and status mapping this route extends)
- **Blocked on:** the storage/policy prerequisites of [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) — [TKT-103e](TKT-103e-verification-columns.md) (verification columns), [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md) (intake policy), [ADR-038](../adr/ADR-038-vertical-policy-subject.md) `accepted` (revision round 15, accepted by the user 2026-11-01 — `docs/adr/ADR-038-vertical-policy-subject.md:5` at HEAD; TKT-103d, TKT-103e, TKT-103f and TKT-103g are `done` and [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) is `done`; header-field correction per the 2026-11-07 superseding decision row below, superseding P31) — and the **promotion review-loop** ([TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md)). The route must not be registered before the RPC behind it can succeed: a route that accepts a bundle and drops it is the false success the parent forbids.
- **Blocks:** [TKT-293f](TKT-293f-web-submit-evidence-transport.md) (the web transport proxies this route); [TKT-293](TKT-293-provider-journey-transport.md) contract 16 close
- **Refs:** [TKT-050a](TKT-050a-solo-provider-self-join-intake.md) (the no-token intake semantics this route's contract carries); [TKT-115](TKT-115-dashboard-refresh-session.md) (the HttpOnly-cookie ruling the web proxy follows)
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer) (pending); backend-lead (API contract review) (pending); backend-testing (testing) (pending); backend-qa (QA) (pending); devops-qa (doc-integrity) (pending); backend-lead (closer) (pending)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

Serve the one deferred provider-journey contract this ticket owns — `POST /api/v1/providers/join/evidence` (parent [TKT-293](TKT-293-provider-journey-transport.md) surface-map contract 16) — from the gateway by extending the provider-journey module [TKT-293a](TKT-293a-gateway-provider-journey-transport.md) builds: one route in a **separate** controller (see §1 for the pinned mount — the existing controller's `@Controller('v1/provider')` cannot yield the plural contract path), one DTO pair, one service method through the landed generic `invoke` seam, one gRPC adapter call to [TKT-293d](TKT-293d-core-submit-evidence-rpc.md)'s `SubmitEvidence` RPC, through the family's envelope normalization and fail-closed status mapping — with **no bearer required** (the contract's auth is `none`, the no-token solo intake), no fabricated success, and no policy decision in the gateway.

## Background / context

- **The route does not exist, and the wave-1 module expressly excludes it.** [TKT-293a](TKT-293a-gateway-provider-journey-transport.md) Out of scope: "The six deferred contracts — invitations ×3, profile ×2, evidence ×1". This ticket is the evidence one's gateway half; it extends that module, it does not rebuild it.
- **The contract's auth is `none` — deliberately.** Parent surface map contract 16: auth **none**, consumed by `apps/web/src/app/provider/join/page.tsx`. This is the no-token solo intake [TKT-050a](TKT-050a-solo-provider-self-join-intake.md) owns: no invite token is the authority, and a no-token submission never attaches to any tenant scope. A gateway route that demanded a bearer here would change the contract's auth posture, not serve it.
- **The request shape has changed under the route.** The client today posts `{licenseNumber, certificationBody, expiryDate}` (camelCase) to `/providers/join/evidence` (`api.ts:398-406`); [TKT-103f](TKT-103f-requirement-driven-intake-form.md) records that shape as wrong and fixes the submit body as `{evidence: Record<string,string>}` keyed by requirement key, with **no vertical or industry key ever sent**. This ticket's DTO pins the 103d/103f shape; the shipped client triple is not accepted.
- **The envelope and status mapping already exist and are not re-decided.** The gateway emits `{code, message, request_id?}`; the parent §5 table maps Core gRPC statuses to HTTP statuses and envelope codes (`UNAUTHENTICATED`→401 `invalid_or_expired`, `INVALID_ARGUMENT`→400 `invalid_argument`, `NOT_FOUND`→404 `not_found`, `FAILED_PRECONDITION`→422 `unprocessable`, `UNAVAILABLE`/`DEADLINE_EXCEEDED`→503 `upstream_unavailable`, else→502 `upstream_error`; **no backend wired → 503, never a fabricated entity**). The four codes the client's `isBackendAbsent` recognises are exactly the ones this mapping produces.
- **The gateway's TS stubs are generated, not committed** (`apps/gateway/.gitignore` — `src/proto/`). Regenerate locally with `npx nx run gateway:proto-generate` after [TKT-293d](TKT-293d-core-submit-evidence-rpc.md)'s proto lands.

## Scope

### In scope

- One route in the provider-journey module, in a new separate controller `apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` with `@Controller('v1')` + `@Post('providers/join/evidence')`, yielding `POST /api/v1/providers/join/evidence` under the global `api` prefix (`apps/gateway/src/main.ts:22` `globalPrefix = 'api'`, `setGlobalPrefix` at `main.ts:25`) → `SubmitEvidence`. Note the **plural** `providers` — it is the client's contract path, not a typo to normalize to `/provider/…`. The existing `ProviderJourneyController` (`@Controller('v1/provider')`, `provider-journey.controller.ts:39`) is NOT extended for this route: a `@Post('providers/join/evidence')` there would serve `/api/v1/provider/providers/join/evidence`, which is not the contract path. The new controller is registered in `provider-journey.module.ts` alongside the existing one.
- The request DTO (snake_case interface, per the landed `dto.ts` rule "Wire shapes are snake_case REST"): `SubmitEvidenceRequest { evidence: Record<string, string> }` and nothing else. No `vertical`, no `industry`, no `provider_id`, no license/certification/expiry triple field.
- The response (snake_case REST, per `dto.ts`): `SubmitEvidenceResponse { membership_id: string }`, through the family's `{code, message, request_id?}` envelope on failure. The gateway adapter converts the generated proto field `membershipId` → REST `membership_id`; [TKT-293f](TKT-293f-web-submit-evidence-transport.md) must conform by converting `membership_id` → its client-facing `membershipId` (mirror note only — 293f is not edited by this ticket).
- **Auth: none.** The route does not require `Authorization`, does not verify a token, and does not reject a caller for lacking one. It forwards `x-request-id` (resolved if absent, `requestIdHeader?.trim() || randomUUID()`, per the existing controllers) as gRPC metadata `x-request-id`.
- One service method `submitEvidence` calling the landed generic seam `invoke<T>(method, payload, ctx)` with `invoke('SubmitEvidence', ...)` (293a's token, `provider-journey.service.ts` `ProviderJourneyBackend`) + the `case 'SubmitEvidence'` in `backends.ts` (`ProviderJourneyGrpcBackend.invoke`) + a stub for the test harness. The controller depends on the service, never the adapter.
- The parent §5 status mapping applied to this route's failures, including missing-backend → 503.
- Tests: `npx nx run gateway:test -- --testPathPatterns=provider-journey` (the suite 293a owns, extended by this ticket's cases).

### Out of scope / non-goals

- **The Core RPC and the verification-state write** — [TKT-293d](TKT-293d-core-submit-evidence-rpc.md).
- **The web transport** — [TKT-293f](TKT-293f-web-submit-evidence-transport.md). The client rewrite, the case conversion, and the proxy are not this ticket's.
- **The other five deferred contracts** — invitations ×3 (ceremony ruling + `x-app-slug`), profile ×2 (no durable store). This ticket registers no invitation or profile route.
- **Any policy decision** — which keys are required, whether the bundle satisfies them, whether the provider is released, which vertical applies. [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md) own those; the DTO carries keys, the Core seam validates them.
- **Rate limiting / abuse control** — the anonymous surface's limiter is the intake seam's (050a reuses the landed rate-limit + audit ports); this ticket does not add a second limiter, and does not invent one in the gateway.
- **The CORS method set** — `POST` is already in `main.ts`'s method list (293a widens to PUT/DELETE for the wave-1 set); no CORS change here.
- **The frozen oracle** `apps/gateway/src/tenant-journey/` — not edited.

### Boundary rule for every interface this ticket consumes

| Interface | This ticket's half | The owning ticket's half |
| --- | --- | --- |
| The provider-journey module + seam + envelope + status mapping ([TKT-293a](TKT-293a-gateway-provider-journey-transport.md)) | drives **only** the evidence route/method/DTO; the ten wave-1 routes and the module skeleton stay 293a's | 293a owns the module, the `PROVIDER_JOURNEY_BACKEND` seam, the envelope, the status table, and CORS |
| The `SubmitEvidence` RPC ([TKT-293d](TKT-293d-core-submit-evidence-rpc.md)) | **calls** it through the seam; maps its statuses through the parent §5 table | 293d owns the proto, the handler, the state transition, and the persistence write-through |
| The intake contract `{evidence}` → `{membership_id}` (parent surface map contract 16; 103d §2 / 103f) | pins the DTO to the 103d/103f `{evidence}` shape; serves snake_case `{membership_id}` (adapter converts proto `membershipId` → `membership_id`); 293f converts to client-facing `membershipId` | 103d owns the contract; 103f owns the typed key vocabulary; the response-shape discrepancy ([TKT-293d](TKT-293d-core-submit-evidence-rpc.md) §Risks) is the 103d owner's to reconcile |
| The no-token intake semantics ([TKT-050a](TKT-050a-solo-provider-self-join-intake.md)) | **carries** them (no bearer, no token, attaches nowhere) without re-deciding them | 050a owns the intake; this route changes no auth posture |
| The client's `submitEvidence` call ([TKT-293f](TKT-293f-web-submit-evidence-transport.md)) | serves the route it calls; the client rewrite (case conversion, proxy) is not this ticket's | 293f owns the client and the same-origin proxy |

## Implementation details

### 1. The route

In a **new separate controller** `apps/gateway/src/provider-journey/provider-join-evidence.controller.ts`, registered in `provider-journey.module.ts` alongside 293a's controller (the module 293a lands; this ticket extends it, it does not rebuild it — the two never share a close bar). The mount is pinned, not discretionary:

```ts
@Controller('v1')
export class ProviderJoinEvidenceController {
  @Post('providers/join/evidence')
  submitEvidence(@Body() dto: SubmitEvidenceRequest, @Headers() headers: Record<string, string>) { ... }
}
```

Why a separate controller: the existing controller is `@Controller('v1/provider')` (`provider-journey.controller.ts:39`) under the global `api` prefix (`apps/gateway/src/main.ts:22` `globalPrefix = 'api'`, `setGlobalPrefix` at `main.ts:25`), so any route added there is served under `/api/v1/provider/…`. Adding `@Post('providers/join/evidence')` there would yield `/api/v1/provider/providers/join/evidence` — not the contract `/api/v1/providers/join/evidence`. The separate `@Controller('v1')` + `@Post('providers/join/evidence')` yields exactly the contract path. The implementer invents no mount.

- **No auth guard.** No bearer extraction, no token verification, no `401` for a missing `Authorization` header. The `Authorization` header, if present, is not consulted and not forwarded as authority.
- `x-request-id`: `headers['x-request-id']?.trim() || randomUUID()`, forwarded as gRPC metadata `x-request-id` (the existing controllers' rule).
- Return the service's `{ membership_id }` on success; on failure, the §4 mapping's envelope. **Never a fabricated `membership_id`** — a missing backend is 503 `upstream_unavailable`, per the `tenant-journey.service.ts:119-128` precedent (the same rule `provider-journey.service.ts` `forward` already applies).

### 2. The DTO

```ts
export interface SubmitEvidenceRequest {
  evidence: Record<string, string>;
}

export interface SubmitEvidenceResponse {
  membership_id: string;
}
```

Both are **interfaces in `dto.ts`**, not a Nest `class` — the landed DTOs are snake_case interfaces per `dto.ts` ("Wire shapes are snake_case REST matching the web transport and the Core proto"), and this pair follows that style. The response is `{membership_id}` in snake_case REST; the gateway adapter converts the generated proto field `membershipId` → `membership_id` (see §3), and [TKT-293f](TKT-293f-web-submit-evidence-transport.md) must conform by converting `membership_id` → its client-facing `membershipId` (mirror note only — 293f is not edited here).

- Only `evidence`. Extra keys in the body are **not** forwarded as fields — the adapter passes exactly the `evidence` map to the RPC. (Whether extra keys are rejected at the DTO layer or ignored is fixed here: **ignored** — the requirement-list validation that rejects unknown *evidence* keys is Core's, per [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) §4 `INVALID_ARGUMENT`; the body-level extra keys are transport noise, not policy.)
- The map's keys are requirement keys; the gateway never inspects, renames, or validates them.

### 3. The seam and the adapter (single pinned path — no typed per-RPC seam method)

The landed seam is generic and stays generic: `ProviderJourneyBackend.invoke<T>(method: string, payload: unknown, ctx: ProviderJourneyCallContext): Promise<T>` (`provider-journey.service.ts`), dispatched by `ProviderJourneyGrpcBackend.invoke`'s `switch (method)` in `backends.ts`. This ticket adds exactly one path through it:

- **Service** (`provider-journey.service.ts`): `submitEvidence(body: SubmitEvidenceRequest, ctx: ProviderJourneyCallContext): Promise<SubmitEvidenceResponse>` → `this.forward('SubmitEvidence', body, ctx)`. The payload is the `SubmitEvidenceRequest` object as-is (`{ evidence }`); the ctx is the standard `ProviderJourneyCallContext` with `bearerToken: undefined` (no bearer on this route — `metadataForProviderJourney` in `backends.ts` then sets `x-request-id` and omits `authorization` entirely, never an empty header).
- **Adapter** (`backends.ts`): add `case 'SubmitEvidence': return this.submitEvidence(payload, ctx) as Promise<T>;` to `invoke`'s switch, a private `submitEvidence(payload, ctx)` that builds the proto request `{ evidence: (payload as SubmitEvidenceRequest).evidence }` (`SubmitEvidenceRequest.evidence` is `map<string, string>`, `proto/csprng/provider/v1/provider.proto:240-245`) and calls the generated `this.journey.submitEvidence(request, metadata)` (`SubmitEvidence` RPC, `provider.proto:101`, on `csprng.provider.v1`) inside the existing `this.call('SubmitEvidence', ctx, ...)` wrapper (5s per-call deadline, `metadataForProviderJourney` metadata, coded-error translation). It returns `{ membership_id: response.membershipId }` — the adapter is the side that converts the generated proto camelCase field to the snake_case REST shape, mirroring `toRestBlock`/`toRestSettings`. Add `'SubmitEvidence'` to `providerJourneyMethodNames()` in `backends.ts`.
- **Test stub**: the spec's fake backend implements only the generic `invoke` (the 293a harness pattern in `provider-journey.service.spec.ts`); it returns a fixed `{ membership_id }` or throws a `ProviderJourneyBackendError` per case. No typed `submitEvidence` method is added to the seam interface — that would invent a second seam shape beside the landed generic one.

### 4. The status mapping (fixed, parent §5)

This route reuses 293a's `mapError` (`provider-journey.service.ts`) **unchanged** — no new mapping, no route-local table. The rows below are that table as it applies to this route:

| Core gRPC status | gateway HTTP | envelope `code` |
| --- | --- | --- |
| `OK` | 200 | — (`{membership_id}` body) |
| `UNAUTHENTICATED` | 401 | `invalid_or_expired` |
| `PERMISSION_DENIED` | 403 | `permission_denied` |
| `INVALID_ARGUMENT` | 400 | `invalid_argument` |
| `NOT_FOUND` | 404 | `not_found` |
| `FAILED_PRECONDITION` | 422 | `unprocessable` |
| `UNAVAILABLE` / `DEADLINE_EXCEEDED` | 503 | `upstream_unavailable` |
| anything else | 502 | `upstream_error` |
| **no backend wired** | 503 | `upstream_unavailable` |

`UNAUTHENTICATED`→401 `invalid_or_expired` is the landed `mapError` row (verified in `provider-journey.service.ts` `mapError` and in `provider-journey.service.spec.ts` `TestStatusMapping`); the cut-time note that this route's `UNAUTHENTICATED` defaults to 502 is superseded by the 2026-11-07 decision row below. The route still requires no bearer and invents no auth response of its own — the 401 row exists only because Core could return `UNAUTHENTICATED` downstream and `mapError` already answers it.

### 5. Tests

- `TestEvidenceRouteExistsWithPostMethod` — `POST providers/join/evidence` is registered; no other method on that path.
- `TestEvidenceDtoForwardsOnlyTheEvidenceMap` — a body with extra top-level keys reaches the seam as exactly `{ evidence }`.
- `TestEvidenceRouteRequiresNoBearer` — a request with no `Authorization` header reaches the seam (not 401).
- `TestEvidenceEnvelopeNeverRelaysDownstreamBody` — a downstream error body with internal fields is not surfaced verbatim.
- `TestEvidenceStatusMapping` — each §4 row maps to its HTTP status and code.
- `TestEvidenceMissingBackendIs503` — no backend ⇒ 503 `upstream_unavailable`, never a fabricated `membership_id`.
- `TestEvidenceRequestIdPropagates` — a supplied `x-request-id` reaches the adapter; an absent one is resolved (non-empty).

## Prerequisites

- **No live infrastructure.** Every bar is a scoped jest run, `tsc --noEmit`, or a grep. The stub harness stands in for Core; no Core process is dialed by any bar.
- **The gateway's TS stubs are generated, not committed.** Regenerate locally with `npx nx run gateway:proto-generate` (both plugins are local) after [TKT-293d](TKT-293d-core-submit-evidence-rpc.md)'s proto lands.
- **The STOP LINE** — if `buf`/`ts-proto` is missing, record the missing path and stop; never commit a generated gateway stub, never hand-write one.

## Plan

1. Add the route, DTO, seam method, and adapter call against [TKT-293d](TKT-293d-core-submit-evidence-rpc.md)'s `SubmitEvidence` RPC (regenerate the TS stubs locally).
2. Wire the §4 status mapping and the no-bearer posture; confirm no auth guard on the route.
3. Add the §5 tests to the provider-journey suite.
4. Run the scoped jest suite `npx nx run gateway:test -- --testPathPatterns=provider-journey --verbose`, `npx tsc --noEmit -p apps/gateway/tsconfig.app.json`, and the doc-integrity gate.
5. QA gate (owner: backend-testing + backend-qa + backend-lead): run the TS instruments — the scoped suite with coverage (`npx nx run gateway:test -- --testPathPatterns=provider-journey --coverage`), `npx tsc --noEmit -p apps/gateway/tsconfig.app.json`, `npx eslint apps/gateway/src/provider-journey`, and `node scripts/gate-doc-integrity.mjs` — and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-05 | Cut as `TKT-318`, a draft child of `TKT-293`, at **P3**, mirroring 293a's gateway-layer slice for the single deferred evidence contract. Ticket number 318 verified as the next free sequential number (`node scripts/gate-ticket-uniqueness.mjs` → PASS before creating; max existing numeric ID 316 in the tree). | The parent names contract 16's route and defers its server side; 293a expressly excludes the evidence route, so the deferred contract needs its own gateway slice exactly as the wave-1 contracts have. P3 matches [TKT-317](TKT-317-core-submit-evidence-rpc.md): enabling work on a decided-but-blocked contract, not a live wrong answer on this slice's surface. | **293e lettered child** (rejected: the cut instruction requires the next free sequential numbers, verified against the uniqueness gate); **P1** (rejected: the route is absent and policy-blocked, not returning a wrong answer to a live caller on this layer); **folding into 293a** (rejected: 293a's scope expressly excludes evidence, and one ticket = one lane, one close bar). |
| 2026-11-05 | The route carries **no bearer and no auth guard**; the DTO pins `{evidence}` and forwards exactly that map; extra top-level body keys are ignored at the DTO layer. | The contract's auth is `none` by the parent surface map — that is the no-token solo intake [TKT-050a](TKT-050a-solo-provider-self-join-intake.md) owns, and adding a guard would change the contract's auth posture rather than serve it. `{evidence}` is the 103d/103f shape; the shipped client triple is recorded as wrong by 103f. Ignoring extra body keys keeps the gateway out of policy: unknown *evidence* keys are Core's `INVALID_ARGUMENT`, and body-level noise is not a policy event. | **Requiring a bearer** (rejected: changes the contract's `none` auth to authenticated, breaking the no-token intake); **accepting the client triple** (rejected: 103f records it as the wrong shape); **rejecting extra body keys with 400** (rejected: it makes the gateway a policy surface for a validation Core owns, and 400 on noise would break the client's forward-compatible body); **accepting a vertical/industry field** (rejected: ADR-038 D1/D3 — the applicant names no vertical). |
| 2026-11-05 | The route is **blocked on [TKT-317](TKT-317-core-submit-evidence-rpc.md) landing**, not merely on its proto: it is not registered until the RPC behind it can succeed. | The family's rule is symmetric — a route the family registers has a server behind it. Registering the route while Core cannot persist `evidence_submitted` (103e unlanded) or cannot validate the bundle (103d unlanded) would ship exactly the false success (accept, drop, answer `membershipId`) the parent §9 forbids. The block is therefore on the RPC's *success*, not on its existence. | **Registering the route against a stub RPC** (rejected: a route that accepts and drops is a lie in the response); **serving a shape-only handler** (rejected: parent §9's own rejected alternative, unchanged). |
| 2026-11-05 | Renumbered TKT-318 to TKT-293e, a lettered child of TKT-293 (supersedes the numbering rationale in the cut row above, left intact as append-only history) | Lettered children share the parent numeric ID per AGENTS.md, following the TKT-293a / 293b / 293c pattern; a sequential top-level number would orphan this gateway slice from its parent | Keeping TKT-318 (rejected: a top-level number misstates the family and orphans the slice from TKT-293) |
| 2026-11-05 | **Superseding row (P18/B4): ADR-038 has been accepted since 2026-11-01 (Status accepted at docs/adr/ADR-038-vertical-policy-subject.md line 5); implementation remains gated on TKT-103d, TKT-103e and TKT-103f on their own terms. This row corrects the Blocked on line above, which itself stays byte-identical as history and is not edited.** | ADR-038 acceptance clears the ADR gate but does not land the six verification columns (103e) or the intake policy (103d/103f), so this gateway route remains gated on the RPC succeeding and on those policy tickets; the cut-time Blocked on line citing ADR-038 as draft is superseded by this dated row rather than edited, per the append-only decision-log rule. | Editing the Blocked on line in place (rejected: append-only history — a superseding row names what it replaces); treating ADR-038 acceptance as unblocking implementation outright (rejected: 103d/103e/103f gate implementation on their own terms). |
| 2026-11-06 | **Settled P30 (header-field correction, not a decision-log rewrite): the `Blocked on` line (line 11) now records ADR-038 as `accepted` (2026-11-01), superseding the cut-time `draft` parenthetical. The P18 superseding decision row above stays byte-identical as history. Verified by execution 2026-11-06: `grep -n 'accepted.*2026-11-01' docs/tickets/TKT-293e-gateway-submit-evidence-route.md` (post-edit); the ADR-038 acceptance date is the pre-settled P30 ruling, not re-litigated here.** | The P18 row corrected the decision log but left the header at the cut-time `draft` state, so a reader of the ticket's first screen still saw a stale gate; the header-field correction aligns the live text with the settled ruling without rewriting history. Implementation remains gated on TKT-103d, TKT-103e and TKT-103f on their own terms. | Editing the P18 row in place (rejected: decision logs are append-only — the row stands as the repair record); leaving the header at `draft` (rejected: false of the settled acceptance and a lifecycle blocker); treating ADR-038 acceptance as unblocking implementation outright (rejected: 103d/103e/103f gate implementation on their own terms). |
| 2026-11-06 | **Settled P31 (header-field correction, not a decision-log rewrite): the `Blocked on` line (line 11) and the Risks BLOCKED line now record ADR-038 as `reviewed` (round 14, grade B) — NOT `accepted` — superseding the P18/P30 `accepted`-since-2026-11-01 claims. The P18 and P30 rows above stay byte-identical as history. Verified by execution 2026-11-06: `git show HEAD:docs/adr/ADR-038-vertical-policy-subject.md | sed -n '5p'` → `reviewed` (round 14, B); the accepted claim came from an uncommitted worktree diff that also returns the ADR to draft, and no agent may set `accepted` (user-owned). Implementation remains gated on the user's acceptance + TKT-103d/103e/103f on their own terms.** | The P30 row corrected the header to a false `accepted` state; the HEAD truth is `reviewed`, and a dependency on an unaccepted, user-owned ADR is a §2a hard stop — the header must not commission the next lane on a cleared gate. | Editing the P18/P30 rows in place (rejected: decision logs are append-only — the P31 row is the repair record); treating ADR-038 as `accepted` (rejected: false of HEAD at line 5); treating the worktree round-15 diff as acceptance (rejected: it returns the ADR to `draft`); weakening any AC bar (rejected: the close bar is satisfiable after the user's acceptance). |
| 2026-11-07 | **Superseding row (P32): ADR-038 is `accepted` (revision round 15, accepted by the user 2026-11-01). This row supersedes P31; the P18, P30 and P31 rows above stay byte-identical as history. Header-field corrections (not decision-log rewrites): the `Blocked on` line and the Risks BLOCKED line now record ADR-038 as `accepted` and name TKT-103d, TKT-103e, TKT-103f, TKT-103g and TKT-293d as `done` at HEAD, leaving the promotion review-loop as the remaining gate named there. Verified by execution 2026-11-07: `git show HEAD:docs/adr/ADR-038-vertical-policy-subject.md | sed -n '5p'` → `Status: accepted (revision round 15 — accepted by the user on 2026-11-01 ...)`, and each of TKT-103d/103e/103f/103g/293d headers reads `Status: done`.** | The P31 `reviewed` (round 14, B) claim was true of an earlier HEAD; the landed HEAD now carries the user's round-15 acceptance, so the header must not keep commissioning lanes on a stale gate. Acceptance clears the ADR gate; the 103-series and 293d tickets are independently `done`, so no remaining storage/policy predecessor blocks this route beyond the promotion loop. | Editing the P18/P30/P31 rows in place (rejected: decision logs are append-only — this row is the repair record); treating the earlier `reviewed` state as still live (rejected: false of HEAD line 5); re-opening the shipped 103-series/293d tickets as blockers (rejected: their headers read `done` at HEAD). |
| 2026-11-07 | **DTO style and response case pinned: `SubmitEvidenceRequest`/`SubmitEvidenceResponse` are snake_case interfaces in `dto.ts` (`{evidence}` / `{membership_id}`), not a Nest class and not camelCase; the gateway adapter converts the generated proto field `membershipId` → REST `membership_id`, and TKT-293f must conform by converting `membership_id` → its client-facing `membershipId` (mirror note only, 293f not edited). Supersedes the cut-time `SubmitEvidenceDto` class and the `{membershipId}` REST response shape in §2/Scope.** | The landed DTOs are snake_case interfaces per `dto.ts` ("Wire shapes are snake_case REST matching the web transport and the Core proto"), and the proto response is `membership_id` (`provider.proto:247-250`, comment: parent contract 16 `{membershipId}` in proto snake_case). A camelCase REST response would be the one DTO in the module breaking the landed style and would leave the conversion side unowned; pinning the adapter as the converter mirrors the landed `toRestBlock`/`toRestSettings` conversions, and naming 293f's conformance makes the hand-off explicit without editing that ticket. | **A Nest `class` DTO** (rejected: no landed DTO in the module is a class; validation happens in Core); **camelCase `{membershipId}` REST response** (rejected: breaks the snake_case REST rule and drifts from the proto); **converting in the web layer only** (rejected: the gateway adapter already owns proto→REST conversion for every other response, so the seam must convert here too); **editing 293f in this pass** (rejected: not this ticket's file — mirror note only). |
| 2026-11-07 | **Status table reconciled to the landed `mapError` unchanged: `UNAUTHENTICATED`→401 `invalid_or_expired` and `PERMISSION_DENIED`→403 `permission_denied` are rows of 293a's `mapError` (`provider-journey.service.ts`) and are now listed in §4; the cut-time note that this route's `UNAUTHENTICATED` defaults to 502 `upstream_error` is superseded. This route adds no mapping of its own.** | `mapError` is verified at HEAD: `case status.UNAUTHENTICATED` → 401 `invalid_or_expired`, and `provider-journey.service.spec.ts` `TestStatusMapping` asserts `[status.UNAUTHENTICATED, 401, 'invalid_or_expired']`. The cut-time 502 note described a route-local default the landed code never had; the route reuses 293a's service, so its table is the service's table. Listing the rows prevents the implementer from inventing a route-local auth response for a `none`-auth contract. | **Keeping the 502 default note** (rejected: false of the landed `mapError`); **writing a route-local status table** (rejected: two tables for one service would drift); **dropping the UNAUTHENTICATED row because the route takes no bearer** (rejected: Core can still return it downstream and `mapError` already answers it). |
| 2026-11-07 | **Promoted draft → open (promotion review loop pass 2, both lanes ACCEPT):** pass 1 HOLD (12 technical + 4 lifecycle findings, impl-detail grade C); fix landed as 27983c4d; pass 2 ACCEPT from both lanes (technical + lifecycle, impl-detail grade A−); this commit promotes draft → open and mirrors the index row. | The two-lane pass-2 ACCEPT at impl-detail grade A− (above the B− floor) is the gate for dispatch: the fix set discharged every pass-1 finding, and the remaining storage/policy predecessors (103d/103e/103f/103g, 293d, ADR-038) are `done`/`accepted`, leaving the promotion loop as the last named gate — now cleared, so the ticket is dispatchable by its implementer lane. | **Promoting on a single lane's ACCEPT** (rejected: the loop requires both lanes); **staying in draft after ACCEPT** (rejected: the verdict clears the ticket for dispatch); **editing any prior decision row** (rejected: logs are append-only — this row records the promotion, it does not rewrite the HOLD history). |

## Acceptance criteria

- [ ] **AC1 — the route exists with the POST method on the plural path, mounted to yield the contract path.** Bar: `test -f apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` → exit 0; `grep -cE "@Controller\('v1'\)" apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` → exit 0, output = 1; `grep -cE "@Post\('providers/join/evidence'\)" apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` → exit 0, output = 1.
- [ ] **AC2a — the request DTO is a snake_case interface carrying only the evidence map.** Bar: `grep -cE 'interface SubmitEvidenceRequest' apps/gateway/src/provider-journey/dto.ts` → exit 0, output = 1; `grep -cE 'evidence: Record<string, string>' apps/gateway/src/provider-journey/dto.ts` → exit 0, output ≥ 1; `grep -ciE 'licenseNumber|certificationBody|expiryDate' apps/gateway/src/provider-journey/dto.ts` → exit 1, output 0.
- [ ] **AC2b — the response DTO is a snake_case interface carrying membership_id.** Bar: `grep -cE 'interface SubmitEvidenceResponse' apps/gateway/src/provider-journey/dto.ts` → exit 0, output = 1; `grep -cE 'membership_id: string' apps/gateway/src/provider-journey/dto.ts` → exit 0, output = 1.
- [ ] **AC3 — the route requires no bearer.** Bar: `grep -c "TestEvidenceRouteRequiresNoBearer" apps/gateway/src/provider-journey/provider-journey.service.spec.ts` → exit 0, output ≥ 1; `npx nx run gateway:test -- --testPathPatterns=provider-journey --verbose` → exit 0 and the verbose output names `TestEvidenceRouteRequiresNoBearer`; the run's exit code is the bar's exit code.
- [ ] **AC4 — the service method and adapter call exist on the landed files.** Bar: `grep -cE 'SubmitEvidence' apps/gateway/src/provider-journey/provider-journey.service.ts` → exit 0, output ≥ 1; `grep -cE "case 'SubmitEvidence'" apps/gateway/src/provider-journey/backends.ts` → exit 0, output = 1; `grep -cE 'submitEvidence' apps/gateway/src/provider-journey/backends.ts` → exit 0, output ≥ 2 (the switch case's callee and the private adapter method).
- [ ] **AC5 — the envelope never relays and the status table is implemented.** Bar: `grep -c "TestEvidenceEnvelopeNeverRelaysDownstreamBody" apps/gateway/src/provider-journey/provider-journey.service.spec.ts` → exit 0, output ≥ 1; `grep -c "TestEvidenceStatusMapping" apps/gateway/src/provider-journey/provider-journey.service.spec.ts` → exit 0, output ≥ 1; `grep -c "TestEvidenceMissingBackendIs503" apps/gateway/src/provider-journey/provider-journey.service.spec.ts` → exit 0, output ≥ 1; the same `--verbose` jest run as AC3 → exit 0 and names all three tests.
- [ ] **AC6 — total registered route decorators = 10 (293a) + 1 (this ticket).** Bar: `grep -cE "@(Get|Post|Put|Patch|Delete)\('" apps/gateway/src/provider-journey/provider-journey.controller.ts apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` → exit 0, output = 11 (10 in the existing controller, 1 in the new one); `grep -cE "@(Get|Post|Put|Patch|Delete)\('(invitations|provider/profile)'" apps/gateway/src/provider-journey/provider-journey.controller.ts apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` → exit 1, output 0.
- [ ] **AC7 — static analysis and the doc-integrity gate are green.** Bar: `npx tsc --noEmit -p apps/gateway/tsconfig.app.json` → exit 0; `node scripts/gate-doc-integrity.mjs` → exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

_(implementer pastes command outputs at close; the cut-time RED state — `apps/gateway/src/provider-journey/` absent and no `providers/join/evidence` route anywhere in the gateway — is recorded in the parent's measured evidence and re-verified at dispatch)_

| AC | Command (run from repo root; QA pastes output) |
| --- | --- |
| AC1 | `test -f apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` and `grep -cE "@Controller\('v1'\)" apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` and `grep -cE "@Post\('providers/join/evidence'\)" apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` |
| AC2a | `grep -cE 'interface SubmitEvidenceRequest' apps/gateway/src/provider-journey/dto.ts` and `grep -cE 'evidence: Record<string, string>' apps/gateway/src/provider-journey/dto.ts` and `grep -ciE 'licenseNumber|certificationBody|expiryDate' apps/gateway/src/provider-journey/dto.ts` (exit 1, output 0) |
| AC2b | `grep -cE 'interface SubmitEvidenceResponse' apps/gateway/src/provider-journey/dto.ts` and `grep -cE 'membership_id: string' apps/gateway/src/provider-journey/dto.ts` |
| AC3/AC5 | `grep -c "TestEvidenceRouteRequiresNoBearer" apps/gateway/src/provider-journey/provider-journey.service.spec.ts`; `grep -c "TestEvidenceEnvelopeNeverRelaysDownstreamBody" apps/gateway/src/provider-journey/provider-journey.service.spec.ts`; `grep -c "TestEvidenceStatusMapping" apps/gateway/src/provider-journey/provider-journey.service.spec.ts`; `grep -c "TestEvidenceMissingBackendIs503" apps/gateway/src/provider-journey/provider-journey.service.spec.ts`; `npx nx run gateway:test -- --testPathPatterns=provider-journey --verbose` (exit 0, verbose output names all four) |
| AC4 | `grep -cE 'SubmitEvidence' apps/gateway/src/provider-journey/provider-journey.service.ts`; `grep -cE "case 'SubmitEvidence'" apps/gateway/src/provider-journey/backends.ts`; `grep -cE 'submitEvidence' apps/gateway/src/provider-journey/backends.ts` |
| AC6 | `grep -cE "@(Get|Post|Put|Patch|Delete)\('" apps/gateway/src/provider-journey/provider-journey.controller.ts apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` (output = 11) |
| AC7 | `npx tsc --noEmit -p apps/gateway/tsconfig.app.json`; `node scripts/gate-doc-integrity.mjs` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

_(QA + doc-integrity verdicts and the close evidence are recorded here at close)_

| Date | Owner/Verdict | Evidence |
| --- | --- | --- |
| 2026-11-07 | doc lane (promotion) | Promotion review-loop pass 2 returned ACCEPT from both lanes (technical + lifecycle, impl-detail grade A−). Pass 1 HOLD (12 technical + 4 lifecycle findings, impl-detail grade C) was fixed by 27983c4deddb7a00e49c2ef6fb2cf7e2a4281742. Status promoted draft → open in this commit; full promotion commit SHA recorded in git log. Gates verified pre-commit: `node scripts/gate-ticket-uniqueness.mjs` exit 0; `node scripts/gate-doc-integrity.mjs` exit 0. |

## Files touched (TKT-293e)

| File | Change the implementation will make |
| ---- | ----------------------------------- |
| `apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` | New separate controller `@Controller('v1')` + `@Post('providers/join/evidence')` (no auth guard, `x-request-id` resolution, envelope + §4 mapping) |
| `apps/gateway/src/provider-journey/provider-journey.module.ts` | Register `ProviderJoinEvidenceController` alongside `ProviderJourneyController` |
| `apps/gateway/src/provider-journey/dto.ts` | Add `SubmitEvidenceRequest { evidence: Record<string, string> }` and `SubmitEvidenceResponse { membership_id: string }` (snake_case interfaces) |
| `apps/gateway/src/provider-journey/provider-journey.service.ts` | Add `submitEvidence(body, ctx)` → `forward('SubmitEvidence', body, ctx)` on the generic `invoke` seam |
| `apps/gateway/src/provider-journey/backends.ts` | Add `case 'SubmitEvidence'` + private `submitEvidence` adapter call to `SubmitEvidence` on `csprng.provider.v1` (`{membership_id: response.membershipId}`) and `'SubmitEvidence'` to `providerJourneyMethodNames()` |
| `apps/gateway/src/provider-journey/*.spec.ts` | Add the seven §5 tests: `TestEvidenceRouteExistsWithPostMethod`, `TestEvidenceDtoForwardsOnlyTheEvidenceMap`, `TestEvidenceRouteRequiresNoBearer`, `TestEvidenceEnvelopeNeverRelaysDownstreamBody`, `TestEvidenceStatusMapping`, `TestEvidenceMissingBackendIs503`, `TestEvidenceRequestIdPropagates` |

## Risks / open questions

- **BLOCKED on [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) landing** (the RPC must succeed, not merely exist), and transitively on [TKT-103e](TKT-103e-verification-columns.md), [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md) / [TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md), and [ADR-038](../adr/ADR-038-vertical-policy-subject.md) `accepted` (revision round 15, accepted by the user 2026-11-01; header-field correction per the 2026-11-07 superseding decision row below, superseding P31). [TKT-293d](TKT-293d-core-submit-evidence-rpc.md), [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md), [TKT-103e](TKT-103e-verification-columns.md), [TKT-103f](TKT-103f-requirement-driven-intake-form.md) and [TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md) are `done` at HEAD, so the remaining gate named here is the promotion review-loop only. Owner: those tickets + the user.
- **Anonymous-surface abuse control is not this ticket's.** The route is unauthenticated by contract; the landed rate-limit + audit ports are the intake seam's (050a). If the gateway needs its own limiter, that is a separate, named decision — not an improvisation in this diff.
- **The response-shape discrepancy is the 103d owner's to reconcile** ([TKT-293d](TKT-293d-core-submit-evidence-rpc.md) §Risks): `{membershipId}` (parent) vs `{vertical, requirements, missing, attached}` (103f's quote of 103d §2). This ticket serves the snake_case REST `{membership_id}` per the landed `dto.ts` rule (the gateway adapter converts proto `membershipId` → `membership_id`), and [TKT-293f](TKT-293f-web-submit-evidence-transport.md) must conform by converting `membership_id` → its client-facing `membershipId` (mirror note only — 293f is not edited here); this ticket must be updated in the same pass that reconciles the two shapes.
- **The route must not become a policy surface** — it carries keys and maps statuses. Any validation of *which* keys, in the gateway, is a boundary violation.
