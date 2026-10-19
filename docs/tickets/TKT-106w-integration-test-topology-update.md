<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Integration test updates for N→G→P→G→N topology reorder

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, testing, architecture
- **Status:** draft
- **Responsible agent:** backend-testing
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`
- **Parent ticket:** [TKT-106](TKT-106-search-pipeline-implementation.md) (full search pipeline implementation)

## Goal

Existing integration tests that exercise the `N→P→G→N` path are updated for the `N→G→P→G→N` topology. TKT-106p AC4, AC7, and AC9 — which test the full composed path through the orchestrator — are updated to reflect the new call order and the new authz gate behavior.

## Background / context

ADR-018b (accepted 2026-10-19) reorders the v1 discovery pipeline from `N→P→G→N` to `N→G→P→G→N`. The Consequences section states: "On acceptance, TKT-106p AC4/AC7/AC9 integration tests are updated for the new topology. Owned by backend-testing."

TKT-106p (done) wired the `N→P→G→N` topology on gRPC. Its AC4, AC7, and AC9 exercise the full composed path. These tests will break under the new topology because:
- N now calls G (not P) as the first server-side hop.
- G now calls P for embedding (new call direction).
- G runs ANN locally (the P→G ANN call disappears).
- The authz gate fires in G before P is called.

Key references:
- [ADR-018b](../adr/ADR-018b-discovery-pipeline-topology-reorder.md) — accepted ADR; Consequences, §Risks / open questions (existing integration tests)
- [TKT-106p](TKT-106p-search-pipeline-production-wiring.md) — `done`; AC4/AC7/AC9 to be updated
- [TKT-106g](TKT-106g-e2e-integration.md) — end-to-end integration + live proof

## Scope

- In scope:
  - TKT-106p AC4 updated for `N→G→P→G→N`.
  - TKT-106p AC7 updated for `N→G→P→G→N`.
  - TKT-106p AC9 updated for `N→G→P→G→N`.
  - Any other integration tests that exercise the full composed path and break under the reorder.
  - Test fixtures/mocks updated for the new call order (G→P embedding mock replaces P→G ANN mock).
  - Sync CLI test harness exercises the G authz gate without P (ADR-018b Deferred #4 — topology enables it).
- Out of scope / non-goals:
  - gRPC contract changes (TKT-106t — prerequisite).
  - Authz migration verification (TKT-106u — pre-implementation gate).
  - Deny-path telemetry tests (TKT-106v owns the counter; this ticket may add tests that verify the counter fires, but the counter implementation is TKT-106v).
  - Doc syncs (TKT-106x).

## Implementation details

- **AC4 update**: The test that exercises the full path must be updated to expect N→G→P→G→N call order. Mock expectations change: G is called first (not P), P is called by G (not N). The test asserts the new call order.
- **AC7 update**: Similar update — the composed orchestrator test must reflect the new stage order.
- **AC9 update**: The production wiring test must verify G→P embedding call (not P→G ANN call) and N→G gateway dial (not N→P).
- **Mock updates**: The P→G ANN mock is replaced by a G→P embedding mock. The mock returns a 768-dim embedding vector to G.
- **Sync CLI harness**: The test harness that exercises the G authz gate without P — the topology enables this because the gate fires before P is dialed. The harness design is owned by backend-testing (ADR-018b Deferred #4).
- **Interface boundaries**:
  - This ticket owns: the test files, the test fixtures, the mock definitions, and the sync CLI harness.
  - This ticket does NOT own: the production code changes (TKT-106t and the implementation tickets), the gRPC proto (TKT-106t), or the authz gate logic (TKT-106u).

## Plan

1. Identify all integration tests that exercise the full composed path (grep for `N→P→G`, `SemanticRetrieval`, `orchestrator` in test files).
2. Update TKT-106p AC4 test for new call order.
3. Update TKT-106p AC7 test for new call order.
4. Update TKT-106p AC9 test for new call order.
5. Update mocks/fixtures: replace P→G ANN mock with G→P embedding mock.
6. Update or create sync CLI test harness for authz gate without P.
7. Run full integration suite; verify green.
8. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and static analysis; record results in `## Audit`.
9. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-19 | Integration test updates cut as a separate ticket owned by backend-testing | ADR-18b Consequences: "TKT-106p AC4/AC7/AC9 integration tests are updated for the new topology. Owned by backend-testing." The test updates are a distinct lane from the contract changes (TKT-106t) and the authz gate (TKT-106u). The tests must be updated AFTER the contract changes land but the ticket can be cut in parallel. | Combining with TKT-106t (rejected: TKT-106t is the contract/prerequisite work owned by backend-lead; test updates are owned by backend-testing per the ADR. Different owners, different lanes.). |

## Acceptance criteria

- [ ] AC1: TKT-106p AC4 test updated for `N→G→P→G→N` and passes. Pass bar: test command exits 0; test output shows the new call order asserted.
- [ ] AC2: TKT-106p AC7 test updated for `N→G→P→G→N` and passes. Pass bar: test command exits 0; test output shows the new call order asserted.
- [ ] AC3: TKT-106p AC9 test updated for `N→G→P→G→N` and passes. Pass bar: test command exits 0; test output shows the new call order asserted.
- [ ] AC4: All other integration tests that exercise the full path are updated and pass. Pass bar: `go test ./...` (or equivalent integration suite command) exits 0.
- [ ] AC5: Sync CLI test harness exercises the G authz gate without P. Pass bar: test command exits 0; test output shows the authz gate allow/deny paths exercised without P in the environment.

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

- The exact set of tests that break under the reorder may be larger than AC4/AC7/AC9 — a full sweep of integration test files is needed.
- The sync CLI test harness design is owned by backend-testing (ADR-018b Deferred #4) — this ticket specifies what it must test, but the harness implementation may need its own subticket if it is non-trivial.
