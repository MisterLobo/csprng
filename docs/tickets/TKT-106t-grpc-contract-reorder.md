<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: gRPC contract reorder — G→P embedding RPC, gateway config reversal, proto stubs

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, architecture
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending); preflight reviewer lanes (two read-only, per [TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md)): backend-lead (technical lane, pass 1) + devops-qa (lifecycle lane, pass 1) — both returned HOLD on 2026-10-20 (technical grade D, lifecycle grade C); their findings are landed as the settled rulings R1–R5 and F1–F22 in the decision log, and this row is the fix lane (PM) that landed them
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-20.md`
- **Parent ticket:** [TKT-106](TKT-106-search-pipeline-implementation.md) (full search pipeline implementation)
- **Depends:** [TKT-106u](TKT-106u-authz-migration-verification.md) — the ADR-018b pre-implementation gate (ADR-018b Consequences: no ADR-018b implementation starts until the authz-check inventory and the per-check negative-test specifications exist)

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
- TKT-106z **OWNS** the P-side handler — serving `EmbeddingService`, the independent bearer validation, and deleting the P→G direction. This ticket owns the request/response SHAPES P must satisfy; TKT-106z owns the servicer.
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
  - The response carries the **server's** model stamp, not the client's. G's orchestrator takes `ModelVersion` from the EmbedQuery **response** — NOT from `req.GetModelVersion()` (`apps/core/internal/server/pipeline_wiring.go:136`).
  - Full method name: `/csprng.search.v1.EmbeddingService/EmbedQuery`.
  - The architect verified this delta compiles (`buf build` exit 0), is **not** breaking under buf's FILE ruleset (`buf breaking` exit 0), and that `EmbeddingService` is lint-clean (a `SemanticEmbedding` name would ADD a buf `SERVICE_SUFFIX` finding).
- **Placement (R2 — settled).** A **NEW service**, not a new method on `SemanticRetrieval`: both runtimes serve `SemanticRetrieval` today and G's embedded `UnimplementedSemanticRetrievalServer` (`apps/core/internal/server/semantic_retrieval_grpc.go:52`) would give a green build plus a runtime UNIMPLEMENTED — a method added to `SemanticRetrieval` compiles green and answers UNIMPLEMENTED at runtime. The new service is served by **P only**; G is client-only (`searchv1.NewEmbeddingServiceClient`); the gateway needs **no new client method** (it keeps calling G's existing `Search`).
- **What disappears is the P→G ANN HOP, not an RPC.** The P→G ANN **hop** disappears because P stops serving `Search`; the `Search` and `Retrieve` RPCs are **retained** (the gateway calls `Search` on G; G calls `Retrieve` in-process). The earlier "removed or deprecated" clause is struck.
- **The degraded path and its notice (R3 — settled).** On G→P deadline expiry the degraded path is **EMPTY RESULT WITH CONSUMER NOTICE** — one of the two branches ADR-018b:48 itself names, so no ADR change is needed. G returns an empty ranked set with the existing `degraded` field true and a **non-empty `notice`**. "Lexical/token matching on taxonomy tokens" is **not** implementable in G today (`apps/core/internal/pipeline/doc.go:79` — "fallback is lexical matching, which is owned by the Python client") and is therefore not selected.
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

## Plan

1. Update `csprng.search.v1` proto: add the `EmbeddingService` service with `rpc EmbedQuery`, add the `EmbedQueryRequest`/`EmbedQueryResponse` messages, and add `string notice = 7;` to `SearchResponse`. The `Search` and `Retrieve` RPCs are **retained**; rewrite the `rpc Search` proto comment to "the RPC N calls on G; G calls P for the embedding". NO free-form text field and NO tenant field are introduced.
2. Regenerate the three stub sets: `cd apps/core && make proto`; `cd apps/gateway && npm run proto:generate`; `bash apps/ai/scripts/gen-proto.sh` (from the repo root). The Go stubs are **committed** (the diff is a reviewable artifact); the Python and TypeScript outputs are gitignored per-runtime artifacts.
3. Update the gateway's search gRPC client to dial core: `apps/gateway/src/discovery/discovery.module.ts`, `apps/gateway/src/discovery/backends.ts`, plus `apps/gateway/env.example` and `apps/gateway/scripts/dev.sh`, using the three-term core-dial convention.
4. Update TKT-106p's AC17, AC18 and AC5 (prose AND pass bars) and append the dated TKT-106p decision-log row.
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

## Acceptance criteria

- [ ] AC1: The proto declares the new service and RPC, and no free-form text is introduced. Pass bar: `grep -n "service EmbeddingService" proto/csprng/search/v1/search.proto` → exit 0; `grep -n "rpc EmbedQuery(EmbedQueryRequest) returns (EmbedQueryResponse);" proto/csprng/search/v1/search.proto` → exit 0; `grep -n "repeated float embedding = 1;" proto/csprng/search/v1/search.proto` → exit 0; `grep -n "StructuredEnvelope envelope = 1;" proto/csprng/search/v1/search.proto` → exit 0; `grep -nE "string (query_text|raw_text|pii_filtered_text|filtered_text|prompt)" proto/csprng/search/v1/search.proto` → exit 1.
- [ ] AC2: The composed `Search` and `Retrieve` RPCs are retained. Pass bar: `grep -n "rpc Search(SearchRequest) returns (SearchResponse);" proto/csprng/search/v1/search.proto` → exit 0; `grep -n "rpc Retrieve(RetrieveRequest) returns (RetrieveResponse);" proto/csprng/search/v1/search.proto` → exit 0.
- [ ] AC3: The response carries a degraded-mode notice field. Pass bar: `grep -n "string notice = 7;" proto/csprng/search/v1/search.proto` → exit 0; `grep -n "bool degraded" proto/csprng/search/v1/search.proto` → exit 0.
- [ ] AC4: The generated Go stubs are current with the proto and the new service is client-only for G. Pass bar: `go build ./apps/core/...` → exit 0; `grep -n "EmbeddingService_EmbedQuery_FullMethodName" apps/core/internal/grpc/pb/csprng/search/v1/search_grpc.pb.go` → exit 0; `grep -rn "UnimplementedEmbeddingServiceServer" apps/core/internal --glob '!**/pb/**'` → exit 1 (G must never serve this service).
- [ ] AC5: The Python stub set is regenerated and importable. Pass bar: `cd apps/ai && bash scripts/gen-proto.sh && PYTHONPATH=src/gen python3 -c "from csprng.search.v1 import search_pb2, search_pb2_grpc; print(search_pb2.DESCRIPTOR.name)"` → exit 0, printing `csprng/search/v1/search.proto`.
- [ ] AC6: The gateway's search client targets core, not P. Pass bar: `grep -rn "CORE_GRPC_URL" apps/gateway/src/discovery/` → exit 0; `grep -rn "PYTHON_AI\|AI_GRPC\|50053" apps/gateway/src/ apps/gateway/env.example apps/gateway/scripts` → exit 1.
- [ ] AC7: The gateway type-checks against the regenerated stubs. Pass bar: `cd apps/gateway && npm run proto:generate && npx tsc --noEmit -p tsconfig.app.json` → exit 0.
- [ ] AC8: TKT-106p's AC17 line is reversed to N→G. Pass bar: `sed -n '153p' docs/tickets/TKT-106p-search-pipeline-production-wiring.md` → exit 0, the line contains `N`→`G` and does NOT contain `N`→`P`.
- [ ] AC9: TKT-106p's AC18 line is reversed to G→P. Pass bar: `sed -n '154p' docs/tickets/TKT-106p-search-pipeline-production-wiring.md` → exit 0, the line contains `G`→`P` and does NOT contain `P`→`G`.
- [ ] AC10: TKT-106p's decision log records the reversal as a new dated row, and the old row is untouched. Pass bar: `grep -c "^| 2026-10-2" docs/tickets/TKT-106p-search-pipeline-production-wiring.md` → exit 0 with a count of 1 or more; and the pre-existing 2026-10-17 row is byte-identical (verify with `git diff`).
- [ ] AC11: The deadline ceiling is pinned in the ticket, and TKT-106y is named as its owner. Pass bar: `grep -n "500" docs/tickets/TKT-106t-grpc-contract-reorder.md` → exit 0; and `grep -n "TKT-106y" docs/tickets/TKT-106t-grpc-contract-reorder.md` → exit 0.
- [ ] AC12: The ADR-018b pre-implementation gate is recorded. Pass bar: `grep -n "Depends:" docs/tickets/TKT-106t-grpc-contract-reorder.md` → exit 0, naming TKT-106u; `grep -n "## Prerequisites" docs/tickets/TKT-106t-grpc-contract-reorder.md` → exit 0.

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

## Files touched (TKT-106t)

One row per file, with the commit that introduced it. The section is append-only: a superseding row is added, never a rewrite. The promotion commit's SHA is filled in by a follow-up appended row once it lands.

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-106t-grpc-contract-reorder.md` | The promotion commit — the R1–R5 rulings and the F1–F22 fix set applied, `Status: draft` → `open`, the AC list replaced by AC1–AC12, and the two new tickets cut | `pending` |
| `docs/tickets/TKT-106y-adr018b-g-side-reorder.md` | New — the G-side reorder slice (authz gate, G→P embed client, local ANN, deadline, degraded path) | `pending` |
| `docs/tickets/TKT-106z-adr018b-p-side-embedding-service.md` | New — the P-side slice (serve `EmbeddingService`, delete the P→G direction) | `pending` |
| `docs/tickets/README.md` | The index mirror — TKT-106t's row `draft` → `open` and its tags cell reordered; two new rows for TKT-106y and TKT-106z | `pending` |
| `docs/tickets/TKT-106-search-pipeline-implementation.md` | The parent's `Sub-tickets:` line — TKT-106y and TKT-106z appended | `pending` |
| `docs/tickets/TKT-106p-search-pipeline-production-wiring.md` | The AC17/AC18/AC5 reversal (prose + pass bars) and the new dated decision-log row | `pending` |
| `docs/tickets/TKT-106t-grpc-contract-reorder.md` | **SUPERSEDES the TKT-106t row above** (append-only: that row is left standing as the record of the promotion, not edited). The fix lane's promotion commit landed — the R1–R5 rulings and the F1–F22 fix set applied, `Status: draft` → `open`, the AC list replaced by AC1–AC12 with command-based bars, the `## Prerequisites` stop line, the roster, the `## Files touched` section itself, and the `## Audit` promotion row | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/TKT-106y-adr018b-g-side-reorder.md` | **SUPERSEDES the TKT-106y row above.** New — the G-side reorder slice (authz gate, G→P embed client, local ANN, deadline, degraded path) | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/TKT-106z-adr018b-p-side-embedding-service.md` | **SUPERSEDES the TKT-106z row above.** New — the P-side slice (serve `EmbeddingService`, delete the P→G direction) | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/README.md` | **SUPERSEDES the README row above.** The index mirror — TKT-106t's row `draft` → `open` and its tags cell reordered; two new rows for TKT-106y and TKT-106z | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/TKT-106-search-pipeline-implementation.md` | **SUPERSEDES the parent row above.** The parent's `Sub-tickets:` line — TKT-106y and TKT-106z appended | `c209c81fb870e35c8b2fbfcf3fe971e16622cc0e` |
| `docs/tickets/TKT-106p-search-pipeline-production-wiring.md` | **SUPERSEDES the TKT-106p row above.** The AC17/AC18/AC5 reversal (prose AND pass bars), the role-fulfilment paragraph at the old `:52`, the Plan step at the old `:100`, the new dated TKT-106p decision-log row (the 2026-10-17 row left byte-identical), and the new dated `## Verification` subsection — the close-evidence labels at the old `:223`/`:226` deliberately NOT relabelled | `226598baffdaae26d0d9e7028237c3ba0b6f315c` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-20 | project-manager (fix lane) | Promotion review pass 1 → fix lane: the settled rulings R1–R5 and the fix set F1–F22 applied; the ticket promoted `draft` → `open` | Pass 1 returned HOLD on both lanes (technical lane `backend-lead`, grade **D**; lifecycle lane `devops-qa`, grade **C**) — both below the B− floor. The findings are landed as R1–R5 and F1–F22 in the decision log; the two new implementation tickets (TKT-106y, TKT-106z) are cut; the AC list is replaced by AC1–AC12 with command-based bars. **DEPLOYMENT CONSTRAINT (recorded here per R4/F22): from TKT-106t's close until TKT-106y + TKT-106z close, the pipeline is NOT DEPLOYABLE — the gateway dials G, G has no embed client yet, and G's `Retrieve` rejects an empty embedding. TKT-106t's close is a contract milestone, NOT a release; the family (TKT-106t + TKT-106y + TKT-106z) is one release unit. TKT-106t closes on its OWN ACs — its close is NOT conditioned on another ticket's future state.** |

## Risks / open questions

- **BLOCKER (out of scope, owned by another lane) — the Go suite starts RED on entry.** Commit `fcc69ad9` (the ADR-018b cut) changed `apps/core/internal/graph/graph.go` `GraphName` to `graph_tenant_` without updating the tests, and `go test ./internal/graph/... ./internal/enrich/... ./internal/pipeline/...` is **RED** on `develop` HEAD — 4 red functions: `TestGraphName`, `TestGraphNameFromTenantContextOnly`, `TestCallerSuppliedGraphNameRejected`, `TestTenantScoping`. TKT-106t's own Go QA gate therefore starts red. **Owner: the lane that owns `graph.GraphName` — NOT this ticket.** This ticket does NOT fix that code, does NOT edit the TKT-106d/106k/106p decision logs, and does NOT touch `docs/architecture/rbac-rls.md`; a separate lane owns all of that. The implementer records the red suite as a known pre-existing blocker and does not attempt to make it green by editing code outside this ticket's slice.
- **The graph/AGE naming regression is fatal, not cosmetic (recorded, not fixed here).** `graph.GraphName` returns `graph_tenant_{tenant_id}` while the relational tenant schema stays `tenant_{tenant_id}` (`models.SchemaName`). The OLD name collided fatally: Apache AGE's `create_graph(name)` creates a Postgres schema named after the graph and fails when that schema already exists — and the tenant schema always exists, so under the old name graph creation could NEVER succeed. The database-lead verified this live on the sanctioned 15432 venue: `create_graph('rulett_tenant_x')` against an existing schema → `ERROR: schema "rulett_tenant_x" already exists`. Fixing the naming is another lane's work.
- **DEPLOYMENT CONSTRAINT — this ticket is not a release.** From TKT-106t's close until TKT-106y + TKT-106z close the pipeline is **not deployable**: the gateway dials G, G has no embed client yet, and G's `Retrieve` rejects an empty embedding. TKT-106t closes on its OWN ACs — its close is NOT conditioned on another ticket's future state — and the family (TKT-106t + TKT-106y + TKT-106z) is one release unit.
- **The exact G→P deadline value is deferred to TKT-106y**, bounded by the 500 ms ceiling this ticket pins. Basis: ADR-018a D1b, `docs/architecture/search-pipeline.md` §2.2, ADR-018b Risks.
- **The `notice` COPY is not owned here.** The field and its contract (non-empty exactly when `degraded` is true) are this ticket's; the consumer-facing wording is owned by product/ui-ux under the TKT-098 glossary.
- **The `rpc Search` proto comment is rewritten by the implementer**, not by this ticket: "the RPC N calls on G; G calls P for the embedding". The current comment still says "This is the RPC that P→G calls and that N reaches through P" (`search.proto:53`), which the reorder falsifies.
- **The Go stub set is committed; the Python and TypeScript sets are not.** A reviewer looking for the Python/TypeScript regeneration diff will not find one — by design (`apps/ai/.gitignore:5`, `apps/gateway/.gitignore:3`). The Go diff IS the reviewable artifact.
- **The TKT-106p AC18 and AC5 bars are RED until TKT-106z lands.** They are recorded, not ticked green and not waived; the TKT-106p decision-log row of 2026-10-20 carries the same statement.
- **Workspace is dirty with other lanes' work; stage only owned files** — path-scoped `git add -- <paths>` with every path named explicitly. Never `git add -A`, `git add .`, `git commit -a`, `git stash`, `git restore`, or `git reset --hard`.
