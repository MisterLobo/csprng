<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-378 — Mark failed provisioning runs as Temporal FAILED so retry can re-enter

- **Type:** bugfix
- **Priority:** P0
- **Tags:** backend, architecture
- **Status:** done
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

- **Close note (resolution, 2026-11-21):** Symptom — a failed infra step produced a run recorded `COMPLETED` with `Succeeded:false`; the retry's `ALLOW_DUPLICATE_FAILED_ONLY` dedup saw a terminal *success* and refused re-entry, permanently wedging the row (operator had to delete workflow history). Root cause — `ProvisioningWorkflow` returned the failed result with a **nil** error, so Temporal marked the execution COMPLETED despite the business failure. Fix — return a typed, non-retryable `ProvisioningFailed` ApplicationError on `!res.Succeeded` with a mask-only message (`temporal_workflow.go:257-268`), so Temporal records FAILED and retry re-enters under the same workflowID. **Idempotency confirmation (context, not an AC):** per the established TKT-368/368a provisioning contract, all 5 provisioning steps are idempotent, so re-entry after FAILED converges to the same target state with no duplicate side effects.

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

- [x] **AC1 — failed run is FAILED.** Test: a provisioning run with a failed infra step returns a non-nil workflow error. Bar: `go test ./internal/journey/ -run '^TestFailedProvisionWorkflowIsFailed$' -count=1 -v` → PASS (or recorded name). **Evidence:** `TestFailedProvisionWorkflowIsFailed` PASS — non-nil typed `*temporal.ApplicationError`, `Type()=="ProvisioningFailed"`, `NonRetryable()==true`; live `temporal workflow describe` → `Status FAILED`.
- [x] **AC2 — retry re-enters.** A second `Start` with the same tenant + `ALLOW_DUPLICATE_FAILED_ONLY` after a FAILED run creates a new execution (distinct runID) in testenv/live. Bar: recorded evidence. **Evidence:** live retry under the same workflowID creates distinct runID `4f3a6a1d-e311-4207-9cd2-8ec7d22a12a7` (from FAILED run `73065b63-f92b-4733-b2e6-54c1ab509283`); hermetic `TestFailedRunReusePolicyPin` PASS (same ID + reuse policy on both Starts).
- [x] **AC3 — row still settles failed.** `SettleTenantRow` on failed leg still sets row `provisioning_failed` (existing tests PASS). **Evidence:** `TestFailedProvisionWorkflowIsFailed` asserts settle fired with `Succeeded:false` and `FailureReason=="provisioning_failed"`; existing settle/row fixtures PASS within the 40/40 set.
- [x] **AC4 — success unchanged.** A successful provisioning run ends COMPLETED, `Succeeded:true`, dedups (existing fixtures PASS). **Evidence:** existing `TestWorkerRegistration` success leg PASS — COMPLETED / `Succeeded:true` / dedups; 40/40 named regression fixtures PASS.
- [x] **AC5 — no privacy leak.** The failure error carries mask-only vocabulary, no step error text / PII (existing `TestHistoryEnvelopePrivacy` + new assertion PASS). **Evidence:** `TestHistoryEnvelopePrivacy` PASS; `TestFailedProvisionWorkflowIsFailed` injects a slug + step detail and asserts both absent from the error; live `DO-NOT-LEAK` scan count 0.
- [x] **AC6 — no regressions + doc integrity.** 24/24 368a/368g named fixtures PASS; retry/dedup/idempotency PASS; build/vet/staticcheck SA1019/devfake exit 0; `node scripts/gate-doc-integrity.mjs` REGRESSION=0; stamp gates PASS. **Evidence:** 40/40 named fixtures PASS (superset of the 24/24 bar), RC=0; `go build` / `go vet` / `go tool staticcheck -checks SA1019` / `go build -tags devfake` all exit 0, gofmt clean; `node scripts/gate-doc-integrity.mjs` exit 0 REGRESSION=0; stamp-order/future/filename gates PASS. Coverage 77.1% package, `ProvisioningWorkflow` 81.1%.

## Verification

Record: `temporal workflow describe` showing a deliberately-failed run in status FAILED, and a subsequent retry producing a new runID (live venue, env-gated). Foreign dirty paths are NOT yours — do not stage/revert.

### Fix landed (production change)

- `apps/core/internal/journey/temporal_workflow.go:257-268` — `ProvisioningWorkflow`, after the unchanged `SettleTenant` activity, now returns a non-nil, non-retryable `ProvisioningFailed` ApplicationError when `!res.Succeeded`; message = `"journey: provisioning run failed (" + settleFailureVocabulary(res) + ")"`. Settle still runs first and still settles the row `provisioning_failed` (AC3). No other production file changed; `LifecycleWorkflow` deliberately untouched (decision log above).

### Static gates (all exit 0, no output), from `apps/core`

- `go build ./...` → 0; `go vet ./...` → 0; `go tool staticcheck -checks SA1019 ./internal/journey/...` → 0; `go build -tags devfake ./...` → 0; `gofmt -l` on both touched Go files → empty.

### Tests

- AC1 bar: `go test ./internal/journey/ -run '^TestFailedProvisionWorkflowIsFailed$' -count=1 -v` → `--- PASS`. Asserts non-nil error, typed `*temporal.ApplicationError`, `Type()=="ProvisioningFailed"`, `NonRetryable()==true`, mask code `provisioning_failed` present, injected step text / slug absent, settle fired with `Succeeded:false` and `FailureReason=="provisioning_failed"`.
- AC2 hermetic half: `TestFailedRunReusePolicyPin` PASS — same `WorkflowIDForTenant` on both Starts with `ALLOW_DUPLICATE_FAILED_ONLY`. (The in-memory testsuite/stub have no workflowID-dedup notion; the distinct-runID observation is the live bar below.)
- AC4/AC6 regression set: 40/40 named fixtures PASS in one scoped `-run` (13 368a + 26 368g/retry/dedup/idempotency + 2 TKT-378); `TestTemporalNamespaceSeam` (config) PASS. Existing `TestWorkerRegistration` success leg still COMPLETED/`Succeeded:true`/dedups; its failure leg now asserts the workflow error.
- Full `go test ./internal/journey/ -count=1` → RC=1 on the **pre-existing/foreign** `codeOf(nil)` panic family (`TestCreatePaymentSetupIntentBackendAbsent503`, `payment_test.go:250` via `service_test.go:122`) — disclosed, not attributable to this ticket, excluded by the `-run` selection; `payment.go`/`service.go` untouched by this lane. Discriminant + venue-gated DB failures likewise pre-existing/foreign.

### Live venue (127.0.0.1:7233, `csprng-onboarding`) — AC2 evidence

Isolated ephemeral worker on a **distinct task queue** `tkt378-verify-…` (shared `TenantProvisioning` worker untouched), fresh tenant `378aaaa0-0000-4000-8000-495862042050`, first infra step fails via injected fake (settle fake succeeds), worker stopped after the run. Protected rows `c03f9bc3-…` / `ab0eb9c6-…` untouched.

- `temporal workflow describe --namespace csprng-onboarding --workflow-id tenant-provision-378aaaa0-0000-4000-8000-495862042050 --run-id 73065b63-f92b-4733-b2e6-54c1ab509283` → `Status FAILED`, `Failure Message: journey: provisioning run failed (provisioning_failed)` (no PII; `DO-NOT-LEAK` scan count 0). SDK error: `type: ProvisioningFailed, retryable: false`.
- Retry, same workflowID + `ALLOW_DUPLICATE_FAILED_ONLY` → new runID `4f3a6a1d-e311-4207-9cd2-8ec7d22a12a7` (distinct from `73065b63-…`) — terminal FAILED re-enters; the COMPLETED-with-failure-result wedge is gone.
- Pre-existing `tenant-provision-ab0eb9c6-…` still `Completed`, `c03f9bc3-…` untouched — historical artifacts of the old binary; operator action, out of scope.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-21 | Return a workflow error on failed result so Temporal marks FAILED | ADR-049 D2 row 5 and TKT-368a `:149` pin re-entry on terminal FAILED; COMPLETED-with-failure-result is a terminal success to Temporal and permanently blocks retry. Failing the run honors the existing dedup contract with a one-line semantic fix. | Deleting workflow history manually (unacceptable in prod — no self-healing); changing IDReusePolicy to ALLOW_DUPLICATE (would allow duplicate successful runs, break exactly-once); changing the ID scheme (large redesign; TKT-375 just fixed it). |
| 2026-11-21 | P0 | Any transient provisioning failure in prod produces an unrecoverable row. | Lower priority (prod cannot self-heal). |
| 2026-11-21 | Use `temporal.NewApplicationErrorWithOptions` with error type `ProvisioningFailed`, `NonRetryable: true`, and a message built only from `settleFailureVocabulary(res)` | The SDK v1.49.0 `NewApplicationError(message, errType, details...)` signature has no retryable bool — the non-retryable flag lives in `ApplicationErrorOptions`, and the typed `errType` gives the failure a stable, PII-free identity the tests can assert. Returning it from `ProvisioningWorkflow` marks the run FAILED (the reuse contract) while `NonRetryable: true` avoids retrying the whole workflow on top of the already-applied per-activity retry policy. The message uses only the closed mask code `provisioning_failed`, never `StepResult.Error` (which can carry step text / PII). | Plain `fmt.Errorf` (loses typed identity and explicit non-retryable pin); `NewApplicationError` (retryable-by-default; wrong SDK signature for the flag); embedding `res.Steps[i].Error` in the message (PII leak, AC5/AC9). |
| 2026-11-21 | Do NOT change `LifecycleWorkflow` (`:281-294`); only `ProvisioningWorkflow` gains the terminal-failure error | The refused-terminal-class wedge is specific to the provisioning retry edge (ADR-049 D2 row 5 / TKT-368a `:149`): those reuse policies allow re-entry only after a *failed* run. `LifecycleWorkflow` already returns a non-nil error on every failure leg (empty envelope, apply-activity error, empty terminal envelope at `:283/:288/:291`), so its executions are already terminal FAILED and need no change. Touching it would be a drive-by outside a narrow bugfix. | Adding a redundant failure wrapper to `LifecycleWorkflow` (no behavior change, widens the fix); changing the shared reuse policy (TKT-368a pinned contract, out of scope). |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-21 | backend-testing | QA gate: scoped `go test` + coverage (fix `039be5c0`) | PASS — from `apps/core`: named bars `go test ./internal/journey/ -count=1 -run '^(TestFailedProvisionWorkflowIsFailed\|TestFailedRunReusePolicyPin)$'` → 2/2 `--- PASS`, RC=0; reconstructed 40/40 named fixture set (368a + 368g + retry/dedup/idempotency + settle/wire + TKT-378) PASS, RC=0, FAIL=0, non-vacuous `-list`=40 (`TestIdempotencyReplay` PASS line is prefixed by a preceding log line without newline, but present); `TestHistoryEnvelopePrivacy` + `TestWorkerRegistration` PASS within set; config seam `go test ./internal/config/ -count=1 -run '^TestTemporalNamespaceSeam$'` PASS. Coverage: `go test ./internal/journey/ -count=1 -coverprofile=<scratch>/tkt-378/cover.out -skip <8 foreign tests>` → RC=0, package `total: 77.1%`; changed function `ProvisioningWorkflow` 81.1% and new non-retryable failure-return block `:264-269` covered (profile count 1); `settleFailureVocabulary` 75.0%. Honest scope: the UNFILTERED full journey suite RC=1 on 8 PRE-EXISTING/FOREIGN failures only — 3 panics (`TestCreatePaymentSetupIntentBackendAbsent503` `codeOf(nil)` at `payment_test.go:250` via `service_test.go:122`, `TestSavePaymentMethodBackendAbsentStillStoresNothing`, `TestBunAdapterIntegration` venue-DB) + 5 assertion fails (`TestJourneyDiscriminantRoleStageOnly`, `TestSavePaymentMethodHappyPathMaskOnlyProjection`, `TestSavePaymentMethodReEntrySwapsNeverSecondCreate`, `TestAllowedTransitionsFrozenMachine`, `TestJourneyStatusStageMappingMatchesWire`) — all in payment/DB/discriminant/frozen-contract files foreign to this fix; disclosed, NOT attributed. No NEW failure attributable to TKT-378. ACs/status/close untouched. |
| 2026-11-21 | QA | Static gate: `go build` + `go vet` + staticcheck SA1019 + devfake + gofmt | PASS — from `apps/core`, all exit 0: `go build ./...` RC=0; `go vet ./...` RC=0; `go tool staticcheck -checks SA1019 ./internal/journey/...` RC=0; `go build -tags devfake ./...` RC=0; `gofmt -l` on `temporal_workflow.go` + `temporal_workflow_test.go` → empty (clean). No deprecated API, vet finding or lint error in the touched paths. |
| 2026-11-21 | backend-lead | Code review (QA stage) — grade A+ — commit 039be5c0 | ACCEPT — all seven criteria A+ with executed evidence; independent team-lead review (implementer = backend-dev, not reviewer). Preconditions held: scope paths clean (`git status --short` on production/test/ticket paths empty), landing commit `039be5c0` carries `Refs: TKT-378` (19 prod lines, one file), toolchain clean (build/vet/staticcheck SA1019/devfake exit 0, gofmt clean). A Quality A — SDK-idiom `NewApplicationErrorWithOptions`, documented const, explicit errors, no dead code. B Pragmatic A — smallest change making retry work; settle-first order preserved; LifecycleWorkflow deliberately untouched (decision logged). C Secure A — message built only from `settleFailureVocabulary` (closed `provisioning_failed` code), PII-injection test injects slug and asserts absent, `TestHistoryEnvelopePrivacy` green. D Production-grade A — both modes exercised: hermetic testsuite fakes + live Temporal `csprng-onboarding` describe → FAILED then retry → distinct runID; NonRetryable avoids double-retry. E Testability A — `TestFailedProvisionWorkflowIsFailed` + `TestFailedRunReusePolicyPin` PASS on re-run; 16/16 temporal tests + provision siblings PASS; negative path + mask/PII assertions. F Goal & Scope A — fixes the cause (terminal status), not a symptom patch; live FAILED + re-entry confirms; no out-of-scope files, no stub, no contract drift. G Hygiene A — static gates clean, no deprecated API in touched paths. Foreign `codeOf(nil)` payment panic family disclosed, not attributable to this fix. ACs/status/close untouched by reviewer. |
| 2026-11-21 | devops-qa | Doc-integrity gate (FINAL, read-only) — re-run after all close doc edits & session append | PASS — `node scripts/gate-doc-integrity.mjs` exit 0, `REGRESSION=0`, VERDICT PASS; L8 green: `## Audit` carries a `-lead` code-review row with literal `grade A+` (row above) plus this close verdict by `backend-lead`; this close verdict + status flip + index mirror + 6/6 ticked ACs introduce no REGRESSION. Gate is READ-ONLY — no `docs/` path written by it. Stamp-order / stamp-future / session-filename gates also PASS. |
| 2026-11-21 | backend-lead | Close verdict (team lead) — 6/6 ACs, grade A+, QA green | ACCEPT — closer verified every AC ticked with inline evidence (6/6), status `done` + README index mirrored, all QA rows green (backend-testing tests+coverage PASS, QA static PASS, grade A+ independent review `78a536bc4`), FINAL doc-integrity PASS, zero placeholder Audit rows; reproduction close note records symptom/root-cause/fix/idempotency. No production code, no ADR, no dispatch, no push by closer. Landing SHAs (all `Refs: TKT-378`): cut `6f7ffe115`; fix `039be5c0`; grade-A+ code review `78a536bc4` (review session `e2a35991`); QA verdict `c2572198e` (QA session `6db63c21d`); this close commit `<self — a commit cannot name itself; SHA reported at hand-off>`. |

## Files touched (TKT-378)

| File | Date | Commit |
| ---- | ---- | ------ |
| apps/core/internal/journey/temporal_workflow.go | 2026-11-21 | `039be5c0fd97d1fd945dbd31362267dae0cdbf95` |
| apps/core/internal/journey/temporal_workflow_test.go | 2026-11-21 | `039be5c0fd97d1fd945dbd31362267dae0cdbf95` |
| docs/tickets/README.md | 2026-11-21 | index mirror; see close commit |
