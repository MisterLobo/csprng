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

The SaaS-lane onboarding walk completes to `active` without a provisioning-time Org-Admin grant. The `seed_org_admin` step (which inserts a permanent `b2.org_admin` membership from `admin_email`) is retired; the bootstrap binding is revoked directly at provisioning completion so the cross-tenant B1-staff operator can move to the next tenant. First-admin membership is established solely through the ADR-004a invite/`accept` path.

## Governing ruling (why this is correct, not a regression)

- **ADR-004a** (`docs/adr/ADR-004a-rbac-full-role-matrix.md`, accepted 2026-11-14) D1: *"first-admin is a label for the first `b2.org_admin` **invited by the B1 lane** … it is NOT a separate role"* (`:48`); the founder is `b1.platform_admin`, a label only, path `/onboarding/*` (`:47`); ADR-027a F-TERM `:387`: *"Founder = B1 admin, label only as the operator of the TOJ SaaS lane."*
- Therefore the founder/B1 operator never receives a tenant role. The tenant's first admin arrives by **invite acceptance** per ADR-004a, not by a provisioning-time seed.
- The `SeedOrgAdmin` grant (`apps/core/internal/journey/founder_seed.go`, TKT-125n Slice 3) predates and contradicts ADR-004a. It is legacy and is retired here.
- **Spec pins being superseded (record by addition):** TKT-080 `:25` "Revoke when SeedOrgAdmin membership seeds at provisioning completion" and TKT-125n `:31,:56` (linkage write in the unblocked SeedOrgAdmin) described the now-retired grant. The revocation *timing* (at provisioning completion) is preserved; the *grant* it was coupled to is removed.

## Reproduction (expected vs actual, where)

- **Where:** live SaaS-lane walk; `TenantProvisioning` workflow for tenant `ab0eb9c6-…` (slug `ffffffffff`) in `csprng-onboarding`.
- **Actual:** all 5 infra steps `done`, then `seed_org_admin` → FAILED `no tenant directory wired (SeedDeferredError)` (FounderSeeder.Directory/Indexer/Anchors unwired in `journey_grpc.go:192`), `Succeeded:false` → row `provisioning_failed`. Same for the user's earlier row `c03f9bc3-…`.
- **Expected:** infra steps `done`, no grant step, bootstrap binding revoked, `Succeeded:true` → row `active`; first-admin via invite/accept.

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

## Acceptance criteria

- [ ] **AC1 — seed grant retired.** No `b2.org_admin` membership is inserted by provisioning. `git grep ActivitySeedOrgAdmin` shows no live invocation (registration may remain inert only with recorded reason). Bar: `go test ./internal/journey/ -run '^TestNoSeedGrantAtCompletion$' -count=1 -v` → PASS (or recorded test name).
- [ ] **AC2 — binding revoked at completion.** A fresh `/complete` revokes the operator's bootstrap binding: `revoke` observed by a fake/real `BootstrapRevoker` with the operator subject; revoke failure is visible (not silently swallowed). Bar: named test PASS.
- [ ] **AC3 — walk reaches active.** Live venue (env-gated, real client): a fresh tenant completes to `active`; result `Succeeded:true` with 5 infra steps done, no seed step. Bar: recorded `temporal workflow show` result + tenant row status in `## Verification`.
- [ ] **AC4 — invite/accept first-admin intact.** The ADR-004a invite/accept path is unaffected; `go test ./internal/journey/ -run 'Invite|Accept|SeedOrg'` (existing) PASS or any dependency recorded.
- [ ] **AC5 — no regressions.** 13/13 368a + 11/11 368g named fixtures PASS (adjust only if the seed step removal legitimately changes a named fixture — record which and why); retry/dedup/idempotency tests PASS; `go build ./...`, `go vet ./...`, `go tool staticcheck -checks SA1019 ./internal/journey/...`, `go build -tags devfake ./...` exit 0; gofmt clean.
- [ ] **AC6 — doc integrity.** `node scripts/gate-doc-integrity.mjs` REGRESSION=0; stamp gates PASS.

## Verification

Record: live `temporal workflow show` result for a fresh tenant (5 infra steps, `Succeeded:true`, no seed step) + tenant row `active` + operator binding revoked (read-only query on `bootstrap_sessions`). Foreign dirty paths (`payment.go`, `plan_confirm_saas.go`, other lanes) are NOT yours — do not stage or revert them.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-21 | Retire the SeedOrgAdmin grant per ADR-004a; keep revocation at completion | ADR-004a (accepted) rules first-admin comes from a B1-issued invite accepted via `/accept/invite`; the founder is a B1 operator label only. The provisioning-time grant contradicting this is legacy. The operator binding must still be released at completion for cross-tenant operation. | Making the seed grant "work" by wiring Directory/Indexer/Anchors (would cement a grant the accepted ADR rules out); removing grant AND revocation (would strand the operator binding); ADR amendment first (not required — the ADR already rules this; a ticket-level supersession of the older ticket pins suffices). |
| 2026-11-21 | P0 walk blocker | The live walk ends `provisioning_failed` solely because of this seed step; all infra succeeds. | Lower priority (walk blocked). |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | backend-testing | QA gate: scoped `go test` + coverage | (pending) |
| (pending) | QA | Static gate: `go vet` + staticcheck SA1019 | (pending) |
| (pending) | backend-lead | Code review (QA stage) — grade A floor | (pending) |
| (pending) | devops-qa | Doc-integrity gate (FINAL, read-only) | (pending) |
| (pending) | backend-lead | Close verdict + commits | (pending) |
