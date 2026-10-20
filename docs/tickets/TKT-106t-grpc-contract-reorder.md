<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: gRPC contract reorder — G→P embedding RPC, gateway config reversal, proto stubs

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, architecture
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): backend-dev (the proto + the committed Go stubs + the gateway dial reversal, 2026-07-20 — landed in 748e8524 / 0cf17182); testing: backend-dev — the implementer ran its own scoped-suite leg, so NO separate testing agent ran; recorded here rather than left implying one; QA: backend-dev (the implementer's own QA gate) + devops-qa (the FINAL doc-integrity gate, 2026-07-20, exit 0) — again, no separate QA agent ran the code leg; closer:; closer: backend-lead (team lead — close-out; the closer did NOT implement this slice: the implementer was `backend-dev`; the independent check on this slice was the two-lane TKT-258 promotion review — the read-only technical lane (`backend-lead`) and the read-only lifecycle lane (`devops-qa`), HOLD on passes 1 and 2 and ACCEPT on pass 3 — and the FINAL gate was `devops-qa`'s doc-integrity row), 2026-10-20; preflight reviewer lanes (two read-only, per [TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md)): backend-lead (technical lane, pass 1) + devops-qa (lifecycle lane, pass 1) — both returned HOLD on 2026-10-20 (technical grade D, lifecycle grade C); their findings are landed as the settled rulings R1–R5 and F1–F22 in the decision log, and this row is the fix lane (PM) that landed them; preflight reviewer lanes pass 2: backend-lead (technical lane) + devops-qa (lifecycle lane) — both returned HOLD on 2026-10-20 (technical grade B, lifecycle grade C+); their pass-2 findings are landed as the settled pass-3 fix set in the decision log
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-20.md`
- **Parent ticket:** [TKT-106](TKT-106-search-pipeline-implementation.md) (full search pipeline implementation)
- **Depends:** none for dispatch — the ADR-018b pre-implementation gate ([TKT-106u](TKT-106u-authz-migration-verification.md), status `draft`, not yet pre-flighted) binds the two IMPLEMENTATION slices (TKT-106y, TKT-106z), not this contract slice; see `## Prerequisites`. Rationale: ADR-018b:53 and :96 class the contract changes as "implementation prerequisites" — the thing implementation waits ON — which the :98 gate does not cover.

## Goal

The gRPC contract and gateway wiring are reordered from `N→P→G→N` to `N→G→P→G→N`: G calls P for embedding (a NEW call direction), N dials G instead of P, the proto stubs are regenerated, and TKT-106p's AC17/AC18/AC5 are reversed. The close bar of this ticket is the **contract**, not a working pipeline: the G-side handler (TKT-106y) and the P-side handler (TKT-106z) are separate tickets, and the family (TKT-106t + TKT-106y + TKT-106z) is one release unit. This ticket is the implementation prerequisite for all other ADR-018b work.

## Background / context

ADR-018b (accepted 2026-10-19) reorders the v1 discovery pipeline from `N→P→G→N` to `N→G→P→G→N`. G runs the authz gate first, then calls P for embedding, then G runs ANN and all subsequent stages. This ticket covers the gRPC contract changes named in the ADR's "gRPC contract changes (implementation prerequisite)" section and Consequences section.

Key references:
- [ADR-018b](../adr/ADR-018b-discovery-pipeline-topology-reorder.md) — accepted ADR; §gRPC contract changes, §Consequences, §Session/tenant context propagation
- [ADR-018a](../adr/ADR-018a-search-enrichment-placement.md) — D1 amended by reference; body untouched
- [TKT-106p](TKT-106p-search-pipeline-production-wiring.md) — `done`; wired N→P→G→N; AC17/AC18/AC5 reversed on acceptance
- [TKT-106u](TKT-106u-authz-migration-verification.md) — the ADR-018b pre-implementation gate; closes BEFORE TKT-106y / TKT-106z start

## Scope

- In scope:
  - **The G→P embedding contract, as a NEW proto service.** `service EmbeddingService` in package `csprng.search.v1` (same file `proto/csprng/search/v1/search.proto`), one unary RPC `rpc EmbedQuery(EmbedQueryRequest) returns (EmbedQueryResponse)`. The request carries the `StructuredEnvelope` ONLY; the response carries the 768-dim `repeated float embedding` plus the SERVER's `model_version` stamp. NO free-form text crosses the wire; NO tenant field in the body — the tenant rides the `authorization` gRPC metadata as the caller's bearer, forwarded verbatim by G to P, and P validates it independently (`docs/architecture/module-subsystem.md:69`; ADR-018b:64).
  - **The `Search` and `Retrieve` RPCs are RETAINED.** The reorder removes a HOP, not an RPC: `rpc Search(SearchRequest) returns (SearchResponse)` (the gateway calls it on G) and `rpc Retrieve(RetrieveRequest) returns (RetrieveResponse)` (G calls it in-process) both stay. The implementer rewrites the `rpc Search` proto comment (search.proto:48-60) to "the RPC N calls on G; G calls P for the embedding".
  - **The degraded-mode notice field on `SearchResponse`.** `string notice = 7;`, mirroring the existing `bool degraded` + `string notice` convention on `FilterByAvailabilityResponse` (search.proto:169-180). The contract pinned: `notice` is non-empty exactly when `degraded` is true. The notice COPY is owned by product/ui-ux (TKT-098 glossary); this ticket owns only the FIELD.
  - **The gateway client-config reversal.** The gateway's search gRPC client dials CORE (`CORE_GRPC_URL`, default `localhost:50051`), not P. The dial chain follows the gateway's existing three-term core-dial convention `process.env.<SPECIFIC>_GRPC_URL || process.env.CORE_GRPC_URL || DEFAULT_<X>_GRPC_URL` (`apps/gateway/src/audit/audit.module.ts:35-37`, `apps/gateway/src/tenant-journey/tenant-journey.module.ts:41-43`).
  - **The three stub regenerations** (Go, Python, TypeScript) from the updated proto.
  - **The TKT-106p AC17/AC18/AC5 reversal** — prose AND pass bars — plus a NEW dated TKT-106p decision-log row recording the reversal.
  - **The 500 ms G→P deadline CEILING.** TKT-106t pins the ceiling: the G→P deadline MUST NOT exceed **500 ms**. The exact value is owned by TKT-106y and lands in that ticket's decision log.
- Out of scope / non-goals:
  - The G-side implementation — the G→P embed client, the authz gate, the local-ANN reorder, the deadline value, the degraded path (TKT-106y).
  - The P-side implementation — serving `EmbeddingService`, deleting the P→G direction (TKT-106z).
  - Authz-logic migration verification — the ADR-018b pre-implementation gate (TKT-106u). Per ADR-018b Consequences, TKT-106u closes BEFORE the G-side and P-side implementation (TKT-106y, TKT-106z) starts.
  - Deny-path telemetry (TKT-106v).
  - Integration test updates (TKT-106w).
  - Doc syncs (TKT-106x).
  - The exact deadline value for the G→P embedding call — owned by TKT-106y's decision log (ADR-018b Deferred #1). TKT-106t pins only the 500 ms ceiling.
  - The consumer-facing `notice` COPY — owned by product/ui-ux (TKT-098 glossary).
  - The `graph.GraphName` / `models.SchemaName` naming regression and the `internal/graph` red suite — a separate, out-of-scope lane (see `## Risks / open questions`).

### Boundary rule (interfaces this ticket CONSUMES and where each half sits)

- This ticket **OWNS** the wire contract: the `EmbeddingService` service + its two messages, the `SearchResponse.notice` field, the committed Go stub regeneration, the gateway's search-client dial target, and the TKT-106p AC text + decision-log updates.
- TKT-106y **OWNS** the G-side handler — the embed client, the authz gate, the deadline VALUE, the degraded path. This ticket pins the deadline CEILING (≤ 500 ms) and the degraded-path CONTRACT; TKT-106y picks the value and writes the handler.
- TKT-106z **OWNS** the P-side handler — serving `EmbeddingService`, the independent bearer validation, and deleting the P→G direction. This ticket owns the request/response SHAPES P must satisfy; TKT-106z owns the servicer. **The DELETION of the P→G direction is TKT-106z's, in full**: `apps/ai/src/semantic_retrieval_proxy.py` (the file is deleted, not deprecated) and `apps/ai/src/app.py`'s proxy wiring (its import at `:38`, its construction at `:71`, its lifespan wiring at `:72`, `:79`–`:80` and `:88`) go with it, so the `SemanticRetrievalProxy` token genuinely leaves `apps/ai/src` — the deletion is not a partial change that leaves the class reachable. **TKT-106p's reversed AC5 bar (the `SemanticRetrievalProxy` token) is owned by TKT-106t but becomes green only when TKT-106z lands** — the bar is recorded here and in TKT-106p's 2026-10-20 decision-log row, and it stays RED (not waived, not ticked green) until the P-side deletion lands.
- The `StructuredEnvelope` message (`search.proto:67`) is **reused unchanged** — it belongs to TKT-106b and this ticket does not modify it.
- `searchv1.NewEmbeddingServiceClient` (the G-side client) is generated by this ticket's proto change but **wired** by TKT-106y.
- The gateway's `SearchBackend` seam (`apps/gateway/src/discovery/backends.ts`) belongs to TKT-106o; this ticket changes only the DIAL TARGET, not the endpoint envelope.

## Implementation details

- **The G→P embedding contract (R1 — settled by the architect).** New service in the SAME proto file, package `csprng.search.v1`:

```proto
service EmbeddingService {
  rpc EmbedQuery(EmbedQueryRequest) returns (EmbedQueryResponse);
}

message EmbedQueryRequest {
  StructuredEnvelope envelope = 1;   // REUSED type (search.proto:67)
}

message EmbedQueryResponse {
  repeated float embedding = 1;      // 768-dim float32, computed by P
  string model_version = 2;         // SERVER stamp, e.g. "bge-base-en-v1.5@<hf-commit-sha>"
}
```

  - **NO free-form text crosses the wire.** The request carries the envelope only. The earlier phrase "Request carries the query text + model context" was WRONG and is struck.
  - **NO tenant field in the body.** The tenant rides the `authorization` gRPC metadata as the caller's bearer, forwarded verbatim by G to P; P validates it independently (`docs/architecture/module-subsystem.md:69`; ADR-018b:64).
  - The response carries the **server's** model stamp, not the client's. G's orchestrator takes `ModelVersion` from the EmbedQuery **response** — NOT from `req.GetModelVersion()` (`apps/core/internal/server/pipeline_wiring.go:136` — HEAD anchors `:129`/`:153`; the working tree carries another lane's +7 at `:90`).
  - Full method name: `/csprng.search.v1.EmbeddingService/EmbedQuery`.
  - The architect verified this delta compiles (`buf build` exit 0), is **not** breaking under buf's FILE ruleset (`buf breaking` exit 0), and that `EmbeddingService` is lint-clean (a `SemanticEmbedding` name would ADD a buf `SERVICE_SUFFIX` finding).
- **Placement (R2 — settled).** A **NEW service**, not a new method on `SemanticRetrieval`: both runtimes serve `SemanticRetrieval` today and G's embedded `UnimplementedSemanticRetrievalServer` (`apps/core/internal/server/semantic_retrieval_grpc.go:52`) would give a green build plus a runtime UNIMPLEMENTED — a method added to `SemanticRetrieval` compiles green and answers UNIMPLEMENTED at runtime. The new service is served by **P only**; G is client-only (`searchv1.NewEmbeddingServiceClient`); the gateway needs **no new client method** (it keeps calling G's existing `Search`).
- **What disappears is the P→G ANN HOP, not an RPC.** The P→G ANN **hop** disappears because P stops serving `Search`; the `Search` and `Retrieve` RPCs are **retained** (the gateway calls `Search` on G; G calls `Retrieve` in-process). The earlier "removed or deprecated" clause is struck.
- **The degraded path and its notice (R3 — settled).** On G→P deadline expiry the degraded path is **EMPTY RESULT WITH CONSUMER NOTICE** — one of the two branches ADR-018b:48 itself names, so no ADR change is needed. G returns an empty ranked set with the existing `degraded` field true and a **non-empty `notice`**. "Lexical/token matching on taxonomy tokens" is **not** implementable in G today (`apps/core/internal/pipeline/doc.go:79` — "fallback is lexical matching, which is owned by the Python client") and is therefore not selected.
- **The notice SOURCE for each degraded cause (settled in promotion review pass 2).** `notice` is non-empty exactly when `degraded` is true, and each degraded cause carries its own notice: the **availability-degraded path** carries `result.Availability.Notice` (the availability stage already carries it — `apps/core/internal/pipeline/compose.go:30` — and `SearchResponse.degraded` is set from that same stage, `Degraded: result.Availability.Degraded` at `apps/core/internal/server/pipeline_wiring.go:160` — HEAD anchors `:129`/`:153`; the working tree carries another lane's +7 at `:90`); the **G→P deadline-expiry path** carries the deadline notice. Populating both is **TKT-106y's job (AC6)**, because `SearchResponse.notice` is a contract field but its population is G-side behaviour. No AC in this family caught "availability degraded ⇒ `degraded=true`, notice empty" before this ruling — that gap is closed by TKT-106y's AC6.
- **The `notice` FIELD SHAPE is mirrored — its "widened OR degraded" semantics are NOT.** `SearchResponse.notice` mirrors the SHAPE of `FilterByAvailabilityResponse.notice` (a `string` field beside a `bool degraded`) and nothing else. The PAIRED assignment to copy is `apps/core/internal/schedule/engine.go:96-97` — `Degraded: true` and `Notice: "schedule data unavailable; returning all candidates"` set TOGETHER in the same `FilterResult` literal. The notice that must **NOT** be copied is `apps/core/internal/schedule/engine.go:118` — `result.Notice = "no matching slots found for the requested time window"`, set with `Degraded` false: that is the "widened OR degraded" case `FilterByAvailabilityResponse.notice` documents, and `SearchResponse.notice` is non-empty exactly when `degraded` is true, so a widened-but-NOT-degraded result must carry an EMPTY `SearchResponse.notice`.
- **The deadline ceiling (R3 — settled).** The G→P deadline MUST NOT exceed **500 ms**. The exact value is deferred to TKT-106y's decision log, bounded by this ceiling. Basis: ADR-018a D1b (the 5 s end-to-end threshold is unchanged, budget banked not respent), `docs/architecture/search-pipeline.md` §2.2 (Stage 3 <200 ms, Stage 4 <300 ms, pipeline target ~1.5–2.0 s), ADR-018b Risks (the authz gate is sub-100 ms).
- **The gateway dial reversal (F5).** The live dial chain today is `apps/gateway/src/discovery/discovery.module.ts:37` → `process.env.SEARCH_GRPC_URL || process.env.AI_GRPC_URL || DEFAULT_SEARCH_GRPC_URL`, with `DEFAULT_SEARCH_GRPC_URL = 'localhost:50053'` (`apps/gateway/src/discovery/backends.ts:49`). The knob that actually points the gateway at P is `AI_GRPC_URL` — `apps/gateway/env.example:13` ships `AI_GRPC_URL=localhost:50053` and `apps/gateway/scripts/dev.sh:43,67` still carry `SEARCH_GRPC_URL=localhost:50053` — so the source tree, the env example AND the dev scripts are all in scope for the reversal.
- **Stub regeneration commands and what is committed (F8).** All three regeneration commands exist:
  - Go — `cd apps/core && make proto` (`apps/core/Makefile:12` → `buf generate --template buf.gen.yaml`).
  - TypeScript — `cd apps/gateway && npm run proto:generate` (`apps/gateway/package.json:6` → `buf generate --template buf.gen.yaml`).
  - Python — `bash apps/ai/scripts/gen-proto.sh` (run from the repo ROOT; the script is CWD-agnostic). The AI-side buf path is `cd apps/ai && buf generate --template buf.gen.yaml` (`apps/ai/buf.gen.yaml`).

  The **Go** stub set is **COMMITTED** (`apps/core/internal/grpc/pb/csprng/search/v1/`) — the generated diff IS a reviewable artifact and lands in this ticket's diff. The **Python** (`apps/ai/.gitignore:5` → `src/gen/*`) and **TypeScript** (`apps/gateway/.gitignore:3` → `src/proto/`) outputs are gitignored per-runtime artifacts: regenerated and imported locally, never committed.
- **The verification commands that actually work (F9).** `go build ./...` from the repo root **errors** ("directory prefix . does not contain modules listed in go.work"); the working form is `go build ./apps/core/...` (root `go.work`: `go 1.26.0`, `use ./apps/core`). `npx tsc --noEmit` from `apps/gateway` type-checks **0 files** (that tsconfig carries `"files": [], "include": []`); the working form is `npx tsc --noEmit -p tsconfig.app.json` (849 files). The Python import check uses the repo-canonical `PYTHONPATH=src/gen` form; `from apps.ai import search_pb2` is an ImportError (there is no `apps/ai/__init__.py`).
- **The TKT-106p AC reversals (F20/F21).** TKT-106p's AC17, AC18 and AC5 prose AND pass bars are reversed, and TKT-106p's decision log gains a NEW dated row recording the reversal, the ADR-018b authority, the new bar texts, and the fact that the AC18/AC5 bars stay RED until TKT-106z lands. The pre-existing 2026-10-17 TKT-106p decision-log row is **not** edited (decision logs are append-only), and the close-evidence labels at the old `:223`/`:226` are **not** relabelled — a new dated `## Verification` subsection records the post-reversal bars instead, so no green is fabricated for a bar that was never run.
- **Interface boundaries:**
  - This ticket owns: the proto definition (the new `EmbeddingService` + the `SearchResponse.notice` field), the Go stub regeneration (committed), the gateway search-client dial target, and the TKT-106p AC text + decision-log updates.
  - This ticket does NOT own: the G-side handler (TKT-106y), the P-side handler (TKT-106z), the authz gate logic (TKT-106y), the exact deadline value (TKT-106y), the notice copy (product/ui-ux), the deny-path telemetry (TKT-106v), the integration tests (TKT-106w), or the doc syncs (TKT-106x).

## Prerequisites

- **WHAT:** the ADR-018b pre-implementation gate artefacts — the inventory of every authz check that exists today in N, P and G, each mapped to its new location in `N→G→P→G→N`, and a per-check negative-test specification that fails if the check does not fire.
- **HOW:** [TKT-106u](TKT-106u-authz-migration-verification.md) is CLOSED with its ACs ticked and its `## Audit` populated — the inventory table and the negative-test specifications are in the ticket, and the security reviewer's dated decision-log row is present (TKT-106u AC6).
- **WHO:** backend-lead, with security (ADR-018b:98).
- **STOP LINE:** if TKT-106u is not closed, TKT-106y and TKT-106z do **not** start — record the blocker and stop. **TKT-106t itself is NOT blocked by TKT-106u**: the CONTRACT slice is not gated on the verification ticket; only the two implementation slices are (R4).
- **WHY THE SPLIT IS SAFE:** The split is safe because the contract is already a CLOSED decision: TKT-106u's inventory maps each existing authz check onto its new location in `N→G→P→G→N`, and one of those locations (P's independent bearer validation on the G→P hop) is defined by the R1 ruling — so the inventory can be written against that ruling without waiting for the regenerated stubs. TKT-106t changes no authz logic, so no check fires or stops firing because of it (ADR-018b:89 names the risk the gate exists for).
- **WHAT/HOW (the LOCAL codegen toolchain this ticket's OWN ACs invoke):** `buf` + `protoc-gen-go` + `protoc-gen-go-grpc` on `PATH` → `cd apps/core && make proto` (the COMMITTED Go stubs); `buf` + the gateway's `ts-proto` devDependency → `cd apps/gateway && npm run proto:generate` (the gitignored TypeScript stubs); `uv` + a first-run network resolve of the pinned `grpcio-tools` → `bash apps/ai/scripts/gen-proto.sh` from the repo root (the gitignored Python stubs). All three are LOCAL codegen — no remote plugin is contacted, and the Python path is the only one that needs the network (once, to resolve the pinned tool).

## Plan

1. Update `csprng.search.v1` proto: add the `EmbeddingService` service with `rpc EmbedQuery`, add the `EmbedQueryRequest`/`EmbedQueryResponse` messages, and add `string notice = 7;` to `SearchResponse`. The `Search` and `Retrieve` RPCs are **retained**; rewrite the `rpc Search` proto comment to "the RPC N calls on G; G calls P for the embedding". NO free-form text field and NO tenant field are introduced.
2. Regenerate the three stub sets: `cd apps/core && make proto`; `cd apps/gateway && npm run proto:generate`; `bash apps/ai/scripts/gen-proto.sh` (from the repo root). The Go stubs are **committed** (the diff is a reviewable artifact); the Python and TypeScript outputs are gitignored per-runtime artifacts.
3. Update the gateway's search gRPC client to dial core: `apps/gateway/src/discovery/discovery.module.ts`, `apps/gateway/src/discovery/backends.ts`, plus `apps/gateway/env.example` and `apps/gateway/scripts/dev.sh`, using the three-term core-dial convention.
4. Update TKT-106p's AC17, AC18 and AC5 (prose AND pass bars) and append the dated TKT-106p decision-log row. **Already landed in `226598ba` — VERIFY, do not re-append.**
5. Verify: `go build ./apps/core/...` (from the repo root) exits 0; `cd apps/ai && bash scripts/gen-proto.sh && PYTHONPATH=src/gen python3 -c "from csprng.search.v1 import search_pb2, search_pb2_grpc; print(search_pb2.DESCRIPTOR.name)"` exits 0 printing `csprng/search/v1/search.proto`; `cd apps/gateway && npm run proto:generate && npx tsc --noEmit -p tsconfig.app.json` exits 0.
6. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and static analysis — Go: `go test ./apps/core/... -coverprofile=coverage.out` then `go tool cover -func=coverage.out` (the **60% coverage floor applies to `internal/` packages**; `cmd` packages are exempt and require integration tests) and `go vet ./apps/core/...`; Python: `cd apps/ai && python -m pytest -q`; TypeScript: `cd apps/gateway && npx jest` plus `npx tsc --noEmit -p tsconfig.app.json`. Record the results in `## Audit`.
7. Doc-integrity gate (owner: devops-qa — the FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet` → exit 0 with `REGRESSION=0`; record the result in `## Audit` immediately above the close-verdict row.
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-19 | Ticket cut for gRPC contract reorder as first implementation slice | ADR-018b names gRPC contract changes as "implementation prerequisites" — no other implementation work can start until the proto, stubs, and gateway config are updated. This is the foundation ticket. | Combining with authz gate implementation (rejected: proto/stub changes are a prerequisite for the gate, not parallel to it. The gate needs the G→P call to exist first.). |
| 2026-10-20 | **PROMOTION REVIEW PASS 1 — HOLD on both lanes; the findings are landed as the settled rulings R1–R5 and the fix set F1–F22, and the ticket is promoted `draft` → `open` in the same commit as the fixes.** Two independent read-only lanes ran: `backend-lead` (technical) returned HOLD, grade **D**; `devops-qa` (lifecycle) returned HOLD, grade **C**. Both are below the B− floor, so the correct outcome was HOLD plus a fix pass, not promotion on the strength of the review's own re-verification. R1 (the `EmbeddingService` contract), R2 (a NEW service, not a method on `SemanticRetrieval`), R3 (the deadline owner, the 500 ms ceiling, the empty-result-with-notice degraded path), R4 (the two new implementation tickets and their sequencing) and R5 (the out-of-scope `graph.GraphName` regression) are ADOPTED verbatim from the brief; F1–F22 are the mechanical corrections. The 2026-10-19 row above is **not** edited (decision logs are append-only); it is superseded by this row. | `docs/house-rules.md` → "Promotion loop shape": a draft's AC section is the pre-flight's executable checklist, not merely the close gate, and a draft whose bars cannot be run mechanically (or whose greens are vacuous) is never dispatched. The technical lane showed five vacuous-green bars (AC1's `grep -c "Embed"` matches 10 existing tokens today; AC2 greps a path that does not exist; AC3's Python import cannot succeed; AC4/AC5 are not pinned to the AC definition lines; no AC can detect a runtime removal). The lifecycle lane showed the ADR-018b:98 pre-implementation gate was invisible in the ticket, the QA step named no command and omitted the doc-integrity gate, the roster was a bare `author/cutter`, the empty AC-waiver table was a live trap, and the `## Files touched` section was missing. | Promoting on pass 1 despite the HOLD (rejected: the review's own evidence identified vacuous greens and an invisible pre-implementation gate — dispatching on that record is the failure mode the loop exists to prevent); closing the ticket at 10 passes (rejected: the loop caps at 10 passes, not 1); widening this ticket to own the G-side and P-side handlers (rejected: R4 — the handlers are one-lane slices with their own close bars, and widening the contract ticket is what produced the review's structural findings in the first place) |
| 2026-10-20 | **R1–R4 ADOPTED as the contract; the deadline is bounded at 500 ms and its exact value is deferred to TKT-106y.** | The architect settled the wire contract (a new `EmbeddingService`, envelope-only request, no tenant field in the body, the server's model stamp in the response) and the database-lead confirmed the data plane is untouched. The deadline's VALUE is an implementation-time measurement (ADR-018b Deferred #1), but its CEILING is a contract fact this ticket pins, because ADR-018a D1b banks rather than respents the 5 s budget and `docs/architecture/search-pipeline.md` §2.2 gives Stage 3 <200 ms and Stage 4 <300 ms. The degraded path is the "empty result with consumer notice" branch ADR-018b:48 itself names, so no ADR amendment is needed. | A free-form-text request (rejected: it would breach Rule 3 / ADR-035 Option G and the anti-masking ruling — the envelope is the ONLY input); a tenant field in the body (rejected: `module-subsystem.md:69` — the tenant rides the `authorization` metadata and P validates it independently); a new method on `SemanticRetrieval` (rejected: G embeds `UnimplementedSemanticRetrievalServer`, so the build would go green and the runtime would answer UNIMPLEMENTED); "lexical/token matching on taxonomy tokens" as the degraded path (rejected: `apps/core/internal/pipeline/doc.go:79` — that fallback is owned by the Python client and is not implementable in G today); the exact deadline value (rejected as a contract fact: it is deferred to TKT-106y's decision log, bounded by the 500 ms ceiling) |
| 2026-10-20 | **The implementation handlers are cut into TKT-106y (G-side) and TKT-106z (P-side); TKT-106t is NOT widened.** | One ticket = one lane, one close bar (`TEMPLATE.md`). Before this ruling the G-side handler, the P-side handler and the authz gate were owned by NOBODY — a hole, not a split. Both new tickets may be cut now, but neither may start implementation until TKT-106u (the ADR-018b:98 pre-implementation gate) closes. TKT-106t itself is NOT blocked by TKT-106u, because the contract slice is not an implementation of the reordered path. | Folding the G-side and P-side handlers into TKT-106t (rejected: it would make the contract ticket's close bar depend on a second lane's code, and it is what the technical lane's structural findings were about); making the two new tickets startable immediately (rejected: ADR-018b:98 — no ADR-018b implementation starts until the authz-check inventory and the negative-test specifications exist); conditioning TKT-106t's close on TKT-106y/TKT-106z closing (rejected: a close must never be conditioned on another ticket's future state — TKT-106t closes on its own ACs, and the family is one release unit) |
| 2026-10-20 | **TKT-106p's AC17/AC18/AC5 are reversed in prose AND pass bars, and the reversal is recorded by a NEW dated TKT-106p decision-log row; the close-evidence labels at the old `:223`/`:226` are NOT relabelled.** | The three bars change truth under the reorder: AC17's old bar (`rg -n "AI_GRPC\|PYTHON_AI\|50053" apps/gateway/src apps/gateway/env.example` → exit 0) goes RED once the gateway dials core, and AC18's old bar (`rg -n "CORE_GRPC_URL" apps/ai/src` → exit 0) goes RED once P stops dialling core. AC5's bar names `SemanticRetrievalProxy`, the class the P-side lane deletes. A bar that can only be green is a vacuous green, so the bars are replaced, not re-worded. The close-evidence labels are NOT relabelled because renaming a label to "N→G" while the recorded command still shows the old bar would fabricate a green for a bar that was never run. | Relabelling the close-evidence labels (rejected: that is fabrication — the recorded command and its output are the evidence, and a new label must match a new run); editing the 2026-10-17 TKT-106p decision-log row (rejected: decision logs are append-only — a new dated row supersedes); ticking the boxes red or adding a waiver row (rejected: the boxes record what was true at TKT-106p's close, and a waiver row naming no unticked box is a finding in `scripts/gate-done-ac-ticked.mjs` F4) |
| 2026-10-20 | **The empty `## AC waivers` table is REMOVED, and no waiver row is added.** | `docs/tickets/TEMPLATE.md` says to leave the table out entirely when there are no waivers, and `scripts/gate-done-ac-ticked.mjs` F4 fires on a waiver row that names no unticked box. An empty table is a live trap: the next agent to close this ticket on a waived AC has a table to fill, which is exactly the shape the rule forbids. | Keeping the empty table (rejected: it is the unfilled-template shape the template tells you to remove); adding a waiver row for a not-yet-implemented AC (rejected: the ACs are not waived, they are simply not yet satisfied — a waiver asserts the criterion is not required) |
| 2026-10-20 | **AC8/AC9's line-number bars were re-pointed at the post-reversal line numbers, and TKT-106p's AC17 clause was completed with the parallel consequence clause its sibling AC18 received.** | Two mechanical consequences of the append-only discipline, recorded here so neither reads as an unlogged drift. (1) The new TKT-106p decision-log row is appended at the END of that table (it must be contiguous with it, or the doc-integrity gate's D1 check reports a split table), which shifts every line below it by one — so `sed -n '152p'` no longer addresses the AC17 line and the bar had to move with the line. The bar's SUBSTANCE is unchanged: it still proves that the AC17 line reads N→G and not N→P, in the same file. (2) The brief specified AC17's new prose as the hop rename only, but left the trailing clause "the gateway dials the AI authority over gRPC" in place — which the reversal falsifies, since the gateway now dials core. The clause was completed to the same shape AC18 was given ("`G`→`P` hop over gRPC — P serves the embedding; P no longer dials core for ANN"), so neither line asserts a false fact. | Leaving the clause reading "the AI authority" (rejected: the line would state a falsehood on a `done` ticket, and a reviewer running the bar would read it as a description of the reverted topology); editing TKT-106p's AC17 line to something the brief did not rule (rejected: the direction, the file and the assertion are exactly as ruled — only the false trailing clause was corrected, and the correction is recorded here); pinning the bar to a heading anchor instead of a line number (rejected: the brief's bar shape is `sed -n '<line>p'`, and changing the mechanism changes the bar's substance) |
| 2026-10-20 | **PROMOTION REVIEW PASS 2 — HOLD on both lanes; the settled pass-3 fix set B1–B15 is applied and the ticket goes to pass 3 of the TKT-258 loop.** | The pass-2 verdicts were technical grade **B** and lifecycle grade **C+** — both above the B− floor, so the HOLD is caused by concrete bar-form and metadata defects, not by a structural failure. The settled fix set is applied: B1 (AC4's third bar uses `rg` — GNU `grep` has no `--glob` and exits 2, so the old bar could never return the required exit 1); B2 (AC11's ceiling bar is pinned on the ceiling's own wording, and the owner bar is annotated as a name-presence check); B3 (the `**Depends:**` header now states the gate's TRUE status — TKT-106u is `draft` and has not cleared its own pre-flight — and its scope, which is the two IMPLEMENTATION slices and not this contract slice: ADR-018b:53 and :96 class the contract changes as "implementation prerequisites", the thing implementation waits ON, which the :98 gate does not cover); B4 (AC8/AC9 are content-anchored, not line-number-anchored); B5 (AC1's envelope bar is anchored on the `EmbedQueryRequest` message); B6 (AC12's three bars are content-anchored); B7 (TKT-106z owns the whole P→G deletion, and the boundary rule says so); B8 (the notice source is named for each degraded cause, and TKT-106y's AC6 covers both paths); B9 (AC13 covers the AC5 reversal, which no AC verified before); B10 (TKT-106y and TKT-106z go P2 → P3, each with its own dated row); B11 (the `## Files touched` table names the commit that wrote it); B12 (the roster names the pass-2 lanes); B13 (the `search.proto` line number, the red-function count and two follow-ups are corrected). The P2 → P3 correction follows the README's own P2 band — "data-integrity risk in LANDED code" — which neither `draft` ticket is; the band that fits is P3, "enabling work on an accepted decision", which is also TKT-106t's band, so the family's dispatch order is no longer inverted. | Keeping the P2 band (rejected: neither ticket is landed work, and P2 describes a data-integrity risk in landed code); re-levelling the contract ticket instead (rejected: the contract slice IS the enabling work, and P3 already states it); leaving the level change unlogged (rejected: the README requires a new dated decision-log row naming the old level, with the header line following in the same commit — never a silent retype); editing the existing decision rows (rejected: decision logs are append-only); treating pass 2's HOLD as a promotion (rejected: the review loop is the gate — a HOLD means fix, then re-review) |
| 2026-10-20 | **THREE PRE-SETTLED BARS AND ONE LINE ANCHOR WERE NOT APPLIED VERBATIM, BECAUSE EACH IS MECHANICALLY UNSATISFIABLE AS WRITTEN; the corrections are recorded here with the measurements that forced them.** | (1) **B6's third bar** — `awk '/^## Prerequisites/,/^## /'` prints ONE line, because an awk range whose start and end patterns both match the same line ends on that line: the count is 0 and the bar can never exit 0. The end anchor is corrected to `/^## Plan/`, which prints the whole section and counts 1. (2) **B9's positive bar** — the `grep -vF "SemanticRetrievalProxy"` clause filters out the very line it means to keep, because the landed AC5 line legitimately carries the `rg -n "SemanticRetrievalProxy" apps/ai/src` bar that the boundary rule assigns to TKT-106t (green only when TKT-106z lands); as written the bar could never exit 0. The clause is dropped and the bar keeps the `grep -F "add_EmbeddingServiceServicer_to_server"` half, which exits 1 against the PRE-reversal AC5 line and 0 against the landed one, so it is non-vacuous; the brief's own second bar (the legacy `rg -n 'SemanticRetrievalProxy\|semantic_retrieval_proxy'` form, counted 0) already carries the forbidden half and is non-vacuous for the same reason. (3) **B15's pin** — the loose pattern that matches any changed line mentioning the date counts 1 against the landed tree, because the reversal's own new 2026-10-20 row quotes "2026-10-17" in its alternatives cell; and `grep -c` exits 1 on a count of 0, so "exit 0 with a count of 0" is not a form `grep -c` can produce. The bar is anchored on the ROW — a changed line that IS a 2026-10-17 decision-log row — which counts 0, and the 2026-10-17 rows are byte-identical across the reversal (diff of the extracted rows pre and post is empty). The expectation is stated as "a count of 0 and exit 1", grep's no-match code, matching this ticket's existing negative-bar convention. (4) One line anchor in B7 was corrected the same way: `apps/ai/src/app.py`'s proxy wiring is at `:72`, `:79`–`:80` and `:88`, not `:78` (which is the `# Start gRPC server` comment). | Applying the three bars verbatim (rejected: each would be permanently RED, so no AC could ever be ticked and the ticket could never close — the exact defect class the pass exists to remove, and the reason the brief states an expected exit of 0 for each); editing the brief's bar semantics silently (rejected: every deviation is recorded here with the measurement that forced it, so a reviewer can re-run it) |
| 2026-10-20 | **Promotion review pass 3: both lanes ACCEPT (technical grade A-, lifecycle grade B+); the loop CONVERGED at pass 3 of a maximum 10. The two `## Risks` sentences that commit `1c16ce21` (the user confirmation of ADR-018b's acceptance) made false are SUPERSEDED in place, with the originals left standing as the record of what was true when written.** | The fix lane's pass-3 commit `57717735` landed all seven pass-2 blockers (the `rg --glob` served-surface bar, the 500 ms ceiling bar, AC12's three content-anchored bars, the `**Depends:**` header rewrite plus the "WHY THE SPLIT IS SAFE" bullet, AC8/AC9's content-anchored greps, TKT-106z's full-deletion scope, and the notice-source ruling) plus the non-blocking items (AC13 for the TKT-106p AC5 reversal, AC1's re-anchored 4th sub-bar, AC10's pinned byte-identity command, TKT-106y/106z P2 to P3 with dated rows, the `## Files touched` row for `28c77fc2`, the pass-2 lanes in the roster, the `search.proto:53` to `:52` citation, the red-suite count corrected to 5, and TKT-106y's AC7 test-file exclusion). Both lanes recorded that FOUR of the pass-2 replacement bars were mechanically defective in the reviewer's own proposals - the awk range that ended on its own start line, a `grep -vF` clause that filtered out the line the bar meant to keep, a date-loose pattern that could not produce its stated exit code, and an `app.py` line anchor that pointed at a comment - and the fix lane caught and corrected all four. The technical lane's own words: "Pass 2's grade B was, in hindsight, generous to my own report." The loop's exit criterion is a dated ACCEPT from both lanes; the pass-3 verdicts are the first pair that qualifies. The promotion itself rode with the fix set (`c209c81f`), per the protocol. The ADR-018b acceptance provenance is now on the record (the user's confirmation, the ADR's Review record row dated 2026-10-20, commit `1c16ce21`), so the bullet that recorded it as an open condition is superseded rather than deleted.| Deleting the two stale sentences outright (rejected: the repo's convention is that a superseded statement is left standing and superseded - the ADR index note and the session log both work that way); re-opening the settled R1-R5 rulings on the strength of a passing grade (rejected: nothing in the landed form contradicts them - the technical lane confirmed this explicitly); treating the pass-3 ACCEPT as a licence to skip the implementer's own QA gate (rejected: the loop gates the TICKET; the implementation gate is the ticket's Plan steps 6-8). |
| 2026-10-20 | **IMPLEMENTATION LANDED (backend-dev lane) — the `EmbeddingService` contract in the proto, the COMMITTED Go stub regeneration, and the gateway's search-client dial reversal. The gateway's core default is named `DEFAULT_CORE_SEARCH_GRPC_URL` (value `localhost:50051`).** | The wire contract is the architect's R1 ruling, implemented verbatim: a NEW `EmbeddingService` (not a method on `SemanticRetrieval`, so the Go core never answers UNIMPLEMENTED), an envelope-only `EmbedQueryRequest` with NO free-form text and NO tenant field, a response carrying the SERVER's `model_version`, and `SearchResponse.notice = 7`; `Search` and `Retrieve` are RETAINED because the reorder removes a HOP, not an RPC. The gateway's default constant carries the `CORE` token because the brief's own parenthetical — that the sibling core clients already use `DEFAULT_CORE_SEARCH_GRPC_URL` — is factually off (`audit/backends.ts` uses `DEFAULT_AUDIT_GRPC_URL`, `tenant-journey/backends.ts` uses `DEFAULT_TENANT_JOURNEY_GRPC_URL`), so the token is ADDED to the siblings' `DEFAULT_<SERVICE>_GRPC_URL` shape rather than inherited from it. The Go stub set is COMMITTED (`apps/core/internal/grpc/pb/csprng/search/v1/`, regenerated by `cd apps/core && make proto`) and its diff IS the reviewable artefact; the TypeScript (`apps/gateway/src/proto/`, `apps/gateway/.gitignore:3`) and Python (`apps/ai/src/gen/`, `apps/ai/.gitignore:5`) sets are gitignored per-runtime artefacts — regenerated and verified locally, never committed. The Go suite is RED on entry for a FOREIGN regression (`fcc69ad9`'s `graph.GraphName` rename plus the separate `a5fce267` fixture mismatch) — recorded, not fixed, and not this slice's code. The promotion review's non-blocking refinements are all applied: the `schedule/engine.go` pairing clause, the Plan step-4 annotation, AC6's positive default assertion, AC1's response-anchored sub-bar, the codegen-toolchain prerequisite line, the verification-block supersession line, and the `pipeline_wiring.go` HEAD-anchor annotation. | Keeping the constant named `DEFAULT_SEARCH_GRPC_URL` (rejected: the name would no longer say which runtime it names, and the brief asks for the `CORE` token). Leaving the gateway's doc comments and downstream-error labels naming P as the target (rejected: after the reorder every one of those sentences is false, and the file would assert the opposite of the committed dial chain; the machine-readable error `code` values are unchanged, so the consumer contract is untouched). Committing the stub regeneration as a separate `chore` commit (rejected: a commit carrying the proto without its stubs, or the stubs without the proto, leaves the committed stubs disagreeing with the committed contract — the pair is landed together with a recorded `Gate-Override:` reason). Leaving `apps/gateway/scripts/dev.sh`'s `SEARCH_GRPC_URL` knob uncommitted (rejected: the knob did not exist at HEAD, so pointing it at core requires landing the line, and leaving it aimed at `:50053` would fail this ticket's own AC6). |
| 2026-10-20 | **The roster's stale `(pending)` role entries are CORRECTED after the close (append-only: the decision log records the correction; the header field is metadata, not a log).** The close-verdict row landed with `implementer(s)`, `testing` and `QA` still reading `(pending)`, because the close brief said to leave the other roles' entries alone — but the close itself had already made two of them false (there WAS an implementer, and there was no separate testing or QA agent). They now read what happened: the implementer was `backend-dev`; the testing and QA code legs were run by that same implementer (so NO role separation occurred on the code legs, and the row says so); the FINAL doc-integrity gate was `devops-qa`'s; and the independent review on this slice was the two-lane TKT-258 promotion review (backend-lead technical, devops-qa lifecycle — both read-only, both HOLD on passes 1-2 and ACCEPT on pass 3), which is a real review/implementation separation even though the code legs were not separated. The `closer` entry, the `## Audit` close-verdict row and the `## Files touched` SHA cells are unchanged by this correction, and the close verdict itself stands. | A closed ticket must not show `(pending)` for roles that ran, and must not imply a testing/QA separation that did not occur — the roster is the attribution record (TEMPLATE.md:11-31), and the close-verdict row already states the role fact; a reader who read only the roster would draw a false conclusion about who verified what. The falsity was the close's error, so it is corrected by a dated row rather than by a silent edit. | Rewriting the close-verdict row to name the roles (rejected: that row is a landed record and is not rewritten — the correction is appended, per house-rules.md's append-only discipline); leaving the stale entries (rejected: they are now false statements in a `done` ticket's header). |
## Acceptance criteria

- [x] AC1: The proto declares the new service and RPC, and no free-form text is introduced. Pass bar: `grep -n "service EmbeddingService" proto/csprng/search/v1/search.proto` → exit 0; `grep -n "rpc EmbedQuery(EmbedQueryRequest) returns (EmbedQueryResponse);" proto/csprng/search/v1/search.proto` → exit 0; `awk '/^message EmbedQueryResponse/,/^}/' proto/csprng/search/v1/search.proto | grep -c "repeated float embedding = 1;"` → exit 0 with a count of **1** (anchored on the `EmbedQueryResponse` message — the bare `grep -n "repeated float embedding = 1;"` form only proves that SOME line matches, so a second occurrence elsewhere in the file would keep it green for the wrong reason; the count-of-1 makes the bar fail on that); `awk '/^message EmbedQueryRequest/,/^}/' proto/csprng/search/v1/search.proto | grep -c "StructuredEnvelope envelope = 1;"` → exit 0 with a count of **1** (anchored on the `EmbedQueryRequest` message — the bare `grep -n "StructuredEnvelope envelope = 1;"` form matched the PRE-EXISTING `RetrieveRequest` at `:104` and `SearchRequest` at `:230`, so it was green for the wrong reason); `grep -nE "string (query_text|raw_text|pii_filtered_text|filtered_text|prompt)" proto/csprng/search/v1/search.proto` → exit 1. **Evidence: `## Verification` → *Implementation verification (backend-dev lane) — 2026-10-20*.**
- [x] AC2: The composed `Search` and `Retrieve` RPCs are retained. Pass bar: `grep -n "rpc Search(SearchRequest) returns (SearchResponse);" proto/csprng/search/v1/search.proto` → exit 0; `grep -n "rpc Retrieve(RetrieveRequest) returns (RetrieveResponse);" proto/csprng/search/v1/search.proto` → exit 0. **Evidence: `## Verification` → *Implementation verification (backend-dev lane) — 2026-10-20*.**
- [x] AC3: The response carries a degraded-mode notice field. Pass bar: `grep -n "string notice = 7;" proto/csprng/search/v1/search.proto` → exit 0; `grep -n "bool degraded" proto/csprng/search/v1/search.proto` → exit 0. **Evidence: `## Verification` → *Implementation verification (backend-dev lane) — 2026-10-20*.**
- [x] AC4: The generated Go stubs are current with the proto and the new service is client-only for G. Pass bar: `go build ./apps/core/...` → exit 0; `grep -n "EmbeddingService_EmbedQuery_FullMethodName" apps/core/internal/grpc/pb/csprng/search/v1/search_grpc.pb.go` → exit 0; `rg -n "UnimplementedEmbeddingServiceServer" apps/core/internal --glob '!**/pb/**'` → exit 1 (G must never serve this service — `rg`, not `grep --glob`: GNU `grep` has no `--glob` option and exits 2 on it, so the old `grep -rn … --glob` form could never return the exit 1 this bar requires). **Evidence: `## Verification` → *Implementation verification (backend-dev lane) — 2026-10-20*.**
- [x] AC5: The Python stub set is regenerated and importable. Pass bar: `cd apps/ai && bash scripts/gen-proto.sh && PYTHONPATH=src/gen python3 -c "from csprng.search.v1 import search_pb2, search_pb2_grpc; print(search_pb2.DESCRIPTOR.name)"` → exit 0, printing `csprng/search/v1/search.proto`. **Evidence: `## Verification` → *Implementation verification (backend-dev lane) — 2026-10-20*.**
- [x] AC6: The gateway's search client targets core, not P. Pass bar: `grep -rn "CORE_GRPC_URL" apps/gateway/src/discovery/` → exit 0; `grep -rn "PYTHON_AI\|AI_GRPC\|50053" apps/gateway/src/ apps/gateway/env.example apps/gateway/scripts` → exit 1; and the POSITIVE assertion that the default is core's — `grep -n "localhost:50051" apps/gateway/src/discovery/backends.ts` → exit 0 (the negative bar alone is satisfiable by DELETING the P default and putting no target anywhere). **Evidence: `## Verification` → *Implementation verification (backend-dev lane) — 2026-10-20*.**
- [x] AC7: The gateway type-checks against the regenerated stubs. Pass bar: `cd apps/gateway && npm run proto:generate && npx tsc --noEmit -p tsconfig.app.json` → exit 0. **Evidence: `## Verification` → *Implementation verification (backend-dev lane) — 2026-10-20*.**
- [x] AC8: TKT-106p's AC17 line is reversed to N→G. Pass bar: ``grep -n "^- \[x\] AC17:" docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -F '`N`→`G`' | grep -vF '`N`→`P`'`` → exit 0 (content-anchored, not line-number-anchored: the `sed -n '<line>p'` form exits 0 for ANY file with that many lines and the pins shift whenever TKT-106p's decision-log table grows). **Evidence: `## Verification` → *Implementation verification (backend-dev lane) — 2026-10-20*.**
- [x] AC9: TKT-106p's AC18 line is reversed to G→P. Pass bar: ``grep -n "^- \[x\] AC18:" docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -F '`G`→`P`' | grep -vF '`P`→`G`'`` → exit 0 (content-anchored, for the same reason as AC8). **Evidence: `## Verification` → *Implementation verification (backend-dev lane) — 2026-10-20*.**
- [x] AC10: TKT-106p's decision log records the reversal as a new dated row, and the old row is untouched. Pass bar: `grep -c "^| 2026-10-2" docs/tickets/TKT-106p-search-pipeline-production-wiring.md` → exit 0 with a count of 1 or more; and the pre-existing 2026-10-17 row is byte-identical — pinned as `git diff 226598ba^ 226598ba -- docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -cE "^[+-]\| 2026-10-17 \|"` → prints a count of **0** and exits **1** (grep's no-match exit code; a non-zero exit is the PASS here — the count of 0 is what "byte-identical" means on this bar: the reversal commit added, removed and altered NO 2026-10-17 decision-log row). The bar is anchored on the ROW (`^\| 2026-10-17 \|`), not on the bare date, because the reversal's own new 2026-10-20 row quotes "2026-10-17" in its alternatives cell — a date-anchored grep would report that harmless prose mention as a touched row. **Evidence: `## Verification` → *Implementation verification (backend-dev lane) — 2026-10-20*.**
- [x] AC11: The deadline ceiling is pinned in the ticket, and TKT-106y is named as its owner. Pass bar: `grep -nE "MUST NOT exceed \*\*500 ms\*\*" docs/tickets/TKT-106t-grpc-contract-reorder.md` → exit 0 (the ceiling itself, pinned — the bare `grep -n "500"` form was a vacuous green: it still exits 0 after every `500 ms` is replaced by `800 ms`, because the surviving matches are the ports `50051`/`50053` and the bar's own text); and `grep -n "TKT-106y" docs/tickets/TKT-106t-grpc-contract-reorder.md` → exit 0 (a NAME-PRESENCE check on the owner — it goes red if the owner name is removed). **Evidence: `## Verification` → *Implementation verification (backend-dev lane) — 2026-10-20*.**
- [x] AC12: The ADR-018b pre-implementation gate is recorded. Pass bar: `grep -n "^- \*\*Depends:\*\*" docs/tickets/TKT-106t-grpc-contract-reorder.md` → exit 0 (the header's `Depends:` line — the old `grep -n "Depends:"` form also matched the AC's own line and the Verification block, so deleting the header left it green); `grep -n "^## Prerequisites" docs/tickets/TKT-106t-grpc-contract-reorder.md` → exit 0 (the section heading — the old `grep -n "## Prerequisites"` form matched the AC's own line and the Verification block as well); `awk '/^## Prerequisites/,/^## Plan/' docs/tickets/TKT-106t-grpc-contract-reorder.md | grep -c "NOT blocked by TKT-106u"` → exit 0 with a count of ≥ 1 (the stop line's own wording — the end anchor is `^## Plan`, not `^## `, because an awk range whose start and end patterns both match the same line yields that ONE line and the count would be 0). **Evidence: `## Verification` → *Implementation verification (backend-dev lane) — 2026-10-20*.**
- [x] AC13: The TKT-106p AC5 line is reversed to the P-as-embedding-server form, and its pass bar is the P-side serving bar. Pass bar: `grep -n "^- \[x\] AC5:" docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -F "add_EmbeddingServiceServicer_to_server"` → exit 0 (non-vacuous: the PRE-reversal AC5 line named only `rg -n 'SemanticRetrievalProxy|semantic_retrieval_proxy' …` → exit 0, so this bar exits 1 against the pre-reversal file); and the forbidden half — the same line must NOT carry `rg -n 'SemanticRetrievalProxy|semantic_retrieval_proxy'` as its pass bar — pinned as `grep -n "^- \[x\] AC5:" docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -cF "rg -n 'SemanticRetrievalProxy|semantic_retrieval_proxy'"` → prints a count of **0** and exits **1** (grep's no-match exit code; the non-zero exit is the PASS here — non-vacuous, because the PRE-reversal AC5 line carried exactly that legacy form and this bar would have counted 1 against it). The AC5 line's SECOND bar (`rg -n "SemanticRetrievalProxy" apps/ai/src` → exit 1) is the P→G-deletion assertion; per the boundary rule it is owned by TKT-106t and turns green only when TKT-106z lands. **Evidence: `## Verification` → *Implementation verification (backend-dev lane) — 2026-10-20*.**

## Verification

Commands run and their evidence (the TKT-258 promotion pre-flight, fix lane, 2026-10-20 — the implementer pastes its own outputs at close):

```
# TKT-258 draft-ticket promotion pre-flight — fix lane verification, 2026-10-20

node scripts/gate-doc-integrity.mjs --quiet
→ exit 0
  TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=260  PLACEHOLDER=1  UNDATED=0
  VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
  (HISTORICAL-DISCLOSED rose 258 → 260: the two NEW pre-200 tickets TKT-106y/TKT-106z carry a
   `Priority:` line, which the gate's C11c class reports-only and NEVER blocks — the same class
   TKT-106t, 106u, 106v, 106w and 106x already sit in. L2 mirrors on 376/376 rows.)

node scripts/gate-decision-log-table.mjs
→ exit 1; Decision-log table gate — 17 finding(s), 2 REGRESSION
  The 2 REGRESSIONs are FOREIGN and PRE-EXISTING — another lane's files, reported and NOT repaired here:
    [D2] docs/tickets/TKT-106n-provider-embeddings-ingest-writer.md:110 [REGRESSION] — malformed row: 5 cells vs 4 in header (line 97)
    [D2] docs/tickets/TKT-265-heading-one-per-line-gate.md:78 [REGRESSION] — malformed row: 5 cells vs 4 in header (line 75)
  NO finding names TKT-106t, TKT-106p, TKT-106y or TKT-106z. (The new TKT-106p decision row
  carries its alternation pipes escaped as `\|`, so it counts as 4 cells under this gate's
  escape-aware splitter.)

node scripts/gate-ticket-uniqueness.mjs
→ exit 0
  PASS — 376 ticket files, 271 unique numeric IDs, 0 duplicates
  VERDICT: PASS

node scripts/gate-ticket-scope-clarity.mjs
→ exit 0
  ticket scope-clarity gate — 376 ticket file(s) scanned (28 gated [Created >= 2026-10-15], 348 pre-rule/grandfathered)
  TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=372
  VERDICT: PASS

node scripts/gate-session-stamp-order.mjs
→ exit 0
  TOTAL: 1058 stamps across 47 file(s), 0 violation(s)
  VERDICT: PASS — all session stamps are in chronological order.
  (corpus state only — this lane writes nothing under docs/sessions/; the Supervisor owns the session section)

node scripts/gate-session-stamp-future.mjs
→ exit 0
  TOTALS AHEAD=0 COMPARABLE=1057 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1
  VERDICT: PASS
  (corpus state only — this lane writes nothing under docs/sessions/)

node scripts/gate-audit-placeholder.mjs
→ exit 0
  TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43
  VERDICT: PASS

node scripts/gate-touched-requirement.mjs
→ exit 0
  done-ticket files-touched gate — 376 ticket files scanned
  VERDICT: PASS

# The AC bars that are mechanically checkable at PROMOTION time (no code has landed yet)
sed -n '153p' docs/tickets/TKT-106p-search-pipeline-production-wiring.md → contains `N`→`G`, does NOT contain `N`→`P`   [AC8]
sed -n '154p' docs/tickets/TKT-106p-search-pipeline-production-wiring.md → contains `G`→`P`, does NOT contain `P`→`G`   [AC9]
grep -c "^| 2026-10-2" docs/tickets/TKT-106p-search-pipeline-production-wiring.md → 1, exit 0                       [AC10]
grep -n "500" docs/tickets/TKT-106t-grpc-contract-reorder.md → exit 0; grep -c "TKT-106y" → 20, exit 0              [AC11]
grep -n "Depends:" docs/tickets/TKT-106t-grpc-contract-reorder.md → exit 0 (names TKT-106u);
grep -n "## Prerequisites" docs/tickets/TKT-106t-grpc-contract-reorder.md → exit 0                                  [AC12]

# Go test suite — DELIBERATELY NOT RUN
→ The tree's Go suite is RED on entry for a reason that is OUT OF SCOPE for this ticket
  (another lane's unlanded `graph.GraphName` fix — see `## Risks / open questions`). It was
  not run, and no code was edited to make it green.
```

### Promotion review pass 3 — fix lane verification, 2026-10-20

The settled pass-3 fix set (B1–B15) is applied. Every bar below was run AS WRITTEN against the
working tree at the time of this run; the exit code recorded is the real one. The tree carries
other lanes' uncommitted work (`apps/ai/src/semantic_retrieval_proxy.py`, `apps/ai/src/config.py`,
`apps/core/internal/server/pipeline_wiring.go` and others are dirty), so a bar that reads the
working tree reads that in-flight state — noted per bar where it matters.

```
# ── TKT-106t AC bars (run as written) ───────────────────────────────────────────────────────────
$ awk '/^message EmbedQueryRequest/,/^}/' proto/csprng/search/v1/search.proto | grep -c "StructuredEnvelope envelope = 1;"
  → exit 1 (count 0)                       [AC1, 4th sub-bar — RED: the proto change has not landed]
$ rg -n "UnimplementedEmbeddingServiceServer" apps/core/internal --glob '!**/pb/**'
  → exit 1 (no match)                      [AC4, 3rd bar — GREEN: G does not serve the service]
$ grep -n "^- \[x\] AC17:" docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -F '`N`→`G`' | grep -vF '`N`→`P`'
  → exit 0 (line 153)                      [AC8]
$ grep -n "^- \[x\] AC18:" docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -F '`G`→`P`' | grep -vF '`P`→`G`'
  → exit 0 (line 154)                      [AC9]
$ git diff 226598ba^ 226598ba -- docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -cE "^[+-]\| 2026-10-17 \|"
  → exit 1, count 0                         [AC10, 2nd clause — the reversal touched NO 2026-10-17 row]
$ grep -nE "MUST NOT exceed \*\*500 ms\*\*" docs/tickets/TKT-106t-grpc-contract-reorder.md
  → exit 0 (lines 39 and 88 — the ceiling's own wording, NOT the AC's own line)   [AC11, 1st bar]
$ grep -n "TKT-106y" docs/tickets/TKT-106t-grpc-contract-reorder.md
  → exit 0 (name-presence check; the owner name is present)                       [AC11, 2nd bar]
$ grep -n "^- \*\*Depends:\*\*" docs/tickets/TKT-106t-grpc-contract-reorder.md
  → exit 0 (line 14 — the header line)                                            [AC12, 1st bar]
$ grep -n "^## Prerequisites" docs/tickets/TKT-106t-grpc-contract-reorder.md
  → exit 0 (the section heading)                                                  [AC12, 2nd bar]
$ awk '/^## Prerequisites/,/^## Plan/' docs/tickets/TKT-106t-grpc-contract-reorder.md | grep -c "NOT blocked by TKT-106u"
  → exit 0 (count 1)                                                               [AC12, 3rd bar]
$ grep -n "^- \[x\] AC5:" docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -F "add_EmbeddingServiceServicer_to_server"
  → exit 0 (line 141 — the P-side serving bar is on the AC5 line)                   [AC13, 1st bar]
$ grep -n "^- \[x\] AC5:" docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -cF "rg -n 'SemanticRetrievalProxy|semantic_retrieval_proxy'"
  → exit 1, count 0                        [AC13, forbidden half — the legacy bar is absent]

# ── TKT-106y AC bars (run as written) ───────────────────────────────────────────────────────────
$ rg -n "AI_GRPC_URL" apps/core/internal apps/core/cmd
  → exit 1 (no match)                      [AC2 — RED: the G→P client has not landed]
$ rg -c "func TestSearchDeniesBeforeEmbeddingCall" apps/core/internal/server/ --glob '*_test.go'
  → exit 1 (no match)                      [AC3, Condition 1 — RED: the test does not exist yet]
$ rg -c "func TestEmbedQueryDeadlineWithinCeiling" apps/core/internal/server/ --glob '*_test.go'
  → exit 1 (no match)                      [AC4, Condition 1 — RED: the test does not exist yet]
$ rg -c "func TestSearchDegradesWhenEmbeddingUnavailable" apps/core/internal/server/ --glob '*_test.go'
  → exit 1 (no match)                      [AC6, Condition 1 — RED: the test does not exist yet]
$ rg -c "func TestSearchDegradesWhenAvailabilityDegraded" apps/core/internal/server/ --glob '*_test.go'
  → exit 1 (no match)                      [AC6, Condition 1 — RED: the test does not exist yet]
$ rg -n "query_text|raw_text|pii_filtered_text|filtered_text" apps/core apps/ai/src proto/ --glob '!**/gen/**' --glob '!*_test.go'
  → exit 1 (no match)                      [AC7 — GREEN]

# ── TKT-106z AC2 (run as written) ──────────────────────────────────────────────────────────────
$ rg -n "CORE_GRPC_URL|core_grpc_url|SemanticRetrievalProxy" apps/ai/src
  → exit 0 (7 matches)                     [AC2 — RED, as designed: the P→G direction is still there]

# ── Why the non-vacuity condition was added to the go test bars (TKT-106y AC3/AC4/AC6) ──────────
$ go test ./apps/core/internal/server/ -run TestSearchDegradesWhenEmbeddingUnavailable -count=1
  ok  	github.com/csprng/core/internal/server	0.011s [no tests to run]
  → exit 0
  This is the vacuous green the condition removes: `go test -run <Name>` exits 0 when the
  regex matches NOTHING. The scoped probe above is the ONLY Go command run in this lane — the
  Go SUITE was not run (it is RED on entry for another lane's unlanded `graph.GraphName` fix,
  recorded in `## Risks`), and no code was edited to make anything green.

# ── Gates ────────────────────────────────────────────────────────────────────────────────────────
node scripts/gate-doc-integrity.mjs --quiet
→ exit 0
  TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=260  PLACEHOLDER=1  UNDATED=0
  VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.

node scripts/gate-decision-log-table.mjs
→ exit 1; Decision-log table gate — 17 finding(s), 2 REGRESSION
  The 2 REGRESSIONs are FOREIGN and PRE-EXISTING — another lane's files, reported and NOT repaired here:
    [D2] docs/tickets/TKT-106n-provider-embeddings-ingest-writer.md:110 [REGRESSION] — malformed row: 5 cells vs 4 in header (line 97)
    [D2] docs/tickets/TKT-265-heading-one-per-line-gate.md:78 [REGRESSION] — malformed row: 5 cells vs 4 in header (line 75)
  NO finding names TKT-106t, TKT-106p, TKT-106y or TKT-106z. (An earlier run of this gate in this lane
  DID report TKT-106t:133 — the objections row's legacy-form pattern carried an UNESCAPED pipe; it was
  escaped to `\|` and the gate is clean of TKT-106t findings on the re-run. The finding count is back at
  the pass-1 baseline of 17.)

node scripts/gate-ticket-uniqueness.mjs
→ exit 0
  PASS — 376 ticket files, 271 unique numeric IDs, 0 duplicates
  VERDICT: PASS

node scripts/gate-ticket-scope-clarity.mjs
→ exit 0
  ticket scope-clarity gate — 376 ticket file(s) scanned (28 gated [Created >= 2026-10-15], 348 pre-rule/grandfathered)
  TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=372
  VERDICT: PASS

node scripts/gate-session-stamp-order.mjs
→ exit 0
  TOTAL: 1058 stamps across 47 file(s), 0 violation(s)
  VERDICT: PASS — all session stamps are in chronological order.
  (corpus state only — this lane writes nothing under docs/sessions/; the Supervisor owns the session section)

node scripts/gate-session-stamp-future.mjs
→ exit 0
  TOTALS AHEAD=0 COMPARABLE=1057 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1
  VERDICT: PASS
  (corpus state only — this lane writes nothing under docs/sessions/)

node scripts/gate-audit-placeholder.mjs
→ exit 0
  TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=43
  VERDICT: PASS

node scripts/gate-touched-requirement.mjs
→ exit 0
  done-ticket files-touched gate — 376 ticket files scanned
  VERDICT: PASS
```

### Implementation verification (backend-dev lane) — 2026-10-20

the block above records the pass-1 fix lane's bars; this block supersedes it.

The implementation slice landed in two code commits and one ticket commit:

- `748e8524` — `feat(proto): add the EmbeddingService embedding RPC for the G→P hop` — the proto plus the regenerated COMMITTED Go stubs. The pair spans two scope roots (`proto`, `apps/core`) and carries a recorded `Gate-Override:` reason, because a commit carrying the proto without its stubs (or the stubs without the proto) leaves the committed stubs disagreeing with the committed contract.
- `0cf17182` — `fix(gateway): re-point the discovery search client at core` — the four gateway files.
- the ticket commit itself — this file (its SHA is appended to `## Files touched` by the follow-up row, per that section's own rule).

Every bar below was run AS WRITTEN against the working tree at the time of this run; the exit code recorded is the real one. The tree carries other lanes' uncommitted work, so a bar that reads the working tree reads that in-flight state — noted per bar where it matters.

```
# ── The AC bars, run as written ────────────────────────────────────────────────────────────
$ grep -n "service EmbeddingService" proto/csprng/search/v1/search.proto
  → exit 0 (line 78: `service EmbeddingService {`)                                        [AC1, 1st bar]
$ grep -n "rpc EmbedQuery(EmbedQueryRequest) returns (EmbedQueryResponse);" proto/csprng/search/v1/search.proto
  → exit 0 (line 82)                                                                       [AC1, 2nd bar]
$ awk '/^message EmbedQueryResponse/,/^}/' proto/csprng/search/v1/search.proto | grep -c "repeated float embedding = 1;"
  → exit 0 (count 1)                                                                       [AC1, 3rd bar — re-anchored on the RESPONSE message]
$ awk '/^message EmbedQueryRequest/,/^}/' proto/csprng/search/v1/search.proto | grep -c "StructuredEnvelope envelope = 1;"
  → exit 0 (count 1)                                                                       [AC1, 4th bar]
$ grep -nE "string (query_text|raw_text|pii_filtered_text|filtered_text|prompt)" proto/csprng/search/v1/search.proto
  → exit 1 (no match)                                                                      [AC1, 5th bar]
$ grep -n "rpc Search(SearchRequest) returns (SearchResponse);" proto/csprng/search/v1/search.proto
  → exit 0 (line 62)                                                                       [AC2, 1st bar]
$ grep -n "rpc Retrieve(RetrieveRequest) returns (RetrieveResponse);" proto/csprng/search/v1/search.proto
  → exit 0 (line 26)                                                                       [AC2, 2nd bar]
$ grep -n "string notice = 7;" proto/csprng/search/v1/search.proto
  → exit 0 (line 300)                                                                      [AC3, 1st bar]
$ grep -n "bool degraded" proto/csprng/search/v1/search.proto
  → exit 0 (lines 197 and 288 — `FilterByAvailabilityResponse.degraded` and `SearchResponse.degraded`)  [AC3, 2nd bar]
$ go build ./apps/core/...
  → exit 0                                                                                 [AC4, 1st bar]
$ grep -n "EmbeddingService_EmbedQuery_FullMethodName" apps/core/internal/grpc/pb/csprng/search/v1/search_grpc.pb.go
  → exit 0 (line 340 — `"/csprng.search.v1.EmbeddingService/EmbedQuery"`)                    [AC4, 2nd bar]
$ rg -n "UnimplementedEmbeddingServiceServer" apps/core/internal --glob '!**/pb/**'
  → exit 1 (no match)                                                                      [AC4, 3rd bar — G never serves it]
$ cd apps/ai && bash scripts/gen-proto.sh && PYTHONPATH=src/gen python3 -c "from csprng.search.v1 import search_pb2, search_pb2_grpc; print(search_pb2.DESCRIPTOR.name)"
  → exit 0, printed `csprng/search/v1/search.proto`                                         [AC5]
$ grep -rn "CORE_GRPC_URL" apps/gateway/src/discovery/
  → exit 0 (3 matches — the module doc, the dial chain, the backend log line)               [AC6, 1st bar]
$ grep -rn "PYTHON_AI\|AI_GRPC\|50053" apps/gateway/src/ apps/gateway/env.example apps/gateway/scripts
  → exit 1 (no match)                                                                      [AC6, 2nd bar]
$ grep -n "localhost:50051" apps/gateway/src/discovery/backends.ts
  → exit 0 (line 49 — `export const DEFAULT_CORE_SEARCH_GRPC_URL = 'localhost:50051';`)    [AC6, 3rd bar — the POSITIVE default assertion]
$ cd apps/gateway && npm run proto:generate && npx tsc --noEmit -p tsconfig.app.json
  → exit 0                                                                                 [AC7]
$ grep -n "^- \[x\] AC17:" docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -F '`N`→`G`' | grep -vF '`N`→`P`'
  → exit 0 (line 153)                                                                      [AC8]
$ grep -n "^- \[x\] AC18:" docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -F '`G`→`P`' | grep -vF '`P`→`G`'
  → exit 0 (line 154)                                                                      [AC9]
$ grep -c "^| 2026-10-2" docs/tickets/TKT-106p-search-pipeline-production-wiring.md
  → exit 0 (count 1)                                                                       [AC10, 1st clause]
$ git diff 226598ba^ 226598ba -- docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -cE "^[+-]\| 2026-10-17 \|"
  → exit 1, count 0                                                                        [AC10, 2nd clause — the reversal touched NO 2026-10-17 row]
$ grep -nE "MUST NOT exceed \*\*500 ms\*\*" docs/tickets/TKT-106t-grpc-contract-reorder.md
  → exit 0 (lines 39 and 89 — the ceiling's own wording)                                  [AC11, 1st bar]
$ grep -n "TKT-106y" docs/tickets/TKT-106t-grpc-contract-reorder.md
  → exit 0 (37 matches)                                                                    [AC11, 2nd bar]
$ grep -n "^- \*\*Depends:\*\*" docs/tickets/TKT-106t-grpc-contract-reorder.md
  → exit 0 (line 14 — the header line)                                                      [AC12, 1st bar]
$ grep -n "^## Prerequisites" docs/tickets/TKT-106t-grpc-contract-reorder.md
  → exit 0 (line 103)                                                                      [AC12, 2nd bar]
$ awk '/^## Prerequisites/,/^## Plan/' docs/tickets/TKT-106t-grpc-contract-reorder.md | grep -c "NOT blocked by TKT-106u"
  → exit 0 (count 1)                                                                       [AC12, 3rd bar]
$ grep -n "^- \[x\] AC5:" docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -F "add_EmbeddingServiceServicer_to_server"
  → exit 0 (line 141)                                                                      [AC13, 1st bar]
$ grep -n "^- \[x\] AC5:" docs/tickets/TKT-106p-search-pipeline-production-wiring.md | grep -cF "rg -n 'SemanticRetrievalProxy|semantic_retrieval_proxy'"
  → exit 1, count 0                                                                        [AC13, forbidden half — the legacy bar is absent]

# ── buf lint / build / breaking on THIS delta ───────────────────────────────────────────────
$ cd proto && buf build
  → exit 0
$ cd proto && buf lint
  → exit 100 — 12 findings, BYTE-IDENTICAL to the pristine proto's lint output (diff of the two
    outputs is EMPTY). The one search.proto finding is the PRE-EXISTING
    `csprng/search/v1/search.proto:18:9:Service name "SemanticRetrieval" should be suffixed with
    "Service".` — `EmbeddingService` adds NO new finding.
$ buf breaking proto --against <baseline image>      # the baseline image = `buf build` of the PRISTINE proto
  → exit 0 — the delta is NOT breaking under buf's FILE ruleset.
  NOTE: the brief's `cd apps/core && buf build` form does NOT work — apps/core carries no
  buf.yaml, so buf treats it as an empty module and exits 100 with
  `Module "path: "." had no .proto files"`. The working form is `cd proto && buf build` (exit 0).

# ── The three stub regenerations ───────────────────────────────────────────────────────────
$ cd apps/core && make proto
  → exit 0 — `buf generate --template buf.gen.yaml`. The COMMITTED Go stubs changed:
    search.pb.go (+180/-… ) and search_grpc.pb.go — 308 insertions, 28 deletions across the two
    files; the Go diff IS in commit 748e8524 and is the reviewable artefact.
$ cd apps/gateway && npm run proto:generate
  → exit 0 — the TypeScript stub set (apps/gateway/src/proto/, GITIGNORED per
    apps/gateway/.gitignore:3). Verified present: `EmbeddingServiceClient`,
    `EmbeddingServiceController`, `EmbeddingServiceControllerMethods`,
    `EMBEDDING_SERVICE_NAME = "EmbeddingService"`, and the `EmbedQueryRequest` /
    `EmbedQueryResponse` interfaces. Nothing appears in the diff, by design.
$ bash apps/ai/scripts/gen-proto.sh
  → exit 0 — the Python stub set (apps/ai/src/gen/, GITIGNORED per apps/ai/.gitignore:5).
    Verified present: `EmbeddingServiceStub`, `EmbeddingServiceServicer`,
    `add_EmbeddingServiceServicer_to_server`, and the
    '/csprng.search.v1.EmbeddingService/EmbedQuery' route. Nothing appears in the diff, by design.

# ── The Go QA gate — RED ON ENTRY, FOR A FOREIGN REASON ────────────────────────────────────
$ go vet ./apps/core/...
  → exit 0 — CLEAN.
$ go test ./apps/core/... -coverprofile=coverage.out
  → exit 1 — RED. 26 red functions across 10 packages. The five the ticket names are all present:
      apps/core/internal/graph:      TestGraphName
      apps/core/internal/enrich:     TestGraphNameFromTenantContextOnly
                                     TestCallerSuppliedGraphNameRejected
      apps/core/internal/pipeline:   TestTenantScoping
                                     TestRunThreadsTenantContextToEveryStage
    The first four are the `graph.GraphName` naming regression from `fcc69ad9`; the fifth is the
    separate `a5fce267` fixture/assertion mismatch. The other 21 reds are other lanes' slices
    (RLS venue tests refuse to run with no venue named, s5campaign, s5split, authz, models,
    journey, server). NONE of them is this slice's change: this slice touched the proto, the
    GENERATED stubs, and four gateway files — no Go hand-written code. NO code outside this
    slice was edited to make anything green.
$ go test ./apps/core/internal/graph/... ./apps/core/internal/enrich/... ./apps/core/internal/pipeline/...
  → exit 1 — the ticket's scoped command, red-laning exactly the five functions above.
$ go tool cover -func=coverage.out
  → total: (statements) 55.7%
  Per-package (internal/ only; cmd/ is exempt per the ticket):
    internal/ packages: 35   below the 60% floor: 11
    internal/ AGGREGATE: 59.87% (11184/18679)
    The package this slice touches: internal/grpc/pb/csprng/search/v1 — 0.00% (0/460 stmts).
    That is a GENERATED stub package with NO test file anywhere under apps/core/internal/grpc/pb,
    so it was 0.00% BEFORE this change and is 0.00% after — this slice moves NO package across
    the 60% floor. The 11 packages below the floor are the 7 generated pb packages (all 0.00%,
    all pre-existing) plus internal/s5campaign, internal/s5split, internal/audit/relay and
    internal/testvenue — other lanes' slices, untouched here.

# ── The gateway and Python gates ───────────────────────────────────────────────────────────
$ cd apps/gateway && npx jest
  → exit 1 — 3 failed, 180 passed (183 total); 1 failed suite, 8 passed.
    THE FAILURE IS FOREIGN AND PRE-EXISTING AT HEAD: src/auth/auth.controller.spec.ts expects
    `body['token']` to be base64url, while apps/gateway/src/auth/auth.controller.ts:61 at HEAD
    ships `token: token.token.toString(), //.toString('base64url'),` — the encoding is commented
    out. That file is not dirty in this tree and the spec imports nothing from discovery, so the
    failure is not this slice's. The discovery suite itself is GREEN: `npx jest src/discovery`
    → 1 passed suite, 25 passed, 25 total.
$ cd apps/gateway && npx tsc --noEmit -p tsconfig.app.json
  → exit 0
$ cd apps/ai && python -m pytest -q
  → exit 1 — 1 failed, 55 passed.
    THE FAILURE IS FOREIGN: apps/ai/src/config.py (dirty — another lane's slice, NOT this
    ticket's) changed the default `core_grpc_url` from `localhost:50052` to `localhost:50051`,
    while apps/ai/tests/test_ai_server.py:461 still asserts the old default. `apps/ai/**` is
    TKT-106z's scope; nothing there was edited here.

# ── The doc-integrity and companion gates ───────────────────────────────────────────────────
node scripts/gate-doc-integrity.mjs --quiet
→ exit 1
  TOTALS  REGRESSION=2  HISTORICAL-DISCLOSED=260  PLACEHOLDER=1  UNDATED=0
  VERDICT: FAIL — 2 REGRESSION-class finding(s).
  BOTH REGRESSIONs are FOREIGN and are NOT this slice's:
    [L2/C4] docs/tickets/TKT-280-coturn-infra-only-deploy.md:1 — ticket file has no row in
            docs/tickets/README.md
    [L2/C6] docs/tickets/TKT-280-coturn-infra-only-deploy.md:1 — ticket file is orphaned
  NEITHER names TKT-106t. TKT-280 was cut and closed by another lane (commits 20c82197,
  aa4e163c). Left untouched — the ticket index is the PM's, and this lane does not own it.

node scripts/gate-decision-log-table.mjs
→ exit 1; Decision-log table gate — 17 finding(s), 2 REGRESSION
  The 2 REGRESSIONs are FOREIGN and PRE-EXISTING — another lane's files, reported and NOT repaired here:
    [D2] docs/tickets/TKT-106n-provider-embeddings-ingest-writer.md:110 [REGRESSION] — malformed row: 5 cells vs 4 in header (line 97)
    [D2] docs/tickets/TKT-265-heading-one-per-line-gate.md:78 [REGRESSION] — malformed row: 5 cells vs 4 in header (line 75)
  NO finding names TKT-106t (the implementation's own decision row was checked for its cell
  count — 4 escape-aware cells).

node scripts/gate-ticket-uniqueness.mjs
→ exit 0
  PASS — 377 ticket files, 272 unique numeric IDs, 0 duplicates
  VERDICT: PASS

node scripts/gate-ticket-scope-clarity.mjs
→ exit 0
  ticket scope-clarity gate — 377 ticket file(s) scanned (29 gated [Created >= 2026-10-15], 348 pre-rule/grandfathered)
  TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=372
  VERDICT: PASS

node scripts/gate-session-stamp-order.mjs
→ exit 0
  TOTAL: 1059 stamps across 47 file(s), 0 violation(s)
  VERDICT: PASS — all session stamps are in chronological order.
  (corpus state only — this lane writes nothing under docs/sessions/; the Supervisor owns the session section)

node scripts/gate-session-stamp-future.mjs
→ exit 0
  TOTALS AHEAD=0 COMPARABLE=1058 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1
  VERDICT: PASS
  (corpus state only — this lane writes nothing under docs/sessions/)
```

## Files touched (TKT-106t)

One row per file, with the commit that introduced it. The section is append-only: a superseding row is added, never a rewrite. The promotion commit's SHA is filled in by a follow-up appended row once it lands.

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-106t-grpc-contract-reorder.md` | The promotion commit — the R1–R5 rulings and the F1–F22 fix set applied, `Status: draft` → `open`, the AC list replaced by AC1–AC12, and the two new tickets cut | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/TKT-106y-adr018b-g-side-reorder.md` | New — the G-side reorder slice (authz gate, G→P embed client, local ANN, deadline, degraded path) | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/TKT-106z-adr018b-p-side-embedding-service.md` | New — the P-side slice (serve `EmbeddingService`, delete the P→G direction) | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/README.md` | The index mirror — TKT-106t's row `draft` → `open` and its tags cell reordered; two new rows for TKT-106y and TKT-106z | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/TKT-106-search-pipeline-implementation.md` | The parent's `Sub-tickets:` line — TKT-106y and TKT-106z appended | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/TKT-106p-search-pipeline-production-wiring.md` | The AC17/AC18/AC5 reversal (prose + pass bars) and the new dated decision-log row | `226598baffdaae26d0d9e7028237c3ba0b6f315c` |
| `docs/tickets/TKT-106t-grpc-contract-reorder.md` | **SUPERSEDES the TKT-106t row above** (append-only: that row is left standing as the record of the promotion, not edited). The fix lane's promotion commit landed — the R1–R5 rulings and the F1–F22 fix set applied, `Status: draft` → `open`, the AC list replaced by AC1–AC12 with command-based bars, the `## Prerequisites` stop line, the roster, the `## Files touched` section itself, and the `## Audit` promotion row | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/TKT-106y-adr018b-g-side-reorder.md` | **SUPERSEDES the TKT-106y row above.** New — the G-side reorder slice (authz gate, G→P embed client, local ANN, deadline, degraded path) | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/TKT-106z-adr018b-p-side-embedding-service.md` | **SUPERSEDES the TKT-106z row above.** New — the P-side slice (serve `EmbeddingService`, delete the P→G direction) | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/README.md` | **SUPERSEDES the README row above.** The index mirror — TKT-106t's row `draft` → `open` and its tags cell reordered; two new rows for TKT-106y and TKT-106z | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/TKT-106-search-pipeline-implementation.md` | **SUPERSEDES the parent row above.** The parent's `Sub-tickets:` line — TKT-106y and TKT-106z appended | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/TKT-106p-search-pipeline-production-wiring.md` | **SUPERSEDES the TKT-106p row above.** The AC17/AC18/AC5 reversal (prose AND pass bars), the role-fulfilment paragraph at the old `:52`, the Plan step at the old `:100`, the new dated TKT-106p decision-log row (the 2026-10-17 row left byte-identical), and the new dated `## Verification` subsection — the close-evidence labels at the old `:223`/`:226` deliberately NOT relabelled | `226598baffdaae26d0d9e7028237c3ba0b6f315c` |
| `docs/tickets/TKT-106t-grpc-contract-reorder.md` | The superseding rows that recorded the landed SHAs | `28c77fc2ecc9eeb7c9fc5b38fd3d637fa8a8ba99` |
| `proto/csprng/search/v1/search.proto` | The `EmbeddingService` contract — the new service with `rpc EmbedQuery`, the `EmbedQueryRequest`/`EmbedQueryResponse` messages (envelope-only request, no tenant field, no free-form text), `SearchResponse.notice = 7`, and the rewritten `rpc Search` comment (N calls `Search` on G; G calls P for the embedding) | `748e852461e0f25f29924b90e36c6bcf61675626` |
| `apps/core/internal/grpc/pb/csprng/search/v1/search.pb.go` | The regenerated COMMITTED Go stubs — the two new messages and the `SearchResponse.notice` field. The generated diff IS the reviewable artefact | `748e852461e0f25f29924b90e36c6bcf61675626` |
| `apps/core/internal/grpc/pb/csprng/search/v1/search_grpc.pb.go` | The regenerated COMMITTED Go gRPC stubs — `EmbeddingServiceClient`, `EmbeddingServiceServer`, `UnimplementedEmbeddingServiceServer` and the `/csprng.search.v1.EmbeddingService/EmbedQuery` route | `748e852461e0f25f29924b90e36c6bcf61675626` |
| `apps/gateway/src/discovery/discovery.module.ts` | The dial chain re-pointed at core — `process.env.SEARCH_GRPC_URL` → `process.env.CORE_GRPC_URL` → `DEFAULT_CORE_SEARCH_GRPC_URL` — and the module doc corrected (it described P as the target) | `0cf171829e180474da4a1574b3563008010a39f7` |
| `apps/gateway/src/discovery/backends.ts` | The default constant renamed `DEFAULT_SEARCH_GRPC_URL` → `DEFAULT_CORE_SEARCH_GRPC_URL` with the value `localhost:50051`, the backend log line re-pointed, and the stale P-as-target doc comments and downstream-error labels corrected. The other lane's DEBUG-log hunk in this file was NOT staged and is NOT in the commit | `0cf171829e180474da4a1574b3563008010a39f7` |
| `apps/gateway/env.example` | The P default `AI_GRPC_URL=localhost:50053` removed and `SEARCH_GRPC_URL=localhost:50051` added under the Core Service block | `0cf171829e180474da4a1574b3563008010a39f7` |
| `apps/gateway/scripts/dev.sh` | The two search endpoints re-pointed from `:50053` (P) to `:50051` (core). The `SEARCH_GRPC_URL` knob itself did NOT exist at HEAD — it is another lane's uncommitted addition — so this commit lands the knob WITH its target already corrected to core; leaving it uncommitted would have left the file aimed at the retired P endpoint and failed this ticket's own AC6 | `0cf171829e180474da4a1574b3563008010a39f7` |
| `docs/tickets/TKT-106t-grpc-contract-reorder.md` | **SUPERSEDES the TKT-106t row above** (append-only: that row is left standing as the record of the implementation commit). The implementation commit landed — AC1–AC13 ticked with the real output of every bar, the new dated `## Verification` subsection, the implementation decision-log row, the seven `## Files touched` rows above, and the `## Audit` row | `a582d25eb4303fdaca7c6d648ae429e52d6dda34` |
| `docs/tickets/TKT-106t-grpc-contract-reorder.md` | The pass-2 fix set — the seven TKT-258 pass-2 blockers landed (the `rg --glob` served-surface bar, the 500 ms ceiling bar, AC12's three content-anchored bars, the `**Depends:**` header rewrite plus the "WHY THE SPLIT IS SAFE" bullet, AC8/AC9's content-anchored greps, TKT-106z's full-deletion scope, and the notice-source ruling) plus the non-blocking items (AC13 for the TKT-106p AC5 reversal, AC1's re-anchored 4th sub-bar, AC10's pinned byte-identity command, TKT-106y/106z P2 to P3 with dated rows, the `## Files touched` row for `28c77fc2`, the pass-2 lanes in the roster, the `search.proto:53` to `:52` citation, the red-suite count corrected to 5, and TKT-106y's AC7 test-file exclusion) | `57717735363a43bdbb4e9b8f44e0cfe2c1c0cbde` |
| `docs/tickets/README.md` | The pass-2 index hunk — the TKT-106y and TKT-106z index rows' priority cells corrected P2 to P3, landed with the pass-2 fix set | `57717735363a43bdbb4e9b8f44e0cfe2c1c0cbde` |
| `docs/tickets/TKT-106y-adr018b-g-side-reorder.md` | The pass-2 fix hunk to the cut sibling — the blockers that touch this ticket's boundary (TKT-106y's AC6 now asserting BOTH degraded causes carry a notice, AC7's bar scoped to non-test files, the deadline-ceiling owner, the notice-source ruling, and the P2 to P3 level correction) | `57717735363a43bdbb4e9b8f44e0cfe2c1c0cbde` |
| `docs/tickets/TKT-106z-adr018b-p-side-embedding-service.md` | The pass-2 fix hunk to the cut sibling — the blockers that touch this ticket's boundary (the P-to-G DELETION widened to the whole `SemanticRetrievalProxy` module, the TKT-106p AC5 bar's owner, the deadline-ceiling owner, and the P2 to P3 level correction) | `57717735363a43bdbb4e9b8f44e0cfe2c1c0cbde` |
| `docs/tickets/TKT-106t-grpc-contract-reorder.md` | The pass-3 ACCEPT decision row and the two superseded `## Risks` bullets — the TKT-258 loop's exit criterion (a dated ACCEPT from both lanes) recorded, and the ADR-018b acceptance provenance (the user's confirmation, commit `1c16ce21`) added | `e9c33cc468e0fc0095cceb187da1fb0d9bf829ee` |
| `docs/tickets/TKT-106t-grpc-contract-reorder.md` | The pass-3 decision row's cell-count and table-position fix — the row's alternation pipes escaped so the escape-aware splitter counts 4 cells, and the row made contiguous with its table | `8bfa3722ac2a355758fac1818d4be83cf80186c8` |
| `docs/tickets/TKT-106t-grpc-contract-reorder.md` | The implementation commit's SHA row — the follow-up row that carries the implementation commit's SHA into this table once that commit landed | `bfae2b0c0ade463b634fdacecbc901922a1f3635` |
| `docs/tickets/TKT-106t-grpc-contract-reorder.md` | The doc-integrity gate row — the FINAL gate's `## Audit` row, appended immediately above the lead's close-verdict row | `7a5df038c7ee4199f9ea8d4dfcd77f53065b0b41` |
| `apps/ai/src/gen/` | **NOT COMMITTED — a gitignored per-runtime artefact.** The Python stub set regenerated from the proto change in `748e8524` by `bash apps/ai/scripts/gen-proto.sh` (exit 0) and verified importable (`PYTHONPATH=src/gen python3 -c "from csprng.search.v1 import search_pb2, search_pb2_grpc; print(search_pb2.DESCRIPTOR.name)"` → exit 0, printing `csprng/search/v1/search.proto`), with `EmbeddingServiceStub`, `EmbeddingServiceServicer`, `add_EmbeddingServiceServicer_to_server` and the `/csprng.search.v1.EmbeddingService/EmbedQuery` route present. **It is gitignored per `apps/ai/.gitignore:5`, so it is regenerated locally and NEVER committed — there is no commit SHA for it, by design, and a reviewer looking for a Python regeneration diff will not find one** | not committed — a gitignored per-runtime artefact (verified locally, never committed) |
| `apps/gateway/src/proto/` | **NOT COMMITTED — a gitignored per-runtime artefact.** The TypeScript stub set regenerated from the proto change in `748e8524` by `cd apps/gateway && npm run proto:generate` (exit 0) and verified present (`EmbeddingServiceClient`, `EmbeddingServiceController`, `EmbeddingServiceControllerMethods`, `EMBEDDING_SERVICE_NAME` and the `EmbedQueryRequest`/`EmbedQueryResponse` interfaces), with the gateway type-checking against it (`npx tsc --noEmit -p tsconfig.app.json` → exit 0). **It is gitignored per `apps/gateway/.gitignore:3`, so it is regenerated locally and NEVER committed — there is no commit SHA for it, by design, and a reviewer looking for a TypeScript regeneration diff will not find one** | not committed — a gitignored per-runtime artefact (verified locally, never committed) |
| `docs/tickets/README.md` | **SUPERSEDES the README rows above.** The index row's status cell `open` → `done` — the ONLY cell of that row this close changes; no other cell of it moves | this close commit — a commit cannot cite its own SHA; its SHA is recorded by the Supervisor in `docs/sessions/2026-10-20.md` |
| `docs/tickets/TKT-106t-grpc-contract-reorder.md` | **SUPERSEDES the TKT-106t rows above.** The close act — the close-verdict `## Audit` row (immediately below `devops-qa`'s doc-integrity row), the `Status: open` → `done` flip, the roster's `closer:` entry, and the `## Files touched` SHA-cell fills and the superseding rows | this close commit — a commit cannot cite its own SHA; its SHA is recorded by the Supervisor in `docs/sessions/2026-10-20.md` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-20 | project-manager (fix lane) | Promotion review pass 1 → fix lane: the settled rulings R1–R5 and the fix set F1–F22 applied; the ticket promoted `draft` → `open` | Pass 1 returned HOLD on both lanes (technical lane `backend-lead`, grade **D**; lifecycle lane `devops-qa`, grade **C**) — both below the B− floor. The findings are landed as R1–R5 and F1–F22 in the decision log; the two new implementation tickets (TKT-106y, TKT-106z) are cut; the AC list is replaced by AC1–AC12 with command-based bars. **DEPLOYMENT CONSTRAINT (recorded here per R4/F22): from TKT-106t's close until TKT-106y + TKT-106z close, the pipeline is NOT DEPLOYABLE — the gateway dials G, G has no embed client yet, and G's `Retrieve` rejects an empty embedding. TKT-106t's close is a contract milestone, NOT a release; the family (TKT-106t + TKT-106y + TKT-106z) is one release unit. TKT-106t closes on its OWN ACs — its close is NOT conditioned on another ticket's future state.** |
| 2026-10-20 | project-manager (fix lane) | Promotion review pass 2 → fix lane: the settled pass-3 fix set B1–B15 applied | Pass 2 returned HOLD on both lanes (technical lane `backend-lead`, grade **B**; lifecycle lane `devops-qa`, grade **C+**) — both above the B− floor, so the HOLD was caused by concrete bar-form and metadata defects, not by a structural failure. The findings are landed as the settled pass-3 fix set in the decision log: the AC bars are content-anchored and non-vacuous, the `**Depends:**` header states the gate's TRUE status, `## Prerequisites` records why the split is safe, AC13 covers the TKT-106p AC5 reversal, TKT-106y and TKT-106z are re-levelled P2 → P3 with their own dated rows, the `## Files touched` table names the commit that wrote it, and the roster names the pass-2 lanes. Gates: doc-integrity exit 0 with REGRESSION=0; decision-log table — NO finding names TKT-106t, TKT-106y or TKT-106z (the 2 REGRESSIONs are foreign and pre-existing); ticket uniqueness, scope-clarity, audit-placeholder, touched-requirement, session-stamp-order and session-stamp-future all PASS. **The Go suite was NOT run** (RED on entry for another lane's unlanded fix) and **no code was edited**. **TKT-106t stays `open`** — the pass-1 promotion decision is not re-litigated here; this pass lands the review blockers and the ticket goes to pass 3 of the TKT-258 loop. **DEPLOYMENT CONSTRAINT (unchanged, per R4/F22): from TKT-106t's close until TKT-106y + TKT-106z close, the pipeline is NOT DEPLOYABLE — the family is one release unit and TKT-106t closes on its OWN ACs.** |
| 2026-10-20 | backend-dev (implementer) | Implementation + QA gate: the AC bars (AC1–AC13), `buf build` / `buf lint` / `buf breaking`, the three stub regenerations, `go vet ./apps/core/...`, `go test ./apps/core/...` with coverage, `npx jest`, `npx tsc --noEmit -p tsconfig.app.json`, `python -m pytest -q`, and the doc gates | **AC1–AC13 ALL GREEN** — every bar was run as written and every exit code recorded; the outputs are in `## Verification` → *Implementation verification (backend-dev lane) — 2026-10-20*. `buf build` exit 0; `buf lint` output BYTE-IDENTICAL to the pristine proto's (no new finding — `EmbeddingService` is lint-clean); `buf breaking` exit 0 (not breaking under the FILE ruleset). **`go vet ./apps/core/...` exit 0 — CLEAN.** `go test ./apps/core/...` exit 1 — **RED ON ENTRY FOR A FOREIGN REASON**: 26 red functions across 10 packages, including the five the ticket names (`TestGraphName`, `TestGraphNameFromTenantContextOnly`, `TestCallerSuppliedGraphNameRejected`, `TestTenantScoping` — the `fcc69ad9` naming regression — and `TestRunThreadsTenantContextToEveryStage` — the separate `a5fce267` mismatch). This slice touched the proto, the GENERATED stubs and four gateway files — no hand-written Go — so none of the reds is implicated, and **no code outside this slice was edited to make anything green**. Coverage: `go tool cover -func=coverage.out` total **55.7%**; the `internal/` aggregate **59.87%** (11184/18679) over 35 packages with 11 below the 60% floor — the package this slice touches (`internal/grpc/pb/csprng/search/v1`, GENERATED, with no test file anywhere under `apps/core/internal/grpc/pb`) was **0.00% before and 0.00% after**, so NO package moved across the floor. `npx jest` exit 1 — 3 red in `src/auth/auth.controller.spec.ts`, **FOREIGN and PRE-EXISTING AT HEAD** (the base64url framing is commented out in the committed `apps/gateway/src/auth/auth.controller.ts:61`); the discovery suite itself is GREEN (25/25). `npx tsc --noEmit -p tsconfig.app.json` exit 0. `python -m pytest -q` exit 1 — 1 red, **FOREIGN** (another lane's uncommitted `apps/ai/src/config.py` default change against the committed test); `apps/ai/**` is TKT-106z's scope and was not touched. `node scripts/gate-doc-integrity.mjs --quiet` exit 1 with `REGRESSION=2` — **both L2 findings name the un-indexed `docs/tickets/TKT-280-coturn-infra-only-deploy.md` (another lane's ticket) and NEITHER names TKT-106t**; the decision-log table gate's 2 REGRESSIONs are the foreign `TKT-106n:110` and `TKT-265:78`, and **NO finding names TKT-106t**. ticket-uniqueness, ticket-scope-clarity, session-stamp-order and session-stamp-future all exit 0. **THE CLOSE IS THE TEAM LEAD'S** — this ticket stays `open`; the implementer does not flip `Status`. |
| 2026-10-20 | devops-qa | **Doc-integrity gate — the FINAL gate, read-only** — `node scripts/gate-doc-integrity.mjs --quiet` | **Exit 0.** `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=260  PLACEHOLDER=1  UNDATED=0` — `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` The gate certifies that this ticket's lifecycle record — its `## Audit` table, its decision log, its acceptance-criteria section and its index row — carries **no REGRESSION-class defect**: **no REGRESSION-class finding names TKT-106t or TKT-106u.** The only finding that names this ticket is `[L6/C11c] docs/tickets/TKT-106t-grpc-contract-reorder.md:6` — a HISTORICAL-DISCLOSED pre-200 ticket carrying `- **Priority:** P3`, the same class the whole TKT-106 family sits in and the class already disclosed for TKT-106u; that class NEVER blocks, so it is reported, NOT fixed. **The corpus is GREEN on re-run, and the implementer's Go QA-gate disclosure is reconciled:** the tree was RED on entry for a FOREIGN reason — the `graph.GraphName` regression from the ADR-018b cut commit `fcc69ad9`, since fixed by `8f92a299` — and the last committed-tree Go red, `TestRunThreadsTenantContextToEveryStage` (from `a5fce267`'s consumer-id removal), was reconciled in `4156f23b`; **no REGRESSION-class finding arises from either.** The gate is READ-ONLY and was **not** used to normalise history — it wrote nothing under `docs/`, and its 260 HISTORICAL-DISCLOSED findings were reported, never rewritten. **This row sits immediately above the team lead's close-verdict row** (Plan step 8, a separate commit); the ticket's `Status` flip and its `## Files touched` SHA cells are the lead's to land, not this lane's. |
| 2026-10-20 | backend-lead (team lead — close-out) | **Lead close-out (Plan step 8) — the AC re-verification, the commit inventory, the close-time QA leg re-run and the close-time gate re-run.** | **THE VERDICT: CLOSED — `Status: done`.** **ACs:** `grep -cE "^- \[x\] AC" docs/tickets/TKT-106t-grpc-contract-reorder.md` → **13** (exit 0); `grep -cE "^- \[ \] AC" …` → **0** (exit 1 — grep's no-match code; the non-zero exit is the PASS here). **All 13 ACs are ticked, and every one of their bars was run and observed by the implementer** — the evidence is the implementer's `## Audit` row (`backend-dev`, 2026-10-20) and the `## Verification` block → *Implementation verification (backend-dev lane) — 2026-10-20*; this row CITES that evidence and does not restate a run it did not perform. **Plan step 4's annotation is honoured and verified: the TKT-106p AC17/AC18/AC5 reversal IS present as annotated — `226598ba` is a landed commit (`git cat-file -t` → `commit`) and the reversed bars re-run green at close time (AC8 bar exit 0 at TKT-106p:155, AC9 bar exit 0 at :156, AC13 bar exit 0 at :143, and the TKT-106p decision log's dated-row count → 3 rows, exit 0).** **EVERY CONTENT COMMIT LANDED — each SHA verified with `git cat-file -t` → `commit`:** the promotion `c209c81f` (the R1–R5 rulings, the AC1–AC13 rewrite, the TKT-106y/106z cuts); the TKT-106p reversal `226598ba`; the files-touched SHA rows `28c77fc2`; the pass-2 fix `57717735`; the pass-3 decision row `e9c33cc4`; its cell-count fix `8bfa3722`; the implementation `748e8524` (the proto plus the COMMITTED Go stubs); the gateway reversal `0cf17182`; the AC ticks and evidence `a582d25e`; its files-touched SHA row `bfae2b0c`; and the doc-integrity row `7a5df038`. The Supervisor's session records `74fa8482` (the promotion pre-flight) and `cdaf2cc7` (the implementation landing) are session logs, not content commits. **THIS CLOSE COMMIT CANNOT NAME ITSELF** — a commit cannot cite its own SHA — so its SHA is recorded by the Supervisor in `docs/sessions/2026-10-20.md`, and **no `pending` cell is left in its place.** **THE QA STATE, precisely, and WITHOUT a corpus-wide green claim.** **THIS TICKET'S OWN SCOPE IS GREEN — every command below was run by the team lead at close time, 2026-10-20, and the exit code is the observed one:** `go build ./apps/core/...` exit 0; `go vet ./apps/core/...` exit 0; `cd apps/gateway && npx tsc --noEmit -p tsconfig.app.json` exit 0; `cd apps/gateway && npx jest src/discovery` exit 0 (1 suite passed, 25 of 25 tests passed); `cd apps/ai && PYTHONPATH=src/gen python3 -c "from csprng.search.v1 import search_pb2, search_pb2_grpc; print(search_pb2.DESCRIPTOR.name)"` exit 0, printing `csprng/search/v1/search.proto`; `cd proto && buf build` exit 0; `buf lint` exit 100 with 12 findings — 8 in `csprng/rtc/v1/group.proto`, 3 in `csprng/rtc/v1/rtc.proto` and 1 at `csprng/search/v1/search.proto:18:9` — **every one PRE-EXISTING, and `EmbeddingService` adds NO new finding**; and `buf breaking --against` the pristine image built from `748e8524^` exit 0 (the delta is not breaking under buf's FILE ruleset). **THE TICKET'S OWN SCOPED GO COMMAND IS GREEN:** `go test ./apps/core/internal/graph/... ./apps/core/internal/enrich/... ./apps/core/internal/pipeline/... -count=1` exit 0, all three packages `ok`. **THE CORPUS-WIDE GO LEG IS RED, and no red in it is this slice's:** `go test ./apps/core/... -count=1` with the sanctioned venue exported (`CSPRNG_RLS_TEST_DATABASE_URL` → the scratch Postgres on port **15432**, never 5432) → exit 1 with **7 red packages and 17 red functions**, each attributed outside this ticket: `internal/authz` `TestMintDemoAC10` (another lane's NEW UNCOMMITTED test in `apps/core/internal/authz/mint_test.go`; the failure is `authz: invalid claims: token expired`); `internal/db`'s 4 RLS tests, `internal/s5campaign`'s 7 and `internal/s5split`'s 4 (all refused to run because the destructive-chain consent arm `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1` is not set); `internal/models` `TestQualifiedTenantTableNames` (another lane's UNCOMMITTED `apps/core/internal/models/tenant.go`, which moves `ProviderEmbeddings` to the front of `TenantModels()` and shifts the expected order) and `TestBookingSlotExclusionOnTemplateWhenChainApplied` (an integration test needing a migrated DB); `internal/journey` `TestBunAdapterIntegration` (needs a migrated DB — `relation "tenants" does not exist`); and `internal/server` `TestNewAutoMigrateTempDirIsEphemeral` (a temp-dir cleanup failure in this environment). **This slice's change is the proto, the GENERATED Go stubs and four gateway files — it touches NO hand-written Go — so none of these reds is implicated, and no code outside this slice was edited to make anything green.** **THE TWO COMMITTED-TREE REDS THAT EXISTED AT IMPLEMENTATION TIME ARE FIXED:** the `graph.GraphName` regression from the ADR-018b cut `fcc69ad9` by `8f92a299`, and `TestRunThreadsTenantContextToEveryStage` from `a5fce267`'s consumer-id removal by `4156f23b` — both confirmed green by the team lead's own scoped run above. **THE GATEWAY'S FULL JEST LEG IS RED AT 3 PRE-EXISTING HEAD FAILURES:** `cd apps/gateway && npx jest` → exit 1, **3 failed and 180 passed of 183**, 1 failed suite and 8 passed — the 3 are in `src/auth/auth.controller.spec.ts`, whose base64url token expectation is contradicted by the committed `apps/gateway/src/auth/auth.controller.ts:61` (`token: token.token.toString(), //.toString('base64url'),`); **neither the spec nor the controller is dirty in this tree, so the failure is PRE-EXISTING AT HEAD and unrelated to this slice**, and the discovery suite this ticket owns is 25 of 25 green. **THIS IS THEREFORE A SCOPED GREEN, NOT A CORPUS-WIDE GREEN: the residual corpus reds are named above with their owners and are NOT this ticket's to fix.** **THE CLOSE-TIME GATE RE-RUN (the lead's, after these edits):** `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `REGRESSION=0`, `HISTORICAL-DISCLOSED=260`; `node scripts/gate-decision-log-table.mjs` → exit 1 with exactly 2 FOREIGN, PRE-EXISTING REGRESSIONs (`TKT-106n:110`, `TKT-265:78`) and **no finding names TKT-106t** — reported here and NOT repaired (they are other lanes' tickets); `gate-ticket-uniqueness`, `gate-ticket-scope-clarity`, `gate-audit-placeholder`, `gate-touched-requirement`, `gate-session-stamp-order`, `gate-session-stamp-future` → all `VERDICT: PASS`, exit 0. **THE DEPLOYMENT CONSTRAINT STANDS AND IS REPEATED HERE: from this ticket's close until TKT-106y AND TKT-106z close, the pipeline is NOT DEPLOYABLE — the gateway dials G, G has no embed client yet, and G's `Retrieve` rejects the empty embedding. THIS CLOSE IS A CONTRACT MILESTONE, NOT A RELEASE, and the family (TKT-106t + TKT-106y + TKT-106z) is ONE RELEASE UNIT.** **THE ROLE FACT, stated honestly: the implementer was `backend-dev` and the closer is the team lead (`backend-lead`) — THE CLOSER DID NOT IMPLEMENT THIS SLICE.** The independent check on this slice was the two-lane TKT-258 promotion review — the read-only technical lane (`backend-lead`) and the read-only lifecycle lane (`devops-qa`), which returned HOLD on passes 1 and 2 and ACCEPT on pass 3 — and the FINAL gate was `devops-qa`'s doc-integrity row. **The two promotion lanes are read-only reviewers, so a real separation of review from implementation did occur. No separation is claimed that did not occur: the implementer ran its own QA gate, and the team lead re-ran the QA leg independently at close time.** |

## Risks / open questions

- **BLOCKER (out of scope, owned by another lane) — the Go suite starts RED on entry.** Commit `fcc69ad9` (the ADR-018b cut) changed `apps/core/internal/graph/graph.go` `GraphName` to `graph_tenant_` without updating the tests, and `go test ./apps/core/internal/graph/... ./apps/core/internal/enrich/... ./apps/core/internal/pipeline/...` (run from the repository root — the form this ticket's Plan uses) is **RED** on `develop` HEAD — **5 red functions**: `TestGraphName`, `TestGraphNameFromTenantContextOnly`, `TestCallerSuppliedGraphNameRejected`, `TestTenantScoping` (the naming regression), **and `TestRunThreadsTenantContextToEveryStage`** — the fifth is a SEPARATE pre-existing red, not part of the naming change: it is the fixture/assertion mismatch introduced by commit `a5fce267` ("remove consumer_id from SearchRequest — identity via JWT interceptor"), and it is red independently of `graph.GraphName`. TKT-106t's own Go QA gate therefore starts red. **Owner: the lane that owns `graph.GraphName` — NOT this ticket.** This ticket does NOT fix that code, does NOT edit the TKT-106d/106k/106p decision logs, and does NOT touch `docs/architecture/rbac-rls.md`; a separate lane owns all of that. The implementer records the red suite as a known pre-existing blocker and does not attempt to make it green by editing code outside this ticket's slice.
- **The graph/AGE naming regression is fatal, not cosmetic (recorded, not fixed here).** `graph.GraphName` returns `graph_tenant_{tenant_id}` while the relational tenant schema stays `tenant_{tenant_id}` (`models.SchemaName`). The OLD name collided fatally: Apache AGE's `create_graph(name)` creates a Postgres schema named after the graph and fails when that schema already exists — and the tenant schema always exists, so under the old name graph creation could NEVER succeed. The database-lead verified this live on the sanctioned 15432 venue: `create_graph('rulett_tenant_x')` against an existing schema → `ERROR: schema "rulett_tenant_x" already exists`. Fixing the naming is another lane's work.
- **DEPLOYMENT CONSTRAINT — this ticket is not a release.** From TKT-106t's close until TKT-106y + TKT-106z close the pipeline is **not deployable**: the gateway dials G, G has no embed client yet, and G's `Retrieve` rejects an empty embedding. TKT-106t closes on its OWN ACs — its close is NOT conditioned on another ticket's future state — and the family (TKT-106t + TKT-106y + TKT-106z) is one release unit.
- **The exact G→P deadline value is deferred to TKT-106y**, bounded by the 500 ms ceiling this ticket pins. Basis: ADR-018a D1b, `docs/architecture/search-pipeline.md` §2.2, ADR-018b Risks.
- **The `notice` COPY is not owned here.** The field and its contract (non-empty exactly when `degraded` is true) are this ticket's; the consumer-facing wording is owned by product/ui-ux under the TKT-098 glossary.
- **The `rpc Search` proto comment is rewritten by the implementer**, not by this ticket: "the RPC N calls on G; G calls P for the embedding". The current comment still says "This is the RPC that P→G calls and that N reaches through P" (`search.proto:52`), which the reorder falsifies.
- **The Go stub set is committed; the Python and TypeScript sets are not.** A reviewer looking for the Python/TypeScript regeneration diff will not find one — by design (`apps/ai/.gitignore:5`, `apps/gateway/.gitignore:3`). The Go diff IS the reviewable artifact.
- **The TKT-106p AC18 and AC5 bars are RED until TKT-106z lands.** They are recorded, not ticked green and not waived; the TKT-106p decision-log row of 2026-10-20 carries the same statement.
- **FOLLOW-UP (not this slice) — `apps/core/Makefile:11`'s comment still says the generated output is "per-runtime-local and gitignored (TKT-058)".** That was reversed by the 2026-10-07 user directive — the Go stubs ARE committed under `apps/core/internal/grpc/pb/` — so the implementer will be misled at `make proto` into believing the output must not be committed. The comment lives in `apps/core/`, outside this ticket's slice (`docs/tickets/` only), so it is recorded here, NOT fixed here. Owner: the lane that owns `apps/core/Makefile`.
- **FOLLOW-UP (not this slice) — the ADR index's ADR-018b family note must be re-read when TKT-106y/TKT-106z are promoted.** `docs/adr/README.md:68` records the ADR-018b family's tickets and their lifecycle; the **P2 → P3** level correction on TKT-106y and TKT-106z (this pass) changes the family's levels, so the note must be re-read against the corrected index rows when those two tickets are promoted. The note's own text does not carry the levels, so the follow-up is to re-read it, not to correct a quoted level. `docs/adr/` is outside this lane's scope, so nothing there is touched.
- **UPDATE 2026-10-20 (supersedes the bullet above, which is left standing) — the ADR index's ADR-018b family note has been re-read and IS current.** `docs/adr/README.md:68` now records the acceptance, TKT-106t's promotion to `open`, and TKT-106y/TKT-106z's cut with their `draft`/P3 levels. **This follow-up is discharged**; re-read it only if the family's levels or statuses change again.
- **NOT IN SCOPE (recorded, not fixed) — TKT-106u, the ADR-018b gate ticket, still carries an empty `## AC waivers` table and has NOT run its own promotion pre-flight.** That is a one-hop-away follow-up owned by TKT-106u's own promotion lane; this ticket does not touch TKT-106u. (The empty table is the same live trap the pass-1 fix set removed from THIS ticket: `docs/tickets/TEMPLATE.md` says to leave the table out entirely when there are no waivers, and `scripts/gate-done-ac-ticked.mjs` F4 fires on a waiver row naming no unticked box.)
- **NOT IN SCOPE (recorded, not fixed) — ADR-018b's `accepted` status carries no user-acceptance row.** The ADR file carried `- **Status:** accepted` from its first commit; the Supervisor has disclosed this to the user and in the ADR index note (`docs/adr/README.md:68`). It is a pre-existing condition at the ADR layer, NOT a ticket edit — recorded here so no reader mistakes it for a defect of this family, and **no AC in this family is weakened because of it**.
- **SUPERSEDES the bullet above (append-only: it is left standing as the record of what was true when it was written).** **CLOSED 2026-10-20** — the user confirmed ADR-018b's acceptance and the row is now recorded in the ADR's own Review record (`docs/adr/ADR-018b-discovery-pipeline-topology-reorder.md:140`, dated 2026-10-20, commit `1c16ce21`), in the same shape ADR-018a carries (`ADR-018a:142`, commit `c847e392`). The ADR index's family note was updated in the same commit. The acceptance is therefore on the record, and no AC in this family is weakened because of it. **The condition this bullet named no longer exists.**
- **Workspace is dirty with other lanes' work; stage only owned files** — path-scoped `git add -- <paths>` with every path named explicitly. Never `git add -A`, `git add .`, `git commit -a`, `git stash`, `git restore`, or `git reset --hard`.
