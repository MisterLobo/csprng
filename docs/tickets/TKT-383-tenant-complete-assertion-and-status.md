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
| 2026-11-22 | **Cleared both blocking findings of the independent QA code review (grade B / REQUESTED-CHANGES, filed `42c47ac7f`), restoring the A floor.** | **B1 — criterion B (Pragmatic), drive-by deletion:** commit `2df09e3aa` deleted `fmt.Printf("[DEBUG] adopt err: %v\n", err)` at `service.go:493` in `adoptContinuation`. Root cause: a hand-built patch correctly staged only the `CompleteTenant` hunks, but the later explicit-pathspec `git add -- service.go` overwrote that index blob with the working-tree copy, which carried the deletion. The line is *committed* history (`bb9ef6674` TKT-088; present byte-identically at `f50791dc:493`), not a foreign uncommitted hunk, so its removal was out of scope. Fix: restored the exact line at its original position; byte proof — `od -An -tx1` of `git show f50791dc:… | sed -n 493p` equals that of the working-tree line (`09 09 66 6d 74 2e 50 72 69 6e 74 66 28 22 5b 44 45 42 55 47 5d 20 61 64 6f 70 74 20 65 72 72 3a 20 25 76 5c 6e 22 2c 20 65 72 72 29 0a`). **B2 — criterion G (Hygiene), introduced gofmt defect:** row 15's trailing comment in `transition_d2.go:63` was one column short; `gofmt -w` on that file only added the single space, and `gofmt -l` is now empty on both touched files. Neither fix touches the `## Audit` row, any AC, the Status field, the foreign `store_bun_adapter.go` qualifier hunk, or any ADR text. Re-review is owed to the independent backend-lead at the A floor; this row does not close the ticket. |
| 2026-11-22 | **Canonical mint edge restored (user ruling, verbatim): "that is wrong and not following the canonical transition. the initial status should be 'pending'".** Fixed inside TKT-383 by the user's choice. `CreateTenant` now writes `StatusPending` at the mint; D2 row 1 (`pending → wizard_in_progress`, `ClassFirstSave`) is un-gated with an in-process finalizer `ApplyFirstSaveStatus` landed in `first_save_finalize.go`. | ADR-011a D11 (accepted, `:156`) pins `pending → wizard_in_progress` "at the first save / step-1 wizard dispatch only — the row exists at mint and sits in `pending` until that moment"; `contracts_draft.go:86-88` defines `StatusPending` as the out-of-band mint / in-app onboarding row-open. Writing `wizard_in_progress` directly at create skipped the canonical edge. **Trigger chosen: the first `PatchTenant` (first save / step-1 wizard dispatch) on a `pending` row.** Reasoning: `PatchTenant` is the only mutation on that path that carries the step-1 payload, and its slug-lock rule (`contracts_draft.go:271`: immutable once status != wizard_in_progress) requires the transition to commit **before** the slug-edit check — verified by `TestPatchTenant_FirstSaveOpensWizardAndAllowsStepOneSlugEdit`, which renames the reserved slug on the first save. Mechanism: in-process `s.ApplyLifecycleTransition`, never `routeTransition` — a second enqueue under a completed `tenant-lifecycle-<id>` can return a burned terminal-success without re-running the CAS (TKT-375/379), leaving the row at `pending`. Idempotence mirrors the sibling finalizers: a re-read at-or-beyond `wizard_in_progress` while in-walk returns success with NO write and NO new D9 receipt; out-of-walk sources (suspended/abandoned/deleted) fail closed. All prior TKT-383 work is intact (assertion admission, complete→active with no provisioning, D2 row 15, adapter binding, restored `[DEBUG]` line, gofmt'd table). DB CHECK (000061) and wire stage maps already carry `pending` — proven by `TestBunAdapterInsertPendingStatus` against scratch 15432. **Owed to the architect lane (not edited here):** an ADR-011a / ADR-049a by-addition note recording that the mint now persists at `pending` and D2 row 1 is un-gated with an in-process first-save finalizer. This row does not close the ticket; independent A-floor re-review is still owed. |
| 2026-11-22 | **Architect by-addition records landed for the canonical mint ruling (reference row — records the two ADR rows owed above; does not itself change code, status, or ACs).** The mint-ruling decision row above records an obligation: "an ADR-011a / ADR-049a by-addition note recording that the mint now persists at `pending` and D2 row 1 is un-gated with an in-process first-save finalizer." That obligation is now discharged by two newly appended rows: (1) ADR-011a `## Decision log` — by-addition implementation note that D11's `pending`-at-mint / first-save edge is implemented at `CreateTenant` + `PatchTenant` first-save with the in-process finalizer; (2) ADR-049a `## Decision log` — new row A31 recording that D2-R2 row 1 is un-gated by the in-process first-save handler, complementing A30. | Both rows cite the 2026-11-22 verbatim ruling and TKT-383, and the implementation commits `f568477c3` + `354377fee` (`Refs: TKT-383`). Neither ADR status was flipped (`accepted` stays in both), no ADR body byte or D2-R2 row 1 byte was rewritten, no AC checkbox was touched, and no code was edited by this architect lane — the Go implementation and its fixtures remain with this ticket's backend-dev slice. This reference row records only that those by-addition records landed; the ticket is not closed by it. |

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

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-22 | backend-lead | Code review (QA stage) — commits `2df09e3aa`, `4cc3c3b3f`, `2bb61f2ca`, `fdc99ce46`, `2c705b4db`; independent reviewer, not the implementer | **REQUESTED-CHANGES — grade B** (house `A` floor NOT met). Both blocking findings are below-A; ACs left unticked, `Status: open`, no close, no code edited by this review. |

**Verdict: REQUESTED-CHANGES, grade B.** Preconditions all hold (see below), so the review proceeded; the grade is set by two below-A criteria — **B — Pragmatic = B** (one drive-by) and **G — Hygiene = B** (one introduced gofmt defect) — against A on the other five. `A` is the hard pass floor, so this cannot close. Required to reach A: (1) restore the out-of-scope `[DEBUG] adopt err` deletion, or land its removal in a separate authorized ticket; (2) gofmt-align the row-15 comment. Re-review after both.

**Preconditions (all verified, not graded):**
- **P1 — nothing uncommitted in the ticket's own paths:** `git status --short -- docs/tickets/TKT-383-… apps/core/internal/server/journey_grpc.go apps/core/internal/journey/service.go apps/core/internal/journey/transition_d2.go apps/core/internal/journey/store_bun_adapter.go` → only `store_bun_adapter.go` modified, the disclosed FOREIGN hunk (drops `tenant_bun.` qualifier + `Table("public.tenants")` in `FindBySlug`/`FindByID`, drops qualifier in `ListWizardStale`), never staged by this slice; left untouched/unstaged and NOT graded. Committed HEAD blob (`4cc3c3b3f`) graded instead. Foreign unstaged ADR-041 "Charge anchor deferred" row also disclosed and untouched.
- **P2 — every in-scope file lands under `Refs: TKT-383`:** `git log -1 --format='%h %s%n%b' -- <path>` → `journey_grpc.go`/`service.go`/`transition_d2.go` = `2df09e3aa`; `store_bun_adapter.go` = `4cc3c3b3f`; ticket doc = `2bb61f2ca` (`fdc99ce46`, `2c705b4db` also carry the footer). All five footers present.
- **P3 — toolchain clean:** from `apps/core`, re-run by this reviewer: `go build ./...` 0, `go vet ./...` 0, `go tool staticcheck -checks SA1019 ./internal/journey/... ./internal/server/... ./internal/models/...` 0, `go build -tags devfake ./...` 0. Hermetic fixtures re-run green: `go test ./internal/journey/ -count=1 -run '<named set>'` → `ok` (0.025s); `go test ./internal/server/ -count=1 -run '<named set>'` → `ok` (0.025s). DB-touching `TestBunAdapterIntegration` NOT re-run (no DB mutation authorized); implementer's recorded green evidence stands.

**Per-criterion findings (evidence):**
- **A — Quality: A.** Changes follow the repo's established seams — `Service.CompleteTenant` reuses `routeTransition`/`TransitionSpec` (`service.go:884-950`), `Complete` reuses `journeySession` (`journey_grpc.go:1104-1107`), adapter reuses `fromDBTenant` via the shape-tolerant `bunTenantModel` unwrap (`store_bun_adapter.go:73-85`, intentional to tolerate value/pointer embed per the concurrent foreign hunk — recorded at ticket line 80). Explicit errors, no new debug leftover. Build/vet/staticcheck clean.
- **B — Pragmatic: B (blocking).** One out-of-scope drive-by: `2df09e3aa` deleted `fmt.Printf("[DEBUG] adopt err: %v\n", err)` at `service.go:493` inside `adoptContinuation` — unrelated to `/complete`. `git log -S'fmt.Printf("[DEBUG] adopt err'` → added at `bb9ef6674` (TKT-088), removed at `2df09e3aa`. The ticket's own Implementation details line 62 explicitly says "Leave `service.go` `[DEBUG]` ... untouched", and the TKT-380 QA Audit row recorded this exact line as foreign and ungraded. The bar table maps "one drive-by edit" → B. The rest of the diff is minimal and on-goal.
- **C — Secure: A.** `journeySession(ctx, slug, true)` admits the assertion at `:1104` but `tenantAssertionGate` (`:435-476`) is unchanged: tid byte-equal (`:460`), slug ordinal-equal (`:465`), active `b2.org_admin` membership via blind index (`:467-472`), nil seams fail closed `Unavailable` (`:440-443`), one shared denial envelope. `Retry` stays `false` (`:1147`). Membership precondition claim verified against code: `bun_repo.go:327-333` (accept-time membership upsert with invite role), `tenant_identity_bun.go:863-873` (`req.Role = pendingRole`), `:1150` (`insertTenantMembershipSQL` with `req.Role`); `TestAcceptInviteB1FirstAdminBranchConsumesAndDestroys` asserts `RoleOrgAdmin`. Mismatch-denial fixtures (tid/slug/role/revoked) green with one envelope. No secret/PII in logs (fingerprint only).
- **D — Production-grade: A.** Two modes, both exercised: no-infra in-memory fixtures (named tests pass on a clean machine, no DSN) and the real-infra path (prod build + `devfake` build both compile; adapter integration proof on the sanctioned 15432 venue recorded by the implementer). This ticket introduces no new mode and no `if env` branch — it rides the existing `Service.Tenants` / `routeTransition` seam; deployable as committed. Reasoning for not re-running the venue test: no-DB-mutation constraint on this review.
- **E — Testability: A.** New deterministic fixtures: `TestCompleteTenant_AdvancesRowToActiveNoBurn` (first/replay/fresh-key + row re-read + zero provisioner calls), `Test_Complete_TenantAdminMismatch_DeniedWithOneEnvelope` (tid/slug/role/revoked), `TestD2TransitionTableEqualSet` (+row 15, ungated), `TestInvalidTransitionReturns409` re-pointed at genuinely unlisted `wizard_in_progress → suspended`. Negative paths covered; assertions on behavior. All green on re-run.
- **F — Goal & Scope conformance: A.** Both user rulings delivered: assertion admitted (`true`), row advances to `active` with no `StartProvisioning` (`To: StatusActive`; compensation leg removed at `service.go:929-950`). D2 row 15 appended (not inserted) at `transition_d2.go:63` — positional row-5/6/7/8 fixtures stable; equal-set/gating/reverse-refusal invariants hold. ADR amendments are by-addition only (`fdc99ce46` = 4 insertions across ADR-041/ADR-049a/TKT-316o/TKT-352b), no ADR status flip, no AC checkbox edit. No stub, no contract drift. (The debug-line deletion is graded under B, not F — `service.go` is an in-scope file.)
- **G — Hygiene & currency: B (blocking).** `go build`/`go vet`/`staticcheck SA1019`/`gofmt` instruments: build/vet/staticcheck/devfake all 0, no deprecated API in touched paths. But `gofmt -l` flags `apps/core/internal/journey/transition_d2.go`: row 15's comment is one space short of the aligned column (`:63`, 8 vs 9 spaces before `//`). `git show 2c705b4db:...transition_d2.go | gofmt -d` is empty — the parent was gofmt-clean, so this deviation is introduced by TKT-383. One formatting defect in a touched file → below A; bar table G second-column tier. (Pre-existing debug prints elsewhere in `service.go:595,657` are outside this ticket's scope and not attributed here.)

## Files touched (TKT-383)

(pending)

## Risks / open questions

- If the first-admin membership is minted only at complete, `tenantAssertionGate` will deny the admitted assertion — needs a product/architecture ruling, not a code workaround.
- The dev DB at 5432 remains drifted; live end-to-end proof may be limited to hermetic fixtures until the venue is converged (separate authorization).
- The running core binary predates `f50791dc5`; confirm the binary before treating live errors as current-code behavior.
