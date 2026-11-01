<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Close the D26c gRPC transport fold for slot-off-schedule and target-provider-unavailable workflow errors

- **Type:** patch
- **Priority:** P2
- **Tags:** backend, booking, api
- **Status:** draft
- **Responsible agent:** supervisor (dispatch pointer; implementer named below)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-11-01); implementer (pending); testing (pending); QA (pending); closer (pending)
- **Created:** 2026-11-01
- **Linked sessions:** `docs/sessions/2026-11-01.md`

## Goal

An off-schedule booking create stops answered `500`-class at the transport: `mapWorkflowErrorToGRPC` (`apps/core/internal/server/booking_grpc.go:324-333`) maps the stable Temporal activity-error types `slot-off-schedule` and `target-provider-unavailable` to their D26c answer classes instead of falling through to `codes.Internal`, so ADR-039 D20c's wire distinction ("422 ONLY on a positive off-schedule determination") is actually reachable end to end.

## Background / context

Found during TKT-302's promotion pre-flight round 2 (lane B, defect F3, verified against the tree): the saga/Temporal half of the fold IS landed (`workflow.go` `activityError` sends stable non-retryable types `slot-unavailable`, `slot-off-schedule`, `target-provider-unavailable`), but the gRPC leg maps ONLY `ErrorTypeSlotUnavailable` → `InvalidArgument` (`booking_grpc.go:328-331`). `slot-off-schedule` and `target-provider-unavailable` fail through to `codes.Internal, "workflow execution: ..."` (`:332`) — the exact text the user saw on 2026-11-01. ADR-039 D26c pins the answer classes; D26a's declared fold (per the ADR ~`:401`) names the booking package as the fold owner, but the tree-true transport today is `mapWorkflowErrorToGRPC`.

## Scope

- In scope: the additional mapping rows in `mapWorkflowErrorToGRPC` + a table-driven test covering all three activity types and the fall-through; the exact row semantics below.
- Out of scope / non-goals: no sentinel/error-mapping change in `booking` (port frozen; `activityError` rows landed); no gateway-side HTTP mapping work — if the gateway's invalid-argument→HTTP rendering needs a change for D26c's 409-vs-422 split, that is named and escalated in this ticket's Risks, not edited here.

## Implementation details

- `slot-off-schedule` → `status.Errorf(codes.InvalidArgument, "requested slot is outside the provider schedule: %s", appErr.Message())` — the D26c VALIDATION_FAILED class (a positive off-schedule determination is a refusal, not an infrastructure fault).
- `target-provider-unavailable` → `status.Errorf(codes.InvalidArgument, "target provider is not bookable: %s", appErr.Message())` — an unknown/unbookable target is a request problem, same shape as the existing `slot-unavailable` row.
- `slot-unavailable` row unchanged; everything else UNCHANGED fall-through to `codes.Internal`.
- Boundary: consumes the frozen `booking.ErrorType*` constants (owner: the sentinel lane, landed); this ticket's half is exactly the mapping rows + test.

## Plan

1. Promotion review loop (draft pre-flight) — as for TKT-302.
2. Implementer: mapping rows + table-driven test (`mapWorkflowErrorToGRPC` constructor errors via `temporal.NewNonRetryableApplicationError`).
3. QA gate (testing + QA + team lead code review, `A` floor) then lead close-out, per the QA gate workflow.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-01 | Patch ticket, scoped to the two mapping rows + test; the gateway 409-vs-422 HTTP rendering question is escalated in Risks, not edited | TKT-302's promotion round 2 (lane B, F3) proved the fold is dead at this exact point; two rows is the smallest change that makes D26c reachable. The 409/422 distinction for the OCCUPIED class needs the gateway's code→HTTP map read first — a different defect class, named here for the reviewer, not silently skipped | Folding inside ADR-native positioning rejected: transport contract — the layers below the transport keep pass-through so the workflowError leg stays owned by the ADR |

## Acceptance criteria

- [ ] AC1 — `cd apps/core && go test ./internal/server/ -run 'TestMapWorkflowErrorToGRPC' -count=1` → exit 0, table-driven rows asserting: `slot-unavailable` → `InvalidArgument` (message retained), `slot-off-schedule` → `InvalidArgument` with the schedule message, `target-provider-unavailable` → `InvalidArgument`, unmapped/nil → unchanged fall-through/nil.
- [ ] AC2 — Full gates: `go vet ./...` exit 0; scoped suites green (same venue caveat wording as TKT-302 AC3 applies when the venue is down).

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```
<command> → <exit 0 + summary>
```

## Files touched (TKT-303)

| File | Change | Commit |
| ---- | ------ | ------ |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- The occupied (`slot-unavailable`) class today renders `InvalidArgument` at the gRPC leg; D26c's wire table says occupied = 409 `SLOT_UNAVAILABLE` vs off-schedule 422 `VALIDATION_FAILED`. Whether the gateway maps these codes to distinguishable HTTP responses is UNVERIFIED — verify during implementation; if the gateway needs its own change, record it and cut/extend a gateway ticket rather than expanding this one.
