<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-378 — Mark failed provisioning runs as Temporal FAILED so retry can re-enter

- **Type:** bugfix
- **Priority:** P0
- **Tags:** backend, architecture
- **Status:** open
- **Responsible agent:** backend-dev (dispatch pointer)
- **Agents (lifecycle):** Supervisor (author/cutter); (pending) backend-dev (implementation); (pending) backend-testing; (pending) backend-lead (QA review); (pending) backend-lead (closer)
- **Created:** 2026-11-21
- **Linked sessions:** `docs/sessions/2026-11-21.md`

## Goal

When a provisioning step fails, the Temporal workflow execution ends in status **FAILED** (not COMPLETED), so the `provisioning_failed → provisioning` retry edge can re-enter under the same workflow ID with `ALLOW_DUPLICATE_FAILED_ONLY`. Production can recover from any transient provisioning failure with no manual history deletion.

## Reproduction (expected vs actual, where)

- **Where:** live walk; `TenantProvisioning` workflow in `csprng-onboarding` for a tenant whose infra step fails. Observed on rows `c03f9bc3-…` and `ab0eb9c6-…` (old seed-failure runs).
- **Actual:** `temporal workflow describe` → `Status COMPLETED` with result `Succeeded:false`; row settles `provisioning_failed`. Retry returns 202 but creates NO new workflow (same ID, terminal-success → dedup refuses). Rows are permanently unrecoverable; operator must delete workflow history.
- **Expected:** a failed run → Temporal `Status FAILED`; retry starts a fresh run under the same ID (`ALLOW_DUPLICATE_FAILED_ONLY` permits re-entry after terminal FAILED); row can reach `provisioning` again.

## Root cause (verified)

- `ExecuteProvisioningWorkflow` (`provision_workflow.go`) returns `res` with `Succeeded:false` on step/email failure — **no error**.
- `ProvisioningWorkflow` (`temporal_workflow.go:201`) runs the settle activity (sets row `provisioning_failed`) then always `return res, nil` (`:~254`). So Temporal records the run COMPLETED even though the business result failed.
- `TemporalWorkflowExecutor.Start` / `TemporalCarrier.Enqueue` (`temporal_carrier.go:95,193`) use `WorkflowIDForTenantKind(tenantID, provision/lifecycle)` with `workflowIDReusePolicy()` = `ALLOW_DUPLICATE_FAILED_ONLY` (`temporal_workflow.go:293-298`).
- ADR-049 D2 row 5: retry edge = *"same workflow re-entered (workflowID dedup)"*; TKT-368a `:149`: `ALLOW_DUPLICATE_FAILED_ONLY` mirrors in-process dedup — *"terminal failure re-enters under the same workflowID."* The design assumes failures surface as workflow FAILED; they don't. Completed-with-failure-result is a terminal success to Temporal ⇒ dedup refuses re-entry ⇒ permanent wedge. This is a production self-healing defect, not just a stuck dev row.

## Scope

- In scope:
  1. `ProvisioningWorkflow` (`temporal_workflow.go`): after the settle activity, when `!res.Succeeded`, return a non-nil error (mask-only failure vocabulary — no PII/step error text) so Temporal marks the execution FAILED. The settle activity still runs first (row → `provisioning_failed`); the error is about run status, not row state.
  2. `LifecycleWorkflow` (`temporal_workflow.go:274`): consider the same for a refused terminal class — only if the retry re-entry contract requires it; record the decision. The provisioning run is the decisive one for this bug.
  3. Tests: with a fake `temporalClientPort` / testenv, a failed step yields a workflow whose terminal status is FAILED (not COMPLETED); a subsequent `Start` with the same ID + `ALLOW_DUPLICATE_FAILED_ONLY` creates a NEW run (distinct runID). Positive: a successful run still ends COMPLETED and dedups.
  4. Live-venue evidence (env-gated): drive a provisioning run that fails an infra step (or use an injected failure), show `temporal workflow describe` status FAILED, then retry → new run. Record in `## Verification`.
- Out of scope / non-goals:
  - No change to the workflow ID scheme (TKT-375), retry-replay (TKT-376), seed removal (TKT-377), state model, or wire vocabulary.
  - No change to the 5 infra steps / noop email final step.
  - No live-state mutation of the two historical stuck rows (`c03f9bc3-…`, `ab0eb9c6-…`) — those are artifacts of the old binary; recovery of them is an operator action. This ticket fixes the general prod case going forward.
  - No ADR text change; record the contract clarification in the decision log (ADR-049 D2 row 5 / TKT-368a `:149` already pin re-entry; this makes the code honor it).

## Implementation details

- `temporal_workflow.go` `ProvisioningWorkflow`: keep the settle activity call as-is; after it, `if !res.Succeeded { return res, <error> }`. Use the existing `settleFailureVocabulary(res)` (mask-only code) as the error message or a typed error — never the raw step error text (AC9 privacy). Ensure the error is non-nil so the SDK records WorkflowExecutionFailed.
- Consider `temporal.NewApplicationError` with a non-retryable flag so the worker doesn't retry the whole workflow on top of activity retries (the activities already retried per policy). Record the choice.
- Tests: extend `temporal_workflow_test.go` — a fixture driving a failed step through the SDK-boundary invoke, asserting the workflow returns an error; a testenv test asserting terminal status FAILED and that a second start with the same ID yields a new run (or, if testenv can't show status, assert the error return at the wrapper + the reuse policy pin at the client call, and record the live-venue bar separately).
- Do NOT change `SettleTenantRow` — it must still settle the row `provisioning_failed` on the failed leg.

## Acceptance criteria

- [ ] **AC1 — failed run is FAILED.** Test: a provisioning run with a failed infra step returns a non-nil workflow error. Bar: `go test ./internal/journey/ -run '^TestFailedProvisionWorkflowIsFailed$' -count=1 -v` → PASS (or recorded name).
- [ ] **AC2 — retry re-enters.** A second `Start` with the same tenant + `ALLOW_DUPLICATE_FAILED_ONLY` after a FAILED run creates a new execution (distinct runID) in testenv/live. Bar: recorded evidence.
- [ ] **AC3 — row still settles failed.** `SettleTenantRow` on failed leg still sets row `provisioning_failed` (existing tests PASS).
- [ ] **AC4 — success unchanged.** A successful provisioning run ends COMPLETED, `Succeeded:true`, dedups (existing fixtures PASS).
- [ ] **AC5 — no privacy leak.** The failure error carries mask-only vocabulary, no step error text / PII (existing `TestHistoryEnvelopePrivacy` + new assertion PASS).
- [ ] **AC6 — no regressions + doc integrity.** 24/24 368a/368g named fixtures PASS; retry/dedup/idempotency PASS; build/vet/staticcheck SA1019/devfake exit 0; `node scripts/gate-doc-integrity.mjs` REGRESSION=0; stamp gates PASS.

## Verification

Record: `temporal workflow describe` showing a deliberately-failed run in status FAILED, and a subsequent retry producing a new runID (live venue, env-gated). Foreign dirty paths are NOT yours — do not stage/revert.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-21 | Return a workflow error on failed result so Temporal marks FAILED | ADR-049 D2 row 5 and TKT-368a `:149` pin re-entry on terminal FAILED; COMPLETED-with-failure-result is a terminal success to Temporal and permanently blocks retry. Failing the run honors the existing dedup contract with a one-line semantic fix. | Deleting workflow history manually (unacceptable in prod — no self-healing); changing IDReusePolicy to ALLOW_DUPLICATE (would allow duplicate successful runs, break exactly-once); changing the ID scheme (large redesign; TKT-375 just fixed it). |
| 2026-11-21 | P0 | Any transient provisioning failure in prod produces an unrecoverable row. | Lower priority (prod cannot self-heal). |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | backend-testing | QA gate: scoped `go test` + coverage | (pending) |
| (pending) | QA | Static gate: `go vet` + staticcheck SA1019 | (pending) |
| (pending) | backend-lead | Code review (QA stage) — grade A floor | (pending) |
| (pending) | devops-qa | Doc-integrity gate (FINAL, read-only) | (pending) |
| (pending) | backend-lead | Close verdict + commits | (pending) |
