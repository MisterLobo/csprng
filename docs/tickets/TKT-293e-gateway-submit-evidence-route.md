<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293e — Gateway route for the deferred provider self-join evidence contract (child of TKT-293)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend
- **Status:** draft
- **Parent:** [TKT-293](TKT-293-provider-journey-transport.md) (provider-journey transport)
- **Depends on:** [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) (the `SubmitEvidence` RPC this route calls); [TKT-293a](TKT-293a-gateway-provider-journey-transport.md) (the provider-journey module, seam, envelope, and status mapping this route extends)
- **Blocked on:** the storage/policy prerequisites of [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) — [TKT-103e](TKT-103e-verification-columns.md) (verification columns), [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md) (intake policy), [ADR-038](../adr/ADR-038-vertical-policy-subject.md) status as recorded in those tickets (`reviewed` (round 14, grade B) — NOT `accepted` since 2026-11-01; implementation remains gated on the user's acceptance + TKT-103d/103e/103f) — and the **promotion review-loop** ([TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md)). The route must not be registered before the RPC behind it can succeed: a route that accepts a bundle and drops it is the false success the parent forbids.
- **Blocks:** [TKT-293f](TKT-293f-web-submit-evidence-transport.md) (the web transport proxies this route); [TKT-293](TKT-293-provider-journey-transport.md) contract 16 close
- **Refs:** [TKT-050a](TKT-050a-solo-provider-self-join-intake.md) (the no-token intake semantics this route's contract carries); [TKT-115](TKT-115-dashboard-refresh-session.md) (the HttpOnly-cookie ruling the web proxy follows)
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer); backend-lead (API contract review); backend-testing (testing); backend-qa (QA); devops-qa (doc-integrity); backend-lead (closer)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

Serve the one deferred provider-journey contract this ticket owns — `POST /api/v1/providers/join/evidence` (parent [TKT-293](TKT-293-provider-journey-transport.md) surface-map contract 16) — from the gateway by extending the provider-journey module [TKT-293a](TKT-293a-gateway-provider-journey-transport.md) builds: one controller route, one DTO, one backend-seam method, one gRPC adapter call to [TKT-293d](TKT-293d-core-submit-evidence-rpc.md)'s `SubmitEvidence` RPC, through the family's envelope normalization and fail-closed status mapping — with **no bearer required** (the contract's auth is `none`, the no-token solo intake), no fabricated success, and no policy decision in the gateway.

## Background / context

- **The route does not exist, and the wave-1 module expressly excludes it.** [TKT-293a](TKT-293a-gateway-provider-journey-transport.md) Out of scope: "The six deferred contracts — invitations ×3, profile ×2, evidence ×1". This ticket is the evidence one's gateway half; it extends that module, it does not rebuild it.
- **The contract's auth is `none` — deliberately.** Parent surface map contract 16: auth **none**, consumed by `apps/web/src/app/provider/join/page.tsx`. This is the no-token solo intake [TKT-050a](TKT-050a-solo-provider-self-join-intake.md) owns: no invite token is the authority, and a no-token submission never attaches to any tenant scope. A gateway route that demanded a bearer here would change the contract's auth posture, not serve it.
- **The request shape has changed under the route.** The client today posts `{licenseNumber, certificationBody, expiryDate}` (camelCase) to `/providers/join/evidence` (`api.ts:398-406`); [TKT-103f](TKT-103f-requirement-driven-intake-form.md) records that shape as wrong and fixes the submit body as `{evidence: Record<string,string>}` keyed by requirement key, with **no vertical or industry key ever sent**. This ticket's DTO pins the 103d/103f shape; the shipped client triple is not accepted.
- **The envelope and status mapping already exist and are not re-decided.** The gateway emits `{code, message, request_id?}`; the parent §5 table maps Core gRPC statuses to HTTP statuses and envelope codes (`UNAUTHENTICATED`→401 `invalid_or_expired`, `INVALID_ARGUMENT`→400 `invalid_argument`, `NOT_FOUND`→404 `not_found`, `FAILED_PRECONDITION`→422 `unprocessable`, `UNAVAILABLE`/`DEADLINE_EXCEEDED`→503 `upstream_unavailable`, else→502 `upstream_error`; **no backend wired → 503, never a fabricated entity**). The four codes the client's `isBackendAbsent` recognises are exactly the ones this mapping produces.
- **The gateway's TS stubs are generated, not committed** (`apps/gateway/.gitignore` — `src/proto/`). Regenerate locally with `npx nx run gateway:proto-generate` after [TKT-293d](TKT-293d-core-submit-evidence-rpc.md)'s proto lands.

## Scope

### In scope

- One route in the provider-journey module: `POST /api/v1/providers/join/evidence` → `SubmitEvidence`. Note the **plural** `providers` — it is the client's contract path, not a typo to normalize to `/provider/…`.
- The request DTO: `{ evidence: Record<string, string> }` and nothing else. No `vertical`, no `industry`, no `provider_id`, no license/certification/expiry triple field.
- The response: `{ membershipId: string }` (parent contract 16), through the family's `{code, message, request_id?}` envelope on failure.
- **Auth: none.** The route does not require `Authorization`, does not verify a token, and does not reject a caller for lacking one. It forwards `x-request-id` (resolved if absent, `requestIdHeader?.trim() || randomUUID()`, per the existing controllers) as gRPC metadata `x-request-id`.
- One method on the `PROVIDER_JOURNEY_BACKEND` seam (293a's token) + its gRPC adapter implementation + a stub for the test harness. The controller depends on the interface, never the adapter.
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
| The intake contract `{evidence}` → `{membershipId}` (parent surface map; 103d §2 / 103f) | pins the DTO to the 103d/103f `{evidence}` shape; serves the parent's `{membershipId}` response | 103d owns the contract; 103f owns the typed key vocabulary; the response-shape discrepancy ([TKT-293d](TKT-293d-core-submit-evidence-rpc.md) §Risks) is the 103d owner's to reconcile |
| The no-token intake semantics ([TKT-050a](TKT-050a-solo-provider-self-join-intake.md)) | **carries** them (no bearer, no token, attaches nowhere) without re-deciding them | 050a owns the intake; this route changes no auth posture |
| The client's `submitEvidence` call ([TKT-293f](TKT-293f-web-submit-evidence-transport.md)) | serves the route it calls; the client rewrite (case conversion, proxy) is not this ticket's | 293f owns the client and the same-origin proxy |

## Implementation details

### 1. The route

In `apps/gateway/src/provider-journey/provider-journey.controller.ts` (the file 293a creates; if it does not yet exist this ticket creates the module and the route, and 293a's ten routes are implemented in their own ticket — the two never share a close bar):

```ts
@Post('providers/join/evidence')
submitEvidence(@Body() dto: SubmitEvidenceDto, @Headers() headers: Record<string, string>) { ... }
```

- **No auth guard.** No bearer extraction, no token verification, no `401` for a missing `Authorization` header. The `Authorization` header, if present, is not consulted and not forwarded as authority.
- `x-request-id`: `headers['x-request-id']?.trim() || randomUUID()`, forwarded as gRPC metadata `x-request-id` (the existing controllers' rule).
- Return the seam's `{ membershipId }` on success; on failure, the §3 mapping's envelope. **Never a fabricated `membershipId`** — a missing backend is 503 `upstream_unavailable`, per the `tenant-journey.service.ts:119-128` precedent.

### 2. The DTO

```ts
export class SubmitEvidenceDto {
  evidence!: Record<string, string>;
}
```

- Only `evidence`. Extra keys in the body are **not** forwarded as fields — the adapter passes exactly the `evidence` map to the RPC. (Whether extra keys are rejected at the DTO layer or ignored is fixed here: **ignored** — the requirement-list validation that rejects unknown *evidence* keys is Core's, per [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) §4 `INVALID_ARGUMENT`; the body-level extra keys are transport noise, not policy.)
- The map's keys are requirement keys; the gateway never inspects, renames, or validates them.

### 3. The seam and the adapter

- `ProviderJourneyBackend.submitEvidence(request: { evidence: Record<string,string> }, metadata): Promise<{ membershipId: string }>` — one method, added to 293a's seam interface.
- The gRPC adapter calls `SubmitEvidence` on `csprng.provider.v1` with `evidence` as the proto map field and the `x-request-id` metadata.
- The test stub returns a fixed `{ membershipId }` or throws a coded gRPC error per case (the 293a stub-injection harness pattern, `discovery.controller.spec.ts:118-144`).

### 4. The status mapping (fixed, parent §5)

| Core gRPC status | gateway HTTP | envelope `code` |
| --- | --- | --- |
| `OK` | 200 | — (`{membershipId}` body) |
| `INVALID_ARGUMENT` | 400 | `invalid_argument` |
| `NOT_FOUND` | 404 | `not_found` |
| `FAILED_PRECONDITION` | 422 | `unprocessable` |
| `UNAVAILABLE` / `DEADLINE_EXCEEDED` | 503 | `upstream_unavailable` |
| anything else | 502 | `upstream_error` |
| **no backend wired** | 503 | `upstream_unavailable` |

`UNAUTHENTICATED`/`PERMISSION_DENIED` have no row here because the route carries no authority to deny; if Core ever returned one, the default row (502 `upstream_error`) applies — the route must not invent an auth response for a contract whose auth is `none`.

### 5. Tests

- `TestEvidenceRouteExistsWithPostMethod` — `POST providers/join/evidence` is registered; no other method on that path.
- `TestEvidenceDtoForwardsOnlyTheEvidenceMap` — a body with extra top-level keys reaches the seam as exactly `{ evidence }`.
- `TestEvidenceRouteRequiresNoBearer` — a request with no `Authorization` header reaches the seam (not 401).
- `TestEvidenceEnvelopeNeverRelaysDownstreamBody` — a downstream error body with internal fields is not surfaced verbatim.
- `TestEvidenceStatusMapping` — each §4 row maps to its HTTP status and code.
- `TestEvidenceMissingBackendIs503` — no backend ⇒ 503 `upstream_unavailable`, never a fabricated `membershipId`.
- `TestEvidenceRequestIdPropagates` — a supplied `x-request-id` reaches the adapter; an absent one is resolved (non-empty).

## Prerequisites

- **No live infrastructure.** Every bar is a scoped jest run, `tsc --noEmit`, or a grep. The stub harness stands in for Core; no Core process is dialed by any bar.
- **The gateway's TS stubs are generated, not committed.** Regenerate locally with `npx nx run gateway:proto-generate` (both plugins are local) after [TKT-293d](TKT-293d-core-submit-evidence-rpc.md)'s proto lands.
- **The STOP LINE** — if `buf`/`ts-proto` is missing, record the missing path and stop; never commit a generated gateway stub, never hand-write one.

## Plan

1. Add the route, DTO, seam method, and adapter call against [TKT-293d](TKT-293d-core-submit-evidence-rpc.md)'s `SubmitEvidence` RPC (regenerate the TS stubs locally).
2. Wire the §4 status mapping and the no-bearer posture; confirm no auth guard on the route.
3. Add the §5 tests to the provider-journey suite.
4. Run the scoped jest suite `npx nx run gateway:test -- --testPathPatterns=provider-journey`, the typecheck target, and the doc-integrity gate.
5. QA gate (owner: backend-testing + backend-qa + backend-lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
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

## Acceptance criteria

- [ ] **AC1 — the route exists with the POST method on the plural path.** Bar: `test -f apps/gateway/src/provider-journey/provider-journey.controller.ts` → exit 0; `grep -cE "@Post\('providers/join/evidence'\)" apps/gateway/src/provider-journey/provider-journey.controller.ts` → exit 0, output = 1.
- [ ] **AC2 — the DTO carries only the evidence map.** Bar: `test -f apps/gateway/src/provider-journey/dto.ts && grep -cE 'evidence!?: Record<string, string>' apps/gateway/src/provider-journey/dto.ts` → exit 0, output ≥ 1; `grep -ciE 'licenseNumber|certificationBody|expiryDate|vertical|industry' apps/gateway/src/provider-journey/dto.ts` → exit 1, output 0.
- [ ] **AC3 — the route requires no bearer.** Bar: `npx nx run gateway:test -- --testPathPatterns=provider-journey --silent` → exit 0 **with `TestEvidenceRouteRequiresNoBearer` present and green** (jest output names it); the run's exit code is the bar's exit code.
- [ ] **AC4 — the seam method and adapter call exist.** Bar: `grep -cE 'submitEvidence' apps/gateway/src/provider-journey/provider-journey.backend.ts apps/gateway/src/provider-journey/provider-journey.grpc-backend.ts` → exit 0, output ≥ 2 (one per file: the seam interface and the adapter implementation).
- [ ] **AC5 — the envelope never relays and the status table is implemented.** Bar: the AC3 run includes `TestEvidenceEnvelopeNeverRelaysDownstreamBody`, `TestEvidenceStatusMapping`, and `TestEvidenceMissingBackendIs503`, all green; the status test covers every §4 row.
- [ ] **AC6 — no route outside the family's contract set is registered by this ticket.** Bar: `grep -cE "@(Get|Post|Put|Patch|Delete)\('(invitations|provider/profile)'" apps/gateway/src/provider-journey/provider-journey.controller.ts` → exit 1, output 0.
- [ ] **AC7 — static analysis and the doc-integrity gate are green.** Bar: `npx nx run gateway:typecheck` (or the project's `tsc --noEmit` target) → exit 0; `node scripts/gate-doc-integrity.mjs` → exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

_(implementer pastes command outputs at close; the cut-time RED state — `apps/gateway/src/provider-journey/` absent and no `providers/join/evidence` route anywhere in the gateway — is recorded in the parent's measured evidence and re-verified at dispatch)_

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

_(QA + doc-integrity verdicts and the close evidence are recorded here at close)_

## Files touched (TKT-293e)

| File | Change the implementation will make |
| ---- | ----------------------------------- |
| `apps/gateway/src/provider-journey/provider-journey.controller.ts` | Add `POST providers/join/evidence` (no auth guard, `x-request-id` resolution, envelope + §4 mapping) |
| `apps/gateway/src/provider-journey/dto.ts` | Add `SubmitEvidenceDto { evidence: Record<string, string> }` and the `{membershipId}` response shape |
| `apps/gateway/src/provider-journey/provider-journey.backend.ts` | Add `submitEvidence` to the `PROVIDER_JOURNEY_BACKEND` seam interface |
| `apps/gateway/src/provider-journey/provider-journey.grpc-backend.ts` | Implement the adapter call to `SubmitEvidence` on `csprng.provider.v1` |
| `apps/gateway/src/provider-journey/*.spec.ts` | Add the seven §5 tests: `TestEvidenceRouteExistsWithPostMethod`, `TestEvidenceDtoForwardsOnlyTheEvidenceMap`, `TestEvidenceRouteRequiresNoBearer`, `TestEvidenceEnvelopeNeverRelaysDownstreamBody`, `TestEvidenceStatusMapping`, `TestEvidenceMissingBackendIs503`, `TestEvidenceRequestIdPropagates` |

## Risks / open questions

- **BLOCKED on [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) landing** (the RPC must succeed, not merely exist), and transitively on [TKT-103e](TKT-103e-verification-columns.md), [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md), and [ADR-038](../adr/ADR-038-vertical-policy-subject.md) `reviewed` (round 14, grade B) — NOT `accepted` (gated on the user's acceptance; P31). Owner: those tickets + the user.
- **Anonymous-surface abuse control is not this ticket's.** The route is unauthenticated by contract; the landed rate-limit + audit ports are the intake seam's (050a). If the gateway needs its own limiter, that is a separate, named decision — not an improvisation in this diff.
- **The response-shape discrepancy is the 103d owner's to reconcile** ([TKT-293d](TKT-293d-core-submit-evidence-rpc.md) §Risks): `{membershipId}` (parent) vs `{vertical, requirements, missing, attached}` (103f's quote of 103d §2). This ticket serves `{membershipId}` per the parent contract table and must be updated in the same pass that reconciles the two.
- **The route must not become a policy surface** — it carries keys and maps statuses. Any validation of *which* keys, in the gateway, is a boundary violation.
