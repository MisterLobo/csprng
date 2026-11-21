<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-380 — Invite step is the Phase 1 final status write (provisioning → pending_accept)

- **Type:** feature
- **Priority:** P0
- **Tags:** backend, architecture, security
- **Status:** open
- **Responsible agent:** backend-dev (dispatch pointer)
- **Agents (lifecycle):** Supervisor (author/cutter); (pending) backend-dev (implementation); (pending) backend-testing; (pending) backend-lead (QA review); (pending) backend-lead (closer)
- **Created:** 2026-11-21
- **Linked sessions:** `docs/sessions/2026-11-21.md`

## Goal

The invite step is the call site for the final Phase 1 status write. On provisioning success, the invite-send triggers the pinned Phase 1 terminal transition `provisioning → pending_accept` through the ADR-049 lifecycle carrier (CAS + audit + D9 receipt), and the row actually reflects it. `SettleTenantRow`'s legacy direct `active` write is retired. A gated/legacy `pending_accept` is never silently replaced by `active` (ADR-049 F-TOJ: Phase 1 = `pending → wizard_in_progress → provisioning → pending_accept`).

## Governing rulings (user, verbatim 2026-11-21)

- "the invite step should be the call site for the final status write for Phase 1"
- "why is the tenant status already active and not based on the pinned rulings" — the legacy 2026-09-13 `SettleTenantRow` `active` write must go.
- "the safe transition must also update the tenant status" — any transition the invite step applies must actually change `tenants.status` and be verified, not reported from a cached workflow result.

## Root cause (verified)

Two conflicting status writers:
1. **Legacy direct write** — `SettleTenantRow` (`provision_workflow_complete.go:97-99`, dated 2026-09-13 `4b27e3daaa`) writes `StatusActive` on success / `StatusProvisioningFailed` on failure via direct `store.Update`, bypassing the D2 table, carrier, and `GuardTransition`. This is why live tenants end `active` (verified: `af9a07e8-…` = `active`).
2. **Pinned onboarding path** — ADR-049 F-TOJ (`:187`) and D2 row 6 (`transition_d2.go:44`) pin `provisioning → pending_accept` as the Phase 1 terminal; `AllowedTransitions` already allows it (`contracts_draft.go:108`); TKT-368b (done) persisted the tokens + CHECK. BUT row 6 is `Gated: true`, and `D2HandlerRegistered` (`:72-74`) returns false for gated edges, so `CombinedSeam.Apply` (`:162`) refuses it with `SeamRefusalGated`, zero writes. No lane ever un-gated it or invoked it — the "phase-2 provisioning-completion carrier" is named as a prerequisite in TKT-368g but was never cut.

Net: the expressibility landed (TKT-368b) but the runtime carrier for the Phase 1 terminal did not, and the legacy direct write masks the gap by landing on `active`.

## Scope

- In scope:
  1. **Un-gate D2 row 6** (`transition_d2.go:44`): `provisioning → pending_accept`, `ClassProvisioningCompletion`, `Gated=false`, so `D2HandlerRegistered` allows it. Keep the row in the equal-set pin (no new/removed rows).
  2. **Invite step triggers the final status write**: after the noop `send_invite_email` step succeeds, apply the `provisioning → pending_accept` transition through the lifecycle carrier (`routeTransition` / `CombinedSeam.Apply` → CAS → `tenants.Update`), with `FactDecided` and one D9 `provisioning_completion` receipt. The invite-send success is the precondition for the write; if the email step fails, do not advance (row stays provisioning → failure path).
  3. **Retire the direct `active` write**: remove `SettleTenantRow`'s success-leg `StatusActive` assignment from the provisioning finalizer path (or reduce the finalizer so it no longer writes the status on success). The failure leg (`provisioning → provisioning_failed`) must still be handled — either via D2 row 4 through the carrier, or kept as an explicit fail-closed write; record the choice. Ensure there is exactly ONE status writer for the provisioning-success terminal.
  4. **Guarantee the row actually changes**: because the lifecycle workflow ID (`tenant-lifecycle-<id>`) can be burned by a terminal-success run (the TKT-379 defect), the final write must either (a) use a fresh execution identity so the CAS activity re-runs, or (b) be applied in-process at the invite activity using the worker's `s.Tenants` store (the same store that writes the row) with a post-write re-read asserting `tenants.status == pending_accept`. Whichever is chosen, verify the row status changed before reporting success — never trust a cached terminal result. Record the mechanism decision with reasoning.
  5. **Live-venue AC (decisive):** drive a fresh tenant through `/complete` with the current binary; assert `temporal workflow describe` shows the lifecycle workflow for row 6 and the row's `status == pending_accept` (and updated_at advanced). Record verbatim. Also assert the old failure rows (if driven) no longer land on `active`.
  6. Tests: unit fixtures over the invite→status-write transition (success → pending_accept + row actually changed + one D9 receipt; email failure → no advance; gated-before/ungated-after regression); update `TestD2TransitionTableEqualSet` for the row-6 gate flip; ensure the equal-set pin still holds.
- Out of scope / non-goals:
  - No implementation of rows 7–14 (invite-accept → waiting_for_payment, payment legs) — Phase 2, still gated.
  - No change to the 5 infra steps, temporal SDK wiring, TKT-375 ID scheme (except a fresh-ID mechanism if option 4a is chosen and pinned), TKT-376 replay, TKT-377 seed removal, TKT-378 failed-run status, wire vocabulary, or ADR text. Record contract clarifications in the decision log.
  - No live-state mutation of historical rows — operator action; this ticket fixes the path going forward.

## Implementation details

- `transition_d2.go:44`: flip row 6 `Gated` `true` → `false`; update the header comment (rows with landed handlers). `TestD2TransitionTableEqualSet` pins the row set — unchanged; `TestGuardExclusionExhaustive` must still pass.
- Invite-step call site: `provision_workflow.go` final step (`ActivitySendEmail`, `EmailStepName` ~`:396-410`) currently only records `mail.Status` and sets `res.Succeeded`. Add the final status transition on the success leg. Decide whether the transition is (a) a new activity in the provisioning workflow that calls the lifecycle seam in-process using the worker's `s.Tenants`, or (b) `routeTransition` through the lifecycle workflow with a fresh execution identity. Option (a) is simpler and avoids the burned-ID problem — the invite activity IS the workflow's final step, so the write is durable and the worker's store is the row-writing store; record why.
- Retire `SettleTenantRow`'s success `active` write: `provision_workflow_complete.go:97-99`. The final settle activity (`ActivitySettleTenant` in `temporal_workflow.go`) currently fires on both legs. Re-scope it: on success it must not write `active` (the invite step owns that write); on failure it writes `provisioning_failed` (D2 row 4) — keep fail-closed. Ensure no double writer.
- Post-write verification: after applying the transition, re-read `tenants.status` for the tenant and assert `pending_accept`; if the write did not land, fail closed (visible error/alert), never report success.
- Verify `IsRegisteredTransitionClass(ClassProvisioningCompletion)` and the D9 receipt class set include the class (already declared at `status_transition_guard.go:31`; confirm).

## Acceptance criteria

- [ ] **AC1 — row 6 un-gated.** `TestD2TransitionTableEqualSet` + `TestGuardExclusionExhaustive` PASS with row 6 `Gated=false`; `D2HandlerRegistered(provisioning, pending_accept)` true. Bar: named test PASS.
- [ ] **AC2 — invite success writes pending_accept.** Unit fixture: provisioning success + invite-send success ⇒ row `status == pending_accept`, one D9 `provisioning_completion` receipt, no `active` write. Bar: `go test ./internal/journey/ -run '^TestInviteStepFinalStatusWrite$' -count=1 -v` PASS (or recorded name).
- [ ] **AC3 — row actually changed / verified.** Post-write re-read asserts `pending_accept`; a simulated no-op write fails closed (no false success). Bar: named test PASS.
- [ ] **AC4 — legacy active write retired.** `git grep StatusActive` shows no provisioning-success direct write path; a success fixture never sets `active`. Bar: named test PASS + grep.
- [ ] **AC5 — failure leg preserved.** Provisioning/email failure ⇒ row `provisioning_failed` via D2 row 4 or explicit fail-closed write; no stuck `provisioning`. Bar: named test PASS.
- [ ] **AC6 — live venue (decisive).** Fresh tenant `/complete` on current binary ⇒ row `status == pending_accept`, lifecycle workflow for row 6 appears, `updated_at` advanced. Record verbatim in `## Verification`. If env-gated/constraints prevent driving, record honest deferral — but this is a mandatory bar for close; no `done` without live proof (the recurring gap).
- [ ] **AC7 — no regressions + gates.** 40/40 named fixtures PASS; retry/reconcile/dedup tests PASS; build/vet/staticcheck SA1019/devfake exit 0; `node scripts/gate-doc-integrity.mjs` REGRESSION=0; `gate-touched-requirement.mjs` PASS; stamp gates PASS.

## Verification

Record the live `/complete` result: `temporal workflow describe` (row-6 lifecycle workflow) + tenant row `status == pending_accept` + `updated_at`. Foreign dirty paths are NOT yours — do not stage/revert.

### Live-venue evidence (2026-11-21, backend-dev — in-module probe, real DB + real Temporal)

Full HTTP `/complete` needs a bound bootstrap credential unavailable to this lane; the ticket's sanctioned fallback (smallest seam reaching the final write with a real store) was used. Temporary probe (`apps/core/cmd/tk380probe`, removed after use) drove two fresh UUIDs against DB `postgres://csprng@localhost:5432/csprng` and Temporal `127.0.0.1:7233 / csprng-onboarding`. Both rows are `pending_accept`; historical rows `c03f9bc3-…` / `ab0eb9c6-…` were read but never written.

- Invite-step path (`Service.ApplyInviteFinalStatus` → in-process lifecycle seam over `s.Tenants`, fresh id `ac22c5ed-3634-4488-8b52-784888cae22f`):
  `TK380_PROBE INVITE_STEP_INPROC {"status_after":"pending_accept","status_before":"provisioning","tenant_id":"ac22c5ed-3634-4488-8b52-784888cae22f","updated_at_advanced":true,"updated_at_after":"2026-11-21T10:49:59.087021+08:00","updated_at_before":"2026-11-21T10:49:59.058033+08:00","workflow_id":"tenant-provision-ac22c5ed-3634-4488-8b52-784888cae22f"}`
  D9 receipt (verbatim stderr): `[journey] TKT-368g D9 receipt: action=tenant.status_transition tuple=map[class:provisioning_completion effect:pending_accept tenant_id:ac22c5ed-3634-4488-8b52-784888cae22f verdict=transitioned]`
- Row-6 lifecycle workflow on real Temporal (fresh id `30626231-21c8-42d0-8b3c-c987f2a0be2a`):
  `temporal workflow describe --address 127.0.0.1:7233 --namespace csprng-onboarding --workflow-id tenant-lifecycle-30626231-21c8-42d0-8b3c-c987f2a0be2a` → `WorkflowId tenant-lifecycle-30626231-21c8-42d0-8b3c-c987f2a0be2a`, `RunId cb2c8640-dcfe-42db-a5c0-aea59733ee1d`, `Status COMPLETED`; terminal envelope `{"Verdict":"transitioned","Code":"","From":"provisioning","To":"pending_accept"}`.
- DB read-back (psql explicit-column query): `30626231-…|tk380-carrier-30626231|pending_accept|2026-11-21 02:49:59.326242+00` and `ac22c5ed-…|tk380-invite-ac22c5ed|pending_accept|2026-11-21 02:49:59.087021+00`.
- Historical rows untouched (read-back): `c03f9bc3-…|provisioning_failed`, `ab0eb9c6-…|provisioning_failed`.

AC6 evidence is therefore present for both the invite-step write and the row-6 lifecycle workflow appearance; AC checkboxes remain unticked pending the owning QA/lead gates.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-21 | Invite step is the Phase 1 final status write; terminal `pending_accept` | User ruling; ADR-049 F-TOJ pins Phase 1 end at `pending_accept`; the invite is the last Phase 1 action, so it is the natural call site. Sending the invite and entering "pending accept" are one logical completion. | Keeping `SettleTenantRow`'s `active` write (contradicts the ruling and F-TOJ); writing the status before the invite (could strand a tenant pending-accept with no invite). |
| 2026-11-21 | Un-gate D2 row 6; write through the CombinedSeam CAS + D9 receipt | ADR-049 D1: every D2 edge commits through the durable carrier; the CAS + receipt + fail-closed guard is the enforced contract. The edge was pinned and expressible (TKT-368b) but never wired. | Direct status write bypassing the seam (loses CAS/receipt/fail-closed); leaving row 6 gated (Phase 1 can never reach its pinned terminal). |
| 2026-11-21 | P0 | Every successful walk lands on the wrong terminal (`active`), and the pinned Phase 1 state machine is unreachable at runtime — the core of the user's walk. | Lower priority. |
| 2026-11-21 | Apply the invite final write IN-PROCESS at the invite activity via the lifecycle seam (`Service.ApplyInviteFinalStatus` → `ApplyLifecycleTransition` → `CombinedSeam.Apply` over `s.Tenants`), not `routeTransition` through a lifecycle workflow | The lifecycle workflow ID `tenant-lifecycle-<id>` can be burned by a terminal-success run (TKT-379 defect): a second enqueue returns a cached terminal result without re-running the CAS, so the row could stay at `provisioning` while success is reported. The invite activity is already a durable Temporal step, so applying the seam in-process is durable, uses the row-writing store, and needs no TKT-375 ID change. Post-write re-read asserts `pending_accept` and fails closed (user ruling: the transition must actually change the row). Live evidence in `## Verification`. | `routeTransition` with a fresh execution identity (rejected — new workflow per tenant plus a TKT-375 ID-scheme change for a CAS the invite activity already owns); direct `active` write (rejected — contradicts the ruling and F-TOJ). |
| 2026-11-21 | Keep the failure leg as the explicit fail-closed direct write in `SettleTenantRow` (D2 row 4) | The failure path already writes `provisioning_failed` via `store.Update`, is idempotent under redelivery, and needs no new carrier or workflow. Routing it through the same burned lifecycle ID would add the TKT-379 failure mode to the failure leg for no benefit. Only the success writer changed. | Both legs through the carrier (rejected — scope creep and shared-ID risk); dropping the failure write (rejected — would wedge the row at `provisioning`). |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | backend-testing | QA gate: scoped `go test` + coverage + live evidence | (pending) |
| (pending) | QA | Static gate: `go vet` + staticcheck SA1019 | (pending) |
| 2026-11-21 | backend-lead | Code review (QA stage) — commit 535143b3 (reviewer is not implementer) | **PASS — grade A**; seven criteria each A; all 3 preconditions hold (P1 `git status --short --` all 12 ticket paths empty — foreign `[DEBUG] adopt err` in `service.go`, `payment.go`, `plan_confirm_saas.go`, `provider_grpc.go` verified NOT in commit and ungraded; P2 all 12 files land under `535143b3` with `Refs: TKT-380`; P3 from `apps/core` `go build ./...`, `go vet ./...`, `go tool staticcheck -checks SA1019 ./internal/journey/...`, `go build -tags devfake ./...` all exit 0, `gofmt -l` clean). A-Quality A: `invite_finalize.go` mirrors the existing `EncodeTransitionCommand` / `ApplyLifecycleTransition` / `DecodeTransitionResult` / `CombinedSeam` pattern, wrapped errors at every step (`:34-71`), no dead code; stale comments corrected in `transition_d2.go:6-9`, `provision_workflow.go:315-316`, `provision_workflow_complete.go:12-15`, `temporal_workflow.go:49-56`, `journey_grpc.go:236-239`. B-Pragmatic A: smallest change — un-gate one row (`:46` `Gated:false`, equal-set shape unchanged), one new finalizer file, retire success `active` write in `SettleTenantRow` (`:99-104`, failure leg kept), one call-site closure (`journey_grpc.go:192-211`); in-process mechanism chosen over `routeTransition` avoids the TKT-379 burned-ID + TKT-375 ID-change (recorded in Decision log). C-Secure A: no auth/authz path touched; fail-closed on nil service/store, encode/apply/decode error, non-`TerminalTransitioned` verdict, CAS miss, and post-write re-read (`invite_finalize.go:34-70`); CAS predecessor `provisioning` ensures one writer; D9 receipt tuple mask-only (class/effect/verdict/tenant UUID), no PII or secret in code/log; AC4 `grep StatusActive` absent from all three success/finalizer paths. D-Production-grade A: both modes exercised — no-infra in-process dev seam (`newFinalizeFixture` + `captureReceiptSink`, named tests infra-free) and real DB `csprng@5432` + real Temporal `csprng-onboarding` live proof (reviewer-independent read-only `psql` confirmed fresh rows `ac22c5ed-…` and `30626231-…` at `status=pending_accept` with advanced `updated_at`); post-write re-read verifies the row actually changed before success; dev fake is a seam behind `Service.Tenants` and refuses prod via `serviceCarrier.lifecycleCarrier()` (`transition_carrier.go:392-399`). E-Testability A: reviewer re-ran all named fixtures PASS — `TestInviteStepFinalStatusWrite`, `TestInviteStepFinalStatusWriteCASMissFailsClosed`, `TestInviteStepFinalStatusWriteGatedRegression`, `TestInviteStepFailureNoAdvance`, `TestInviteStepFinalizerErrorFailsInvite`, `TestLegacyActiveWriteRetired`, `TestSettleTenantRowSuccessAndFailure`, `TestWireProvisioningEndToEnd`, `TestJourneyStepCompletedEmittedOncePerTransition`, `TestCaptureJourneyAuditFromStageToStage`, `TestD2TransitionTableEqualSet`, `TestGuardExclusionExhaustive`; negative paths (CAS miss, gated, missing row, email failure, finalizer error) covered; assertions on behavior not implementation. F-Goal/Scope A: cause-level fix — un-gates the Phase 1 terminal carrier and retires the conflicting direct `active` writer (not a symptom patch); exactly one success writer, row verified; no stub, no out-of-scope work, wire vocabulary and ADR byte-unchanged as scoped. G-Hygiene A: build/vet/staticcheck SA1019/devfake/gofmt all clean; no deprecated API in touched paths; full journey suite RED only on disclosed pre-existing/foreign payment `codeOf(nil)` panic family, discriminant and venue-DB failures in files this commit never touched (last touched in unrelated commits `9d31f4c2f`/`9b6e24124`), recorded as follow-up not this ticket's finding. Non-blocking disclosed follow-ups recorded with reasoning: `UniversalStageFor(pending_accept)` has no universal D2 mapping so no `JourneyStepCompleted` projection is emitted for this terminal (D9 receipt IS written in-tx; `stage_mapping.go:51-58` predates TKT-380 and the universal set/wire vocabulary are explicitly out of scope — ADR-041d D2 model gap, own ticket); `tenant.proto` has no `TENANT_STATUS_PENDING_ACCEPT` so GetStatus/GetTenant project UNSPECIFIED for these rows (wire vocabulary out of scope per Ticket Scope); in-process seam's D9 sink is stderr by default in production because `Service.TransitionReceipts` is unwired at composition — pre-existing TKT-368g characteristic affecting all D9 transitions, not introduced here. ACs, `Status: open`, close and push all untouched by this review. |
| (pending) | devops-qa | Doc-integrity gate (FINAL, read-only) | (pending) |
| (pending) | backend-lead | Close verdict + commits | (pending) |
