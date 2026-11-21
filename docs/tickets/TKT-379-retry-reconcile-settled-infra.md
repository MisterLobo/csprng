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

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-21 | Terminal workflow result is authoritative for "infra settled"; reconcile at retry | User ruling; the result is retained (1728h) for historical rows and carries per-step settled status. Cheap, no resource probes, self-heals wrongly-marked rows. | Direct infra resource probes (user rejected); trusting row status alone (the bug); deleting workflow history (rejected earlier). |
| 2026-11-21 | If failed-but-settled, transition the row forward; no infra re-run | Infra steps are idempotent but re-running is unnecessary; status is a projection of a non-infra failure. Reconciliation closes the self-healing hole. | Always re-enter provisioning (wasteful, and the historical rows can't re-enter cleanly); invent `pending_accept`/`active` (gated, out of scope). |
| 2026-11-21 | P0 | Prod rows can be wrongly marked failed by non-infra failures; without reconciliation they are unrecoverable. | Lower priority. |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | backend-testing | QA gate: scoped `go test` + coverage | (pending) |
| (pending) | QA | Static gate: `go vet` + staticcheck SA1019 | (pending) |
| (pending) | backend-lead | Code review (QA stage) — grade A floor | (pending) |
| (pending) | devops-qa | Doc-integrity gate (FINAL, read-only) | (pending) |
| (pending) | backend-lead | Close verdict + commits | (pending) |

## Files touched (TKT-379)

| File | Date | Commit |
| ---- | ---- | ------ |
| (filled at close from the commit set carrying `Refs: TKT-379`) | 2026-11-21 | — |
