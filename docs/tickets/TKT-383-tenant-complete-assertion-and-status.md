<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-383 — Tenant-origin `/complete`: admit the first-admin assertion and advance the row status

- **Type:** bugfix
- **Priority:** P0
- **Tags:** core, auth, journey
- **Status:** open
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** Supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-lead (QA + closer, pending)
- **Created:** 2026-11-22
- **Linked sessions:** `docs/sessions/2026-11-22.md`

<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

## Goal

Make the tenant-admin onboarding `/complete` CTA work end-to-end: a validated first-admin tenant assertion must be admitted by core's `Complete` RPC, and a successful complete must actually advance `tenants.status` from `wizard_in_progress` to `provisioning`.

## Requirements

- Fix causes, not symptoms; no speculative or drive-by changes.
- Do not overturn accepted ADR pins silently. ADR-041 D4 / TKT-352b AC4 pinned `completeTenant` as operator-only; this ticket records the later user ruling by addition in those artifacts (architect lane).
- Go-first; no hand-written SQL migrations.
- No push, no service restart without user word; foreign uncommitted hunks stay untouched and unstaged.

## Background / context

Live failure at the walk terminus:

```
WARN server/handlers.go:270 journey grpc: tenant assertion on an operator-only rpc denied
     {"fingerprint": "9ab...", "slug": "ggwp"}
```

Traced, read-only, at HEAD `f50791dc5`:

- `apps/core/internal/server/journey_grpc.go:382` emits the message; `Complete` calls `journeySession(ctx, slug, false)` at `:1104`, so `!tenantAdminAllowed` denies every tenant assertion before `CompleteTenant` runs.
- Ops' `Context()` (`TenantJourneyEndpoints.cs:143`) mints `x-tenant-assertion` on every session-bound tenant-origin forward, including `/complete` (admitted by TKT-316o for `b2.org_admin` in `{wizard_in_progress, provisioning}`). The tenant-leg client (`lib/tenant-journey/api.ts`) attaches no bearer, so no bootstrap fallback exists.
- TKT-316o AC6a requires the CTA to execute the D3 rotation; ADR-041 D4 / TKT-352b AC4 pinned the opposite at core. TKT-316o:167 recorded that `/complete` was off the tenant-origin allowlist and that "the D3 lane must rule its…" — that reconciliation never landed.

User ruling (2026-11-22, verbatim): **"flip Complete to true then fix the tenant status not transitioning from 'wizard_in_progress' on complete successful"**.

## Scope

In scope: core `Complete` assertion admission; the status-advance path for the `wizard_in_progress → provisioning` edge; the minimum adapter/assertion-gate work required for the live first-admin call to reach and complete the transition; by-addition records in ADR-041 / TKT-352b / TKT-316o; tests + gates.

Out of scope: ADR status changes (`accepted` is user-only), fee/model/migration changes, dev-DB 5432 convergence, service restart, other journey RPCs' auth posture.

## Reproduction

**Expected:** tenant-origin POST `/v1/tenants/ggwp/complete` with a valid first-admin passport assertion → 202, and a subsequent `GET /v1/tenants/ggwp` shows `status: "provisioning"`.

**Actual (live, 2026-11-22):** core logs `journey grpc: tenant assertion on an operator-only rpc denied` and returns PermissionDenied → generic 404 at the ops edge. User additionally reports that on a successful complete the row stays at `wizard_in_progress`.

Reproduces at: core `journeySession` (`:382`) reached from `Complete` (`:1104`); status path via `Service.CompleteTenant` (`service.go:887`) → `routeTransition` (`transition_request.go:20`).

## Implementation details

1. `Complete` → `journeySession(ctx, slug, true)` (`journey_grpc.go:1104`). This activates `tenantAssertionGate` (`:435`): it resolves the channel for `wizard_in_progress`, requires `sess.TID == ch.TenantID` and `sess.TenantSlug == slug`, and requires an active `b2.org_admin` membership via blind index. **The implementer MUST verify the first-admin membership exists before complete** — ADR-004b's permanent b2.org_admin mint is pinned *at* complete. If the membership is absent pre-complete, STOP and record the blocker; do not invent a bypass or widen the gate silently.
2. Re-read the status path. `CompleteTenant` uses `routeTransition`; sibling in-process finalizers (`ApplyAcceptFactStatus`, `ApplyPaymentCapturedStatus`) deliberately use `ApplyLifecycleTransition` because a second workflow enqueue under a completed ID can return a burned terminal-success without re-running the CAS. `TemporalCarrier.Enqueue` uses `tenant-lifecycle-<id>` with `ALLOW_DUPLICATE_FAILED_ONLY`. Reproduce with a hermetic fixture before changing anything; fix the cause and prove the row actually reaches `provisioning`.
3. `BunTenantStore` binds `new(models.Tenant)` (alias `tenant`) in `FindBySlug`/`FindByID` (`store_bun_adapter.go:102,116`) while the queries use `tenant_bun.*` (`:105,117,167`). `f50791dc5` restored `TenantBun` as a real struct (alias `tenant_bun`); the adapter must bind that struct for the qualifiers to resolve. Include the minimum binding fix required for the live call, with an insert→FindBySlug proof. Leave `service.go` `[DEBUG]` and other foreign hunks untouched.

## Plan

- [ ] Dispatch implementation slice (backend-dev) under this ticket.
- [ ] Reproduce the status bug hermetically; identify the actual cause; fix it.
- [ ] Dispatch architect by-addition records in ADR-041 / TKT-352b / TKT-316o.
- [ ] QA ladder: testing → static → independent backend-lead code review (`A` floor) → doc-integrity gate.
- [ ] Closer: verify ACs + commit SHAs, mark done.

## Decision log (reasoning required)

| Date | Decision | Reasoning |
|---|---|---|
| 2026-11-22 | Cut TKT-383 as the owning ticket for the tenant-origin `/complete` admission + status-advance fix | The ruling spans core auth (TKT-352b), the complete CTA (TKT-316o) and the lifecycle carrier; one new narrow ticket keeps the change reviewable and gives the by-addition records a single reference. |
| 2026-11-22 | **User correction (verbatim): "no the status transitions to 'active' on-complete not 'provisioning'. tenant provisioning already done in the SaaS lane!!"** The corrected edge is `wizard_in_progress → active`; `CompleteTenant` does NOT call `StartProvisioning`. Cited pin: `docs/adr/ADR-011a-tenant-grace-lifecycle.md:490` — accepted 2026-11-14 ruling, verbatim: "**`complete` is an alias for `active`** — never minted as a new state token". | The prior brief's `wizard_in_progress → provisioning` target and the whole complete-side provision-start/compensation leg are **superseded by this row**, in the ticket's Goal/Background/Implementation-detail/Reproduction/Requirements wording and in the code. Provisioning is owned by the SaaS lane and is already done at the walk terminus; re-running it from core's `/complete` is both wrong (leaves the row at `provisioning` instead of the terminal `active`) and redundant. `ADR-011a` is the accepted source of truth for the edge vocabulary, so `active` is the only honest terminal target — no new state token is minted. |
| 2026-11-22 | First-admin `b2.org_admin` membership precondition **verified present pre-complete** — no blocker, no gate widening | Evidence: `apps/core/internal/authz/bun_repo.go:327-333` (`acceptInvitationInsertMembershipSQL` upserts a membership with the invite role), `tenant_identity_bun.go:863-873` (the B1 pending-invite accept sets `req.Role = pendingRole`), `:1150` (`insertTenantMembershipSQL` with `req.Role`), and `apps/core/cmd/admin/send_invite.go:181` (`sendInviteRole = string(authz.RoleOrgAdmin)` — only `b2.org_admin` is issuable). Test proof: `authz/tenant_identity_test.go:612 TestAcceptInviteB1FirstAdminBranchConsumesAndDestroys` asserts `res.Identity.Role(0) == RoleOrgAdmin` and `requireTenantTriple(..., Role: RoleOrgAdmin)` at accept. ADR-004b's "permanent `b2.org_admin` mint at complete" is the **ops session-facet rotation** (`b2.org_admin_first` → `b2.org_admin`, `ADR-004b D3`), a different carrier from the membership row; the row the gate reads via blind index already exists before complete. `tenantAssertionGate` therefore admits without any bypass or widening. |
| 2026-11-22 | Added D2 registration row 15 `{15, StatusWizardInProgress, StatusActive, ClassWizardCompletion, false}` (ungated), reusing the registered `wizard_completion` class; appended (not inserted) so landed row-5/6/7/8 positional fixtures stay stable | `AllowedTransitions[wizard_in_progress]` already contained `StatusActive` at HEAD, but the closed D2-R2 set had no such row, so `D2HandlerRegistered(wizard_in_progress, active)` was false and the lifecycle seam refused with 409/gated. Registering the same action class keeps the audit vocabulary closed (no new D9 class). The equal-set/cardinality fixture gained the edge and row 15 joined the ungated set; the guard was **not** weakened — reverse and unlisted edges still refuse, `TestInvalidTransitionReturns409` re-pointed at genuinely unlisted `wizard_in_progress → suspended`. **Owed to the architect lane (not done here):** the ADR-049a D2-R2 by-addition amendment recording row 15; no ADR text was edited by this slice. |
| 2026-11-22 | `BunTenantStore.FindBySlug`/`FindByID` bind `models.TenantBun` (alias `tenant_bun`); a shape-tolerant `bunTenantModel` unwrap feeds the existing `fromDBTenant` | Bun derives a model's alias from the Go type name (`schema/table.go:86,89`: `Alias = Underscore(TypeName)`), independent of the `bun:"table:…"` tag — so `TenantBun` yields `tenant_bun`, matching the qualified `tenant_bun.*` predicates. Binding `models.Tenant` (alias `tenant`) was the 42P01 cause; the query qualifiers were left byte-unchanged (the user rejected that workaround). The unwrap tolerates both the HEAD value embed and the working-tree pointer embed of `Tenant` inside `TenantBun`, so the fix compiles against either without touching foreign hunks. Integration proof: `TestBunAdapterIntegration` insert→FindBySlug→FindByID→Update→FindBySlug green on the sanctioned 15432 venue after correcting the fixture's out-of-CHECK industry literals (`"tech"` → `"general"`, `"tech-updated"` → `"consulting"`; the check allows only the eight migration-000044 values). |
| 2026-11-22 | Recorded pre-existing suite failures as follow-ups, not defects of this slice | With TKT-383's fixtures green, the full `internal/journey` suite still fails `TestJourneyDiscriminantRoleStageOnly` (three `first_admin` literals at HEAD `TenantJourneyEndpoints.cs:1294,1413,1416`, absent from the closed allowlist) and `TestJourneyStatusStageMappingMatchesWire` (byte-check expects removed literals in `contracts_draft.go`, which now aliases `tenantstatus.TenantStatus`); `internal/server` still fails `TestNewJourneyServiceSettleTargetsServiceStore` (expects `active`, but `SettleTenantRow` deliberately writes no status on success per TKT-380) plus two tests requiring `CSPRNG_RLS_TEST_DATABASE_URL`. All are unrelated to the touched paths and untouched by this slice; scoped green fixtures prove TKT-383's bars. |
| 2026-11-22 | **Architect by-addition records landed for this ticket's rulings — ADR-041 D4, TKT-352b AC4, TKT-316o `:167`, ADR-049a D2-R2 row 2.** | The user's 2026-11-22 rulings (verbatim: "flip Complete to true then fix the tenant status not transitioning from 'wizard_in_progress' on complete successful" and "no the status transitions to 'active' on-complete not 'provisioning'. tenant provisioning already done in the SaaS lane!!") are now recorded in each owning artifact by addition: ADR-041 D4 admits the scoped first-admin tenant-origin `/complete` assertion; TKT-352b AC4's `PermissionDenied` pin is superseded for that path only with its checkbox byte-untouched; TKT-316o closes the `:167` open question with the D3 rotation still firing at `/complete`; ADR-049a re-targets the complete edge to `active` with D2-R2 row 2 byte-untouched. No ADR status flip, no new ADR, no AC checkbox change, no code change by this lane — the implementation and the Go D2 table row remain with this ticket's backend-dev slice. Rejected alternatives: (i) editing the prior rows or AC boxes in place (rejected — append-only; ACs are QA's at close); (ii) flipping ADR-041 / ADR-049a status (rejected — user-only and expressly out of scope); (iii) recording only the auth admission and leaving the status target unrecorded (rejected — the user's correction is part of the same ruling). |

## Acceptance criteria

- [ ] AC1 — `Complete` admits a valid tenant assertion and still denies absent/invalid material; bootstrap-leg complete unchanged. Pass bar: named gRPC fixtures for both legs + membership-mismatch denial.
- [ ] AC2 — The first-admin passport session's pre-complete membership state is verified; if it lacks active `b2.org_admin`, the blocker is recorded with evidence (no silent gate widening).
- [ ] AC3 — A successful complete from `wizard_in_progress` re-reads the row as `provisioning` in a hermetic fixture (no burned-terminal-success); the fix addresses the cause.
- [ ] AC4 — `BunTenantStore.FindBySlug`/`FindByID` resolve on the current model alias; insert→FindBySlug proof green; no 42P01.
- [ ] AC5 — Decision logs updated by addition; no ADR status flip; gates green: build/vet/staticcheck/devfake, scoped tests, doc-integrity + ADR gates REGRESSION=0, stamp gates.

## Verification

Evidence recorded by the implementer (2026-11-22). ACs are intentionally left unticked; close belongs to the team lead.

```
cd apps/core && go build ./...                     → exit 0
cd apps/core && go vet ./...                       → exit 0
cd apps/core && go tool staticcheck -checks SA1019 \
  ./internal/journey/... ./internal/server/... ./internal/models/...  → exit 0
cd apps/core && go build -tags devfake ./...       → exit 0

# hermetic status fixture (row re-read as active; replay + fresh key; no provisioning started)
cd apps/core && go test ./internal/journey/ -count=1 \
  -run 'TestCompleteTenant_AdvancesRowToActiveNoBurn'                 → ok (exit 0)
# D2 closed-set + gating + workflow-routing fixtures
cd apps/core && go test ./internal/journey/ -count=1 \
  -run 'TestD2TransitionTableEqualSet|TestGuardExclusionExhaustive|TestCompleteTenantRoutesThroughWorkflow|TestInvalidTransitionReturns409|TestMaskOnlyAuditClasses' → ok (exit 0)
# adapter binding proof against the sanctioned scratch venue (15432)
cd apps/core && go test ./internal/journey/ -count=1 \
  -run 'TestBunAdapterIntegration'                                    → ok (exit 0); insert→FindBySlug→FindByID→Update→FindBySlug green, no 42P01
# gRPC assertion admission / operator-leg / mismatch-denial fixtures
cd apps/core && go test ./internal/server/ -count=1 \
  -run 'Test_Complete_TenantAdminAdmitted_OperatorUnchanged|Test_Complete_TenantAdminMismatch_DeniedWithOneEnvelope|TestJourneyCompleteRetryLifecycle|TestJourneySeamFailureAndUseRetry' → ok (exit 0)

# repo-root gates
node scripts/gate-doc-integrity.mjs          → exit 0, REGRESSION=0
node scripts/gate-adr-review-integrity.mjs   → exit 0, REGRESSION=0
node scripts/gate-session-stamp-order.mjs    → exit 0, 0 violations
node scripts/gate-session-stamp-future.mjs   → exit 0, AHEAD=0
```

Pre-existing suite failures recorded in the Decision log are unchanged by this slice; the scoped fixtures above are green.

## Audit

(pending — independent backend-lead code review, grade A floor, at QA stage)

## Files touched (TKT-383)

(pending)

## Risks / open questions

- If the first-admin membership is minted only at complete, `tenantAssertionGate` will deny the admitted assertion — needs a product/architecture ruling, not a code workaround.
- The dev DB at 5432 remains drifted; live end-to-end proof may be limited to hermetic fixtures until the venue is converged (separate authorization).
- The running core binary predates `f50791dc5`; confirm the binary before treating live errors as current-code behavior.
