<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-377 — Retire the provisioning-time Org-Admin seed grant; revoke bootstrap binding at completion

- **Type:** bugfix
- **Priority:** P0
- **Tags:** backend, security, architecture
- **Status:** open
- **Responsible agent:** backend-dev (dispatch pointer)
- **Agents (lifecycle):** Supervisor (author/cutter); (pending) backend-dev (implementation); (pending) backend-testing; (pending) backend-lead (QA review); (pending) backend-lead (closer)
- **Created:** 2026-11-21
- **Linked sessions:** `docs/sessions/2026-11-21.md`

## Goal

The SaaS-lane onboarding walk's provisioning phase succeeds without a provisioning-time Org-Admin grant. The `seed_org_admin` step (which inserts a permanent `b2.org_admin` membership from `admin_email`) is retired; the bootstrap binding is revoked directly at provisioning completion so the cross-tenant B1-staff operator can move to the next tenant. First-admin membership is established solely through the ADR-004a invite/`accept` path.

**Terminal-state correction (2026-11-21):** the wizard-completed journey does NOT end at `active`. ADR-049 D2 row 6 / ADR-049a D2-R2 row 6 (`:81`) pin `provisioning → pending_accept` as provisioning completion, then row 7 `pending_accept → waiting_for_payment` on invite-accept. `provisioning → active` is row 11's Half-1 B1-founder path only. Row 6 is gated (phase 2, `transition_d2.go:44`) and not in this build's subset, so at this HEAD the honest successful terminal is `provisioning` (phase-2 completion carrier not landed). This ticket's bars never assert `active`/`pending_accept`.

## Governing ruling (why this is correct, not a regression)

- **ADR-004a** (`docs/adr/ADR-004a-rbac-full-role-matrix.md`, accepted 2026-11-14) D1: *"first-admin is a label for the first `b2.org_admin` **invited by the B1 lane** … it is NOT a separate role"* (`:48`); the founder is `b1.platform_admin`, a label only, path `/onboarding/*` (`:47`); ADR-027a F-TERM `:387`: *"Founder = B1 admin, label only as the operator of the TOJ SaaS lane."*
- Therefore the founder/B1 operator never receives a tenant role. The tenant's first admin arrives by **invite acceptance** per ADR-004a, not by a provisioning-time seed.
- The `SeedOrgAdmin` grant (`apps/core/internal/journey/founder_seed.go`, TKT-125n Slice 3) predates and contradicts ADR-004a. It is legacy and is retired here.
- **Spec pins being superseded (record by addition):** TKT-080 `:25` "Revoke when SeedOrgAdmin membership seeds at provisioning completion" and TKT-125n `:31,:56` (linkage write in the unblocked SeedOrgAdmin) described the now-retired grant. The revocation *timing* (at provisioning completion) is preserved; the *grant* it was coupled to is removed.

## Reproduction (expected vs actual, where)

- **Where:** live SaaS-lane walk; `TenantProvisioning` workflow for tenant `ab0eb9c6-…` (slug `ffffffffff`) in `csprng-onboarding`.
- **Actual:** all 5 infra steps `done`, then `seed_org_admin` → FAILED `no tenant directory wired (SeedDeferredError)` (FounderSeeder.Directory/Indexer/Anchors unwired in `journey_grpc.go:192`), `Succeeded:false` → row `provisioning_failed`. Same for the user's earlier row `c03f9bc3-…`.
- **Expected:** infra steps `done`, no grant step, bootstrap binding revoked, `Succeeded:true`; the row is NOT `provisioning_failed`. At this HEAD the honest terminal is `provisioning` (row 6 to `pending_accept` is gated/phase-2 — see terminal-state correction in Goal); `active` is the wrong target for this walk.

## Scope

- In scope:
  1. **Remove the grant step** from the provisioning workflow body: the `seedOut := invoke(ctx, ActivitySeedOrgAdmin, …)` block and the `seed` `StepResult` handling in `ExecuteProvisioningWorkflow` (`provision_workflow.go:407-425`). Provisioning succeeds on infra steps alone.
  2. **Revoke the bootstrap binding at completion**, independent of any grant. `CompleteSeed`/`FounderSeeder` currently revoke only after a successful grant (`seed.go:86-96`, `founder_seed.go:178-186`, `NotifyOrgAdminSeeded`). Wire revocation into the completion path directly (e.g. a revoke-only activity or the existing `CompleteSeed` reduced to revoke-only), so the operator's binding is released and they can move to the next tenant. Revocation must be fail-visible if it errors; do not silently swallow a revoke failure that would leave a live operator binding.
  3. **Registration cleanup**: remove/deprecate the `ActivitySeedOrgAdmin` registration and its activity method if no longer invoked (narrow — do not break other callers; verify with grep). Remove the now-dead `FounderSeeder` grant internals only if they have no other callers (TKT-125n's linkage write — check whether any read surface depends on the subject→userID linkage before removing; if so, record it as a follow-up rather than deleting).
  4. **Result/step projection**: `WorkflowResult.SeedDeferred` / `StepDeferred` / `SeedStepName` handling — retire or keep as no-op per what remains; keep `InfraSteps()` shape stable (5 infra steps).
  5. Unit + live tests: a fresh `/complete` reaches `active` with the operator binding revoked and no `b2.org_admin` grant row created by provisioning; the invite/accept path is unaffected (or recorded as the sole first-admin path).
- Out of scope / non-goals:
  - No change to the invite/accept first-admin path (ADR-004a) — verify it exists, do not rebuild it here.
  - No change to the 5 infra steps, Temporal ID scheme (TKT-375), retry replay (TKT-376), or wire vocabulary.
  - No change to ADR text; supersession is recorded in this ticket's decision log (by addition). If the architect later rules an ADR-004a/ADR-004b amendment is required, that rides its own ADR.
  - No live-state mutation of the two stuck rows (`c03f9bc3-…`, `ab0eb9c6-…`) — operator action after the fix.

## Implementation details

- `provision_workflow.go`: remove the `seedOut`/`seed` block (`:407-425`); set `res.Succeeded = true` after the 5 infra steps. Decide the fate of `SeedDeferred`/`StepDeferred`/`SeedStepName` — with no seed step these are dead; remove them if no other consumer (grep first), else keep as inert.
- Revocation: the cleanest seam is a revoke-only activity invoked at completion (after infra steps), calling `authSvc.BootstrapSessions.RevokeSubject(operatorSubject)` — but the operator subject is a bootstrap credential `sub`, and per TKT-368a AC6 the activity re-derives identity from the tenant row; the tenant row does not persist the founder subject (TKT-088). Resolve this: revocation is by the **bootstrap session subject**, which is available at the `/complete` request path (`sess.Subject`) but not in the workflow. Choose where revocation belongs (request path at completion vs. a carried-through non-history seam) and record the reasoning. The invariant: the operator binding must be revoked exactly once at completion, fail-visible.
- `founder_seed.go` / `CompleteSeed` / `seed.go`: reduce to revoke-only or remove the grant path; keep `RevokeSubject` working. Check TKT-125n linkage-write read consumers (`auth_grpc.go` caller-identity read) before deleting the linkage write — if a read depends on it, keep the write as a narrow seam or record the follow-up.
- Verify with grep: `ActivitySeedOrgAdmin`, `SeedStepName`, `SeedDeferred`, `FounderSeeder`, `BootstrapRevoker` — every remaining reference must be intentional.

### Narrowed implementation (user rulings 2026-11-21, by addition — this is what shipped)

- **Grant step removed from the workflow callsite only.** `ExecuteProvisioningWorkflow` (`provision_workflow.go`) no longer invokes `ActivitySeedOrgAdmin`; the `seedOut`/`seed` block is gone and the result is built from the five infra steps plus the new final email step. `CompleteSeed`, `FounderSeeder`, `seed.go`, `BootstrapRevoker`/`RevokeSubject` wiring, and the TKT-125n subject→userID linkage write are **untouched** — revocation rewiring is explicitly out of scope and deferred to a separate ruling (see Decision log). `ActivitySeedOrgAdmin`/`SeedStepName`/`StepDeferred`/`SeedDeferred`/`WorkflowDeps.CompleteSeed` remain intentionally inert for replay/wire compatibility. No ADR text changed.
- **Final step is the noop email send.** After `provision.OrderedSteps` the workflow invokes `ActivitySendEmail` and records a `send_invite_email` `StepResult` (`StepDone` on success; a failure fails the run like an infra step). The dependency re-derives recipient/body from the tenant row process-locally (the TKT-099 `EmailSender` seam — console-print in dev, silent in prod, no SMTP) so no recipient PII enters workflow history (AC6). Wired in both executors: `ExecutorDeps.SendEmail` (in-process) and `ActivityDeps.SendEmail` + registered `Activities.SendEmail` (live Temporal path), both closed over the same `mail` sender in `newJourneyService`.
- **Status model at this HEAD:** a successful walk ends `provisioning` (six recorded steps: five infra + email), never `provisioning_failed`. `SettleTenantRow`'s success leg still settles `provisioning → active` and is deliberately **not** changed here; the correct walk terminal is `pending_accept` (ADR-049 D2 row 6 / ADR-049a D2-R2 row 6), a gated carrier owned by a separate slice. Fixtures legitimately adjusted for the removed seed step / added email step: `TestWorkerRegistration` (now 1 email activity, 0 seeds), `TestExecutorRunSucceedsEndToEnd`, `TestExecutorNoSeedGrantSettlesSuccess` → `TestExecutorNoSeedGrantSettlesSuccess` (6 records), `TestWireProvisioningEndToEnd`, and `TestExecuteWorkflowSuccess`.

## Acceptance criteria

- [ ] **AC1 — seed step retired; noop email send is the final step.** No `b2.org_admin` membership is inserted by provisioning and no seed step is recorded. `git grep ActivitySeedOrgAdmin` shows no live invocation (registration intentionally left inert for replay/wire compatibility). The last recorded step is the noop `send_invite_email` send. Bar: `go test ./internal/journey/ -run '^TestFinalStepIsNoopEmailSend$' -count=1 -v` → PASS (fake `EmailSender` proves `Send` called once; no real email).
- [ ] **AC2 — binding revoked at completion. — DEFERRED / OUT OF SCOPE (user ruling 2026-11-21).** NOT claimed by TKT-377. No revocation rewiring landed: `CompleteSeed`/`FounderSeeder`/`seed.go`/`RevokeSubject` are untouched. The operator binding revoke needs its own gated ruling (the subject exists only at the `/complete` request path; the tenant row does not persist it — TKT-088; AC6 forbids it in workflow history). Bar: none in this build.
- [ ] **AC3 — provisioning succeeds to the correct terminal for this build (NOT `active`).** Corrected 2026-11-21: the wizard-completed journey's terminal is `pending_accept` (ADR-049 D2 row 6 / ADR-049a D2-R2 row 6 `:81`: `provisioning → pending_accept`), then `waiting_for_payment` on invite-accept (row 7). `provisioning → active` is row 11's **Half-1 B1-founder path only** — it is NOT this walk's target. Row 6 is **gated** (`transition_d2.go:44`, phase 2) and not in this build's subset, so at this HEAD a successful provisioning run legitimately leaves the row at `provisioning` (the phase-2 completion carrier is not landed). Bar: a fresh `TenantProvisioning` workflow result is `Succeeded:true` with 5 infra steps done and **no seed step**, and the row is NOT `provisioning_failed` (record whatever the honest terminal is — `provisioning` at this HEAD). Record the `temporal workflow show` result + row status in `## Verification`. Do NOT assert `active` or `pending_accept`.
- [ ] **AC4 — invite/accept first-admin intact.** The ADR-004a invite/accept path is unaffected; `go test ./internal/journey/ -run 'Invite|Accept|SeedOrg'` (existing) PASS or any dependency recorded.
- [ ] **AC5 — no regressions.** 13/13 368a + 11/11 368g named fixtures PASS (adjust only if the seed step removal legitimately changes a named fixture — record which and why); retry/dedup/idempotency tests PASS; `go build ./...`, `go vet ./...`, `go tool staticcheck -checks SA1019 ./internal/journey/...`, `go build -tags devfake ./...` exit 0; gofmt clean.
- [ ] **AC6 — doc integrity.** `node scripts/gate-doc-integrity.mjs` REGRESSION=0; stamp gates PASS.

## Verification

Record: live `temporal workflow show` result for a fresh tenant (6 recorded steps — 5 infra + final `send_invite_email` — `Succeeded:true`, no seed step) + tenant row status. Corrected 2026-11-21 (by addition): the honest successful terminal at this HEAD is `provisioning`, NOT `active` and NOT `pending_accept` (row 6 is gated phase 2); `provisioning_failed` is the regression this fix removes. Operator-binding revoke is DEFERRED (AC2) — no `bootstrap_sessions` revoke claim is made here. Live-venue run is env-gated; if unavailable, record that and rely on the named in-process/Temporal fixtures. Foreign dirty paths (`payment.go`, `plan_confirm_saas.go`, other lanes) are NOT yours — do not stage or revert them.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-21 | Retire the SeedOrgAdmin grant per ADR-004a; keep revocation at completion | ADR-004a (accepted) rules first-admin comes from a B1-issued invite accepted via `/accept/invite`; the founder is a B1 operator label only. The provisioning-time grant contradicting this is legacy. The operator binding must still be released at completion for cross-tenant operation. | Making the seed grant "work" by wiring Directory/Indexer/Anchors (would cement a grant the accepted ADR rules out); removing grant AND revocation (would strand the operator binding); ADR amendment first (not required — the ADR already rules this; a ticket-level supersession of the older ticket pins suffices). |
| 2026-11-21 | P0 walk blocker | The live walk ends `provisioning_failed` solely because of this seed step; all infra succeeds. | Lower priority (walk blocked). |
| 2026-11-21 | SCOPE NARROWED (user ruling, verbatim): "just remove it from callsite or workflow steps" — remove the seed step from `ExecuteProvisioningWorkflow` only; do NOT rewire revocation, do NOT touch `CompleteSeed`/`FounderSeeder`/`seed.go`, do NOT analyze or change the TKT-125n linkage write, do NOT remove `ActivitySeedOrgAdmin` registration/activity method unless trivially dead (left inert here) | The walk blocker is the seed activity itself. Revocation-by-subject needs a separate gated ruling (subject only at `/complete`; TKT-088; AC6 forbids it in history), so AC2 is explicitly deferred and untouched. Keeping the registration inert preserves replay/wire compatibility and the ADR-004a supersession is recorded in this log, not in ADR text. | Rewiring revocation in this ticket (rejected — scope creep, authz/gated transition work); deleting the linkage write or the registration (rejected — read consumers still exist and no caller audit was authorized); ADR amendment (rejected — not required). |
| 2026-11-21 | FINAL STEP + FULL STATE MODEL (user ruling, verbatim): "the last step should be the noop email send"; "on-complete → provision resources → state `provisioning`"; "send invite email (final workflow step) → state `pending_accept`"; "first-admin accepts invite → `pending_accept` → `waiting_for_payment`"; "then the rest of the journey (payment etc.)". TKT-377's `send_invite_email` step is the PRECURSOR to D2 row 6, NOT the row-6 status write itself. | Matches ADR-049 D2 rows 2/6/7 and ADR-049a D2-R2 rows 6/7: row 2 `wizard_in_progress → provisioning` (on-complete provisioning), row 6 `provisioning → pending_accept` (invite email), row 7 `pending_accept → waiting_for_payment` (first-admin accept). Rows 6–14 are phase-2 GATED (`transition_d2.go:38-54`, all `true` except HEAD-frozen 2/3/4/5 and 11/15/16/19), so at this HEAD `pending_accept`/`waiting_for_payment` are not runtime-reachable (separate gated slices: TKT-368c/e/f etc.) and the honest successful terminal is `provisioning`. `active` is row 11's Half-1 B1-founder path, not this walk. `SettleTenantRow`'s success leg is deliberately NOT reconciled here (separate gated change). The noop sender is the TKT-099 `EmailSender` seam (dev console-print, prod silent, no SMTP), wired in both the in-process executor and the live Temporal activity, with recipient/body re-derived process-locally so no PII enters history (AC6). | Ending on no step, or on a real SMTP send (rejected — the noop seam is the intended precursor and no real transport exists); writing `pending_accept` or `active` here (rejected — gated carrier, not landed, `active` is the wrong audience); changing `SettleTenantRow` (rejected — separate gated reconciliation). |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | backend-testing | QA gate: scoped `go test` + coverage | (pending) |
| (pending) | QA | Static gate: `go vet` + staticcheck SA1019 | (pending) |
| (pending) | backend-lead | Code review (QA stage) — grade A floor | (pending) |
| (pending) | devops-qa | Doc-integrity gate (FINAL, read-only) | (pending) |
| (pending) | backend-lead | Close verdict + commits | (pending) |
