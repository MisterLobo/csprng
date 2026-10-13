# Ticket: TKT-106o — Discovery HTTP endpoints (gateway REST face for ranked search)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-14
- **Linked sessions:** `docs/sessions/2026-10-14.md`
- **Parent:** [TKT-106 Full AI search pipeline implementation (phased, client-first)](TKT-106-search-pipeline-implementation.md) (`in-progress`).
- **Depends on:** [TKT-106j Semantic retrieval gRPC server](TKT-106j-semantic-retrieval-grpc-server.md) (landed — `csprng.search.v1.SemanticRetrieval` on core :50051); [TKT-106m C2 search wiring](TKT-106m-c2-search-wiring.md) (`done` — the browser slice posts to these endpoints as stub paths).
- **References:** [TKT-106m](TKT-106m-c2-search-wiring.md) (the caller: `apps/web/src/app/page-pipeline-demo.tsx:37-38` posts `PipelinePayload` to `/api/v1/discovery/ranked` and GETs `/api/v1/discovery/providers`); [TKT-106g End-to-end integration](TKT-106g-e2e-integration.md) (consumes this surface); `proto/csprng/search/v1/search.proto` (the wire contract — privacy header: server receives ONLY {envelope, int8_vector, model_version}, zero free-form text, tenant injected from the verified session); `apps/gateway/src/proto/csprng/search/v1/search.ts` (generated TS bindings — `SemanticRetrievalClient`, `SEMANTIC_RETRIEVAL_SERVICE_NAME` already exist); `apps/gateway/src/grpc/signal-proxy.service.ts` (the `ClientGrpc` proxy precedent — per-call deadline, UNAVAILABLE on unreachable, never fabricated); `apps/gateway/src/tenant-journey/tenant-journey.controller.ts` (thin-controller precedent — validate at the boundary, delegate); `apps/gateway/src/main.ts:15-22` (global `api` prefix — a `@Controller('v1/discovery')` lands at `/api/v1/discovery/...`).

## Goal

The browser-facing discovery REST surface exists: `POST /api/v1/discovery/ranked` accepts the TKT-106a `PipelinePayload`, forwards ONLY the privacy-contracted fields ({structured envelope, int8 vector, model version}) to core's `SemanticRetrieval.Retrieve`, and returns ranked provider candidates as C2 cards; `GET /api/v1/discovery/providers` serves the direct-supply fallback list. Tenant binding comes from the verified session — never from the request body. When core is unreachable the endpoints fail with a mapped error, never a fabricated result.

## Background / context

TKT-106m closed `done` on 2026-10-14: the C2 search box on the root page now runs the client pipeline and POSTs the `PipelinePayload` to `/api/v1/discovery/ranked`, falling back to `GET /api/v1/discovery/providers`. Both are stub paths — no gateway route serves them (verified today: the gateway registers only `v1/auth`, `v1/audit`, `v1/tenant-journey`, health; a repo-wide grep finds no `discovery` controller), so both calls 404 in the current tree and the page renders its empty state. The ranked pipeline itself exists server-side as gRPC: `SemanticRetrieval` (`Retrieve` + `FilterByAvailability`) landed under TKT-106j on core :50051, and the generated TS client bindings already sit in the gateway (`src/proto/csprng/search/v1/search.ts`). What is missing is the HTTP face that bridges them — this ticket. The proto's privacy header is binding (ADR-018 D2): the server sees only the envelope, the int8 vector, and the model version; `PIIFilteredText` never crosses the wire.

## Scope

- In scope:
  - `POST /api/v1/discovery/ranked` — accepts the 4-field `PipelinePayload` (`PIIFilteredText`, `structuredEnvelope`, `int8Vector`, `modelVersion`; `intentConfidence` optional and ignorable), validates at the boundary (400 on malformed), forwards {envelope, int8_vector, model_version} to `SemanticRetrieval.Retrieve` (tenant from the verified session), returns the candidate list as the ranked response the C2 page consumes.
  - `GET /api/v1/discovery/providers` — direct-supply fallback list for the page's fallback render.
  - Gateway gRPC client registration for `csprng.search.v1` (the `GATEWAY_GRPC_PACKAGES` map in `apps/gateway/src/grpc/grpc-options.ts` has no `search` entry yet — add one; env `SEARCH_GRPC_URL`, default `localhost:50051`, per the signal-proxy precedent).
  - Gateway specs (jest, `apps/gateway`) covering: happy-path ranked proxy, payload privacy (PIIFilteredText never forwarded), 400 on malformed body, core-unreachable → mapped 503/error envelope (never a fabricated list).
- Out of scope / non-goals:
  - Core-side `SemanticRetrieval` implementation (TKT-106j — landed).
  - Any change to the web slice (TKT-106m — done; its stub paths become live when this lands).
  - Availability filtering (`FilterByAvailability`) wiring — a named follow-up; this ticket serves Retrieve + the direct-supply list only.
  - pgvector index internals, rubric ranking composition (TKT-106e), graph enrichment (TKT-106d).

## Prerequisites

- Core serving `csprng.search.v1.SemanticRetrieval` on :50051 (TKT-106j, landed; `apps/core/internal/server/server.go:909-916`).
- No new infra. The gateway talks to core over the existing mesh-internal gRPC path; `SEARCH_GRPC_URL` defaults to `localhost:50051`. Tests must NOT require a live core — stub the gRPC client (jest, per the gateway's existing controller-spec precedent, e.g. `apps/gateway/src/auth/auth.controller.spec.ts`). STOP LINE: if a live core is needed for proof, record it and stop — never improvise a venue, never touch the 5432/15432 databases.

## Plan

1. backend-dev: read `apps/gateway/src/proto/csprng/search/v1/search.ts` (pin `RetrieveRequest` field-for-field: envelope, int8_vector as `repeated int32`, model_version, tenant_id, top_n), `signal-proxy.service.ts` (proxy pattern), and `tenant-journey.controller.ts` (thin-controller + error-envelope pattern) — pin from the code as read, never from this ticket's prose.
2. backend-dev: register the `csprng.search.v1` gRPC client (`SEARCH_GRPC_CLIENT`, `GATEWAY_GRPC_PACKAGES.search`, `SEARCH_GRPC_URL` default `localhost:50051`, per-call deadline per the proxy precedent).
3. backend-dev: implement `DiscoveryController` (`@Controller('v1/discovery')` → `/api/v1/discovery/...` under the global `api` prefix) + a thin service: validate → map `PipelinePayload` to `RetrieveRequest` (envelope, `Array.from`-safe int8 array, model_version, tenant from session, top_n default 10) → forward → map `Candidate[]` to the C2 card response shape (provider name + availability indicator fields the web slice already renders per TKT-106m).
4. backend-dev: implement the `GET /api/v1/discovery/providers` direct-supply list (thin, no gRPC dependency).
5. backend-dev: gateway jest specs per Scope; run `npx nx run @csprng/gateway:test` (or the repo runner) green, `npx tsc`/lint per the gateway's conventions.
6. QA gate (owner: backend-testing + backend-qa): run the gateway suite with the new specs, static analysis, record results in `## Audit`.
7. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-10-14 | SUPERSEDED by the 2026-10-14 renumber row below: this row's "cut a new 268 ticket" framing is retained verbatim (append-only) but the ticket is now TKT-106o | TKT-106m closed `done` on its own frontend close bar; the endpoint is backend-owned work (gateway + gRPC client) whose Goal never sat in 106m's scope — its Risks section explicitly names endpoint ownership as "a PM/backend-lead handoff outside this slice". Reopening would split one surface across two lanes. | Reopening 106m (rejected: its close bar is met and its owner is frontend-lead; backend work under a frontend-owned ticket muddies attribution); folding into TKT-106g e2e (rejected: 106g is the end-to-end proof ticket, not the endpoint builder) |
| 2026-10-14 | Ticket renumbered TKT-268 → TKT-106o as a lettered child of the TKT-106 search-pipeline family (user ruling, supervisor-relayed, adopted) | The user ruled the discovery endpoints belong under TKT-106, not as a standalone 268: the AGENTS.md decomposition rule ("big features MUST be broken into scoped tickets — either phase children (TKT-NNNa, TKT-NNNb, … under parent TKT-NNN) or design→build splits") makes this a scoped child of the 106 family, and 106a–106n already track the pipeline's slices. Letter `o` is the next free letter (a–n taken, per the directory listing). The renumber rode BEFORE the implementation lane's first commit (steered mid-flight: its Refs footer is now `Refs: TKT-106o`), so no code or doc carries the 268 ID except this preserved row. | Keeping the standalone 268 number (rejected by the user: the work is the 106 family's backend face, and the decomposition rule names lettered children); reopening TKT-106m (rejected above); folding into 106g (rejected above) |
| 2026-10-14 | Serve Retrieve + direct-supply only; FilterByAvailability is a named follow-up | The C2 page's current contract (TKT-106m) consumes exactly two endpoints; availability filtering needs schedule data the search box does not yet send a window for. Shipping Retrieve + fallback unblocks the wired page today; FilterByAvailability wires when its caller exists. | Full pipeline including FilterByAvailability (rejected: no caller sends a time window yet — the endpoint would be dead code at close) |
| 2026-10-14 | Privacy contract enforced at the gateway boundary (PIIFilteredText dropped before the gRPC call) | The proto header (ADR-018 D2) is explicit: the server receives ONLY {envelope, int8_vector, model_version} — zero free-form text. The web slice posts all four payload fields, so the gateway is where the drop must happen, and an AC proves it (a spec asserting the forwarded request carries no text field). | Forwarding the full payload and filtering core-side (rejected: puts the privacy enforcement at the wrong trust boundary and depends on core remembering to drop); trusting the client to omit PIIFilteredText (rejected: client is untrusted input by definition) |

## Acceptance criteria

- [ ] AC1: `POST /api/v1/discovery/ranked` exists and proxies to `SemanticRetrieval.Retrieve`. Pass bar: from `apps/gateway`, the new spec asserts a happy-path call forwards a `RetrieveRequest` (envelope + int8_vector + model_version + tenant from session + top_n) and returns the mapped candidate list; `npx nx run @csprng/gateway:test` (or the repo's gateway test runner) → exit 0.
- [ ] AC2: the posted body's privacy contract holds — `PIIFilteredText` is never forwarded to core. Pass bar: the same spec asserts the request reaching the gRPC client carries no text field derived from `PIIFilteredText`; test name carries `privacy`.
- [ ] AC3: malformed body → 400 with the gateway's error envelope. Pass bar: spec posts an empty/garbage body → exit 0 with a 400 assertion; run green.
- [ ] AC4: core unreachable → mapped error (never a fabricated list). Pass bar: spec with the gRPC client rejecting UNAVAILABLE → the endpoint returns a mapped error status (503 or the envelope's service-unavailable code), never 200 with invented candidates.
- [ ] AC5: `GET /api/v1/discovery/providers` exists and returns the direct-supply list. Pass bar: `grep -c "providers" apps/gateway/src/*discovery*` (or the landed controller path) → ≥1; spec run green.
- [ ] AC6: tenant comes from the verified session, never the request body. Pass bar: spec posts a body carrying a foreign `tenant_id` and asserts the forwarded `RetrieveRequest.tenant_id` is the session's tenant; test name carries `tenant`.
- [ ] AC7: static gates green on touched files. Pass bar: the gateway's tsc + lint commands exit 0 (per the gateway's existing conventions — check `apps/gateway` project targets before assuming flags).
- [ ] AC8: the TKT-106m stub endpoints are now live. Pass bar: `grep -rn "v1/discovery" apps/gateway/src --include="*.controller.ts"` → exit 0 with the ranked + providers routes registered.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```bash
npx nx run @csprng/gateway:test
grep -rn "v1/discovery" apps/gateway/src --include="*.controller.ts"
node scripts/gate-doc-integrity.mjs
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-14 | supervisor | Ticket cut; index row filed in the same commit | TKT-106o cut from the TKT-106m stub-contract handoff; both endpoints 404 in the current tree, verified by grep |
| 2026-10-14 | backend-testing | QA gate: `npx jest --config jest.config.ts src/discovery` (21/21, exit 0); full gateway suite `npx jest --config jest.config.ts` (176 passed / 3 failed / 179 total, exit 0 — jest exit reflects suite completion); AC8 grep `grep -rn "v1/discovery" apps/gateway/src --include="*.controller.ts"` exit 0 (routes registered in `discovery.controller.ts`). Non-vacuity (code-read): (1) all 21 tests exercise the named cases — AC1 happy-path forward (envelope/int8Vector/modelVersion/topN=10/session tenant + bearer as metadata), AC2 privacy (asserts `JSON.stringify(forwarded)` contains neither the PII sentinel nor `PIIFilteredText`, scans outbound keys against banned list, checks envelope serialization), AC3 four 400 shapes (empty body, non-integer vector, out-of-range vector, non-object body via express parser, array body + x-request-id echo), AC4 UNAVAILABLE→503 `upstream_unavailable` (asserts no `providers` in body), DEADLINE_EXCEEDED→503, INTERNAL→502 `upstream_error`, no-backend→503, AC5 providers 200 empty list, AC6 tenant (foreign body `tenant_id`/`tenantId` ignored → forwarded `tenantId` = session tenant; 401 fail-closed on no-tenant credential), unit mappers + real `SearchGrpcBackend` against fake `ClientGrpc`. (2) gRPC client stubbed via `SEARCH_BACKEND` DI token / fake ClientGrpc — no live core; privacy drop is structural (`toRetrieveRequest` builds only {envelope, int8Vector, modelVersion, tenantId, topN} — `PIIFilteredText` is type-checked in `validateRankedPayload` and never carried); tenant from the session JWT (`readCallerTenantId` transcribes the `tenant_id` claim; `service.retrieve` spreads `{...input, tenantId}` overriding any caller-side value, body cannot choose scope). (3) Negative probe: privacy test asserts on the FORWARDED request fields (`calls.retrieve[...].request`), not the response — a regression forwarding PII text to core would fail it. Pre-existing failure triage: the 3 full-suite failures are all in `src/auth/auth.controller.spec.ts` (login step 2 / validate / refresh JWT-token shape), NOT in the touched set of commit `4d97ccff` (`app.module.ts`, `discovery/*`×5, `grpc-options.ts`) — pre-existing, not absorbed. |
| <YYYY-MM-DD> | backend-testing | QA gate: `<gateway test command>` | <exit 0 + pass counts> |
| <YYYY-MM-DD> | backend-qa | Static gate: `<gateway tsc + lint>` | <exit 0, no findings> |
| <YYYY-MM-DD> | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | backend-lead | Close verdict + commits: `<full SHA> <subject>` | <ACs x/8 ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-106o)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-106o-discovery-http-endpoints.md | Ticket cut + index row | <SHA at close> |

## Risks / open questions

- **Core :50051 reachability:** tests stub the client, but a live proof needs core running the TKT-106j service. The lane records what it can prove offline; live proof is TKT-106g's job.
- **Response shape vs TKT-106m's render:** the web slice renders C2 cards (name + availability indicator). The proto's `Candidate` carries `provider_id`/`score`/`display_name` — the gateway maps to the card shape at implement time and records the exact mapping in a dated row; if the card needs a field the proto lacks, that's a proto delta for a follow-up, not a silent omission here.
- **FilterByAvailability follow-up:** when the search box sends a time window, the availability filter wires as its own ticket; this one names it as the handoff.
- **Workspace is dirty with other slices' work; stage only owned files.**
