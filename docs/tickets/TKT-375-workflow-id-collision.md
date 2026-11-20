<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-375 — Fix workflow-ID collision freezing tenant provisioning

- **Type:** bugfix
- **Priority:** P0
- **Tags:** backend, architecture
- **Status:** open
- **Responsible agent:** backend-dev (dispatch pointer)
- **Agents (lifecycle):** Supervisor (author/cutter); (pending) backend-dev (implementation); (pending) backend-testing; (pending) backend-lead (QA review); (pending) backend-lead (closer)
- **Created:** 2026-11-21
- **Linked sessions:** `docs/sessions/2026-11-21.md`

## Goal

A single `/complete` produces **both** workflow executions in `csprng-onboarding` — the `TenantLifecycle` edge and the `TenantProvisioning` run — so the tenant row settles `provisioning → active` and the admin page's `/status` poll terminates. No workflow-ID collision; each workflow type has its own deterministic dedup identity derived from `tenants.id` and the saga kind (ADR-049 D3).

## Reproduction (expected vs actual, where)

- **Where:** live walk, `POST /v1/tenants/{slug}/complete` against the running core (`./tmp/core`) + live Temporal `127.0.0.1:7233`, namespace `csprng-onboarding`.
- **Steps:** (1) run the walk through `/complete`; (2) query `temporal workflow list --address 127.0.0.1:7233 --namespace csprng-onboarding`; (3) watch admin `/status` poll.
- **Expected:** a `TenantLifecycle` (Completed) AND a `TenantProvisioning` execution; tenant reaches `active`; poll stops.
- **Actual (before fix):** only `TenantLifecycle` — walk's `tenant-provision-c03f9bc3-c24d-4e90-bf89-5bc6766baac4` COMPLETED with result `{Verdict:transitioned, From:wizard_in_progress, To:provisioning}`; **0** `TenantProvisioning` executions; `tenant.status` frozen at `provisioning`; `/status` polls forever.

## Root cause (verified by live reproduction)

- `TemporalCarrier.Enqueue` (`apps/core/internal/journey/temporal_carrier.go:185`) starts `LifecycleWorkflowName` (`TenantLifecycle`) with `ID = WorkflowIDForTenant(spec.TenantID)`.
- `TemporalWorkflowExecutor.Start` (`:93`) starts `e.Cfg.WorkflowType` (`TenantProvisioning`) with `ID = WorkflowIDForTenant(in.TenantID)`.
- Both resolve to the **same** `tenant-provision-<tenantID>` (`provision_workflow.go:86`) with `WorkflowIDReusePolicy = ALLOW_DUPLICATE_FAILED_ONLY` (`workflowIDReusePolicy()`).
- Temporal treats a duplicate ID as the same execution: the second `ExecuteWorkflow` returns the **existing run** (same runID, nil error) instead of starting a new one. `StartProvisioning` therefore "succeeds" without ever creating a provisioning run; `CompleteTenant` returns 202; nothing calls `SettleTenantRow` (`provision_workflow_complete.go:100`).
- Live probe confirmed: two `ExecuteWorkflow` calls with the same ID (different workflow types) → identical runID; final workflow type still `TenantLifecycle`; namespace counts `TenantLifecycle: 3 / TenantProvisioning: 0`.
- The comment at `temporal_workflow.go:36-40` claims the two are "on different dedup identities" — false in code; the implementer reused one ID for both.
- ADR-049 D3 requires the ID be derived from `tenants.id` **and the saga kind**; the current single-ID scheme drops the saga-kind component. The ADR deferred the *exact format* to a user ruling at the consuming cut, but the saga-kind distinction is part of D3's stated shape and must be restored to make the carrier correct.

## Scope

- In scope:
  - Give the two workflow types distinct deterministic IDs: keep provisioning `tenant-provision-<id>` (existing, preserves `RunningCount`/`StubVisibility` contract at `temporal_carrier.go:274,302`); add a lifecycle ID derived from tenant id + saga kind (e.g. `tenant-lifecycle-<id>`). Confine the change to the ID-derivation seam (`WorkflowIDForTenant` + a kind-aware variant) and the two call sites (`:93`, `:185`).
  - Regression AC: a live-Temporal test (env-gated, real client — NOT only testenv) asserting one `/complete` yields a `TenantProvisioning` execution distinct from the `TenantLifecycle` execution, and that the row reaches `active`.
  - Unit test at the ID seam: provisioning ID ≠ lifecycle ID for the same tenant; existing dedup (retry re-entry) still works within each kind.
- Out of scope / non-goals:
  - No change to workflow registration, retry policy, namespace, task queue, or the lifecycle D2 table.
  - No change to the fail-closed contract or wire messages.
  - No re-run of the already-stuck walk row (operator action after fix; record the recovery command).
  - No ADR text change (this restores D3's stated saga-kind distinction; if the user later rules an exact ID format, that rides its own by-addition ruling — record this as a follow-up).

## Implementation details

- Add a kind-aware ID helper in `apps/core/internal/journey/provision_workflow.go` next to `WorkflowIDForTenant` (`:86`): e.g. `WorkflowIDForTenantKind(tenantID, kind string) string` returning `<kind>-<tenantID>` with stable kind tokens `provision` and `lifecycle`. Keep `WorkflowIDForTenant` as the provisioning alias (`provision`) so `TemporalVisibility.RunningCount` (`:274`) and `StubVisibility.RunningCount` (`:302`) stay unchanged.
- `temporal_carrier.go:185` (`Enqueue`) uses the lifecycle ID; `:93` (`Start`) keeps the provisioning ID. Both keep `ALLOW_DUPLICATE_FAILED_ONLY`.
- Verify with the live venue (`127.0.0.1:7233`, disposable): drive one `/complete` (or call both start paths directly with a fresh tenant UUID) and assert via `temporal workflow list` that BOTH types appear with distinct IDs. Clean up probe executions (they auto-expire at 72h; terminate if running).
- Tests: extend `temporal_workflow_test.go` / a new `temporal_carrier_test.go` — IDs distinct per kind; retry re-entry dedup within a kind preserved. The live-venue check is env-gated (skip when no Temporal reachable), recorded as evidence in `## Verification`, not a hard unit-test dependency.

## Acceptance criteria

- [ ] **AC1 — IDs distinct.** `go test ./internal/journey/ -run '^TestWorkflowIDKindsDistinct$' -count=1 -v` → PASS: provisioning ID = `tenant-provision-<id>`, lifecycle ID = `tenant-lifecycle-<id>`, both deterministic, never equal.
- [ ] **AC2 — provisioning actually starts.** Live venue (real client, env-gated): after one `/complete`, `temporal workflow list --namespace csprng-onboarding` shows ≥1 `TenantProvisioning` execution distinct from the `TenantLifecycle` execution. Bar: record the list output in `## Verification`.
- [ ] **AC3 — row reaches active.** The stuck tenant (fresh walk or recovered row) reaches `active`; `/status` poll terminates. Bar: recorded observation + `SettleTenantRow` test still PASS.
- [ ] **AC4 — dedup within kind preserved.** Retry re-entry (`provisioning_failed → provisioning`) still dedups on the provisioning ID (existing `TestDedupOnRestart` / workflow-ID reuse tests PASS).
- [ ] **AC5 — no regressions.** 13 named 368a fixtures + 11 named 368g fixtures PASS; CLI mint PASS; `go build ./...`, `go vet ./...`, `go tool staticcheck -checks SA1019 ./internal/journey/...`, `go build -tags devfake ./...` exit 0; gofmt clean.
- [ ] **AC6 — doc integrity.** `node scripts/gate-doc-integrity.mjs` REGRESSION=0; stamp gates PASS.

## Verification

Record the live `temporal workflow list` output (both types) and the tenant's terminal status. Foreign dirty paths — notably `apps/core/internal/journey/service.go:442` diagnostic log line — are NOT yours; do not stage or revert them.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-21 | P0 bugfix, not a reclassify of 368g | 368g's lifecycle edge works (live Completed, correct terminal result); the defect is 368a's ID scheme collapsing two workflows into one. 368g stays done. | Reopening 368g (wrong owner); treating as "no workflow" (false — lifecycle ran). |
| 2026-11-21 | Distinct IDs via saga-kind component, keep provisioning ID stable | Restores ADR-049 D3's stated shape (id + saga kind); minimal change; preserves visibility query contract. | New long-running signal-driven single workflow (large redesign, ADR Deferred, not a bugfix); reverting fail-closed (hides the defect); same ID with ALLOW_DUPLICATE (loses dedup, wrong). |
| 2026-11-21 | Live-venue AC in addition to unit tests | testenv cannot reproduce a duplicate-ID collision across two real ExecuteWorkflow calls — exactly the gap that let 368a ship green and freeze the walk. | testenv-only AC (would miss this bug again). |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | backend-testing | QA gate: scoped `go test` + coverage + live-venue evidence | (pending) |
| (pending) | QA | Static gate: `go vet` + staticcheck SA1019 | (pending) |
| (pending) | backend-lead | Code review (QA stage) — grade A floor | (pending) |
| (pending) | devops-qa | Doc-integrity gate (FINAL, read-only) | (pending) |
| (pending) | backend-lead | Close verdict + commits | (pending) |
