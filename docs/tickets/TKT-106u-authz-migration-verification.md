<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Authz-logic migration verification — pre-implementation gate for ADR-018b reorder

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, security, architecture
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`
- **Parent ticket:** [TKT-106](TKT-106-search-pipeline-implementation.md) (full search pipeline implementation)

## Goal

Every authz check that exists today in N, P, or G is enumerated, mapped to its new location in the `N→G→P→G→N` topology, and a negative test per check is specified. This is a pre-implementation gate: no ADR-018b implementation starts until the inventory is complete and the negative tests are specified.

## Background / context

ADR-018b (accepted 2026-10-19) reorders the v1 discovery pipeline from `N→P→G→N` to `N→G→P→G→N`. The ADR's Deferred #2 states: "the implementation ticket must enumerate every authz check that exists today (in N, P, or G), map each to its new location, and ship a negative test per check that fails if the check does not fire." The Consequences section makes this a pre-implementation gate owned by backend-lead with security.

The current topology has authz logic split across N (session validation, tenant identity extraction) and implicit checks in P or G. The reorder places G's authz gate as the first server-side stage. A check that was implicitly triggered by the `N→P→G` ordering may not fire in the `N→G→P→G` ordering — this is a security regression risk.

Key references:
- [ADR-018b](../adr/ADR-018b-discovery-pipeline-topology-reorder.md) — accepted ADR; Deferred #2, Consequences, §Session/tenant context propagation
- [module-subsystem.md](../architecture/module-subsystem.md) — line 69: cross-runtime tenant identity rule

## Scope

- In scope:
  - Inventory of every authz check in N (NestJS gateway): session validation, tenant extraction, rate limiting, role checks, any route-level guards.
  - Inventory of every authz check in P (Python FastAPI/vLLM): tenant validation, any implicit authz in the embedding path.
  - Inventory of every authz check in G (Go core): tenant context resolution, any existing authz in the ANN path.
  - Mapping of each check to its new location in `N→G→P→G→N`.
  - A negative test per check that fails if the check does not fire in the new topology.
  - Specification of the sync CLI test harness shape that exercises the G authz gate without P (ADR-018b Deferred #4 — harness design owned by backend-testing, but specified here).
- Out of scope / non-goals:
  - Implementation of the authz gate itself (that follows this gate ticket).
  - gRPC contract changes (TKT-106t — prerequisite).
  - Deny-path telemetry implementation (TKT-106v).
  - The exact test harness code (owned by backend-testing; this ticket specifies what must be tested).

## Implementation details

- **Inventory format**: A table or list enumerating each authz check with columns: check name, current location (N/P/G), current trigger (what causes it to fire), new location in `N→G→P→G→N`, new trigger, and negative test description.
- **Mapping rules**:
  - N's session validation and tenant identity extraction stay in N (unchanged — ADR-018b preserves N's auth boundary).
  - N's rate limiting stays in N (ADR-018b decision: "rate-limit enforcement at N is preserved as a security control").
  - G's independent session/tenant assertion validation is new (per module-subsystem.md:69) — G validates the session/tenant assertion from N independently.
  - G's authz gate (role perms, tenant visibility) is new — the single authorization decision point for search.
  - Any authz that was implicit in P (e.g., tenant validation on the P side) must be explicitly mapped: either moved to G's gate or preserved as an independent validation in P per the cross-runtime trust invariant.
- **Negative tests**: Each test must verify that the authz check fires (denies) when it should. A check that silently fails to fire is a security regression. Tests follow the non-skippable pattern from ADR-018a P4.
- **Interface boundaries**:
  - This ticket owns: the inventory, the mapping, the negative test specifications.
  - This ticket does NOT own: the test execution (owned by backend-testing per ADR-018b Deferred #4), the authz gate implementation, or the gRPC contract.

## Plan

1. Enumerate all authz checks in N (grep for guards, interceptors, middleware in `apps/gateway/src/`).
2. Enumerate all authz checks in P (grep for auth deps, tenant validation in `apps/ai/`).
3. Enumerate all authz checks in G (grep for tenant context resolution, authz in `apps/core/`).
4. Map each check to its new location; identify checks that may not fire in `N→G→P→G→N`.
5. Specify a negative test per check (test name, input, expected deny behavior).
6. Review mapping with security agent.
7. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and static analysis; record results in `## Audit`.
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-19 | Authz migration verification cut as a pre-implementation gate ticket (P2) | ADR-018b Consequences: "no implementation starts until the existing-authz-check inventory is complete and the negative tests are specified." This blocks all other implementation work and is security-critical — a check that silently fails to fire is a security regression. P2 reflects the blocking breadth (all other ADR-18b tickets depend on this). | Making this a non-blocking follow-up (rejected: ADR-18b explicitly names it a pre-implementation gate, not a follow-up. A silent authz regression in the reorder is a security breach.). Combining with the implementation ticket (rejected: the gate must pass BEFORE implementation starts — combining them would allow implementation to proceed before the inventory is verified.). |

## Acceptance criteria

- [ ] AC1: Every authz check in N is enumerated with its current trigger and new location. Pass bar: inventory table in `## Implementation details` or referenced doc lists all N authz checks; `grep -r "guard\|interceptor\|middleware\|auth" apps/gateway/src/` cross-referenced.
- [ ] AC2: Every authz check in P is enumerated with its current trigger and new location. Pass bar: inventory table lists all P authz checks; `grep -r "auth\|tenant\|validate" apps/ai/` cross-referenced.
- [ ] AC3: Every authz check in G is enumerated with its current trigger and new location. Pass bar: inventory table lists all G authz checks; `grep -r "tenant\|authz\|authorize" apps/core/` cross-referenced.
- [ ] AC4: Each check is mapped to its new location in `N→G→P→G→N`. Pass bar: every row in the inventory has a non-empty "new location" column.
- [ ] AC5: A negative test is specified per check. Pass bar: every row in the inventory has a non-empty "negative test" column with test name, input, and expected deny behavior.
- [ ] AC6: Security agent reviews the mapping and signs off. Pass bar: dated decision-log row from security agent confirming the mapping is complete and no check is silently dropped.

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

- The exact set of authz checks may be larger than initially expected — implicit checks (e.g., a middleware that rejects based on header presence) must be included.
- Some checks may not have a clean 1:1 mapping — the decision log must record how these are handled (e.g., split, merged, or duplicated per the cross-runtime trust invariant).
