<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Deny-path telemetry — denied search counter bucketed by tenant_id and denial cause

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, observability
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-19
- **Linked sessions:** `docs/sessions/2026-10-19.md`
- **Parent ticket:** [TKT-106](TKT-106-search-pipeline-implementation.md) (full search pipeline implementation)

## Goal

Deny-path telemetry ships as part of the ADR-018b reorder: a denied search counter in G, bucketed by `tenant_id` and denial cause. This is a security monitoring requirement — a spike in authz denials can indicate an attacker probing the gate, a misconfigured role, or a tenant-visibility bug.

## Background / context

ADR-018b (accepted 2026-10-19) Deferred #3 states: "denied searches are a key abuse signal. The implementation must ship deny-path metrics (denied search counter, bucketed by tenant_id and denial cause) as part of the reorder — not as a follow-up." The Consequences section confirms: "deny-path telemetry ships as part of the reorder — not as a follow-up. Owned by backend-lead with security."

The deny-path response shape is defined in ADR-018b: G returns the standard deny response to N (same shape N already returns for unauthorized requests — e.g. 403 with empty result set). The reason field is generic and uniform across all denial causes (prevents oracle). The reason may be logged internally with full specificity but the caller-visible reason is a single opaque "search not permitted" indicator.

Key references:
- [ADR-018b](../adr/ADR-018b-discovery-pipeline-topology-reorder.md) — accepted ADR; Deferred #3, Consequences, §Decisions (deny response shape)
- [TKT-106f](TKT-106f-observability-audit.md) — observability + audit; consistent with the existing audit logging contract

## Scope

- In scope:
  - Denied search counter metric in G, incremented on every authz denial at the authz gate.
  - Counter bucketed by `tenant_id` (which tenant was denied).
  - Counter bucketed by `denial cause` (role insufficient, tenant visibility denied, etc. — internally specific, not caller-visible).
  - Integration with the existing observability stack (consistent with TKT-106f audit logging contract).
  - The telemetry ships in the same change as the reorder — not as a follow-up.
- Out of scope / non-goals:
  - The authz gate implementation itself (TKT-106u specifies the checks; this ticket adds telemetry to the gate).
  - Caller-visible deny response shape (defined in ADR-018b; unchanged).
  - Alerting/threshold configuration on the counter (that is an ops concern; this ticket ships the counter).

## Implementation details

- **Counter implementation**: A Prometheus counter (or equivalent metrics primitive) in G's authz gate, incremented when the gate denies a search. Metric name follows existing naming conventions in the codebase (e.g., `csprng_search_denied_total`).
- **Bucket dimensions**:
  - `tenant_id`: the verified tenant extracted by G's independent session/tenant validation (per module-subsystem.md:69).
  - `denial cause`: an internal enumeration (e.g., `role_insufficient`, `tenant_visibility_denied`, `rate_limit_exceeded`). This is the internally-specific reason — it is logged/metered but NOT returned in the caller-visible response (per ADR-018b: the caller-visible reason is generic).
- **Interface boundaries**:
  - This ticket owns: the counter metric definition, the bucket labels, the increment call sites in the authz gate.
  - This ticket does NOT own: the authz gate logic itself (TKT-106u), the deny response shape (ADR-018b), or the observability stack configuration (TKT-106f owns the pipeline).

## Plan

1. Define the metric name and labels in G's metrics/observability package.
2. Add increment call site in the authz gate (or its vicinity) — fires on every denial.
3. Verify the metric is emitted: run G locally, trigger a deny, check the metrics endpoint.
4. Document the metric in the observability runbook or TKT-106f references.
5. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and static analysis; record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-19 | Deny-path telemetry cut as a separate ticket, shipped as part of the reorder | ADR-106b Deferred #3 + Consequences: "deny-path telemetry ships as part of the reorder — not as a follow-up." This is a security monitoring requirement with its own ACs and gate. Cut as a separate ticket to keep the authz gate implementation and the telemetry independently reviewable. | Including in the authz gate implementation ticket (rejected: the gate ticket (TKT-106u) is a pre-implementation verification gate; the telemetry is implementation work. Mixing them would blur the gate.). Shipping as a follow-up (rejected: ADR-18b explicitly forbids this — "not as a follow-up."). |

## Acceptance criteria

- [ ] AC1: A denied search counter metric exists in G. Pass bar: `grep -r "denied\|deny.*count\|search_denied" apps/core/` shows the metric definition; metric is registered in the metrics pipeline.
- [ ] AC2: The counter is bucketed by `tenant_id`. Pass bar: the metric label set includes `tenant_id`; `grep -r "tenant_id" apps/core/internal/metrics/` (or equivalent) shows the label on the denied counter.
- [ ] AC3: The counter is bucketed by `denial cause`. Pass bar: the metric label set includes a cause/dimension label; internal enumeration values are documented in the ticket or code.
- [ ] AC4: The counter increments on every authz denial. Pass bar: integration test triggers a deny and asserts the counter incremented; test output pasted in `## Verification`.
- [ ] AC5: The metric is documented in the observability runbook or TKT-106f references. Pass bar: `grep -r "denied.*search\|search_denied" docs/` shows the documentation entry.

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

- The exact metric name and label vocabulary must be consistent with existing metrics in the codebase — implementation must check TKT-106f and the existing metrics package.
- The `denial cause` enumeration must be specific enough for security monitoring but must not leak into the caller-visible response (ADR-018b: generic reason). The implementation must ensure the internal cause is only in the metric/log, not the response.
