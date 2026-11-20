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

### Implementer verification (backend-dev, 2026-11-21, HEAD `db1ceed9b`)

**Fix locations (post-gofmt file:line):**
- Kind-aware helper + tokens: `apps/core/internal/journey/provision_workflow.go:84-96` (`WorkflowIDKindProvision` = `provision`, `WorkflowIDKindLifecycle` = `lifecycle`, `WorkflowIDForTenantKind(tenantID, kind) = "tenant-" + kind + "-" + tenantID`); `WorkflowIDForTenant` at `:107-109` is the `provision` alias (byte-identical output `tenant-provision-<id>`), so `TemporalVisibility.RunningCount` / `StubVisibility.RunningCount` contracts are unchanged.
- Call site 1 (provisioning, unchanged ID): `apps/core/internal/journey/temporal_carrier.go:95` — `Start` now `WorkflowIDForTenantKind(in.TenantID, WorkflowIDKindProvision)`; reuse policy at `:101` still `workflowIDReusePolicy()`.
- Call site 2 (lifecycle, NEW distinct ID): `apps/core/internal/journey/temporal_carrier.go:189` — `Enqueue` now `WorkflowIDForTenantKind(spec.TenantID, WorkflowIDKindLifecycle)`; reuse policy at `:193` still `workflowIDReusePolicy()`.
- False comment fixed: `apps/core/internal/journey/temporal_workflow.go:36-41` (now names the two distinct IDs and the single-ID collision consequence). Adjacent stale doc comments at `temporal_carrier.go:87-90` (Start) and `:180-182` (Enqueue) updated to match.
- Tests: `provision_workflow_test.go:42` `TestWorkflowIDKindsDistinct` (AC1); `temporal_workflow_test.go:365` `TestStartAndEnqueueDistinctIDs` (call-site regression guard); `temporal_workflow_test.go:343` `TestCarrierRoundTrip` updated to expect the lifecycle ID.

**AC1 — IDs distinct:** `cd apps/core && go test ./internal/journey/ -run '^TestWorkflowIDKindsDistinct$' -count=1 -v` → `--- PASS`. Asserts provisioning `tenant-provision-<id>`, lifecycle `tenant-lifecycle-<id>`, deterministic across repeated derivation, never equal, alias stable.

**AC2 — provisioning actually starts (LIVE venue, decisive bar).** A temporary in-module probe (`cmd/tkt375probe`, created then deleted, never staged) dialed the real client at `127.0.0.1:7233` / `csprng-onboarding`, called both `NewTemporalWorkflowExecutor(...).Start` and `NewTemporalCarrier(...).Enqueue` with one fresh UUID `c07b0bda-e178-4266-9237-7cfb43b7bee3`, and printed `PROVISION_WORKFLOW_ID=tenant-provision-c07b0bda-e178-4266-9237-7cfb43b7bee3`, `LIFECYCLE_WORKFLOW_ID=tenant-lifecycle-c07b0bda-e178-4266-9237-7cfb43b7bee3`, `RESULT=DISTINCT`. Verbatim `temporal workflow list --address 127.0.0.1:7233 --namespace csprng-onboarding`:

```
   Status                         WorkflowId                               Type           StartTime   
  Running    tenant-provision-c07b0bda-e178-4266-9237-7cfb43b7bee3  TenantProvisioning  4 seconds ago 
  Completed  tenant-lifecycle-c07b0bda-e178-4266-9237-7cfb43b7bee3  TenantLifecycle     4 seconds ago 
  Completed  probe2-1795194080                                      TenantLifecycle     10 minutes ago
  Completed  probe-collision-1795194058                             TenantLifecycle     10 minutes ago
  Completed  tenant-provision-c03f9bc3-c24d-4e90-bf89-5bc6766baac4  TenantLifecycle     17 minutes ago
```

Both types appear for the SAME tenant UUID with DISTINCT workflow IDs. The live worker then executed both: the provisioning run reached terminal `Failed` (expected for a probe UUID with no backing tenant row — its real activities re-derive Slug/CreatorUserID from a nonexistent row), the lifecycle run `Completed`. No probe execution was left Running (a `terminate` attempt reported `workflow execution already completed`). The real walk's `tenant-provision-c03f9bc3-…` was NOT touched.

**AC3 — row reaches active:** not driven end-to-end (fresh walk harness not available to this lane; stated honestly). Relied on AC2 live evidence plus the settle contract, all PASS: `TestSettleTenantRowSuccessAndFailure`, `TestSettleTenantRowRedeliveryIsBenign`, `TestSettleTenantRowMissingRowSurfaces`, `TestWireProvisioningFailureSettlesFailed`, `TestWireProvisioningSettleErrorHook`, `TestWorkerRegistration` — 6/6 `--- PASS`.

**AC4 — dedup within kind preserved:** `go test ./internal/journey/ -run '^(TestDedupOnRestart|TestClientInvokePin|TestStartAndEnqueueDistinctIDs|TestCarrierRoundTrip|TestWorkflowIDForTenant)$' -count=1 -v` → 5/5 `--- PASS`; `TestStartAndEnqueueDistinctIDs` asserts both start calls carry `ALLOW_DUPLICATE_FAILED_ONLY`.

**AC5 — no regressions:** 13/13 named 368a journey fixtures PASS; `TestTemporalNamespaceSeam` PASS; 11/11 named 368g journey fixtures PASS; CLI mint `go test ./cmd/admin/ -run 'Mint|Bootstrap' -count=1` PASS (RC=0, 13 `--- PASS`). Static gates from `apps/core`: `go build ./...` → BUILD_OK; `go vet ./...` → VET_OK; `go tool staticcheck -checks SA1019 ./internal/journey/...` → STATICCHECK_OK; `go build -tags devfake ./...` → DEVFAKE_BUILD_OK; `gofmt -l` on all five touched files → empty. Disclosed, not attributable to this slice: the unscoped `go test ./internal/journey/ -count=1` panics in the pre-existing `TestCreatePaymentSetupIntentBackendAbsent503` (`codeOf(nil)` at `service_test.go:122` via `payment_test.go:250`); reproduced identically in a clean detached worktree at HEAD `db1ceed9b` with NONE of this slice's or the foreign lane's uncommitted changes, so it is a baseline failure outside this slice (payment path, untouched).

**AC6 — doc integrity:** `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=301 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`; `node scripts/gate-session-stamp-order.mjs` → `0 violation(s)`, PASS; `node scripts/gate-session-stamp-future.mjs` → `AHEAD=0`, PASS.

Status, AC checkboxes, and `## Audit` are intentionally untouched by this implementer — QA close owners own them.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-21 | P0 bugfix, not a reclassify of 368g | 368g's lifecycle edge works (live Completed, correct terminal result); the defect is 368a's ID scheme collapsing two workflows into one. 368g stays done. | Reopening 368g (wrong owner); treating as "no workflow" (false — lifecycle ran). |
| 2026-11-21 | Distinct IDs via saga-kind component, keep provisioning ID stable | Restores ADR-049 D3's stated shape (id + saga kind); minimal change; preserves visibility query contract. | New long-running signal-driven single workflow (large redesign, ADR Deferred, not a bugfix); reverting fail-closed (hides the defect); same ID with ALLOW_DUPLICATE (loses dedup, wrong). |
| 2026-11-21 | Live-venue AC in addition to unit tests | testenv cannot reproduce a duplicate-ID collision across two real ExecuteWorkflow calls — exactly the gap that let 368a ship green and freeze the walk. | testenv-only AC (would miss this bug again). |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-21 | backend-testing | QA gate: scoped `go test` + coverage + live-venue evidence (fix `daed6759e`; verified in clean detached worktree at HEAD `5c195f957`) | PASS — 4/4 named TKT-375 tests (`TestWorkflowIDKindsDistinct`, `TestStartAndEnqueueDistinctIDs`, `TestDedupOnRestart`, `TestCarrierRoundTrip`) `--- PASS`, RC=0; 13/13 named 368a fixtures + `TestTemporalNamespaceSeam` + 11/11 named 368g fixtures `--- PASS` (non-vacuous `-list` counts 13/11); settle/wire 7/7 `--- PASS`; CLI mint `go test ./cmd/admin/` with `-run` alternation of `Mint` and `Bootstrap` → RC=0. Coverage: full journey suite `go test ./internal/journey/ -coverprofile=cover.out -count=1` (foreign panic family skipped) → package `total 77.1%`; changed funcs `WorkflowIDForTenantKind` 100%, `WorkflowIDForTenant` 100%, `Start` 66.7%, `Enqueue` 70.0% — all >= 60% (honest scope: package total diluted by large package + venue-gated/foreign tests). Pre-existing failures disclosed, NOT attributed to this fix: payment panic family (`TestCreatePaymentSetupIntentBackendAbsent503` `codeOf(nil)` at `service_test.go:122` via `payment_test.go:250`, plus `TestSavePaymentMethodBackendAbsentStillStoresNothing`), venue-gated `TestBunAdapterIntegration` (no `public.tenants` table), and TKT-316o/316m drift (`TestJourneyDiscriminantRoleStageOnly`, `TestAllowedTransitionsFrozenMachine`, `TestJourneyStatusStageMappingMatchesWire`) — all reproduced in the clean worktree, none touch workflow-ID derivation. AC2 live venue: `127.0.0.1:7233` TCP-connect reachable; verbatim `temporal workflow list` evidence present in `## Verification` showing `tenant-provision-c07b0bda-…` (TenantProvisioning) and `tenant-lifecycle-c07b0bda-…` (TenantLifecycle) with distinct IDs for one fresh UUID; walk not re-run. No NEW failure attributable to `daed6759e`; ACs/status/close untouched. |
| 2026-11-21 | QA | Static gate: `go vet` + staticcheck SA1019 (fix `daed6759e`; real working tree) | PASS — all RC=0 from `apps/core`: `go build ./...` BUILD_OK; `go vet ./...` VET_OK; `go tool staticcheck -checks SA1019 ./internal/journey/...` STATICCHECK_OK; `go build -tags devfake ./...` DEVFAKE_BUILD_OK; `gofmt -l` on the five touched Go files empty. Disclosed: a clean detached worktree at HEAD `5c195f957` fails `go build`/`go vet`/`go build -tags devfake` with `undefined: ProviderReadGRPCServer` at `internal/server/server.go:1608` because the definition lives only in the UNTRACKED foreign file `apps/core/internal/server/provider_grpc.go` — pre-existing, out of scope (not a journey file, not this ticket); `staticcheck` RC=0 in both trees. ACs/status/close untouched. |
| 2026-11-21 | backend-lead | Code review (QA stage) — fix SHA daed6759e | PASS — grade A; seven criteria each A; 3/3 preconditions hold; 4 named tests + 9 settle/dedup tests + live-venue distinct-ID evidence re-confirmed; ACs/status/close untouched |
| (pending) | devops-qa | Doc-integrity gate (FINAL, read-only) | (pending) |
| (pending) | backend-lead | Close verdict + commits | (pending) |
