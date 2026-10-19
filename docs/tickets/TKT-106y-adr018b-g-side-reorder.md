<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: ADR-018b G-side reorder — authz gate, G→P embed client, local ANN, deadline, degraded path

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, architecture
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-10-20
- **Linked sessions:** `docs/sessions/2026-10-20.md`
- **Parent ticket:** [TKT-106](TKT-106-search-pipeline-implementation.md) (full search pipeline implementation)
- **Depends:** [TKT-106u](TKT-106u-authz-migration-verification.md) — the ADR-018b pre-implementation gate (ADR-018b Consequences: no ADR-018b implementation starts until the authz-check inventory and the per-check negative-test specifications exist)

## Goal

`G` runs the ADR-018b authz gate FIRST, then calls `P` for the 768-dim embedding, then runs ANN and the remaining stages in-process. When this ticket is done: a denied search is refused before any embedding work happens, an allowed search reaches `P` over gRPC, `G` runs ANN locally on the returned vector, and a `P` that is too slow or absent degrades to an empty result with a consumer notice instead of hanging.

## Background / context

ADR-018b (accepted 2026-10-19) reorders the v1 discovery request path from `N→P→G→N` to `N→G→P→G→N`. `G` runs the authz gate first, then calls `P` for embedding, then `G` runs ANN and the remaining stages. `P` remains the AI authority (ADR-019 D3 unchanged) and `G` remains the data + business-logic authority (ADR-018a P2 unchanged).

The G-side handler had no owning ticket: TKT-106t owns only the CONTRACT (the proto service, the stub regeneration, the gateway dial reversal). The handler itself — the embed client, the authz gate, the deadline, the degraded path — is this ticket.

Key references:
- [ADR-018b](../adr/ADR-018b-discovery-pipeline-topology-reorder.md) — accepted ADR; §Decisions (the authz gate, the deadline, the degraded path), §Session/tenant context propagation
- [TKT-106t](TKT-106t-grpc-contract-reorder.md) — the CONTRACT slice: the `EmbeddingService` proto, the stubs, the `SearchResponse.notice` field
- [TKT-106u](TKT-106u-authz-migration-verification.md) — the pre-implementation gate that must close before this ticket starts
- [module-subsystem.md](../architecture/module-subsystem.md) — line 69, the cross-runtime tenant identity rule
- [search-pipeline.md](../architecture/search-pipeline.md) §2.2 — the per-stage budgets this ticket's deadline must respect

## Scope

- In scope:
  - **The G→P gRPC client.** `searchv1.NewEmbeddingServiceClient`, target from env `AI_GRPC_URL` with default `localhost:50053` — never hardcoded. The client is constructed from configuration, not from a literal.
  - **The reordered `SemanticRetrievalGRPCServer.Search`** (`apps/core/internal/server/pipeline_wiring.go:83`): validate session/tenant → authz gate → `EmbedQuery` with the pinned deadline → orchestrator (Stage 4 ANN in-process, `apps/core/internal/pipeline/orchestrator.go:260`) → stages 5–8, with `pipelineReq.Embedding` set to the RESPONSE embedding and `pipelineReq.ModelVersion` set to the **response's** model stamp (NOT `req.GetModelVersion()`).
  - **The authz gate implementation itself** — allow/deny, a generic caller-visible reason, full specificity logged internally (ADR-018b:47) — which no ticket owned until now.
  - **The degraded path.** On G→P deadline expiry: empty result, `degraded=true`, non-empty `notice` (the "empty result with consumer notice" branch ADR-018b:48 names).
  - **The bearer forwarded verbatim to `P`** in the `authorization` gRPC metadata.
- Out of scope / non-goals:
  - The proto and the stub regeneration (TKT-106t).
  - `P`'s server — serving `EmbeddingService`, the independent bearer validation, deleting the P→G direction (TKT-106z).
  - The deny-path counter and telemetry (TKT-106v).
  - The integration tests for the new topology (TKT-106w).
  - The doc syncs (TKT-106x).
  - The `notice` COPY — the consumer-facing wording is owned by product/ui-ux (TKT-098 glossary); this ticket writes the field's value, not the glossary.

### Boundary rule (interfaces this ticket CONSUMES and where each half sits)

- TKT-106t **OWNS** the wire contract this ticket drives: the `EmbeddingService` service, the `EmbedQueryRequest`/`EmbedQueryResponse` shapes, the generated `searchv1.NewEmbeddingServiceClient`, and the `SearchResponse.notice` field. This ticket **consumes** them as they are and changes neither.
- TKT-106z **OWNS** the P-side servicer: this ticket calls `EmbedQuery` and treats the response as the contract; it does not own how `P` computes the embedding or validates the bearer.
- TKT-106v **OWNS** the deny counter; this ticket only emits the deny decision.
- The `pipeline.Orchestrator` seam (TKT-106g) is consumed as-is: this ticket calls `Retriever.Retrieve` with the response's embedding and model stamp, and changes no `Request`/`Result` shape.
- The `searchv1.SearchResponse` `degraded` + `notice` pair is consumed as-is from TKT-106t's proto change.

## Implementation details

- **The G→P call contract** is fixed by TKT-106t and is NOT re-decided here: `rpc EmbedQuery(EmbedQueryRequest) returns (EmbedQueryResponse)` on `/csprng.search.v1.EmbeddingService/EmbedQuery`. The request carries the `StructuredEnvelope` ONLY (no free-form text, no tenant field); the response carries the 768-dim `repeated float embedding` and the SERVER's `model_version` stamp.
- **The `ModelVersion` source changes.** `apps/core/internal/server/pipeline_wiring.go:136` currently reads `req.GetModelVersion()` (the client's stamp). After the reorder, `pipelineReq.ModelVersion` is the stamp from the EmbedQuery **RESPONSE** — the server's own model identity, not the caller's. The client's stamp is not trusted for the model identity.
- **The deadline.** The G→P call carries an explicit gRPC deadline. The **ceiling is 500 ms** (pinned by TKT-106t); the **exact value is decided in this ticket's decision log** and recorded there. Basis: ADR-018a D1b (the 5 s end-to-end threshold is unchanged, budget banked not respent), `docs/architecture/search-pipeline.md` §2.2 (Stage 3 <200 ms, Stage 4 <300 ms, pipeline target ~1.5–2.0 s), ADR-018b Risks (the authz gate is sub-100 ms). The deadline is applied to the `EmbedQuery` call, not to the whole search.
- **The degraded path on deadline expiry.** G returns an empty ranked set with `degraded=true` and a **non-empty** `notice`. "Lexical/token matching on taxonomy tokens" is NOT selected: `apps/core/internal/pipeline/doc.go:79` records that the fallback is owned by the Python client and is not implementable in `G` today.
- **The authz gate.** The gate decides whether the specific search is permitted (role perms, tenant visibility). The caller-visible reason is **generic and uniform across all denial causes** — it does not distinguish "role insufficient" from "tenant visibility denied" (ADR-018b:47) — while the full specificity is logged internally for audit. G independently validates the session/tenant assertion it received from `N` (`module-subsystem.md:69`); it does not trust `N`'s verification. Rate-limit enforcement stays at `N`.
- **The bearer forwarding.** G forwards the caller's bearer **verbatim** in the `authorization` gRPC metadata when it dials `P`. `P` validates it independently and derives its own tenant from it — never from a request body.
- **The ANN stays in-process.** `apps/core/internal/pipeline/orchestrator.go:260` already calls `o.Retriever.Retrieve(ctx, …)` in-process; the reorder removes the P→G ANN **hop**, not the in-process retrieval.

## Prerequisites

- **WHAT:** the ADR-018b pre-implementation gate artefacts — the inventory of every authz check that exists today in N, P and G, each mapped to its new location in `N→G→P→G→N`, and a per-check negative-test specification that fails if the check does not fire.
- **HOW:** [TKT-106u](TKT-106u-authz-migration-verification.md) is CLOSED with its ACs ticked and its `## Audit` populated — the inventory table and the negative-test specifications are in the ticket, and the security reviewer's dated decision-log row is present (TKT-106u AC6).
- **WHO:** backend-lead, with security (ADR-018b:98).
- **STOP LINE:** if TKT-106u is not closed, this ticket does **not** start — record the blocker and stop.

## Plan

1. Implement the G→P embed client: `searchv1.NewEmbeddingServiceClient`, target from env `AI_GRPC_URL` (default `localhost:50053`), constructed from configuration.
2. Reorder `SemanticRetrievalGRPCServer.Search`: session/tenant validation → authz gate → `EmbedQuery` under the pinned deadline → orchestrator (in-process ANN) → stages 5–8, with the embedding and model stamp taken from the response.
3. Implement the authz gate: allow/deny, generic caller-visible reason, full specificity logged internally.
4. Implement the degraded path: empty ranked set, `degraded=true`, non-empty `notice`.
5. Record the exact G→P deadline value in this ticket's decision log (ceiling: 500 ms).
6. Tests: the deny path (zero calls to the `P` stub), the deadline ceiling, the degraded path, and the no-text-on-the-wire check.
7. QA gate (owner: testing + QA agents): run the scoped suite with coverage (`go test ./apps/core/... -coverprofile=coverage.out`, `go tool cover -func=coverage.out` — the 60% floor applies to `internal/` packages) and static analysis (`go vet ./apps/core/...`); record the results in `## Audit`.
8. Doc-integrity gate (owner: devops-qa — the FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet` → exit 0 with `REGRESSION=0`; record the result in `## Audit` immediately above the close-verdict row.
9. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-20 | **The G→P deadline is owned by THIS ticket, and its exact value is recorded in this decision log; TKT-106t pins only the 500 ms ceiling.** | ADR-018b Deferred #1 defers the exact ms value to the implementation ticket's decision log, and this is the G-side implementation ticket. A CEILING belongs with the contract, not with the implementation: TKT-106t fixes it at 500 ms so no implementation can exceed the budget the architecture already assumes. The value itself is an implementation-time choice informed by measurement, so it is recorded here. | Fixing the exact value in TKT-106t (rejected: TKT-106t is the contract slice and a measured number does not belong in a proto/AC contract); leaving the ceiling open (rejected: an unbounded deadline is exactly what ADR-018b's "the G→P call carries a gRPC deadline" decision exists to prevent); picking the value without measurement (rejected: the value must be chosen with the implementation in hand) |
| 2026-10-20 | **PRIORITY P2 → P3 (old level P2), and the pass-2 review fixes are applied to this ticket's AC list: AC6 now asserts BOTH degraded causes carry a non-empty notice, AC7's bar is scoped to non-test files, and the three implementer-test bars (AC3, AC4, AC6) carry the non-vacuity condition.** | P2's band is "data-integrity risk in LANDED code" (the ticket index's canonical scale); this ticket is `draft`, has landed nothing, and carries no data-integrity exposure. The band that fits is P3 — "enabling work on an accepted decision": ADR-018b is accepted and this ticket builds it. P3 is also TKT-106t's band, so the family's dispatch order is no longer inverted (the two `draft`, gate-blocked implementation tickets no longer outrank the contract ticket that is their prerequisite). A level change is a new dated decision-log row naming the old level, with the header line following in the same commit — never a silent retype. AC6 now asserts BOTH degraded paths carry a non-empty notice, because the contract's biconditional ("notice is non-empty exactly when degraded is true") has two causes: the G→P deadline expiry and the availability stage (`SearchResponse.degraded` is set from `result.Availability.Degraded` at `apps/core/internal/server/pipeline_wiring.go:160`, whose own `result.Availability.Notice` is the notice source). AC7's bar gained the test-file exclusion, without which it can never reach exit 1 (`apps/core/internal/observability/record_test.go:45` carries a banned-token list naming those tokens). The three `go test -run` bars (AC3, AC4, AC6) gained the non-vacuity condition because `go test -run <Name>` exits 0 when the regex matches NOTHING — a bar satisfied by the ABSENCE of the test it requires — which `docs/house-rules.md` → "Promotion loop shape" names as a vacuous green and which the TKT-106s N5 ruling formalized; the condition is `rg -c "func <TestName>" apps/core/internal/server/ --glob '*_test.go'`, which exits 1 and prints nothing when the test is absent. | Keeping P2 (rejected: the band describes landed code with a data-integrity risk, and this ticket has landed nothing); dropping the level to P4 or below (rejected: the ADR is accepted and this is enabling work on it, which is exactly P3, and a lower band would misread the family's release-criticality); leaving AC6 on the deadline path only (rejected: the availability path would ship `degraded=true` with an empty notice, violating the biconditional TKT-106t pins); leaving AC7 un-excluded (rejected: a bar that can never go green is not a bar); leaving the `go test -run` bars without the non-vacuity condition (rejected: they would be green on the absence of the test, the defect class this promotion pass exists to remove) |

## Acceptance criteria

- [ ] AC1: G constructs the `EmbeddingService` client. Pass bar: `rg -n "NewEmbeddingServiceClient|EmbeddingService_EmbedQuery_FullMethodName" apps/core/internal --glob '!**/pb/**'` → exit 0.
- [ ] AC2: The G→P target comes from configuration, not a hardcoded literal. Pass bar: `rg -n "AI_GRPC_URL" apps/core/internal apps/core/cmd` → exit 0.
- [ ] AC3: The deny path issues ZERO calls to the P stub. **Condition 1 (test exists):** `rg -c "func TestSearchDeniesBeforeEmbeddingCall" apps/core/internal/server/ --glob '*_test.go'` → exit 0 with a count of 1 or more (`rg -c` prints `path:count` per matching file and exits 1 with no output when the test is ABSENT — the absent-test case is RED, not silently green: `go test -run <Name>` alone exits 0 when the regex matches nothing). **Condition 2 (behaviour):** `go test ./apps/core/internal/server/ -run TestSearchDeniesBeforeEmbeddingCall -count=1` → exit 0. Both conditions evidenced separately.
- [ ] AC4: The configured G→P deadline is within the ceiling. **Condition 1 (test exists):** `rg -c "func TestEmbedQueryDeadlineWithinCeiling" apps/core/internal/server/ --glob '*_test.go'` → exit 0 with a count of 1 or more (the absent-test case is RED — see AC3's Condition 1). **Condition 2 (behaviour):** `go test ./apps/core/internal/server/ -run TestEmbedQueryDeadlineWithinCeiling -count=1` → exit 0 (the configured G→P deadline is ≤ 500 ms). Both conditions evidenced separately.
- [ ] AC5: The deadline value is recorded in this ticket. Pass bar: `grep -n "G→P deadline" docs/tickets/TKT-106y-adr018b-g-side-reorder.md` → exit 0 (the exact value is recorded in this ticket's decision log).
- [ ] AC6: The degraded path returns an empty ranked set with `degraded=true` and a non-empty `notice` — on **BOTH** degraded causes. **Condition 1 (both tests exist):** `rg -c "func TestSearchDegradesWhenEmbeddingUnavailable" apps/core/internal/server/ --glob '*_test.go'` → exit 0 with a count of 1 or more, and `rg -c "func TestSearchDegradesWhenAvailabilityDegraded" apps/core/internal/server/ --glob '*_test.go'` → exit 0 with a count of 1 or more (the absent-test case is RED — see AC3's Condition 1). **Condition 2 (deadline-expiry case):** `go test ./apps/core/internal/server/ -run TestSearchDegradesWhenEmbeddingUnavailable -count=1` → exit 0 (the implementer writes this test; it asserts `degraded=true` AND a non-empty `notice`). **Condition 3 (availability-degraded case):** `go test ./apps/core/internal/server/ -run TestSearchDegradesWhenAvailabilityDegraded -count=1` → exit 0 (the implementer writes this second test, asserting the same pair). All three conditions are required: `SearchResponse.degraded` is set from the AVAILABILITY stage (`Degraded: result.Availability.Degraded`, `apps/core/internal/server/pipeline_wiring.go:160`) and that stage's own `result.Availability.Notice` is the notice source — a deadline-only test would leave "availability degraded ⇒ `degraded=true`, notice empty" uncovered, which is the gap the contract's biconditional (non-empty exactly when degraded) leaves open.
- [ ] AC7: No free-form text crosses the G→P wire. Pass bar: `rg -n "query_text|raw_text|pii_filtered_text|filtered_text" apps/core apps/ai/src proto/ --glob '!**/gen/**' --glob '!*_test.go'` → exit 1 (the test-file exclusion is what makes the bar reachable: `apps/core/internal/observability/record_test.go:45` carries a banned-token list naming those tokens, so the un-excluded form could never reach exit 1).
- [ ] AC8: The model stamp comes from the EmbedQuery response, not the request. Pass bar: `rg -n "GetModelVersion\(\)" apps/core/internal/server/pipeline_wiring.go` → exit 1.

## Verification

Commands run and their evidence (the implementer pastes its own outputs at close):

```
<command 1>  → <exit 0 + summary>
```

## Files touched (TKT-106y)

One row per file, with the commit that introduced it. The section is append-only: a superseding row is added, never a rewrite. The cut commit's SHA is filled in by a follow-up appended row once it lands.

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-106y-adr018b-g-side-reorder.md` | The cut — this ticket, the G-side slice of the ADR-018b reorder | `pending` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- **This ticket cannot start until TKT-106u closes.** ADR-018b:98 makes the authz-logic migration verification a pre-implementation gate: no ADR-018b implementation starts until the existing-authz-check inventory is complete and the negative tests are specified. The STOP LINE is recorded in `## Prerequisites` — if TKT-106u is not closed, record the blocker and stop.
- **The G→P deadline value is not yet chosen.** The ceiling is 500 ms (TKT-106t); the value lands in this ticket's decision log (AC5). A value above the ceiling fails AC4, so the two cannot drift.
- **The `notice` COPY needs a product owner.** This ticket produces the field and its contract; the consumer-facing wording is owned by product/ui-ux under the TKT-098 glossary. An empty `notice` fails AC6, so a placeholder string is not an acceptable landing state.
- **The `graph.GraphName` red suite is a pre-existing, out-of-scope blocker.** A separate lane owns the naming fix; this ticket records it and does not touch it.
- **Workspace is dirty with other lanes' work; stage only owned files** — path-scoped `git add -- <paths>` with every path named explicitly. Never `git add -A`, `git add .`, `git commit -a`, `git stash`, `git restore`, or `git reset --hard`.
