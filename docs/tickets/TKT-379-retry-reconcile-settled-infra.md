<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-379 — Reconcile retry against the terminal workflow result before re-provisioning

- **Type:** bugfix
- **Priority:** P0
- **Tags:** backend, architecture
- **Status:** open
- **Responsible agent:** backend-dev (dispatch pointer)
- **Agents (lifecycle):** Supervisor (author/cutter); (pending) backend-dev (implementation); (pending) backend-testing; (pending) backend-lead (QA review); (pending) backend-lead (closer)
- **Created:** 2026-11-21
- **Linked sessions:** `docs/sessions/2026-11-21.md`

## Goal

`/retry` on a `provisioning_failed` tenant first reads that tenant's terminal `TenantProvisioning` workflow result. If all five infra steps are settled `done`, the row status is a stale projection of a non-infra failure — transition the row forward without re-running provisioning. Only re-enter provisioning when infra actually failed. This self-heals rows wrongly marked failed (including the two historical rows) with no manual history deletion.

## Governing principle (user ruling, verbatim 2026-11-21)

> "the retry must also compare the tenant status against infra settled eg 'status is provisioning failed but did the infra actually settle'"
> "if failed but settled then the status can transition safely dont you think"

Authoritative source for "infra settled": **the terminal workflow result** (user ruling). Not a direct infra resource probe.

## Reproduction (expected vs actual, where)

- **Where:** live walk; `POST /retry` on tenant `ab0eb9c6-…` (slug `ffffffffff`) or `c03f9bc3-…` (slug `eeeeeeeeeeee`), both `provisioning_failed`.
- **Verified terminal result** (`GetWorkflow(...).Get(ctx,&res)` at `127.0.0.1:7233`, `csprng-onboarding`, retention `1728h`): `temporal_namespace=done, postgres_schema=done, openbao_path=done, valkey_prefix=done, tenant_row=done, seed_org_admin=failed, Succeeded:false`. All infra settled; only the (now-removed by TKT-377) seed failed.
- **Actual:** `/retry` looks only at the row status (`provisioning_failed`) and the idempotency record; it never reads the terminal result, so it re-enters (or no-ops) without recognizing that infra is already settled. Row stays `provisioning_failed`.
- **Expected:** `/retry` reads the terminal result, sees all 5 infra steps `done`, and transitions the row forward safely (no infra re-run).

## Scope

- In scope:
  1. **Reconciliation at retry:** in `RetryTenant` (`service.go:881`), before `routeTransition`/`StartProvisioning`, fetch the terminal `WorkflowResult` for the provisioning workflow via the `GetWorkflow(id,"").Get()` seam (`temporal_carrier.go:138-139` exposes this pattern; add a narrow method to the executor/service if needed). Inspect `res.Steps` for the five `provision.OrderedSteps`.
  2. **Decision:** if all five infra steps are `done` ⇒ infra settled ⇒ apply the status transition through the lifecycle carrier (a CAS edge), do NOT call `StartProvisioning`. If any infra step is `failed`/missing ⇒ re-enter provisioning as today (TKT-378 makes the run FAILED so same-ID re-entry works).
  3. **What "transition forward" means at this HEAD:** the ADR-049 D2 row 6 `provisioning → pending_accept` is **gated** (phase 2, `transition_d2.go:44`, not in this build's subset), so it is not reachable yet. Record the honest behavior: reconciliation marks the row as no-longer-failed (e.g. transitions `provisioning_failed → provisioning`, the HEAD-frozen re-entry edge row 5, and lets the gated row 6 carry it onward when landed) — do NOT invent `pending_accept`/`active`. If the only reachable transition is `provisioning_failed → provisioning`, do that and record that the row is settled-infra awaiting the gated completion carrier. Get the exact target right per the current `AllowedTransitions` — verify before coding.
  4. Historical rows: reconciliation must work for the two existing rows whose terminal result is retained (1728h). Prove one of them recovers via `/retry` on the live venue, or record honestly if the target transition isn't reachable at this HEAD.
  5. Tests: unit fixtures over the reconciliation decision (all-done → transition, no re-provision; a failed step → re-provision; missing/unreadable result → fail-closed). Live-venue evidence on a real stuck row.
- Out of scope / non-goals:
  - No change to the workflow ID scheme, TKT-376 replay, TKT-377 seed removal, TKT-378 terminal status, or the 5 infra steps' idempotency.
  - No direct infra resource verification (user ruled terminal result authoritative).
  - No implementation of the gated `pending_accept`/`waiting_for_payment` transitions — out of this build's subset.
  - No ADR text change; record in decision log.

## Implementation details

- Add a narrow read method on the executor/service to fetch the terminal `WorkflowResult` by tenant (provision-kind workflow ID = `WorkflowIDForTenantKind(id, provision)`). Reuse `GetWorkflow(id,"").Get(ctx,&res)`; it works for COMPLETED and FAILED runs alike (verified live). Fail closed (do not transition) if the result is unreadable or has no step records.
- Reconciliation predicate: every `name` in `provision.OrderedSteps` has a matching `res.Steps` entry with `Status == StepDone` (`provision_workflow.go` `StepDone`). The final email step and retired seed are excluded.
- Retry flow: fetch terminal result → if settled, apply the chosen lifecycle transition via `routeTransition` (CAS + audit + fail-closed, same as all edges) and return the appropriate response without `StartProvisioning`; else current re-entry path.
- Verify the exact target transition against `AllowedTransitions` (`contracts_draft.go`) before coding — do not assume `pending_accept` is enabled.

## Acceptance criteria

- [ ] **AC1 — settled infra detected.** Test: terminal result with all 5 infra steps `done` ⇒ reconciliation returns "settled". Bar: `go test ./internal/journey/ -run '^TestRetryReconcileSettled$' -count=1 -v` → PASS.
- [ ] **AC2 — no re-provision when settled.** Test: settled result ⇒ `StartProvisioning` NOT invoked; the correct HEAD-frozen transition applied via carrier. Bar: named test PASS.
- [ ] **AC3 — re-provision when infra actually failed.** Test: a failed infra step ⇒ current re-entry path (TKT-378 FAILED + same-ID re-entry) taken. Bar: named test PASS.
- [ ] **AC4 — fail-closed on unreadable result.** Missing/unreadable terminal result ⇒ do not transition, do not fabricate settled; visible refusal. Bar: named test PASS.
- [ ] **AC5 — live recovery of a historical row.** `/retry` on `ab0eb9c6-…` (or `c03f9bc3-…`) on the live venue → row leaves `provisioning_failed` to the correct reachable state; record `temporal workflow describe` + row status. If target transition is gated/unreachable at this HEAD, record that honestly and mark AC5 deferred with reason.
- [ ] **AC6 — no regressions + doc integrity.** 40/40 named fixtures PASS; retry/dedup/idempotency PASS; build/vet/staticcheck SA1019/devfake exit 0; `node scripts/gate-doc-integrity.mjs` REGRESSION=0; stamp gates PASS.

## Verification

Record the live reconciliation: terminal result (all 5 done) + row transition. Foreign dirty paths are NOT yours — do not stage/revert.

### Implementation landed (backend-dev)

- `apps/core/internal/journey/retry_reconcile.go` — `TerminalResultReader` seam (one method), `infraSettled` predicate, and `Service.reconcileSettledInfra`. Predicate: for every `provision.OrderedSteps` name, the first matching `res.Steps` record has `Status==StepDone`; the final email and retired seed records are excluded. Missing/non-done → "not settled"; unreadable → 503 `transition_unavailable` refusal (`CodeTransitionUnavailable`, `RecoveryAffordance`), no transition; nil seam → skip reconciliation (dev/test).
- `apps/core/internal/journey/temporal_carrier.go` — `TemporalWorkflowExecutor.TerminalResult(ctx, tenantID)` reads `WorkflowIDForTenantKind(id, provision)` via `GetWorkflow(wid,"").Get(ctx,&res)` (the `Wait` seam at the old `:138-139`), failing closed on nil client, Get error, or zero step records. Compile-time `var _ TerminalResultReader`.
- `apps/core/internal/journey/service.go` — `RetryTenant` consults reconciliation after the status guard and before replay/`routeTransition`/`StartProvisioning`; settled ⇒ `provisioning_failed → provisioning` via the row-5 carrier edge + 202, no re-provision.
- `apps/core/internal/server/server.go` — production wiring `journeySvc.TerminalResults = temporalExec`.
- `apps/core/internal/journey/retry_reconcile_test.go` — `TestRetryReconcileSettled` (four subtests) + `TestTerminalResultReadSeam`.

### Verification (executed, from `apps/core`, HEAD verified `71cc07fe1`; HEAD advanced to `6c95872ca` by a concurrent lane before commit)

- **AC1/AC2/AC3/AC4 named bar:** `go test ./internal/journey/ -run '^TestRetryReconcileSettled$' -count=1 -v` → 4/4 subtests `--- PASS`, RC=0. Subcases: all five infra done → row moves `provisioning_failed → provisioning` via the carrier (D9 receipt class `provision_retry`), `StartProvisioning` calls = 0, reader read once; a failed infra step → re-entry (`StartProvisioning` once); a missing infra record → re-entry; unreadable result → `transition_unavailable`/503 refusal, no transition, row unchanged. `TestTerminalResultReadSeam` → PASS: provision-kind workflow ID pinned, result returned, and three fail-closed shapes (nil client, Get error, zero step records) asserted.
- **AC6 regression set:** reconstructed 40/40 named fixtures (368a 14 + 368g 11 + retry/dedup/idempotency 6 + settle/wire 7 + TKT-378 2) — `-list` count = 40 non-vacuous, scoped `-run` RC=0, FAIL=0, all 40 PASS (two `--- PASS` lines are concatenated onto a preceding no-newline log line, present not skipped). Whole journey suite with the 8 known foreign failures skipped (`-skip '^(TestCreatePaymentSetupIntentBackendAbsent503|TestSavePaymentMethodBackendAbsentStillStoresNothing|TestBunAdapterIntegration|TestJourneyDiscriminantRoleStageOnly|TestSavePaymentMethodHappyPathMaskOnlyProjection|TestSavePaymentMethodReEntrySwapsNeverSecondCreate|TestAllowedTransitionsFrozenMachine|TestJourneyStatusStageMappingMatchesWire)$'`) → RC=0. The UNFILTERED suite still panics in `TestCreatePaymentSetupIntentBackendAbsent503` (`codeOf(nil)` at `service_test.go:122` via foreign `payment_test.go`) — pre-existing/foreign, disclosed, not fixed.
- **Static gates:** `go build ./...` 0; `go vet ./...` 0; `go tool staticcheck -checks SA1019 ./internal/journey/...` 0; `go build -tags devfake ./...` 0; `gofmt -l` on all touched Go files empty.

### Live venue (read-only verification; AC5 deferred)

- Reachable: Temporal `127.0.0.1:7233`, CLI present, namespace `csprng-onboarding`. `temporal workflow list --query 'WorkflowId STARTS_WITH "tenant-provision-ab0eb9c6"'` → `Completed  tenant-provision-ab0eb9c6-9094-4a7a-bda9-b9086e65ec95  TenantProvisioning`.
- `temporal workflow describe --namespace csprng-onboarding --workflow-id tenant-provision-ab0eb9c6-9094-4a7a-bda9-b9086e65ec95` → run `ed464291-9bb8-4ce1-9bac-5de8231a284c`, `Status COMPLETED`, `ResultEncoding json/plain`, result `Steps = temporal_namespace/postgres_schema/openbao_path/valkey_prefix/tenant_row all Status "done"`, `seed_org_admin Status "failed"`, `Succeeded:false` — exactly the settled predicate's true case (the historical row is a stale projection of a non-infra failure). The `c03f9bc3-…` provisioning workflow list returns `TenantLifecycle`, not a provisioning run, so `ab0eb9c6-…` is the AC5 candidate.
- **AC5 honest deferral:** the live `POST /retry` was NOT driven against the historical row. Reasons: (1) the running gateway serves the pre-fix binary — the reconciliation code lands in source only, and rebuilding/restarting/deploying the service is outside this dev lane (house-rule hard rule 5); a live request now would exercise the old path and prove nothing; (2) no bootstrap credential bound to `ab0eb9c6-…` is available to this lane, and inventing one to mutate a protected durable row is out of scope. The settled→row-5 transition is exercised hermetically above through the same carrier seam; a live recovery on the fixed build remains an operator action. AC5 stays unticked for the closer to judge.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-21 | Terminal workflow result is authoritative for "infra settled"; reconcile at retry | User ruling; the result is retained (1728h) for historical rows and carries per-step settled status. Cheap, no resource probes, self-heals wrongly-marked rows. | Direct infra resource probes (user rejected); trusting row status alone (the bug); deleting workflow history (rejected earlier). |
| 2026-11-21 | If failed-but-settled, transition the row forward; no infra re-run | Infra steps are idempotent but re-running is unnecessary; status is a projection of a non-infra failure. Reconciliation closes the self-healing hole. | Always re-enter provisioning (wasteful, and the historical rows can't re-enter cleanly); invent `pending_accept`/`active` (gated, out of scope). |
| 2026-11-21 | P0 | Prod rows can be wrongly marked failed by non-infra failures; without reconciliation they are unrecoverable. | Lower priority. |
| 2026-11-21 | Bind reconciliation as an optional narrow `TerminalResultReader` seam; a nil seam skips reconciliation and keeps the TKT-378 same-ID re-entry path | The no-infra dev/test suite has no Temporal client, and re-entry is already safe (five idempotent infra steps + workflowID dedup). Production always wires the real reader in `server.go`, which fails closed on unreadable results — an absent dev seam can never serve a fabricated "settled" verdict to prod. | Refuse every retry when no reader is wired (would break the dev/test mode and the existing retry fixtures); type-assert `s.Exec` (hides the seam, untestable). |
| 2026-11-21 | A settled row applies D2-R2 row 5 (`provisioning_failed → provisioning`, `ClassProvisionRetry`) and reuses that edge's audit class | Row 5 is the ONLY HEAD-frozen edge out of `provisioning_failed` (`contracts_draft.go:111`; `transition_d2.go:43`, `Gated:false`); row 6 (`provisioning → pending_accept`) is gated (`transition_d2.go:44`, `true`) and out of scope. Nothing invents `pending_accept`/`active`. Further progression awaits the gated row-6 carrier. | Asserting `pending_accept`/`active` (gated — the carrier would refuse 409); a direct request-path status write (bypasses CAS + audit). |
| 2026-11-21 | **DEFECT FOUND (user, post-QA, pre-close) — ticket REOPENED; the staged close edits were discarded, never committed.** The reconciliation's "safe transition" (`routeTransition` with `provisioning_failed → provisioning`) does NOT actually update `tenants.status` in production. `TemporalCarrier.Enqueue` starts the lifecycle workflow under `tenant-lifecycle-<id>` with `ALLOW_DUPLICATE_FAILED_ONLY`; for the historical rows that ID is held by a terminal-success **COMPLETED** run (verified live: `tenant-lifecycle-c03f9bc3-…` COMPLETED, result `provisioning_failed → provisioning`). Temporal returns the existing run, so the `ApplyLifecycleTransition` → `CombinedSeam` → `tenantStoreTransitionTx.Commit` → `tenants.Update` activity never re-executes; `AwaitTerminal` reads the OLD "transitioned" result, so the code reports success while the row stays `provisioning_failed`. The unit tests passed only because `newFixture()`'s in-process carrier applies the seam inline — they never exercise the real carrier's duplicate-ID dedup (green-tests / broken-live class). | A write routed through a burned lifecycle workflow ID cannot update the row; the status write lives inside the workflow's CAS activity, which does not re-run on a deduped ID. Reporting success from a cached terminal result while the row is unchanged is a false success. | Trusting the fake-carrier test (rejected — does not exercise production dedup); trusting the cached "transitioned" result (rejected — stale). **Fix required:** the reconciliation must cause a genuine fresh transition execution that re-runs the CAS commit (fresh execution identity for the retry edge), and verify `tenants.status` actually changed before returning success. |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-21 | backend-testing | QA gate: scoped `go test` + coverage (fix `b99fb6a8`) | PASS — from `apps/core`, HEAD `8936eb43e` verified: named AC1-4 bars `go test ./internal/journey/ -count=1 -v -run '^(TestRetryReconcileSettled\|TestTerminalResultReadSeam)$'` → 4/4 subtests + seam test `--- PASS`, RC=0; reconstructed 40/40 named fixture set (368a 14 + 368g 11 + retry/dedup/idempotency 6 + settle/wire 7 + TKT-379 2) → non-vacuous `-list`=40, RC=0, FAIL=0, all present. Coverage: `go test ./internal/journey/ -count=1 -skip <8 known foreign tests> -coverprofile=<scratch>/tkt-379/cover.out` → RC=0, package `total: 77.2%`; changed functions `infraSettled` 100.0%, `reconcileSettledInfra` 92.3%, `RetryTenant` 86.5%, `TerminalResult` 100.0% (all ≥60%). Honest scope: UNFILTERED full journey suite RC=1 on PRE-EXISTING/FOREIGN failures only — `TestCreatePaymentSetupIntentBackendAbsent503` `codeOf(nil)` panic (payment_test.go via service_test.go) + discriminant/frozen-contract/venue-DB family; disclosed, NOT attributed. No NEW failure attributable to TKT-379. AC5 live POST /retry honestly deferred by implementer (pre-fix binary on running gateway, no bound credential) — not claimed. ACs/status/close untouched. |
| 2026-11-21 | QA | Static gate: `go vet` + staticcheck SA1019 (fix `b99fb6a8`) | PASS — from `apps/core`: `go build ./...` 0; `go vet ./...` 0; `go tool staticcheck -checks SA1019 ./internal/journey/...` 0; `go build -tags devfake ./...` 0; `gofmt -l` on all five touched Go files (`retry_reconcile.go`, `retry_reconcile_test.go`, `temporal_carrier.go`, `service.go`, `internal/server/server.go`) empty. No deprecated API, analyzer warning or lint error in touched paths. Foreign dirty paths (`service.go` DEBUG hunk, `payment.go`, `plan_confirm_saas.go`, `provider_grpc.go`) untouched. ACs/status/close untouched. |
| 2026-11-21 | backend-lead | Code review (QA stage), commit b99fb6a8 | grade A — seven criteria A..G all A; preconditions met (scoped status clean, Refs: TKT-379 on b99fb6a8, build/vet/staticcheck SA1019/devfake/gofmt exit 0); named tests 4/4 subtests + TestTerminalResultReadSeam PASS RC=0; 40-fixture regression set + full journey suite (8 known foreign failures skipped) RC=0; foreign DEBUG hunk NOT in committed slice; cause (row-status-only retry ignoring terminal result) fixed via D2-R2 row-5 carrier edge, no re-provision, no invented gated states; AC5 live recovery honestly deferred. Reviewer did not tick ACs, flip status, or close. |
| (pending) | devops-qa | Doc-integrity gate (FINAL, read-only) | (pending) |
| (pending) | backend-lead | Close verdict + commits | (pending) |

## Files touched (TKT-379)

| File | Date | Commit |
| ---- | ---- | ------ |
| (filled at close from the commit set carrying `Refs: TKT-379`) | 2026-11-21 | — |
