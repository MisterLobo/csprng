<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: gRPC contract reorder — G→P embedding RPC, gateway config reversal, proto stubs

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, architecture, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`
- **Parent ticket:** [TKT-106](TKT-106-search-pipeline-implementation.md) (full search pipeline implementation)

## Goal

The gRPC contract and gateway wiring are reordered from `N→P→G→N` to `N→G→P→G→N`: G calls P for embedding (new call direction), N dials G instead of P, proto stubs are updated, and TKT-106p AC17/AC18 are reversed. This is the implementation prerequisite for all other ADR-018b work.

## Background / context

ADR-018b (accepted 2026-10-19) reorders the v1 discovery pipeline from `N→P→G→N` to `N→G→P→G→N`. G runs the authz gate first, then calls P for embedding, then G runs ANN and all subsequent stages. This ticket covers the gRPC contract changes named in the ADR's "gRPC contract changes (implementation prerequisite)" section and Consequences section.

Key references:
- [ADR-018b](../adr/ADR-018b-discovery-pipeline-topology-reorder.md) — accepted ADR; §gRPC contract changes, §Consequences
- [ADR-018a](../adr/ADR-018a-search-enrichment-placement.md) — D1 amended by reference; body untouched
- [TKT-106p](TKT-106p-search-pipeline-production-wiring.md) — `done`; wired N→P→G→N; AC17/AC18 reversed on acceptance

## Scope

- In scope:
  - New G→P embedding RPC: G calls P, P returns the 768-dim embedding vector. This is a NEW call direction — today P calls G for ANN (`SemanticRetrievalProxy`); after reorder G calls P for embedding.
  - Gateway client config reversal: N must dial G instead of P. `backends.ts`, `discovery.module.ts`, and related gRPC client config change from N→P (`AI_GRPC`/`PYTHON_AI`/`50053`) to N→G.
  - Proto stubs: `csprng.search.v1` proto and generated stubs updated for the new G→P embedding call direction.
  - TKT-106p AC17 (N→P) reversed to N→G; AC18 (P→G) reversed to G→P.
  - The P→G ANN call disappears (G runs ANN locally after receiving the embedding from P); the G→P embedding call is new. Two distinct calls, not a direction reversal.
- Out of scope / non-goals:
  - The authz gate implementation itself (TKT-106u).
  - Deny-path telemetry (TKT-106v).
  - Doc syncs (TKT-106x).
  - Integration test updates (TKT-106w).
  - Exact deadline value for the G→P embedding call (set in implementation ticket's decision log per ADR-018b Deferred #1).

## Implementation details

- **G→P embedding RPC**: Proto service definition adds a new RPC (or modifies existing) where G is the client and P is the server. Request carries the query text + model context; response carries the 768-dim embedding vector. The P→G `SemanticRetrievalProxy` ANN call is removed from the proto (or deprecated) — G no longer receives the ANN call from P.
- **Gateway client config reversal**: In `apps/gateway` (NestJS), the gRPC client configuration that currently points to P (`AI_GRPC`/`PYTHON_AI`/`50053`) is changed to point to G. The `discovery.module.ts` provider wiring is updated accordingly. N's existing auth/session/tenant-validation pipeline is unchanged — only the dial target changes.
- **Proto stubs**: `csprng.search.v1` proto file updated with new G→P embedding RPC. Generated Go and Python stubs regenerated. The old P→G ANN RPC is removed or marked deprecated.
- **TKT-106p AC reversals**: TKT-106p's AC17 text updated from N→P to N→G; AC18 text updated from P→G to G→P. The ticket's decision log records the reversal with a dated row.
- **Interface boundaries**:
  - This ticket owns: the proto definition, the generated stubs, the gateway client config, and the TKT-106p AC text updates.
  - This ticket does NOT own: the G server-side handler implementation (that is the implementation that follows), the P server-side handler implementation, or the authz gate logic.

## Plan

1. Update `csprng.search.v1` proto: add G→P embedding RPC, remove/deprecate P→G ANN RPC.
2. Regenerate Go and Python stubs from updated proto.
3. Update gateway gRPC client config (`backends.ts`, `discovery.module.ts`) to dial G instead of P.
4. Update TKT-106p AC17/AC18 text to reflect N→G and G→P.
5. Verify: `go build ./...` passes; Python stubs import; gateway `tsc --noEmit` passes.
6. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and static analysis; record results in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-19 | Ticket cut for gRPC contract reorder as first implementation slice | ADR-018b names gRPC contract changes as "implementation prerequisites" — no other implementation work can start until the proto, stubs, and gateway config are updated. This is the foundation ticket. | Combining with authz gate implementation (rejected: proto/stub changes are a prerequisite for the gate, not parallel to it. The gate needs the G→P call to exist first.). |

## Acceptance criteria

- [ ] AC1: Proto file `csprng.search.v1` contains a G→P embedding RPC definition. Pass bar: `grep -r "Embed" proto/csprng/search/v1/*.proto` shows the new RPC; `grep -r "SemanticRetrieval" proto/csprng/search/v1/*.proto` shows the P→G ANN RPC removed or deprecated.
- [ ] AC2: Gateway gRPC client config dials G (not P). Pass bar: `grep -r "PYTHON_AI\|50053" apps/gateway/src/` returns no results; `grep -r "CORE_GRPC\|grpc.*core" apps/gateway/src/backends.ts` shows the new G target.
- [ ] AC3: Generated Go and Python stubs are current with updated proto. Pass bar: `go build ./apps/core/...` exits 0; `python -c "from apps.ai import search_pb2"` exits 0 (or equivalent import check).
- [ ] AC4: TKT-106p AC17 text updated to N→G. Pass bar: `grep -A2 "AC17" docs/tickets/TKT-106p-search-pipeline-production-wiring.md` shows N→G (not N→P).
- [ ] AC5: TKT-106p AC18 text updated to G→P. Pass bar: `grep -A2 "AC18" docs/tickets/TKT-106p-search-pipeline-production-wiring.md` shows G→P (not P→G).

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- The exact proto RPC name and shape (streaming vs unary) is an implementation detail to be resolved in the implementation ticket's decision log.
- The old P→G ANN RPC may need a deprecation period if other consumers exist — to be confirmed during implementation.
